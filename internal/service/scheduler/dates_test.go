package scheduler

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func TestUpdateSchedule_Dates(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		s := NewMemoryStorage()

		created, err := s.CreateSchedule(t.Context(), "s", &CreateScheduleRequest{})
		if err != nil {
			t.Fatalf("CreateSchedule: %v", err)
		}

		time.Sleep(time.Hour)

		updated, err := s.UpdateSchedule(t.Context(), "s", &UpdateScheduleRequest{})
		if err != nil {
			t.Fatalf("UpdateSchedule: %v", err)
		}

		if !updated.CreationDate.Equal(created.CreationDate) {
			t.Errorf("CreationDate = %s, want %s", updated.CreationDate, created.CreationDate)
		}

		if want := created.CreationDate.Add(time.Hour); !updated.LastModificationDate.Equal(want) {
			t.Errorf("LastModificationDate = %s, want %s", updated.LastModificationDate, want)
		}
	})
}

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

// A date after the year 9999 would stop every later save of the snapshot.
func TestCreateSchedule_DateNoSnapshotCanHold(t *testing.T) {
	t.Parallel()

	const body = `{"ScheduleExpression":"rate(1 hour)","FlexibleTimeWindow":{"Mode":"OFF"},` +
		`"Target":{"Arn":"a","RoleArn":"arn:aws:iam::000000000000:role/r"},"StartDate":253402300800}`

	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/schedules/far", strings.NewReader(body))
	req.SetPathValue("name", "far")

	rec := httptest.NewRecorder()
	New(NewMemoryStorage()).CreateSchedule(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Errorf("CreateSchedule = %d, want %d", rec.Code, http.StatusBadRequest)
	}
}
