//go:build integration

package integration

import (
	"testing"

	"github.com/sivchari/golden"
)

// The generated kumo glue commands of the partition operations take the flags of
// the AWS CLI, and reach the operations they name.
func TestCLI_Glue_Partitions(t *testing.T) {
	catalog := uniqueName("cli-partitions")
	glue := func(command string, args ...string) []byte {
		t.Helper()

		return runCLI(t, append([]string{"glue", command, "--catalog-id", catalog}, args...)...)
	}
	// A command whose answer is empty prints nothing.
	run := func(command string, args ...string) []byte {
		t.Helper()

		return glue(command, append([]string{"--database-name", "db", "--table-name", "t"}, args...)...)
	}
	onTable := func(command string, args ...string) map[string]any {
		t.Helper()

		return decodeCLIJSON(t, run(command, args...))
	}

	t.Cleanup(func() {
		_, _, _ = execCLI(t, "glue", "delete-database", "--catalog-id", catalog, "--name", "db")
	})

	glue("create-database", "--database-input", `{"Name":"db"}`)
	glue("create-table", "--database-name", "db", "--table-input", `{"Name":"t","PartitionKeys":[{"Name":"n","Type":"int"}]}`)

	answers := map[string]any{}

	run("create-partition", "--partition-input", `{"Values":["1"]}`)
	answers["1 batch-create-partition"] = onTable("batch-create-partition", "--partition-input-list", `[{"Values":["2"]},{"Values":["3"]},{"Values":["1"]}]`)
	run("update-partition", "--partition-value-list", "1", "--partition-input", `{"Values":["1"],"Parameters":{"k":"v"}}`)
	answers["2 batch-update-partition"] = onTable("batch-update-partition", "--entries",
		`[{"PartitionValueList":["2"],"PartitionInput":{"Parameters":{"k":"w"}}}]`)
	answers["3 get-partition"] = onTable("get-partition", "--partition-values", "1")
	answers["4 batch-get-partition"] = onTable("batch-get-partition", "--partitions-to-get", `[{"Values":["2"]}]`)
	run("delete-partition", "--partition-values", "1")
	answers["5 batch-delete-partition"] = onTable("batch-delete-partition", "--partitions-to-delete", `[{"Values":["2"]}]`)
	answers["6 get-partitions"] = onTable("get-partitions", "--expression", "n > 0", "--segment", "SegmentNumber=0,TotalSegments=1")

	golden.New(t, golden.WithIgnoreFields("CatalogId", "CreationTime", "ResultMetadata")).Assert(t.Name(), answers)
}
