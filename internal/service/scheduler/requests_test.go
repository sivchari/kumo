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

	for _, tc := range []struct {
		title string
		name  string
		want  int
	}{
		{"longest", strings.Repeat("a", 64), http.StatusOK},
		{"every-kind", "Az09_.-", http.StatusOK},
		{"too-long", strings.Repeat("a", 65), http.StatusBadRequest},
		{"space", "a b", http.StatusBadRequest},
		{"slash", "a/b", http.StatusBadRequest},
	} {
		t.Run(tc.title, func(t *testing.T) {
			t.Parallel()

			svc := New(NewMemoryStorage())
			if got := send(t, svc.CreateSchedule, tc.name, "/schedules/x", schedule); got != tc.want {
				t.Errorf("CreateSchedule = %d, want %d", got, tc.want)
			}

			if got := send(t, svc.CreateScheduleGroup, tc.name, "/schedule-groups/x", ""); got != tc.want {
				t.Errorf("CreateScheduleGroup = %d, want %d", got, tc.want)
			}
		})
	}
}

func TestUntagResource_WithoutTagKeys(t *testing.T) {
	t.Parallel()

	svc := New(NewMemoryStorage())
	req := httptest.NewRequestWithContext(t.Context(), http.MethodDelete, "/tags/arn", nil)
	req.SetPathValue("arn", "arn:aws:scheduler:us-east-1:000000000000:schedule-group/default")

	rec := httptest.NewRecorder()
	svc.UntagResource(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusBadRequest)
	}
}

func TestCreateScheduleGroup_Body(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name string
		body string
		want int
	}{
		{"empty", "", http.StatusOK},
		{"tags", `{"Tags":[{"Key":"a","Value":"b"}]}`, http.StatusOK},
		{"tags-of-wrong-type", `{"Tags":{"a":"b"}}`, http.StatusBadRequest},
		{"cut-off", `{"Tags":[`, http.StatusBadRequest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			svc := New(NewMemoryStorage())
			if got := send(t, svc.CreateScheduleGroup, tc.name, "/schedule-groups/"+tc.name, tc.body); got != tc.want {
				t.Errorf("status = %d, want %d", got, tc.want)
			}
		})
	}
}
