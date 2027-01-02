package ecs

import (
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"strings"
)

// Members are the members of a document that kumo keeps and reports as they were
// given, having no use for them itself.
type Members map[string]json.RawMessage

// splitMembers decodes data into fields, a pointer to a struct, and returns the
// members that the struct has no field for.
func splitMembers(data []byte, fields any) (Members, error) {
	if err := json.Unmarshal(data, fields); err != nil {
		return nil, fmt.Errorf("failed to unmarshal: %w", err)
	}

	var members Members
	if err := json.Unmarshal(data, &members); err != nil {
		return nil, fmt.Errorf("failed to unmarshal members: %w", err)
	}

	deleteFields(members, reflect.TypeOf(fields).Elem())

	return members, nil
}

// deleteFields removes the members that the struct type has a field for.
func deleteFields(members Members, t reflect.Type) {
	for i := range t.NumField() {
		field := t.Field(i)
		if field.Anonymous {
			deleteFields(members, field.Type)

			continue
		}

		name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
		delete(members, name)
	}
}

// joinMembers encodes fields, a struct, with the members beside them. A field
// wins over a member of the same name.
func joinMembers(fields any, members Members) ([]byte, error) {
	data, err := json.Marshal(fields)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal: %w", err)
	}

	if len(members) == 0 {
		return data, nil
	}

	var known Members
	if err := json.Unmarshal(data, &known); err != nil {
		return nil, fmt.Errorf("failed to unmarshal: %w", err)
	}

	all := maps.Clone(members)
	maps.Copy(all, known)

	if data, err = json.Marshal(all); err != nil {
		return nil, fmt.Errorf("failed to marshal members: %w", err)
	}

	return data, nil
}
