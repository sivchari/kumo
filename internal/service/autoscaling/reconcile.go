package autoscaling

import (
	"context"
)

// Scaling processes a group can have suspended.
const (
	processLaunch            = "Launch"
	processTerminate         = "Terminate"
	processAddToLoadBalancer = "AddToLoadBalancer"
	processAlarmNotification = "AlarmNotification"
	processAZRebalance       = "AZRebalance"
	processHealthCheck       = "HealthCheck"
	processInstanceRefresh   = "InstanceRefresh"
	processReplaceUnhealthy  = "ReplaceUnhealthy"
	processScheduledActions  = "ScheduledActions"
)

// Pool states of a warm pool.
const (
	poolStopped = "Stopped"
	poolRunning = "Running"
)

// EC2 instance states.
const (
	ec2Pending      = "pending"
	ec2Running      = "running"
	ec2Stopped      = "stopped"
	ec2ShuttingDown = "shutting-down"
	ec2Terminated   = "terminated"
)

// StepKind is what a Step asks of another service.
type StepKind int

// Kinds of a Step.
const (
	StepLaunch StepKind = iota + 1
	StepStart
	StepStop
	StepTerminate
	StepRegister
	StepDeregister
	StepDetach
)

// Step is one action on EC2 or Elastic Load Balancing that brings a group
// closer to what was asked of it.
type Step struct {
	Kind            StepKind
	Group           string
	Key             int
	InstanceID      string
	Launch          *LaunchSpec
	TargetGroupARNs []string

	revision int
}

// StepResult is the outcome of a Step.
type StepResult struct {
	Instance *ComputeInstance
	Err      error
}

// Observation is the state EC2 reports for an instance of a group.
type Observation struct {
	Key        int
	InstanceID string
	// State is the EC2 state, empty if the instance no longer exists.
	State string

	revision int
}

// maxAdvances bounds the changes NextStep makes before it gives up, in case
// they do not converge.
const maxAdvances = 1000

// NextStep advances the group and returns the next action another service has
// to take for it, or nil when there is nothing left to do. A returned step is
// claimed until FinishStep reports it.
func (m *MemoryStorage) NextStep(_ context.Context, group string) *Step {
	m.mu.Lock()
	defer m.mu.Unlock()

	r, ok := m.GroupRecords[group]
	if !ok {
		return nil
	}

	defer m.saveLocked()

	m.expireActionsLocked(r)
	m.runScheduledLocked(r)

	for range maxAdvances {
		if step, advanced := m.advanceInstancesLocked(r); step != nil {
			return step
		} else if advanced {
			continue
		}

		if !m.replaceLocked(r) && !m.scaleLocked(r) && !m.refreshLocked(r) && !m.rebalanceLocked(r) && !m.fillWarmPoolLocked(r) {
			return nil
		}
	}

	return nil
}

// advanceInstancesLocked moves one instance on, either by itself or by
// returning the step another service has to take.
func (m *MemoryStorage) advanceInstancesLocked(r *groupRecord) (step *Step, advanced bool) {
	for _, inst := range r.Instances {
		if inst.busy {
			continue
		}

		switch inst.Phase {
		case phasePending:
			return m.pendingStepLocked(r, inst), true
		case phasePendingProceed:
			return m.proceedPendingLocked(r, inst), true
		case phaseTerminating:
			return m.deregisterStepLocked(r, inst), true
		case phaseTerminatingProceed:
			return m.proceedTerminatingLocked(r, inst), true
		case phaseDetaching:
			step = newStep(StepDetach, r, inst)
			step.TargetGroupARNs = r.Group.TargetGroupARNs

			return step, true
		}
	}

	return nil, false
}

// newStep claims the instance for a step of the given kind.
func newStep(kind StepKind, r *groupRecord, inst *instance) *Step {
	inst.busy = true

	return &Step{
		Kind:       kind,
		Group:      r.Group.AutoScalingGroupName,
		Key:        inst.Key,
		InstanceID: inst.ID,
		revision:   inst.revision,
	}
}

// pendingStepLocked launches a new instance or starts one of the warm pool.
func (m *MemoryStorage) pendingStepLocked(r *groupRecord, inst *instance) *Step {
	if inst.ID != "" {
		return newStep(StepStart, r, inst)
	}

	spec := m.launchSpecLocked(r, inst)
	if spec == nil {
		r.remove(inst)

		return nil
	}

	spec.Placements, spec.Tags = placementsOf(r, inst), launchTags(r)
	step := newStep(StepLaunch, r, inst)
	step.Launch = spec

	return step
}

// launchSpecLocked says what to launch the instance from, as the group is
// configured now. It returns nil if the launch configuration is gone.
func (m *MemoryStorage) launchSpecLocked(r *groupRecord, inst *instance) *LaunchSpec {
	group := r.launching()
	inst.Generation = r.Generation

	// A cancelled refresh no longer launches its desired configuration, so what
	// launches meanwhile replaces nothing.
	if refresh := r.activeRefresh(); refresh != nil && refresh.Status == refreshCancelling && refresh.Target != nil && refresh.RollbackDetails == nil {
		inst.Generation--
	}

	if template := templateOf(group); template != nil {
		launch := &TemplateLaunch{LaunchTemplate: *template}

		if group.MixedInstancesPolicy != nil {
			spot := inst.Spot
			launch.Spot = &spot
		}

		return &LaunchSpec{Template: launch, InstanceTypes: overridesOf(group)}
	}

	lc, ok := m.LaunchConfigurations[group.LaunchConfigurationName]
	if !ok {
		return nil
	}

	inst.LaunchConfigurationName = lc.LaunchConfigurationName

	return &LaunchSpec{LaunchConfiguration: clone(lc)}
}

// proceedPendingLocked registers a launched instance with the target groups,
// or settles one of the warm pool.
func (m *MemoryStorage) proceedPendingLocked(r *groupRecord, inst *instance) *Step {
	switch {
	case inst.Warm && r.WarmPool != nil && r.WarmPool.PoolState == poolStopped:
		return newStep(StepStop, r, inst)
	case inst.Warm:
		m.enterWarmLocked(r, inst, phaseRunning)
	case len(r.Group.TargetGroupARNs) > 0 && !r.suspended(processAddToLoadBalancer):
		step := newStep(StepRegister, r, inst)
		step.TargetGroupARNs = r.Group.TargetGroupARNs

		return step
	default:
		m.enterServiceLocked(r, inst)
	}

	return nil
}

// deregisterStepLocked takes a leaving instance out of the target groups
// before the terminating hooks run.
func (m *MemoryStorage) deregisterStepLocked(r *groupRecord, inst *instance) *Step {
	if !inst.Warm && len(r.Group.TargetGroupARNs) > 0 {
		step := newStep(StepDeregister, r, inst)
		step.TargetGroupARNs = r.Group.TargetGroupARNs

		return step
	}

	m.enterLocked(r, inst, transitionTerminating)

	return nil
}

func (m *MemoryStorage) proceedTerminatingLocked(r *groupRecord, inst *instance) *Step {
	if !inst.Returning || r.WarmPool == nil || r.WarmPoolDeleting {
		return newStep(StepTerminate, r, inst)
	}

	if r.WarmPool.PoolState == poolStopped {
		return newStep(StepStop, r, inst)
	}

	m.enterWarmLocked(r, inst, phaseRunning)

	return nil
}

// FinishStep records the outcome of a step. It returns the ID of an instance
// that was launched for a group that no longer wants it, which the caller has
// to terminate.
func (m *MemoryStorage) FinishStep(_ context.Context, step *Step, result *StepResult) (orphan string) {
	m.mu.Lock()
	defer m.mu.Unlock()

	var inst *instance

	r, ok := m.GroupRecords[step.Group]
	if ok {
		inst = r.byKey(step.Key)
	}

	if inst == nil {
		if step.Kind == StepLaunch && result.Instance != nil {
			return result.Instance.ID
		}

		return ""
	}

	defer m.saveLocked()

	inst.busy = false
	// A request that changed the instance meanwhile wins over the step.
	if inst.revision == step.revision {
		m.applyStepLocked(r, inst, step, result)
	}

	return ""
}

func (m *MemoryStorage) applyStepLocked(r *groupRecord, inst *instance, step *Step, result *StepResult) {
	switch step.Kind {
	case StepLaunch:
		m.applyLaunchLocked(r, inst, result)
	case StepStart:
		m.applyStartLocked(r, inst, result)
	case StepRegister:
		m.enterServiceLocked(r, inst)
	case StepDeregister:
		m.enterLocked(r, inst, transitionTerminating)
	case StepStop:
		m.enterWarmLocked(r, inst, phaseStopped)
	case StepTerminate:
		m.applyTerminationLocked(r, inst, result)
	case StepDetach:
		m.endActivityLocked(r, inst, activitySuccessful, "")
		r.remove(inst)
	}
}

func (m *MemoryStorage) applyLaunchLocked(r *groupRecord, inst *instance, result *StepResult) {
	if result.Err != nil || result.Instance == nil {
		message := "kumo could not launch the instance"
		if result.Err != nil {
			message = result.Err.Error()
		}

		r.launchFailed(inst.kind(), m.now())
		m.stallLocked(r, message, inst)
		m.endActivityLocked(r, inst, activityFailed, message)
		r.remove(inst)

		return
	}

	delete(r.backoff, inst.kind())

	launched := result.Instance
	inst.ID = launched.ID
	inst.SubnetID = launched.SubnetID
	inst.AvailabilityZone = launched.AvailabilityZone
	inst.InstanceType = launched.InstanceType
	inst.LaunchTemplate, inst.Spot = launched.LaunchTemplate, launched.Spot
	inst.LaunchedAt = m.now()

	if activity := m.activityLocked(inst.ActivityID); activity != nil {
		activity.Description += ": " + inst.ID
		activity.Details = activityDetails(inst)
	}

	m.enterLocked(r, inst, transitionLaunching)
}

func (m *MemoryStorage) applyStartLocked(r *groupRecord, inst *instance, result *StepResult) {
	if result.Err != nil {
		m.endActivityLocked(r, inst, activityFailed, result.Err.Error())
		inst.HealthStatus = healthUnhealthy
		m.beginTerminationLocked(r, inst, m.becausef("an instance was taken out of service because it could not be started"))

		return
	}

	m.enterLocked(r, inst, transitionLaunching)
}

func (m *MemoryStorage) applyTerminationLocked(r *groupRecord, inst *instance, result *StepResult) {
	if result.Err != nil {
		m.endActivityLocked(r, inst, activityFailed, result.Err.Error())
		r.remove(inst)

		return
	}

	// The instance is on its way out, with the cause of its activity.
	m.finishTerminationLocked(r, inst, "")
}

// Observations lists the instances of the group whose EC2 state is to be
// checked.
func (m *MemoryStorage) Observations(_ context.Context, group string) []Observation {
	m.mu.Lock()
	defer m.mu.Unlock()

	r, ok := m.GroupRecords[group]
	if !ok {
		return nil
	}

	var out []Observation

	for _, inst := range r.Instances {
		if inst.ID != "" && !inst.busy && !inst.leaving() {
			out = append(out, Observation{Key: inst.Key, InstanceID: inst.ID, revision: inst.revision})
		}
	}

	return out
}

// ReportStates marks the instances EC2 no longer runs as unhealthy, unless the
// HealthCheck process is suspended.
func (m *MemoryStorage) ReportStates(_ context.Context, group string, observed []Observation) {
	m.mu.Lock()
	defer m.mu.Unlock()

	r, ok := m.GroupRecords[group]
	if !ok || r.suspended(processHealthCheck) {
		return
	}

	for i := range observed {
		inst := r.byKey(observed[i].Key)
		if inst == nil || inst.revision != observed[i].revision || inst.HealthStatus == healthUnhealthy {
			continue
		}

		if healthyState(inst, observed[i].State) {
			continue
		}

		inst.HealthStatus = healthUnhealthy
		inst.UnhealthyCause = m.becausef("an instance was taken out of service in response to an EC2 health check indicating it has been terminated or stopped")

		m.saveLocked()
	}
}

// healthyState reports whether the EC2 state is one the instance may be in.
func healthyState(inst *instance, state string) bool {
	switch state {
	case ec2Running, ec2Pending:
		return true
	case ec2Stopped:
		// The warm pool keeps its instances stopped, and starting one follows.
		return inst.Warm || inst.Phase == phasePending
	default:
		return false
	}
}
