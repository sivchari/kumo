//go:build integration

package integration

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awshttp "github.com/aws/aws-sdk-go-v2/aws/transport/http"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatch"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatch/types"
	"github.com/aws/aws-sdk-go-v2/service/sns"
	"github.com/aws/aws-sdk-go-v2/service/sqs"
	sqstypes "github.com/aws/aws-sdk-go-v2/service/sqs/types"
	"github.com/aws/smithy-go"
	"github.com/sivchari/golden"
)

func newCloudWatchClient(t *testing.T) *cloudwatch.Client {
	t.Helper()

	return cloudwatch.NewFromConfig(awsConfig(t), func(o *cloudwatch.Options) {
		o.BaseEndpoint = aws.String(testEndpoint())
	})
}

// dimensions returns the dimensions of the name and value pairs.
func dimensions(pairs ...string) []types.Dimension {
	result := make([]types.Dimension, 0, len(pairs)/2)
	for i := 0; i < len(pairs); i += 2 {
		result = append(result, types.Dimension{Name: aws.String(pairs[i]), Value: aws.String(pairs[i+1])})
	}

	return result
}

func putMetricData(t *testing.T, client *cloudwatch.Client, namespace string, data ...types.MetricDatum) {
	t.Helper()

	if _, err := client.PutMetricData(t.Context(), &cloudwatch.PutMetricDataInput{
		Namespace:  aws.String(namespace),
		MetricData: data,
	}); err != nil {
		t.Fatal(err)
	}
}

// metricDatum returns a datapoint of the metric, which is of now.
func metricDatum(name string, value float64, dims ...string) types.MetricDatum {
	return types.MetricDatum{
		MetricName: aws.String(name),
		Value:      aws.Float64(value),
		Dimensions: dimensions(dims...),
	}
}

func TestCloudWatch_GetMetricStatistics(t *testing.T) {
	client := newCloudWatchClient(t)
	namespace := uniqueName("Kumo/Statistics")

	putMetricData(t, client, namespace,
		types.MetricDatum{
			MetricName: aws.String("Latency"),
			Values:     []float64{1, 2, 6},
			Unit:       types.StandardUnitMilliseconds,
			Dimensions: dimensions("Host", "a", "Zone", "z"),
		},
		// Another metric, as its dimensions differ.
		metricDatum("Latency", 1000, "Host", "b", "Zone", "z"),
		types.MetricDatum{
			MetricName:      aws.String("Summarized"),
			StatisticValues: &types.StatisticSet{SampleCount: aws.Float64(4), Sum: aws.Float64(20), Minimum: aws.Float64(1), Maximum: aws.Float64(9)},
		},
		types.MetricDatum{
			MetricName: aws.String("Counted"),
			Values:     []float64{1, 10},
			Counts:     []float64{9, 1},
		},
	)

	// The datapoints are read as one period.
	const period = 3600

	statistics := func(name string, end time.Time, dims []types.Dimension, stats ...types.Statistic) []types.Datapoint {
		out, err := client.GetMetricStatistics(t.Context(), &cloudwatch.GetMetricStatisticsInput{
			Namespace:  aws.String(namespace),
			MetricName: aws.String(name),
			Dimensions: dims,
			StartTime:  aws.Time(end.Add(-2 * time.Hour)),
			EndTime:    aws.Time(end),
			Period:     aws.Int32(period),
			Statistics: stats,
		})
		if err != nil {
			t.Fatal(err)
		}

		return out.Datapoints
	}

	now := time.Now().Add(time.Minute)
	// The order of the dimensions does not make another metric.
	reordered := dimensions("Zone", "z", "Host", "a")

	all := []types.Statistic{
		types.StatisticSampleCount, types.StatisticSum, types.StatisticAverage,
		types.StatisticMinimum, types.StatisticMaximum,
	}

	golden.New(t, golden.WithIgnoreFields("Timestamp")).Assert(t.Name(), map[string]any{
		"all":             statistics("Latency", now, reordered, all...),
		"sumOnly":         statistics("Latency", now, reordered, types.StatisticSum),
		"statisticValues": statistics("Summarized", now, nil, all...),
		"counts":          statistics("Counted", now, nil, all...),
		"earlier":         statistics("Latency", now.Add(-3*time.Hour), reordered, types.StatisticSum),
	})
}

func TestCloudWatch_GetMetricStatistics_Periods(t *testing.T) {
	client := newCloudWatchClient(t)
	namespace := uniqueName("Kumo/Periods")
	at := time.Now().Add(-time.Hour).Truncate(5 * time.Minute)

	datumAt := func(offset time.Duration, value float64, unit types.StandardUnit) types.MetricDatum {
		datum := metricDatum("Latency", value)
		datum.Timestamp = aws.Time(at.Add(offset))
		datum.Unit = unit

		return datum
	}

	putMetricData(t, client, namespace,
		datumAt(0, 1, types.StandardUnitMilliseconds),
		datumAt(30*time.Second, 2, types.StandardUnitMilliseconds),
		datumAt(time.Minute, 4, types.StandardUnitMilliseconds),
		datumAt(5*time.Minute, 8, types.StandardUnitMilliseconds),
		datumAt(5*time.Minute, 100, types.StandardUnitSeconds),
	)

	statistics := func(input cloudwatch.GetMetricStatisticsInput) []types.Datapoint {
		input.Namespace = aws.String(namespace)
		input.MetricName = aws.String("Latency")
		input.StartTime = aws.Time(at)

		if input.EndTime == nil {
			input.EndTime = aws.Time(at.Add(10 * time.Minute))
		}

		out, err := client.GetMetricStatistics(t.Context(), &input)
		if err != nil {
			t.Fatal(err)
		}

		return out.Datapoints
	}

	sum := []types.Statistic{types.StatisticSum}
	got := map[string][]types.Datapoint{
		"fiveMinutes": statistics(cloudwatch.GetMetricStatisticsInput{Period: aws.Int32(300), Statistics: sum}),
		"oneMinute": statistics(cloudwatch.GetMetricStatisticsInput{
			Period: aws.Int32(60), Statistics: sum, Unit: types.StandardUnitMilliseconds,
		}),
		// The end of the range is not part of it.
		"endExclusive": statistics(cloudwatch.GetMetricStatisticsInput{
			Period: aws.Int32(300), Statistics: sum, EndTime: aws.Time(at.Add(5 * time.Minute)),
		}),
		"percentiles": statistics(cloudwatch.GetMetricStatisticsInput{
			Period: aws.Int32(300), ExtendedStatistics: []string{"p50", "p100"}, Unit: types.StandardUnitMilliseconds,
		}),
	}

	// The datapoints are in the order of the periods, which are counted from
	// the start of the range.
	for name, datapoints := range got {
		offsets := []time.Duration{}
		for _, dp := range datapoints {
			offsets = append(offsets, dp.Timestamp.Sub(at))
		}

		want := map[string][]time.Duration{
			"fiveMinutes":  {0, 5 * time.Minute, 5 * time.Minute},
			"oneMinute":    {0, time.Minute, 5 * time.Minute},
			"endExclusive": {0},
			"percentiles":  {0, 5 * time.Minute},
		}[name]
		if !slices.Equal(offsets, want) {
			t.Errorf("%s: datapoints at %v after the start, want %v", name, offsets, want)
		}
	}

	golden.New(t, golden.WithIgnoreFields("Timestamp")).Assert(t.Name(), got)
}

func TestCloudWatch_GetMetricData(t *testing.T) {
	client := newCloudWatchClient(t)
	namespace := uniqueName("Kumo/MetricData")
	at := time.Now().Add(-time.Hour).Truncate(time.Minute)

	datumAt := func(timestamp time.Time, name string, value float64, dims ...string) types.MetricDatum {
		datum := metricDatum(name, value, dims...)
		datum.Timestamp = aws.Time(timestamp)

		return datum
	}

	putMetricData(t, client, namespace,
		datumAt(at, "Latency", 7),
		datumAt(at.Add(-2*time.Hour), "Latency", 500),
		datumAt(at, "Latency", 1000, "Host", "a"),
		// A datapoint without a timestamp is of now.
		metricDatum("Untimed", 3),
	)

	query := func(id, metric string) types.MetricDataQuery {
		return types.MetricDataQuery{
			Id: aws.String(id),
			MetricStat: &types.MetricStat{
				Metric: &types.Metric{Namespace: aws.String(namespace), MetricName: aws.String(metric)},
				Period: aws.Int32(60),
				Stat:   aws.String("Sum"),
			},
		}
	}

	out, err := client.GetMetricData(t.Context(), &cloudwatch.GetMetricDataInput{
		StartTime:         aws.Time(at.Add(-time.Minute)),
		EndTime:           aws.Time(time.Now().Add(time.Minute)),
		MetricDataQueries: []types.MetricDataQuery{query("latency", "Latency"), query("untimed", "Untimed"), query("unknown", "Missing")},
	})
	if err != nil {
		t.Fatal(err)
	}

	for _, result := range out.MetricDataResults {
		if aws.ToString(result.Id) == "latency" && !slices.EqualFunc(result.Timestamps, []time.Time{at}, time.Time.Equal) {
			t.Errorf("Timestamps = %v, want %v", result.Timestamps, at)
		}
	}

	golden.New(t, golden.WithIgnoreFields("Timestamps")).Assert(t.Name(), out.MetricDataResults)
}

func TestCloudWatch_GetMetricData_Periods(t *testing.T) {
	client := newCloudWatchClient(t)
	namespace := uniqueName("Kumo/DataPeriods")
	at := time.Now().Add(-time.Hour).Truncate(5 * time.Minute)

	datumAt := func(offset time.Duration, value float64, unit types.StandardUnit) types.MetricDatum {
		datum := metricDatum("Latency", value)
		datum.Timestamp = aws.Time(at.Add(offset))
		datum.Unit = unit

		return datum
	}

	putMetricData(t, client, namespace,
		datumAt(0, 1, types.StandardUnitMilliseconds),
		datumAt(30*time.Second, 2, types.StandardUnitMilliseconds),
		datumAt(time.Minute, 6, types.StandardUnitMilliseconds),
		datumAt(5*time.Minute, 8, types.StandardUnitMilliseconds),
		datumAt(5*time.Minute, 100, types.StandardUnitSeconds),
	)

	query := func(id, stat string, period int32) types.MetricDataQuery {
		return types.MetricDataQuery{
			Id: aws.String(id),
			MetricStat: &types.MetricStat{
				Metric: &types.Metric{Namespace: aws.String(namespace), MetricName: aws.String("Latency")},
				Period: aws.Int32(period),
				Stat:   aws.String(stat),
				Unit:   types.StandardUnitMilliseconds,
			},
		}
	}

	anyUnit := query("anyUnit", "Maximum", 300)
	anyUnit.MetricStat.Unit = ""

	hidden := query("hidden", "Sum", 60)
	hidden.ReturnData = aws.Bool(false)

	input := &cloudwatch.GetMetricDataInput{
		StartTime: aws.Time(at),
		EndTime:   aws.Time(at.Add(10 * time.Minute)),
		MetricDataQueries: []types.MetricDataQuery{
			query("sum", "Sum", 300),
			query("average", "Average", 60),
			query("median", "p50", 300),
			anyUnit,
			hidden,
		},
	}

	// read returns the results of every page, joined by Id, and the number of
	// pages.
	read := func(input cloudwatch.GetMetricDataInput) ([]types.MetricDataResult, int) {
		results := []types.MetricDataResult{}
		pages := 0

		paginator := cloudwatch.NewGetMetricDataPaginator(client, &input)
		for paginator.HasMorePages() && pages < 20 {
			out, err := paginator.NextPage(t.Context())
			if err != nil {
				t.Fatal(err)
			}

			pages++

			for _, result := range out.MetricDataResults {
				i := slices.IndexFunc(results, func(r types.MetricDataResult) bool {
					return aws.ToString(r.Id) == aws.ToString(result.Id)
				})
				if i < 0 {
					results = append(results, result)

					continue
				}

				results[i].Timestamps = append(results[i].Timestamps, result.Timestamps...)
				results[i].Values = append(results[i].Values, result.Values...)
				results[i].StatusCode = result.StatusCode
			}
		}

		return results, pages
	}

	newestFirst, _ := read(*input)

	paged := *input
	paged.MaxDatapoints = aws.Int32(2)
	joined, pages := read(paged)

	ascending := *input
	ascending.ScanBy = types.ScanByTimestampAscending
	oldestFirst, _ := read(ascending)

	// 9 datapoints, 2 at a time.
	if pages != 5 {
		t.Errorf("pages = %d, want 5", pages)
	}

	offsets := func(results []types.MetricDataResult) []time.Duration {
		result := []time.Duration{}
		for _, timestamp := range results[1].Timestamps {
			result = append(result, timestamp.Sub(at))
		}

		return result
	}

	if got, want := offsets(newestFirst), []time.Duration{5 * time.Minute, time.Minute, 0}; !slices.Equal(got, want) {
		t.Errorf("average datapoints at %v, want newest first %v", got, want)
	}

	if got, want := offsets(oldestFirst), []time.Duration{0, time.Minute, 5 * time.Minute}; !slices.Equal(got, want) {
		t.Errorf("average datapoints at %v, want oldest first %v", got, want)
	}

	golden.New(t, golden.WithIgnoreFields("Timestamps"), golden.WithIgnoreOrder(false)).Assert(t.Name(), map[string]any{
		"newestFirst": newestFirst,
		"oldestFirst": oldestFirst,
		"paged":       joined,
	})
}

func TestCloudWatch_GetMetricData_MetricMath(t *testing.T) {
	client := newCloudWatchClient(t)
	namespace := uniqueName("Kumo/MetricMath")
	at := time.Now().Add(-time.Hour).Truncate(time.Minute)

	data := []types.MetricDatum{}

	for name, values := range map[string][]float64{"Errors": {1, 3}, "Requests": {10, 20, 40}} {
		for i, value := range values {
			datum := metricDatum(name, value)
			datum.Timestamp = aws.Time(at.Add(time.Duration(i) * time.Minute))
			data = append(data, datum)
		}
	}

	putMetricData(t, client, namespace, data...)

	metric := func(id, name string) types.MetricDataQuery {
		return types.MetricDataQuery{
			Id:    aws.String(id),
			Label: aws.String(name),
			MetricStat: &types.MetricStat{
				Metric: &types.Metric{Namespace: aws.String(namespace), MetricName: aws.String(name)},
				Period: aws.Int32(60),
				Stat:   aws.String("Sum"),
			},
			ReturnData: aws.Bool(false),
		}
	}

	expression := func(id, text string) types.MetricDataQuery {
		return types.MetricDataQuery{Id: aws.String(id), Expression: aws.String(text)}
	}

	rate := expression("rate", "FILL(errors, 0) / requests * 100")
	rate.Label = aws.String("Error rate")

	// With an expression there are no pages, whatever MaxDatapoints says.
	out, err := client.GetMetricData(t.Context(), &cloudwatch.GetMetricDataInput{
		StartTime:     aws.Time(at),
		EndTime:       aws.Time(at.Add(3 * time.Minute)),
		MaxDatapoints: aws.Int32(1),
		ScanBy:        types.ScanByTimestampAscending,
		MetricDataQueries: []types.MetricDataQuery{
			metric("errors", "Errors"),
			metric("requests", "Requests"),
			rate,
			expression("doubled", "METRICS() * 2"),
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	if out.NextToken != nil {
		t.Errorf("NextToken = %q, want none", *out.NextToken)
	}

	golden.New(t, golden.WithIgnoreFields("Timestamps"), golden.WithIgnoreOrder(false)).Assert(t.Name(), out.MetricDataResults)
}

func TestCloudWatch_ListMetrics(t *testing.T) {
	client := newCloudWatchClient(t)
	namespace, otherNamespace := "Kumo/List", "Kumo/ListOther"

	putMetricData(t, client, namespace,
		metricDatum("Requests", 1, "Host", "a"),
		metricDatum("Requests", 1, "Host", "b"),
		metricDatum("Errors", 1, "Host", "a", "Zone", "z"),
	)
	putMetricData(t, client, otherNamespace, metricDatum("Requests", 1, "Host", "a"))

	list := func(input cloudwatch.ListMetricsInput) []types.Metric {
		input.Namespace = aws.String(namespace)

		out, err := client.ListMetrics(t.Context(), &input)
		if err != nil {
			t.Fatal(err)
		}

		return out.Metrics
	}

	golden.New(t).Assert(t.Name(), map[string]any{
		"namespace": list(cloudwatch.ListMetricsInput{}),
		"name":      list(cloudwatch.ListMetricsInput{MetricName: aws.String("Requests")}),
		"dimension": list(cloudwatch.ListMetricsInput{
			Dimensions: []types.DimensionFilter{{Name: aws.String("Host"), Value: aws.String("a")}},
		}),
		"dimensionName": list(cloudwatch.ListMetricsInput{
			Dimensions: []types.DimensionFilter{{Name: aws.String("Zone")}},
		}),
	})
}

func TestCloudWatch_ListMetrics_Pages(t *testing.T) {
	client := newCloudWatchClient(t)
	namespace := "Kumo/ListPages"

	data := make([]types.MetricDatum, 501)
	for i := range data {
		data[i] = metricDatum(fmt.Sprintf("Metric%03d", i), 1)
	}

	putMetricData(t, client, namespace, data...)

	input := &cloudwatch.ListMetricsInput{Namespace: aws.String(namespace), IncludeLinkedAccounts: aws.Bool(true)}
	seen := map[string]bool{}

	var sizes, accounts []int

	for paginator := cloudwatch.NewListMetricsPaginator(client, input); paginator.HasMorePages() && len(sizes) < 3; {
		page, err := paginator.NextPage(t.Context())
		if err != nil {
			t.Fatal(err)
		}

		for _, m := range page.Metrics {
			seen[aws.ToString(m.MetricName)] = true
		}

		sizes = append(sizes, len(page.Metrics))
		accounts = append(accounts, len(page.OwningAccounts))
	}

	if !slices.Equal(sizes, []int{500, 1}) || len(seen) != len(data) {
		t.Errorf("pages of %v metrics, %d of them distinct, want [500 1] and %d", sizes, len(seen), len(data))
	}

	if !slices.Equal(accounts, sizes) {
		t.Errorf("pages of %v owning accounts, want one for each metric %v", accounts, sizes)
	}
}

func TestCloudWatch_ListMetrics_Filters(t *testing.T) {
	client := newCloudWatchClient(t)
	namespace := "Kumo/ListFilters"

	old := metricDatum("Old", 1)
	old.Timestamp = aws.Time(time.Now().Add(-4 * time.Hour))

	putMetricData(t, client, namespace, old, metricDatum("Recent", 1))

	list := func(input cloudwatch.ListMetricsInput) []string {
		input.Namespace = aws.String(namespace)

		out, err := client.ListMetrics(t.Context(), &input)
		if err != nil {
			t.Fatal(err)
		}

		names := []string{}
		for _, m := range out.Metrics {
			names = append(names, aws.ToString(m.MetricName))
		}

		if len(out.OwningAccounts) != 0 && !aws.ToBool(input.IncludeLinkedAccounts) {
			t.Errorf("OwningAccounts = %v without IncludeLinkedAccounts", out.OwningAccounts)
		}

		return names
	}

	golden.New(t).Assert(t.Name(), map[string][]string{
		"all":            list(cloudwatch.ListMetricsInput{}),
		"recentlyActive": list(cloudwatch.ListMetricsInput{RecentlyActive: types.RecentlyActivePt3h}),
		"otherAccount": list(cloudwatch.ListMetricsInput{
			IncludeLinkedAccounts: aws.Bool(true), OwningAccount: aws.String("123456789012"),
		}),
	})
}

// putAlarm creates or updates the alarm and deletes it when the test ends.
func putAlarm(t *testing.T, client *cloudwatch.Client, input *cloudwatch.PutMetricAlarmInput) {
	t.Helper()

	if _, err := client.PutMetricAlarm(t.Context(), input); err != nil {
		t.Fatal(err)
	}

	name := aws.ToString(input.AlarmName)

	t.Cleanup(func() {
		_, _ = client.DeleteAlarms(context.Background(), &cloudwatch.DeleteAlarmsInput{AlarmNames: []string{name}})
	})
}

// sumAlarm returns an alarm on the sum of a metric.
func sumAlarm(name string) *cloudwatch.PutMetricAlarmInput {
	return &cloudwatch.PutMetricAlarmInput{
		AlarmName:          aws.String(name),
		Namespace:          aws.String("Kumo/Alarms"),
		MetricName:         aws.String("Errors"),
		Statistic:          types.StatisticSum,
		Period:             aws.Int32(60),
		EvaluationPeriods:  aws.Int32(1),
		Threshold:          aws.Float64(1),
		ComparisonOperator: types.ComparisonOperatorGreaterThanOrEqualToThreshold,
	}
}

func setAlarmState(t *testing.T, client *cloudwatch.Client, name string, state types.StateValue, reason string) {
	t.Helper()

	if _, err := client.SetAlarmState(t.Context(), &cloudwatch.SetAlarmStateInput{
		AlarmName:   aws.String(name),
		StateValue:  state,
		StateReason: aws.String(reason),
	}); err != nil {
		t.Fatal(err)
	}
}

func describeAlarms(t *testing.T, client *cloudwatch.Client, input *cloudwatch.DescribeAlarmsInput) []types.MetricAlarm {
	t.Helper()

	out, err := client.DescribeAlarms(t.Context(), input)
	if err != nil {
		t.Fatal(err)
	}

	return out.MetricAlarms
}

func alarmNames(alarms []types.MetricAlarm) []string {
	names := []string{}
	for _, alarm := range alarms {
		names = append(names, aws.ToString(alarm.AlarmName))
	}

	return names
}

func TestCloudWatch_DescribeAlarms(t *testing.T) {
	client := newCloudWatchClient(t)
	prefix := "test-describe-alarms-"

	full := &cloudwatch.PutMetricAlarmInput{
		AlarmName:          aws.String(prefix + "full"),
		AlarmDescription:   aws.String("latency is high"),
		Namespace:          aws.String("Kumo/Alarms"),
		MetricName:         aws.String("Latency"),
		Dimensions:         dimensions("Host", "a"),
		Statistic:          types.StatisticAverage,
		Period:             aws.Int32(300),
		EvaluationPeriods:  aws.Int32(3),
		Threshold:          aws.Float64(90.5),
		ComparisonOperator: types.ComparisonOperatorGreaterThanThreshold,
		ActionsEnabled:     aws.Bool(false),
		AlarmActions:       []string{"arn:aws:sns:us-east-1:000000000000:test-describe-alarm"},
		OKActions:          []string{"arn:aws:sns:us-east-1:000000000000:test-describe-ok"},
	}
	putAlarm(t, client, full)
	putAlarm(t, client, sumAlarm(prefix+"minimal"))
	putAlarm(t, client, sumAlarm("test-described-elsewhere"))
	setAlarmState(t, client, prefix+"minimal", types.StateValueAlarm, "test")

	byName := describeAlarms(t, client, &cloudwatch.DescribeAlarmsInput{AlarmNames: []string{prefix + "full"}})
	byPrefix := describeAlarms(t, client, &cloudwatch.DescribeAlarmsInput{AlarmNamePrefix: aws.String(prefix)})
	inAlarm := describeAlarms(t, client, &cloudwatch.DescribeAlarmsInput{
		AlarmNamePrefix: aws.String(prefix), StateValue: types.StateValueAlarm,
	})
	onePage := describeAlarms(t, client, &cloudwatch.DescribeAlarmsInput{
		AlarmNamePrefix: aws.String(prefix), MaxRecords: aws.Int32(1),
	})

	if _, err := client.DeleteAlarms(t.Context(), &cloudwatch.DeleteAlarmsInput{
		AlarmNames: []string{prefix + "full", prefix + "minimal"},
	}); err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields(
		"AlarmConfigurationUpdatedTimestamp", "StateUpdatedTimestamp", "StateTransitionedTimestamp",
	)).Assert(t.Name(), map[string]any{
		"byName":       byName,
		"byPrefix":     alarmNames(byPrefix),
		"inAlarmState": alarmNames(inAlarm),
		"maxRecords1":  len(onePage),
		"afterDelete":  alarmNames(describeAlarms(t, client, &cloudwatch.DescribeAlarmsInput{AlarmNamePrefix: aws.String(prefix)})),
	})
}

// historyRecord is an alarm history item without what differs on every run.
type historyRecord struct {
	Type    types.HistoryItemType
	Summary string
	Data    any
}

// historyRecords returns the items with run, which makes their alarm name
// unique, cut from their text.
func historyRecords(t *testing.T, items []types.AlarmHistoryItem, run string) []historyRecord {
	t.Helper()

	records := []historyRecord{}

	for _, item := range items {
		var data any

		cut := strings.ReplaceAll(aws.ToString(item.HistoryData), run, "")
		if err := json.Unmarshal([]byte(cut), &data); err != nil {
			t.Fatalf("HistoryData is not JSON: %v (%s)", err, cut)
		}

		summary := strings.ReplaceAll(aws.ToString(item.HistorySummary), run, "")
		records = append(records, historyRecord{Type: item.HistoryItemType, Summary: summary, Data: data})
	}

	return records
}

func TestCloudWatch_DescribeAlarmHistory(t *testing.T) {
	client := newCloudWatchClient(t)
	run := "-" + uniqueSuffix()
	name := "test-alarm-state" + run

	putAlarm(t, client, sumAlarm(name))

	setAlarmState(t, client, name, types.StateValueAlarm, "breached")
	// Neither the same state again nor a new configuration is a state change.
	setAlarmState(t, client, name, types.StateValueAlarm, "breached")

	updated := sumAlarm(name)
	updated.Threshold = aws.Float64(2)
	putAlarm(t, client, updated)

	described := func() types.MetricAlarm {
		alarms := describeAlarms(t, client, &cloudwatch.DescribeAlarmsInput{AlarmNames: []string{name}})
		if len(alarms) != 1 {
			t.Fatalf("alarms = %d, want 1", len(alarms))
		}

		return alarms[0]
	}
	afterUpdate := described()

	// The timestamp of a response has millisecond precision. The requests
	// above put the state change below that long after the alarm's creation.
	before := time.Now().Truncate(time.Millisecond)

	setAlarmState(t, client, name, types.StateValueOk, "recovered")

	if got := aws.ToTime(described().StateUpdatedTimestamp); got.Before(before) {
		t.Errorf("StateUpdatedTimestamp = %v, want the time of SetAlarmState, not before %v", got, before)
	}

	history := func(input cloudwatch.DescribeAlarmHistoryInput) *cloudwatch.DescribeAlarmHistoryOutput {
		if input.AlarmName == nil {
			input.AlarmName = aws.String(name)
		}

		out, err := client.DescribeAlarmHistory(t.Context(), &input)
		if err != nil {
			t.Fatal(err)
		}

		return out
	}

	count := func(input cloudwatch.DescribeAlarmHistoryInput) int {
		return len(history(input).AlarmHistoryItems)
	}

	hourAgo, inAnHour := aws.Time(time.Now().Add(-time.Hour)), aws.Time(time.Now().Add(time.Hour))
	ascending := history(cloudwatch.DescribeAlarmHistoryInput{ScanBy: types.ScanByTimestampAscending})
	counts := map[string]int{
		"stateUpdates": count(cloudwatch.DescribeAlarmHistoryInput{HistoryItemType: types.HistoryItemTypeStateUpdate}),
		"aroundNow":    count(cloudwatch.DescribeAlarmHistoryInput{StartDate: hourAgo, EndDate: inAnHour}),
		"startsLater":  count(cloudwatch.DescribeAlarmHistoryInput{StartDate: inAnHour}),
		"endedBefore":  count(cloudwatch.DescribeAlarmHistoryInput{EndDate: hourAgo}),
		"composite":    count(cloudwatch.DescribeAlarmHistoryInput{AlarmTypes: []types.AlarmType{types.AlarmTypeCompositeAlarm}}),
		"contributor":  count(cloudwatch.DescribeAlarmHistoryInput{AlarmContributorId: aws.String("deadbeef")}),
		"otherAlarm":   count(cloudwatch.DescribeAlarmHistoryInput{AlarmName: aws.String("no-such-alarm")}),
	}

	// An item recorded between two pages does not shift the second one.
	first := history(cloudwatch.DescribeAlarmHistoryInput{MaxRecords: aws.Int32(1)})
	setAlarmState(t, client, name, types.StateValueAlarm, "breached")
	second := history(cloudwatch.DescribeAlarmHistoryInput{MaxRecords: aws.Int32(1), NextToken: first.NextToken})

	if _, err := client.DeleteAlarms(t.Context(), &cloudwatch.DeleteAlarmsInput{AlarmNames: []string{name}}); err != nil {
		t.Fatal(err)
	}

	counts["afterDelete"] = count(cloudwatch.DescribeAlarmHistoryInput{})

	golden.New(t, golden.WithIgnoreFields("alarmConfigurationUpdatedTimestamp"), golden.WithIgnoreOrder(false)).
		Assert(t.Name(), map[string]any{
			"alarmAfterUpdate": []any{afterUpdate.StateValue, aws.ToString(afterUpdate.StateReason), aws.ToFloat64(afterUpdate.Threshold)},
			"history":          historyRecords(t, ascending.AlarmHistoryItems, run),
			"firstPage":        historyRecords(t, first.AlarmHistoryItems, run),
			"secondPage":       historyRecords(t, second.AlarmHistoryItems, run),
			"counts":           counts,
		})
}

// refusal is what a refused request answered.
type refusal struct {
	Status  int
	Code    string
	Message string
}

// refusalFrom returns what the request that failed with err was answered.
func refusalFrom(t *testing.T, err error) refusal {
	t.Helper()

	var (
		apiErr      smithy.APIError
		responseErr *awshttp.ResponseError
	)

	if !errors.As(err, &apiErr) || !errors.As(err, &responseErr) {
		t.Fatalf("expected an API error, got %v", err)
	}

	return refusal{Status: responseErr.HTTPStatusCode(), Code: apiErr.ErrorCode(), Message: apiErr.ErrorMessage()}
}

func TestCloudWatch_RefusedRequests(t *testing.T) {
	client := newCloudWatchClient(t)

	history := func(input cloudwatch.DescribeAlarmHistoryInput) refusal {
		_, err := client.DescribeAlarmHistory(t.Context(), &input)

		return refusalFrom(t, err)
	}

	_, missingErr := client.SetAlarmState(t.Context(), &cloudwatch.SetAlarmStateInput{
		AlarmName:   aws.String("test-no-such-alarm"),
		StateValue:  types.StateValueAlarm,
		StateReason: aws.String("test"),
	})

	put := func(datum types.MetricDatum) refusal {
		datum.MetricName = aws.String("Refused")
		_, err := client.PutMetricData(t.Context(), &cloudwatch.PutMetricDataInput{
			Namespace:  aws.String("Kumo/Refused"),
			MetricData: []types.MetricDatum{datum},
		})

		return refusalFrom(t, err)
	}

	tooMany := make([]types.MetricDatum, 1001)
	for i := range tooMany {
		tooMany[i] = types.MetricDatum{MetricName: aws.String("Refused"), Value: aws.Float64(1)}
	}

	_, tooManyErr := client.PutMetricData(t.Context(), &cloudwatch.PutMetricDataInput{
		Namespace:  aws.String("Kumo/Refused"),
		MetricData: tooMany,
	})

	now := time.Now()
	statistics := func(change func(*cloudwatch.GetMetricStatisticsInput)) refusal {
		input := &cloudwatch.GetMetricStatisticsInput{
			Namespace:  aws.String("Kumo/Refused"),
			MetricName: aws.String("Refused"),
			StartTime:  aws.Time(now.Add(-time.Hour)),
			EndTime:    aws.Time(now),
			Period:     aws.Int32(60),
			Statistics: []types.Statistic{types.StatisticSum},
		}
		change(input)

		_, err := client.GetMetricStatistics(t.Context(), input)

		return refusalFrom(t, err)
	}

	data := func(queries ...types.MetricDataQuery) refusal {
		_, err := client.GetMetricData(t.Context(), &cloudwatch.GetMetricDataInput{
			StartTime:         aws.Time(now.Add(-time.Hour)),
			EndTime:           aws.Time(now),
			MetricDataQueries: queries,
		})

		return refusalFrom(t, err)
	}

	list := func(input cloudwatch.ListMetricsInput) refusal {
		_, err := client.ListMetrics(t.Context(), &input)

		return refusalFrom(t, err)
	}

	expression := func(id, text string) types.MetricDataQuery {
		return types.MetricDataQuery{Id: aws.String(id), Expression: aws.String(text)}
	}

	golden.New(t).Assert(t.Name(), map[string]refusal{
		"idNotLowercase":         data(expression("E1", "TIME_SERIES(1)")),
		"idUsedTwice":            data(expression("e1", "TIME_SERIES(1)"), expression("e1", "TIME_SERIES(2)")),
		"search":                 data(expression("e1", `SEARCH('{Kumo} x', 'Sum', 60)`)),
		"scalarResult":           data(expression("e1", "1 + 1")),
		"listRecentlyActive":     list(cloudwatch.ListMetricsInput{RecentlyActive: "PT1H"}),
		"listNextToken":          list(cloudwatch.ListMetricsInput{NextToken: aws.String("not-a-token")}),
		"setStateOfMissingAlarm": refusalFrom(t, missingErr),
		"historyMaxRecords":      history(cloudwatch.DescribeAlarmHistoryInput{MaxRecords: aws.Int32(101)}),
		"historyNextToken":       history(cloudwatch.DescribeAlarmHistoryInput{NextToken: aws.String("not-a-token")}),
		"historyScanBy":          history(cloudwatch.DescribeAlarmHistoryInput{ScanBy: "Sideways"}),
		"emptyStatisticSet": put(types.MetricDatum{StatisticValues: &types.StatisticSet{
			SampleCount: aws.Float64(0), Sum: aws.Float64(0), Minimum: aws.Float64(0), Maximum: aws.Float64(0),
		}}),
		"countsOfOtherSize":   put(types.MetricDatum{Values: []float64{1, 2}, Counts: []float64{1}}),
		"tooManyData":         refusalFrom(t, tooManyErr),
		"countsWithoutValues": put(types.MetricDatum{Value: aws.Float64(1), Counts: []float64{1}}),
		"valueAndValues":      put(types.MetricDatum{Value: aws.Float64(1), Values: []float64{1}}),
		"tooManyValues":       put(types.MetricDatum{Values: make([]float64, 151)}),
		"tooOld": put(types.MetricDatum{
			Value: aws.Float64(1), Timestamp: aws.Time(now.Add(-15 * 24 * time.Hour)),
		}),
		"tooFarAhead": put(types.MetricDatum{
			Value: aws.Float64(1), Timestamp: aws.Time(now.Add(3 * time.Hour)),
		}),
		"unit":              put(types.MetricDatum{Value: aws.Float64(1), Unit: "Parsecs"}),
		"storageResolution": put(types.MetricDatum{Value: aws.Float64(1), StorageResolution: aws.Int32(30)}),
		"repeatedDimension": put(types.MetricDatum{Value: aws.Float64(1), Dimensions: dimensions("Host", "a", "Host", "b")}),
		"emptyDimension":    put(types.MetricDatum{Value: aws.Float64(1), Dimensions: dimensions("Host", "")}),
		"noStatistics": statistics(func(input *cloudwatch.GetMetricStatisticsInput) {
			input.Statistics = nil
		}),
		"trimmedMean": statistics(func(input *cloudwatch.GetMetricStatisticsInput) {
			input.Statistics, input.ExtendedStatistics = nil, []string{"tm99"}
		}),
		"period": statistics(func(input *cloudwatch.GetMetricStatisticsInput) {
			input.Period = aws.Int32(90)
		}),
		"endBeforeStart": statistics(func(input *cloudwatch.GetMetricStatisticsInput) {
			input.EndTime = aws.Time(now.Add(-2 * time.Hour))
		}),
		"tooManyDatapoints": statistics(func(input *cloudwatch.GetMetricStatisticsInput) {
			input.StartTime = aws.Time(now.Add(-1441 * time.Minute))
		}),
	})
}

// newAlarmActionTarget creates a topic with a queue subscribed to it, which
// receives the messages as they are published.
func newAlarmActionTarget(t *testing.T, topics *sns.Client, queues *sqs.Client, name string) (topicARN string, queueURL *string) {
	t.Helper()

	topic, err := topics.CreateTopic(t.Context(), &sns.CreateTopicInput{Name: aws.String(uniqueName(name))})
	if err != nil {
		t.Fatal(err)
	}

	queue, err := queues.CreateQueue(t.Context(), &sqs.CreateQueueInput{QueueName: aws.String(uniqueName(name))})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = topics.DeleteTopic(context.Background(), &sns.DeleteTopicInput{TopicArn: topic.TopicArn})
		_, _ = queues.DeleteQueue(context.Background(), &sqs.DeleteQueueInput{QueueUrl: queue.QueueUrl})
	})

	attributes, err := queues.GetQueueAttributes(t.Context(), &sqs.GetQueueAttributesInput{
		QueueUrl:       queue.QueueUrl,
		AttributeNames: []sqstypes.QueueAttributeName{sqstypes.QueueAttributeNameQueueArn},
	})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := topics.Subscribe(t.Context(), &sns.SubscribeInput{
		TopicArn:   topic.TopicArn,
		Protocol:   aws.String("sqs"),
		Endpoint:   aws.String(attributes.Attributes[string(sqstypes.QueueAttributeNameQueueArn)]),
		Attributes: map[string]string{"RawMessageDelivery": "true"},
	}); err != nil {
		t.Fatal(err)
	}

	return aws.ToString(topic.TopicArn), queue.QueueUrl
}

// alarmMessage is what a notification of an alarm action says about the change.
type alarmMessage struct {
	AlarmName      string
	OldStateValue  string
	NewStateValue  string
	NewStateReason string
}

// TestCloudWatch_AlarmActions reads what SetAlarmState published: kumo
// publishes before it answers, so no message is still on its way.
func TestCloudWatch_AlarmActions(t *testing.T) {
	client := newCloudWatchClient(t)
	topics, queues := newSNSClient(t), newSQSClient(t)
	alarmTopic, alarmQueue := newAlarmActionTarget(t, topics, queues, "test-alarm-action")
	okTopic, okQueue := newAlarmActionTarget(t, topics, queues, "test-ok-action")

	for name, enabled := range map[string]bool{"test-action-alarm": true, "test-action-alarm-muted": false} {
		input := sumAlarm(name)
		input.ActionsEnabled = aws.Bool(enabled)
		input.AlarmActions = []string{alarmTopic}
		input.OKActions = []string{okTopic}
		putAlarm(t, client, input)
	}

	setAlarmState(t, client, "test-action-alarm-muted", types.StateValueAlarm, "muted")
	setAlarmState(t, client, "test-action-alarm", types.StateValueAlarm, "breached")
	setAlarmState(t, client, "test-action-alarm", types.StateValueOk, "recovered")

	received := func(queueURL *string) []alarmMessage {
		out, err := queues.ReceiveMessage(t.Context(), &sqs.ReceiveMessageInput{QueueUrl: queueURL, MaxNumberOfMessages: 10})
		if err != nil {
			t.Fatal(err)
		}

		messages := []alarmMessage{}

		for _, raw := range out.Messages {
			var message alarmMessage
			if err := json.Unmarshal([]byte(aws.ToString(raw.Body)), &message); err != nil {
				t.Fatalf("notification is not JSON: %v (%s)", err, aws.ToString(raw.Body))
			}

			messages = append(messages, message)
		}

		return messages
	}

	golden.New(t).Assert(t.Name(), map[string][]alarmMessage{
		"alarmActions": received(alarmQueue),
		"okActions":    received(okQueue),
	})
}

func TestCloudWatch_Tags(t *testing.T) {
	client := newCloudWatchClient(t)
	name := "test-tagged-alarm"
	putAlarm(t, client, sumAlarm(name))

	alarms := describeAlarms(t, client, &cloudwatch.DescribeAlarmsInput{AlarmNames: []string{name}})
	if len(alarms) != 1 {
		t.Fatalf("alarms = %d, want 1", len(alarms))
	}

	arn := alarms[0].AlarmArn

	tag := func(pairs ...string) {
		tags := make([]types.Tag, 0, len(pairs)/2)
		for i := 0; i < len(pairs); i += 2 {
			tags = append(tags, types.Tag{Key: aws.String(pairs[i]), Value: aws.String(pairs[i+1])})
		}

		if _, err := client.TagResource(t.Context(), &cloudwatch.TagResourceInput{ResourceARN: arn, Tags: tags}); err != nil {
			t.Fatal(err)
		}
	}

	list := func() []types.Tag {
		out, err := client.ListTagsForResource(t.Context(), &cloudwatch.ListTagsForResourceInput{ResourceARN: arn})
		if err != nil {
			t.Fatal(err)
		}

		return out.Tags
	}

	tag("Environment", "Production", "Team", "Platform")
	// A second call adds keys and overwrites the value of one already there.
	tag("Environment", "Staging", "Cost", "42")
	tagged := list()

	if _, err := client.UntagResource(t.Context(), &cloudwatch.UntagResourceInput{
		ResourceARN: arn, TagKeys: []string{"Team"},
	}); err != nil {
		t.Fatal(err)
	}

	golden.New(t).Assert(t.Name(), map[string][]types.Tag{"tagged": tagged, "untagged": list()})
}

// recordAlarmHistory creates an alarm, moves it to ALARM and then OK, and
// returns its name, which is unique because history outlives the alarm.
func recordAlarmHistory(t *testing.T, client *cloudwatch.Client) string {
	t.Helper()

	alarmName := "test-alarm-history-" + uniqueSuffix()
	putAlarm(t, client, sumAlarm(alarmName))
	setAlarmState(t, client, alarmName, types.StateValueAlarm, "test")
	setAlarmState(t, client, alarmName, types.StateValueOk, "test")

	return alarmName
}
