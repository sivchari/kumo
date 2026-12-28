package scheduler

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// Run with -race: the handlers read what UpdateSchedule writes.
func TestSchedules_ConcurrentReadsAndUpdates(t *testing.T) {
	t.Parallel()

	svc := New(NewMemoryStorage())
	call := func(handler http.HandlerFunc, method, body string) {
		req := httptest.NewRequestWithContext(t.Context(), method, "/schedules/busy", strings.NewReader(body))
		req.SetPathValue("name", "busy")

		rec := httptest.NewRecorder()
		handler(rec, req)

		if rec.Code != http.StatusOK {
			t.Errorf("%s = %d %s", method, rec.Code, rec.Body)
		}
	}

	const body = `{"ScheduleExpression":"rate(1 hour)","FlexibleTimeWindow":{"Mode":"OFF"},"Target":{"Arn":"a"},"State":"DISABLED"}`

	call(svc.CreateSchedule, http.MethodPost, body)

	var group sync.WaitGroup

	for range 20 {
		group.Go(func() { call(svc.UpdateSchedule, http.MethodPut, body) })
		group.Go(func() { call(svc.GetSchedule, http.MethodGet, "") })
		group.Go(func() { call(svc.ListSchedules, http.MethodGet, "") })
	}

	group.Wait()
}

func TestMemoryStorage_SharesNothingWithCallers(t *testing.T) {
	t.Parallel()

	store := NewMemoryStorage()
	attempts := int32(3)
	target := &Target{Arn: "a", RetryPolicy: &RetryPolicy{MaximumRetryAttempts: &attempts}}

	created, err := store.CreateSchedule(t.Context(), "own", &CreateScheduleRequest{Target: target})
	if err != nil {
		t.Fatalf("CreateSchedule: %v", err)
	}

	// Neither what was passed in nor what was returned is what is stored.
	const changed = "changed"

	target.Arn = changed
	attempts = 9
	created.Target.Arn = changed

	listed, err := store.ListSchedules(t.Context(), "", 0)
	if err != nil {
		t.Fatalf("ListSchedules: %v", err)
	}

	listed[0].Target.Arn = changed

	got, err := store.GetSchedule(t.Context(), "own", "")
	if err != nil {
		t.Fatalf("GetSchedule: %v", err)
	}

	if got.Target.Arn != "a" || *got.Target.RetryPolicy.MaximumRetryAttempts != 3 {
		t.Errorf("target = %q, %d attempts, want a, 3", got.Target.Arn, *got.Target.RetryPolicy.MaximumRetryAttempts)
	}
}
