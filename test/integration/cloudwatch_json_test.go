//go:build integration

package integration

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	v4 "github.com/aws/aws-sdk-go-v2/aws/signer/v4"
	"github.com/sivchari/golden"
)

// These tests send hand-built HTTP requests instead of going through an SDK:
// aws-sdk-go-v2 always speaks RPC v2 CBOR to CloudWatch, so it cannot produce
// the AWS JSON 1.0 requests of aws-sdk-js-v3, boto3 and AWS CLI v2, nor the
// Query requests of older SDKs.

// postCloudWatchJSON sends a SigV4-signed AWS JSON 1.0 request, the wire
// format aws-sdk-js-v3 uses for CloudWatch, and returns the response body.
func postCloudWatchJSON(ctx context.Context, t *testing.T, action, body string) []byte {
	t.Helper()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, testEndpoint()+"/", bytes.NewReader([]byte(body)))
	if err != nil {
		t.Fatal(err)
	}

	req.Header.Set("Content-Type", "application/x-amz-json-1.0")
	req.Header.Set("X-Amz-Target", "GraniteServiceVersion20100801."+action)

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

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("%s: status %d body=%s", action, resp.StatusCode, respBody)
	}

	if got := resp.Header.Get("Content-Type"); got != "application/x-amz-json-1.0" {
		t.Fatalf("%s: Content-Type = %q, want application/x-amz-json-1.0; body=%s", action, got, respBody)
	}

	return respBody
}

func TestCloudWatch_JSONProtocol_AlarmLifecycle(t *testing.T) {
	alarmName := "json-protocol-alarm"

	postCloudWatchJSON(t.Context(), t, "PutMetricAlarm", `{
		"AlarmName": "`+alarmName+`",
		"MetricName": "ConsoleLoginFailure",
		"Namespace": "Kumo/JSONProtocol",
		"Statistic": "Sum",
		"Period": 60,
		"EvaluationPeriods": 1,
		"Threshold": 1,
		"ComparisonOperator": "GreaterThanOrEqualToThreshold"
	}`)

	t.Cleanup(func() {
		postCloudWatchJSON(context.Background(), t, "DeleteAlarms", `{"AlarmNames": ["`+alarmName+`"]}`)
	})

	var described struct {
		MetricAlarms []struct {
			StateUpdatedTimestamp              float64
			AlarmConfigurationUpdatedTimestamp float64
		}
	}

	body := postCloudWatchJSON(t.Context(), t, "DescribeAlarms", `{"AlarmNames": ["`+alarmName+`"]}`)
	if err := json.Unmarshal(body, &described); err != nil {
		t.Fatalf("DescribeAlarms is not JSON with epoch timestamps: %v body=%s", err, body)
	}

	if len(described.MetricAlarms) != 1 {
		t.Fatalf("expected 1 alarm, body=%s", body)
	}

	alarm := described.MetricAlarms[0]
	if alarm.StateUpdatedTimestamp <= 0 || alarm.AlarmConfigurationUpdatedTimestamp <= 0 {
		t.Errorf("alarm timestamps = %v / %v, want epoch seconds", alarm.StateUpdatedTimestamp, alarm.AlarmConfigurationUpdatedTimestamp)
	}

	golden.New(t, golden.WithIgnoreFields("AlarmArn", "StateUpdatedTimestamp", "AlarmConfigurationUpdatedTimestamp")).Assert(t.Name(), jsonValue(t, body))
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

func TestCloudWatch_JSONProtocol_MetricDataRoundTrip(t *testing.T) {
	postCloudWatchJSON(t.Context(), t, "PutMetricData", `{
		"Namespace": "Kumo/JSONProtocol",
		"MetricData": [{"MetricName": "Latency", "Timestamp": 1760608800.5, "Value": 7}]
	}`)

	body := postCloudWatchJSON(t.Context(), t, "GetMetricData", `{
		"StartTime": 1760608700,
		"EndTime": 1760608900,
		"MetricDataQueries": [{
			"Id": "q1",
			"MetricStat": {
				"Metric": {"Namespace": "Kumo/JSONProtocol", "MetricName": "Latency"},
				"Period": 60,
				"Stat": "Sum"
			}
		}]
	}`)

	golden.New(t).Assert(t.Name(), jsonValue(t, body))
}

func TestCloudWatch_JSONProtocol_DescribeAlarmHistory(t *testing.T) {
	alarmName := "json-protocol-history-" + uniqueSuffix()

	postCloudWatchJSON(t.Context(), t, "PutMetricAlarm", `{
		"AlarmName": "`+alarmName+`",
		"MetricName": "ConsoleLoginFailure",
		"Namespace": "Kumo/JSONProtocol",
		"Statistic": "Sum",
		"Period": 60,
		"EvaluationPeriods": 1,
		"Threshold": 1,
		"ComparisonOperator": "GreaterThanOrEqualToThreshold"
	}`)

	t.Cleanup(func() {
		postCloudWatchJSON(context.Background(), t, "DeleteAlarms", `{"AlarmNames": ["`+alarmName+`"]}`)
	})

	postCloudWatchJSON(t.Context(), t, "SetAlarmState", `{"AlarmName": "`+alarmName+`", "StateValue": "ALARM", "StateReason": "test"}`)

	var history struct {
		AlarmHistoryItems []struct {
			Timestamp float64
		}
	}

	body := postCloudWatchJSON(t.Context(), t, "DescribeAlarmHistory", `{"AlarmName": "`+alarmName+`", "HistoryItemType": "StateUpdate"}`)
	if err := json.Unmarshal(body, &history); err != nil {
		t.Fatalf("DescribeAlarmHistory is not JSON with epoch timestamps: %v body=%s", err, body)
	}

	if len(history.AlarmHistoryItems) != 1 {
		t.Fatalf("expected 1 state update, body=%s", body)
	}

	if got := history.AlarmHistoryItems[0].Timestamp; got <= 0 {
		t.Errorf("Timestamp = %v, want epoch seconds", got)
	}

	golden.New(t, golden.WithIgnoreFields("AlarmName", "Timestamp")).Assert(t.Name(), jsonValue(t, body))
}

// postCloudWatchQuery sends a SigV4-signed AWS Query request, the wire format
// of older SDKs and terraform-provider-aws, and returns the status and body.
func postCloudWatchQuery(ctx context.Context, t *testing.T, action string, params url.Values) (int, []byte) {
	t.Helper()

	form := url.Values{"Action": {action}, "Version": {"2010-08-01"}}
	for k, v := range params {
		form[k] = v
	}

	body := form.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, testEndpoint()+"/", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}

	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", "aws-sdk-go-v2/1.0.0 api/cloudwatch#1.0.0")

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

	if got := resp.Header.Get("Content-Type"); !strings.HasPrefix(got, "text/xml") {
		t.Fatalf("%s: Content-Type = %q, want text/xml; body=%s", action, got, respBody)
	}

	return resp.StatusCode, respBody
}

func TestCloudWatch_QueryProtocol_MetricsAndAlarmState(t *testing.T) {
	ctx := t.Context()
	timestamp := time.Now().UTC().Truncate(time.Minute)

	status, body := postCloudWatchQuery(ctx, t, "PutMetricData", url.Values{
		"Namespace":                      {"Kumo/QueryProtocol"},
		"MetricData.member.1.MetricName": {"Latency"},
		"MetricData.member.1.Timestamp":  {timestamp.Format(time.RFC3339)},
		"MetricData.member.1.Value":      {"7"},
	})
	if status != http.StatusOK {
		t.Fatalf("PutMetricData: status %d body=%s", status, body)
	}

	status, body = postCloudWatchQuery(ctx, t, "GetMetricStatistics", url.Values{
		"Namespace":           {"Kumo/QueryProtocol"},
		"MetricName":          {"Latency"},
		"StartTime":           {timestamp.Add(-time.Minute).Format(time.RFC3339)},
		"EndTime":             {timestamp.Add(time.Minute).Format(time.RFC3339)},
		"Period":              {"60"},
		"Statistics.member.1": {"Sum"},
	})
	if status != http.StatusOK {
		t.Fatalf("GetMetricStatistics: status %d body=%s", status, body)
	}

	var stats struct {
		Label      string `xml:"GetMetricStatisticsResult>Label"`
		Datapoints []struct {
			Timestamp string  `xml:"Timestamp"`
			Sum       float64 `xml:"Sum"`
		} `xml:"GetMetricStatisticsResult>Datapoints>member"`
	}

	if err := xml.Unmarshal(body, &stats); err != nil {
		t.Fatalf("GetMetricStatistics is not XML: %v body=%s", err, body)
	}

	if len(stats.Datapoints) != 1 || stats.Datapoints[0].Timestamp != timestamp.Format(time.RFC3339) {
		t.Errorf("datapoints = %+v, want one at %s", stats.Datapoints, timestamp.Format(time.RFC3339))
	}

	golden.New(t, golden.WithIgnoreFields("Timestamp")).Assert(t.Name()+"_statistics", structValue(t, stats))

	status, body = postCloudWatchQuery(ctx, t, "SetAlarmState", url.Values{
		"AlarmName":   {"query-protocol-missing-alarm"},
		"StateValue":  {"ALARM"},
		"StateReason": {"test"},
	})

	var errResp struct {
		Type    string `xml:"Error>Type"`
		Code    string `xml:"Error>Code"`
		Message string `xml:"Error>Message"`
	}

	if err := xml.Unmarshal(body, &errResp); err != nil {
		t.Fatalf("SetAlarmState error is not XML: %v body=%s", err, body)
	}

	if status != http.StatusNotFound {
		t.Errorf("SetAlarmState on a missing alarm: status %d, want 404", status)
	}

	golden.New(t).Assert(t.Name()+"_missing_alarm", errResp)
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

func TestCloudWatch_QueryProtocol_DecimalAndNumericTextValues(t *testing.T) {
	ctx := t.Context()
	alarmName := "query-form-values-alarm"

	status, body := postCloudWatchQuery(ctx, t, "PutMetricAlarm", url.Values{
		"AlarmName":          {alarmName},
		"AlarmDescription":   {"123"},
		"MetricName":         {"Latency"},
		"Namespace":          {"Kumo/QueryFormValues"},
		"Statistic":          {"Sum"},
		"Period":             {"60"},
		"EvaluationPeriods":  {"1"},
		"Threshold":          {"1.0"},
		"ComparisonOperator": {"GreaterThanOrEqualToThreshold"},
	})
	if status != http.StatusOK {
		t.Fatalf("PutMetricAlarm: status=%d body=%s", status, body)
	}

	t.Cleanup(func() {
		postCloudWatchQuery(context.WithoutCancel(ctx), t, "DeleteAlarms", url.Values{"AlarmNames.member.1": {alarmName}})
	})

	status, body = postCloudWatchQuery(ctx, t, "DescribeAlarms", url.Values{"AlarmNames.member.1": {alarmName}})
	if status != http.StatusOK {
		t.Fatalf("DescribeAlarms: status=%d body=%s", status, body)
	}

	for _, want := range []string{"<AlarmDescription>123</AlarmDescription>", "<Threshold>1</Threshold>"} {
		if !strings.Contains(string(body), want) {
			t.Errorf("DescribeAlarms body lacks %s: %s", want, body)
		}
	}

	status, body = postCloudWatchQuery(ctx, t, "PutMetricData", url.Values{
		"Namespace":                      {"Kumo/QueryFormValues"},
		"MetricData.member.1.MetricName": {"Latency"},
		"MetricData.member.1.Value":      {"7.5"},
	})
	if status != http.StatusOK {
		t.Errorf("PutMetricData: status=%d body=%s", status, body)
	}
}
