package autoscaling

import (
	"context"
	"maps"
	"slices"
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
	f.startTo("2", p)
}

// startTo refreshes the group to the version.
func (f *refreshFixture) startTo(version string, p *RefreshPreferences) {
	f.t.Helper()

	in := &NewRefresh{Request: &StartInstanceRefreshRequest{
		AutoScalingGroupName: testGroup,
		Preferences:          p,
		DesiredConfiguration: &DesiredConfiguration{LaunchTemplate: specOf(version)},
	}}
	if p.SkipMatching != nil && *p.SkipMatching {
		in.Template = &Template{ID: testTemplateID, Version: version, InstanceType: testType}
	}

	if _, err := f.storage.StartInstanceRefresh(f.t.Context(), in); err != nil {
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

// Instances a terminating hook holds count toward the max size margin when
// replacements launch first.
func TestRefresh_TerminatingHooks(t *testing.T) {
	t.Parallel()

	f := newRefreshFixture(t, 4)
	f.putHook(transitionTerminating, resultContinue)
	f.start(preferences(100, 110))

	for range 20 {
		if total := len(f.view().Instances); total > 5 {
			t.Fatalf("the group holds %d instances, more than its max size and margin", total)
		}

		f.pass(minHeartbeatTimeout * time.Second)
	}

	f.assertProgress(refreshSuccessful, percent, 0)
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

// The hour for protected instances starts once only they are left.
func TestRefresh_ProtectedWhileReplacementSlow(t *testing.T) {
	t.Parallel()

	f := newRefreshFixture(t, 2)
	f.holdLaunches()
	f.protect(f.instanceIDs()[:1], true)

	p := preferences(50, 0)
	p.ScaleInProtectedInstances = choiceWait
	f.start(p)
	replacement := f.instanceIn(phasePendingWait, "2")

	f.pass(refreshTimeout)
	f.assertProgress(refreshInProgress, 0, 1)

	f.complete(replacement)
	f.pass(testWarmup * time.Second)
	f.pass(refreshTimeout - time.Second)
	f.assertProgress(refreshInProgress, 50, 1)

	f.pass(time.Second)
	f.assertProgress(refreshFailed, 50, 1)
}

// Failures do not time a refresh out while a replacement launched before the
// failed one is still on its way.
func TestRefresh_FailureBesideWaitingReplacement(t *testing.T) {
	t.Parallel()

	f := newRefreshFixture(t, 2)
	f.holdLaunches()
	f.start(preferences(0, 0))

	waiting := f.instanceIn(phasePendingWait, "2")
	other := func() string {
		for _, instance := range f.view().Instances {
			if instance.LifecycleState == phasePendingWait && instance.InstanceID != waiting {
				return instance.InstanceID
			}
		}

		t.Fatalf("no second replacement is waiting: %v", f.states())

		return ""
	}

	// All of this takes less than the heartbeat of the one that waits.
	for _, wait := range []time.Duration{refreshTimeout, refreshTimeout / 2, 0} {
		f.abandon(other())
		f.assertProgress(refreshInProgress, 0, 0)
		f.pass(wait)
	}

	f.abandon(waiting)

	if got := f.latest(); got.Status != refreshFailed {
		t.Errorf("status = %s after the oldest replacement was abandoned, want %s", got.Status, refreshFailed)
	}
}

// Cancelling again does not make the refresh wait for what the group launched
// since the first time.
func TestRefresh_CancelTwice(t *testing.T) {
	t.Parallel()

	f := newRefreshFixture(t, 4)
	f.holdLaunches()
	f.start(preferences(50, 0))

	cancel := func() {
		t.Helper()

		if _, err := f.storage.CancelInstanceRefresh(t.Context(), testGroup, true); err != nil {
			t.Fatal(err)
		}
	}

	inFlight := f.pendingIDs()
	if len(inFlight) != 2 {
		t.Fatalf("%d replacements are pending, want 2: %v", len(inFlight), f.states())
	}

	cancel()
	f.abandon(inFlight[0])
	cancel()
	f.abandon(inFlight[1])

	if got := f.latest(); got.Status != refreshCancelled {
		t.Errorf("status = %s, want %s: %v", got.Status, refreshCancelled, f.states())
	}
}

// A cancelled refresh does not wait for the termination of an instance that was
// not launching or leaving at the cancel, or has finished launching since.
func TestRefresh_CancelDoesNotWaitForLaterTerminations(t *testing.T) {
	t.Parallel()

	for name, pick := range map[string]func(f *refreshFixture, launched string) string{
		"in service at the cancel": func(f *refreshFixture, _ string) string { return f.instanceIn(phaseInService, "1") },
		"launching at the cancel":  func(_ *refreshFixture, launched string) string { return launched },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			f := newRefreshFixture(t, 4)
			f.holdLaunches()
			f.start(preferences(50, 0))

			inFlight := f.pendingIDs()
			if len(inFlight) != 2 {
				t.Fatalf("%d replacements are pending, want 2: %v", len(inFlight), f.states())
			}

			if _, err := f.storage.CancelInstanceRefresh(t.Context(), testGroup, true); err != nil {
				t.Fatal(err)
			}

			f.complete(inFlight[0])

			timeout := maxHeartbeatTimeout

			err := f.storage.PutLifecycleHook(t.Context(), testGroup, &LifecycleHookSpecification{
				LifecycleHookName: "drain", LifecycleTransition: transitionTerminating, HeartbeatTimeout: &timeout,
			})
			if err != nil {
				t.Fatal(err)
			}

			victim := pick(f, inFlight[0])
			if _, err := f.storage.TerminateInstance(t.Context(), victim, false); err != nil {
				t.Fatal(err)
			}

			f.reconcile()
			f.complete(inFlight[1])

			if got := f.latest(); got.Status != refreshCancelled || !slices.Contains(f.states(), victim+" "+phaseTerminatingWait) {
				t.Errorf("status = %s, want %s while %s is terminating: %v", got.Status, refreshCancelled, victim, f.states())
			}
		})
	}
}

// The hour does not run while a process is suspended, even if nothing asks
// about the group until it is resumed.
func TestRefresh_SuspensionWithoutRequests(t *testing.T) {
	t.Parallel()

	for _, process := range []string{processInstanceRefresh, processLaunch, processTerminate} {
		t.Run(process+"/protected", func(t *testing.T) {
			t.Parallel()

			f := newRefreshFixture(t, 2)
			f.protect(f.instanceIDs()[:1], true)

			p := preferences(50, 0)
			p.ScaleInProtectedInstances = choiceWait
			f.start(p)
			f.pass(testWarmup * time.Second)
			f.suspendUnseen(process, 2*refreshTimeout)
			f.assertProgress(refreshInProgress, 50, 1)
		})

		t.Run(process+"/failure", func(t *testing.T) {
			t.Parallel()

			f := newRefreshFixture(t, 2)
			f.holdLaunches()
			f.versions.failing = "2"
			f.start(preferences(50, 0))
			f.versions.failing = ""
			f.suspendUnseen(process, 2*refreshTimeout)
			f.abandon(f.pendingIDs()[0])

			if got := f.latest(); got.Status != refreshInProgress {
				t.Errorf("status = %s %q at the first failure after resuming, want %s", got.Status, got.StatusReason, refreshInProgress)
			}
		})
	}
}

// A retry that fails to launch right after the oldest replacement failed does
// not undo that the hour is up.
func TestRefresh_VerdictStands(t *testing.T) {
	t.Parallel()

	f := newRefreshFixture(t, 4)
	f.holdLaunches()
	f.start(preferences(50, 0))
	f.abandon(f.pendingIDs()[0])
	f.pass(refreshTimeout)

	f.versions.failing = "2"
	f.abandon(f.pendingIDs()[0])

	if got := f.latest(); got.Status != refreshFailed {
		t.Errorf("status = %s %q, want %s", got.Status, got.StatusReason, refreshFailed)
	}
}

// A replacement that got ready since a failure restarts the hour.
func TestRefresh_ProgressRestartsTheHour(t *testing.T) {
	t.Parallel()

	f := newRefreshFixture(t, 3)
	f.holdLaunches()
	f.start(preferences(100, 110))
	f.abandon(f.pendingIDs()[0])
	f.complete(f.pendingIDs()[0])
	f.pass(testWarmup * time.Second)
	f.pass(refreshTimeout)
	f.abandon(f.pendingIDs()[0])

	if got := f.latest(); got.Status != refreshInProgress {
		t.Errorf("status = %s %q, want %s", got.Status, got.StatusReason, refreshInProgress)
	}
}

// Instances still protected after another lost its protection get a new hour.
func TestRefresh_ProtectionLiftedForOne(t *testing.T) {
	t.Parallel()

	f := newRefreshFixture(t, 3)
	ids := f.instanceIDs()
	f.protect(ids[:2], true)

	// Without a warmup, nothing is on its way once an instance is replaced.
	p := preferences(50, 0)
	warmup := 0
	p.InstanceWarmup, p.ScaleInProtectedInstances = &warmup, choiceWait
	f.start(p)
	f.pass(refreshTimeout / 2)
	f.protect(ids[:1], false)
	f.reconcile()
	f.pass(refreshTimeout/2 + time.Minute)

	if got := f.latest(); got.Status != refreshInProgress {
		t.Errorf("status = %s %q, want %s", got.Status, got.StatusReason, refreshInProgress)
	}
}

// What fails in the warm pool, or is not a replacement of the refresh, is not
// its failure.
func TestRefresh_FailuresNotCounted(t *testing.T) {
	t.Parallel()

	for name, fail := range map[string]func(f *refreshFixture){
		"a launch into the warm pool": func(f *refreshFixture) {
			warmup := 2 * 3600
			p := preferences(50, 0)
			p.InstanceWarmup = &warmup
			f.startWithFailingPool(p)
		},
		"an instance of the old configuration": func(f *refreshFixture) {
			f.holdLaunches()
			f.start(preferences(50, 0))

			err := f.storage.SetInstanceHealth(f.t.Context(), f.instanceIn(phaseInService, "1"), healthUnhealthy, false)
			if err != nil {
				f.t.Fatal(err)
			}

			f.reconcile()
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			f := newRefreshFixture(t, 2)
			fail(f)

			if got := f.latest(); got.Status != refreshInProgress || got.StatusReason != "" {
				t.Errorf("refresh = %s %q, want %s without a reason", got.Status, got.StatusReason, refreshInProgress)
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

// A rollback's percentage starts where the rollout was and only goes down, and
// InstancesToUpdate stays at what the rollout had not updated.
func TestRefresh_RollbackNumbers(t *testing.T) {
	t.Parallel()

	f := newRefreshFixture(t, 4)
	rollback, warmup := true, 2*3600
	p := preferences(50, 0)
	p.InstanceWarmup, p.AutoRollback = &warmup, &rollback
	p.ScaleInProtectedInstances = choiceWait
	f.versions.failing = "2"
	f.start(p)
	f.versions.failing = ""
	f.pass(refreshTimeout)

	// Both of the first batch are deployed and neither has warmed up, so the
	// rollout is at 0% when the older one fails, an hour after the launches did.
	// The newer one is protected, which keeps the rollback from replacing it yet.
	id := f.instanceIn(phaseInService, "2")
	protected := []string{}

	for _, instance := range f.view().Instances {
		if instance.InstanceID != id && instance.LaunchTemplate.Version == "2" {
			protected = append(protected, instance.InstanceID)
		}
	}

	f.protect(protected, true)

	if err := f.storage.SetInstanceHealth(t.Context(), id, healthUnhealthy, false); err != nil {
		t.Fatal(err)
	}

	f.reconcile()

	got := f.latest()
	if got.RollbackDetails == nil {
		t.Fatalf("status = %s %q, want a rollback", got.Status, got.StatusReason)
	}

	if started := got.RollbackDetails.PercentageCompleteOnRollback; got.PercentageComplete > started {
		t.Errorf("PercentageComplete = %d in a rollback that started at %d", got.PercentageComplete, started)
	}

	left := got.RollbackDetails.InstancesToUpdateOnRollback

	f.protect(protected, false)

	for range 3 {
		f.pass(time.Duration(warmup) * time.Second)
	}

	if got := f.latest(); got.Status != refreshRollbackSuccessful || got.PercentageComplete != 0 || got.InstancesToUpdate != left {
		t.Errorf("refresh = %s %d%% with %d to update, want %s 0%% with %d", got.Status, got.PercentageComplete, got.InstancesToUpdate, refreshRollbackSuccessful, left)
	}
}

// A rollback gives up the replacements launched ahead for the rollout.
func TestRefresh_RollbackReleasesAhead(t *testing.T) {
	t.Parallel()

	f := newRefreshFixture(t, 4)
	f.resize(8, 4)
	f.holdLaunches()

	rollback, warmup := true, 2*3600
	p := preferences(100, 150)
	p.InstanceWarmup, p.AutoRollback = &warmup, &rollback
	f.start(p)

	// The first two replacements take the place of two instances.
	for _, id := range f.pendingIDs() {
		f.complete(id)
	}

	f.pass(time.Duration(warmup) * time.Second)

	// One of the next two fails, and an hour later the other, while the retry
	// of the first warms up ahead of the instance it is to replace.
	next := f.pendingIDs()
	f.abandon(next[0])
	f.pass(refreshTimeout)

	warming := f.pendingIDs()[1]
	f.complete(warming)
	f.abandon(next[1])

	if f.latest().RollbackDetails == nil {
		t.Fatalf("status = %s, want a rollback: %v", f.latest().Status, f.states())
	}

	for _, instance := range f.view().Instances {
		if instance.InstanceID == warming && instance.LifecycleState == phaseInService {
			t.Errorf("the replacement launched ahead %s is still in service: %v", warming, f.states())
		}
	}
}

func TestRefresh_RollbackFailed(t *testing.T) {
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

	f.versions.failing = "1"
	f.pass(testWarmup * time.Second)
	f.pass(refreshTimeout)
	f.pass(refreshTimeout)

	if got := f.latest(); got.Status != refreshRollbackFailed || got.EndTime == nil {
		t.Errorf("status = %s %q, want %s: %v", got.Status, got.StatusReason, refreshRollbackFailed, f.states())
	}
}

// The instances skip matching keeps count toward the distribution of the
// purchase options.
func TestNextIsSpot_CountsKeptInstances(t *testing.T) {
	t.Parallel()

	base, above := 0, 50
	r := &groupRecord{
		Group: Group{MixedInstancesPolicy: &MixedInstancesPolicy{
			InstancesDistribution: &InstancesDistribution{OnDemandBaseCapacity: &base, OnDemandPercentageAboveBaseCapacity: &above},
		}},
		Generation: 1,
		Instances:  []*instance{{ID: "i-kept", Kept: true}, {ID: "i-kept-too", Kept: true}, {ID: "i-spot", Spot: true}},
		Refreshes: []*instanceRefresh{{
			InstanceRefresh: InstanceRefresh{Status: refreshInProgress, Preferences: &RefreshPreferences{}},
			Generation:      1,
		}},
	}

	if !nextIsSpot(r) {
		t.Error("nextIsSpot = false beside two On-Demand instances that stay, want true")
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

// protect sets the scale-in protection of the instances.
func (f *refreshFixture) protect(ids []string, protected bool) {
	f.t.Helper()

	if err := f.storage.SetInstanceProtection(f.t.Context(), testGroup, ids, protected); err != nil {
		f.t.Fatal(err)
	}

	f.reconcile()
}

func (f *refreshFixture) instanceIDs() []string {
	instances := f.view().Instances

	ids := make([]string, len(instances))
	for i := range instances {
		ids[i] = instances[i].InstanceID
	}

	return ids
}

// holdLaunches makes replacements wait on a lifecycle hook with the longest
// heartbeat timeout.
func (f *refreshFixture) holdLaunches() {
	f.t.Helper()

	timeout := maxHeartbeatTimeout

	err := f.storage.PutLifecycleHook(f.t.Context(), testGroup, &LifecycleHookSpecification{
		LifecycleHookName: testHook, LifecycleTransition: transitionLaunching, HeartbeatTimeout: &timeout,
	})
	if err != nil {
		f.t.Fatal(err)
	}
}

// startWithFailingPool starts a refresh and then gives the group a warm pool
// whose instances fail to launch, for as long as refreshTimeout.
func (f *refreshFixture) startWithFailingPool(p *RefreshPreferences) {
	f.t.Helper()

	poolSize := 1

	f.resize(3, 2)
	f.start(p)
	f.versions.failing = "2"

	err := f.storage.PutWarmPool(f.t.Context(), &PutWarmPoolRequest{AutoScalingGroupName: testGroup, MinSize: &poolSize})
	if err != nil {
		f.t.Fatal(err)
	}

	f.reconcile()
	f.pass(refreshTimeout)
	f.reconcile()
}

// pendingIDs returns the instances that wait on a hook to enter service, the
// oldest first.
func (f *refreshFixture) pendingIDs() []string {
	ids := []string{}

	for _, instance := range f.view().Instances {
		if instance.LifecycleState == phasePendingWait {
			ids = append(ids, instance.InstanceID)
		}
	}

	return ids
}

func (f *refreshFixture) abandon(id string) {
	f.t.Helper()

	err := f.storage.CompleteLifecycleAction(f.t.Context(), &LifecycleActionRequest{
		AutoScalingGroupName: testGroup, LifecycleHookName: testHook, InstanceID: id, LifecycleActionResult: resultAbandon,
	})
	if err != nil {
		f.t.Fatal(err)
	}

	f.reconcile()
}

func (f *refreshFixture) suspend(process string, suspended bool) {
	f.t.Helper()

	if err := f.storage.SetProcesses(f.t.Context(), testGroup, []string{process}, suspended); err != nil {
		f.t.Fatal(err)
	}

	f.reconcile()
}

// suspendUnseen suspends the process for d through the API, with nothing asking
// about the group until it is resumed.
func (f *refreshFixture) suspendUnseen(process string, d time.Duration) {
	f.t.Helper()

	req := &ScalingProcessesRequest{AutoScalingGroupName: testGroup, ScalingProcesses: []string{process}}
	if _, err := f.service.suspendProcesses(f.t.Context(), req); err != nil {
		f.t.Fatal(err)
	}

	f.clock = f.clock.Add(d)

	if _, err := f.service.resumeProcesses(f.t.Context(), req); err != nil {
		f.t.Fatal(err)
	}
}

// resize sets the max size and desired capacity of the group, whose min size
// stays 0.
func (f *refreshFixture) resize(highest, desired int) {
	f.t.Helper()

	err := f.storage.UpdateGroup(f.t.Context(), testGroup, &GroupChange{
		Settings: &GroupSettings{MaxSize: &highest, DesiredCapacity: &desired},
	})
	if err != nil {
		f.t.Fatal(err)
	}

	f.reconcile()
}

func (f *refreshFixture) complete(id string) {
	f.t.Helper()

	err := f.storage.CompleteLifecycleAction(f.t.Context(), &LifecycleActionRequest{
		AutoScalingGroupName: testGroup, LifecycleHookName: testHook, InstanceID: id, LifecycleActionResult: resultContinue,
	})
	if err != nil {
		f.t.Fatal(err)
	}

	f.reconcile()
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

// Terminating hooks hold back the replacements a refresh owes, and nothing
// else.
func TestRefresh_RoomHoldsOnlyOwedReplacements(t *testing.T) {
	t.Parallel()

	f := newRefreshFixture(t, 8)
	f.resize(10, 8)
	f.putHook(transitionTerminating, resultContinue)
	f.start(preferences(0, 0))

	// The refresh takes every instance out, and replaces as many as fit in the
	// margin above the max size.
	staying := func() int {
		n := 0

		for _, instance := range f.view().Instances {
			if instance.LifecycleState != phaseTerminatingWait {
				n++
			}
		}

		return n
	}

	if got := staying(); got != 3 {
		t.Fatalf("instances = %v, want 3 staying", f.states())
	}

	f.resize(10, 10)

	if got := staying(); got != 5 {
		t.Errorf("instances = %v after a scale-out, want 5 staying", f.states())
	}
}

// A replacement that serves is kept over one that does not.
func TestRefresh_ReleaseKeepsTheServingOne(t *testing.T) {
	t.Parallel()

	f := newRefreshFixture(t, 4)
	f.resize(6, 4)
	f.putHook(transitionLaunching, resultContinue)
	f.start(preferences(75, 125))

	ahead := f.storage.GroupRecords[testGroup].Instances
	f.complete(ahead[len(ahead)-1].ID)

	f.resize(6, 1)

	want := map[string]int{"1": 1, "2": 1}
	if got := f.versionsInService(); !maps.Equal(got, want) {
		t.Errorf("versions in service = %v, want %v: %v", got, want, f.states())
	}
}

// What launches after a cancelled rollback is not one of the instances the
// rollback had yet to roll back.
func TestRefresh_CancelledRollback(t *testing.T) {
	t.Parallel()

	f := newRefreshFixture(t, 4)
	p := preferences(75, 0)
	rollback := true
	p.AutoRollback = &rollback
	f.start(p)

	f.versions.failing = "2"
	f.pass(testWarmup * time.Second)
	f.pass(refreshTimeout)

	if got := f.latest().Status; got != refreshRollbackInProgress {
		t.Fatalf("status = %s, want %s", got, refreshRollbackInProgress)
	}

	f.putHook(transitionTerminating, resultContinue)
	deployed := f.instanceIn(phaseInService, "2")

	if _, err := f.storage.CancelInstanceRefresh(t.Context(), testGroup, true); err != nil {
		t.Fatal(err)
	}

	if _, err := f.storage.TerminateInstance(t.Context(), deployed, false); err != nil {
		t.Fatal(err)
	}

	f.reconcile()
	f.pass(minHeartbeatTimeout * time.Second)

	got := f.latest()
	if got.Status != refreshCancelled || got.PercentageComplete != 0 {
		t.Errorf("refresh = %s %d%%, want %s with nothing left to roll back", got.Status, got.PercentageComplete, refreshCancelled)
	}
}

// A launch of the warm pool does not keep a cancelled refresh waiting.
func TestRefresh_CancelBesideWarmPoolLaunch(t *testing.T) {
	t.Parallel()

	f := newRefreshFixture(t, 2)
	one := 1

	f.putHook(transitionLaunching, resultContinue)

	if err := f.storage.PutWarmPool(t.Context(), &PutWarmPoolRequest{AutoScalingGroupName: testGroup, MaxGroupPreparedCapacity: &one, MinSize: &one}); err != nil {
		t.Fatal(err)
	}

	f.reconcile()

	if err := f.storage.SetProcesses(t.Context(), testGroup, []string{processInstanceRefresh}, true); err != nil {
		t.Fatal(err)
	}

	f.start(preferences(50, 0))

	if _, err := f.storage.CancelInstanceRefresh(t.Context(), testGroup, true); err != nil {
		t.Fatal(err)
	}

	f.reconcile()

	if got := f.latest().Status; got != refreshCancelled {
		t.Errorf("status = %s with %v, want %s", got, f.states(), refreshCancelled)
	}
}

// An instance a scale-out launched is not a replacement.
func TestRefresh_ScaleOutIsNoProgress(t *testing.T) {
	t.Parallel()

	f := newRefreshFixture(t, 2)
	timeout := maxHeartbeatTimeout

	err := f.storage.PutLifecycleHook(t.Context(), testGroup, &LifecycleHookSpecification{
		LifecycleHookName: testHook, LifecycleTransition: transitionLaunching, HeartbeatTimeout: &timeout,
	})
	if err != nil {
		t.Fatal(err)
	}

	f.start(preferences(50, 0))
	replacement := f.instanceIn(phasePendingWait, "2")

	f.resize(3, 3)

	for _, instance := range f.view().Instances {
		if instance.LifecycleState == phasePendingWait && instance.InstanceID != replacement {
			f.complete(instance.InstanceID)
		}
	}

	f.pass(testWarmup * time.Second)
	f.assertProgress(refreshInProgress, 0, 1)

	f.complete(replacement)
	f.pass(testWarmup * time.Second)
	f.assertProgress(refreshInProgress, 50, 0)

	// Neither a scale-out nor an attach takes back what was reached.
	f.resize(5, 4)
	f.assertProgress(refreshInProgress, 50, 0)

	attached := &ComputeInstance{ID: "i-attached", State: ec2Running, AvailabilityZone: testZoneA}
	if err := f.storage.AttachInstances(t.Context(), testGroup, []*ComputeInstance{attached}); err != nil {
		t.Fatal(err)
	}

	f.assertProgress(refreshInProgress, 50, 1)
}

func TestRefresh_ForgottenAfterSixWeeks(t *testing.T) {
	t.Parallel()

	f := newRefreshFixture(t, 1)
	f.start(preferences(0, 0))
	f.finish(2)
	started := f.latest().StartTime

	for age, want := range []int{1, 0} {
		f.clock = started.Add(refreshHistory + time.Duration(age)*time.Second)

		refreshes, err := f.storage.InstanceRefreshes(t.Context(), testGroup)
		if err != nil {
			t.Fatal(err)
		}

		if len(refreshes) != want {
			t.Errorf("%d refreshes listed %d s after six weeks, want %d", len(refreshes), age, want)
		}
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
