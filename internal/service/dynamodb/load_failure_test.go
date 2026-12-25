package dynamodb

import (
	"os"
	"path/filepath"
	"testing"
)

// A snapshot that does not load holds the only copy of the data.
func TestNewMemoryStorage_LeavesUnreadableSnapshot(t *testing.T) {
	t.Parallel()

	tests := map[string]string{
		"a number that is refused": `{"tables":{"t":{"table":{"Name":"t"},"items":{"S:a":{"n":{"N":"1E+200"}}}}}}`,
		"truncated":                `{"tables":{"t":`,
		"items as an array":        `{"tables":{"t":{"table":{"Name":"t"},"items":[]}}}`,
		"items as a string":        `{"tables":{"t":{"table":{"Name":"t"},"items":"gone"}}}`,
		"a table without a schema": `{"tables":{"t":{"items":{"S:a":{}}}}}`,
		"a null table":             `{"tables":{"t":null}}`,
		"a backup without source":  `{"backups":{"b":{"ARN":"b","Items":{}}}}`,
		"a null backup":            `{"backups":{"b":null}}`,
		"items as a number":        `{"backups":{"b":{"ARN":"b","Source":{},"Items":1}}}`,
	}

	for name, snapshot := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			dir := t.TempDir()
			path := filepath.Join(dir, "dynamodb.json")

			if err := os.WriteFile(path, []byte(snapshot), 0o600); err != nil {
				t.Fatalf("WriteFile() error = %v", err)
			}

			s := NewMemoryStorage("", WithDataDir(dir))

			if _, err := s.CreateTable(t.Context(), &CreateTableRequest{
				TableName:            "new",
				KeySchema:            []KeySchemaElement{{AttributeName: "pk", KeyType: keyTypeHash}},
				AttributeDefinitions: []AttributeDefinition{{AttributeName: "pk", AttributeType: "S"}},
				BillingMode:          "PAY_PER_REQUEST",
			}); err != nil {
				t.Fatalf("CreateTable() error = %v", err)
			}

			if len(s.Tables) != 1 {
				t.Errorf("serving %d tables, want only the new one", len(s.Tables))
			}

			if err := s.Close(); err != nil {
				t.Fatalf("Close() error = %v", err)
			}

			got, err := os.ReadFile(filepath.Clean(path))
			if err != nil {
				t.Fatalf("ReadFile() error = %v", err)
			}

			if string(got) != snapshot {
				t.Errorf("snapshot = %s, want it left as %s", got, snapshot)
			}
		})
	}
}
