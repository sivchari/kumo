// Package rdsapi holds what RDS, Neptune and DocumentDB share, since AWS serves
// the three as one API with one namespace of resources.
package rdsapi

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"strings"
)

const (
	// listFieldParts is the number of dot-separated parts in the key
	// "<List>.<Member>.<N>.<Field>" the dispatcher leaves for lists of structs.
	listFieldParts = 4
	// listScalarParts is the number of parts in the key "<List>.<Member>s" the
	// dispatcher builds for lists of scalars such as SubnetIds.SubnetIdentifier.N.
	listScalarParts = 2
	// listIndexPart is the position of N in "<List>.<Member>.<N>.<Field>".
	listIndexPart = 2
)

// logExportsParam is the parameter that holds lists under field names, as
// "<Param>.<Field>.member.N", where others name their one list's element.
const logExportsParam = "CloudwatchLogsExportConfiguration"

// ReadQueryRequest decodes the JSON body the Query protocol dispatcher builds
// from form fields into v, which must be a pointer to a struct.
//
// The APIs name list members after the element ("Tags.Tag.1.Key",
// "SubnetIds.SubnetIdentifier.1") instead of "member", which the dispatcher
// does not fold into lists, so they are regrouped here. The dispatcher also
// turns canonical integers and booleans into JSON numbers and booleans, so a
// tag value "100" or a description "true" is turned back into a string when v
// declares a string field. An empty list, which the SDKs send as its name with
// an empty value, becomes one too.
func ReadQueryRequest(r *http.Request, v any) error {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return fmt.Errorf("failed to read request body: %w", err)
	}

	if len(body) == 0 {
		return nil
	}

	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()

	var fields map[string]any
	if err := dec.Decode(&fields); err != nil {
		return fmt.Errorf("failed to decode request: %w", err)
	}

	fields = foldMemberLists(fields)
	conformToType(reflect.TypeOf(v), fields)

	normalized, err := json.Marshal(fields)
	if err != nil {
		return fmt.Errorf("failed to encode request: %w", err)
	}

	if err := json.Unmarshal(normalized, v); err != nil {
		return fmt.Errorf("failed to unmarshal request: %w", err)
	}

	return nil
}

// foldMemberLists regroups "<List>.<Member>.<N>.<Field>" keys into
// {"<List>": [{"<Field>": ...}]} ordered by N, and "<List>.<Member>s" array
// keys into "<List>".
func foldMemberLists(fields map[string]any) map[string]any {
	result := make(map[string]any, len(fields))
	groups := make(map[string]map[int]map[string]any)
	logExports := make(map[string]any)

	for key, value := range fields {
		parts := strings.Split(key, ".")

		switch len(parts) {
		case listScalarParts:
			if _, ok := value.([]any); ok {
				if parts[0] == logExportsParam {
					logExports[parts[1]] = value
					result[parts[0]] = logExports

					continue
				}

				result[parts[0]] = value

				continue
			}
		case listFieldParts:
			if n, err := strconv.Atoi(parts[listIndexPart]); err == nil {
				if groups[parts[0]] == nil {
					groups[parts[0]] = make(map[int]map[string]any)
				}

				if groups[parts[0]][n] == nil {
					groups[parts[0]][n] = make(map[string]any)
				}

				groups[parts[0]][n][parts[listFieldParts-1]] = value

				continue
			}
		}

		result[key] = value
	}

	for list, byIndex := range groups {
		indices := make([]int, 0, len(byIndex))
		for n := range byIndex {
			indices = append(indices, n)
		}

		slices.Sort(indices)

		members := make([]any, 0, len(indices))
		for _, n := range indices {
			members = append(members, byIndex[n])
		}

		result[list] = members
	}

	return result
}

// conformToType converts values in data to what the Go type t declares: JSON
// numbers and booleans back to strings, which is lossless because the
// dispatcher only produces them from their canonical text, and empty strings to
// empty lists. Containers in data are updated in place; the converted value is
// returned.
func conformToType(t reflect.Type, data any) any {
	kind := t.Kind()

	if kind == reflect.Pointer {
		return conformToType(t.Elem(), data)
	}

	if kind == reflect.Slice && data == "" {
		return []any{}
	}

	if kind == reflect.String {
		switch v := data.(type) {
		case json.Number:
			return v.String()
		case bool:
			return strconv.FormatBool(v)
		}

		return data
	}

	if items, ok := data.([]any); ok && kind == reflect.Slice {
		for i := range items {
			items[i] = conformToType(t.Elem(), items[i])
		}

		return data
	}

	if obj, ok := data.(map[string]any); ok && kind == reflect.Struct {
		for key, value := range obj {
			if field, found := fieldByJSONName(t, key); found {
				obj[key] = conformToType(field.Type, value)
			}
		}
	}

	return data
}

// fieldByJSONName finds the field of struct type t that encoding/json would
// fill from key, matching names case-insensitively as it does.
func fieldByJSONName(t reflect.Type, key string) (reflect.StructField, bool) {
	for _, field := range reflect.VisibleFields(t) {
		name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
		if name == "" {
			name = field.Name
		}

		if strings.EqualFold(name, key) {
			return field, true
		}
	}

	return reflect.StructField{}, false
}
