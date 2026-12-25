package autoscaling

import (
	"testing"
	"time"
)

const testHook = "hook"

// mixedFixture returns a fixture whose group of size instances, which is also
// its max size, can launch from a launch template.
func mixedFixture(t *testing.T, size int, zones ...string) *fixture {
	t.Helper()

	f := newFixture(t, 1)
	f.service.SetDependencies(templateCompute{f.compute}, nil, nil)

	err := f.storage.UpdateGroup(t.Context(), testGroup, &GroupChange{
		Settings: &GroupSettings{MaxSize: &size, DesiredCapacity: &size, AvailabilityZones: zones},
		Network:  Network{Zones: []string{testZoneA, testZoneB}},
	})
	if err != nil {
		t.Fatal(err)
	}

	f.reconcile()

	return f
}

// present returns how many instances the group holds, leaving ones included,
// and the IDs of those waiting for a terminating hook.
func (f *fixture) present() (total int, waiting []string) {
	view := f.view()

	for _, instance := range view.Instances {
		if instance.LifecycleState == phaseTerminatingWait {
			waiting = append(waiting, instance.InstanceID)
		}
	}

	return len(view.Instances), waiting
}

func (f *fixture) complete(ids []string) {
	f.t.Helper()

	for _, id := range ids {
		err := f.storage.CompleteLifecycleAction(f.t.Context(), &LifecycleActionRequest{
			AutoScalingGroupName: testGroup, LifecycleHookName: testHook, InstanceID: id, LifecycleActionResult: resultContinue,
		})
		if err != nil {
			f.t.Fatal(err)
		}
	}
}

// finishHooks lets the terminating hooks end, with finish, until none waits,
// and checks that the group never holds more than limit instances.
func (f *fixture) finishHooks(limit int, finish func(waiting []string)) {
	f.t.Helper()

	// Each round ends at least one replacement, so the group size bounds them.
	for range 2 * limit {
		total, waiting := f.present()
		if total > limit {
			f.t.Fatalf("the group holds %d instances, more than %d", total, limit)
		}

		if len(waiting) == 0 {
			return
		}

		finish(waiting)
		f.reconcile()
	}

	f.t.Fatal("the replacements did not finish")
}

// A rebalance may exceed the max size by 10 percent or one instance, and the
// instances a terminating hook holds count toward it.
func TestReconcile_ReplacementStaysWithinMargin(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		size, peak int
		zones      []string
		change     func(*fixture)
		onDemand   int
		spot       int
	}{
		"distribution, one instance": {
			size: 6, peak: 7, zones: []string{testZoneA, testZoneB},
			change: func(f *fixture) { f.distribute(0, 0) }, spot: 6,
		},
		"distribution, ten percent": {
			size: 20, peak: 22, zones: []string{testZoneA, testZoneB},
			change: func(f *fixture) { f.distribute(0, 0) }, spot: 20,
		},
		"zones": {
			size: 6, peak: 7, zones: []string{testZoneA},
			change: func(f *fixture) { f.distribute(0, 100, testZoneA, testZoneB) }, onDemand: 6,
		},
	} {
		for way, finish := range map[string]func(*fixture, []string){
			"completed": (*fixture).complete,
			"timed out": func(f *fixture, _ []string) { f.clock = f.clock.Add(minHeartbeatTimeout * time.Second) },
		} {
			t.Run(name+", "+way, func(t *testing.T) {
				t.Parallel()

				f := mixedFixture(t, tc.size, tc.zones...)
				f.putHook(transitionTerminating, resultContinue)
				tc.change(f)

				if total, _ := f.present(); total != tc.peak {
					t.Errorf("the group holds %d instances while the hooks wait, want %d", total, tc.peak)
				}

				f.finishHooks(tc.peak, func(waiting []string) { finish(f, waiting) })

				onDemand, spot, zoneA, zoneB := f.mix()
				if onDemand != tc.onDemand || spot != tc.spot || zoneA != zoneB {
					t.Errorf("on-demand %d, spot %d, zones %d/%d, want %d, %d and balanced zones", onDemand, spot, zoneA, zoneB, tc.onDemand, tc.spot)
				}
			})
		}
	}
}

func TestReconcile_ReplacementSkipsProtectedInstances(t *testing.T) {
	t.Parallel()

	f := mixedFixture(t, 4, testZoneA, testZoneB)
	protected := []string{f.view().Instances[0].InstanceID, f.view().Instances[1].InstanceID}

	if err := f.storage.SetInstanceProtection(t.Context(), testGroup, protected, true); err != nil {
		t.Fatal(err)
	}

	f.distribute(0, 0)

	for _, instance := range f.view().Instances {
		if instance.ProtectedFromScaleIn && instance.LaunchTemplate != nil {
			t.Errorf("protected instance %s was replaced", instance.InstanceID)
		}
	}

	if onDemand, spot, _, _ := f.mix(); onDemand != 2 || spot != 2 {
		t.Errorf("on-demand %d, spot %d, want the two unprotected instances replaced", onDemand, spot)
	}

	if err := f.storage.SetInstanceProtection(t.Context(), testGroup, protected, false); err != nil {
		t.Fatal(err)
	}

	f.reconcile()

	if onDemand, spot, _, _ := f.mix(); onDemand != 0 || spot != 4 {
		t.Errorf("on-demand %d, spot %d, want all Spot once unprotected", onDemand, spot)
	}
}

func TestReconcile_ReplacementWaitsForSuspendedProcesses(t *testing.T) {
	t.Parallel()

	for _, process := range []string{processAZRebalance, processLaunch, processTerminate} {
		t.Run(process, func(t *testing.T) {
			t.Parallel()

			f := mixedFixture(t, 2, testZoneA, testZoneB)

			if err := f.storage.SetProcesses(t.Context(), testGroup, []string{process}, true); err != nil {
				t.Fatal(err)
			}

			f.distribute(0, 0)
			f.assertMix(2, 0, 1, 1)

			if err := f.storage.SetProcesses(t.Context(), testGroup, []string{process}, false); err != nil {
				t.Fatal(err)
			}

			f.reconcile()
			f.assertMix(0, 2, 1, 1)
		})
	}
}

// unbalance terminates two instances of zone A, which leaves the other zone with
// two more.
func (f *fixture) unbalance() {
	f.t.Helper()

	terminated := 0

	for _, instance := range f.view().Instances {
		if instance.AvailabilityZone != testZoneA || terminated == 2 {
			continue
		}

		if _, err := f.storage.TerminateInstance(f.t.Context(), instance.InstanceID, true); err != nil {
			f.t.Fatal(err)
		}

		f.reconcile()

		terminated++
	}
}

// launching returns the IDs of the instances that wait on a launching hook.
func (f *fixture) launching() []string {
	ids := []string{}

	for _, instance := range f.view().Instances {
		if instance.LifecycleState == phasePendingWait {
			ids = append(ids, instance.InstanceID)
		}
	}

	return ids
}

func (f *fixture) setDesired(desired int) {
	f.t.Helper()

	if err := f.storage.SetDesiredCapacity(f.t.Context(), testGroup, desired, false); err != nil {
		f.t.Fatal(err)
	}

	f.reconcile()
}

func (f *fixture) assertSize(total, launching int) {
	f.t.Helper()

	if got := f.states(); len(got) != total || len(f.launching()) != launching {
		f.t.Errorf("instances = %v, want %d with %d launching", got, total, launching)
	}
}

// A rebalance that is still launching holds back the scale in of the one
// instance it replaces, not of the rest of the surplus.
func TestReconcile_ScaleInWhileRebalancing(t *testing.T) {
	t.Parallel()

	f := newFixture(t, 8)
	f.reconcile()
	f.putHook(transitionLaunching, resultContinue)
	f.unbalance()
	f.assertSize(7, 1)

	f.setDesired(2)
	f.assertSize(3, 1)

	f.complete(f.launching())
	f.reconcile()
	f.assertSize(2, 0)
}

func TestReconcile_ScaleInWithSeveralPendingRebalances(t *testing.T) {
	t.Parallel()

	f := newFixture(t, 2)
	f.reconcile()
	f.putHook(transitionLaunching, resultContinue)
	f.setDesired(4)

	// Rebalancing launches one instance at a time, so the pending ones are
	// marked by hand.
	for _, inst := range f.storage.GroupRecords[testGroup].Instances {
		inst.Rebalance = inst.Phase == phasePendingWait
	}

	f.setDesired(1)
	f.assertSize(3, 2)

	f.complete(f.launching())
	f.reconcile()
	f.assertSize(1, 0)
}

// An instance that rebalanced the group once, and is started from the warm pool
// again, is not one a rebalance waits for.
func TestReconcile_ScaleInAfterRebalanceFromWarmPool(t *testing.T) {
	t.Parallel()

	f := newFixture(t, 8)
	f.reconcile()
	f.unbalance()

	reuse, prepared := true, 6

	err := f.storage.PutWarmPool(t.Context(), &PutWarmPoolRequest{
		AutoScalingGroupName:     testGroup,
		MaxGroupPreparedCapacity: &prepared,
		InstanceReusePolicy:      &InstanceReusePolicy{ReuseOnScaleIn: &reuse},
	})
	if err != nil {
		t.Fatal(err)
	}

	f.setDesired(0)
	f.putHook(transitionLaunching, resultContinue)
	f.setDesired(6)
	f.assertSize(6, 6)

	f.setDesired(5)
	f.assertSize(5, 5)
}
