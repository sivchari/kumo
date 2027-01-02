package glue

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// Column types of Hive and types of Iceberg that are named more than once.
const (
	hiveString    = "string"
	hiveInt       = "int"
	hiveBigint    = "bigint"
	hiveChar      = "char"
	hiveVarchar   = "varchar"
	hiveDecimal   = "decimal"
	hiveDate      = "date"
	hiveTimestamp = "timestamp"
	icebergLong   = "long"
	icebergMap    = "map"
)

// maxDecimalPrecision is the most digits a decimal of Iceberg holds.
const maxDecimalPrecision = 38

// maxTypeDepth is the deepest a type can nest. AWS documents no limit; one is
// needed, as reading a type takes its length times its depth.
const maxTypeDepth = 100

// sharedTypes are the types that Hive and Iceberg call by the same name.
var sharedTypes = []string{"boolean", hiveInt, "float", "double", hiveDate, hiveTimestamp, "binary", hiveString}

// icebergPrimitives maps the Hive types that Iceberg calls otherwise.
var icebergPrimitives = map[string]string{
	"tinyint":   hiveInt,
	"smallint":  hiveInt,
	"integer":   hiveInt,
	hiveBigint:  icebergLong,
	icebergLong: icebergLong,
	hiveChar:    hiveString,
	hiveVarchar: hiveString,
}

// hivePrimitives maps the Iceberg types that Hive calls otherwise, or has none
// of.
var hivePrimitives = map[string]string{
	icebergLong:   hiveBigint,
	"time":        hiveString,
	"timestamptz": "timestamp",
	"uuid":        hiveString,
}

// splitTopLevel splits a type list at the separators that are not inside a
// nested type.
func splitTopLevel(list string, separator rune) []string {
	var (
		parts        []string
		depth, start int
	)

	for i, r := range list {
		switch r {
		case '<', '(':
			depth++
		case '>', ')':
			depth--
		case separator:
			if depth == 0 {
				parts = append(parts, list[start:i])
				start = i + 1
			}
		}
	}

	return append(parts, list[start:])
}

// enclosed reports whether the last character of name closes the bracket at
// open, with every bracket between them closed by one of its own kind.
func enclosed(name string, open int) bool {
	var closers []byte

	for i := open; i < len(name); i++ {
		switch name[i] {
		case '<':
			closers = append(closers, '>')
		case '(':
			closers = append(closers, ')')
		case '>', ')':
			if name[i] != closers[len(closers)-1] {
				return false
			}

			closers = closers[:len(closers)-1]
			if len(closers) == 0 {
				return i == len(name)-1
			}
		}
	}

	return false
}

// decimalType returns the Iceberg spelling of a decimal of those parameters: a
// precision of 1 to 38 and a scale of at most that, which is 0 when left out.
func decimalType(params string) (string, bool) {
	precisionText, scaleText, found := strings.Cut(params, ",")
	if !found {
		scaleText = "0"
	}

	precision, precisionErr := strconv.Atoi(strings.TrimSpace(precisionText))
	scale, scaleErr := strconv.Atoi(strings.TrimSpace(scaleText))

	if precisionErr != nil || scaleErr != nil || precision < 1 || precision > maxDecimalPrecision || scale < 0 || scale > precision {
		return "", false
	}

	return fmt.Sprintf("decimal(%d, %d)", precision, scale), true
}

// positive reports whether the text is a number above 0, as a length is.
func positive(text string) bool {
	n, err := strconv.Atoi(strings.TrimSpace(text))

	return err == nil && n > 0
}

// icebergPrimitive returns the Iceberg type of a Hive type without parameters.
func icebergPrimitive(name string) (string, bool) {
	switch {
	case name == hiveDecimal:
		return "decimal(10, 0)", true
	case slices.Contains(sharedTypes, name):
		return name, true
	default:
		primitive, ok := icebergPrimitives[name]

		return primitive, ok
	}
}

// nestsDeeperThan reports whether more than limit brackets of the type are open
// at once.
func nestsDeeperThan(hiveType string, limit int) bool {
	depth := 0

	for _, r := range hiveType {
		switch r {
		case '<', '(':
			depth++
			if depth > limit {
				return true
			}
		case '>', ')':
			depth--
		}
	}

	return false
}

// validateKeyType refuses a partition key whose type has brackets and cannot be
// read. A type without them is kept as sent, as for any column.
func validateKeyType(key Column) error {
	if !strings.ContainsAny(key.Type, "<>()") {
		return nil
	}

	if _, err := icebergType(key.Type, func() int32 { return 0 }); err != nil {
		return invalidInput("Partition key %s has a type that cannot be read: %q", key.Name, key.Type)
	}

	return nil
}

// validateKeyTypes is validateKeyType for each of the keys.
func validateKeyTypes(keys []Column) error {
	for _, key := range keys {
		if err := validateKeyType(key); err != nil {
			return err
		}
	}

	return nil
}

// icebergType returns the Iceberg type of a Hive column type, as a metadata file
// writes it. newID gives the ids of the fields nested in it. A type that cannot
// be read as a whole is refused.
func icebergType(hiveType string, newID func() int32) (any, error) {
	if nestsDeeperThan(hiveType, maxTypeDepth) {
		return nil, invalidInput("A column type nests at most %d deep", maxTypeDepth)
	}

	name := strings.TrimSpace(hiveType)
	open := strings.IndexAny(name, "<(")

	if open < 0 {
		if primitive, ok := icebergPrimitive(strings.ToLower(name)); ok {
			return primitive, nil
		}

		return nil, invalidInput("Iceberg has no type for column type %q", hiveType)
	}

	kind := strings.ToLower(strings.TrimSpace(name[:open]))
	nests := kind == "array" || kind == icebergMap || kind == icebergStruct

	// The types that hold others take "<", the ones with numbers "(".
	if !enclosed(name, open) || nests != (name[open] == '<') {
		return nil, invalidInput("Column type %q is malformed", hiveType)
	}

	inner := name[open+1 : len(name)-1]

	switch kind {
	case hiveDecimal:
		if decimal, ok := decimalType(inner); ok {
			return decimal, nil
		}
	case hiveChar, hiveVarchar:
		if positive(inner) {
			return hiveString, nil
		}
	case "array":
		return icebergList(inner, newID)
	case icebergMap:
		return icebergMapOf(inner, newID)
	case icebergStruct:
		return icebergStructOf(inner, newID)
	}

	return nil, invalidInput("Iceberg has no type for column type %q", hiveType)
}

func icebergList(element string, newID func() int32) (any, error) {
	id := newID()

	elementType, err := icebergType(element, newID)
	if err != nil {
		return nil, err
	}

	return map[string]any{keyType: "list", "element-id": id, "element": elementType, "element-required": false}, nil
}

func icebergMapOf(inner string, newID func() int32) (any, error) {
	parts := splitTopLevel(inner, ',')
	if len(parts) != 2 {
		return nil, invalidInput("A map has a key and a value type, not %q", inner)
	}

	keyID, valueID := newID(), newID()

	keyOfMap, err := icebergType(parts[0], newID)
	if err != nil {
		return nil, err
	}

	value, err := icebergType(parts[1], newID)
	if err != nil {
		return nil, err
	}

	return map[string]any{keyType: icebergMap, "key-id": keyID, "key": keyOfMap, "value-id": valueID, "value": value, "value-required": false}, nil
}

func icebergStructOf(inner string, newID func() int32) (any, error) {
	fields := []any{}

	for _, member := range splitTopLevel(inner, ',') {
		name, memberType, found := strings.Cut(member, ":")
		if !found || strings.TrimSpace(name) == "" {
			return nil, invalidInput("A struct member is name:type, not %q", member)
		}

		id := newID()

		fieldType, err := icebergType(memberType, newID)
		if err != nil {
			return nil, err
		}

		fields = append(fields, map[string]any{"id": id, keyName: strings.TrimSpace(name), "required": false, keyType: fieldType})
	}

	return map[string]any{keyType: icebergStruct, keyFields: fields}, nil
}

// between returns what text holds between the two, if it starts and ends with
// them.
func between(text, start, end string) (string, bool) {
	rest, started := strings.CutPrefix(text, start)
	inner, ended := strings.CutSuffix(rest, end)

	return inner, started && ended
}

// hiveType returns the type of the Glue column of an Iceberg type, which is a
// primitive name or, decoded from JSON, a list, map or struct.
func hiveType(icebergType any) (string, error) {
	return hiveTypeWithin(icebergType, maxTypeDepth)
}

// hiveTypeWithin is hiveType for a type that may nest depth deep.
func hiveTypeWithin(icebergType any, depth int) (string, error) {
	switch t := icebergType.(type) {
	case string:
		switch {
		case slices.Contains(sharedTypes, t):
			return t, nil
		case hivePrimitives[t] != "":
			return hivePrimitives[t], nil
		}

		// Iceberg writes both numbers of a decimal.
		if params, ok := between(t, "decimal(", ")"); ok && strings.Contains(params, ",") {
			if decimal, ok := decimalType(params); ok {
				return strings.ReplaceAll(decimal, " ", ""), nil
			}
		}

		if length, ok := between(t, "fixed[", "]"); ok && positive(length) {
			return "binary", nil
		}
	case map[string]any:
		if depth == 0 {
			return "", invalidInput("A column type nests at most %d deep", maxTypeDepth)
		}

		return hiveNested(t, depth-1)
	}

	return "", invalidInput("Unknown Iceberg type %v", icebergType)
}

// hiveNested returns the Hive type of a list, map or struct whose parts may nest
// depth deep.
func hiveNested(t map[string]any, depth int) (string, error) {
	switch t[keyType] {
	case "list":
		element, err := hiveTypeWithin(t["element"], depth)

		return "array<" + element + ">", err
	case icebergMap:
		key, err := hiveTypeWithin(t["key"], depth)
		if err != nil {
			return "", err
		}

		value, err := hiveTypeWithin(t["value"], depth)

		return "map<" + key + "," + value + ">", err
	case icebergStruct:
		return hiveStructOf(t[keyFields], depth)
	default:
		return "", invalidInput("Unknown Iceberg type %v", t[keyType])
	}
}

func hiveStructOf(fields any, depth int) (string, error) {
	list, ok := fields.([]any)
	if !ok {
		return "", invalidInput("A struct has fields")
	}

	members := make([]string, 0, len(list))

	for _, item := range list {
		field, ok := item.(map[string]any)
		if !ok {
			return "", invalidInput("A struct field is an object")
		}

		fieldType, err := hiveTypeWithin(field[keyType], depth)
		if err != nil {
			return "", err
		}

		name, _ := field[keyName].(string)
		if name == "" {
			return "", invalidInput("A struct field has a name")
		}

		members = append(members, name+":"+fieldType)
	}

	return "struct<" + strings.Join(members, ",") + ">", nil
}

// lastFieldID returns the highest id of the fields nested in a type that was
// decoded from JSON.
func lastFieldID(icebergType any) int32 {
	var last int32

	switch t := icebergType.(type) {
	case map[string]any:
		for key, value := range t {
			if id, ok := value.(float64); ok && (key == "id" || strings.HasSuffix(key, "-id")) {
				last = max(last, int32(id))
			}

			last = max(last, lastFieldID(value))
		}
	case []any:
		for _, item := range t {
			last = max(last, lastFieldID(item))
		}
	}

	return last
}
