package cloudwatch

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A snapshot of an older version lists datapoints one by one under joined keys.
func TestMemoryStorage_LoadsDatapointsOfOlderSnapshots(t *testing.T) {
	dir := t.TempDir()
	at := time.Now().UTC().Add(-time.Hour).Truncate(time.Minute)

	snapshot := fmt.Sprintf(`{"metrics": {"Kumo|Latency|Host=a": {
		"namespace": "Kumo", "metricName": "Latency", "dimensions": [{"Name": "Host", "Value": "a"}],
		"datapoints": [
			{"Timestamp": %[1]q, "Value": 3, "Unit": ""},
			{"Timestamp": %[1]q, "Value": 4, "Unit": ""}
		]}}}`, at.Format(time.RFC3339))
	if err := os.WriteFile(filepath.Join(dir, "monitoring.json"), []byte(snapshot), 0o600); err != nil {
		t.Fatal(err)
	}

	svc := New(NewMemoryStorage("", WithDataDir(dir)))
	body := fmt.Sprintf(`{"Namespace": "Kumo", "MetricName": "Latency", "Dimensions": [{"Name": "Host", "Value": "a"}],
		"Statistics": ["SampleCount", "Sum"], "StartTime": %d, "EndTime": %d, "Period": 60}`, at.Unix(), at.Unix()+60)

	code, resp := postJSON(t, svc, actionGetMetricStatistics, body)
	if code != http.StatusOK || !strings.Contains(resp, `"SampleCount":2,"Sum":7,"Unit":"None"`) {
		t.Errorf("statistics = %d %s, want two samples that sum to 7", code, resp)
	}
}
