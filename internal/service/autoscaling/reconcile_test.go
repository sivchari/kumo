package autoscaling

import (
	"context"
	"errors"
	"maps"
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
	onLaunch func()
	// deadZone is a zone nothing can be launched in.
	deadZone string
	// full makes every launch fail.
	full bool
}

func (f *fakeCompute) LaunchInstance(_ context.Context, lc *LaunchConfiguration, at Placement, _ map[string]string) (*ComputeInstance, error) {
	if f.onLaunch != nil {
		f.onLaunch()
	}

	f.mu.Lock()
	defer f.mu.Unlock()

	if f.full || at.Zone == f.deadZone {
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

// A hook nobody answers ends with its default result.
func TestReconcile_HookTimeout(t *testing.T) {
	t.Parallel()

	for result, want := range map[string]string{
		resultContinue: "i-1 " + phaseInService,
		resultAbandon:  "i-2 " + phasePendingWait,
	} {
		t.Run(result, func(t *testing.T) {
			t.Parallel()

			f := newFixture(t, 1)
			f.putHook(transitionLaunching, result)
			f.reconcile()
			f.assertStates("i-1 " + phasePendingWait)

			f.clock = f.clock.Add(minHeartbeatTimeout * time.Second)
			f.reconcile()
			f.assertStates(want)

			if f.compute.running() != 1 {
				t.Errorf("running instances = %d, want an abandoned one terminated", f.compute.running())
			}
		})
	}
}

func TestRecordLifecycleActionHeartbeat_StopsAtGlobalTimeout(t *testing.T) {
	t.Parallel()

	f := newFixture(t, 1)
	f.putHook(transitionLaunching, resultContinue)
	f.reconcile()

	req := &LifecycleActionRequest{
		AutoScalingGroupName: testGroup, LifecycleHookName: "hook", InstanceID: f.view().Instances[0].InstanceID,
	}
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

// A request that arrives while a launch is in progress does not launch the same
// instance again.
func TestReconcile_RequestDuringLaunchLaunchesOnce(t *testing.T) {
	t.Parallel()

	f := newFixture(t, 2)
	f.compute.onLaunch = func() {
		f.compute.onLaunch = nil
		f.reconcile()
	}
	f.reconcile()

	if f.compute.launched != 2 || len(f.view().Instances) != 2 {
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

	for name, tc := range map[string]struct {
		protected, kept bool
		suspended       string
	}{
		"replaced":            {},
		"protected":           {protected: true, kept: true},
		"Launch suspended":    {suspended: processLaunch, kept: true},
		"Terminate suspended": {suspended: processTerminate, kept: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			f := newFixture(t, 1)
			f.reconcile()

			lifetime := minInstanceLifetime

			err := f.storage.UpdateGroup(t.Context(), testGroup, &GroupChange{Settings: &GroupSettings{MaxInstanceLifetime: &lifetime}})
			if err != nil {
				t.Fatal(err)
			}

			first := f.view().Instances[0].InstanceID
			if err := f.storage.SetInstanceProtection(t.Context(), testGroup, []string{first}, tc.protected); err != nil {
				t.Fatal(err)
			}

			if tc.suspended != "" {
				if err := f.storage.SetProcesses(t.Context(), testGroup, []string{tc.suspended}, true); err != nil {
					t.Fatal(err)
				}
			}

			f.clock = f.clock.Add(time.Duration(lifetime) * time.Second)
			f.reconcile()

			instances := f.view().Instances
			if len(instances) != 1 || instances[0].LifecycleState != phaseInService || (instances[0].InstanceID == first) != tc.kept {
				t.Errorf("instances = %v, want %s kept: %t", f.states(), first, tc.kept)
			}
		})
	}
}

// A launch that fails is tried again later, not at every request.
func TestReconcile_FailedLaunchBacksOff(t *testing.T) {
	t.Parallel()

	f := newFixture(t, 1)
	f.compute.full = true

	failures := func() int {
		activities, err := f.storage.DescribeScalingActivities(t.Context(), &DescribeScalingActivitiesRequest{})
		if err != nil {
			t.Fatal(err)
		}

		n := 0

		for _, activity := range activities {
			if activity.StatusCode == activityFailed {
				n++
			}
		}

		return n
	}
	after := func(wait time.Duration, want int) {
		t.Helper()

		f.clock = f.clock.Add(wait)
		f.reconcile()
		f.reconcile()

		if got := failures(); got != want {
			t.Errorf("%d failed launches after %s more, want %d", got, wait, want)
		}
	}

	const first = 5 * time.Second

	after(0, 1)
	after(first, 2)
	// The wait doubles with each failure in a row.
	after(first, 2)
	after(first, 3)

	// It stays at most a minute however often the launch fails.
	for attempt := range 10 {
		after(time.Minute, 4+attempt)
	}

	// A change to the group tries again at once.
	if err := f.storage.SetDesiredCapacity(t.Context(), testGroup, 2, false); err != nil {
		t.Fatal(err)
	}

	after(0, 14)

	f.compute.full = false
	f.clock = f.clock.Add(time.Minute)
	f.reconcile()
	f.assertStates("i-1 "+phaseInService, "i-2 "+phaseInService)
}

func TestDescribeScalingActivities_SixWeeks(t *testing.T) {
	t.Parallel()

	f := newFixture(t, 1)
	f.reconcile()

	started := f.clock

	for age, want := range []int{1, 0} {
		f.clock = started.Add(6*7*24*time.Hour + time.Duration(age)*time.Second)

		activities, err := f.storage.DescribeScalingActivities(t.Context(), &DescribeScalingActivitiesRequest{})
		if err != nil {
			t.Fatal(err)
		}

		if len(activities) != want {
			t.Errorf("%d activities listed %d s after six weeks, want %d", len(activities), age, want)
		}
	}
}

// victimCandidates returns four instances and the launch configurations they
// came from. Zone A holds one instance more than zone B, so the oldest
// instance, 4, is never picked. The minutes into the billing hour of the others
// are 10, 5 and 29.
func victimCandidates(now time.Time) ([]*instance, map[string]*LaunchConfiguration) {
	configs := map[string]*LaunchConfiguration{
		"old": {CreatedTime: now.Add(-48 * time.Hour)},
		"new": {CreatedTime: now.Add(-24 * time.Hour)},
	}
	member := func(key int, zone, config, instanceType, version string, age time.Duration) *instance {
		return &instance{
			Key: key, ID: "i", AvailabilityZone: zone, LaunchConfigurationName: config,
			InstanceType:   instanceType,
			LaunchTemplate: &LaunchTemplateSpecification{LaunchTemplateID: testTemplateID, Version: version},
			Phase:          phaseInService, HealthStatus: healthHealthy, LaunchedAt: now.Add(-age),
			Generation: 1,
		}
	}

	return []*instance{
		member(1, testZoneA, "new", "t3.small", "3", 5*time.Hour+10*time.Minute),
		member(2, testZoneA, "old", "t3.micro", "2", time.Hour+5*time.Minute),
		member(3, testZoneA, "new", "t3.small", "1", time.Hour+29*time.Minute),
		member(4, testZoneB, "old", "t3.micro", "1", 100*time.Hour),
	}, configs
}

func withMixedOnDemand(g *groupRecord) {
	base, percentage := 0, allOnDemand
	g.Group.MixedInstancesPolicy = &MixedInstancesPolicy{
		LaunchTemplate: &MixedLaunchTemplate{
			LaunchTemplateSpecification: &LaunchTemplateSpecification{LaunchTemplateID: testTemplateID},
			Overrides:                   []LaunchTemplateOverride{{InstanceType: "t3.small"}, {InstanceType: "t3.micro"}},
		},
		InstancesDistribution: &InstancesDistribution{
			OnDemandBaseCapacity: &base, OnDemandPercentageAboveBaseCapacity: &percentage,
		},
	}
}

func withLaunchTemplate(g *groupRecord) {
	g.Group.LaunchTemplate = &LaunchTemplateSpecification{LaunchTemplateID: testTemplateID}
}

// withUnreplacedThird runs a refresh that has not replaced instance 3 yet.
func withUnreplacedThird(g *groupRecord) {
	stale := *g.Instances[2]
	stale.Generation = 0
	g.Instances[2] = &stale
	g.Refreshes = []*instanceRefresh{{
		InstanceRefresh: InstanceRefresh{Status: refreshInProgress, Preferences: preferences(50, 0)},
		Generation:      1,
	}}
}

// A scale in takes, of the instances the termination policies leave, the one
// the group got first.
func TestSelectVictim_TerminationPolicies(t *testing.T) {
	t.Parallel()

	now := time.Date(2030, time.January, 1, 12, 0, 0, 0, time.UTC)
	instances, configs := victimCandidates(now)

	for name, tc := range map[string]struct {
		policy string
		change func(*groupRecord)
		want   int
	}{
		"default, the oldest configuration":    {policy: terminationDefault, want: 2},
		"default, then the billing hour":       {policy: terminationDefault, change: func(g *groupRecord) { g.Group.LaunchConfigurationName = "old" }, want: 3},
		"oldest launch configuration":          {policy: terminationOldestLaunchConfiguration, want: 2},
		"oldest launch template":               {policy: terminationOldestLaunchTemplate, change: withLaunchTemplate, want: 3},
		"oldest instance":                      {policy: terminationOldestInstance, want: 1},
		"newest instance":                      {policy: terminationNewestInstance, want: 2},
		"closest to next instance hour":        {policy: terminationClosestToNextInstanceHour, want: 3},
		"allocation strategy":                  {policy: terminationAllocationStrategy, change: withMixedOnDemand, want: 2},
		"an instance a refresh replaces first": {policy: terminationOldestInstance, change: withUnreplacedThird, want: 3},
	} {
		group := &groupRecord{
			Group: Group{
				LaunchConfigurationName: "new",
				AvailabilityZones:       []string{testZoneA, testZoneB},
				TerminationPolicies:     []string{tc.policy},
			},
			Instances: slices.Clone(instances),
		}
		if tc.change != nil {
			tc.change(group)
		}

		if got := selectVictim(group, configs, now); got == nil || got.Key != tc.want {
			t.Errorf("%s: picked %+v, want key %d", name, got, tc.want)
		}
	}
}

// A restart keeps what the group still has to act on. A launch that had not
// finished is cancelled and made again.
func TestMemoryStorage_Restart(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	f := newFixture(t, 1, WithDataDir(dir))
	f.putHook(transitionLaunching, resultContinue)
	f.reconcile()

	if err := f.storage.SetProcesses(t.Context(), testGroup, []string{processTerminate}, true); err != nil {
		t.Fatal(err)
	}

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

	f.storage = NewMemoryStorage(WithDataDir(dir))
	f.storage.now = func() time.Time { return f.clock }
	f.service = New(f.storage)
	f.service.SetDependencies(f.compute, nil, nil)

	var apiErr *Error
	if err := f.storage.SetDesiredCapacity(t.Context(), testGroup, 3, true); !errors.As(err, &apiErr) || apiErr.Code != codeScalingActivityInProgress {
		t.Errorf("SetDesiredCapacity honoring the cooldown = %v, want %s", err, codeScalingActivityInProgress)
	}

	if got := f.view().SuspendedProcesses; len(got) != 1 {
		t.Errorf("suspended processes = %+v, want Terminate", got)
	}

	f.reconcile()
	f.assertStates("i-1 "+phasePendingWait, "i-2 "+phasePendingWait)

	f.complete([]string{"i-1", "i-2"})
	f.reconcile()
	f.assertStates("i-1 "+phaseInService, "i-2 "+phaseInService)

	activities, err := f.storage.DescribeScalingActivities(t.Context(), &DescribeScalingActivitiesRequest{})
	if err != nil {
		t.Fatal(err)
	}

	statuses := map[string]int{}
	for _, activity := range activities {
		statuses[activity.StatusCode]++
	}

	if want := map[string]int{activitySuccessful: 2, activityCancelled: 1}; !maps.Equal(statuses, want) {
		t.Errorf("activity statuses = %v, want %v", statuses, want)
	}
}
