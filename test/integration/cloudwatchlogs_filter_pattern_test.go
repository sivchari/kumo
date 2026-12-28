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

func TestCloudWatchLogs_FilterPatterns(t *testing.T) {
	client := newCloudWatchLogsClient(t)
	group, stream := "test-filter-patterns", "events"
	createPagingLogGroup(t, client, group)
	createPagingLogStreams(t, client, group, []string{stream}, nil)

	messages := []string{
		"[ERROR 400] BAD REQUEST",
		"[ERROR 419] MISSING ARGUMENTS",
		"[ERROR 500] INTERNAL SERVER ERROR",
		"[SUCCESS 200] AUTHORIZED REQUEST",
		`{"eventType":"UpdateTrail","sourceIPAddress":"111.111.111.111","arrayKey":["value"],"SomeObject":null}`,
		`{"eventType":"CreateTrail","latency":75,"cluster.name":"c"}`,
		`127.0.0.1 Prod frank [10/Oct/2000:13:25:15 -0700] "GET /index.html HTTP/1.0" 404 1534`,
	}

	events := make([]types.InputLogEvent, len(messages))
	for i, message := range messages {
		events[i] = logEvent(message, time.Duration(len(messages)-i)*time.Millisecond)
	}

	if outcome := putBatch(t, client, group, stream, events); outcome.Outcome != "ok" {
		t.Fatal(outcome.Outcome)
	}

	got := map[string]any{}

	for _, pattern := range []string{
		"ERROR", "ERROR -ARGUMENTS", "?BAD ?AUTHORIZED", `"INTERNAL SERVER ERROR"`, "error", `" "`,
		"%AUTHORIZED%",
		`{ $.eventType = "UpdateTrail" }`,
		`{ $.eventType = *Trail && $.latency >= 75 }`,
		`{ $.arrayKey[*] = %val.{2}% || $.['cluster.name'] = "c" }`,
		`{ $.SomeObject IS NULL }`,
		`{ $.SomeObject NOT EXISTS }`,
		`{ $.sourceIPAddress != 123.123.* }`,
		`[ip, user, username, timestamp, request = *.html*, status_code = 4*, bytes]`,
		`[..., status_code = 404 || status_code = 410, bytes > 1000]`,
		// Refused.
		"ERR*",
		"{ $.eventType = }",
		"[a, a]",
	} {
		out, err := client.FilterLogEvents(t.Context(), &cloudwatchlogs.FilterLogEventsInput{
			LogGroupName:  aws.String(group),
			FilterPattern: aws.String(pattern),
		})
		if err != nil {
			got[pattern] = dynamoDBOutcome(t, err)

			continue
		}

		matched := []string{}
		for _, event := range out.Events {
			matched = append(matched, aws.ToString(event.Message))
		}

		got[pattern] = matched
	}

	_, tooLongErr := client.FilterLogEvents(t.Context(), &cloudwatchlogs.FilterLogEventsInput{
		LogGroupName:  aws.String(group),
		FilterPattern: aws.String(strings.Repeat("a", 1025)),
	})
	got["1025 characters"] = dynamoDBOutcome(t, tooLongErr)

	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name(), got)
}
