//go:build integration

package integration

import (
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs/types"
	"github.com/sivchari/golden"
)

// The syntax is tested with the filterpattern package; this covers that
// FilterLogEvents reads filterPattern with it and how it refuses one.
func TestCloudWatchLogs_FilterPatterns(t *testing.T) {
	client := newCloudWatchLogsClient(t)
	group, stream := "test-filter-patterns", "events"
	createPagingLogGroup(t, client, group)
	createPagingLogStreams(t, client, group, []string{stream}, nil)

	events := []types.InputLogEvent{
		logEvent("[ERROR 400] BAD REQUEST", time.Millisecond),
		logEvent("[ERROR 419] MISSING ARGUMENTS", 0),
	}
	if outcome := putBatch(t, client, group, stream, events); outcome.Outcome != "ok" {
		t.Fatal(outcome.Outcome)
	}

	filter := func(pattern string) any {
		out, err := client.FilterLogEvents(t.Context(), &cloudwatchlogs.FilterLogEventsInput{
			LogGroupName:  aws.String(group),
			FilterPattern: aws.String(pattern),
		})
		if err != nil {
			return dynamoDBOutcome(t, err)
		}

		matched := []string{}
		for _, event := range out.Events {
			matched = append(matched, aws.ToString(event.Message))
		}

		return matched
	}

	golden.New(t).Assert(t.Name(), map[string]any{
		"excluded term":   filter("ERROR -ARGUMENTS"),
		"term":            filter("ERR*"),
		"syntax":          filter("{ $.a = }"),
		"1025 characters": filter(strings.Repeat("a", 1025)),
	})
}
