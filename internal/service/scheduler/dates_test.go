package scheduler

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Snapshots hold the dates as strings, in the zone they were given in.
func TestGetSchedule_DatesOfAnOldSnapshot(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	snapshot := `{"schedules":{"default/old":{"Name":"old","GroupName":"default",
"StartDate":"2026-01-02T09:30:00+09:00","EndDate":"2026-01-02T00:30:00.5Z"}},"scheduleGroups":{}}`

	if err := os.WriteFile(filepath.Join(dir, "scheduler.json"), []byte(snapshot), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/schedules/old", http.NoBody)
	req.SetPathValue("name", "old")

	rec := httptest.NewRecorder()
	New(NewMemoryStorage(WithDataDir(dir))).GetSchedule(rec, req)

	for _, want := range []string{`"StartDate":1767313800,`, `"EndDate":1767313800.5,`} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Errorf("GetSchedule = %s, want %s in it", rec.Body, want)
		}
	}
}

// A date that is not a number, or that no snapshot could hold, is refused.
func TestCreateSchedule_InvalidDate(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		date string
	}{
		{name: "string", date: `"2026-01-02T00:30:00Z"`},
		{name: "after the year 9999", date: `253402300800`},
		{name: "before the year 0", date: `-62167219201`},
		{name: "beyond int64 milliseconds", date: `1e300`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			body := `{"ScheduleExpression":"rate(1 hour)","FlexibleTimeWindow":{"Mode":"OFF"},"Target":{},"StartDate":` + tt.date + `}`
			req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/schedules/bad", strings.NewReader(body))
			req.SetPathValue("name", "bad")

			rec := httptest.NewRecorder()
			New(NewMemoryStorage()).CreateSchedule(rec, req)

			if rec.Code != http.StatusBadRequest || rec.Header().Get("X-Amzn-Errortype") != errValidationException {
				t.Errorf("CreateSchedule = %d %s, want 400 %s", rec.Code, rec.Body, errValidationException)
			}
		})
	}
}
