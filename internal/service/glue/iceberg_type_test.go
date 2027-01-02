package glue

import (
	"errors"
	"strings"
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

// Types nest up to a limit, whichever way they are written.
func TestIcebergTypes_Depth(t *testing.T) {
	t.Parallel()

	for _, depth := range []int{maxTypeDepth, maxTypeDepth + 1} {
		columnType := strings.Repeat("array<", depth) + "int" + strings.Repeat(">", depth)
		fieldType := any("int")

		for range depth {
			fieldType = map[string]any{keyType: "list", "element": fieldType}
		}

		_, columnErr := icebergType(columnType, func() int32 { return 1 })
		_, fieldErr := hiveType(fieldType)

		if refused := depth > maxTypeDepth; (columnErr != nil) != refused || (fieldErr != nil) != refused {
			t.Errorf("depth %d: errors %v and %v, want a refusal %v", depth, columnErr, fieldErr, refused)
		}
	}
}

// A partition key whose type cannot be read is refused, and one a snapshot
// already holds cannot be indexed.
func TestMemoryStorage_MalformedKeyType(t *testing.T) {
	t.Parallel()

	s := NewMemoryStorage()
	ctx := t.Context()
	must(t, s.UnmarshalJSON([]byte(`{
		"format": 1,
		"databases": {"000000000000/db": {"Name": "db", "CatalogId": "000000000000"}},
		"tables": {"000000000000/db/old": {"Name": "old", "DatabaseName": "db", "CatalogId": "000000000000",
			"VersionId": "0", "PartitionKeys": [{"Name": "k", "Type": "char("}]}}
	}`)))

	keys := []Column{{Name: "k", Type: "char("}}

	for name, err := range map[string]error{
		"CreateTable":          s.CreateTable(ctx, "", "db", &TableInput{Name: "t", PartitionKeys: keys}),
		"UpdateTable":          s.UpdateTable(ctx, "", "db", &TableInput{Name: "old", PartitionKeys: keys}, "", false),
		"CreatePartitionIndex": s.CreatePartitionIndex(ctx, "", "db", "old", PartitionIndex{IndexName: "i", Keys: []string{"k"}}),
	} {
		var glueErr *Error
		if !errors.As(err, &glueErr) || glueErr.Code != errInvalidInput {
			t.Errorf("%s with a key of type char( = %v, want %s", name, err, errInvalidInput)
		}
	}

	// Types that can be read stay as they are sent.
	must(t, s.CreateTable(ctx, "", "db", &TableInput{Name: "t", PartitionKeys: []Column{
		{Name: "a", Type: "decimal(10,2)"}, {Name: "b", Type: "varchar(8)"}, {Name: "c", Type: "anything"},
	}}))
}
