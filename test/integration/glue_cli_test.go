//go:build integration

package integration

import (
	"slices"
	"testing"

	"github.com/sivchari/golden"
)

// The generated kumo glue commands take the flags of the AWS CLI, and reach the
// operations they name.
func TestCLI_Glue_Catalog(t *testing.T) {
	catalog := uniqueName("cli-catalog")
	glue := func(command string, args ...string) []byte {
		t.Helper()

		return runCLI(t, append([]string{"glue", command, "--catalog-id", catalog}, args...)...)
	}
	onTable := []string{"--database-name", "db", "--table-name", "t"}

	t.Cleanup(func() {
		_, _, _ = execCLI(t, "glue", "delete-database", "--catalog-id", catalog, "--name", "db")
	})

	glue("create-database", "--database-input", `{"Name":"db","Description":"made"}`)
	glue("update-database", "--name", "db", "--database-input", `{"Name":"db","Description":"changed"}`)
	glue("create-table", "--database-name", "db",
		"--table-input", `{"Name":"t","PartitionKeys":[{"Name":"day","Type":"date"}],"StorageDescriptor":{"Location":"s3://bucket/t/"}}`,
		"--partition-indexes", `[{"IndexName":"by_day","Keys":["day"]}]`)
	glue("update-table", "--database-name", "db", "--version-id", "0",
		"--table-input", `{"Name":"t","Description":"updated","PartitionKeys":[{"Name":"day","Type":"date"}]}`)

	answers := map[string]any{
		"get-database":          decodeCLIJSON(t, glue("get-database", "--name", "db")),
		"get-table":             decodeCLIJSON(t, glue("get-table", "--database-name", "db", "--name", "t")),
		"get-table-version":     decodeCLIJSON(t, glue("get-table-version", append(onTable, "--version-id", "0")...)),
		"get-partition-indexes": decodeCLIJSON(t, glue("get-partition-indexes", onTable...)),
	}
	golden.New(t, golden.WithIgnoreFields("CatalogId", "CreateTime", "UpdateTime", "ResultMetadata")).Assert(t.Name(), answers)

	glue("delete-partition-index", append(onTable, "--index-name", "by_day")...)
	glue("delete-table-version", append(onTable, "--version-id", "0")...)
	glue("create-table", "--database-name", "db", "--table-input", `{"Name":"u"}`)
	glue("batch-delete-table", "--database-name", "db", "--tables-to-delete", "t")

	tables, _ := decodeCLIJSON(t, glue("get-tables", "--database-name", "db"))["TableList"].([]any)

	names := []any{}

	for _, table := range tables {
		described, _ := table.(map[string]any)
		names = append(names, described["Name"])
	}

	if !slices.Equal(names, []any{"u"}) {
		t.Errorf("tables = %v, want u", names)
	}
}
