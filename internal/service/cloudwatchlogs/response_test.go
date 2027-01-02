package cloudwatchlogs

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func dispatchAction(t *testing.T, svc *Service, action string, body any) *httptest.ResponseRecorder {
	t.Helper()

	payload, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("failed to marshal request: %v", err)
	}

	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", strings.NewReader(string(payload)))
	req.Header.Set("X-Amz-Target", "Logs_20140328."+action)

	rec := httptest.NewRecorder()

	svc.DispatchAction(rec, req)

	return rec
}

// Clients such as `aws logs tail` index the list of a response, so it must be
// there when nothing matches.
func TestDispatchAction_EmptyListsInResponses(t *testing.T) {
	t.Parallel()

	svc := New(newStorageWithStream(t), "http://localhost:4566")

	tests := []struct {
		action string
		body   any
		want   string
	}{
		{action: "FilterLogEvents", body: FilterLogEventsRequest{LogGroupName: testLogGroup}, want: `"events":[]`},
		{action: "GetLogEvents", body: GetLogEventsRequest{LogGroupName: testLogGroup, LogStreamName: testLogStream}, want: `"events":[]`},
		{action: "DescribeLogGroups", body: DescribeLogGroupsRequest{LogGroupNamePrefix: "none"}, want: `"logGroups":[]`},
		{action: "DescribeLogStreams", body: DescribeLogStreamsRequest{LogGroupName: testLogGroup, LogStreamNamePrefix: "none"}, want: `"logStreams":[]`},
	}

	for _, tt := range tests {
		t.Run(tt.action, func(t *testing.T) {
			t.Parallel()

			rec := dispatchAction(t, svc, tt.action, tt.body)
			if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), tt.want) {
				t.Errorf("%s = %d %s, want %s", tt.action, rec.Code, rec.Body.String(), tt.want)
			}
		})
	}
}
