//go:build integration

package integration

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	v4 "github.com/aws/aws-sdk-go-v2/aws/signer/v4"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatch"
	"github.com/sivchari/golden"
)

// These tests send hand-built HTTP requests instead of going through an SDK:
// aws-sdk-go-v2 always speaks RPC v2 CBOR to CloudWatch, so it cannot produce
// the AWS JSON 1.0 requests of aws-sdk-js-v3, boto3 and AWS CLI v2, nor the
// Query requests of older SDKs.

// wireResponse is what a hand-built request was answered with.
type wireResponse struct {
	status int
	header http.Header
	body   []byte
}

// postCloudWatch sends a SigV4-signed request.
func postCloudWatch(ctx context.Context, t *testing.T, header http.Header, body string) wireResponse {
	t.Helper()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, testEndpoint()+"/", bytes.NewReader([]byte(body)))
	if err != nil {
		t.Fatal(err)
	}

	req.Header = header

	creds, err := awsConfig(t).Credentials.Retrieve(ctx)
	if err != nil {
		t.Fatal(err)
	}

	sum := sha256.Sum256([]byte(body))
	if err := v4.NewSigner().SignHTTP(ctx, creds, req, hex.EncodeToString(sum[:]), "monitoring", testRegion(), time.Now()); err != nil {
		t.Fatal(err)
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}

	return wireResponse{status: resp.StatusCode, header: resp.Header, body: respBody}
}

// sendCloudWatchJSON sends an AWS JSON 1.0 request, the wire format
// aws-sdk-js-v3 uses for CloudWatch.
func sendCloudWatchJSON(ctx context.Context, t *testing.T, action, body string) wireResponse {
	t.Helper()

	header := http.Header{}
	header.Set("Content-Type", "application/x-amz-json-1.0")
	header.Set("X-Amz-Target", "GraniteServiceVersion20100801."+action)

	resp := postCloudWatch(ctx, t, header, body)
	if got := resp.header.Get("Content-Type"); got != "application/x-amz-json-1.0" {
		t.Fatalf("%s: Content-Type = %q, want application/x-amz-json-1.0; body=%s", action, got, resp.body)
	}

	return resp
}

// postCloudWatchJSON is sendCloudWatchJSON for a request that must succeed.
func postCloudWatchJSON(ctx context.Context, t *testing.T, action, body string) []byte {
	t.Helper()

	resp := sendCloudWatchJSON(ctx, t, action, body)
	if resp.status != http.StatusOK {
		t.Fatalf("%s: status %d body=%s", action, resp.status, resp.body)
	}

	return resp.body
}

// jsonValue decodes body into maps and slices, which golden can filter.
func jsonValue(t *testing.T, body []byte) any {
	t.Helper()

	var v any
	if err := json.Unmarshal(body, &v); err != nil {
		t.Fatalf("not JSON: %v body=%s", err, body)
	}

	return v
}

func TestCloudWatch_JSONProtocol_Alarm(t *testing.T) {
	name := "json-protocol-alarm-" + uniqueSuffix()

	postCloudWatchJSON(t.Context(), t, "PutMetricAlarm", `{
		"AlarmName": "`+name+`",
		"MetricName": "ConsoleLoginFailure",
		"Namespace": "Kumo/JSONProtocol",
		"Statistic": "Sum",
		"Period": 60,
		"EvaluationPeriods": 1,
		"Threshold": 1,
		"ComparisonOperator": "GreaterThanOrEqualToThreshold"
	}`)

	// The test deletes the alarm itself: this is for a run that stops early.
	t.Cleanup(func() {
		sendCloudWatchJSON(context.Background(), t, "DeleteAlarms", `{"AlarmNames": ["`+name+`"]}`)
	})

	postCloudWatchJSON(t.Context(), t, "SetAlarmState", `{"AlarmName": "`+name+`", "StateValue": "ALARM", "StateReason": "test"}`)

	// The protocol carries times as epoch seconds: a string does not decode
	// into these numbers.
	var described struct {
		MetricAlarms []struct {
			StateUpdatedTimestamp              float64
			AlarmConfigurationUpdatedTimestamp float64
		}
	}

	var history struct {
		AlarmHistoryItems []struct {
			Timestamp float64
		}
	}

	alarms := postCloudWatchJSON(t.Context(), t, "DescribeAlarms", `{"AlarmNames": ["`+name+`"]}`)
	if err := json.Unmarshal(alarms, &described); err != nil {
		t.Fatalf("DescribeAlarms: %v body=%s", err, alarms)
	}

	items := postCloudWatchJSON(t.Context(), t, "DescribeAlarmHistory", `{"AlarmName": "`+name+`", "HistoryItemType": "StateUpdate"}`)
	if err := json.Unmarshal(items, &history); err != nil {
		t.Fatalf("DescribeAlarmHistory: %v body=%s", err, items)
	}

	if len(described.MetricAlarms) != 1 || described.MetricAlarms[0].StateUpdatedTimestamp <= 0 ||
		described.MetricAlarms[0].AlarmConfigurationUpdatedTimestamp <= 0 {
		t.Errorf("DescribeAlarms = %s, want epoch timestamps", alarms)
	}

	if len(history.AlarmHistoryItems) != 1 || history.AlarmHistoryItems[0].Timestamp <= 0 {
		t.Errorf("DescribeAlarmHistory = %s, want an epoch timestamp", items)
	}

	// aws-sdk-js-v3 names the error after this header.
	missing := sendCloudWatchJSON(t.Context(), t, "SetAlarmState",
		`{"AlarmName": "json-protocol-missing", "StateValue": "ALARM", "StateReason": "test"}`)

	arn := "arn:aws:cloudwatch:us-east-1:000000000000:alarm:" + name
	postCloudWatchJSON(t.Context(), t, "TagResource", `{"ResourceARN": "`+arn+`", "Tags": [{"Key": "env", "Value": "test"}]}`)
	tags := postCloudWatchJSON(t.Context(), t, "ListTagsForResource", `{"ResourceARN": "`+arn+`"}`)

	postCloudWatchJSON(t.Context(), t, "DeleteAlarms", `{"AlarmNames": ["`+name+`"]}`)
	deleted := postCloudWatchJSON(t.Context(), t, "DescribeAlarms", `{"AlarmNames": ["`+name+`"]}`)

	golden.New(t, golden.WithIgnoreFields(
		"AlarmName", "AlarmArn", "StateUpdatedTimestamp", "AlarmConfigurationUpdatedTimestamp", "Timestamp",
	)).Assert(t.Name(), map[string]any{
		"alarms":  jsonValue(t, alarms),
		"history": jsonValue(t, items),
		"tags":    jsonValue(t, tags),
		"deleted": jsonValue(t, deleted),
		"missingAlarm": map[string]any{
			"status":     missing.status,
			"queryError": missing.header.Get("X-Amzn-Query-Error"),
			"body":       jsonValue(t, missing.body),
		},
	})
}

func TestCloudWatch_JSONProtocol_Metrics(t *testing.T) {
	namespace := uniqueName("Kumo/JSONProtocol")
	minute := time.Now().Add(-time.Hour).Truncate(time.Minute).Unix()
	window := fmt.Sprintf(`"StartTime": %d, "EndTime": %d`, minute, minute+60)

	// A time in seconds with a fraction, as the JavaScript SDK sends it.
	postCloudWatchJSON(t.Context(), t, "PutMetricData", fmt.Sprintf(`{
		"Namespace": %q,
		"MetricData": [{"MetricName": "Latency", "Timestamp": %d.5, "Value": 7}]
	}`, namespace, minute))

	data := postCloudWatchJSON(t.Context(), t, "GetMetricData", fmt.Sprintf(`{%s,
		"MetricDataQueries": [{
			"Id": "q1",
			"MetricStat": {"Metric": {"Namespace": %q, "MetricName": "Latency"}, "Period": 60, "Stat": "Sum"}
		}]
	}`, window, namespace))

	statistics := postCloudWatchJSON(t.Context(), t, "GetMetricStatistics", fmt.Sprintf(`{%s,
		"Namespace": %q, "MetricName": "Latency", "Period": 300, "Statistics": ["Sum"]
	}`, window, namespace))

	listed := postCloudWatchJSON(t.Context(), t, "ListMetrics", `{"Namespace": "`+namespace+`"}`)

	// Both are stamped with the start of the period, in seconds.
	var stamps struct {
		MetricDataResults []struct{ Timestamps []float64 }
		Datapoints        []struct{ Timestamp float64 }
	}
	for _, body := range [][]byte{data, statistics} {
		if err := json.Unmarshal(body, &stamps); err != nil {
			t.Fatal(err)
		}
	}

	if want := float64(minute); len(stamps.MetricDataResults) != 1 || len(stamps.Datapoints) != 1 ||
		!slices.Equal(stamps.MetricDataResults[0].Timestamps, []float64{want}) || stamps.Datapoints[0].Timestamp != want {
		t.Errorf("timestamps = %+v, want %v", stamps, want)
	}

	golden.New(t, golden.WithIgnoreFields("Namespace", "Timestamp", "Timestamps")).Assert(t.Name(), map[string]any{
		"data":       jsonValue(t, data),
		"statistics": jsonValue(t, statistics),
		"listed":     jsonValue(t, listed),
	})
}

// postCloudWatchQuery sends an AWS Query request, the wire format of older
// SDKs and terraform-provider-aws, which must succeed, and decodes the XML
// reply into result.
func postCloudWatchQuery(ctx context.Context, t *testing.T, action string, params url.Values, result any) {
	t.Helper()

	form := url.Values{"Action": {action}, "Version": {"2010-08-01"}}
	for k, v := range params {
		form[k] = v
	}

	header := http.Header{}
	header.Set("Content-Type", "application/x-www-form-urlencoded")
	header.Set("User-Agent", "aws-sdk-go-v2/1.0.0 api/cloudwatch#1.0.0")

	resp := postCloudWatch(ctx, t, header, form.Encode())
	if got := resp.header.Get("Content-Type"); resp.status != http.StatusOK || !strings.HasPrefix(got, "text/xml") {
		t.Fatalf("%s: status %d, Content-Type %q, body=%s", action, resp.status, got, resp.body)
	}

	if err := xml.Unmarshal(resp.body, result); err != nil {
		t.Fatalf("%s: %v body=%s", action, err, resp.body)
	}
}

// emptyReply is the reply of an action that returns nothing.
type emptyReply struct{}

func TestCloudWatch_QueryProtocol_Metrics(t *testing.T) {
	ctx := t.Context()
	namespace := uniqueName("Kumo/QueryProtocol")
	minute := time.Now().UTC().Add(-time.Hour).Truncate(time.Minute)
	timestamp := minute.Add(500 * time.Millisecond).Format(time.RFC3339Nano)

	// Values that look like numbers or booleans stay the strings they are.
	postCloudWatchQuery(ctx, t, "PutMetricData", url.Values{
		"Namespace":                                     {namespace},
		"MetricData.member.1.MetricName":                {"Latency"},
		"MetricData.member.1.Timestamp":                 {timestamp},
		"MetricData.member.1.Value":                     {"7.5"},
		"MetricData.member.1.Dimensions.member.1.Name":  {"AccountId"},
		"MetricData.member.1.Dimensions.member.1.Value": {"123456789012"},
		"MetricData.member.1.Dimensions.member.2.Name":  {"Canary"},
		"MetricData.member.1.Dimensions.member.2.Value": {"true"},
		"MetricData.member.1.Dimensions.member.3.Name":  {"Zone"},
		"MetricData.member.1.Dimensions.member.3.Value": {"007"},
	}, &emptyReply{})

	var data struct {
		Results []struct {
			ID         string    `xml:"Id"`
			StatusCode string    `xml:"StatusCode"`
			Timestamps []string  `xml:"Timestamps>member"`
			Values     []float64 `xml:"Values>member"`
		} `xml:"GetMetricDataResult>MetricDataResults>member"`
	}

	query := url.Values{
		"StartTime":                     {minute.Format(time.RFC3339)},
		"EndTime":                       {minute.Add(time.Minute).Format(time.RFC3339)},
		"MetricDataQueries.member.1.Id": {"q1"},
		"MetricDataQueries.member.1.MetricStat.Metric.Namespace":                 {namespace},
		"MetricDataQueries.member.1.MetricStat.Metric.MetricName":                {"Latency"},
		"MetricDataQueries.member.1.MetricStat.Metric.Dimensions.member.1.Name":  {"AccountId"},
		"MetricDataQueries.member.1.MetricStat.Metric.Dimensions.member.1.Value": {"123456789012"},
		"MetricDataQueries.member.1.MetricStat.Metric.Dimensions.member.2.Name":  {"Canary"},
		"MetricDataQueries.member.1.MetricStat.Metric.Dimensions.member.2.Value": {"true"},
		"MetricDataQueries.member.1.MetricStat.Metric.Dimensions.member.3.Name":  {"Zone"},
		"MetricDataQueries.member.1.MetricStat.Metric.Dimensions.member.3.Value": {"007"},
		"MetricDataQueries.member.1.MetricStat.Period":                           {"60"},
		"MetricDataQueries.member.1.MetricStat.Stat":                             {"Sum"},
	}
	postCloudWatchQuery(ctx, t, "GetMetricData", query, &data)

	var statistics struct {
		Label      string `xml:"GetMetricStatisticsResult>Label"`
		Datapoints []struct {
			Sum float64 `xml:"Sum"`
		} `xml:"GetMetricStatisticsResult>Datapoints>member"`
	}

	postCloudWatchQuery(ctx, t, "GetMetricStatistics", url.Values{
		"Namespace":                 {namespace},
		"MetricName":                {"Latency"},
		"Dimensions.member.1.Name":  {"AccountId"},
		"Dimensions.member.1.Value": {"123456789012"},
		"Dimensions.member.2.Name":  {"Canary"},
		"Dimensions.member.2.Value": {"true"},
		"Dimensions.member.3.Name":  {"Zone"},
		"Dimensions.member.3.Value": {"007"},
		"StartTime":                 {minute.Format(time.RFC3339)},
		"EndTime":                   {minute.Add(time.Minute).Format(time.RFC3339)},
		"Period":                    {"60"},
		"Statistics.member.1":       {"Sum"},
	}, &statistics)

	var listed struct {
		Metrics []struct {
			MetricName string `xml:"MetricName"`
			Dimensions []struct {
				Name  string `xml:"Name"`
				Value string `xml:"Value"`
			} `xml:"Dimensions>member"`
		} `xml:"ListMetricsResult>Metrics>member"`
	}

	postCloudWatchQuery(ctx, t, "ListMetrics", url.Values{"Namespace": {namespace}}, &listed)

	// The golden ignores Timestamps, which are the starts of the periods.
	want := minute.Format(time.RFC3339)
	if len(data.Results) != 1 || !slices.Equal(data.Results[0].Timestamps, []string{want}) {
		t.Errorf("GetMetricData results = %+v, want one at %s", data.Results, want)
	}

	golden.New(t, golden.WithIgnoreFields("Timestamps")).Assert(t.Name(), structValue(t, map[string]any{
		"data":       data,
		"statistics": statistics,
		"listed":     listed,
	}))
}

// structValue converts v to maps and slices, which golden can filter.
func structValue(t *testing.T, v any) any {
	t.Helper()

	body, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}

	return jsonValue(t, body)
}

func TestCloudWatch_QueryProtocol_Alarm(t *testing.T) {
	ctx := t.Context()
	// The history of a name outlives its alarm, so each run takes its own.
	run := "-" + uniqueSuffix()
	name := "query-protocol-alarm" + run
	named := url.Values{"AlarmNames.member.1": {name}}

	postCloudWatchQuery(ctx, t, "PutMetricAlarm", url.Values{
		"AlarmName":                 {name},
		"AlarmDescription":          {"123"},
		"MetricName":                {"Latency"},
		"Namespace":                 {"Kumo/QueryProtocol"},
		"Statistic":                 {"Sum"},
		"Dimensions.member.1.Name":  {"AccountId"},
		"Dimensions.member.1.Value": {"000000000000"},
		"Period":                    {"60"},
		"EvaluationPeriods":         {"1"},
		"Threshold":                 {"1.0"},
		"ComparisonOperator":        {"GreaterThanOrEqualToThreshold"},
	}, &emptyReply{})

	// The test deletes the alarm itself: this is for a run that stops early.
	client := newCloudWatchClient(t)
	t.Cleanup(func() {
		_, _ = client.DeleteAlarms(context.WithoutCancel(ctx), &cloudwatch.DeleteAlarmsInput{AlarmNames: []string{name}})
	})

	postCloudWatchQuery(ctx, t, "SetAlarmState", url.Values{
		"AlarmName":   {name},
		"StateValue":  {"ALARM"},
		"StateReason": {"test"},
	}, &emptyReply{})

	var described struct {
		Alarms []struct {
			AlarmName          string  `xml:"AlarmName"`
			AlarmArn           string  `xml:"AlarmArn"`
			AlarmDescription   string  `xml:"AlarmDescription"`
			ActionsEnabled     bool    `xml:"ActionsEnabled"`
			MetricName         string  `xml:"MetricName"`
			Namespace          string  `xml:"Namespace"`
			Statistic          string  `xml:"Statistic"`
			Period             int     `xml:"Period"`
			EvaluationPeriods  int     `xml:"EvaluationPeriods"`
			Threshold          float64 `xml:"Threshold"`
			ComparisonOperator string  `xml:"ComparisonOperator"`
			StateValue         string  `xml:"StateValue"`
			StateReason        string  `xml:"StateReason"`
		} `xml:"DescribeAlarmsResult>MetricAlarms>member"`
	}

	postCloudWatchQuery(ctx, t, "DescribeAlarms", named, &described)

	if len(described.Alarms) != 1 {
		t.Fatalf("alarms = %+v, want 1", described.Alarms)
	}

	var history struct {
		Items []struct {
			HistoryItemType string `xml:"HistoryItemType"`
			HistorySummary  string `xml:"HistorySummary"`
		} `xml:"DescribeAlarmHistoryResult>AlarmHistoryItems>member"`
	}

	postCloudWatchQuery(ctx, t, "DescribeAlarmHistory", url.Values{
		"AlarmName": {name}, "HistoryItemType": {"StateUpdate"},
	}, &history)

	arn := described.Alarms[0].AlarmArn

	postCloudWatchQuery(ctx, t, "TagResource", url.Values{
		"ResourceARN":         {arn},
		"Tags.member.1.Key":   {"cost-center"},
		"Tags.member.1.Value": {"4200"},
	}, &emptyReply{})

	var tags struct {
		Tags []struct {
			Key   string `xml:"Key"`
			Value string `xml:"Value"`
		} `xml:"ListTagsForResourceResult>Tags>member"`
	}

	postCloudWatchQuery(ctx, t, "ListTagsForResource", url.Values{"ResourceARN": {arn}}, &tags)

	// DescribeAlarms of this protocol returns no Dimensions, so an SDK reads
	// how the ones of the form were stored.
	alarms := describeAlarms(t, client, &cloudwatch.DescribeAlarmsInput{AlarmNames: []string{name}})
	if len(alarms) != 1 || len(alarms[0].Dimensions) != 1 || aws.ToString(alarms[0].Dimensions[0].Value) != "000000000000" {
		t.Errorf("alarms = %+v, want the dimension of the form", alarms)
	}

	postCloudWatchQuery(ctx, t, "DeleteAlarms", named, &emptyReply{})

	if left := describeAlarms(t, client, &cloudwatch.DescribeAlarmsInput{AlarmNames: []string{name}}); len(left) != 0 {
		t.Errorf("alarms after DeleteAlarms = %+v, want none", left)
	}

	described.Alarms[0].AlarmName = strings.TrimSuffix(described.Alarms[0].AlarmName, run)
	described.Alarms[0].AlarmArn = strings.TrimSuffix(described.Alarms[0].AlarmArn, run)

	golden.New(t).Assert(t.Name(), structValue(t, map[string]any{
		"alarms":  described,
		"history": history,
		"tags":    tags,
	}))
}
