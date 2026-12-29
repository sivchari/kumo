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

	const body = `{"ScheduleExpression":"rate(1 hour)","FlexibleTimeWindow":{"Mode":"OFF"},"Target":{"Arn":"a","RoleArn":"arn:aws:iam::000000000000:role/r"},"State":"DISABLED"}`

	call(svc.CreateSchedule, http.MethodPost, body)

	var group sync.WaitGroup

	for range 20 {
		group.Go(func() { call(svc.UpdateSchedule, http.MethodPut, body) })
		group.Go(func() { call(svc.GetSchedule, http.MethodGet, "") })
		group.Go(func() { call(svc.ListSchedules, http.MethodGet, "") })
	}

	group.Wait()
}
