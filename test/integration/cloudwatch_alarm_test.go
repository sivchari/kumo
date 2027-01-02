//go:build integration

package integration

import (
	"net/url"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatch"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatch/types"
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
		TreatMissingData:   aws.String("notBreaching"),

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
		_, _ = client.DeleteAlarms(t.Context(), &cloudwatch.DeleteAlarmsInput{AlarmNames: []string{name}})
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
