package glue

import (
	"slices"
	"testing"
)

// createTable creates the table, and its database unless it exists.
func createTable(t *testing.T, s *MemoryStorage, database, table string) {
	t.Helper()

	if _, err := s.GetDatabase(t.Context(), "", database); err != nil {
		if err := s.CreateDatabase(t.Context(), "", &DatabaseInput{Name: database}); err != nil {
			t.Fatalf("CreateDatabase(%q): %v", database, err)
		}
	}

	if err := s.CreateTable(t.Context(), "", database, &TableInput{Name: table}); err != nil {
		t.Fatalf("CreateTable(%q, %q): %v", database, table, err)
	}
}

// tableNames returns the tables GetTables lists for the database.
func tableNames(t *testing.T, s *MemoryStorage, database string) []string {
	t.Helper()

	tables, _, err := s.GetTables(t.Context(), "", database, 0, "")
	if err != nil {
		t.Fatalf("GetTables(%q): %v", database, err)
	}

	names := make([]string, 0, len(tables))
	for _, table := range tables {
		names = append(names, table.DatabaseName+" "+table.Name)
	}

	return names
}

func assertTableNames(t *testing.T, s *MemoryStorage, database string, want ...string) {
	t.Helper()

	if got := tableNames(t, s, database); !slices.Equal(got, want) {
		t.Errorf("GetTables(%q) = %q, want %q", database, got, want)
	}
}

func TestMemoryStorage_DeleteDatabase_KeepsTablesOfDatabaseNamedUnderIt(t *testing.T) {
	t.Parallel()

	s := NewMemoryStorage()
	createTable(t, s, "sales", "t")
	createTable(t, s, "sales/eu", "t")
	assertTableNames(t, s, "sales", "sales t")

	if err := s.DeleteDatabase(t.Context(), "", "sales"); err != nil {
		t.Fatalf("DeleteDatabase: %v", err)
	}

	assertTableNames(t, s, "sales/eu", "sales/eu t")
}

func TestMemoryStorage_CreateTable_SlashDoesNotJoinNames(t *testing.T) {
	t.Parallel()

	s := NewMemoryStorage()
	createTable(t, s, "sales", "eu/t")
	createTable(t, s, "sales/eu", "t")

	assertTableNames(t, s, "sales", "sales eu/t")
	assertTableNames(t, s, "sales/eu", "sales/eu t")
}

// DeleteDatabase used to leave the tables behind, and older snapshots still hold them.
func TestMemoryStorage_UnmarshalJSON_TablesOfDeletedDatabase(t *testing.T) {
	t.Parallel()

	s := NewMemoryStorage()

	err := s.UnmarshalJSON([]byte(`{
		"databases": {"default/kept": {"Name": "kept"}},
		"tables": {
			"default/gone/t": {"Name": "t", "DatabaseName": "gone"},
			"default/kept/t": {"Name": "t", "DatabaseName": "kept"}
		}
	}`))
	if err != nil {
		t.Fatalf("UnmarshalJSON: %v", err)
	}

	if err := s.CreateDatabase(t.Context(), "", &DatabaseInput{Name: "gone"}); err != nil {
		t.Fatalf("CreateDatabase: %v", err)
	}

	assertTableNames(t, s, "gone")
	assertTableNames(t, s, "kept", "kept t")
}

// Snapshots written before keys were escaped join the names with a plain "/".
func TestMemoryStorage_UnmarshalJSON_UnescapedKeys(t *testing.T) {
	t.Parallel()

	s := NewMemoryStorage()

	err := s.UnmarshalJSON([]byte(`{
		"databases": {
			"default/sales": {"Name": "sales"},
			"default/sales/eu": {"Name": "sales/eu"}
		},
		"tables": {"default/sales/eu/t": {"Name": "t", "DatabaseName": "sales/eu"}}
	}`))
	if err != nil {
		t.Fatalf("UnmarshalJSON: %v", err)
	}

	if err := s.DeleteDatabase(t.Context(), "", "sales"); err != nil {
		t.Fatalf("DeleteDatabase: %v", err)
	}

	if _, err := s.GetTable(t.Context(), "", "sales/eu", "t"); err != nil {
		t.Errorf("GetTable after load: %v", err)
	}

	assertTableNames(t, s, "sales/eu", "sales/eu t")
}
