//go:build integration

package integration

import (
	"cmp"
	"context"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs/types"
	"github.com/sivchari/golden"
)

// createLogGroupOfClass creates a log group, of no named class when class is
// empty, and deletes it after the test.
func createLogGroupOfClass(t *testing.T, client *cloudwatchlogs.Client, name string, class types.LogGroupClass) {
	t.Helper()

	if _, err := client.CreateLogGroup(t.Context(), &cloudwatchlogs.CreateLogGroupInput{
		LogGroupName:  aws.String(name),
		LogGroupClass: class,
	}); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteLogGroup(context.Background(), &cloudwatchlogs.DeleteLogGroupInput{LogGroupName: aws.String(name)})
	})
}

// A group created without a class is a Standard one, and either of the
// Infrequent Access and Essentials filters selects the groups of both.
func TestCloudWatchLogs_LogGroupClass(t *testing.T) {
	client := newCloudWatchLogsClient(t)
	prefix := "test-log-group-class/"
	createLogGroupOfClass(t, client, prefix+"unnamed", "")
	createLogGroupOfClass(t, client, prefix+"infrequent", types.LogGroupClassInfrequentAccess)
	createLogGroupOfClass(t, client, prefix+"essentials", "ESSENTIALS")

	answers := map[string]any{}

	for _, class := range []types.LogGroupClass{"", "STANDARD", "INFREQUENT_ACCESS", "ESSENTIALS", "DELIVERY"} {
		out, err := client.DescribeLogGroups(t.Context(), &cloudwatchlogs.DescribeLogGroupsInput{
			LogGroupNamePrefix: aws.String(prefix),
			LogGroupClass:      class,
		})
		if err != nil {
			t.Fatal(err)
		}

		groups := map[string]types.LogGroupClass{}
		for _, group := range out.LogGroups {
			groups[aws.ToString(group.LogGroupName)] = group.LogGroupClass
		}

		answers["filter "+cmp.Or(string(class), "none")] = groups
	}

	golden.New(t).Assert(t.Name(), answers)
}

func TestCloudWatchLogs_RefusedNamesAndValues(t *testing.T) {
	client := newCloudWatchLogsClient(t)
	group := "test-refused-names/group"
	createLogGroupOfClass(t, client, group, "")
	createLogGroupOfClass(t, client, group+"-second", "")

	first, err := client.DescribeLogGroups(t.Context(), &cloudwatchlogs.DescribeLogGroupsInput{
		LogGroupNamePrefix: aws.String("test-refused-names/"),
		Limit:              aws.Int32(1),
	})
	if err != nil {
		t.Fatal(err)
	}

	createGroup := func(input cloudwatchlogs.CreateLogGroupInput) func(*testing.T) error {
		return func(t *testing.T) error {
			_, err := client.CreateLogGroup(t.Context(), &input)

			// For a request that is accepted after all.
			t.Cleanup(func() {
				_, _ = client.DeleteLogGroup(context.Background(), &cloudwatchlogs.DeleteLogGroupInput{LogGroupName: input.LogGroupName})
			})

			return err
		}
	}
	createStream := func(name string) func(*testing.T) error {
		return func(t *testing.T) error {
			_, err := client.CreateLogStream(t.Context(), &cloudwatchlogs.CreateLogStreamInput{
				LogGroupName:  aws.String(group),
				LogStreamName: aws.String(name),
			})

			return err
		}
	}
	retention := func(days int32) func(*testing.T) error {
		return func(t *testing.T) error {
			_, err := client.PutRetentionPolicy(t.Context(), &cloudwatchlogs.PutRetentionPolicyInput{
				LogGroupName:    aws.String(group),
				RetentionInDays: aws.Int32(days),
			})

			return err
		}
	}
	describe := func(input cloudwatchlogs.DescribeLogGroupsInput) func(*testing.T) error {
		return func(t *testing.T) error {
			_, err := client.DescribeLogGroups(t.Context(), &input)

			return err
		}
	}
	name := func(text string) cloudwatchlogs.CreateLogGroupInput {
		return cloudwatchlogs.CreateLogGroupInput{LogGroupName: aws.String(text)}
	}

	answers := map[string]refusal{}

	for label, send := range map[string]func(*testing.T) error{
		"groupWithSpace":      createGroup(name("test-refused-names/a b")),
		"groupWithPunctation": createGroup(name("test-refused-names/!*")),
		"groupTooLong":        createGroup(name(strings.Repeat("a", 513))),
		"reservedGroup":       createGroup(name("aws/test-refused-names")),
		"unknownClass": createGroup(cloudwatchlogs.CreateLogGroupInput{
			LogGroupName: aws.String("test-refused-names/class"), LogGroupClass: "GOLD",
		}),
		"streamWithColon":    createStream("a:b"),
		"streamWithAsterisk": createStream("a*b"),
		"streamTooLong":      createStream(strings.Repeat("a", 513)),
		"twoDays":            retention(2),
		"fourThousandDays":   retention(4000),
		"unknownClassFilter": describe(cloudwatchlogs.DescribeLogGroupsInput{LogGroupClass: "GOLD"}),
		"madeUpToken":        describe(cloudwatchlogs.DescribeLogGroupsInput{NextToken: aws.String("made-up")}),
		"tokenOfOtherFilters": describe(cloudwatchlogs.DescribeLogGroupsInput{
			LogGroupNamePrefix: aws.String("test-refused-names/g"),
			NextToken:          first.NextToken,
		}),
	} {
		t.Run(label, func(t *testing.T) {
			err := send(t)
			if err == nil {
				t.Fatal("accepted")
			}

			answers[label] = refusalFrom(t, err)
		})
	}

	golden.New(t).Assert(t.Name(), answers)
}

// The last names and values that are not refused.
func TestCloudWatchLogs_LongestNamesAndRetention(t *testing.T) {
	client := newCloudWatchLogsClient(t)
	// A leading slash is not the reserved prefix.
	group := "/aws/test.longest_names-#1/"
	group += strings.Repeat("a", 512-len(group))
	createLogGroupOfClass(t, client, group, "")

	for _, stream := range []string{strings.Repeat("é", 512), "2025/10/31/[$LATEST] abc"} {
		if _, err := client.CreateLogStream(t.Context(), &cloudwatchlogs.CreateLogStreamInput{
			LogGroupName:  aws.String(group),
			LogStreamName: aws.String(stream),
		}); err != nil {
			t.Fatal(err)
		}
	}

	if _, err := client.PutRetentionPolicy(t.Context(), &cloudwatchlogs.PutRetentionPolicyInput{
		LogGroupName:    aws.String(group),
		RetentionInDays: aws.Int32(3653),
	}); err != nil {
		t.Fatal(err)
	}
}
