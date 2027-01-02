//go:build integration

package integration

import (
	"context"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatch"
	cwtypes "github.com/aws/aws-sdk-go-v2/service/cloudwatch/types"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs/types"
	"github.com/sivchari/golden"
)

// newFilteredLogGroup creates a log group with one stream, for filters to be put
// on.
func newFilteredLogGroup(t *testing.T, client *cloudwatchlogs.Client, group, stream string) {
	t.Helper()

	createStandardLogGroup(t, client, group)
	t.Cleanup(func() {
		_, _ = client.DeleteLogGroup(context.Background(), &cloudwatchlogs.DeleteLogGroupInput{LogGroupName: aws.String(group)})
	})

	if _, err := client.CreateLogStream(t.Context(), &cloudwatchlogs.CreateLogStreamInput{
		LogGroupName:  aws.String(group),
		LogStreamName: aws.String(stream),
	}); err != nil {
		t.Fatal(err)
	}
}

// putMessages puts the messages in a stream, all at the time at.
func putMessages(t *testing.T, client *cloudwatchlogs.Client, group, stream string, at time.Time, messages ...string) {
	t.Helper()

	events := make([]types.InputLogEvent, len(messages))
	for i, message := range messages {
		events[i] = types.InputLogEvent{Timestamp: aws.Int64(at.UnixMilli()), Message: aws.String(message)}
	}

	if _, err := client.PutLogEvents(t.Context(), &cloudwatchlogs.PutLogEventsInput{
		LogGroupName:  aws.String(group),
		LogStreamName: aws.String(stream),
		LogEvents:     events,
	}); err != nil {
		t.Fatal(err)
	}
}

// publishedStatistics is what CloudWatch holds of the datapoints of a metric.
type publishedStatistics struct {
	SampleCount, Sum, Minimum, Maximum float64
	Unit                               cwtypes.StandardUnit
}

func metricStatistics(t *testing.T, client *cloudwatch.Client, namespace, name string, at time.Time, dimensions ...cwtypes.Dimension) []publishedStatistics {
	t.Helper()

	out, err := client.GetMetricStatistics(t.Context(), &cloudwatch.GetMetricStatisticsInput{
		Namespace:  aws.String(namespace),
		MetricName: aws.String(name),
		Dimensions: dimensions,
		StartTime:  aws.Time(at.Add(-time.Minute)),
		EndTime:    aws.Time(at.Add(2 * time.Minute)),
		Period:     aws.Int32(60),
		Statistics: []cwtypes.Statistic{cwtypes.StatisticSampleCount, cwtypes.StatisticSum, cwtypes.StatisticMinimum, cwtypes.StatisticMaximum},
	})
	if err != nil {
		t.Fatal(err)
	}

	statistics := []publishedStatistics{}
	for _, point := range out.Datapoints {
		statistics = append(statistics, publishedStatistics{
			SampleCount: aws.ToFloat64(point.SampleCount),
			Sum:         aws.ToFloat64(point.Sum),
			Minimum:     aws.ToFloat64(point.Minimum),
			Maximum:     aws.ToFloat64(point.Maximum),
			Unit:        point.Unit,
		})
	}

	return statistics
}

func TestCloudWatchLogs_MetricFiltersPublish(t *testing.T) {
	client := newCloudWatchLogsClient(t)
	group, stream := "test-metric-filters-publish", "app"
	namespace := uniqueName("filters")
	newFilteredLogGroup(t, client, group, stream)

	for name, filter := range map[string]struct {
		pattern        string
		transformation types.MetricTransformation
	}{
		"latency": {
			pattern: `{ $.latency > 0 }`,
			transformation: types.MetricTransformation{
				MetricValue: aws.String("$.latency"),
				Dimensions:  map[string]string{"Route": "$.route"},
				Unit:        types.StandardUnitMilliseconds,
			},
		},
		"errors": {
			pattern:        "ERROR",
			transformation: types.MetricTransformation{MetricValue: aws.String("1"), DefaultValue: aws.Float64(0)},
		},
		"bytes": {
			pattern:        "[ip, status = 2*, bytes]",
			transformation: types.MetricTransformation{MetricValue: aws.String("$bytes")},
		},
	} {
		filter.transformation.MetricName = aws.String(name)
		filter.transformation.MetricNamespace = aws.String(namespace)

		if _, err := client.PutMetricFilter(t.Context(), &cloudwatchlogs.PutMetricFilterInput{
			LogGroupName:          aws.String(group),
			FilterName:            aws.String(name),
			FilterPattern:         aws.String(filter.pattern),
			MetricTransformations: []types.MetricTransformation{filter.transformation},
		}); err != nil {
			t.Fatal(err)
		}
	}

	at := time.Now().Truncate(time.Minute).Add(-5 * time.Minute)
	putMessages(t, client, group, stream, at,
		`{"latency": 20, "route": "/a"}`,
		`{"latency": 40, "route": "/a"}`,
		`{"latency": 5}`,
		// CloudWatch takes no value this large, which costs only this datapoint.
		`{"latency": 1e200, "route": "/a"}`,
		"ERROR boom",
		"10.0.0.1 200 512",
	)

	metrics := newCloudWatchClient(t)

	golden.New(t).Assert(t.Name(), map[string][]publishedStatistics{
		"latency by route": metricStatistics(t, metrics, namespace, "latency", at, cwtypes.Dimension{Name: aws.String("Route"), Value: aws.String("/a")}),
		"errors":           metricStatistics(t, metrics, namespace, "errors", at),
		"bytes":            metricStatistics(t, metrics, namespace, "bytes", at),
	})
}

func TestCloudWatchLogs_MetricFilterLifecycle(t *testing.T) {
	client := newCloudWatchLogsClient(t)
	group := "test-metric-filters-lifecycle"
	newFilteredLogGroup(t, client, group, "app")

	put := func(name, pattern, metric string) {
		t.Helper()

		if _, err := client.PutMetricFilter(t.Context(), &cloudwatchlogs.PutMetricFilterInput{
			LogGroupName:  aws.String(group),
			FilterName:    aws.String(name),
			FilterPattern: aws.String(pattern),
			MetricTransformations: []types.MetricTransformation{{
				MetricName:      aws.String(metric),
				MetricNamespace: aws.String("filters-lifecycle"),
				MetricValue:     aws.String("1"),
			}},
		}); err != nil {
			t.Fatal(err)
		}
	}

	// described holds what each DescribeMetricFilters listed, without the times.
	described := map[string][]types.MetricFilter{}
	describe := func(step string, input *cloudwatchlogs.DescribeMetricFiltersInput) *string {
		t.Helper()

		out, err := client.DescribeMetricFilters(t.Context(), input)
		if err != nil {
			t.Fatal(err)
		}

		for i := range out.MetricFilters {
			out.MetricFilters[i].CreationTime = nil
		}

		described[step] = out.MetricFilters

		return out.NextToken
	}

	filterCount := func() int32 {
		t.Helper()

		out, err := client.DescribeLogGroups(t.Context(), &cloudwatchlogs.DescribeLogGroupsInput{LogGroupNamePrefix: aws.String(group)})
		if err != nil || len(out.LogGroups) != 1 {
			t.Fatalf("DescribeLogGroups: %v, %v", out, err)
		}

		return aws.ToInt32(out.LogGroups[0].MetricFilterCount)
	}

	put("b-filter", "WARN", "warnings")
	put("a-filter", "ERROR", "errors")
	// The same name replaces the filter.
	put("a-filter", "FATAL", "fatals")

	if count := filterCount(); count != 2 {
		t.Errorf("metricFilterCount = %d, want 2", count)
	}

	page := &cloudwatchlogs.DescribeMetricFiltersInput{LogGroupName: aws.String(group), Limit: aws.Int32(1)}
	page.NextToken = describe("first page", page)
	describe("second page", page)
	describe("by metric", &cloudwatchlogs.DescribeMetricFiltersInput{
		MetricName:      aws.String("warnings"),
		MetricNamespace: aws.String("filters-lifecycle"),
	})

	if _, err := client.DeleteMetricFilter(t.Context(), &cloudwatchlogs.DeleteMetricFilterInput{
		LogGroupName: aws.String(group),
		FilterName:   aws.String("a-filter"),
	}); err != nil {
		t.Fatal(err)
	}

	describe("after delete", &cloudwatchlogs.DescribeMetricFiltersInput{LogGroupName: aws.String(group)})
	golden.New(t).Assert(t.Name(), described)

	if count := filterCount(); count != 1 {
		t.Errorf("metricFilterCount = %d, want 1", count)
	}
}

func TestCloudWatchLogs_TestMetricFilter(t *testing.T) {
	client := newCloudWatchLogsClient(t)
	matches := map[string][]types.MetricFilterMatchRecord{}

	for name, input := range map[string]struct {
		pattern  string
		messages []string
	}{
		"fields": {pattern: "[ip, status = 4*, ...]", messages: []string{"10.0.0.1 200 12", "10.0.0.2 404 0 /missing"}},
		"json":   {pattern: `{ $.level = "error" }`, messages: []string{`{"level":"error","tries":[1,2]}`, `{"level":"info"}`}},
		"terms":  {pattern: "ERROR -timeout", messages: []string{"ERROR timeout", "ERROR disk"}},
		"none":   {pattern: "FATAL", messages: []string{"ERROR disk"}},
	} {
		out, err := client.TestMetricFilter(t.Context(), &cloudwatchlogs.TestMetricFilterInput{
			FilterPattern:    aws.String(input.pattern),
			LogEventMessages: input.messages,
		})
		if err != nil {
			t.Fatal(err)
		}

		matches[name] = out.Matches
	}

	golden.New(t).Assert(t.Name(), matches)
}
