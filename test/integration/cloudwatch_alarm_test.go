//go:build integration

package integration

import (
	"context"
	"encoding/json"
	"math"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatch"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatch/types"
	"github.com/aws/aws-sdk-go-v2/service/sns"
	"github.com/aws/aws-sdk-go-v2/service/sqs"
	"github.com/sivchari/golden"
)

// Fields of a described alarm that differ on every run.
var alarmTimes = []string{"AlarmConfigurationUpdatedTimestamp", "StateUpdatedTimestamp", "StateTransitionedTimestamp"}

func TestCloudWatch_AlarmSettings(t *testing.T) {
	client := newCloudWatchClient(t)
	name := "test-alarm-settings"

	input := &cloudwatch.PutMetricAlarmInput{
		AlarmName:          aws.String(name),
		Namespace:          aws.String("Kumo/AlarmSettings"),
		MetricName:         aws.String("Latency"),
		ExtendedStatistic:  aws.String("p99"),
		Unit:               types.StandardUnitMilliseconds,
		Period:             aws.Int32(60),
		EvaluationPeriods:  aws.Int32(3),
		DatapointsToAlarm:  aws.Int32(2),
		Threshold:          aws.Float64(100),
		ComparisonOperator: types.ComparisonOperatorGreaterThanThreshold,
		// Keeps the state, so that evaluation does not change what is read.
		TreatMissingData: aws.String("ignore"),

		EvaluateLowSampleCountPercentile: aws.String("ignore"),
		InsufficientDataActions:          []string{"arn:aws:sns:us-east-1:000000000000:test-alarm-insufficient"},
		Tags:                             []types.Tag{{Key: aws.String("Team"), Value: aws.String("platform")}},
	}
	putAlarm(t, client, input)

	// Tags of an existing alarm change only through TagResource.
	input.Tags = []types.Tag{{Key: aws.String("Team"), Value: aws.String("other")}}
	putAlarm(t, client, input)

	alarms := describeAlarms(t, client, &cloudwatch.DescribeAlarmsInput{AlarmNames: []string{name}})
	if len(alarms) != 1 {
		t.Fatalf("alarms = %d, want 1", len(alarms))
	}

	tags, err := client.ListTagsForResource(t.Context(), &cloudwatch.ListTagsForResourceInput{ResourceARN: alarms[0].AlarmArn})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields(alarmTimes...)).Assert(t.Name(), map[string]any{
		"alarm": alarms[0],
		"tags":  tags.Tags,
	})
}

// mathAlarm returns an alarm on the share of requests that failed.
func mathAlarm(name string) *cloudwatch.PutMetricAlarmInput {
	metric := func(id, metricName string) types.MetricDataQuery {
		return types.MetricDataQuery{
			Id:         aws.String(id),
			ReturnData: aws.Bool(false),
			MetricStat: &types.MetricStat{
				Metric: &types.Metric{
					Namespace: aws.String("Kumo/MathAlarm"), MetricName: aws.String(metricName),
					Dimensions: dimensions("Host", "a"),
				},
				Period: aws.Int32(60),
				Stat:   aws.String("Sum"),
			},
		}
	}

	return &cloudwatch.PutMetricAlarmInput{
		AlarmName:          aws.String(name),
		EvaluationPeriods:  aws.Int32(1),
		Threshold:          aws.Float64(5),
		ComparisonOperator: types.ComparisonOperatorGreaterThanThreshold,
		Metrics: []types.MetricDataQuery{
			metric("errors", "Errors"),
			metric("requests", "Requests"),
			{Id: aws.String("rate"), Expression: aws.String("100 * errors / requests"), Label: aws.String("error rate")},
		},
	}
}

func TestCloudWatch_MetricMathAlarm(t *testing.T) {
	client := newCloudWatchClient(t)
	name := "test-math-alarm"
	putAlarm(t, client, mathAlarm(name))

	alarms := describeAlarms(t, client, &cloudwatch.DescribeAlarmsInput{AlarmNames: []string{name}})

	var query struct {
		Metrics []struct {
			ID         string `xml:"Id"`
			Expression string `xml:"Expression"`
			Label      string `xml:"Label"`
			ReturnData string `xml:"ReturnData"`
			MetricName string `xml:"MetricStat>Metric>MetricName"`
			Dimension  string `xml:"MetricStat>Metric>Dimensions>member>Value"`
			Period     int    `xml:"MetricStat>Period"`
			Stat       string `xml:"MetricStat>Stat"`
		} `xml:"DescribeAlarmsResult>MetricAlarms>member>Metrics>member"`
	}

	postCloudWatchQuery(t.Context(), t, "DescribeAlarms", url.Values{"AlarmNames.member.1": {name}}, &query)

	golden.New(t, golden.WithIgnoreFields(alarmTimes...)).Assert(t.Name(), map[string]any{
		"alarms":       alarms,
		"queryMetrics": query.Metrics,
	})
}

// refusedRequest is a request that kumo must refuse.
type refusedRequest struct {
	name string
	send func(t *testing.T) error
}

// assertRefusals sends each request in a subtest of its own, so that one kumo
// accepts does not hide the others, and compares the answers with golden.
func assertRefusals(t *testing.T, requests []refusedRequest) {
	t.Helper()

	refusals := map[string]refusal{}

	for _, request := range requests {
		t.Run(request.name, func(t *testing.T) {
			refusals[request.name] = refusalFrom(t, request.send(t))
		})
	}

	golden.New(t).Assert(t.Name(), refusals)
}

// refusedAlarm is a PutMetricAlarm of base after change, on an alarm of its
// own name.
func refusedAlarm(
	client *cloudwatch.Client,
	name string,
	base func(string) *cloudwatch.PutMetricAlarmInput,
	change func(*cloudwatch.PutMetricAlarmInput),
) refusedRequest {
	return refusedRequest{name: name, send: func(t *testing.T) error {
		input := base("test-refused-" + name)
		change(input)

		_, err := client.PutMetricAlarm(t.Context(), input)

		// For a request that is accepted after all.
		t.Cleanup(func() {
			_, _ = client.DeleteAlarms(context.Background(), &cloudwatch.DeleteAlarmsInput{AlarmNames: []string{aws.ToString(input.AlarmName)}})
		})

		return err
	}}
}

func TestCloudWatch_RefusedMetricMathAlarms(t *testing.T) {
	client := newCloudWatchClient(t)
	expression := func(text string) func(*cloudwatch.PutMetricAlarmInput) {
		return func(input *cloudwatch.PutMetricAlarmInput) {
			input.Metrics[2].Expression = aws.String(text)
		}
	}
	math := func(name string, change func(*cloudwatch.PutMetricAlarmInput)) refusedRequest {
		return refusedAlarm(client, name, mathAlarm, change)
	}

	assertRefusals(t, []refusedRequest{
		math("metricNameAndMetrics", func(input *cloudwatch.PutMetricAlarmInput) {
			input.MetricName = aws.String("Errors")
		}),
		math("periodAndMetrics", func(input *cloudwatch.PutMetricAlarmInput) { input.Period = aws.Int32(60) }),
		math("namespaceAndMetrics", func(input *cloudwatch.PutMetricAlarmInput) { input.Namespace = aws.String("Kumo") }),
		math("dimensionsAndMetrics", func(input *cloudwatch.PutMetricAlarmInput) { input.Dimensions = dimensions("Host", "a") }),
		math("unitAndMetrics", func(input *cloudwatch.PutMetricAlarmInput) { input.Unit = types.StandardUnitCount }),
		math("statisticAndMetrics", func(input *cloudwatch.PutMetricAlarmInput) { input.Statistic = types.StatisticSum }),
		math("extendedStatisticAndMetrics", func(input *cloudwatch.PutMetricAlarmInput) {
			input.ExtendedStatistic = aws.String("p99")
		}),
		math("duplicateId", func(input *cloudwatch.PutMetricAlarmInput) { input.Metrics[1].Id = aws.String("errors") }),
		math("elevenMetrics", func(input *cloudwatch.PutMetricAlarmInput) {
			for i := range 9 {
				metric := input.Metrics[0]
				metric.Id = aws.String("extra" + strconv.Itoa(i))
				input.Metrics = append(input.Metrics, metric)
			}
		}),
		math("elevenExpressions", func(input *cloudwatch.PutMetricAlarmInput) {
			for i := range 10 {
				input.Metrics = append(input.Metrics, types.MetricDataQuery{
					Id: aws.String("extra" + strconv.Itoa(i)), Expression: aws.String("errors"), ReturnData: aws.Bool(false),
				})
			}
		}),
		math("twoReturned", func(input *cloudwatch.PutMetricAlarmInput) { input.Metrics[0].ReturnData = aws.Bool(true) }),
		math("noneReturned", func(input *cloudwatch.PutMetricAlarmInput) { input.Metrics[2].ReturnData = aws.Bool(false) }),
		math("search", expression(`SEARCH('{Kumo} x', 'Sum', 60)`)),
		math("unknownId", expression("errors / missing")),
		math("scalar", expression("SUM(errors)")),
		math("severalSeries", expression("METRICS()")),
	})
}

// validAlarm returns an alarm that kumo accepts.
func validAlarm(name string) *cloudwatch.PutMetricAlarmInput {
	return &cloudwatch.PutMetricAlarmInput{
		AlarmName:          aws.String(name),
		Namespace:          aws.String("Kumo/Refused"),
		MetricName:         aws.String("Errors"),
		Statistic:          types.StatisticSum,
		Period:             aws.Int32(60),
		EvaluationPeriods:  aws.Int32(1),
		Threshold:          aws.Float64(1),
		ComparisonOperator: types.ComparisonOperatorGreaterThanThreshold,
	}
}

func TestCloudWatch_RefusedAlarms(t *testing.T) {
	client := newCloudWatchClient(t)
	refused := func(name string, change func(*cloudwatch.PutMetricAlarmInput)) refusedRequest {
		return refusedAlarm(client, name, validAlarm, change)
	}
	long := func(length int) *string { return aws.String(strings.Repeat("a", length)) }
	sixActions := slices.Repeat([]string{"arn:aws:sns:us-east-1:000000000000:test-refused"}, 6)

	tags := make([]types.Tag, 51)
	for i := range tags {
		tags[i] = types.Tag{Key: aws.String(strconv.Itoa(i)), Value: aws.String("v")}
	}

	assertRefusals(t, []refusedRequest{
		refused("longName", func(in *cloudwatch.PutMetricAlarmInput) { in.AlarmName = long(256) }),
		refused("longDescription", func(in *cloudwatch.PutMetricAlarmInput) { in.AlarmDescription = long(1025) }),
		refused("sixAlarmActions", func(in *cloudwatch.PutMetricAlarmInput) { in.AlarmActions = sixActions }),
		refused("sixOKActions", func(in *cloudwatch.PutMetricAlarmInput) { in.OKActions = sixActions }),
		refused("sixInsufficientDataActions", func(in *cloudwatch.PutMetricAlarmInput) { in.InsufficientDataActions = sixActions }),
		refused("tooManyTags", func(in *cloudwatch.PutMetricAlarmInput) { in.Tags = tags }),
		refused("noStatistic", func(in *cloudwatch.PutMetricAlarmInput) { in.Statistic = "" }),
		refused("bothStatistics", func(in *cloudwatch.PutMetricAlarmInput) { in.ExtendedStatistic = aws.String("p99") }),
		refused("unknownStatistic", func(in *cloudwatch.PutMetricAlarmInput) { in.Statistic = "Median" }),
		refused("unknownExtendedStatistic", func(in *cloudwatch.PutMetricAlarmInput) {
			in.Statistic, in.ExtendedStatistic = "", aws.String("q99")
		}),
		refused("noPeriod", func(in *cloudwatch.PutMetricAlarmInput) { in.Period = nil }),
		refused("oddPeriod", func(in *cloudwatch.PutMetricAlarmInput) { in.Period = aws.Int32(45) }),
		refused("unknownUnit", func(in *cloudwatch.PutMetricAlarmInput) { in.Unit = "Apples" }),
		refused("emptyDimensionValue", func(in *cloudwatch.PutMetricAlarmInput) { in.Dimensions = dimensions("Host", "") }),
		refused("unknownOperator", func(in *cloudwatch.PutMetricAlarmInput) { in.ComparisonOperator = "Bigger" }),
		refused("anomalyOperator", func(in *cloudwatch.PutMetricAlarmInput) {
			in.ComparisonOperator = types.ComparisonOperatorGreaterThanUpperThreshold
		}),
		refused("noThreshold", func(in *cloudwatch.PutMetricAlarmInput) { in.Threshold = nil }),
		refused("thresholdNotANumber", func(in *cloudwatch.PutMetricAlarmInput) { in.Threshold = aws.Float64(math.NaN()) }),
		refused("zeroEvaluationPeriods", func(in *cloudwatch.PutMetricAlarmInput) { in.EvaluationPeriods = aws.Int32(0) }),
		refused("zeroDatapointsToAlarm", func(in *cloudwatch.PutMetricAlarmInput) { in.DatapointsToAlarm = aws.Int32(0) }),
		refused("datapointsAbovePeriods", func(in *cloudwatch.PutMetricAlarmInput) { in.DatapointsToAlarm = aws.Int32(2) }),
		refused("unknownTreatMissingData", func(in *cloudwatch.PutMetricAlarmInput) { in.TreatMissingData = aws.String("sometimes") }),
		refused("unknownLowSampleTreatment", func(in *cloudwatch.PutMetricAlarmInput) {
			in.EvaluateLowSampleCountPercentile = aws.String("maybe")
		}),
		refused("moreThanADay", func(in *cloudwatch.PutMetricAlarmInput) { in.EvaluationPeriods = aws.Int32(1441) }),
		refused("moreThanAWeek", func(in *cloudwatch.PutMetricAlarmInput) {
			in.Period, in.EvaluationPeriods = aws.Int32(3600), aws.Int32(169)
		}),
		refusedAlarm(client, "mathMoreThanADay", mathAlarm, func(in *cloudwatch.PutMetricAlarmInput) {
			in.EvaluationPeriods = aws.Int32(1441)
		}),
		refusedAlarm(client, "mathOddPeriod", mathAlarm, func(in *cloudwatch.PutMetricAlarmInput) {
			in.Metrics[0].MetricStat.Period = aws.Int32(5)
		}),
	})
}

func TestCloudWatch_DeleteAlarms_SomeMissing(t *testing.T) {
	client := newCloudWatchClient(t)
	prefix := "test-delete-some-"
	putAlarm(t, client, validAlarm(prefix+"a"))
	putAlarm(t, client, validAlarm(prefix+"b"))

	_, err := client.DeleteAlarms(t.Context(), &cloudwatch.DeleteAlarmsInput{
		AlarmNames: []string{prefix + "a", prefix + "none", prefix + "b"},
	})

	golden.New(t).Assert(t.Name(), map[string]any{
		"refused": refusalFrom(t, err),
		"left": alarmNames(describeAlarms(t, client, &cloudwatch.DescribeAlarmsInput{
			AlarmNamePrefix: aws.String(prefix),
		})),
	})
}

func TestCloudWatch_DeleteAlarms_TooManyNames(t *testing.T) {
	client := newCloudWatchClient(t)
	names := make([]string, 101)

	for i := range names {
		names[i] = "test-delete-too-many-" + strconv.Itoa(i)
	}

	_, err := client.DeleteAlarms(t.Context(), &cloudwatch.DeleteAlarmsInput{AlarmNames: names})

	golden.New(t).Assert(t.Name(), refusalFrom(t, err))
}

func TestCloudWatch_DescribeAlarms_PagesAndFilters(t *testing.T) {
	client := newCloudWatchClient(t)
	prefix := "test-page-alarms-"
	topic := "arn:aws:sns:us-east-1:000000000000:test-page-"

	for name, change := range map[string]func(*cloudwatch.PutMetricAlarmInput){
		"a": func(in *cloudwatch.PutMetricAlarmInput) { in.AlarmActions = []string{topic + "alarm"} },
		"b": func(in *cloudwatch.PutMetricAlarmInput) { in.OKActions = []string{topic + "ok"} },
		"c": func(in *cloudwatch.PutMetricAlarmInput) {
			in.InsufficientDataActions = []string{topic + "insufficient"}
		},
	} {
		input := validAlarm(prefix + name)
		change(input)
		putAlarm(t, client, input)
	}

	list := func(input cloudwatch.DescribeAlarmsInput) []string {
		if input.AlarmNames == nil {
			input.AlarmNamePrefix = aws.String(prefix)
		}

		return alarmNames(describeAlarms(t, client, &input))
	}

	first, err := client.DescribeAlarms(t.Context(), &cloudwatch.DescribeAlarmsInput{
		AlarmNamePrefix: aws.String(prefix), MaxRecords: aws.Int32(2),
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t).Assert(t.Name(), map[string]any{
		"firstPage":      alarmNames(first.MetricAlarms),
		"secondPage":     list(cloudwatch.DescribeAlarmsInput{MaxRecords: aws.Int32(2), NextToken: first.NextToken}),
		"composite":      list(cloudwatch.DescribeAlarmsInput{AlarmTypes: []types.AlarmType{types.AlarmTypeCompositeAlarm}}),
		"children":       list(cloudwatch.DescribeAlarmsInput{ChildrenOfAlarmName: aws.String(prefix + "a")}),
		"okAction":       list(cloudwatch.DescribeAlarmsInput{ActionPrefix: aws.String(topic + "ok")}),
		"noSuchAction":   list(cloudwatch.DescribeAlarmsInput{ActionPrefix: aws.String(topic + "none")}),
		"everyAlarmType": list(cloudwatch.DescribeAlarmsInput{AlarmTypes: types.AlarmType("").Values()}),
	})
}

func TestCloudWatch_DescribeAlarms_Refused(t *testing.T) {
	client := newCloudWatchClient(t)
	refused := func(name string, input cloudwatch.DescribeAlarmsInput) refusedRequest {
		return refusedRequest{name: name, send: func(t *testing.T) error {
			_, err := client.DescribeAlarms(t.Context(), &input)

			return err
		}}
	}

	assertRefusals(t, []refusedRequest{
		refused("namesAndPrefix", cloudwatch.DescribeAlarmsInput{
			AlarmNames: []string{"a"}, AlarmNamePrefix: aws.String("a"),
		}),
		refused("tooManyNames", cloudwatch.DescribeAlarmsInput{AlarmNames: slices.Repeat([]string{"a"}, 101)}),
		refused("zeroRecords", cloudwatch.DescribeAlarmsInput{MaxRecords: aws.Int32(0)}),
		refused("tooManyRecords", cloudwatch.DescribeAlarmsInput{MaxRecords: aws.Int32(101)}),
		refused("unknownState", cloudwatch.DescribeAlarmsInput{StateValue: "BROKEN"}),
		refused("unknownAlarmType", cloudwatch.DescribeAlarmsInput{AlarmTypes: []types.AlarmType{"AnomalyAlarm"}}),
		refused("unusableNextToken", cloudwatch.DescribeAlarmsInput{NextToken: aws.String("!!!")}),
	})
}

func TestCLI_CloudWatch_DescribeAlarmHistory_EveryPage(t *testing.T) {
	client := newCloudWatchClient(t)
	name := "test-cli-history-pages-" + uniqueSuffix()
	putAlarm(t, client, validAlarm(name))

	// One more state change than the largest page holds.
	const changes = 101

	for i := range changes {
		setAlarmState(t, client, name, []types.StateValue{types.StateValueAlarm, types.StateValueOk}[i%2], "test")
	}

	var history struct {
		AlarmHistoryItems []json.RawMessage
		NextToken         *string
	}

	out := runCLI(t, "cloudwatch", "describe-alarm-history", "--alarm-name", name, "--history-item-type", "StateUpdate")
	if err := json.Unmarshal(out, &history); err != nil {
		t.Fatal(err)
	}

	if len(history.AlarmHistoryItems) != changes || history.NextToken != nil {
		t.Errorf("got %d items and NextToken %v, want %d and none", len(history.AlarmHistoryItems), history.NextToken, changes)
	}
}

func TestCloudWatch_SetAlarmState_ActsOnChange(t *testing.T) {
	client := newCloudWatchClient(t)
	topics, queues := newSNSClient(t), newSQSClient(t)
	topic, queueURL := newAlarmActionTarget(t, topics, queues, "test-state-change")
	name := "test-state-change"

	// The envelope of SNS holds the subject, which raw delivery leaves out.
	subscriptions, err := topics.ListSubscriptionsByTopic(t.Context(), &sns.ListSubscriptionsByTopicInput{TopicArn: &topic})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := topics.SetSubscriptionAttributes(t.Context(), &sns.SetSubscriptionAttributesInput{
		SubscriptionArn: subscriptions.Subscriptions[0].SubscriptionArn,
		AttributeName:   aws.String("RawMessageDelivery"),
		AttributeValue:  aws.String("false"),
	}); err != nil {
		t.Fatal(err)
	}

	input := validAlarm(name)
	input.AlarmActions, input.OKActions, input.InsufficientDataActions = []string{topic}, []string{topic}, []string{topic}
	putAlarm(t, client, input)

	set := func(state types.StateValue, reason string, data *string) map[string]any {
		if _, err := client.SetAlarmState(t.Context(), &cloudwatch.SetAlarmStateInput{
			AlarmName: &name, StateValue: state, StateReason: &reason, StateReasonData: data,
		}); err != nil {
			t.Fatal(err)
		}

		alarm := describeAlarms(t, client, &cloudwatch.DescribeAlarmsInput{AlarmNames: []string{name}})[0]

		return map[string]any{"reason": alarm.StateReason, "data": alarm.StateReasonData}
	}

	states := []map[string]any{
		set(types.StateValueAlarm, "breached", aws.String(`{"value":2}`)),
		set(types.StateValueAlarm, "still breached", nil),
		set(types.StateValueOk, "recovered", aws.String(`[1]`)),
		set(types.StateValueInsufficientData, "gone", nil),
	}

	out, err := queues.ReceiveMessage(t.Context(), &sqs.ReceiveMessageInput{QueueUrl: queueURL, MaxNumberOfMessages: 10})
	if err != nil {
		t.Fatal(err)
	}

	subjects := []string{}

	for _, raw := range out.Messages {
		var envelope struct{ Subject string }
		if err := json.Unmarshal([]byte(aws.ToString(raw.Body)), &envelope); err != nil {
			t.Fatal(err)
		}

		subjects = append(subjects, envelope.Subject)
	}

	golden.New(t).Assert(t.Name(), map[string]any{"states": states, "subjects": subjects})
}

func TestCloudWatch_SetAlarmState_Refused(t *testing.T) {
	client := newCloudWatchClient(t)
	name := "test-state-refused"
	putAlarm(t, client, validAlarm(name))

	refused := func(label string, change func(*cloudwatch.SetAlarmStateInput)) refusedRequest {
		return refusedRequest{name: label, send: func(t *testing.T) error {
			input := &cloudwatch.SetAlarmStateInput{
				AlarmName: &name, StateValue: types.StateValueAlarm, StateReason: aws.String("test"),
			}
			change(input)

			_, err := client.SetAlarmState(t.Context(), input)

			return err
		}}
	}

	assertRefusals(t, []refusedRequest{
		refused("emptyAlarmName", func(in *cloudwatch.SetAlarmStateInput) { in.AlarmName = aws.String("") }),
		refused("unknownState", func(in *cloudwatch.SetAlarmStateInput) { in.StateValue = "BROKEN" }),
		refused("longReason", func(in *cloudwatch.SetAlarmStateInput) { in.StateReason = aws.String(strings.Repeat("a", 1024)) }),
		refused("longReasonData", func(in *cloudwatch.SetAlarmStateInput) {
			in.StateReasonData = aws.String(`["` + strings.Repeat("a", 4000) + `"]`)
		}),
		refused("reasonDataNotJSON", func(in *cloudwatch.SetAlarmStateInput) { in.StateReasonData = aws.String("{") }),
		refused("reasonDataScalar", func(in *cloudwatch.SetAlarmStateInput) { in.StateReasonData = aws.String("1") }),
	})
}

// The SDK refuses to send a SetAlarmState without StateReason or StateValue.
func TestCloudWatch_JSONProtocol_SetAlarmStateWithoutMembers(t *testing.T) {
	client := newCloudWatchClient(t)
	name := "test-json-state-without-members"
	putAlarm(t, client, validAlarm(name))

	answers := map[string]any{}

	for label, member := range map[string]string{
		"withoutStateReason": `"StateValue":"ALARM"`,
		"withoutStateValue":  `"StateReason":"test"`,
	} {
		response := sendCloudWatchJSON(t.Context(), t, "SetAlarmState", `{"AlarmName":"`+name+`",`+member+`}`)
		answers[label] = map[string]any{"status": response.status, "body": string(response.body)}
	}

	golden.New(t).Assert(t.Name(), answers)
}

// A deleted alarm and an alarm never created have no tags to read or change.
func TestCloudWatch_Tags_Refused(t *testing.T) {
	client := newCloudWatchClient(t)
	name := "test-tags-refused"
	arn := "arn:aws:cloudwatch:us-east-1:000000000000:alarm:" + name
	tags := []types.Tag{{Key: aws.String("Team"), Value: aws.String("platform")}}

	deleted := validAlarm(name)
	deleted.Tags = tags
	putAlarm(t, client, deleted)

	if _, err := client.DeleteAlarms(t.Context(), &cloudwatch.DeleteAlarmsInput{AlarmNames: []string{name}}); err != nil {
		t.Fatal(err)
	}

	full := validAlarm("test-tags-full")
	putAlarm(t, client, full)

	many := make([]types.Tag, 51)
	for i := range many {
		many[i] = types.Tag{Key: aws.String(strconv.Itoa(i)), Value: aws.String("v")}
	}

	tag := func(label, resource string, add []types.Tag) refusedRequest {
		return refusedRequest{name: label, send: func(t *testing.T) error {
			_, err := client.TagResource(t.Context(), &cloudwatch.TagResourceInput{ResourceARN: &resource, Tags: add})

			return err
		}}
	}

	assertRefusals(t, []refusedRequest{
		{name: "list", send: func(t *testing.T) error {
			_, err := client.ListTagsForResource(t.Context(), &cloudwatch.ListTagsForResourceInput{ResourceARN: &arn})

			return err
		}},
		{name: "untag", send: func(t *testing.T) error {
			_, err := client.UntagResource(t.Context(), &cloudwatch.UntagResourceInput{ResourceARN: &arn, TagKeys: []string{"Team"}})

			return err
		}},
		tag("tag", arn, tags),
		tag("moreThanFifty", "arn:aws:cloudwatch:us-east-1:000000000000:alarm:test-tags-full", many),
	})
}

func TestCloudWatch_AlarmHistory_ActionsAndDeletion(t *testing.T) {
	client := newCloudWatchClient(t)
	topic, _ := newAlarmActionTarget(t, newSNSClient(t), newSQSClient(t), "test-history-action")
	name := "test-history-actions-" + uniqueSuffix()

	input := validAlarm(name)
	input.AlarmActions = []string{topic, "arn:aws:automate:us-east-1:ec2:stop"}
	putAlarm(t, client, input)

	if _, err := client.SetAlarmState(t.Context(), &cloudwatch.SetAlarmStateInput{
		AlarmName: &name, StateValue: types.StateValueAlarm,
		StateReason: aws.String("breached"), StateReasonData: aws.String(`{"value":2}`),
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := client.DeleteAlarms(t.Context(), &cloudwatch.DeleteAlarmsInput{AlarmNames: []string{name}}); err != nil {
		t.Fatal(err)
	}

	out, err := client.DescribeAlarmHistory(t.Context(), &cloudwatch.DescribeAlarmHistoryInput{
		AlarmName: &name, ScanBy: types.ScanByTimestampAscending,
	})
	if err != nil {
		t.Fatal(err)
	}

	stable := strings.NewReplacer(topic, "TOPIC", name, "NAME")
	items := []map[string]any{}

	for _, item := range out.AlarmHistoryItems {
		var data map[string]any
		if err := json.Unmarshal([]byte(aws.ToString(item.HistoryData)), &data); err != nil {
			t.Fatal(err)
		}

		entry := map[string]any{"type": item.HistoryItemType, "summary": stable.Replace(aws.ToString(item.HistorySummary))}

		switch item.HistoryItemType {
		case types.HistoryItemTypeAction:
			entry["actionState"] = data["actionState"]
			entry["failed"] = data["error"] != nil
		case types.HistoryItemTypeStateUpdate:
			entry["newState"] = data["newState"]
		case types.HistoryItemTypeConfigurationUpdate:
			entry["change"] = data["type"]
		}

		items = append(items, entry)
	}

	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name(), items)
}

// queryAlarm is what terraform-provider-aws reads back of an alarm.
type queryAlarm struct {
	Dimensions []struct {
		Name  string `xml:"Name"`
		Value string `xml:"Value"`
	} `xml:"Dimensions>member"`
	AlarmActions            []string `xml:"AlarmActions>member"`
	OKActions               []string `xml:"OKActions>member"`
	InsufficientDataActions []string `xml:"InsufficientDataActions>member"`
	TreatMissingData        string   `xml:"TreatMissingData"`
	DatapointsToAlarm       int      `xml:"DatapointsToAlarm"`
	ExtendedStatistic       string   `xml:"ExtendedStatistic"`
	Unit                    string   `xml:"Unit"`

	EvaluateLowSampleCountPercentile string `xml:"EvaluateLowSampleCountPercentile"`
}

func TestCloudWatch_QueryProtocol_AlarmSettings(t *testing.T) {
	client := newCloudWatchClient(t)
	name := "test-query-alarm-settings"

	t.Cleanup(func() {
		// The context of the test is canceled before its cleanups run.
		_, _ = client.DeleteAlarms(context.WithoutCancel(t.Context()),
			&cloudwatch.DeleteAlarmsInput{AlarmNames: []string{name}})
	})

	postCloudWatchQuery(t.Context(), t, "PutMetricAlarm", url.Values{
		"AlarmName":                        {name},
		"Namespace":                        {"Kumo/AlarmSettings"},
		"MetricName":                       {"Latency"},
		"ExtendedStatistic":                {"p50"},
		"Unit":                             {"Seconds"},
		"Period":                           {"60"},
		"EvaluationPeriods":                {"2"},
		"DatapointsToAlarm":                {"1"},
		"Threshold":                        {"5"},
		"ComparisonOperator":               {"LessThanThreshold"},
		"TreatMissingData":                 {"ignore"},
		"EvaluateLowSampleCountPercentile": {"evaluate"},
		"Dimensions.member.1.Name":         {"Host"},
		"Dimensions.member.1.Value":        {"7"},
		"AlarmActions.member.1":            {"arn:aws:sns:us-east-1:000000000000:test-query-alarm"},
		"OKActions.member.1":               {"arn:aws:sns:us-east-1:000000000000:test-query-ok"},
		"InsufficientDataActions.member.1": {"arn:aws:sns:us-east-1:000000000000:test-query-insufficient"},
	}, &emptyReply{})

	var described struct {
		Alarms []queryAlarm `xml:"DescribeAlarmsResult>MetricAlarms>member"`
	}

	postCloudWatchQuery(t.Context(), t, "DescribeAlarms", url.Values{"AlarmNames.member.1": {name}}, &described)

	golden.New(t).Assert(t.Name(), described.Alarms)
}
