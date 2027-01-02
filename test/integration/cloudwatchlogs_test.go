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

// describeLogGroups returns the groups of the first page for the prefix.
func describeLogGroups(t *testing.T, client *cloudwatchlogs.Client, prefix string) []types.LogGroup {
	t.Helper()

	out, err := client.DescribeLogGroups(t.Context(), &cloudwatchlogs.DescribeLogGroupsInput{
		LogGroupNamePrefix: aws.String(prefix),
	})
	if err != nil {
		t.Fatal(err)
	}

	return out.LogGroups
}

// describeLogStreams returns the streams of the first page of the group.
func describeLogStreams(t *testing.T, client *cloudwatchlogs.Client, group string) []types.LogStream {
	t.Helper()

	out, err := client.DescribeLogStreams(t.Context(), &cloudwatchlogs.DescribeLogStreamsInput{
		LogGroupName: aws.String(group),
	})
	if err != nil {
		t.Fatal(err)
	}

	return out.LogStreams
}

func logGroupNames(groups []types.LogGroup) []string {
	names := []string{}
	for _, group := range groups {
		names = append(names, aws.ToString(group.LogGroupName))
	}

	return names
}

// createStandardLogGroup is createPagingLogGroup with the class named: kumo
// describes a group created without one with none.
func createStandardLogGroup(t *testing.T, client *cloudwatchlogs.Client, name string) {
	t.Helper()

	if _, err := client.CreateLogGroup(t.Context(), &cloudwatchlogs.CreateLogGroupInput{
		LogGroupName:  aws.String(name),
		LogGroupClass: types.LogGroupClassStandard,
	}); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteLogGroup(context.Background(), &cloudwatchlogs.DeleteLogGroupInput{LogGroupName: aws.String(name)})
	})
}

func TestCloudWatchLogs_LogGroups(t *testing.T) {
	client := newCloudWatchLogsClient(t)
	prefix := "test-log-groups/"
	createStandardLogGroup(t, client, prefix+"alpha")
	createStandardLogGroup(t, client, prefix+"beta")
	createStandardLogGroup(t, client, "test-log-groups-elsewhere")

	_, duplicateErr := client.CreateLogGroup(t.Context(), &cloudwatchlogs.CreateLogGroupInput{
		LogGroupName: aws.String(prefix + "alpha"),
	})
	created := describeLogGroups(t, client, prefix)

	deleteAlpha := &cloudwatchlogs.DeleteLogGroupInput{LogGroupName: aws.String(prefix + "alpha")}
	if _, err := client.DeleteLogGroup(t.Context(), deleteAlpha); err != nil {
		t.Fatal(err)
	}

	_, missingErr := client.DeleteLogGroup(t.Context(), deleteAlpha)

	golden.New(t, golden.WithIgnoreFields("CreationTime")).Assert(t.Name(), map[string]any{
		"created":       created,
		"afterDelete":   logGroupNames(describeLogGroups(t, client, prefix)),
		"duplicate":     refusalFrom(t, duplicateErr),
		"deleteMissing": refusalFrom(t, missingErr),
	})
}

func TestCloudWatchLogs_RetentionPolicy(t *testing.T) {
	client := newCloudWatchLogsClient(t)
	group := "/test/retention-policy"
	createPagingLogGroup(t, client, group)

	retention := func() *int32 {
		groups := describeLogGroups(t, client, group)
		if len(groups) != 1 {
			t.Fatalf("log groups = %d, want 1", len(groups))
		}

		return groups[0].RetentionInDays
	}

	put := func(days int32) error {
		_, err := client.PutRetentionPolicy(t.Context(), &cloudwatchlogs.PutRetentionPolicyInput{
			LogGroupName:    aws.String(group),
			RetentionInDays: aws.Int32(days),
		})

		return err
	}

	outcomes := map[string]any{"default": retention(), "zeroDays": refusalFrom(t, put(0))}

	if err := put(30); err != nil {
		t.Fatal(err)
	}

	outcomes["put"] = retention()

	if _, err := client.DeleteRetentionPolicy(t.Context(), &cloudwatchlogs.DeleteRetentionPolicyInput{
		LogGroupName: aws.String(group),
	}); err != nil {
		t.Fatal(err)
	}

	outcomes["deleted"] = retention()

	golden.New(t).Assert(t.Name(), outcomes)
}

func TestCloudWatchLogs_PutAndGetLogEvents(t *testing.T) {
	client := newCloudWatchLogsClient(t)
	group, stream := "test-put-get-log-events", "events"
	createPagingLogGroup(t, client, group)
	createPagingLogStreams(t, client, group, []string{stream, "spare"}, nil)

	_, duplicateErr := client.CreateLogStream(t.Context(), &cloudwatchlogs.CreateLogStreamInput{
		LogGroupName:  aws.String(group),
		LogStreamName: aws.String(stream),
	})

	// The second batch holds the earlier events.
	start := time.Now().Add(-time.Minute).UnixMilli()
	before := time.Now().UnixMilli()
	putPagingEvents(t, client, group, stream, start, []int64{2000}, "late")
	putPagingEvents(t, client, group, stream, start, []int64{0, 1000}, "early")

	get := func(input cloudwatchlogs.GetLogEventsInput) string {
		input.LogGroupName, input.LogStreamName = aws.String(group), aws.String(stream)
		input.StartFromHead = aws.Bool(true)

		out, err := client.GetLogEvents(t.Context(), &input)
		if err != nil {
			t.Fatal(err)
		}

		return outputMessages(out.Events)
	}

	streams := describeLogStreams(t, client, group)
	for _, described := range streams {
		if aws.ToString(described.LogStreamName) != stream {
			continue
		}

		first, last := aws.ToInt64(described.FirstEventTimestamp), aws.ToInt64(described.LastEventTimestamp)
		if first != start || last != start+2000 {
			t.Errorf("event times = %d and %d, want %d and %d", first, last, start, start+2000)
		}

		if got := aws.ToInt64(described.LastIngestionTime); got < before {
			t.Errorf("LastIngestionTime = %d, want the time of PutLogEvents, not before %d", got, before)
		}
	}

	groups := describeLogGroups(t, client, group)
	if len(groups) != 1 || aws.ToInt64(groups[0].StoredBytes) <= 0 {
		t.Errorf("log groups = %+v, want one with storedBytes counted", groups)
	}

	_, missingErr := client.GetLogEvents(t.Context(), &cloudwatchlogs.GetLogEventsInput{
		LogGroupName: aws.String(group), LogStreamName: aws.String("missing"),
	})

	if _, err := client.DeleteLogStream(t.Context(), &cloudwatchlogs.DeleteLogStreamInput{
		LogGroupName: aws.String(group), LogStreamName: aws.String("spare"),
	}); err != nil {
		t.Fatal(err)
	}

	remaining := []string{}
	for _, described := range describeLogStreams(t, client, group) {
		remaining = append(remaining, aws.ToString(described.LogStreamName))
	}

	prefixed, err := client.DescribeLogStreams(t.Context(), &cloudwatchlogs.DescribeLogStreamsInput{
		LogGroupName: aws.String(group), LogStreamNamePrefix: aws.String("ev"),
	})
	if err != nil {
		t.Fatal(err)
	}

	withPrefix := []string{}
	for _, described := range prefixed.LogStreams {
		withPrefix = append(withPrefix, aws.ToString(described.LogStreamName))
	}

	golden.New(t, golden.WithIgnoreFields(
		"CreationTime", "FirstEventTimestamp", "LastEventTimestamp", "LastIngestionTime", "UploadSequenceToken",
	)).Assert(t.Name(), map[string]any{
		"withPrefix":      withPrefix,
		"events":          get(cloudwatchlogs.GetLogEventsInput{}),
		"sinceSecond":     get(cloudwatchlogs.GetLogEventsInput{StartTime: aws.Int64(start + 1000)}),
		"streams":         streams,
		"afterDelete":     remaining,
		"duplicateStream": refusalFrom(t, duplicateErr),
		"missingStream":   refusalFrom(t, missingErr),
	})
}

func TestCloudWatchLogs_FilterLogEvents(t *testing.T) {
	client := newCloudWatchLogsClient(t)
	group := "test-filter-events-group"
	createPagingLogGroup(t, client, group)
	createPagingLogStreams(t, client, group, []string{"app-1", "app-2", "db-1"}, nil)

	start := time.Now().Add(-time.Minute).UnixMilli()

	for i, stream := range []string{"app-1", "app-2", "db-1"} {
		_, err := client.PutLogEvents(t.Context(), &cloudwatchlogs.PutLogEventsInput{
			LogGroupName:  aws.String(group),
			LogStreamName: aws.String(stream),
			LogEvents: []types.InputLogEvent{
				{Timestamp: aws.Int64(start + int64(2*i)), Message: aws.String("ERROR broke")},
				{Timestamp: aws.Int64(start + int64(2*i+1)), Message: aws.String("INFO fine")},
			},
		})
		if err != nil {
			t.Fatal(err)
		}
	}

	matching, err := client.FilterLogEvents(t.Context(), &cloudwatchlogs.FilterLogEventsInput{
		LogGroupName: aws.String(group), FilterPattern: aws.String("ERROR"),
	})
	if err != nil {
		t.Fatal(err)
	}

	of := func(input cloudwatchlogs.FilterLogEventsInput) eventReading {
		input.LogGroupName = aws.String(group)

		return readFiltered(t, client, &input)
	}

	golden.New(t, golden.WithIgnoreFields("Timestamp", "IngestionTime", "EventId")).Assert(t.Name(), map[string]any{
		"pattern":          matching.Events,
		"logStreamNames":   of(cloudwatchlogs.FilterLogEventsInput{LogStreamNames: []string{"db-1", "app-2"}}),
		"logStreamsPrefix": of(cloudwatchlogs.FilterLogEventsInput{LogStreamNamePrefix: aws.String("app-")}),
	})
}

// numberedTags returns n tags.
func numberedTags(n int) map[string]string {
	tags := make(map[string]string, n)
	for i := range n {
		tags[fmt.Sprintf("key-%02d", i)] = "value"
	}

	return tags
}

func TestCloudWatchLogs_Tags(t *testing.T) {
	client := newCloudWatchLogsClient(t)
	group := "test-log-group-tags"

	if _, err := client.CreateLogGroup(t.Context(), &cloudwatchlogs.CreateLogGroupInput{
		LogGroupName: aws.String(group),
		Tags:         map[string]string{"Project": "kumo"},
	}); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteLogGroup(context.Background(), &cloudwatchlogs.DeleteLogGroupInput{LogGroupName: aws.String(group)})
	})

	groups := describeLogGroups(t, client, group)
	if len(groups) != 1 {
		t.Fatalf("log groups = %d, want 1", len(groups))
	}

	arn := groups[0].LogGroupArn

	tag := func(arn *string, tags map[string]string) error {
		_, err := client.TagResource(t.Context(), &cloudwatchlogs.TagResourceInput{ResourceArn: arn, Tags: tags})

		return err
	}

	list := func() map[string]string {
		out, err := client.ListTagsForResource(t.Context(), &cloudwatchlogs.ListTagsForResourceInput{ResourceArn: arn})
		if err != nil {
			t.Fatal(err)
		}

		return out.Tags
	}

	outcomes := map[string]any{"created": list()}

	if err := tag(arn, map[string]string{"Env": "dev"}); err != nil {
		t.Fatal(err)
	}

	outcomes["tagged"] = list()

	if _, err := client.UntagResource(t.Context(), &cloudwatchlogs.UntagResourceInput{
		ResourceArn: arn, TagKeys: []string{"Project", "not-a-tag"},
	}); err != nil {
		t.Fatal(err)
	}

	outcomes["untagged"] = list()

	// The operations on a log group name, which AWS deprecates and older tools
	// still call.
	name := aws.String(group)
	if _, err := client.TagLogGroup(t.Context(), &cloudwatchlogs.TagLogGroupInput{
		LogGroupName: name, Tags: map[string]string{"Team": "a"},
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := client.UntagLogGroup(t.Context(), &cloudwatchlogs.UntagLogGroupInput{
		LogGroupName: name, Tags: []string{"Env"},
	}); err != nil {
		t.Fatal(err)
	}

	byName, err := client.ListTagsLogGroup(t.Context(), &cloudwatchlogs.ListTagsLogGroupInput{LogGroupName: name})
	if err != nil {
		t.Fatal(err)
	}

	outcomes["byName"] = byName.Tags

	// A group holds 50 tags, and it holds one already.
	_, overOnCreate := client.CreateLogGroup(t.Context(), &cloudwatchlogs.CreateLogGroupInput{
		LogGroupName: aws.String(group + "-too-many"), Tags: numberedTags(51),
	})
	outcomes["createWith51"] = refusalFrom(t, overOnCreate)

	full := aws.String(group + "-full")
	if _, err := client.CreateLogGroup(t.Context(), &cloudwatchlogs.CreateLogGroupInput{
		LogGroupName: full, Tags: numberedTags(50),
	}); err != nil {
		t.Errorf("creating a group with 50 tags: %v", err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteLogGroup(context.Background(), &cloudwatchlogs.DeleteLogGroupInput{LogGroupName: full})
	})

	if err := tag(arn, numberedTags(49)); err != nil {
		t.Fatal(err)
	}

	if err := tag(arn, map[string]string{"Team": "b"}); err != nil {
		t.Errorf("overwriting a tag of a group that holds 50: %v", err)
	}

	outcomes["tag51st"] = refusalFrom(t, tag(arn, map[string]string{"one-more": "v"}))
	outcomes["count"] = len(list())
	outcomes["missingGroup"] = refusalFrom(t, tag(aws.String(aws.ToString(arn)+"-missing"), map[string]string{"k": "v"}))

	golden.New(t).Assert(t.Name(), outcomes)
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
