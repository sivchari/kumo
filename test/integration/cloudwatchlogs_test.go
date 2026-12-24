//go:build integration

package integration

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs/types"
	"github.com/sivchari/golden"
)

func newCloudWatchLogsClient(t *testing.T) *cloudwatchlogs.Client {
	t.Helper()

	return cloudwatchlogs.NewFromConfig(awsConfig(t), func(o *cloudwatchlogs.Options) {
		o.BaseEndpoint = aws.String(testEndpoint())
	})
}

func TestCloudWatchLogs_CreateAndDeleteLogGroup(t *testing.T) {
	client := newCloudWatchLogsClient(t)
	ctx := t.Context()
	logGroupName := "test-create-delete-log-group"

	// Create log group
	_, err := client.CreateLogGroup(ctx, &cloudwatchlogs.CreateLogGroupInput{
		LogGroupName: aws.String(logGroupName),
	})
	if err != nil {
		t.Fatal(err)
	}

	// Verify log group exists
	descResult, err := client.DescribeLogGroups(ctx, &cloudwatchlogs.DescribeLogGroupsInput{
		LogGroupNamePrefix: aws.String(logGroupName),
	})
	if err != nil {
		t.Fatal(err)
	}

	found := false
	for _, lg := range descResult.LogGroups {
		if *lg.LogGroupName == logGroupName {
			found = true

			break
		}
	}

	if !found {
		t.Error("created log group not found in describe result")
	}

	// Delete log group
	_, err = client.DeleteLogGroup(ctx, &cloudwatchlogs.DeleteLogGroupInput{
		LogGroupName: aws.String(logGroupName),
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestCloudWatchLogs_CreateAndDeleteLogStream(t *testing.T) {
	client := newCloudWatchLogsClient(t)
	ctx := t.Context()
	logGroupName := "test-log-stream-group"
	logStreamName := "test-log-stream"

	// Create log group
	_, err := client.CreateLogGroup(ctx, &cloudwatchlogs.CreateLogGroupInput{
		LogGroupName: aws.String(logGroupName),
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteLogStream(context.Background(), &cloudwatchlogs.DeleteLogStreamInput{
			LogGroupName:  aws.String(logGroupName),
			LogStreamName: aws.String(logStreamName),
		})
		_, _ = client.DeleteLogGroup(context.Background(), &cloudwatchlogs.DeleteLogGroupInput{
			LogGroupName: aws.String(logGroupName),
		})
	})

	// Create log stream
	_, err = client.CreateLogStream(ctx, &cloudwatchlogs.CreateLogStreamInput{
		LogGroupName:  aws.String(logGroupName),
		LogStreamName: aws.String(logStreamName),
	})
	if err != nil {
		t.Fatal(err)
	}

	// Verify log stream exists
	descResult, err := client.DescribeLogStreams(ctx, &cloudwatchlogs.DescribeLogStreamsInput{
		LogGroupName:        aws.String(logGroupName),
		LogStreamNamePrefix: aws.String(logStreamName),
	})
	if err != nil {
		t.Fatal(err)
	}

	found := false
	for _, ls := range descResult.LogStreams {
		if *ls.LogStreamName == logStreamName {
			found = true

			break
		}
	}

	if !found {
		t.Error("created log stream not found in describe result")
	}

	// Delete log stream
	_, err = client.DeleteLogStream(ctx, &cloudwatchlogs.DeleteLogStreamInput{
		LogGroupName:  aws.String(logGroupName),
		LogStreamName: aws.String(logStreamName),
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestCloudWatchLogs_PutAndGetLogEvents(t *testing.T) {
	client := newCloudWatchLogsClient(t)
	ctx := t.Context()
	logGroupName := "test-put-get-events-group"
	logStreamName := "test-put-get-events-stream"

	// Create log group
	_, err := client.CreateLogGroup(ctx, &cloudwatchlogs.CreateLogGroupInput{
		LogGroupName: aws.String(logGroupName),
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteLogStream(context.Background(), &cloudwatchlogs.DeleteLogStreamInput{
			LogGroupName:  aws.String(logGroupName),
			LogStreamName: aws.String(logStreamName),
		})
		_, _ = client.DeleteLogGroup(context.Background(), &cloudwatchlogs.DeleteLogGroupInput{
			LogGroupName: aws.String(logGroupName),
		})
	})

	// Create log stream
	_, err = client.CreateLogStream(ctx, &cloudwatchlogs.CreateLogStreamInput{
		LogGroupName:  aws.String(logGroupName),
		LogStreamName: aws.String(logStreamName),
	})
	if err != nil {
		t.Fatal(err)
	}

	// Put log events
	now := time.Now().UnixMilli()
	_, err = client.PutLogEvents(ctx, &cloudwatchlogs.PutLogEventsInput{
		LogGroupName:  aws.String(logGroupName),
		LogStreamName: aws.String(logStreamName),
		LogEvents: []types.InputLogEvent{
			{
				Timestamp: aws.Int64(now),
				Message:   aws.String("Test message 1"),
			},
			{
				Timestamp: aws.Int64(now + 1000),
				Message:   aws.String("Test message 2"),
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Get log events
	getResult, err := client.GetLogEvents(ctx, &cloudwatchlogs.GetLogEventsInput{
		LogGroupName:  aws.String(logGroupName),
		LogStreamName: aws.String(logStreamName),
		StartFromHead: aws.Bool(true),
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("Timestamp", "IngestionTime", "NextBackwardToken", "NextForwardToken", "ResultMetadata")).Assert(t.Name(), getResult)
}

func TestCloudWatchLogs_FilterLogEvents(t *testing.T) {
	client := newCloudWatchLogsClient(t)
	ctx := t.Context()
	logGroupName := "test-filter-events-group"
	logStreamName := "test-filter-events-stream"

	// Create log group
	_, err := client.CreateLogGroup(ctx, &cloudwatchlogs.CreateLogGroupInput{
		LogGroupName: aws.String(logGroupName),
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteLogStream(context.Background(), &cloudwatchlogs.DeleteLogStreamInput{
			LogGroupName:  aws.String(logGroupName),
			LogStreamName: aws.String(logStreamName),
		})
		_, _ = client.DeleteLogGroup(context.Background(), &cloudwatchlogs.DeleteLogGroupInput{
			LogGroupName: aws.String(logGroupName),
		})
	})

	// Create log stream
	_, err = client.CreateLogStream(ctx, &cloudwatchlogs.CreateLogStreamInput{
		LogGroupName:  aws.String(logGroupName),
		LogStreamName: aws.String(logStreamName),
	})
	if err != nil {
		t.Fatal(err)
	}

	// Put log events
	now := time.Now().UnixMilli()
	_, err = client.PutLogEvents(ctx, &cloudwatchlogs.PutLogEventsInput{
		LogGroupName:  aws.String(logGroupName),
		LogStreamName: aws.String(logStreamName),
		LogEvents: []types.InputLogEvent{
			{
				Timestamp: aws.Int64(now),
				Message:   aws.String("ERROR: Something went wrong"),
			},
			{
				Timestamp: aws.Int64(now + 1000),
				Message:   aws.String("INFO: All is well"),
			},
			{
				Timestamp: aws.Int64(now + 2000),
				Message:   aws.String("ERROR: Another error occurred"),
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Filter log events for ERROR
	filterResult, err := client.FilterLogEvents(ctx, &cloudwatchlogs.FilterLogEventsInput{
		LogGroupName:  aws.String(logGroupName),
		FilterPattern: aws.String("ERROR"),
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("Timestamp", "IngestionTime", "EventId", "ResultMetadata")).Assert(t.Name(), filterResult)
}

func TestCloudWatchLogs_DescribeLogGroups(t *testing.T) {
	client := newCloudWatchLogsClient(t)
	ctx := t.Context()
	logGroupPrefix := "test-describe-groups-"
	logGroupName1 := logGroupPrefix + "alpha"
	logGroupName2 := logGroupPrefix + "beta"

	// Create log groups
	_, err := client.CreateLogGroup(ctx, &cloudwatchlogs.CreateLogGroupInput{
		LogGroupName: aws.String(logGroupName1),
	})
	if err != nil {
		t.Fatal(err)
	}

	_, err = client.CreateLogGroup(ctx, &cloudwatchlogs.CreateLogGroupInput{
		LogGroupName: aws.String(logGroupName2),
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteLogGroup(context.Background(), &cloudwatchlogs.DeleteLogGroupInput{
			LogGroupName: aws.String(logGroupName1),
		})
		_, _ = client.DeleteLogGroup(context.Background(), &cloudwatchlogs.DeleteLogGroupInput{
			LogGroupName: aws.String(logGroupName2),
		})
	})

	// Describe log groups with prefix
	descResult, err := client.DescribeLogGroups(ctx, &cloudwatchlogs.DescribeLogGroupsInput{
		LogGroupNamePrefix: aws.String(logGroupPrefix),
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("Arn", "LogGroupArn", "CreationTime", "ResultMetadata")).Assert(t.Name(), descResult)
}

func TestCloudWatchLogs_DescribeLogStreams(t *testing.T) {
	client := newCloudWatchLogsClient(t)
	ctx := t.Context()
	logGroupName := "test-describe-streams-group"
	logStreamPrefix := "test-stream-"
	logStreamName1 := logStreamPrefix + "alpha"
	logStreamName2 := logStreamPrefix + "beta"

	// Create log group
	_, err := client.CreateLogGroup(ctx, &cloudwatchlogs.CreateLogGroupInput{
		LogGroupName: aws.String(logGroupName),
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteLogStream(context.Background(), &cloudwatchlogs.DeleteLogStreamInput{
			LogGroupName:  aws.String(logGroupName),
			LogStreamName: aws.String(logStreamName1),
		})
		_, _ = client.DeleteLogStream(context.Background(), &cloudwatchlogs.DeleteLogStreamInput{
			LogGroupName:  aws.String(logGroupName),
			LogStreamName: aws.String(logStreamName2),
		})
		_, _ = client.DeleteLogGroup(context.Background(), &cloudwatchlogs.DeleteLogGroupInput{
			LogGroupName: aws.String(logGroupName),
		})
	})

	// Create log streams
	_, err = client.CreateLogStream(ctx, &cloudwatchlogs.CreateLogStreamInput{
		LogGroupName:  aws.String(logGroupName),
		LogStreamName: aws.String(logStreamName1),
	})
	if err != nil {
		t.Fatal(err)
	}

	_, err = client.CreateLogStream(ctx, &cloudwatchlogs.CreateLogStreamInput{
		LogGroupName:  aws.String(logGroupName),
		LogStreamName: aws.String(logStreamName2),
	})
	if err != nil {
		t.Fatal(err)
	}

	// Describe log streams with prefix
	descResult, err := client.DescribeLogStreams(ctx, &cloudwatchlogs.DescribeLogStreamsInput{
		LogGroupName:        aws.String(logGroupName),
		LogStreamNamePrefix: aws.String(logStreamPrefix),
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("Arn", "CreationTime", "FirstEventTimestamp", "LastEventTimestamp", "LastIngestionTime", "UploadSequenceToken", "ResultMetadata")).Assert(t.Name(), descResult)
}

func TestCloudWatchLogs_RetentionPolicy(t *testing.T) {
	client := newCloudWatchLogsClient(t)
	ctx := t.Context()
	groupName := "/test/retention-policy"

	if _, err := client.CreateLogGroup(ctx, &cloudwatchlogs.CreateLogGroupInput{
		LogGroupName: aws.String(groupName),
	}); err != nil {
		t.Fatalf("CreateLogGroup: %v", err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteLogGroup(context.Background(), &cloudwatchlogs.DeleteLogGroupInput{
			LogGroupName: aws.String(groupName),
		})
	})

	descBefore, err := client.DescribeLogGroups(ctx, &cloudwatchlogs.DescribeLogGroupsInput{
		LogGroupNamePrefix: aws.String(groupName),
	})
	if err != nil {
		t.Fatal(err)
	}

	if got := descBefore.LogGroups[0].RetentionInDays; got != nil {
		t.Errorf("default RetentionInDays = %d, want nil", *got)
	}

	if _, err := client.PutRetentionPolicy(ctx, &cloudwatchlogs.PutRetentionPolicyInput{
		LogGroupName:    aws.String(groupName),
		RetentionInDays: aws.Int32(30),
	}); err != nil {
		t.Fatalf("PutRetentionPolicy: %v", err)
	}

	descAfter, err := client.DescribeLogGroups(ctx, &cloudwatchlogs.DescribeLogGroupsInput{
		LogGroupNamePrefix: aws.String(groupName),
	})
	if err != nil {
		t.Fatal(err)
	}

	if got := descAfter.LogGroups[0].RetentionInDays; got == nil || *got != 30 {
		t.Errorf("after Put, RetentionInDays = %v, want 30", got)
	}

	if _, err := client.DeleteRetentionPolicy(ctx, &cloudwatchlogs.DeleteRetentionPolicyInput{
		LogGroupName: aws.String(groupName),
	}); err != nil {
		t.Fatalf("DeleteRetentionPolicy: %v", err)
	}

	descCleared, err := client.DescribeLogGroups(ctx, &cloudwatchlogs.DescribeLogGroupsInput{
		LogGroupNamePrefix: aws.String(groupName),
	})
	if err != nil {
		t.Fatal(err)
	}

	if got := descCleared.LogGroups[0].RetentionInDays; got != nil {
		t.Errorf("after Delete, RetentionInDays = %d, want nil", *got)
	}
}

// createPagingLogGroup creates the log group and deletes it when the test ends.
func createPagingLogGroup(t *testing.T, client *cloudwatchlogs.Client, name string) {
	t.Helper()

	_, err := client.CreateLogGroup(t.Context(), &cloudwatchlogs.CreateLogGroupInput{LogGroupName: aws.String(name)})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteLogGroup(context.Background(), &cloudwatchlogs.DeleteLogGroupInput{
			LogGroupName: aws.String(name),
		})
	})
}

// createPagingLogStreams creates the streams and puts one event, one
// millisecond apart, into each of those named in withEvents.
func createPagingLogStreams(t *testing.T, client *cloudwatchlogs.Client, group string, names, withEvents []string) {
	t.Helper()

	for _, name := range names {
		_, err := client.CreateLogStream(t.Context(), &cloudwatchlogs.CreateLogStreamInput{
			LogGroupName:  aws.String(group),
			LogStreamName: aws.String(name),
		})
		if err != nil {
			t.Fatal(err)
		}
	}

	start := time.Now().UnixMilli()

	for i, name := range withEvents {
		_, err := client.PutLogEvents(t.Context(), &cloudwatchlogs.PutLogEventsInput{
			LogGroupName:  aws.String(group),
			LogStreamName: aws.String(name),
			LogEvents: []types.InputLogEvent{
				{Message: aws.String("event"), Timestamp: aws.Int64(start + int64(i))},
			},
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

// logStreamPages lists the group's streams two or fewer at a time.
func logStreamPages(
	client *cloudwatchlogs.Client, group string, orderBy types.OrderBy, descending bool, limit int32,
) listPageFunc {
	return func(t *testing.T, token *string) ([]string, *string) {
		t.Helper()

		out, err := client.DescribeLogStreams(t.Context(), &cloudwatchlogs.DescribeLogStreamsInput{
			LogGroupName: aws.String(group),
			OrderBy:      orderBy,
			Descending:   aws.Bool(descending),
			Limit:        aws.Int32(limit),
			NextToken:    token,
		})
		if err != nil {
			t.Fatal(err)
		}

		names := make([]string, 0, len(out.LogStreams))
		for _, stream := range out.LogStreams {
			names = append(names, aws.ToString(stream.LogStreamName))
		}

		return names, out.NextToken
	}
}

// Streams without events share the same last event time, and are then ordered
// by name.
func TestCloudWatchLogs_DescribeLogStreamsPagingOrder(t *testing.T) {
	client := newCloudWatchLogsClient(t)
	group := "test-paging-stream-order"
	createPagingLogGroup(t, client, group)
	createPagingLogStreams(t, client, group, []string{"f", "b", "d", "a", "e", "c"}, []string{"c", "e"})

	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name(), map[string]any{
		"ascending":  readPages(t, logStreamPages(client, group, types.OrderByLastEventTime, false, 1), nil),
		"descending": readPages(t, logStreamPages(client, group, types.OrderByLastEventTime, true, 1), nil),
	})
}

func TestCloudWatchLogs_ListPagingAfterDeletion(t *testing.T) {
	client := newCloudWatchLogsClient(t)
	names := []string{"a", "b", "c", "d", "e"}

	groups := make([]string, 0, len(names))
	for _, name := range names {
		group := "test-paging-group-after-deletion-" + name
		createPagingLogGroup(t, client, group)

		groups = append(groups, group)
	}

	groupOutcome := readOnAfterDeletion(t, func(t *testing.T, token *string) ([]string, *string) {
		t.Helper()

		out, err := client.DescribeLogGroups(t.Context(), &cloudwatchlogs.DescribeLogGroupsInput{
			LogGroupNamePrefix: aws.String("test-paging-group-after-deletion-"),
			Limit:              aws.Int32(1),
			NextToken:          token,
		})
		if err != nil {
			t.Fatal(err)
		}

		page := make([]string, 0, len(out.LogGroups))
		for _, group := range out.LogGroups {
			page = append(page, aws.ToString(group.LogGroupName))
		}

		return page, out.NextToken
	}, firstOfFollowing, groups, func(name string) error {
		_, err := client.DeleteLogGroup(t.Context(), &cloudwatchlogs.DeleteLogGroupInput{LogGroupName: aws.String(name)})

		return err
	})

	outcomes := map[string]any{"logGroups": groupOutcome}

	for _, orderBy := range []types.OrderBy{types.OrderByLogStreamName, types.OrderByLastEventTime} {
		for _, descending := range []bool{false, true} {
			key := fmt.Sprintf("%s descending=%t", orderBy, descending)
			group := fmt.Sprintf("test-paging-streams-%s-%t", orderBy, descending)
			createPagingLogGroup(t, client, group)
			createPagingLogStreams(t, client, group, names, []string{"b", "d"})

			outcomes[key] = readOnAfterDeletion(t, logStreamPages(client, group, orderBy, descending, 1),
				firstOfFollowing, names, func(name string) error {
					_, err := client.DeleteLogStream(t.Context(), &cloudwatchlogs.DeleteLogStreamInput{
						LogGroupName:  aws.String(group),
						LogStreamName: aws.String(name),
					})

					return err
				})
		}
	}

	golden.New(t).Assert(t.Name(), outcomes)
}
