package scheduler

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// send returns the status that handler answers a request with, whose path value
// name is name.
func send(t *testing.T, handler http.HandlerFunc, name, target, body string) int {
	t.Helper()

	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, target, strings.NewReader(body))
	req.SetPathValue("name", name)

	rec := httptest.NewRecorder()
	handler(rec, req)

	return rec.Code
}

func TestCreate_Names(t *testing.T) {
	t.Parallel()

	const schedule = `{"ScheduleExpression":"rate(1 hour)","FlexibleTimeWindow":{"Mode":"OFF"},"Target":{"Arn":"a"}}`

	for name, want := range map[string]int{
		// The longest name, with every kind of character it may have.
		strings.Repeat("Az09_.-x", 8): http.StatusOK,
		"a b":                         http.StatusBadRequest,
	} {
		svc := New(NewMemoryStorage())
		if got := send(t, svc.CreateSchedule, name, "/schedules/x", schedule); got != want {
			t.Errorf("CreateSchedule %q = %d, want %d", name, got, want)
		}

		if got := send(t, svc.CreateScheduleGroup, name, "/schedule-groups/x", ""); got != want {
			t.Errorf("CreateScheduleGroup %q = %d, want %d", name, got, want)
		}
	}
}

// Tags written as a map are refused, not dropped.
func TestCreateScheduleGroup_MalformedTags(t *testing.T) {
	t.Parallel()

	svc := New(NewMemoryStorage())

	got := send(t, svc.CreateScheduleGroup, "tagged", "/schedule-groups/tagged", `{"Tags":{"a":"b"}}`)
	if got != http.StatusBadRequest {
		t.Errorf("CreateScheduleGroup = %d, want %d", got, http.StatusBadRequest)
	}
}
