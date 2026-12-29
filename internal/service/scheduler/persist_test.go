package scheduler

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/sivchari/kumo/internal/storage"
)

// createSaved creates a group called name and a schedule in it, with every
// setting they take.
func createSaved(t *testing.T, s *MemoryStorage, name string) {
	t.Helper()

	start := Timestamp(time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC))
	end := Timestamp(time.Date(2031, 1, 2, 3, 4, 5, 0, time.UTC))

	if _, err := s.CreateScheduleGroup(t.Context(), name, &CreateScheduleGroupRequest{
		Name: name, Tags: []Tag{{Key: "k", Value: "v"}},
	}); err != nil {
		t.Fatalf("CreateScheduleGroup: %v", err)
	}

	if _, err := s.CreateSchedule(t.Context(), name, &CreateScheduleRequest{
		GroupName: name, Description: "d", State: "DISABLED", ActionAfterCompletion: "DELETE", KmsKeyArn: "key",
		ScheduleExpression: "rate(1 hour)", ScheduleExpressionTimezone: "Asia/Tokyo", StartDate: &start, EndDate: &end,
		FlexibleTimeWindow: &FlexibleTimeWindow{Mode: "OFF"},
		Target:             &Target{Arn: "arn:aws:sqs:us-east-1:000000000000:q", RoleArn: "role", Input: "{}"},
	}); err != nil {
		t.Fatalf("CreateSchedule: %v", err)
	}
}

// readSaved returns what a restart must keep: what createSaved made and the
// default group, which is made at startup.
func readSaved(t *testing.T, s *MemoryStorage, name string) string {
	t.Helper()

	ctx := t.Context()

	schedule, err := s.GetSchedule(ctx, name, name)
	if err != nil {
		t.Fatalf("GetSchedule: %v", err)
	}

	groupNames := []string{name, defaultGroupName}
	saved := make([]any, 0, 1+2*len(groupNames))
	saved = append(saved, schedule)

	for _, groupName := range groupNames {
		group, err := s.GetScheduleGroup(ctx, groupName)
		if err != nil {
			t.Fatalf("GetScheduleGroup: %v", err)
		}

		tags, err := s.ListTagsForResource(ctx, group.ARN)
		if err != nil {
			t.Fatalf("ListTagsForResource: %v", err)
		}

		saved = append(saved, group, tags)
	}

	data, err := json.Marshal(saved)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}

	return string(data)
}

func TestNewMemoryStorage_RestoresState(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	s := NewMemoryStorage(WithDataDir(dir))
	restarted := func(name string) {
		t.Helper()

		want := readSaved(t, s, name)
		if got := readSaved(t, NewMemoryStorage(WithDataDir(dir)), name); got != want {
			t.Errorf("after a restart = %s, want %s", got, want)
		}
	}

	createSaved(t, s, "first")

	group, err := s.GetScheduleGroup(t.Context(), defaultGroupName)
	if err != nil {
		t.Fatalf("GetScheduleGroup: %v", err)
	}

	if err := s.TagResource(t.Context(), group.ARN, []Tag{{Key: "env", Value: "test"}}); err != nil {
		t.Fatalf("TagResource: %v", err)
	}

	// Changes are written in the background, without waiting for Close.
	storage.FlushSnapshots()
	restarted("first")

	createSaved(t, s, "second")

	if err := s.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	restarted("second")
}
