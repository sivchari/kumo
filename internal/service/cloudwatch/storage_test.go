package cloudwatch

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

// restartService closes svc and returns the service of the data it saved in dir.
func restartService(t *testing.T, svc *Service, dir string) *Service {
	t.Helper()

	if err := svc.Close(); err != nil {
		t.Fatal(err)
	}

	return New(NewMemoryStorage("", WithDataDir(dir)))
}

// Names and dimension values that hold the separators of a joined key still
// name their own metric, also after a restart.
func TestMemoryStorage_KeepsMetricsApart(t *testing.T) {
	dir := t.TempDir()
	svc := New(NewMemoryStorage("", WithDataDir(dir)))
	now := time.Now().Unix()

	metrics := []struct{ namespace, name, dimensions string }{
		{"a|b", "c", `[]`},
		{"a", "b|c", `[]`},
		{"a", "d", `[{"Name": "x", "Value": "1,y=2"}]`},
		{"a", "d", `[{"Name": "x", "Value": "1"}, {"Name": "y", "Value": "2"}]`},
	}

	for i, m := range metrics {
		body := fmt.Sprintf(`{"Namespace": %q, "MetricData": [{"MetricName": %q, "Dimensions": %s, "Value": %d}]}`,
			m.namespace, m.name, m.dimensions, i+1)
		if code, resp := postJSON(t, svc, actionPutMetricData, body); code != http.StatusOK {
			t.Fatalf("PutMetricData: code=%d body=%s", code, resp)
		}
	}

	svc = restartService(t, svc, dir)

	for i, m := range metrics {
		body := fmt.Sprintf(`{"Namespace": %q, "MetricName": %q, "Dimensions": %s, "Statistics": ["Sum"],
			"StartTime": %d, "EndTime": %d, "Period": 3600}`, m.namespace, m.name, m.dimensions, now-600, now+600)
		_, resp := postJSON(t, svc, actionGetMetricStatistics, body)

		var got GetMetricStatisticsResponse
		if err := json.Unmarshal([]byte(resp), &got); err != nil {
			t.Fatal(err)
		}

		if len(got.Datapoints) != 1 || *got.Datapoints[0].Sum != float64(i+1) {
			t.Errorf("statistics of %v after the restart = %s, want the sum %d", m, resp, i+1)
		}
	}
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

	statistics := fmt.Sprintf(`{"Namespace": "Kumo/Test", "MetricName": "Latency", "Statistics": ["Sum"],
		"StartTime": %d, "EndTime": %d, "Period": 3600}`, time.Now().Unix()-600, time.Now().Unix()+600)

	for action, want := range map[string][2]string{
		actionGetMetricStatistics: {statistics, `"Sum":7`},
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
