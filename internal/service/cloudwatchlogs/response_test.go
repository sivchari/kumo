package cloudwatchlogs

import (
	"net/http"
	"strings"
	"testing"
)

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
