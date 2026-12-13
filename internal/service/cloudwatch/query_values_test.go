package cloudwatch

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func queryForm(action string, fields url.Values) url.Values {
	fields.Set("Action", action)
	fields.Set("Version", "2010-08-01")

	return fields
}

func TestQueryProtocol_NumericDimensionAndTagValues(t *testing.T) {
	svc := New(NewMemoryStorage(""))

	rec := postQueryForm(t, svc, queryForm(actionPutMetricData, url.Values{
		"Namespace":                                     {"Kumo/QueryValues"},
		"MetricData.member.1.MetricName":                {"Requests"},
		"MetricData.member.1.Value":                     {"7"},
		"MetricData.member.1.Dimensions.member.1.Name":  {"AccountId"},
		"MetricData.member.1.Dimensions.member.1.Value": {"123456789012"},
		"MetricData.member.1.Dimensions.member.2.Name":  {"Canary"},
		"MetricData.member.1.Dimensions.member.2.Value": {"true"},
		"MetricData.member.1.Dimensions.member.3.Name":  {"Zone"},
		"MetricData.member.1.Dimensions.member.3.Value": {"007"},
	}))
	if rec.Code != http.StatusOK {
		t.Fatalf("PutMetricData: code=%d body=%s", rec.Code, rec.Body.String())
	}

	rec = postQueryForm(t, svc, queryForm(actionListMetrics, url.Values{
		"Namespace":                 {"Kumo/QueryValues"},
		"Dimensions.member.1.Name":  {"AccountId"},
		"Dimensions.member.1.Value": {"123456789012"},
	}))
	if rec.Code != http.StatusOK {
		t.Fatalf("ListMetrics: code=%d body=%s", rec.Code, rec.Body.String())
	}

	for _, want := range []string{"<Value>123456789012</Value>", "<Value>true</Value>", "<Value>007</Value>"} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Errorf("ListMetrics body lacks %s: %s", want, rec.Body.String())
		}
	}

	putTestAlarm(t, svc, "numeric-tags")

	_, body := postJSON(t, svc, actionDescribeAlarms, `{"AlarmNames": ["numeric-tags"]}`)

	var described DescribeAlarmsResponse
	if err := json.Unmarshal([]byte(body), &described); err != nil || len(described.MetricAlarms) != 1 {
		t.Fatalf("DescribeAlarms: %v body=%s", err, body)
	}

	alarmARN := described.MetricAlarms[0].AlarmArn

	rec = postQueryForm(t, svc, queryForm(actionTagResource, url.Values{
		"ResourceARN":         {alarmARN},
		"Tags.member.1.Key":   {"cost-center"},
		"Tags.member.1.Value": {"4200"},
	}))
	if rec.Code != http.StatusOK {
		t.Fatalf("TagResource: code=%d body=%s", rec.Code, rec.Body.String())
	}

	_, body = postJSON(t, svc, actionListTagsForResource, `{"ResourceARN": "`+alarmARN+`"}`)
	if !strings.Contains(body, `{"Key":"cost-center","Value":"4200"}`) {
		t.Errorf("ListTagsForResource body = %s, want the tag value as the string 4200", body)
	}
}

func TestQueryString_RejectsObjects(t *testing.T) {
	var d Dimension
	if err := json.Unmarshal([]byte(`{"Name": "a", "Value": {"x": 1}}`), &d); err == nil {
		t.Errorf("expected an error for an object value, got %+v", d)
	}
}
