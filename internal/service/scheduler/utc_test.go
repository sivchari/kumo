package scheduler

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// A date given with an offset keeps it, and the response ends in Z.
func TestGetSchedule_DatesAreUTC(t *testing.T) {
	t.Parallel()

	store := NewMemoryStorage()
	start, end := "2026-01-02T09:30:00+09:00", "2026-01-02T00:30:00-05:00"

	if _, err := store.CreateSchedule(t.Context(), "zone", &CreateScheduleRequest{StartDate: &start, EndDate: &end}); err != nil {
		t.Fatalf("CreateSchedule: %v", err)
	}

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/schedules/zone", http.NoBody)
	req.SetPathValue("name", "zone")

	rec := httptest.NewRecorder()
	New(store).GetSchedule(rec, req)

	for _, want := range []string{`"StartDate":"2026-01-02T00:30:00Z"`, `"EndDate":"2026-01-02T05:30:00Z"`} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Errorf("GetSchedule = %s, want %s in it", rec.Body, want)
		}
	}
}
