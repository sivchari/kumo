package autoscaling

import (
	"context"
	"maps"
	"slices"
	"time"
)

const (
	maxScheduledActions = 125
)

// PutScheduledAction creates or replaces a scheduled action. kumo stores
// scheduled actions and never runs them.
func (m *MemoryStorage) PutScheduledAction(_ context.Context, group string, action *ScheduledAction) error {
	return m.withGroup(group, func(r *groupRecord) error {
		stored := clone(action)
		stored.AutoScalingGroupName = group

		if stored.StartTime == nil {
			stored.StartTime = stored.Time
		}

		previous := r.ScheduledActions[stored.ScheduledActionName]

		if err := m.checkScheduledAction(stored, previous); err != nil {
			return err
		}

		stored.Time = stored.StartTime

		switch {
		case previous != nil:
			stored.ScheduledActionARN = previous.ScheduledActionARN
		case len(r.ScheduledActions) >= maxScheduledActions:
			return newError(codeLimitExceeded, "A group holds at most %d scheduled actions", maxScheduledActions)
		default:
			stored.ScheduledActionARN = m.arn("scheduledUpdateGroupAction:" + newID() + ":autoScalingGroupName/" + group + ":scheduledActionName/" + stored.ScheduledActionName)
		}

		r.ScheduledActions[stored.ScheduledActionName] = stored

		return nil
	})
}

// checkScheduledAction checks a scheduled action that replaces previous, which
// is nil for a new one.
func (m *MemoryStorage) checkScheduledAction(a, previous *ScheduledAction) error {
	switch {
	case a.ScheduledActionName == "":
		return required("ScheduledActionName")
	case a.MinSize == nil && a.MaxSize == nil && a.DesiredCapacity == nil:
		return validationError("At least one of MinSize, MaxSize or DesiredCapacity is required")
	}

	if err := m.checkScheduledTimes(a, previous); err != nil {
		return err
	}

	return checkScheduledSizes(a)
}

// startedAlready reports whether a resends the start time of a recurring
// schedule, as Terraform does on every update, to the second it formats.
func startedAlready(a, previous *ScheduledAction) bool {
	return a.Recurrence != "" && previous != nil && previous.StartTime != nil &&
		previous.StartTime.Truncate(time.Second).Equal(a.StartTime.Truncate(time.Second))
}

// checkScheduledTimes checks when a scheduled action is to run.
func (m *MemoryStorage) checkScheduledTimes(a, previous *ScheduledAction) error {
	switch {
	case a.StartTime == nil && a.Recurrence == "":
		return validationError("StartTime or Recurrence is required")
	case a.StartTime != nil && a.StartTime.Before(m.now()) && !startedAlready(a, previous):
		return validationError("Given start time is in the past")
	case a.EndTime != nil && a.StartTime != nil && !a.EndTime.After(*a.StartTime):
		return validationError("EndTime must be after StartTime")
	case a.Recurrence != "" && !validRecurrence(a.Recurrence):
		return validationError("Invalid Recurrence: %s is not a cron expression of minute, hour, day of month, month and day of week", a.Recurrence)
	}

	if a.TimeZone != "" {
		if _, err := time.LoadLocation(a.TimeZone); err != nil {
			return validationError("Invalid TimeZone: %s", a.TimeZone)
		}
	}

	return nil
}

func checkScheduledSizes(a *ScheduledAction) error {
	for _, size := range []*int{a.MinSize, a.MaxSize, a.DesiredCapacity} {
		if size != nil && *size < 0 {
			return validationError("Sizes must not be negative")
		}
	}

	low, high := a.MinSize, a.MaxSize
	desired := a.DesiredCapacity

	if low != nil && high != nil && *low > *high {
		return validationError("MinSize must not be greater than MaxSize")
	}

	if desired != nil && ((low != nil && *desired < *low) || (high != nil && *desired > *high)) {
		return validationError("DesiredCapacity must be between MinSize and MaxSize")
	}

	return nil
}

// DescribeScheduledActions returns the scheduled actions the request selects,
// ordered by group and name. The time range is ignored when names are given.
func (m *MemoryStorage) DescribeScheduledActions(_ context.Context, req *DescribeScheduledActionsRequest) ([]*ScheduledAction, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	out := []*ScheduledAction{}

	for _, group := range m.groupNamesLocked() {
		if req.AutoScalingGroupName != "" && group != req.AutoScalingGroupName {
			continue
		}

		actions := m.GroupRecords[group].ScheduledActions

		for _, name := range slices.Sorted(maps.Keys(actions)) {
			if scheduledActionSelected(actions[name], req) {
				out = append(out, clone(actions[name]))
			}
		}
	}

	return out, nil
}

func scheduledActionSelected(a *ScheduledAction, req *DescribeScheduledActionsRequest) bool {
	if len(req.ScheduledActionNames) > 0 {
		return slices.Contains(req.ScheduledActionNames, a.ScheduledActionName)
	}

	if a.StartTime == nil {
		return true
	}

	return (req.StartTime == nil || !a.StartTime.Before(*req.StartTime)) &&
		(req.EndTime == nil || !a.StartTime.After(*req.EndTime))
}

// DeleteScheduledAction deletes a scheduled action.
func (m *MemoryStorage) DeleteScheduledAction(_ context.Context, group, name string) error {
	return m.withGroup(group, func(r *groupRecord) error {
		if _, ok := r.ScheduledActions[name]; !ok {
			return validationError("Scheduled action name not found - Scheduled action %s not found", name)
		}

		delete(r.ScheduledActions, name)

		return nil
	})
}
