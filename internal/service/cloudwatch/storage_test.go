package cloudwatch

import (
	"net/http"
	"strings"
	"testing"
)

// restartService closes svc and returns the service of the data it saved in dir.
func restartService(t *testing.T, svc *Service, dir string) *Service {
	t.Helper()

	if err := svc.Close(); err != nil {
		t.Fatal(err)
	}

	return New(NewMemoryStorage("", WithDataDir(dir)))
}

func TestMemoryStorage_SurvivesRestart(t *testing.T) {
	const arn = "arn:aws:cloudwatch:us-east-1:000000000000:alarm:" + testHistoryAlarm

	dir := t.TempDir()
	svc := New(NewMemoryStorage("", WithDataDir(dir)))

	send := func(action, body string) string {
		t.Helper()

		code, resp := postJSON(t, svc, action, body)
		if code != http.StatusOK {
			t.Fatalf("%s: code=%d body=%s", action, code, resp)
		}

		return resp
	}

	send(actionPutMetricData, `{"Namespace": "Kumo/Test", "MetricData": [{"MetricName": "Latency", "Value": 7}]}`)
	putTestAlarm(t, svc, testHistoryAlarm)
	setAlarmState(t, svc, "ALARM")
	send(actionTagResource, `{"ResourceARN": "`+arn+`", "Tags": [{"Key": "env", "Value": "test"}]}`)

	first := describeHistory(t, svc, `{"MaxRecords": 1, "ScanBy": "TimestampAscending"}`)

	svc = restartService(t, svc, dir)

	for action, want := range map[string][2]string{
		actionGetMetricStatistics: {`{"Namespace": "Kumo/Test", "MetricName": "Latency", "Statistics": ["Sum"]}`, `"Sum":7`},
		actionDescribeAlarms:      {`{}`, `"StateValue":"ALARM"`},
		actionListTagsForResource: {`{"ResourceARN": "` + arn + `"}`, `{"Key":"env","Value":"test"}`},
	} {
		if got := send(action, want[0]); !strings.Contains(got, want[1]) {
			t.Errorf("%s after the restart = %s, want %s", action, got, want[1])
		}
	}

	// A page token handed out before the restart goes on to the items after
	// it, those recorded since included.
	setAlarmState(t, svc, "OK")

	rest := describeHistory(t, svc, `{"ScanBy": "TimestampAscending", "NextToken": "`+first.NextToken+`"}`)
	if len(rest.AlarmHistoryItems) != 2 || rest.AlarmHistoryItems[1].HistorySummary != "Alarm updated from ALARM to OK" {
		t.Errorf("items after the restart = %+v, want the two state updates", rest.AlarmHistoryItems)
	}
}
