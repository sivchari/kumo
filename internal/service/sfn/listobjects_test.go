package sfn

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

// pageTransport stands in for S3 and lists one object a page.
type pageTransport struct{}

func (pageTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	const object = `<Contents><Key>%s</Key><LastModified>2020-01-01T00:00:00.000Z</LastModified></Contents>`

	page := `<ListBucketResult><IsTruncated>true</IsTruncated><NextContinuationToken>next</NextContinuationToken>` +
		fmt.Sprintf(object, "a") + `</ListBucketResult>`
	if req.URL.Query().Get("continuation-token") == "next" {
		page = `<ListBucketResult>` + fmt.Sprintf(object, "b") + `</ListBucketResult>`
	}

	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(page))}, nil
}

// A distributed Map runs over every object, not over the first page of them.
func TestListS3Objects_ReadsEveryPage(t *testing.T) {
	t.Parallel()

	store := NewMemoryStorage()
	store.engine.client = &http.Client{Transport: pageTransport{}}

	sm := createExecutionTestStateMachine(t, store, "pages", singleStateDefinition(
		`{"Type": "Map", "End": true,
			"ItemReader": {"Resource": "arn:aws:states:::s3:listObjectsV2", "Parameters": {"Bucket": "b"}},
			"ItemSelector": {"key.$": "$$.Map.Item.Value.Key"},
			"ItemProcessor": {"ProcessorConfig": {"Mode": "DISTRIBUTED", "ExecutionType": "STANDARD"},
				"StartAt": "A", "States": {"A": {"Type": "Pass", "End": true}}}}`))

	exec := startAndAwaitSuccess(t, store, sm.StateMachineArn, `{}`)
	if want := `[{"key":"a"},{"key":"b"}]`; exec.Output != want {
		t.Errorf("output = %s, want %s", exec.Output, want)
	}
}
