package cligen

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"
)

// SetFieldsFromKV parses a "key=value,key2=value2" string and sets the
// matching exported fields of target (a struct or pointer-to-struct
// reflect.Value, addressable and settable). Keys are matched
// case-insensitively against either the field's kebab-case flag name (see
// toKebabCase) or its raw Go/SDK member name, so both "queue-url=..." and
// the AWS CLI's standard PascalCase shorthand "QueueUrl=..." match a
// QueueUrl field.
//
// A value that starts with "{" is read as a JSON object of the SDK member
// names, the other form the AWS CLI takes for a structure.
//
// A []byte field is read as base64. It is also called from hand-written CLI
// code, which is why it is exported.
func SetFieldsFromKV(target reflect.Value, kv string) error {
	return SetFieldsFromKVWithBlobs(target, kv, base64.StdEncoding.DecodeString)
}

// SetFieldsFromKVWithBlobs is SetFieldsFromKV with the text of a []byte field
// read by decode. It is the single generic parser used both for flat-struct
// flags (FlagKV) and for each element of repeated flat-struct flags
// (FlagKVArray), and is called from generated CLI code (cli/gen_*.go).
func SetFieldsFromKVWithBlobs(target reflect.Value, kv string, decode func(string) ([]byte, error)) error {
	if target.Kind() == reflect.Pointer {
		if target.IsNil() {
			if !target.CanSet() {
				return fmt.Errorf("SetFieldsFromKV: nil pointer target is not settable")
			}

			target.Set(reflect.New(target.Type().Elem()))
		}

		target = target.Elem()
	}

	if target.Kind() != reflect.Struct {
		return fmt.Errorf("SetFieldsFromKV: target must be a struct, got %s", target.Kind())
	}

	if strings.HasPrefix(strings.TrimSpace(kv), "{") {
		return setFieldsFromJSON(target, []byte(kv), decode)
	}

	for pair := range strings.SplitSeq(kv, ",") {
		pair = strings.TrimSpace(pair)
		if pair == "" {
			continue
		}

		key, value, ok := strings.Cut(pair, "=")
		if !ok {
			return fmt.Errorf("SetFieldsFromKV: invalid key=value pair %q", pair)
		}

		key = strings.TrimSpace(key)
		value = strings.TrimSpace(value)

		field, err := findFieldByFlagKey(target, key)
		if err != nil {
			return err
		}

		if err := setScalarField(field, value, decode); err != nil {
			return fmt.Errorf("SetFieldsFromKV: field %q: %w", key, err)
		}
	}

	return nil
}

// setFieldsFromJSON sets the fields of the struct target from a JSON object. A
// member the struct does not have is refused, as an unknown key of the
// key=value form is: encoding/json alone would drop it.
func setFieldsFromJSON(target reflect.Value, object []byte, decode func(string) ([]byte, error)) error {
	var members map[string]json.RawMessage
	if err := json.Unmarshal(object, &members); err != nil {
		return fmt.Errorf("SetFieldsFromKV: decode JSON: %w", err)
	}

	t := target.Type()

	for _, name := range slices.Sorted(maps.Keys(members)) {
		if _, ok := t.FieldByNameFunc(func(field string) bool { return strings.EqualFold(field, name) }); !ok {
			return fmt.Errorf("SetFieldsFromKV: no field matching key %q on %s", name, t.Name())
		}
	}

	return UnmarshalJSONWithBlobs(object, target.Addr().Interface(), decode)
}

// findFieldByFlagKey resolves key against target's exported fields, matching
// either the kebab-case flag name (e.g. "queue-url"), its earlier spelling
// (see legacyKebabCase) or the raw Go/SDK member name (e.g. "QueueUrl", the
// AWS CLI's standard shorthand casing), case-insensitively.
func findFieldByFlagKey(target reflect.Value, key string) (reflect.Value, error) {
	t := target.Type()

	for i := range t.NumField() {
		f := t.Field(i)
		if !f.IsExported() {
			continue
		}

		if strings.EqualFold(toKebabCase(f.Name), key) || strings.EqualFold(legacyKebabCase(f.Name), key) ||
			strings.EqualFold(f.Name, key) {
			return target.Field(i), nil
		}
	}

	return reflect.Value{}, fmt.Errorf("SetFieldsFromKV: no field matching key %q on %s", key, t.Name())
}

func setScalarField(field reflect.Value, value string, decode func(string) ([]byte, error)) error {
	if field.Kind() == reflect.Pointer {
		field.Set(reflect.New(field.Type().Elem()))
		field = field.Elem()
	}

	if field.Kind() == reflect.String {
		field.SetString(value)

		return nil
	}

	if field.Kind() == reflect.Int32 || field.Kind() == reflect.Int64 {
		return setIntField(field, value)
	}

	if field.Kind() == reflect.Bool {
		return setBoolField(field, value)
	}

	if field.Kind() == reflect.Slice && field.Type().Elem().Kind() == reflect.Uint8 {
		return setBytesField(field, value, decode)
	}

	return fmt.Errorf("unsupported field kind %s", field.Type())
}

func setIntField(field reflect.Value, value string) error {
	n, err := strconv.ParseInt(value, 10, 64)
	if err != nil {
		return fmt.Errorf("parse int: %w", err)
	}

	field.SetInt(n)

	return nil
}

func setBoolField(field reflect.Value, value string) error {
	b, err := strconv.ParseBool(value)
	if err != nil {
		return fmt.Errorf("parse bool: %w", err)
	}

	field.SetBool(b)

	return nil
}

func setBytesField(field reflect.Value, value string, decode func(string) ([]byte, error)) error {
	decoded, err := decode(value)
	if err != nil {
		return fmt.Errorf("decode binary value: %w", err)
	}

	field.SetBytes(decoded)

	return nil
}
