//go:build integration

package integration

import (
	"encoding/base64"
	"testing"
)

// --records takes the JSON of the AWS CLI, and its shorthand once each.
func TestCLI_Kinesis_PutRecords(t *testing.T) {
	streamName := uniqueName("cli-put-records")

	runCLI(t, "kinesis", "create-stream", "--stream-name", streamName, "--shard-count", "2")
	deleteStreamOnCleanup(t, newKinesisClient(t), streamName)

	data := base64.StdEncoding.EncodeToString([]byte("Hello, CLI Kinesis!"))

	for _, entries := range [][]string{
		{`[{"Data":"` + data + `","PartitionKey":"a"},{"Data":"` + data + `","PartitionKey":"b"}]`},
		{"Data=" + data + ",PartitionKey=c", `{"Data":"` + data + `","PartitionKey":"d"}`},
	} {
		args := []string{"kinesis", "put-records", "--stream-name", streamName}
		for _, entry := range entries {
			args = append(args, "--records", entry)
		}

		out := runCLI(t, args...)

		results, _ := decodeCLIJSON(t, out)["Records"].([]any)
		if len(results) != 2 {
			t.Errorf("put-records %v: want 2 results: %s", entries, out)
		}
	}
}
