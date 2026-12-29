package autoscaling

import (
	"context"
	"maps"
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

	_, err := f.storage.StartInstanceRefresh(f.t.Context(), &NewRefresh{Request: &StartInstanceRefreshRequest{
		AutoScalingGroupName: testGroup,
		Preferences:          p,
		DesiredConfiguration: &DesiredConfiguration{LaunchTemplate: specOf("2")},
	}})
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

func (f *refreshFixture) suspend(process string, suspended bool) {
	f.t.Helper()

	if err := f.storage.SetProcesses(f.t.Context(), testGroup, []string{process}, suspended); err != nil {
		f.t.Fatal(err)
	}

	f.reconcile()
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
		"wait":    {choice: choiceWait, status: refreshFailed, reason: waitingProtected, old: 1},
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
			f.pass(refreshTimeout)

			if got := f.latest(); got.Status != tc.status || got.StatusReason != tc.reason {
				t.Errorf("status = %s %q, want %s %q", got.Status, got.StatusReason, tc.status, tc.reason)
			}

			if got := f.versionsInService()["1"]; got != tc.old {
				t.Errorf("%d instances of version 1 stay, want %d", got, tc.old)
			}
		})
	}
}

func TestRefresh_UnhealthyNotReplaced(t *testing.T) {
	t.Parallel()

	f := newRefreshFixture(t, 2)
	f.start(preferences(50, 0))
	f.suspend(processReplaceUnhealthy, true)

	id := f.instanceIn(phaseInService, "2")
	if err := f.storage.SetInstanceHealth(t.Context(), id, healthUnhealthy, false); err != nil {
		t.Fatal(err)
	}

	f.pass(2 * refreshTimeout)

	if got := f.latest(); got.Status != refreshInProgress || got.StatusReason != waitingUnhealthy {
		t.Errorf("refresh = %s %q, want %s %q", got.Status, got.StatusReason, refreshInProgress, waitingUnhealthy)
	}

	f.suspend(processReplaceUnhealthy, false)
	f.finish(3)
	f.assertProgress(refreshSuccessful, percent, 0)
}

// A refresh with AutoRollback whose replacements cannot launch goes back to the
// version it started from, or fails if that cannot be launched either.
func TestRefresh_Rollback(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		// failing is what nothing can be launched from once the rollback started.
		failing, status string
		inService       map[string]int
	}{
		"succeeds": {status: refreshRollbackSuccessful, inService: map[string]int{"1": 2}},
		// The rollback launches one of version 1 at once, before that fails too.
		"fails": {failing: "1", status: refreshRollbackFailed, inService: map[string]int{"1": 1}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			f := newRefreshFixture(t, 2)
			rollback := true
			p := preferences(50, 0)
			p.AutoRollback = &rollback
			f.start(p)

			f.versions.failing = "2"
			f.pass(testWarmup * time.Second)
			f.pass(refreshTimeout)

			if got := f.latest().Status; got != refreshRollbackInProgress {
				t.Fatalf("status = %s, want %s", got, refreshRollbackInProgress)
			}

			f.versions.failing = tc.failing
			f.pass(testWarmup * time.Second)
			f.pass(refreshTimeout)
			f.pass(refreshTimeout)

			if got := f.latest(); got.Status != tc.status || got.EndTime == nil {
				t.Errorf("status = %s %q, want %s: %v", got.Status, got.StatusReason, tc.status, f.states())
			}

			if got := f.versionsInService(); !maps.Equal(got, tc.inService) {
				t.Errorf("versions in service = %v, want %v: %v", got, tc.inService, f.states())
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

// Cancelling while a replacement launched ahead is not ready gives that one up,
// not an instance in service.
func TestRefresh_CancelKeepsCapacity(t *testing.T) {
	t.Parallel()

	f := newRefreshFixture(t, 3)
	f.putHook(transitionLaunching, resultContinue)
	f.start(preferences(100, 110))

	if _, err := f.storage.CancelInstanceRefresh(t.Context(), testGroup, true); err != nil {
		t.Fatal(err)
	}

	f.reconcile()

	if got := f.latest().Status; got != refreshCancelled {
		t.Errorf("status = %s, want %s", got, refreshCancelled)
	}

	if got := f.versionsInService(); got["1"] != 3 || len(f.view().Instances) != 3 {
		t.Errorf("instances = %v, want the three of version 1", f.states())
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
