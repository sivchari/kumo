package glue

import (
	"errors"
	"testing"
)

// A type that cannot be read as a whole is refused: read in part, it would give
// the metadata of a table other columns than the request names.
func TestIcebergTypes_Malformed(t *testing.T) {
	t.Parallel()

	refused := func(kind any, err error) {
		t.Helper()

		var glueErr *Error
		if !errors.As(err, &glueErr) || glueErr.Code != errInvalidInput {
			t.Errorf("type %v: error = %v, want %s", kind, err, errInvalidInput)
		}
	}

	for _, columnType := range []string{
		"array<", "array<int", "array<int>>", "array<int> x", "array<int)", "array(int)", "<int>",
		"map<string,int", "map<array<int,string>", "map<string,int,int>",
		"struct<a:int", "struct<:int>", "struct< :int>", "struct<a:>", "struct<a:int,>", "struct<a:array<int>",
		"decimal(", "decimal()", "decimal(a,b)", "decimal(10,2,3)", "decimal(39,0)", "decimal(5,6)", "decimal<10,2>",
		"varchar(", "varchar(x)", "char(0)",
	} {
		_, err := icebergType(columnType, func() int32 { return 1 })
		refused(columnType, err)
	}

	// The types of a CreateIcebergTableInput, as they are decoded from JSON.
	for _, fieldType := range []any{
		"decimal(", "decimal(a,b)", "decimal(10)", "fixed[", "fixed[x]",
		map[string]any{keyType: "list"},
		map[string]any{keyType: icebergMap, "key": "string"},
		map[string]any{keyType: icebergStruct, keyFields: []any{map[string]any{keyType: "int"}}},
	} {
		_, err := hiveType(fieldType)
		refused(fieldType, err)
	}
}
