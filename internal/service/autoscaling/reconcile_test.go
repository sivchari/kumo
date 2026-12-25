package autoscaling

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"
)

const (
	testGroup = "web"
	testZoneA = "us-east-1a"
	testZoneB = "us-east-1b"
)

var errTestLaunch = errors.New("test: no capacity")

// fakeCompute is an EC2 whose instances only have a state.
type fakeCompute struct {
	unwired

	mu       sync.Mutex
	states   map[string]string
	launched int
	// onLaunch runs before a launch returns, without any lock held.
	onLaunch  func()
	launchErr error
	// deadZone is a zone nothing can be launched in.
	deadZone string
}

func (f *fakeCompute) LaunchInstance(_ context.Context, lc *LaunchConfiguration, at Placement, _ map[string]string) (*ComputeInstance, error) {
	if f.onLaunch != nil {
		f.onLaunch()
	}

	f.mu.Lock()
	defer f.mu.Unlock()

	if f.launchErr != nil {
		return nil, f.launchErr
	}

	if at.Zone == f.deadZone {
		return nil, errTestLaunch
	}

	f.launched++
	id := "i-" + strconv.Itoa(f.launched)
	f.states[id] = ec2Running

	return &ComputeInstance{ID: id, State: ec2Running, AvailabilityZone: at.Zone, InstanceType: lc.InstanceType}, nil
}

func (f *fakeCompute) set(id, state string) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.states[id] = state

	return nil
}

func (f *fakeCompute) TerminateInstance(_ context.Context, id string) error {
	return f.set(id, ec2Terminated)
}

func (f *fakeCompute) StartInstance(_ context.Context, id string) error {
	return f.set(id, ec2Running)
}

func (f *fakeCompute) StopInstance(_ context.Context, id string) error {
	return f.set(id, ec2Stopped)
}

func (f *fakeCompute) Instances(_ context.Context, ids []string) map[string]*ComputeInstance {
	f.mu.Lock()
	defer f.mu.Unlock()

	out := map[string]*ComputeInstance{}

	for _, id := range ids {
		if state, ok := f.states[id]; ok {
			out[id] = &ComputeInstance{ID: id, State: state}
		}
	}

	return out
}

func (f *fakeCompute) running() int {
	f.mu.Lock()
	defer f.mu.Unlock()

	n := 0

	for _, state := range f.states {
		if state == ec2Running {
			n++
		}
	}

	return n
}

type fixture struct {
	t       *testing.T
	storage *MemoryStorage
	service *Service
	compute *fakeCompute
	clock   time.Time
}

// newFixture returns a service with a group of the desired capacity over two
// zones, not yet reconciled.
func newFixture(t *testing.T, desired int, opts ...Option) *fixture {
	t.Helper()

	f := &fixture{
		t:       t,
		storage: NewMemoryStorage(opts...),
		compute: &fakeCompute{states: map[string]string{}},
		clock:   time.Date(2030, time.January, 1, 0, 0, 0, 0, time.UTC),
	}
	f.storage.now = func() time.Time { return f.clock }
	f.service = New(f.storage)
	f.service.SetDependencies(f.compute, nil, nil)

	// With a data dir, no scheduled save may outlive it. f.storage is read
	// when the test ends, as tests replace it to simulate a restart.
	t.Cleanup(func() {
		if err := f.storage.Close(); err != nil {
			t.Errorf("close: %v", err)
		}
	})

	err := f.storage.CreateLaunchConfiguration(t.Context(), &LaunchConfiguration{
		LaunchConfigurationName: testGroup, ImageID: testImageID, InstanceType: testType,
	})
	if err != nil {
		t.Fatal(err)
	}

	lowest, highest := 0, 10

	err = f.storage.CreateGroup(t.Context(), &NewGroup{
		Request: &CreateAutoScalingGroupRequest{
			AutoScalingGroupName: testGroup,
			GroupSettings: GroupSettings{
				LaunchConfigurationName: testGroup,
				MinSize:                 &lowest,
				MaxSize:                 &highest,
				DesiredCapacity:         &desired,
				AvailabilityZones:       []string{testZoneA, testZoneB},
			},
		},
		Network: Network{Zones: []string{testZoneA, testZoneB}},
	})
	if err != nil {
		t.Fatal(err)
	}

	return f
}

func (f *fixture) reconcile() {
	f.service.reconcile(f.t.Context(), testGroup)
}

func (f *fixture) view() *GroupView {
	f.t.Helper()

	view, err := f.storage.Group(f.t.Context(), testGroup)
	if err != nil {
		f.t.Fatal(err)
	}

	return view
}

// states returns the ID and lifecycle state of the instances of the group.
func (f *fixture) states() []string {
	instances := f.view().Instances

	out := make([]string, 0, len(instances))
	for _, instance := range instances {
		out = append(out, instance.InstanceID+" "+instance.LifecycleState)
	}

	return out
}

func (f *fixture) assertStates(want ...string) {
	f.t.Helper()

	if got := f.states(); !slices.Equal(got, want) {
		f.t.Errorf("instances = %v, want %v", got, want)
	}
}

func (f *fixture) putHook(transition, result string) {
	f.t.Helper()

	timeout := minHeartbeatTimeout

	err := f.storage.PutLifecycleHook(f.t.Context(), testGroup, &LifecycleHookSpecification{
		LifecycleHookName: "hook", LifecycleTransition: transition, DefaultResult: result, HeartbeatTimeout: &timeout,
	})
	if err != nil {
		f.t.Fatal(err)
	}
}

func TestReconcile_SpreadsOverZones(t *testing.T) {
	t.Parallel()

	f := newFixture(t, 4)
	f.reconcile()

	load := map[string]int{}
	for _, instance := range f.view().Instances {
		load[instance.AvailabilityZone]++
	}

	if load[testZoneA] != 2 || load[testZoneB] != 2 {
		t.Errorf("zones = %v, want two instances in each", load)
	}
}

func TestReconcile_HookTimeoutContinue(t *testing.T) {
	t.Parallel()

	f := newFixture(t, 1)
	f.putHook(transitionLaunching, resultContinue)
	f.reconcile()
	f.assertStates("i-1 " + phasePendingWait)

	f.clock = f.clock.Add(minHeartbeatTimeout * time.Second)
	f.reconcile()
	f.assertStates("i-1 " + phaseInService)
}

func TestReconcile_HookTimeoutAbandonReplaces(t *testing.T) {
	t.Parallel()

	f := newFixture(t, 1)
	f.putHook(transitionLaunching, resultAbandon)
	f.reconcile()

	f.clock = f.clock.Add(minHeartbeatTimeout * time.Second)
	f.reconcile()
	f.assertStates("i-2 " + phasePendingWait)

	if f.compute.running() != 1 {
		t.Errorf("running instances = %d, want the abandoned one terminated", f.compute.running())
	}
}

func TestReconcile_TerminatingHookHoldsInstance(t *testing.T) {
	t.Parallel()

	f := newFixture(t, 1)
	f.reconcile()
	f.putHook(transitionTerminating, resultAbandon)

	if err := f.storage.SetDesiredCapacity(t.Context(), testGroup, 0, false); err != nil {
		t.Fatal(err)
	}

	f.reconcile()
	f.assertStates("i-1 " + phaseTerminatingWait)

	if f.compute.running() != 1 {
		t.Fatal("the instance was terminated while its hook was waiting")
	}

	f.clock = f.clock.Add(minHeartbeatTimeout * time.Second)
	f.reconcile()
	f.assertStates()

	if f.compute.running() != 0 {
		t.Error("the instance outlived its hook")
	}
}

func TestRecordLifecycleActionHeartbeat_StopsAtGlobalTimeout(t *testing.T) {
	t.Parallel()

	f := newFixture(t, 1)
	f.putHook(transitionLaunching, resultContinue)
	f.reconcile()

	req := &LifecycleActionRequest{AutoScalingGroupName: testGroup, LifecycleHookName: "hook", InstanceID: "i-1"}
	start := f.clock
	global := start.Add(heartbeatsPerAction * minHeartbeatTimeout * time.Second)

	for f.clock.Before(global.Add(-minHeartbeatTimeout * time.Second)) {
		f.clock = f.clock.Add((minHeartbeatTimeout - 1) * time.Second)

		if err := f.storage.RecordLifecycleActionHeartbeat(t.Context(), req); err != nil {
			t.Fatalf("heartbeat after %s: %v", f.clock.Sub(start), err)
		}
	}

	f.clock = global

	if err := f.storage.RecordLifecycleActionHeartbeat(t.Context(), req); err == nil {
		t.Error("a heartbeat extended the wait beyond the global timeout")
	}
}

func TestReconcile_LaunchFailureRecordsActivity(t *testing.T) {
	t.Parallel()

	f := newFixture(t, 2)
	f.compute.launchErr = errTestLaunch
	f.reconcile()
	f.assertStates()

	activities, err := f.storage.DescribeScalingActivities(t.Context(), &DescribeScalingActivitiesRequest{})
	if err != nil {
		t.Fatal(err)
	}

	// The message of EC2 is reported without anything added to it.
	if len(activities) != 1 || activities[0].StatusCode != activityFailed || activities[0].StatusMessage != errTestLaunch.Error() {
		t.Fatalf("expected one failed activity, got %+v", activities)
	}

	f.compute.launchErr = nil
	f.reconcile()

	if len(f.view().Instances) != 2 {
		t.Errorf("a later request did not retry: %v", f.states())
	}
}

// Rebalancing into a zone that cannot launch must not hold up the warm pool.
func TestReconcile_DeadZoneDoesNotStarveWarmPool(t *testing.T) {
	t.Parallel()

	f := newFixture(t, 2)
	f.compute.deadZone = testZoneB
	f.reconcile()

	size := 1
	if err := f.storage.PutWarmPool(t.Context(), &PutWarmPoolRequest{
		AutoScalingGroupName: testGroup, MinSize: &size, MaxGroupPreparedCapacity: &size,
	}); err != nil {
		t.Fatal(err)
	}

	f.reconcile()

	if warm := f.view().WarmInstances; len(warm) != 1 || warm[0].LifecycleState != warmPrefix+phaseStopped {
		t.Fatalf("warm pool = %+v, want one stopped instance", warm)
	}

	if _, err := f.storage.DeleteWarmPool(t.Context(), testGroup, false); err != nil {
		t.Fatal(err)
	}

	f.reconcile()

	if view := f.view(); len(view.WarmInstances) != 0 || view.WarmPoolConfiguration != nil {
		t.Errorf("after deleting the warm pool: instances %v, pool %+v", view.WarmInstances, view.WarmPoolConfiguration)
	}
}

func TestReconcile_GroupDeletedDuringLaunchTerminatesInstance(t *testing.T) {
	t.Parallel()

	f := newFixture(t, 1)
	f.compute.onLaunch = func() {
		if _, err := f.storage.DeleteGroup(context.Background(), testGroup, true); err != nil {
			t.Error(err)
		}
	}
	f.reconcile()

	if f.compute.launched != 1 || f.compute.running() != 0 {
		t.Errorf("launched %d and left %d running, want 1 and 0", f.compute.launched, f.compute.running())
	}
}

func TestReconcile_ConcurrentRequestsDoNotOverLaunch(t *testing.T) {
	t.Parallel()

	f := newFixture(t, 5)

	var wg sync.WaitGroup

	for range 8 {
		wg.Go(f.reconcile)
	}

	wg.Wait()

	if f.compute.launched != 5 || len(f.view().Instances) != 5 {
		t.Errorf("launched %d instances, group has %v", f.compute.launched, f.states())
	}
}

func TestReconcile_ReuseOnScaleInReturnsToWarmPool(t *testing.T) {
	t.Parallel()

	f := newFixture(t, 1)
	f.reconcile()

	reuse, prepared := true, 1

	err := f.storage.PutWarmPool(t.Context(), &PutWarmPoolRequest{
		AutoScalingGroupName:     testGroup,
		MaxGroupPreparedCapacity: &prepared,
		InstanceReusePolicy:      &InstanceReusePolicy{ReuseOnScaleIn: &reuse},
	})
	if err != nil {
		t.Fatal(err)
	}

	if err := f.storage.SetDesiredCapacity(t.Context(), testGroup, 0, false); err != nil {
		t.Fatal(err)
	}

	f.reconcile()
	f.assertStates()

	warm := f.view().WarmInstances
	if len(warm) != 1 || warm[0].InstanceID != "i-1" || warm[0].LifecycleState != warmPrefix+phaseStopped {
		t.Fatalf("warm pool = %+v, want i-1 stopped", warm)
	}

	if err := f.storage.SetDesiredCapacity(t.Context(), testGroup, 1, false); err != nil {
		t.Fatal(err)
	}

	f.reconcile()
	f.assertStates("i-1 " + phaseInService)
}

func TestDeleteWarmPool_InstanceWaitingOnLaunchHook(t *testing.T) {
	t.Parallel()

	f := newFixture(t, 0)
	f.putHook(transitionLaunching, resultContinue)

	prepared := 1

	err := f.storage.PutWarmPool(t.Context(), &PutWarmPoolRequest{
		AutoScalingGroupName: testGroup, MaxGroupPreparedCapacity: &prepared,
	})
	if err != nil {
		t.Fatal(err)
	}

	f.reconcile()

	if warm := f.view().WarmInstances; len(warm) != 1 || warm[0].LifecycleState != warmPrefix+phasePendingWait {
		t.Fatalf("warm pool = %+v, want one instance waiting", warm)
	}

	if _, err := f.storage.DeleteWarmPool(t.Context(), testGroup, false); err != nil {
		t.Fatal(err)
	}

	f.reconcile()

	if view := f.view(); len(view.WarmInstances) != 0 || view.WarmPoolConfiguration != nil || f.compute.running() != 0 {
		t.Errorf("warm pool not deleted: %+v, %d running", view.WarmInstances, f.compute.running())
	}
}

func TestReconcile_MaxInstanceLifetimeReplaces(t *testing.T) {
	t.Parallel()

	f := newFixture(t, 1)
	f.reconcile()

	lifetime := minInstanceLifetime

	err := f.storage.UpdateGroup(t.Context(), testGroup, &GroupChange{Settings: &GroupSettings{MaxInstanceLifetime: &lifetime}})
	if err != nil {
		t.Fatal(err)
	}

	f.clock = f.clock.Add(time.Duration(lifetime) * time.Second)
	f.reconcile()
	f.assertStates("i-2 " + phaseInService)
}

func TestReconcile_SuspendedProcesses(t *testing.T) {
	t.Parallel()

	tests := []struct {
		process string
		want    []string
	}{
		{process: processHealthCheck, want: []string{"i-1 " + phaseInService}},
		{process: processReplaceUnhealthy, want: []string{"i-1 " + phaseInService}},
		{process: processTerminate, want: []string{"i-1 " + phaseInService}},
		// The unhealthy instance goes, and nothing takes its place.
		{process: processLaunch, want: []string{}},
	}

	for _, tt := range tests {
		t.Run(tt.process, func(t *testing.T) {
			t.Parallel()

			f := newFixture(t, 1)
			f.reconcile()

			if err := f.storage.SetProcesses(t.Context(), testGroup, []string{tt.process}, true); err != nil {
				t.Fatal(err)
			}

			_ = f.compute.set("i-1", ec2Stopped)
			f.reconcile()
			f.assertStates(tt.want...)
		})
	}
}

func TestSelectVictim_TerminationPolicies(t *testing.T) {
	t.Parallel()

	now := time.Date(2030, time.January, 1, 12, 0, 0, 0, time.UTC)
	configs := map[string]*LaunchConfiguration{
		"old": {CreatedTime: now.Add(-48 * time.Hour)},
		"new": {CreatedTime: now.Add(-24 * time.Hour)},
	}
	member := func(key int, zone, config string, age time.Duration) *instance {
		return &instance{
			Key: key, ID: "i", AvailabilityZone: zone, LaunchConfigurationName: config,
			Phase: phaseInService, LaunchedAt: now.Add(-age),
		}
	}
	instances := []*instance{
		member(1, testZoneA, "new", 5*time.Hour+10*time.Minute),
		member(2, testZoneA, "old", time.Hour+5*time.Minute),
		member(3, testZoneA, "new", 30*time.Minute+59*time.Minute),
		member(4, testZoneB, "old", 100*time.Hour),
	}

	for policy, want := range map[string]int{
		terminationDefault:                   2,
		terminationOldestLaunchConfiguration: 2,
		terminationOldestInstance:            1,
		terminationNewestInstance:            2,
		terminationClosestToNextInstanceHour: 3,
		terminationAllocationStrategy:        1,
	} {
		group := &groupRecord{
			Group: Group{
				LaunchConfigurationName: "new",
				AvailabilityZones:       []string{testZoneA, testZoneB},
				TerminationPolicies:     []string{policy},
			},
			Instances: instances,
		}

		// The zone with more instances comes first, so i-4 is never picked.
		if got := selectVictim(group, configs, now); got == nil || got.Key != want {
			t.Errorf("%s picked %+v, want key %d", policy, got, want)
		}
	}
}

func TestMemoryStorage_PersistenceDropsUnfinishedLaunches(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	f := newFixture(t, 1, WithDataDir(dir))
	f.reconcile()

	if err := f.storage.SetDesiredCapacity(t.Context(), testGroup, 2, false); err != nil {
		t.Fatal(err)
	}

	// Claim the launch and stop before it finishes.
	if step := f.storage.NextStep(t.Context(), testGroup); step == nil || step.Kind != StepLaunch {
		t.Fatalf("expected a launch step, got %+v", step)
	}

	if err := f.storage.Close(); err != nil {
		t.Fatal(err)
	}

	restored := NewMemoryStorage(WithDataDir(dir))

	t.Cleanup(func() {
		if err := restored.Close(); err != nil {
			t.Errorf("close: %v", err)
		}
	})

	view, err := restored.Group(t.Context(), testGroup)
	if err != nil {
		t.Fatal(err)
	}

	if len(view.Instances) != 1 || view.DesiredCapacity != 2 {
		t.Errorf("restored %d instances with desired %d, want 1 and 2", len(view.Instances), view.DesiredCapacity)
	}

	if step := restored.NextStep(t.Context(), testGroup); step == nil || step.Kind != StepLaunch {
		t.Errorf("the launch is not retried after a restart: %+v", step)
	}
}
