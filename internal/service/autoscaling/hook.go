package autoscaling

import (
	"context"
	"maps"
	"regexp"
	"slices"
	"time"
)

// Lifecycle hook limits, in seconds where they are durations.
const (
	maxHooksPerGroup        = 50
	maxHookNameLength       = 255
	defaultHeartbeatTimeout = 3600
	minHeartbeatTimeout     = 30
	maxHeartbeatTimeout     = 7200
	maxGlobalTimeout        = 172800
	heartbeatsPerAction     = 100
)

var hookNamePattern = regexp.MustCompile(`^[A-Za-z0-9\-_/]+$`)

// putHookLocked creates or updates a hook of the group. Members the request
// leaves out keep their value.
func (m *MemoryStorage) putHookLocked(r *groupRecord, spec *LifecycleHookSpecification) error {
	name := spec.LifecycleHookName
	if len(name) > maxHookNameLength || !hookNamePattern.MatchString(name) {
		return validationError("Invalid LifecycleHookName: %s", name)
	}

	hook := &LifecycleHook{
		LifecycleHookName:    name,
		AutoScalingGroupName: r.Group.AutoScalingGroupName,
		HeartbeatTimeout:     defaultHeartbeatTimeout,
		DefaultResult:        resultAbandon,
	}

	previous, exists := r.Hooks[name]
	if exists {
		hook = clone(previous)
	} else if len(r.Hooks) >= maxHooksPerGroup {
		return newError(codeLimitExceeded, "A group holds at most %d lifecycle hooks", maxHooksPerGroup)
	}

	applyHookSpecification(hook, spec)

	if err := checkHook(hook); err != nil {
		return err
	}

	hook.GlobalTimeout = min(maxGlobalTimeout, heartbeatsPerAction*hook.HeartbeatTimeout)
	r.Hooks[name] = hook

	return nil
}

func applyHookSpecification(hook *LifecycleHook, spec *LifecycleHookSpecification) {
	assignSet(&hook.LifecycleTransition, spec.LifecycleTransition)
	assignSet(&hook.RoleARN, spec.RoleARN)
	assignSet(&hook.DefaultResult, spec.DefaultResult)
	assign(&hook.NotificationTargetARN, spec.NotificationTargetARN)
	assign(&hook.NotificationMetadata, spec.NotificationMetadata)
	assign(&hook.HeartbeatTimeout, spec.HeartbeatTimeout)
}

func checkHook(hook *LifecycleHook) error {
	switch {
	case hook.LifecycleTransition != transitionLaunching && hook.LifecycleTransition != transitionTerminating:
		return validationError("LifecycleTransition must be %s or %s", transitionLaunching, transitionTerminating)
	case hook.DefaultResult != resultContinue && hook.DefaultResult != resultAbandon:
		return validationError("DefaultResult must be %s or %s", resultContinue, resultAbandon)
	case hook.HeartbeatTimeout < minHeartbeatTimeout || hook.HeartbeatTimeout > maxHeartbeatTimeout:
		return validationError("HeartbeatTimeout must be between %d and %d", minHeartbeatTimeout, maxHeartbeatTimeout)
	default:
		return nil
	}
}

// PutLifecycleHook creates or updates a lifecycle hook.
func (m *MemoryStorage) PutLifecycleHook(_ context.Context, group string, spec *LifecycleHookSpecification) error {
	return m.withGroup(group, func(r *groupRecord) error {
		return m.putHookLocked(r, spec)
	})
}

// DescribeLifecycleHooks returns the named hooks of a group, or all of them.
func (m *MemoryStorage) DescribeLifecycleHooks(_ context.Context, group string, names []string) ([]*LifecycleHook, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	r, ok := m.GroupRecords[group]
	if !ok {
		return nil, groupNotFound(group)
	}

	out := []*LifecycleHook{}

	for _, name := range slices.Sorted(maps.Keys(r.Hooks)) {
		if len(names) == 0 || slices.Contains(names, name) {
			out = append(out, clone(r.Hooks[name]))
		}
	}

	return out, nil
}

// DeleteLifecycleHook deletes a hook, completing the actions waiting on it:
// launches are abandoned and terminations continue.
func (m *MemoryStorage) DeleteLifecycleHook(_ context.Context, group, name string) error {
	return m.withGroup(group, func(r *groupRecord) error {
		if _, ok := r.Hooks[name]; !ok {
			return validationError("No Lifecycle Hook found with name %s", name)
		}

		delete(r.Hooks, name)

		for _, inst := range slices.Clone(r.Instances) {
			if inst.Actions[name] == nil {
				continue
			}

			result := resultContinue
			if inst.Phase == phasePendingWait {
				result = resultAbandon
			}

			m.settleActionLocked(r, inst, name, result)
		}

		return nil
	})
}

// actionLocked returns the instance waiting on the hook that the request
// identifies.
func actionLocked(r *groupRecord, req *LifecycleActionRequest) (*instance, *lifecycleAction, error) {
	if req.LifecycleHookName == "" {
		return nil, nil, required("LifecycleHookName")
	}

	if req.InstanceID == "" && req.LifecycleActionToken == "" {
		return nil, nil, required("InstanceId or LifecycleActionToken")
	}

	for _, inst := range r.Instances {
		action := inst.Actions[req.LifecycleHookName]
		if action == nil ||
			(req.InstanceID != "" && inst.ID != req.InstanceID) ||
			(req.LifecycleActionToken != "" && action.Token != req.LifecycleActionToken) {
			continue
		}

		return inst, action, nil
	}

	if req.LifecycleActionToken != "" {
		return nil, nil, validationError("No active Lifecycle Action found with token %s", req.LifecycleActionToken)
	}

	return nil, nil, validationError("No active Lifecycle Action found with instance ID %s", req.InstanceID)
}

// CompleteLifecycleAction completes the wait of an instance on a hook.
func (m *MemoryStorage) CompleteLifecycleAction(_ context.Context, req *LifecycleActionRequest) error {
	if req.LifecycleActionResult != resultContinue && req.LifecycleActionResult != resultAbandon {
		return validationError("LifecycleActionResult must be %s or %s", resultContinue, resultAbandon)
	}

	return m.withGroup(req.AutoScalingGroupName, func(r *groupRecord) error {
		m.expireActionsLocked(r)

		inst, _, err := actionLocked(r, req)
		if err != nil {
			return err
		}

		m.settleActionLocked(r, inst, req.LifecycleHookName, req.LifecycleActionResult)

		return nil
	})
}

// RecordLifecycleActionHeartbeat restarts the heartbeat timeout of a waiting
// instance, up to its global timeout.
func (m *MemoryStorage) RecordLifecycleActionHeartbeat(_ context.Context, req *LifecycleActionRequest) error {
	return m.withGroup(req.AutoScalingGroupName, func(r *groupRecord) error {
		m.expireActionsLocked(r)

		_, action, err := actionLocked(r, req)
		if err != nil {
			return err
		}

		action.Deadline = m.now().Add(time.Duration(action.HeartbeatTimeout) * time.Second)
		if action.Deadline.After(action.GlobalDeadline) {
			action.Deadline = action.GlobalDeadline
		}

		return nil
	})
}
