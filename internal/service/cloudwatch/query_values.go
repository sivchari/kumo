package cloudwatch

import (
	"bytes"
	"encoding/json"
	"fmt"
)

// queryString is a string that the Query protocol dispatcher may have
// converted to a JSON number or boolean.
type queryString string

func (s *queryString) UnmarshalJSON(data []byte) error {
	switch {
	case bytes.Equal(data, []byte("null")):
		return nil
	case bytes.HasPrefix(data, []byte(`"`)):
		var v string
		if err := json.Unmarshal(data, &v); err != nil {
			return fmt.Errorf("invalid string: %w", err)
		}

		*s = queryString(v)
	case bytes.Equal(data, []byte("true")), bytes.Equal(data, []byte("false")), isJSONNumber(data):
		*s = queryString(data)
	default:
		return fmt.Errorf("expected a string, got %s", data)
	}

	return nil
}

func isJSONNumber(data []byte) bool {
	return data[0] == '-' || (data[0] >= '0' && data[0] <= '9')
}

// UnmarshalJSON accepts a numeric or boolean Name or Value.
func (d *Dimension) UnmarshalJSON(data []byte) error {
	var v struct {
		Name  queryString
		Value queryString
	}

	if err := json.Unmarshal(data, &v); err != nil {
		return fmt.Errorf("invalid dimension: %w", err)
	}

	d.Name, d.Value = string(v.Name), string(v.Value)

	return nil
}

// UnmarshalJSON accepts a numeric or boolean Name or Value.
func (f *DimensionFilter) UnmarshalJSON(data []byte) error {
	var v struct {
		Name  queryString
		Value queryString
	}

	if err := json.Unmarshal(data, &v); err != nil {
		return fmt.Errorf("invalid dimension filter: %w", err)
	}

	f.Name, f.Value = string(v.Name), string(v.Value)

	return nil
}

// UnmarshalJSON accepts a numeric or boolean Key or Value.
func (t *Tag) UnmarshalJSON(data []byte) error {
	var v struct {
		Key   queryString
		Value queryString
	}

	if err := json.Unmarshal(data, &v); err != nil {
		return fmt.Errorf("invalid tag: %w", err)
	}

	t.Key, t.Value = string(v.Key), string(v.Value)

	return nil
}
