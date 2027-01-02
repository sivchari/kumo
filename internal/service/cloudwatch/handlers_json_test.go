package cloudwatch

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sivchari/kumo/internal/service"
)

var _ service.JSONProtocolService = (*Service)(nil)

func postJSON(t *testing.T, svc *Service, action, body string) (int, string) {
	t.Helper()

	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/x-amz-json-1.0")
	req.Header.Set("X-Amz-Target", "GraniteServiceVersion20100801."+action)

	rec := httptest.NewRecorder()
	svc.DispatchAction(rec, req)

	return rec.Code, rec.Body.String()
}

func TestJSONTimestamp_Parses(t *testing.T) {
	// want is what the parsed time is written as, and empty when in is refused.
	tests := []struct {
		in   string
		want string
	}{
		{in: `1760608800`, want: `1760608800`},
		{in: `1760608800.5`, want: `1760608800.5`},
		{in: `1760608800.0006`, want: `1760608800.001`},
		{in: `"2025-10-16T10:00:00Z"`, want: `1760608800`},
		{in: `"2025-10-16T10:00:00.0006Z"`, want: `1760608800.001`},
		{in: `"2025-10-16T10:00:00.0004Z"`, want: `1760608800`},
		{in: `null`, want: `0`},
		{in: `253402300799`, want: `253402300799`},
		{in: `-62135596800`, want: `-62135596800`},
		{in: `"yesterday"`},
		{in: `253402300800`},
		{in: `-62135596801`},
		{in: `1e300`},
		{in: `-1e300`},
		{in: `1e400`},
	}

	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			var ts jsonTimestamp

			err := json.Unmarshal([]byte(tt.in), &ts)

			switch {
			case tt.want == "":
				if err == nil {
					t.Errorf("unmarshal %s = %v, want an error", tt.in, ts.Time)
				}
			case err != nil:
				t.Errorf("unmarshal %s: %v", tt.in, err)
			case tt.want == "0":
				if !ts.IsZero() {
					t.Errorf("unmarshal %s = %v, want no time", tt.in, ts.Time)
				}
			default:
				got, err := json.Marshal(ts)
				if err != nil || string(got) != tt.want {
					t.Errorf("round trip %s = %s, %v, want %s", tt.in, got, err, tt.want)
				}
			}
		})
	}
}

// The SDKs refuse such a datum themselves, so only other clients can send it.
func TestJSONProtocol_DatumWithoutNameIsRejected(t *testing.T) {
	svc := New(NewMemoryStorage(""))

	code, body := postJSON(t, svc, actionPutMetricData, `{"Namespace": "Kumo/Test", "MetricData": [{"Value": 1}]}`)
	if code != http.StatusBadRequest || !strings.Contains(body, `"MissingParameter"`) {
		t.Errorf("code = %d, body = %s, want 400 MissingParameter", code, body)
	}
}

func TestJSONProtocol_NullListEntriesAreRejected(t *testing.T) {
	tests := []struct {
		action string
		body   string
		param  string
	}{
		{
			action: actionPutMetricData,
			body:   `{"Namespace": "Kumo/Test", "MetricData": [null]}`,
			param:  "MetricData.member.1",
		},
		{
			action: actionPutMetricData,
			body: `{"Namespace": "Kumo/Test", "MetricData": [
				{"MetricName": "Latency", "Value": 1, "Dimensions": [{"Name": "Account", "Value": "a"}, null]}
			]}`,
			param: "MetricData.member.1.Dimensions.member.2",
		},
		{
			action: actionPutMetricData,
			body:   `{"Namespace": "Kumo/Test", "MetricData": [{"MetricName": "Latency", "Values": [1, null], "Counts": [1, 1]}]}`,
			param:  "MetricData.member.1.Values.member.2",
		},
		{
			action: actionDeleteAlarms,
			body:   `{"AlarmNames": ["a", null]}`,
			param:  "AlarmNames.member.2",
		},
	}

	for _, tt := range tests {
		svc := New(NewMemoryStorage(""))

		code, body := postJSON(t, svc, tt.action, tt.body)
		if code != http.StatusBadRequest {
			t.Errorf("%s %s: code = %d, want 400; body=%s", tt.action, tt.param, code, body)
		}

		if !strings.Contains(body, `"InvalidParameterValue"`) || !strings.Contains(body, "The parameter "+tt.param+" must not be null.") {
			t.Errorf("%s: body = %s, want InvalidParameterValue naming %s", tt.action, body, tt.param)
		}

		code, body = postJSON(t, svc, actionListMetrics, `{}`)
		if code != http.StatusOK || strings.Contains(body, `"MetricName"`) {
			t.Errorf("%s %s: a rejected request stored metrics: %s", tt.action, tt.param, body)
		}
	}
}
