//go:build integration

package integration

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs/types"
	"github.com/aws/smithy-go/middleware"
	"github.com/aws/smithy-go/private/requestcompression"
	smithyhttp "github.com/aws/smithy-go/transport/http"
	"github.com/sivchari/golden"
)

// putOutcome is what a PutLogEvents request answered.
type putOutcome struct {
	Outcome  string
	Rejected *types.RejectedLogEventsInfo
}

// logEvent returns an event that happened age ago.
func logEvent(message string, age time.Duration) types.InputLogEvent {
	return types.InputLogEvent{
		Message:   aws.String(message),
		Timestamp: aws.Int64(time.Now().Add(-age).UnixMilli()),
	}
}

// putBatch puts the events and returns the answer.
func putBatch(t *testing.T, client *cloudwatchlogs.Client, group, stream string, events []types.InputLogEvent) putOutcome {
	t.Helper()

	out, err := client.PutLogEvents(t.Context(), &cloudwatchlogs.PutLogEventsInput{
		LogGroupName:  aws.String(group),
		LogStreamName: aws.String(stream),
		LogEvents:     events,
	})

	outcome := putOutcome{Outcome: dynamoDBOutcome(t, err)}
	if out != nil {
		outcome.Rejected = out.RejectedLogEventsInfo
	}

	return outcome
}

// storedMessages returns the messages of the stream from its head.
func storedMessages(t *testing.T, client *cloudwatchlogs.Client, group, stream string) []string {
	t.Helper()

	out, err := client.GetLogEvents(t.Context(), &cloudwatchlogs.GetLogEventsInput{
		LogGroupName:  aws.String(group),
		LogStreamName: aws.String(stream),
		StartFromHead: aws.Bool(true),
	})
	if err != nil {
		t.Fatal(err)
	}

	messages := make([]string, len(out.Events))
	for i, event := range out.Events {
		messages[i] = aws.ToString(event.Message)
	}

	return messages
}

func TestCloudWatchLogs_PutLogEventsLimits(t *testing.T) {
	client := newCloudWatchLogsClient(t)
	group, stream := "test-put-log-events-limits", "events"
	createPagingLogGroup(t, client, group)
	createPagingLogStreams(t, client, group, []string{stream}, nil)

	const day = 24 * time.Hour

	put := func(events ...types.InputLogEvent) putOutcome {
		return putBatch(t, client, group, stream, events)
	}

	tooMany := slices.Repeat([]types.InputLogEvent{logEvent("a", 0)}, 10001)

	outcomes := map[string]putOutcome{
		"noEvents":      put([]types.InputLogEvent{}...),
		"tooManyEvents": put(tooMany...),
		"tooManyBytes":  put(logEvent(strings.Repeat("a", 1<<20), 0)),
		"outOfOrder":    put(logEvent("later", 0), logEvent("earlier", time.Minute)),
		"emptyMessage":  put(logEvent("", 0)),
		"moreThanADay":  put(logEvent("first", 25*time.Hour), logEvent("last", 0)),
		"rejected":      put(logEvent("too old", 15*day), logEvent("kept", time.Minute), logEvent("too new", -3*time.Hour)),
		"allTooNew":     put(logEvent("too new", -3*time.Hour)),
	}

	if _, err := client.PutRetentionPolicy(t.Context(), &cloudwatchlogs.PutRetentionPolicyInput{
		LogGroupName:    aws.String(group),
		RetentionInDays: aws.Int32(1),
	}); err != nil {
		t.Fatal(err)
	}

	outcomes["expired"] = put(logEvent("too old as well", 15*day), logEvent("expired", 2*day), logEvent("within retention", 0))

	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name(), map[string]any{
		"outcomes": outcomes,
		"stored":   storedMessages(t, client, group, stream),
	})
}

func TestCloudWatchLogs_PutLogEventsCompressed(t *testing.T) {
	// The CloudWatch agent compresses PutLogEvents with this middleware.
	var contentEncoding string

	compressing := cloudwatchlogs.NewFromConfig(awsConfig(t), func(o *cloudwatchlogs.Options) {
		o.BaseEndpoint = aws.String(testEndpoint())
		o.APIOptions = append(o.APIOptions, func(stack *middleware.Stack) error {
			return requestcompression.AddRequestCompression(stack, false, 0, []string{"gzip"})
		}, func(stack *middleware.Stack) error {
			return stack.Finalize.Add(middleware.FinalizeMiddlewareFunc("recordContentEncoding", func(
				ctx context.Context, in middleware.FinalizeInput, next middleware.FinalizeHandler,
			) (middleware.FinalizeOutput, middleware.Metadata, error) {
				if request, ok := in.Request.(*smithyhttp.Request); ok {
					contentEncoding = request.Header.Get("Content-Encoding")
				}

				return next.HandleFinalize(ctx, in)
			}), middleware.After)
		})
	})

	client := newCloudWatchLogsClient(t)
	group, stream := "test-put-log-events-compressed", "events"
	createPagingLogGroup(t, client, group)
	createPagingLogStreams(t, client, group, []string{stream}, nil)

	outcome := putBatch(t, compressing, group, stream, []types.InputLogEvent{logEvent("compressed", 0)})

	golden.New(t).Assert(t.Name(), map[string]any{
		"contentEncoding": contentEncoding,
		"put":             outcome,
		"stored":          storedMessages(t, client, group, stream),
	})
}

func TestCloudWatchLogs_LogGroupIdentifier(t *testing.T) {
	client := newCloudWatchLogsClient(t)
	group, stream := "test-log-group-identifier", "events"
	createPagingLogGroup(t, client, group)
	createPagingLogStreams(t, client, group, []string{stream}, []string{stream})

	described, err := client.DescribeLogGroups(t.Context(), &cloudwatchlogs.DescribeLogGroupsInput{
		LogGroupNamePrefix: aws.String(group),
	})
	if err != nil || len(described.LogGroups) != 1 {
		t.Fatalf("failed to describe the log group: %v", err)
	}

	arn := aws.ToString(described.LogGroups[0].Arn)
	logGroupARN := aws.ToString(described.LogGroups[0].LogGroupArn)

	got, getErr := client.GetLogEvents(t.Context(), &cloudwatchlogs.GetLogEventsInput{
		LogGroupIdentifier: aws.String(logGroupARN),
		LogStreamName:      aws.String(stream),
	})

	filtered, filterErr := client.FilterLogEvents(t.Context(), &cloudwatchlogs.FilterLogEventsInput{
		LogGroupIdentifier: aws.String(arn),
	})

	streams, streamsErr := client.DescribeLogStreams(t.Context(), &cloudwatchlogs.DescribeLogStreamsInput{
		LogGroupIdentifier: aws.String(logGroupARN),
	})

	_, bothErr := client.GetLogEvents(t.Context(), &cloudwatchlogs.GetLogEventsInput{
		LogGroupName:       aws.String(group),
		LogGroupIdentifier: aws.String(logGroupARN),
		LogStreamName:      aws.String(stream),
	})

	byName, byNameErr := client.GetLogEvents(t.Context(), &cloudwatchlogs.GetLogEventsInput{
		LogGroupIdentifier: aws.String(group),
		LogStreamName:      aws.String(stream),
	})

	_, neitherErr := client.GetLogEvents(t.Context(), &cloudwatchlogs.GetLogEventsInput{
		LogStreamName: aws.String(stream),
	})

	if getErr != nil || filterErr != nil || streamsErr != nil || byNameErr != nil {
		t.Fatal(getErr, filterErr, streamsErr, byNameErr)
	}

	golden.New(t).Assert(t.Name(), map[string]any{
		"nameAsIdentifier":             len(byName.Events),
		"arnIsLogGroupArnWithWildcard": arn == logGroupARN+":*",
		"logGroupArnNamesTheGroup":     strings.HasSuffix(logGroupARN, ":log-group:"+group),
		"getLogEvents":                 len(got.Events),
		"filterLogEvents":              len(filtered.Events),
		"describeLogStreams":           len(streams.LogStreams),
		"nameAndIdentifier":            dynamoDBOutcome(t, bothErr),
		"neither":                      dynamoDBOutcome(t, neitherErr),
	})
}

func TestCloudWatchLogs_RefusedReads(t *testing.T) {
	client := newCloudWatchLogsClient(t)
	group := "test-refused-reads"
	createPagingLogGroup(t, client, group)

	describeGroups := func(input cloudwatchlogs.DescribeLogGroupsInput) string {
		_, err := client.DescribeLogGroups(t.Context(), &input)

		return dynamoDBOutcome(t, err)
	}

	describeStreams := func(input cloudwatchlogs.DescribeLogStreamsInput) string {
		input.LogGroupName = aws.String(group)
		_, err := client.DescribeLogStreams(t.Context(), &input)

		return dynamoDBOutcome(t, err)
	}

	filter := func(input cloudwatchlogs.FilterLogEventsInput) string {
		input.LogGroupName = aws.String(group)
		_, err := client.FilterLogEvents(t.Context(), &input)

		return dynamoDBOutcome(t, err)
	}

	golden.New(t).Assert(t.Name(), map[string]string{
		"groupLimit":  describeGroups(cloudwatchlogs.DescribeLogGroupsInput{Limit: aws.Int32(51)}),
		"streamLimit": describeStreams(cloudwatchlogs.DescribeLogStreamsInput{Limit: aws.Int32(0)}),
		"prefixAndPattern": describeGroups(cloudwatchlogs.DescribeLogGroupsInput{
			LogGroupNamePrefix:  aws.String(group),
			LogGroupNamePattern: aws.String(group),
		}),
		"pattern": describeGroups(cloudwatchlogs.DescribeLogGroupsInput{LogGroupNamePattern: aws.String("a*")}),
		"eventTimeWithPrefix": describeStreams(cloudwatchlogs.DescribeLogStreamsInput{
			OrderBy:             types.OrderByLastEventTime,
			LogStreamNamePrefix: aws.String("e"),
		}),
		"unknownOrder": describeStreams(cloudwatchlogs.DescribeLogStreamsInput{OrderBy: "CreationTime"}),
		"namesAndPrefix": filter(cloudwatchlogs.FilterLogEventsInput{
			LogStreamNames:      []string{"events"},
			LogStreamNamePrefix: aws.String("e"),
		}),
		"negativeStart": filter(cloudwatchlogs.FilterLogEventsInput{StartTime: aws.Int64(-1)}),
		"negativeEnd":   filter(cloudwatchlogs.FilterLogEventsInput{EndTime: aws.Int64(-1)}),
		"longPrefix": describeGroups(cloudwatchlogs.DescribeLogGroupsInput{
			LogGroupNamePrefix: aws.String(strings.Repeat("a", 513)),
		}),
		"noIdentifiers": describeGroups(cloudwatchlogs.DescribeLogGroupsInput{LogGroupIdentifiers: []string{}}),
		"tooManyIdentifiers": describeGroups(cloudwatchlogs.DescribeLogGroupsInput{
			LogGroupIdentifiers: slices.Repeat([]string{group}, 51),
		}),
		"identifiersWithPrefix": describeGroups(cloudwatchlogs.DescribeLogGroupsInput{
			LogGroupIdentifiers: []string{group},
			LogGroupNamePrefix:  aws.String(group),
		}),
		"noStreamNames": filter(cloudwatchlogs.FilterLogEventsInput{LogStreamNames: []string{}}),
		"tooManyStreamNames": filter(cloudwatchlogs.FilterLogEventsInput{
			LogStreamNames: slices.Repeat([]string{"events"}, 101),
		}),
		"longPattern": describeGroups(cloudwatchlogs.DescribeLogGroupsInput{
			LogGroupNamePattern: aws.String(strings.Repeat("a", 513)),
		}),
		// The last values that are not refused.
		"hundredStreamNames": filter(cloudwatchlogs.FilterLogEventsInput{
			LogStreamNames: slices.Repeat([]string{"events"}, 100),
		}),
		"epochTimes": filter(cloudwatchlogs.FilterLogEventsInput{StartTime: aws.Int64(0), EndTime: aws.Int64(0)}),
		"nameOrderWithPrefix": describeStreams(cloudwatchlogs.DescribeLogStreamsInput{
			OrderBy:             types.OrderByLogStreamName,
			LogStreamNamePrefix: aws.String("e"),
		}),
	})
}

func TestCloudWatchLogs_DescribeLogGroupsByPatternAndIdentifier(t *testing.T) {
	client := newCloudWatchLogsClient(t)
	first, second := "test-by-pattern/one", "test-by-pattern/two"
	createStandardLogGroup(t, client, first)

	if _, err := client.CreateLogGroup(t.Context(), &cloudwatchlogs.CreateLogGroupInput{
		LogGroupName:  aws.String(second),
		LogGroupClass: types.LogGroupClassInfrequentAccess,
	}); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteLogGroup(context.Background(), &cloudwatchlogs.DeleteLogGroupInput{LogGroupName: aws.String(second)})
	})

	byClass, err := client.DescribeLogGroups(t.Context(), &cloudwatchlogs.DescribeLogGroupsInput{
		LogGroupNamePrefix: aws.String("test-by-pattern/"),
		LogGroupClass:      types.LogGroupClassInfrequentAccess,
	})
	if err != nil {
		t.Fatal(err)
	}

	byPattern, err := client.DescribeLogGroups(t.Context(), &cloudwatchlogs.DescribeLogGroupsInput{
		LogGroupNamePattern: aws.String("by-pattern/"),
	})
	if err != nil {
		t.Fatal(err)
	}

	byIdentifier, err := client.DescribeLogGroups(t.Context(), &cloudwatchlogs.DescribeLogGroupsInput{
		LogGroupIdentifiers: []string{second},
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("Arn", "LogGroupArn", "CreationTime", "ResultMetadata")).Assert(t.Name(), map[string]any{
		"byPattern":    byPattern.LogGroups,
		"byIdentifier": byIdentifier.LogGroups,
		"byClass":      logGroupNames(byClass.LogGroups),
		// The golden ignores LogGroupArn, so its absence is recorded here.
		"byPatternNamesNoLogGroupArn": !slices.ContainsFunc(byPattern.LogGroups, func(group types.LogGroup) bool {
			return group.LogGroupArn != nil
		}),
	})
}
