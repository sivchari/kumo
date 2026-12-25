package autoscaling

import (
	"context"
	"errors"
	"maps"
	"slices"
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

func TestRefresh_SkipMatching(t *testing.T) {
	t.Parallel()

	f := newRefreshFixture(t, 2)

	skip := true
	p := preferences(50, 0)
	p.SkipMatching = &skip
	f.startTo("1", p)

	f.assertProgress(refreshSuccessful, percent, 0)
	f.assertStates("i-1 "+phaseInService, "i-2 "+phaseInService)
}

// A version nothing launches from fails the refresh after an hour, and rolls
// back if asked to.
func TestRefresh_LaunchFailure(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		rollback bool
		status   string
	}{
		"failed":      {status: refreshFailed},
		"rolled back": {rollback: true, status: refreshRollbackSuccessful},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			f := newRefreshFixture(t, 2)
			f.versions.failing = "2"

			p := preferences(50, 0)
			p.AutoRollback = &tc.rollback
			f.start(p)

			f.pass(refreshTimeout - time.Second)
			f.assertProgress(refreshInProgress, 0, 1)

			f.pass(time.Second)
			f.finish(3)

			got := f.latest()
			if got.Status != tc.status || (got.RollbackDetails != nil) != tc.rollback {
				t.Errorf("refresh = %s with rollback %+v, want %s", got.Status, got.RollbackDetails, tc.status)
			}

			// Without a rollback the launch that failed is still wanted.
			f.versions.failing = ""
			f.reconcile()

			if got := f.versionsInService()["1"]; got != 2 {
				t.Errorf("%d instances of version 1, want 2", got)
			}
		})
	}
}

// Replacements that never get ready fail the refresh after an hour.
func TestRefresh_Stalls(t *testing.T) {
	t.Parallel()

	for name, spoil := range map[string]func(f *refreshFixture){
		"unhealthy": func(f *refreshFixture) {
			id := f.instanceIn(phaseInService, "2")
			if err := f.storage.SetInstanceHealth(f.t.Context(), id, healthUnhealthy, false); err != nil {
				f.t.Fatal(err)
			}

			f.pass((testWarmup - 1) * time.Second)
		},
		"abandoned": func(f *refreshFixture) { f.pass(minHeartbeatTimeout * time.Second) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			f := newRefreshFixture(t, 2)
			if name == "abandoned" {
				f.putHook(transitionLaunching, resultAbandon)
			}

			f.start(preferences(50, 0))

			started := f.clock
			for f.latest().EndTime == nil && f.clock.Sub(started) < 2*refreshTimeout {
				spoil(f)
			}

			if got := f.latest(); got.Status != refreshFailed {
				t.Errorf("status = %s %q after %s, want %s", got.Status, got.StatusReason, f.clock.Sub(started), refreshFailed)
			}
		})
	}
}

// A rollback replaces what the refresh had deployed.
func TestRefresh_RollbackReplacesDeployed(t *testing.T) {
	t.Parallel()

	f := newRefreshFixture(t, 4)
	p := preferences(75, 0)
	rollback := true
	p.AutoRollback = &rollback
	f.start(p)

	f.versions.failing = "2"
	f.pass(testWarmup * time.Second)

	if got := f.versionsInService(); got["2"] != 1 {
		t.Fatalf("versions = %v, want one instance of version 2 deployed", got)
	}

	f.pass(refreshTimeout)
	f.finish(5)

	if got := f.latest().Status; got != refreshRollbackSuccessful {
		t.Errorf("status = %s, want %s", got, refreshRollbackSuccessful)
	}

	if got := f.versionsInService(); got["1"] != 4 {
		t.Errorf("versions = %v, want all back to version 1", got)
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

// Removing the protection within the hour lets the refresh finish.
func TestRefresh_ProtectionLifted(t *testing.T) {
	t.Parallel()

	f := newRefreshFixture(t, 2)
	protected := []string{f.view().Instances[0].InstanceID}
	f.protect(protected, true)

	p := preferences(50, 0)
	p.ScaleInProtectedInstances = choiceWait
	f.start(p)
	f.pass(testWarmup * time.Second)
	f.pass(refreshTimeout - time.Second)
	f.protect(protected, false)
	f.finish(3)

	if got := f.latest(); got.Status != refreshSuccessful || got.StatusReason != "" {
		t.Errorf("status = %s %q after lifting the protection, want %s", got.Status, got.StatusReason, refreshSuccessful)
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

// A refresh that only had a passing failure goes on, however long what follows
// takes.
func TestRefresh_PassingFailure(t *testing.T) {
	t.Parallel()

	const slow = 2 * 3600

	for name, spoil := range map[string]func(f *refreshFixture, p *RefreshPreferences){
		"a failed launch, then a hook": func(f *refreshFixture, p *RefreshPreferences) {
			f.holdLaunches()
			f.versions.failing = "2"
			f.start(p)
			f.versions.failing = ""
			f.reconcile()
		},
		"a failed launch, then a warmup": func(f *refreshFixture, p *RefreshPreferences) {
			warmup := slow
			p.InstanceWarmup = &warmup
			f.versions.failing = "2"
			f.start(p)
			f.versions.failing = ""
			f.reconcile()
		},
		"an unhealthy replacement": func(f *refreshFixture, p *RefreshPreferences) {
			warmup := slow
			p.InstanceWarmup = &warmup
			f.start(p)

			id := f.instanceIn(phaseInService, "2")
			if err := f.storage.SetInstanceHealth(f.t.Context(), id, healthUnhealthy, false); err != nil {
				f.t.Fatal(err)
			}

			f.reconcile()
		},
		"a failure of the warm pool": func(f *refreshFixture, p *RefreshPreferences) {
			warmup := slow
			p.InstanceWarmup = &warmup
			f.startWithFailingPool(p)
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			f := newRefreshFixture(t, 2)
			spoil(f, preferences(50, 0))
			f.pass(refreshTimeout + time.Minute)

			if got := f.latest(); got.Status != refreshInProgress {
				t.Errorf("status = %s %q, want %s: %v", got.Status, got.StatusReason, refreshInProgress, f.states())
			}
		})
	}
}

// Nobody asking about the group for hours does not make one failure count for
// them.
func TestRefresh_FailureThenNoRequest(t *testing.T) {
	t.Parallel()

	f := newRefreshFixture(t, 2)
	f.versions.failing = "2"
	f.start(preferences(100, 0))
	f.versions.failing = ""
	f.pass(2 * refreshTimeout)

	if got := f.latest(); got.Status != refreshInProgress {
		t.Errorf("status = %s %q, want %s", got.Status, got.StatusReason, refreshInProgress)
	}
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

// A hook that abandons every launch of the group does not keep a cancelled
// refresh from ending.
func TestRefresh_CancelWhileLaunchesKeepFailing(t *testing.T) {
	t.Parallel()

	f := newRefreshFixture(t, 2)
	f.putHook(transitionLaunching, resultAbandon)
	f.start(preferences(50, 0))

	if _, err := f.storage.CancelInstanceRefresh(t.Context(), testGroup, true); err != nil {
		t.Fatal(err)
	}

	f.reconcile()
	f.assertProgress(refreshCancelling, 0, 1)

	// The launch under way at the cancel is abandoned, and the group tries
	// again on its own.
	f.pass(minHeartbeatTimeout * time.Second)

	if got := f.latest(); got.Status != refreshCancelled {
		t.Errorf("status = %s, want %s: %v", got.Status, refreshCancelled, f.states())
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

// A cancelled refresh does not wait for what leaves the warm pool after the
// cancel, as a hook can abandon one after another.
func TestRefresh_CancelWhileWarmPoolLaunchesKeepFailing(t *testing.T) {
	t.Parallel()

	f := newRefreshFixture(t, 2)
	f.resize(6, 2)

	poolSize := 4
	if err := f.storage.PutWarmPool(t.Context(), &PutWarmPoolRequest{AutoScalingGroupName: testGroup, MinSize: &poolSize}); err != nil {
		t.Fatal(err)
	}

	f.reconcile()
	f.putHook(transitionLaunching, resultAbandon)
	f.start(preferences(50, 0))

	if _, err := f.storage.CancelInstanceRefresh(t.Context(), testGroup, true); err != nil {
		t.Fatal(err)
	}

	f.reconcile()

	// The launch under way at the cancel is abandoned, and the group starts
	// an instance of the warm pool in its place.
	f.pass(minHeartbeatTimeout * time.Second)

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

// A scale in gives up the replacements launched ahead that the healthy maximum
// no longer allows.
func TestRefresh_ScaleInReleasesAhead(t *testing.T) {
	t.Parallel()

	f := newRefreshFixture(t, 4)
	f.resize(8, 4)
	f.holdLaunches()
	f.start(preferences(100, 150))

	if got := len(f.pendingIDs()); got != 2 {
		t.Fatalf("%d replacements were launched ahead, want 2: %v", got, f.states())
	}

	f.resize(8, 2)

	// 150 percent of 2 is 3.
	if got := len(f.instanceIDs()); got != 3 || len(f.pendingIDs()) != 1 {
		t.Errorf("%d instances with %d pending, want 3 with 1: %v", got, len(f.pendingIDs()), f.states())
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

// A refresh that began with nothing to replace reports in its rollback what it
// had not updated then, not what the rollback has left.
func TestRefresh_RollbackOfNothing(t *testing.T) {
	t.Parallel()

	f := newRefreshFixture(t, 2)
	f.resize(2, 0)
	f.holdLaunches()

	rollback := true
	p := preferences(50, 0)
	p.AutoRollback, p.ScaleInProtectedInstances = &rollback, choiceWait

	_, err := f.storage.StartInstanceRefresh(t.Context(), &NewRefresh{Request: &StartInstanceRefreshRequest{
		AutoScalingGroupName: testGroup,
		Preferences:          p,
		DesiredConfiguration: &DesiredConfiguration{LaunchTemplate: specOf("2")},
	}})
	if err != nil {
		t.Fatal(err)
	}

	// The group scales out before anything finds the refresh done.
	f.resize(2, 2)
	ids := f.pendingIDs()
	f.abandon(ids[0])
	f.protect(f.pendingIDs()[1:], true)
	f.pass(refreshTimeout)
	f.abandon(ids[1])

	f.assertProgress(refreshRollbackInProgress, 0, 0)
}

// The hour does not run while a process of the refresh is suspended.
func TestRefresh_SuspensionStopsTheClock(t *testing.T) {
	t.Parallel()

	for _, process := range []string{processInstanceRefresh, processLaunch, processTerminate} {
		t.Run(process, func(t *testing.T) {
			t.Parallel()

			f := newRefreshFixture(t, 2)
			f.versions.failing = "2"
			f.start(preferences(50, 0))
			f.suspend(process, true)
			f.pass(2 * refreshTimeout)
			f.suspend(process, false)

			if got := f.latest(); got.Status != refreshInProgress {
				t.Errorf("status = %s %q after resuming %s, want %s", got.Status, got.StatusReason, process, refreshInProgress)
			}

			f.pass(refreshTimeout)

			if got := f.latest(); got.Status != refreshFailed {
				t.Errorf("status = %s an hour after resuming %s, want %s", got.Status, process, refreshFailed)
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

func TestCheckRollbackAllowed(t *testing.T) {
	t.Parallel()

	target := &DesiredConfiguration{LaunchTemplate: specOf("2")}

	for name, tc := range map[string]struct {
		target  *DesiredConfiguration
		version string
		image   string
		allowed bool
	}{
		"numbered version":         {target: target, version: "1", image: testImageID, allowed: true},
		"no desired configuration": {version: "1", image: testImageID},
		"latest version":           {target: target, version: versionLatest, image: testImageID},
		"default version":          {target: target, version: versionDefault, image: testImageID},
		"no version":               {target: target, image: testImageID},
		"image of a parameter":     {target: target, version: "1", image: parameterImagePrefix + "/ami"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			rollback := true
			refresh := &instanceRefresh{Target: tc.target}
			refresh.Preferences = &RefreshPreferences{AutoRollback: &rollback}

			err := checkRollbackAllowed(&Group{LaunchTemplate: specOf(tc.version)}, refresh, &Template{ImageID: tc.image})
			if (err == nil) != tc.allowed {
				t.Errorf("checkRollbackAllowed = %v, want allowed %t", err, tc.allowed)
			}
		})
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

	for name, wait := range map[string]bool{"waiting": true, "at once": false} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			f := newRefreshFixture(t, 3)
			f.putHook(transitionLaunching, resultContinue)
			f.start(preferences(100, 110))

			if _, err := f.storage.CancelInstanceRefresh(t.Context(), testGroup, wait); err != nil {
				t.Fatal(err)
			}

			f.reconcile()

			if got := f.latest().Status; got != refreshCancelled {
				t.Errorf("status = %s, want %s", got, refreshCancelled)
			}

			if got := f.versionsInService(); got["1"] != 3 || len(f.view().Instances) != 3 {
				t.Errorf("instances = %v, want the three of version 1", f.states())
			}
		})
	}
}

// A replacement launched ahead leaves once nothing is left for it to replace.
func TestRefresh_SurplusReplacement(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		low, high int
		spoil     func(f *refreshFixture)
		want      int
	}{
		"the rest protected": {
			low: 100, high: 110, want: 2,
			spoil: func(f *refreshFixture) { f.protect(f.instanceIDs()[:2], true) },
		},
		"scaled in to nothing": {
			low: 90, high: 100, want: 0,
			spoil: func(f *refreshFixture) { f.resize(0, 0) },
		},
		"replaced instance terminated with a decrement": {
			low: 100, high: 110, want: 0,
			spoil: func(f *refreshFixture) {
				f.resize(2, 2)

				for _, id := range f.instanceIDs()[:2] {
					if _, err := f.storage.TerminateInstance(f.t.Context(), id, true); err != nil {
						f.t.Fatal(err)
					}

					f.reconcile()
				}
			},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			f := newRefreshFixture(t, 2)
			f.start(preferences(tc.low, tc.high))

			if got := len(f.view().Instances); got != 3 {
				t.Fatalf("instances = %v, want a replacement launched ahead", f.states())
			}

			tc.spoil(f)

			if got := len(f.view().Instances); got != tc.want {
				t.Errorf("instances = %v, want %d", f.states(), tc.want)
			}

			f.resize(2, 0)

			if tc.want == 0 && f.latest().Status != refreshSuccessful {
				t.Errorf("status = %s with nothing to replace, want %s", f.latest().Status, refreshSuccessful)
			}
		})
	}
}

// A replacement launched ahead takes the place of an instance that leaves
// before the refresh takes it out.
func TestRefresh_ReplacedBeforeDue(t *testing.T) {
	t.Parallel()

	for name, lose := range map[string]func(f *refreshFixture, id string) error{
		"terminated": func(f *refreshFixture, id string) error {
			_, err := f.storage.TerminateInstance(f.t.Context(), id, false)

			return err
		},
		"unhealthy": func(f *refreshFixture, id string) error {
			return f.storage.SetInstanceHealth(f.t.Context(), id, healthUnhealthy, false)
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			f := newRefreshFixture(t, 1)
			f.putHook(transitionLaunching, resultContinue)
			f.start(preferences(100, 110))

			if err := lose(f, f.instanceIn(phaseInService, "1")); err != nil {
				t.Fatal(err)
			}

			f.reconcile()

			if got := f.states(); len(got) != 1 {
				t.Fatalf("instances = %v, want only the replacement", got)
			}

			f.complete(f.instanceIn(phasePendingWait, "2"))
			f.pass(testWarmup * time.Second)
			f.assertProgress(refreshSuccessful, percent, 0)
		})
	}
}

// Terminating first needs no room above the max size; the margin limits the
// replacements alone.
func TestRefresh_BatchBesideTerminatingHooks(t *testing.T) {
	t.Parallel()

	f := newRefreshFixture(t, 4)
	f.putHook(transitionTerminating, resultContinue)
	f.start(preferences(0, 0))

	states := map[string]int{}
	for _, instance := range f.view().Instances {
		states[instance.LifecycleState]++
	}

	if states[phaseTerminatingWait] != 4 || states[phaseInService] != 1 {
		t.Errorf("instances = %v, want all four leaving and one replacement", states)
	}
}

// Terminating hooks hold back the replacements a refresh owes, and nothing
// else.
func TestRefresh_RoomHoldsOnlyOwedReplacements(t *testing.T) {
	t.Parallel()

	// The refresh takes every instance out, and replaces as many as fit in the
	// margin above the max size.
	for name, tc := range map[string]struct {
		max, desired  int
		then          func(f *refreshFixture)
		before, after int
	}{
		"an unhealthy replacement": {
			max: 2, desired: 2, before: 1, after: 1,
			then: func(f *refreshFixture) {
				id := f.instanceIn(phaseInService, "2")
				if err := f.storage.SetInstanceHealth(f.t.Context(), id, healthUnhealthy, false); err != nil {
					f.t.Fatal(err)
				}

				f.reconcile()
			},
		},
		"a scale-out": {
			max: 10, desired: 8, before: 3, after: 5,
			then: func(f *refreshFixture) { f.resize(10, 10) },
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			f := newRefreshFixture(t, tc.desired)
			f.resize(tc.max, tc.desired)
			f.putHook(transitionTerminating, resultContinue)
			f.start(preferences(0, 0))

			staying := func() int {
				n := 0

				for _, instance := range f.view().Instances {
					if instance.LifecycleState != phaseTerminatingWait {
						n++
					}
				}

				return n
			}

			if got := staying(); got != tc.before {
				t.Fatalf("instances = %v, want %d staying", f.states(), tc.before)
			}

			tc.then(f)

			if got := staying(); got != tc.after {
				t.Errorf("instances = %v, want %d staying", f.states(), tc.after)
			}
		})
	}
}

// A replacement that serves is kept over one that does not.
func TestRefresh_ReleaseKeepsTheServingOne(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		cancel  bool
		desired int
		want    map[string]int
	}{
		"scaled in": {desired: 1, want: map[string]int{"1": 1, "2": 1}},
		"cancelled": {cancel: true, desired: 4, want: map[string]int{"1": 3, "2": 1}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			f := newRefreshFixture(t, 4)
			f.resize(6, 4)
			f.putHook(transitionLaunching, resultContinue)
			f.start(preferences(75, 125))

			ahead := f.storage.GroupRecords[testGroup].Instances
			f.complete(ahead[len(ahead)-1].ID)

			if tc.cancel {
				if _, err := f.storage.CancelInstanceRefresh(t.Context(), testGroup, true); err != nil {
					t.Fatal(err)
				}

				f.reconcile()
			}

			f.resize(6, tc.desired)

			if got := f.versionsInService(); !maps.Equal(got, tc.want) {
				t.Errorf("versions in service = %v, want %v: %v", got, tc.want, f.states())
			}
		})
	}
}

// With Terminate suspended during a cancel, the replacement that is not ready
// still leaves first once it is resumed.
func TestRefresh_CancelWithTerminateSuspended(t *testing.T) {
	t.Parallel()

	for name, wait := range map[string]bool{"wait": true, "no wait": false} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			f := newRefreshFixture(t, 3)
			f.putHook(transitionLaunching, resultContinue)
			f.start(preferences(100, 110))

			if err := f.storage.SetProcesses(t.Context(), testGroup, []string{processTerminate}, true); err != nil {
				t.Fatal(err)
			}

			if _, err := f.storage.CancelInstanceRefresh(t.Context(), testGroup, wait); err != nil {
				t.Fatal(err)
			}

			f.reconcile()

			if err := f.storage.SetProcesses(t.Context(), testGroup, []string{processTerminate}, false); err != nil {
				t.Fatal(err)
			}

			f.reconcile()

			if got := f.versionsInService()["1"]; got != 3 {
				t.Errorf("instances = %v, want the three in service to stay", f.states())
			}
		})
	}
}

// The percentages of the request have to agree with those of the maintenance
// policy they are merged with.
func TestRefresh_MergedPercentages(t *testing.T) {
	t.Parallel()

	f := newRefreshFixture(t, 2)
	low, high := 100, 200

	err := f.storage.UpdateGroup(t.Context(), testGroup, &GroupChange{Settings: &GroupSettings{
		InstanceMaintenancePolicy: &InstanceMaintenancePolicy{MinHealthyPercentage: &low, MaxHealthyPercentage: &high},
	}})
	if err != nil {
		t.Fatal(err)
	}

	none := 0

	_, err = f.storage.StartInstanceRefresh(t.Context(), &NewRefresh{Request: &StartInstanceRefreshRequest{
		AutoScalingGroupName: testGroup, Preferences: &RefreshPreferences{MinHealthyPercentage: &none},
	}})

	var apiErr *Error
	if !errors.As(err, &apiErr) || apiErr.Code != codeValidation {
		t.Errorf("StartInstanceRefresh = %v, want a validation error", err)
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

// What launches after a cancel, from the configuration of the group, is not
// counted as replaced.
func TestRefresh_CancelledLaunchesReplaceNothing(t *testing.T) {
	t.Parallel()

	f := newRefreshFixture(t, 2)
	f.putHook(transitionTerminating, resultContinue)

	p := preferences(0, 0)
	noWarmup := 0
	p.InstanceWarmup = &noWarmup
	f.start(p)

	if _, err := f.storage.CancelInstanceRefresh(t.Context(), testGroup, true); err != nil {
		t.Fatal(err)
	}

	f.pass(minHeartbeatTimeout * time.Second)
	f.assertProgress(refreshCancelled, 50, 1)

	if got := f.versionsInService(); got["1"] != 1 || got["2"] != 1 {
		t.Errorf("versions = %v, want one of each", got)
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

func TestRefresh_NothingToReplace(t *testing.T) {
	t.Parallel()

	f := newRefreshFixture(t, 2)
	f.protect(f.instanceIDs(), true)

	if err := f.storage.SetProcesses(t.Context(), testGroup, []string{processInstanceRefresh}, true); err != nil {
		t.Fatal(err)
	}

	f.start(preferences(50, 0))
	f.assertProgress(refreshPending, 0, 0)

	if err := f.storage.SetProcesses(t.Context(), testGroup, []string{processInstanceRefresh}, false); err != nil {
		t.Fatal(err)
	}

	f.reconcile()
	f.assertProgress(refreshSuccessful, percent, 0)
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

// Progress reached is kept even if nothing asked for it before the group grew.
func TestRefresh_ProgressSurvivesScaleOut(t *testing.T) {
	t.Parallel()

	f := newRefreshFixture(t, 4)
	f.start(preferences(75, 0))
	f.pass(testWarmup * time.Second)
	f.pass(testWarmup * time.Second)
	f.resize(6, 6)

	if got := f.latest().PercentageComplete; got != 50 {
		t.Errorf("PercentageComplete = %d, want the 50 reached: %v", got, f.states())
	}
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
