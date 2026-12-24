package autoscaling

import (
	"context"
	"errors"
	"strconv"
	"testing"
	"time"
)

const testWarmup = 60

// versionCompute launches the version of the launch template it is asked for.
type versionCompute struct {
	templateCompute

	// failing is a version nothing can be launched from.
	failing string
}

func (c *versionCompute) LaunchFromTemplate(ctx context.Context, launch *TemplateLaunch, at Placement, tags map[string]string) (*ComputeInstance, error) {
	version := launch.LaunchTemplate.Version
	if version == c.failing {
		return nil, errTestLaunch
	}

	instance, err := c.templateCompute.LaunchFromTemplate(ctx, launch, at, tags)
	if err != nil {
		return nil, err
	}

	instance.LaunchTemplate.Version = version
	instance.InstanceType = testType

	return instance, nil
}

type refreshFixture struct {
	*fixture

	versions *versionCompute
}

// newRefreshFixture returns a group of size instances of version 1 of a launch
// template, which is also its max size.
func newRefreshFixture(t *testing.T, size int, opts ...Option) *refreshFixture {
	t.Helper()

	f := &refreshFixture{fixture: newFixture(t, 0, opts...)}
	f.versions = &versionCompute{templateCompute: templateCompute{f.compute}}
	f.service.SetDependencies(f.versions, nil, nil)

	err := f.storage.UpdateGroup(t.Context(), testGroup, &GroupChange{
		Settings: &GroupSettings{MaxSize: &size, DesiredCapacity: &size, LaunchTemplate: specOf("1")},
	})
	if err != nil {
		t.Fatal(err)
	}

	f.reconcile()

	return f
}

func specOf(version string) *LaunchTemplateSpecification {
	return &LaunchTemplateSpecification{LaunchTemplateID: testTemplateID, Version: version}
}

// preferences asks for the percentages, a maximum of 0 leaving it out.
func preferences(low, high int) *RefreshPreferences {
	warmup := testWarmup
	p := &RefreshPreferences{MinHealthyPercentage: &low, InstanceWarmup: &warmup, ScaleInProtectedInstances: choiceIgnore}

	if high > 0 {
		p.MaxHealthyPercentage = &high
	}

	return p
}

// start refreshes the group to version 2.
func (f *refreshFixture) start(p *RefreshPreferences) {
	f.t.Helper()

	_, err := f.storage.StartInstanceRefresh(f.t.Context(), &StartInstanceRefreshRequest{
		AutoScalingGroupName: testGroup,
		Preferences:          p,
		DesiredConfiguration: &DesiredConfiguration{LaunchTemplate: specOf("2")},
	})
	if err != nil {
		f.t.Fatal(err)
	}

	f.reconcile()
}

func (f *refreshFixture) pass(d time.Duration) {
	f.clock = f.clock.Add(d)
	f.reconcile()
}

func (f *refreshFixture) latest() *InstanceRefresh {
	f.t.Helper()

	refreshes, err := f.storage.InstanceRefreshes(f.t.Context(), testGroup)
	if err != nil {
		f.t.Fatal(err)
	}

	return refreshes[0]
}

// versionsInService counts the instances in service by template version.
func (f *refreshFixture) versionsInService() map[string]int {
	out := map[string]int{}

	for _, instance := range f.view().Instances {
		if instance.LifecycleState == phaseInService {
			out[instance.LaunchTemplate.Version]++
		}
	}

	return out
}

// instanceIn returns the ID of an instance of the version in the state.
func (f *refreshFixture) instanceIn(state, version string) string {
	f.t.Helper()

	for _, instance := range f.view().Instances {
		if instance.LifecycleState == state && instance.LaunchTemplate.Version == version {
			return instance.InstanceID
		}
	}

	f.t.Fatalf("no instance of version %s is %s: %v", version, state, f.states())

	return ""
}

func (f *refreshFixture) assertProgress(status string, percentage, remaining int) {
	f.t.Helper()

	got := f.latest()
	if got.Status != status || got.PercentageComplete != percentage || got.InstancesToUpdate != remaining {
		f.t.Errorf("refresh = %s %d%% with %d to update (%q), want %s %d%% with %d",
			got.Status, got.PercentageComplete, got.InstancesToUpdate, got.StatusReason, status, percentage, remaining)
	}
}

// finish lets warmups pass until the refresh ends, checking that the group
// never holds more than limit instances.
func (f *refreshFixture) finish(limit int) {
	f.t.Helper()

	for range 100 {
		if total := len(f.view().Instances); total > limit {
			f.t.Fatalf("the group holds %d instances, more than %d", total, limit)
		}

		if f.latest().EndTime != nil {
			return
		}

		f.pass(testWarmup * time.Second)
	}

	f.t.Fatalf("the refresh did not end: %+v", f.latest())
}

// Each batch leaves enough healthy instances, and the next one waits for the
// replacements to warm up.
func TestRefresh_Batches(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		size, low, high int
		// inService and total are right after the start.
		inService, total int
		batches          int
	}{
		"terminate first": {size: 10, low: 70, inService: 7, total: 10, batches: 4},
		"all at once":     {size: 4, low: 0, inService: 0, total: 4, batches: 1},
		"launch first":    {size: 4, low: 100, high: 100, inService: 4, total: 5, batches: 4},
		"launch a batch":  {size: 20, low: 100, high: 110, inService: 20, total: 22, batches: 10},
		"too small for percentages, maximum asked": {size: 2, low: 90, high: 100, inService: 2, total: 3, batches: 2},
		"too small for percentages, no maximum":    {size: 2, low: 90, inService: 1, total: 2, batches: 2},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			f := newRefreshFixture(t, tc.size)
			f.start(preferences(tc.low, tc.high))

			old := f.versionsInService()["1"]
			if total := len(f.view().Instances); old+f.versionsInService()["2"] != tc.total || total != tc.total {
				t.Errorf("after the start the group holds %d instances %v, want %d", total, f.versionsInService(), tc.total)
			}

			batches := 0
			for ; f.latest().EndTime == nil && batches < tc.size+1; batches++ {
				f.pass(testWarmup * time.Second)
			}

			if batches != tc.batches {
				t.Errorf("the refresh took %d warmups, want %d", batches, tc.batches)
			}

			f.assertProgress(refreshSuccessful, percent, 0)

			if got := f.versionsInService(); got["2"] != tc.size || got["1"] != 0 {
				t.Errorf("versions = %v, want %d of version 2", got, tc.size)
			}

			if version := f.view().LaunchTemplate.Version; version != "2" {
				t.Errorf("the group launches version %s, want the desired 2", version)
			}
		})
	}
}

func TestRefresh_WarmupHoldsTheNextBatch(t *testing.T) {
	t.Parallel()

	f := newRefreshFixture(t, 2)
	f.start(preferences(50, 100))
	f.assertProgress(refreshInProgress, 0, 1)

	f.pass((testWarmup - 1) * time.Second)
	f.assertProgress(refreshInProgress, 0, 1)

	f.pass(time.Second)
	f.assertProgress(refreshInProgress, 50, 0)

	f.pass(testWarmup * time.Second)
	f.assertProgress(refreshSuccessful, percent, 0)
}

// Instances a terminating hook holds count toward the max size margin, both
// when terminating and when launching first.
func TestRefresh_TerminatingHooks(t *testing.T) {
	t.Parallel()

	for name, p := range map[string]*RefreshPreferences{
		"terminate first": preferences(0, 0),
		"launch first":    preferences(100, 110),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			f := newRefreshFixture(t, 4)
			f.putHook(transitionTerminating, resultContinue)
			f.start(p)

			for range 20 {
				if total := len(f.view().Instances); total > 5 {
					t.Fatalf("the group holds %d instances, more than its max size and margin", total)
				}

				f.pass(minHeartbeatTimeout * time.Second)
			}

			f.assertProgress(refreshSuccessful, percent, 0)
		})
	}
}

// A replacement that turns unhealthy is replaced again, and holds the next
// instance until one stays healthy.
func TestRefresh_UnhealthyReplacement(t *testing.T) {
	t.Parallel()

	f := newRefreshFixture(t, 2)
	f.start(preferences(50, 0))

	for range 3 {
		id := f.instanceIn(phaseInService, "2")
		if err := f.storage.SetInstanceHealth(t.Context(), id, healthUnhealthy, false); err != nil {
			t.Fatal(err)
		}

		f.pass((testWarmup - 1) * time.Second)
		f.assertProgress(refreshInProgress, 0, 1)

		if got := f.versionsInService(); got["1"] != 1 || got["2"] != 1 {
			t.Errorf("versions = %v, want one instance of each", got)
		}
	}

	f.finish(3)
	f.assertProgress(refreshSuccessful, percent, 0)
}

// A launch hook that abandons the replacements holds the refresh until one is
// continued.
func TestRefresh_AbandonedLaunch(t *testing.T) {
	t.Parallel()

	f := newRefreshFixture(t, 2)
	f.putHook(transitionLaunching, resultAbandon)
	f.start(preferences(50, 0))

	for range 3 {
		f.pass(minHeartbeatTimeout * time.Second)
		f.assertProgress(refreshInProgress, 0, 1)

		if got := f.versionsInService(); got["1"] != 1 || got["2"] != 0 {
			t.Errorf("versions = %v, want only the instance still to replace", got)
		}
	}

	for range 2 {
		err := f.storage.CompleteLifecycleAction(t.Context(), &LifecycleActionRequest{
			AutoScalingGroupName:  testGroup,
			LifecycleHookName:     testHook,
			InstanceID:            f.instanceIn(phasePendingWait, "2"),
			LifecycleActionResult: resultContinue,
		})
		if err != nil {
			t.Fatal(err)
		}

		f.reconcile()
		f.pass(testWarmup * time.Second)
	}

	f.assertProgress(refreshSuccessful, percent, 0)
}

// A refresh whose launches keep failing stays InProgress until it is cancelled.
func TestRefresh_LaunchFailure(t *testing.T) {
	t.Parallel()

	f := newRefreshFixture(t, 2)
	f.versions.failing = "2"
	f.start(preferences(50, 0))

	for range 3 {
		f.pass(24 * time.Hour)
		f.assertProgress(refreshInProgress, 0, 1)
	}

	if _, err := f.storage.CancelInstanceRefresh(t.Context(), testGroup, true); err != nil {
		t.Fatal(err)
	}

	f.finish(2)
	f.assertProgress(refreshCancelled, 0, 1)

	if got := f.versionsInService(); got["1"] != 2 {
		t.Errorf("versions = %v, want the group back at two of version 1", got)
	}
}

func TestRefresh_Protection(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		choice, status, reason string
		// old is how many instances of version 1 stay.
		old int
	}{
		"ignore":  {choice: choiceIgnore, status: refreshSuccessful, old: 1},
		"replace": {choice: choiceRefresh, status: refreshSuccessful},
		"wait":    {choice: choiceWait, status: refreshInProgress, reason: waitingProtected, old: 1},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			f := newRefreshFixture(t, 2)
			protected := []string{f.view().Instances[0].InstanceID}

			if err := f.storage.SetInstanceProtection(t.Context(), testGroup, protected, true); err != nil {
				t.Fatal(err)
			}

			p := preferences(50, 0)
			p.ScaleInProtectedInstances = tc.choice
			f.start(p)
			f.pass(testWarmup * time.Second)
			f.pass(24 * time.Hour)

			if got := f.latest(); got.Status != tc.status || got.StatusReason != tc.reason {
				t.Errorf("status = %s %q, want %s %q", got.Status, got.StatusReason, tc.status, tc.reason)
			}

			if got := f.versionsInService()["1"]; got != tc.old {
				t.Errorf("%d instances of version 1 stay, want %d", got, tc.old)
			}

			if err := f.storage.SetInstanceProtection(t.Context(), testGroup, protected, false); err != nil {
				// An instance the refresh replaced is gone from the group.
				return
			}

			f.reconcile()
			f.finish(3)

			if got := f.latest(); got.Status != refreshSuccessful || got.StatusReason != "" {
				t.Errorf("status = %s %q after lifting the protection, want %s", got.Status, got.StatusReason, refreshSuccessful)
			}
		})
	}
}

func TestRefresh_SuspendedProcesses(t *testing.T) {
	t.Parallel()

	for _, process := range []string{processInstanceRefresh, processLaunch, processTerminate} {
		t.Run(process, func(t *testing.T) {
			t.Parallel()

			f := newRefreshFixture(t, 2)
			if err := f.storage.SetProcesses(t.Context(), testGroup, []string{process}, true); err != nil {
				t.Fatal(err)
			}

			f.start(preferences(50, 0))
			f.pass(time.Hour)

			if got := f.versionsInService(); got["1"] != 2 {
				t.Errorf("versions = %v while %s is suspended, want both of version 1", got, process)
			}

			if err := f.storage.SetProcesses(t.Context(), testGroup, []string{process}, false); err != nil {
				t.Fatal(err)
			}

			f.finish(3)
			f.assertProgress(refreshSuccessful, percent, 0)
		})
	}
}

func TestRefresh_Cancel(t *testing.T) {
	t.Parallel()

	for name, wait := range map[string]bool{"waiting": true, "at once": false} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			f := newRefreshFixture(t, 2)
			f.putHook(transitionTerminating, resultContinue)
			f.start(preferences(50, 0))

			if _, err := f.storage.CancelInstanceRefresh(t.Context(), testGroup, wait); err != nil {
				t.Fatal(err)
			}

			f.reconcile()

			want := refreshCancelled
			if wait {
				want = refreshCancelling
			}

			if got := f.latest().Status; got != want {
				t.Errorf("status = %s with a hook waiting, want %s", got, want)
			}

			f.pass(minHeartbeatTimeout * time.Second)

			if got := f.latest().Status; got != refreshCancelled {
				t.Errorf("status = %s, want %s", got, refreshCancelled)
			}

			var apiErr *Error
			if _, err := f.storage.CancelInstanceRefresh(t.Context(), testGroup, true); !errors.As(err, &apiErr) || apiErr.Code != codeNoActiveRefresh {
				t.Errorf("cancelling again = %v, want %s", err, codeNoActiveRefresh)
			}

			if version := f.view().LaunchTemplate.Version; version != "1" {
				t.Errorf("the group launches version %s, want it unchanged", version)
			}
		})
	}
}

// Outdated instances of the warm pool are replaced after those in service, and
// are not moved into service meanwhile.
func TestRefresh_WarmPool(t *testing.T) {
	t.Parallel()

	f := newRefreshFixture(t, 2)
	two, three := 2, 3

	if err := f.storage.UpdateGroup(t.Context(), testGroup, &GroupChange{Settings: &GroupSettings{MaxSize: &three}}); err != nil {
		t.Fatal(err)
	}

	if err := f.storage.PutWarmPool(t.Context(), &PutWarmPoolRequest{AutoScalingGroupName: testGroup, MinSize: &two}); err != nil {
		t.Fatal(err)
	}

	f.reconcile()
	f.start(preferences(50, 0))
	f.finish(6)

	versions := map[string]int{}
	for _, instance := range f.view().Instances {
		versions[instance.LifecycleState+" "+instance.LaunchTemplate.Version]++
	}

	f.reconcile()

	if versions[phaseInService+" 2"] != 2 || versions[warmPrefix+phaseStopped+" 1"] != 0 {
		t.Errorf("instances = %v, want both in service and the warm pool on version 2", versions)
	}
}

func TestRefresh_SurvivesRestart(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	f := newRefreshFixture(t, 4, WithDataDir(dir))
	f.start(preferences(75, 0))

	if err := f.storage.Close(); err != nil {
		t.Fatal(err)
	}

	f.storage = NewMemoryStorage(WithDataDir(dir))
	f.storage.now = func() time.Time { return f.clock }
	f.service = New(f.storage)
	f.service.SetDependencies(f.versions, nil, nil)

	f.assertProgress(refreshInProgress, 0, 3)
	f.finish(5)

	if got := f.versionsInService(); got["2"] != 4 {
		t.Errorf("versions = %v, want four of version 2", got)
	}
}

func TestRefresh_EndsWithTheGroup(t *testing.T) {
	t.Parallel()

	f := newRefreshFixture(t, 2)
	f.start(preferences(100, 100))

	if _, err := f.storage.DeleteGroup(t.Context(), testGroup, true); err != nil {
		t.Fatal(err)
	}

	if _, err := f.storage.InstanceRefreshes(t.Context(), testGroup); err == nil {
		t.Error("the refreshes of a deleted group are still listed")
	}
}

func TestReplacementBounds(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		desired, low, high, remove, add int
	}{
		{desired: 10, low: 90, remove: 1},
		{desired: 10, low: 90, high: 100, remove: 1},
		{desired: 10, low: 50, high: 150, remove: 5, add: 5},
		{desired: 5, low: 90, remove: 1},
		{desired: 5, low: 90, high: 100, add: 1},
		{desired: 5, low: 100, high: 110, add: 1},
		{desired: 1, low: 0, remove: 1},
		{desired: 0, low: 90, remove: 1},
	} {
		refresh := &instanceRefresh{InstanceRefresh: InstanceRefresh{Preferences: preferences(tc.low, tc.high)}}

		remove, add := replacementBounds(refresh, tc.desired)
		if remove != tc.remove || add != tc.add {
			t.Errorf("replacementBounds(%s) = %d, %d, want %d, %d",
				strconv.Itoa(tc.desired)+" "+strconv.Itoa(tc.low)+" "+strconv.Itoa(tc.high), remove, add, tc.remove, tc.add)
		}
	}
}
