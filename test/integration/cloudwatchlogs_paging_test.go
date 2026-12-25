//go:build integration

package integration

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs/types"
	"github.com/sivchari/golden"
)

// maxReadPages bounds a pagination loop, so that a token which never ends it
// fails the test instead of hanging it.
const maxReadPages = 20

// eventReading is what a pagination loop saw.
type eventReading struct {
	Pages []string
	// Ended reports whether the loop ended as documented.
	Ended bool
}

func TestCloudWatchLogs_GetLogEventsPaging(t *testing.T) {
	client := newCloudWatchLogsClient(t)
	group := "test-get-log-events-paging"
	createPagingLogGroup(t, client, group)
	createPagingLogStreams(t, client, group, []string{"events", "empty"}, nil)

	// The second and third events share a timestamp, so that a page boundary
	// falls between events only their order of arrival separates.
	start := time.Now().UnixMilli()
	putPagingEvents(t, client, group, "events", start, []int64{0, 1, 1, 2, 3}, "e")

	input := cloudwatchlogs.GetLogEventsInput{LogGroupName: aws.String(group), LogStreamName: aws.String("events")}

	fromHead := input
	fromHead.StartFromHead = aws.Bool(true)
	fromHead.Limit = aws.Int32(2)

	fromTail := input
	fromTail.Limit = aws.Int32(2)

	wholeStream := input
	wholeStream.StartFromHead = aws.Bool(true)
	wholeStream.Limit = aws.Int32(5)

	forward, forwardEnd := readForward(t, client, fromHead, nil)
	backward := readBackward(t, client, fromTail)
	exact, exactEnd := readForward(t, client, wholeStream, nil)

	putPagingEvents(t, client, group, "events", start, []int64{4}, "late-")

	resumed, _ := readForward(t, client, fromHead, forwardEnd)
	afterExact, _ := readForward(t, client, wholeStream, exactEnd)

	empty := input
	empty.LogStreamName = aws.String("empty")
	empty.StartFromHead = aws.Bool(true)

	emptyRead, emptyEnd := readForward(t, client, empty, nil)

	putPagingEvents(t, client, group, "empty", start, []int64{0}, "first-")

	filled, _ := readForward(t, client, empty, emptyEnd)

	golden.New(t).Assert(t.Name(), map[string]eventReading{
		"forward":              forward,
		"backward":             backward,
		"exactPage":            exact,
		"afterTokenNewEvent":   resumed,
		"afterExactPage":       afterExact,
		"emptyStream":          emptyRead,
		"emptyStreamThenAdded": filled,
	})

	for name, mutate := range map[string]func(*cloudwatchlogs.GetLogEventsInput){
		"limit 0":     func(in *cloudwatchlogs.GetLogEventsInput) { in.Limit = aws.Int32(0) },
		"limit 10001": func(in *cloudwatchlogs.GetLogEventsInput) { in.Limit = aws.Int32(10001) },
		"bad token":   func(in *cloudwatchlogs.GetLogEventsInput) { in.NextToken = aws.String("not-a-token") },
	} {
		t.Run(name, func(t *testing.T) {
			invalid := input
			mutate(&invalid)

			_, err := client.GetLogEvents(t.Context(), &invalid)
			assertAPIErrorCode(t, err, "InvalidParameterException")
		})
	}
}

func TestCloudWatchLogs_FilterLogEventsPaging(t *testing.T) {
	client := newCloudWatchLogsClient(t)
	group := "test-filter-log-events-paging"
	createPagingLogGroup(t, client, group)
	createPagingLogStreams(t, client, group, []string{"a", "b"}, nil)

	start := time.Now().UnixMilli()
	putPagingEvents(t, client, group, "b", start, []int64{0, 1, 3}, "b")
	putPagingEvents(t, client, group, "a", start, []int64{1, 2}, "a")

	input := cloudwatchlogs.FilterLogEventsInput{LogGroupName: aws.String(group)}

	readings := map[string]eventReading{}

	for name, limit := range map[string]int32{"pagesOfTwo": 2, "oneMoreThanPage": 4, "exactPage": 5} {
		paged := input
		paged.Limit = aws.Int32(limit)
		readings[name] = readFiltered(t, client, &paged)
	}

	filtered := input
	filtered.Limit = aws.Int32(2)
	filtered.FilterPattern = aws.String("b")
	readings["filtered"] = readFiltered(t, client, &filtered)

	golden.New(t).Assert(t.Name(), readings)

	for name, mutate := range map[string]func(*cloudwatchlogs.FilterLogEventsInput){
		"limit 0":     func(in *cloudwatchlogs.FilterLogEventsInput) { in.Limit = aws.Int32(0) },
		"limit 10001": func(in *cloudwatchlogs.FilterLogEventsInput) { in.Limit = aws.Int32(10001) },
		"bad token":   func(in *cloudwatchlogs.FilterLogEventsInput) { in.NextToken = aws.String("not-a-token") },
	} {
		t.Run(name, func(t *testing.T) {
			invalid := input
			mutate(&invalid)

			_, err := client.FilterLogEvents(t.Context(), &invalid)
			assertAPIErrorCode(t, err, "InvalidParameterException")
		})
	}
}

func TestCloudWatchLogs_LogEventsDefaultPage(t *testing.T) {
	const defaultPage = 10000

	client := newCloudWatchLogsClient(t)
	group := "test-log-events-default-page"
	createPagingLogGroup(t, client, group)
	createPagingLogStreams(t, client, group, []string{"events"}, nil)

	start := time.Now().UnixMilli()
	putPagingEvents(t, client, group, "events", start, make([]int64, defaultPage), "e")
	putPagingEvents(t, client, group, "events", start, []int64{1}, "last-")

	got, err := client.GetLogEvents(t.Context(), &cloudwatchlogs.GetLogEventsInput{
		LogGroupName:  aws.String(group),
		LogStreamName: aws.String("events"),
		StartFromHead: aws.Bool(true),
	})
	if err != nil {
		t.Fatal(err)
	}

	var filteredPages []int

	paginator := cloudwatchlogs.NewFilterLogEventsPaginator(client, &cloudwatchlogs.FilterLogEventsInput{
		LogGroupName: aws.String(group),
	})
	for paginator.HasMorePages() && len(filteredPages) < maxReadPages {
		page, err := paginator.NextPage(t.Context())
		if err != nil {
			t.Fatal(err)
		}

		filteredPages = append(filteredPages, len(page.Events))
	}

	golden.New(t).Assert(t.Name(), map[string]any{
		"getLogEventsFirstPage": len(got.Events),
		"filterLogEventsPages":  filteredPages,
	})
}

// putPagingEvents puts one event at each offset from start, named by prefix
// and its position.
func putPagingEvents(
	t *testing.T, client *cloudwatchlogs.Client, group, stream string, start int64, offsets []int64, prefix string,
) {
	t.Helper()

	events := make([]types.InputLogEvent, 0, len(offsets))
	for i, offset := range offsets {
		events = append(events, types.InputLogEvent{
			Timestamp: aws.Int64(start + offset),
			Message:   aws.String(fmt.Sprintf("%s%d", prefix, i+1)),
		})
	}

	_, err := client.PutLogEvents(t.Context(), &cloudwatchlogs.PutLogEventsInput{
		LogGroupName:  aws.String(group),
		LogStreamName: aws.String(stream),
		LogEvents:     events,
	})
	if err != nil {
		t.Fatal(err)
	}
}

// readForward follows nextForwardToken until the token passed in comes back,
// and returns that token too.
func readForward(
	t *testing.T, client *cloudwatchlogs.Client, input cloudwatchlogs.GetLogEventsInput, token *string,
) (eventReading, *string) {
	t.Helper()

	var reading eventReading

	for range maxReadPages {
		input.NextToken = token

		out, err := client.GetLogEvents(t.Context(), &input)
		if err != nil {
			t.Fatal(err)
		}

		reading.Pages = append(reading.Pages, outputMessages(out.Events))

		if aws.ToString(out.NextForwardToken) == aws.ToString(token) {
			reading.Ended = true

			return reading, token
		}

		token = out.NextForwardToken
	}

	return reading, token
}

// readBackward follows nextBackwardToken until the token passed in comes back.
func readBackward(
	t *testing.T, client *cloudwatchlogs.Client, input cloudwatchlogs.GetLogEventsInput,
) eventReading {
	t.Helper()

	var reading eventReading

	for range maxReadPages {
		out, err := client.GetLogEvents(t.Context(), &input)
		if err != nil {
			t.Fatal(err)
		}

		reading.Pages = append(reading.Pages, outputMessages(out.Events))

		if aws.ToString(out.NextBackwardToken) == aws.ToString(input.NextToken) {
			reading.Ended = true

			return reading
		}

		input.NextToken = out.NextBackwardToken
	}

	return reading
}

// readFiltered follows the FilterLogEvents tokens until none comes back.
func readFiltered(
	t *testing.T, client *cloudwatchlogs.Client, input *cloudwatchlogs.FilterLogEventsInput,
) eventReading {
	t.Helper()

	var reading eventReading

	paginator := cloudwatchlogs.NewFilterLogEventsPaginator(client, input)
	for paginator.HasMorePages() && len(reading.Pages) < maxReadPages {
		out, err := paginator.NextPage(t.Context())
		if err != nil {
			t.Fatal(err)
		}

		messages := make([]string, 0, len(out.Events))
		for _, event := range out.Events {
			messages = append(messages, aws.ToString(event.LogStreamName)+":"+aws.ToString(event.Message))
		}

		reading.Pages = append(reading.Pages, strings.Join(messages, ","))
	}

	reading.Ended = !paginator.HasMorePages()

	return reading
}

func outputMessages(events []types.OutputLogEvent) string {
	messages := make([]string, 0, len(events))
	for _, event := range events {
		messages = append(messages, aws.ToString(event.Message))
	}

	return strings.Join(messages, ",")
}
