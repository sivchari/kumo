package autoscaling

import (
	"testing"
	"time"
)

// A recurring schedule whose StartTime has passed still accepts an update that
// sends the same StartTime again.
func TestPutScheduledAction_ResentStartTime(t *testing.T) {
	t.Parallel()

	f := newFixture(t, 0)
	start := f.clock.Add(time.Hour)
	later := start.Add(time.Minute)

	put := func(startTime time.Time, recurrence string) error {
		size := 1

		return f.storage.PutScheduledAction(t.Context(), testGroup, &ScheduledAction{
			ScheduledActionName: "night", MinSize: &size, StartTime: &startTime, Recurrence: recurrence,
		})
	}

	if err := put(start.Add(time.Millisecond), "0 20 * * *"); err != nil {
		t.Fatal(err)
	}

	f.clock = start.Add(time.Hour)

	if err := put(start, "0 22 * * *"); err != nil {
		t.Errorf("resending the start time was refused: %v", err)
	}

	if err := put(later, "0 22 * * *"); err == nil {
		t.Error("another start time in the past was accepted")
	}

	if err := put(start, ""); err == nil {
		t.Error("a start time in the past was accepted without a recurrence")
	}
}
