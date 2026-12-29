package autoscaling

import (
	"testing"
	"time"
)

// day2030 returns a time of January 2030. The clock of a fixture starts on its
// first day, a Tuesday.
func day2030(day, hour, minute int) time.Time {
	return time.Date(2030, time.January, day, hour, minute, 0, 0, time.UTC)
}

// schedule stores a scheduled action of the group.
func (f *fixture) schedule(name string, action *ScheduledAction) {
	f.t.Helper()

	action.ScheduledActionName = name

	if err := f.storage.PutScheduledAction(f.t.Context(), testGroup, action); err != nil {
		f.t.Fatal(err)
	}
}

// at moves the clock and returns the group as a request then sees it.
func (f *fixture) at(when time.Time) *GroupView {
	f.t.Helper()

	f.clock = when
	f.reconcile()

	return f.view()
}

// listed returns how many scheduled actions of the group are described.
func (f *fixture) listed() int {
	f.t.Helper()

	result, err := f.service.describeScheduledActions(f.t.Context(), &DescribeScheduledActionsRequest{AutoScalingGroupName: testGroup})
	if err != nil {
		f.t.Fatal(err)
	}

	described, ok := result.(*describeScheduledActionsResult)
	if !ok {
		f.t.Fatalf("result = %T", result)
	}

	return len(described.ScheduledUpdateGroupActions)
}

func TestScheduledAction_RunsWhenDue(t *testing.T) {
	t.Parallel()

	hour := day2030(1, 1, 0)

	for name, tc := range map[string]struct {
		action ScheduledAction
		// put is when the action is scheduled, if that matters.
		put, want time.Time
	}{
		"a step from one value":   {action: ScheduledAction{Recurrence: "0/15 * * * *"}, put: day2030(1, 0, 1), want: day2030(1, 0, 15)},
		"once":                    {action: ScheduledAction{StartTime: &hour}, want: hour},
		"in a time zone":          {action: ScheduledAction{Recurrence: "30 9 * * *", TimeZone: "Asia/Tokyo"}, want: day2030(1, 0, 30)},
		"day of month or weekday": {action: ScheduledAction{Recurrence: "0 9 15 * FRI"}, want: day2030(4, 9, 0)},
		"Sunday as 7":             {action: ScheduledAction{Recurrence: "0 0 * * 7"}, want: day2030(6, 0, 0)},
		"ranges and steps":        {action: ScheduledAction{Recurrence: "10/20 5-6 * * *"}, want: day2030(1, 5, 10)},
		"a leap day":              {action: ScheduledAction{Recurrence: "0 0 29 FEB *"}, want: time.Date(2032, time.February, 29, 0, 0, 0, 0, time.UTC)},
		"first at its start time": {action: ScheduledAction{StartTime: &hour, Recurrence: "0 12 * * *"}, want: hour},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			f := newFixture(t, 0)
			one := 1
			tc.action.DesiredCapacity = &one

			if !tc.put.IsZero() {
				f.clock = tc.put
			}

			f.schedule("up", &tc.action)

			if got := f.at(tc.want.Add(-time.Second)).DesiredCapacity; got != 0 {
				t.Errorf("desired capacity = %d before %s, want 0", got, tc.want)
			}

			if got := f.at(tc.want).DesiredCapacity; got != 1 {
				t.Errorf("desired capacity = %d at %s, want 1", got, tc.want)
			}
		})
	}
}

// A run sets the sizes the action names, and keeps the desired capacity between
// the bounds. Bounds that would cross are not applied.
func TestScheduledAction_Sizes(t *testing.T) {
	t.Parallel()

	one, five, eleven, twenty := 1, 5, 11, 20

	for name, tc := range map[string]struct {
		action                ScheduledAction
		lowest, highest, want int
	}{
		"min above the desired capacity": {action: ScheduledAction{MinSize: &five}, lowest: 5, highest: 10, want: 5},
		"max below the desired capacity": {action: ScheduledAction{MaxSize: &one}, lowest: 0, highest: 1, want: 1},
		"desired capacity above the max": {action: ScheduledAction{DesiredCapacity: &twenty}, lowest: 0, highest: 10, want: 10},
		"min above the max":              {action: ScheduledAction{MinSize: &eleven}, lowest: 0, highest: 10, want: 3},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			f := newFixture(t, 3)
			start := day2030(1, 1, 0)
			tc.action.StartTime = &start
			f.schedule("resize", &tc.action)

			got := f.at(start)
			if got.MinSize != tc.lowest || got.MaxSize != tc.highest || got.DesiredCapacity != tc.want || len(got.Instances) < tc.want {
				t.Errorf("min, max, desired = %d, %d, %d with %d instances, want %d, %d, %d",
					got.MinSize, got.MaxSize, got.DesiredCapacity, len(got.Instances), tc.lowest, tc.highest, tc.want)
			}
		})
	}
}

// A recurring action runs again and again until its end time, which is not one
// of its runs, and is then gone.
func TestScheduledAction_UntilEndTime(t *testing.T) {
	t.Parallel()

	f := newFixture(t, 0)
	one, end := 1, day2030(3, 1, 0)
	f.schedule("daily", &ScheduledAction{DesiredCapacity: &one, Recurrence: "0 1 * * *", EndTime: &end})

	for day, want := range []int{1, 1, 0} {
		if err := f.storage.SetDesiredCapacity(t.Context(), testGroup, 0, false); err != nil {
			t.Fatal(err)
		}

		if got := f.at(day2030(day+1, 1, 0)).DesiredCapacity; got != want {
			t.Errorf("desired capacity = %d on day %d, want %d", got, day+1, want)
		}
	}

	if got := f.listed(); got != 0 {
		t.Errorf("%d actions listed after the end time, want none", got)
	}
}

// Of the runs that came due while nothing asked about the group, the latest one
// decides.
func TestScheduledAction_MissedRuns(t *testing.T) {
	t.Parallel()

	f := newFixture(t, 0)
	one, two := 1, 2
	f.schedule("a-morning", &ScheduledAction{DesiredCapacity: &two, Recurrence: "0 8 * * *"})
	f.schedule("z-evening", &ScheduledAction{DesiredCapacity: &one, Recurrence: "0 20 * * *"})

	if got := f.at(day2030(4, 12, 0)).DesiredCapacity; got != 2 {
		t.Errorf("desired capacity = %d after the morning run, want 2", got)
	}
}

// What came due while ScheduledActions was suspended never runs.
func TestScheduledAction_Suspended(t *testing.T) {
	t.Parallel()

	f := newFixture(t, 0)
	one, two, start := 1, 2, day2030(1, 1, 0)
	f.schedule("once", &ScheduledAction{DesiredCapacity: &one, StartTime: &start})
	f.schedule("daily", &ScheduledAction{DesiredCapacity: &two, Recurrence: "0 3 * * *"})

	if err := f.storage.SetProcesses(t.Context(), testGroup, []string{processScheduledActions}, true); err != nil {
		t.Fatal(err)
	}

	f.clock = day2030(1, 4, 0)

	if err := f.storage.SetProcesses(t.Context(), testGroup, []string{processScheduledActions}, false); err != nil {
		t.Fatal(err)
	}

	if got := f.at(day2030(1, 5, 0)).DesiredCapacity; got != 0 {
		t.Errorf("desired capacity = %d after resuming, want 0", got)
	}

	if got := f.listed(); got != 1 {
		t.Errorf("%d actions listed, want the recurring one", got)
	}

	if got := f.at(day2030(2, 3, 0)).DesiredCapacity; got != 2 {
		t.Errorf("desired capacity = %d at the next run, want 2", got)
	}
}

// A run that came due while kumo was down happens after the restart.
func TestScheduledAction_SurvivesRestart(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	f := newFixture(t, 0, WithDataDir(dir))
	one, start := 1, day2030(1, 1, 0)
	f.schedule("once", &ScheduledAction{DesiredCapacity: &one, StartTime: &start})

	if err := f.storage.Close(); err != nil {
		t.Fatal(err)
	}

	f.storage = NewMemoryStorage(WithDataDir(dir))
	f.storage.now = func() time.Time { return f.clock }
	f.service = New(f.storage)
	f.service.SetDependencies(f.compute, nil, nil)

	f.clock = day2030(1, 2, 0)

	// Listing is the first request after the restart, and runs what is due.
	if got := f.listed(); got != 0 {
		t.Errorf("%d actions listed after it ran, want none", got)
	}

	if got := f.view().DesiredCapacity; got != 1 {
		t.Errorf("desired capacity = %d after the restart, want 1", got)
	}
}

// A policy adjusts the capacity left by a run that is due, even if no request
// made that run yet.
func TestScheduledAction_DueBeforePolicy(t *testing.T) {
	t.Parallel()

	f := newFixture(t, 0)
	one, two, start := 1, 2, day2030(1, 1, 0)
	f.schedule("once", &ScheduledAction{DesiredCapacity: &two, StartTime: &start})

	_, err := f.storage.PutScalingPolicy(t.Context(), &ScalingPolicy{
		AutoScalingGroupName: testGroup, PolicyName: "more", AdjustmentType: "ChangeInCapacity", ScalingAdjustment: &one,
	})
	if err != nil {
		t.Fatal(err)
	}

	f.clock = day2030(1, 2, 0)

	request := &ExecutePolicyRequest{PolicyRequest: PolicyRequest{AutoScalingGroupName: testGroup, PolicyName: "more"}}
	if err := f.storage.ExecutePolicy(t.Context(), request); err != nil {
		t.Fatal(err)
	}

	if got := f.view().DesiredCapacity; got != 3 {
		t.Errorf("desired capacity = %d, want the scheduled 2 and one more", got)
	}
}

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
