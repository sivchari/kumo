package autoscaling

import (
	"time"

	"github.com/sivchari/kumo/internal/service"
)

// Lifecycle transitions a hook can wait on.
const (
	transitionLaunching   = "autoscaling:EC2_INSTANCE_LAUNCHING"
	transitionTerminating = "autoscaling:EC2_INSTANCE_TERMINATING"
)

// Results of a lifecycle action.
const (
	resultContinue = "CONTINUE"
	resultAbandon  = "ABANDON"
)

// Places an instance moves between, as lifecycle notifications name them.
const (
	placeEC2      = "EC2"
	placeGroup    = "AutoScalingGroup"
	placeWarmPool = "WarmPool"
)

// enterLocked moves the instance into the wait of the hooks of the transition,
// or past it if there are none.
func (m *MemoryStorage) enterLocked(r *groupRecord, inst *instance, transition string) {
	wait, proceed := phasePendingWait, phasePendingProceed
	if transition == transitionTerminating {
		wait, proceed = phaseTerminatingWait, phaseTerminatingProceed
	}

	inst.Actions = nil

	for name, hook := range r.Hooks {
		if hook.LifecycleTransition != transition || inst.Skip {
			continue
		}

		now := m.now()
		action := &lifecycleAction{
			Token:            newID(),
			DefaultResult:    hook.DefaultResult,
			HeartbeatTimeout: hook.HeartbeatTimeout,
			Deadline:         now.Add(time.Duration(hook.HeartbeatTimeout) * time.Second),
			GlobalDeadline:   now.Add(time.Duration(hook.GlobalTimeout) * time.Second),
		}

		if inst.Actions == nil {
			inst.Actions = map[string]*lifecycleAction{}
		}

		inst.Actions[name] = action
		m.queueHookNotificationLocked(r, inst, hook, action)
	}

	if inst.Actions == nil {
		inst.setPhase(proceed)

		return
	}

	inst.setPhase(wait)
	m.waitActivityLocked(inst)
}

func movementOf(inst *instance, transition string) (origin, destination string) {
	switch {
	case transition == transitionLaunching && inst.Warm:
		return placeEC2, placeWarmPool
	case transition == transitionLaunching:
		return placeEC2, placeGroup
	case inst.Returning:
		return placeGroup, placeWarmPool
	case inst.Warm:
		return placeWarmPool, placeEC2
	default:
		return placeGroup, placeEC2
	}
}

func (m *MemoryStorage) queueHookNotificationLocked(r *groupRecord, inst *instance, hook *LifecycleHook, action *lifecycleAction) {
	if hook.NotificationTargetARN == "" {
		return
	}

	origin, destination := movementOf(inst, hook.LifecycleTransition)

	m.queueLocked(hook.NotificationTargetARN, "Auto Scaling: lifecycle action for "+inst.ID, map[string]any{
		"LifecycleActionToken": action.Token,
		memberAccountID:        service.AccountID(),
		memberGroupName:        r.Group.AutoScalingGroupName,
		memberHookName:         hook.LifecycleHookName,
		"LifecycleTransition":  hook.LifecycleTransition,
		"NotificationMetadata": hook.NotificationMetadata,
		"EC2InstanceId":        inst.ID,
		"Origin":               origin,
		"Destination":          destination,
	})
}

// settleActionLocked applies the result of the lifecycle action of one hook.
// Abandoning a launch terminates the instance; abandoning a termination lets
// it proceed at once.
func (m *MemoryStorage) settleActionLocked(r *groupRecord, inst *instance, hook, result string) {
	delete(inst.Actions, hook)

	switch {
	case inst.Phase == phasePendingWait && result == resultAbandon:
		m.stallLocked(r, "An instance was abandoned by a lifecycle action.", inst)
		m.endActivityLocked(r, inst, activityFailed, "Instance failed to complete user's Lifecycle Action: the action was abandoned")
		m.beginTerminationLocked(r, inst, m.becausef("an instance was taken out of service because a lifecycle action was abandoned"))
	case inst.Phase == phaseTerminatingWait && result == resultAbandon:
		inst.Actions = nil
		inst.setPhase(phaseTerminatingProceed)
	case len(inst.Actions) > 0:
	case inst.Phase == phasePendingWait:
		inst.setPhase(phasePendingProceed)
	case inst.Phase == phaseTerminatingWait:
		inst.setPhase(phaseTerminatingProceed)
	}
}

// expireActionsLocked applies the default result of every lifecycle action
// whose heartbeat timeout has passed.
func (m *MemoryStorage) expireActionsLocked(r *groupRecord) {
	now := m.now()

	for _, inst := range r.Instances {
		for hook, action := range inst.Actions {
			if !now.Before(action.Deadline) {
				m.settleActionLocked(r, inst, hook, action.DefaultResult)
			}
		}
	}
}

// beginTerminationLocked starts taking the instance out of the group or its
// warm pool.
func (m *MemoryStorage) beginTerminationLocked(r *groupRecord, inst *instance, cause string) *Activity {
	inst.Actions = nil
	// Started again from the warm pool, it is not launching for a rebalance.
	inst.Returning, inst.Rebalance = false, false
	inst.setPhase(phaseTerminating)

	return m.startActivityLocked(r, inst, describeTerminate, cause)
}

// finishTerminationLocked removes a terminated instance. The cause is that of
// the activity it gets if it was not on its way out already.
func (m *MemoryStorage) finishTerminationLocked(r *groupRecord, inst *instance, cause string) {
	if !inst.leaving() {
		m.startActivityLocked(r, inst, describeTerminate, cause)
	}

	m.endActivityLocked(r, inst, activitySuccessful, "")
	r.remove(inst)
}

// enterServiceLocked puts a launched instance in service.
func (m *MemoryStorage) enterServiceLocked(r *groupRecord, inst *instance) {
	inst.InServiceAt = m.now()
	inst.InFlight = false
	inst.setPhase(phaseInService)
	m.endActivityLocked(r, inst, activitySuccessful, "")
}

// enterWarmLocked settles an instance of the warm pool.
func (m *MemoryStorage) enterWarmLocked(r *groupRecord, inst *instance, phase string) {
	inst.Returning, inst.InFlight = false, false
	inst.Warm = true
	inst.setPhase(phase)
	m.endActivityLocked(r, inst, activitySuccessful, "")
}
