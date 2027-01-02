package cloudwatch

import (
	"encoding/xml"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/sivchari/kumo/internal/server"
	"github.com/sivchari/kumo/internal/service"
)

func postQuery(t *testing.T, svc *Service, action, body string) *httptest.ResponseRecorder {
	t.Helper()

	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/x-amz-json-1.0")
	req.Header.Set("X-Amz-Target", "GraniteServiceVersion20100801."+action)

	rec := httptest.NewRecorder()
	svc.DispatchAction(rec, service.WithQueryProtocol(req))

	if !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/xml") {
		t.Fatalf("%s: Content-Type = %q, want text/xml; body=%s", action, rec.Header().Get("Content-Type"), rec.Body.String())
	}

	return rec
}

// postQueryForm sends form through the Query protocol dispatcher, as the AWS
// CLI and older SDKs do.
func postQueryForm(t *testing.T, svc *Service, form url.Values) *httptest.ResponseRecorder {
	t.Helper()

	dispatcher := server.NewQueryProtocolDispatcher()
	for _, action := range svc.Actions() {
		dispatcher.RegisterAction(action, svc.TargetPrefix(), svc.ServiceIdentifier(), svc.DispatchAction)
	}

	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", "aws-cli/2.27.25 api/cloudwatch#2010-08-01")

	rec := httptest.NewRecorder()
	dispatcher.ServeHTTP(rec, req)

	return rec
}

func putTestAlarm(t *testing.T, svc *Service, name string) {
	t.Helper()

	code, body := postJSON(t, svc, actionPutMetricAlarm, `{
		"AlarmName": "`+name+`",
		"MetricName": "ConsoleLoginFailure",
		"Namespace": "Kumo/Test",
		"Statistic": "Sum",
		"Period": 60,
		"EvaluationPeriods": 1,
		"Threshold": 1,
		"ComparisonOperator": "GreaterThanOrEqualToThreshold"
	}`)
	if code != http.StatusOK {
		t.Fatalf("PutMetricAlarm: code=%d body=%s", code, body)
	}
}

func TestQueryProtocol_ErrorsAreXML(t *testing.T) {
	svc := New(NewMemoryStorage(""))

	tests := []struct {
		name       string
		action     string
		body       string
		wantStatus int
		wantCode   string
	}{
		{
			name:       "resource not found",
			action:     actionSetAlarmState,
			body:       `{"AlarmName": "missing", "StateValue": "ALARM", "StateReason": "test"}`,
			wantStatus: http.StatusNotFound,
			wantCode:   errResourceNotFound,
		},
		{
			name:       "missing parameter",
			action:     actionPutMetricData,
			body:       `{"MetricData": [{"MetricName": "Latency", "Value": 1}]}`,
			wantStatus: http.StatusBadRequest,
			wantCode:   errMissingParameter,
		},
		{
			name:       "unknown action",
			action:     "DescribeAnomalyDetectors",
			body:       `{}`,
			wantStatus: http.StatusBadRequest,
			wantCode:   errInvalidAction,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := postQuery(t, svc, tt.action, tt.body)
			if rec.Code != tt.wantStatus {
				t.Errorf("status = %d, want %d", rec.Code, tt.wantStatus)
			}

			var resp struct {
				XMLName   xml.Name `xml:"ErrorResponse"`
				Type      string   `xml:"Error>Type"`
				Code      string   `xml:"Error>Code"`
				RequestID string   `xml:"RequestId"`
			}

			if err := xml.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
				t.Fatalf("unmarshal: %v body=%s", err, rec.Body.String())
			}

			if resp.Type != "Sender" || resp.Code != tt.wantCode || resp.RequestID == "" {
				t.Errorf("error = %+v, want Sender %s with a RequestId", resp, tt.wantCode)
			}
		})
	}
}

// botocore fails to parse a reply without the result element of these two
// operations, empty as it is.
func TestQueryProtocol_TaggingRepliesHaveResultElement(t *testing.T) {
	t.Parallel()

	const arn = "arn:aws:cloudwatch:us-east-1:000000000000:alarm:tagged"

	svc := New(NewMemoryStorage(""))
	putTestAlarm(t, svc, "tagged")

	for action, form := range map[string]url.Values{
		actionTagResource:   {"Tags.member.1.Key": {"env"}, "Tags.member.1.Value": {"test"}},
		actionUntagResource: {"TagKeys.member.1": {"env"}},
	} {
		form.Set("Action", action)
		form.Set("ResourceARN", arn)

		rec := postQueryForm(t, svc, form)

		if want := "<" + action + "Result></" + action + "Result>"; rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), want) {
			t.Errorf("%s: code=%d body=%s, want %s", action, rec.Code, rec.Body.String(), want)
		}
	}
}

func TestPutMetricAlarm_ARNUsesConfiguredRegion(t *testing.T) {
	t.Setenv("AWS_DEFAULT_REGION", "eu-west-1")

	svc := New(NewMemoryStorage(""))
	putTestAlarm(t, svc, "login-failures")

	code, body := postJSON(t, svc, actionDescribeAlarms, `{"AlarmNames": ["login-failures"]}`)
	if code != http.StatusOK {
		t.Fatalf("DescribeAlarms: code=%d body=%s", code, body)
	}

	if !strings.Contains(body, `"AlarmArn":"arn:aws:cloudwatch:eu-west-1:`) {
		t.Errorf("body = %s, want an eu-west-1 alarm ARN", body)
	}
}
