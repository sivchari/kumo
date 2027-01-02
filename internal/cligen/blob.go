package cligen

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
)

// UnmarshalJSONWithBlobs is json.Unmarshal for the value of a flag, except that
// the text of a []byte value is read with decode and need not be base64. It is
// called from generated CLI code (cli/gen_*.go), which is why it is exported.
func UnmarshalJSONWithBlobs(data []byte, target any, decode func(string) ([]byte, error)) error {
	// Invalid JSON is left for json.Unmarshal to report.
	if json.Valid(data) {
		reencoded, err := reencodeBlobs(data, reflect.TypeOf(target), decode)
		if err != nil {
			return err
		}

		data = reencoded
	}

	if err := json.Unmarshal(data, target); err != nil {
		return fmt.Errorf("decode JSON: %w", err)
	}

	return nil
}

// reencodeBlobs returns the document data with each string that stands for a
// []byte of t replaced by the base64 that encoding/json reads.
func reencodeBlobs(data []byte, t reflect.Type, decode func(string) ([]byte, error)) ([]byte, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()

	var document any
	if err := decoder.Decode(&document); err != nil {
		return nil, fmt.Errorf("decode JSON: %w", err)
	}

	document, err := encodeBlobs(document, t, decode)
	if err != nil {
		return nil, err
	}

	reencoded, err := json.Marshal(document)
	if err != nil {
		return nil, fmt.Errorf("encode JSON: %w", err)
	}

	return reencoded, nil
}

// encodeBlobs rewrites, in place where it can, the blobs of a decoded JSON
// value that is to be unmarshaled into t.
func encodeBlobs(value any, t reflect.Type, decode func(string) ([]byte, error)) (any, error) {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}

	var err error

	switch v := value.(type) {
	case string:
		if isBlob(t) {
			blob, err := decode(v)

			return base64.StdEncoding.EncodeToString(blob), err
		}
	case []any:
		if t.Kind() != reflect.Slice {
			break
		}

		for i := range v {
			if v[i], err = encodeBlobs(v[i], t.Elem(), decode); err != nil {
				return nil, err
			}
		}
	case map[string]any:
		for key, member := range v {
			memberType, ok := jsonMemberType(t, key)
			if !ok {
				continue
			}

			if v[key], err = encodeBlobs(member, memberType, decode); err != nil {
				return nil, err
			}
		}
	}

	return value, nil
}

// jsonMemberType returns the type that the object member key is unmarshaled
// into when the object is unmarshaled into t, a map or a struct without tags.
func jsonMemberType(t reflect.Type, key string) (reflect.Type, bool) {
	if t.Kind() == reflect.Map {
		return t.Elem(), true
	}

	if t.Kind() != reflect.Struct {
		return nil, false
	}

	for i := range t.NumField() {
		if f := t.Field(i); f.IsExported() && strings.EqualFold(f.Name, key) {
			return f.Type, true
		}
	}

	return nil, false
}

// isBlob reports whether t is a binary value.
func isBlob(t reflect.Type) bool {
	return t.Kind() == reflect.Slice && t.Elem().Kind() == reflect.Uint8
}

// holdsBlob reports whether a value of type t is or can contain a binary
// value. seen holds the structs already being looked into.
func holdsBlob(t reflect.Type, seen map[reflect.Type]bool) bool {
	switch {
	case isBlob(t):
		return true
	case t.Kind() == reflect.Pointer, t.Kind() == reflect.Slice, t.Kind() == reflect.Map:
		return holdsBlob(t.Elem(), seen)
	case t.Kind() != reflect.Struct || seen[t]:
		return false
	}

	seen[t] = true

	for i := range t.NumField() {
		if f := t.Field(i); f.IsExported() && holdsBlob(f.Type, seen) {
			return true
		}
	}

	return false
}
