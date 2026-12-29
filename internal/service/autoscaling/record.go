package autoscaling

import (
	"slices"
	"time"
)

// Phases of the lifecycle state of an instance. An instance of a warm pool
// reports its phase behind the warmPrefix.
const (
	phasePending            = "Pending"
	phasePendingWait        = "Pending:Wait"
	phasePendingProceed     = "Pending:Proceed"
	phaseInService          = "InService"
	phaseStopped            = "Stopped"
	phaseRunning            = "Running"
	phaseTerminating        = "Terminating"
	phaseTerminatingWait    = "Terminating:Wait"
	phaseTerminatingProceed = "Terminating:Proceed"
	phaseDetaching          = "Detaching"

	warmPrefix = "Warmed:"
)

// Health statuses of an instance.
const (
	healthHealthy   = "Healthy"
	healthUnhealthy = "Unhealthy"
)

// groupRecord is everything kumo holds about one group.
type groupRecord struct {
	Group            Group
	Tags             []Tag
	Instances        []*instance
	Suspended        map[string]time.Time
	EnabledMetrics   []string
	Notifications    []NotificationConfiguration
	Hooks            map[string]*LifecycleHook
	Policies         map[string]*ScalingPolicy
	ScheduledActions map[string]*ScheduledAction
	// NextRuns maps the name of a scheduled action to when it is to run next,
	// the zero time meaning never.
	NextRuns map[string]time.Time
	// SubnetZones maps each subnet of the group to its availability zone.
	SubnetZones map[string]string
	WarmPool    *WarmPool
	// WarmPoolDeleting is set while the instances of a deleted warm pool are
	// terminating.
	WarmPoolDeleting bool
	// CooldownUntil is when the cooldown after the last capacity change ends.
	CooldownUntil time.Time
	// Cause says why the capacity of the group is changing, for the activities
	// of that change. It is empty once the group is at its desired capacity.
	Cause string
	// IdleFirst makes scaling in take instances that are not serving first,
	// from when a refresh gives up replacements until the group is at its
	// desired capacity.
	IdleFirst bool
	// Refreshes are the instance refreshes of the group, oldest first.
	Refreshes []*instanceRefresh
	// Generation counts the configurations instance refreshes moved the group
	// through.
	Generation int

	// backoff holds the kinds of launch that failed and wait before they are
	// tried again, so that one that cannot succeed does not fail at every
	// request and does not hold up the rest. A request that changes the group
	// and a restart end the wait.
	backoff map[launchKind]launchBackoff
}

// launchKind is what an instance is launched for.
type launchKind int

const (
	launchForCapacity launchKind = 1 << iota
	launchForRebalance
	launchForWarmPool
	launchForRefresh
)

// The wait after a failed launch doubles with each failure in a row, up to a
// limit short enough to notice soon that the cause is gone. AWS does not
// document its own intervals.
const (
	firstLaunchRetry = 5 * time.Second
	maxLaunchRetry   = time.Minute
)

// launchBackoff is how long a kind of launch waits after its last failure.
type launchBackoff struct {
	wait  time.Duration
	until time.Time
}

// launchFailed makes the kind of launch wait.
func (r *groupRecord) launchFailed(kind launchKind, now time.Time) {
	if r.backoff == nil {
		r.backoff = map[launchKind]launchBackoff{}
	}

	wait := min(max(2*r.backoff[kind].wait, firstLaunchRetry), maxLaunchRetry)
	r.backoff[kind] = launchBackoff{wait: wait, until: now.Add(wait)}
}

// waiting reports whether a launch of one of the kinds is waiting.
func (r *groupRecord) waiting(kinds launchKind, now time.Time) bool {
	for kind, b := range r.backoff {
		if kind&kinds != 0 && now.Before(b.until) {
			return true
		}
	}

	return false
}

// instance is an instance of a group or of its warm pool.
type instance struct {
	// Key identifies the record before the instance has an ID.
	Key int
	// ID is empty while the instance is being launched.
	ID                      string
	AvailabilityZone        string
	SubnetID                string
	InstanceType            string
	LaunchConfigurationName string
	// LaunchTemplate is the template version the instance was launched from.
	LaunchTemplate *LaunchTemplateSpecification
	Spot           bool
	Warm           bool
	Phase          string
	HealthStatus   string
	Protected      bool
	LaunchedAt     time.Time
	InServiceAt    time.Time
	// UnhealthyCause says what made the instance unhealthy, for the activity
	// that replaces it.
	UnhealthyCause string
	// Returning is set while a scaled-in instance leaves service for the warm
	// pool.
	Returning bool
	// Rebalance is set on an instance launched to rebalance the group, until it
	// leaves; until it is in service, the instance it replaces is not scaled in.
	Rebalance bool
	// Generation is that of the configuration the instance was launched from.
	Generation int
	// Kept is set on an instance skip matching leaves in place.
	Kept bool
	// Ahead is set on a replacement launched before the instance it replaces
	// leaves; until then it does not count toward the desired capacity.
	Ahead bool
	// Owed is set on an instance a refresh took out and has yet to launch a
	// replacement for.
	Owed bool
	// InFlight is set on an instance that was launching or leaving when a
	// refresh was cancelled, until it is in service or in the warm pool.
	InFlight bool
	// Skip is set when the instance leaves without waiting for lifecycle
	// hooks.
	Skip bool
	// Actions are the lifecycle actions the instance still waits for, by hook
	// name.
	Actions    map[string]*lifecycleAction
	ActivityID string
	// Zones are the zones the instance can be launched in, the best first.
	Zones []string

	// revision counts the phase changes, so that an observation of EC2 taken
	// before one is not applied after it.
	revision int
	// busy is set while a step on the instance runs outside the lock.
	busy bool
}

// lifecycleAction is a wait of an instance on a lifecycle hook.
type lifecycleAction struct {
	Token            string
	DefaultResult    string
	HeartbeatTimeout int
	Deadline         time.Time
	GlobalDeadline   time.Time
}

// kind returns what the instance is launched for.
func (i *instance) kind() launchKind {
	switch {
	case i.Warm:
		return launchForWarmPool
	case i.Rebalance:
		return launchForRebalance
	case i.Ahead:
		return launchForRefresh
	default:
		return launchForCapacity
	}
}

func (i *instance) lifecycleState() string {
	if i.Warm {
		return warmPrefix + i.Phase
	}

	return i.Phase
}

func (i *instance) setPhase(phase string) {
	i.Phase = phase
	i.revision++
}

// leaving reports whether the instance is on its way out of the group.
func (i *instance) leaving() bool {
	return slices.Contains([]string{
		phaseTerminating, phaseTerminatingWait, phaseTerminatingProceed, phaseDetaching,
	}, i.Phase)
}

// counted reports whether the instance counts toward the desired capacity.
func (i *instance) counted() bool {
	return !i.Warm && !i.leaving()
}

// pooled reports whether the instance counts toward the size of the warm pool.
func (i *instance) pooled() bool {
	return i.Warm && !i.leaving()
}

func (r *groupRecord) instance(id string) *instance {
	for _, inst := range r.Instances {
		if inst.ID == id && id != "" {
			return inst
		}
	}

	return nil
}

func (r *groupRecord) byKey(key int) *instance {
	for _, inst := range r.Instances {
		if inst.Key == key {
			return inst
		}
	}

	return nil
}

func (r *groupRecord) remove(inst *instance) {
	r.Instances = slices.DeleteFunc(r.Instances, func(other *instance) bool { return other == inst })
}

func (r *groupRecord) count(match func(*instance) bool) int {
	n := 0

	for _, inst := range r.Instances {
		if match(inst) {
			n++
		}
	}

	return n
}

func (r *groupRecord) suspended(process string) bool {
	_, ok := r.Suspended[process]

	return ok
}
