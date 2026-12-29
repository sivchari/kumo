package autoscaling

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"time"
)

const (
	maxScheduledActions = 125
)

// PutScheduledAction creates or replaces a scheduled action.
func (m *MemoryStorage) PutScheduledAction(_ context.Context, group string, action *ScheduledAction) error {
	return m.withGroup(group, func(r *groupRecord) error {
		// Read once, so that a start time the checks accept is not past for
		// the first run.
		now := m.now()
		stored := clone(action)
		stored.AutoScalingGroupName = group

		if stored.StartTime == nil {
			stored.StartTime = stored.Time
		}

		previous := r.ScheduledActions[stored.ScheduledActionName]

		if err := checkScheduledAction(stored, previous, now); err != nil {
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
		r.NextRuns[stored.ScheduledActionName] = nextRun(stored, now)

		return nil
	})
}

// nextRun returns when a runs first at or after from, or the zero time if it
// never does. A recurring action runs at its start time too, and its end time
// is left to the caller.
func nextRun(a *ScheduledAction, from time.Time) time.Time {
	if a.StartTime != nil && !a.StartTime.Before(from) {
		return *a.StartTime
	}

	c, ok := parseRecurrence(a.Recurrence)
	if !ok {
		return time.Time{}
	}

	next, ok := c.next(from.In(zoneOf(a)))
	if !ok {
		return time.Time{}
	}

	return next.UTC()
}

// latestRun returns the last run of a between due, its first one not yet made,
// and now. A run at the end time or later does not happen.
func latestRun(a *ScheduledAction, due, now time.Time) (time.Time, bool) {
	until := now
	if a.EndTime != nil && !until.Before(*a.EndTime) {
		until = a.EndTime.Add(-time.Nanosecond)
	}

	if due.IsZero() || due.After(until) {
		return time.Time{}, false
	}

	if c, ok := parseRecurrence(a.Recurrence); ok {
		zone := zoneOf(a)
		if latest, ok := c.last(due.In(zone), until.In(zone)); ok {
			return latest.UTC(), true
		}
	}

	return due, true
}

// zoneOf returns the time zone the recurrence of a is in, UTC by default.
func zoneOf(a *ScheduledAction) *time.Location {
	zone, err := time.LoadLocation(a.TimeZone)
	if err != nil {
		return time.UTC
	}

	return zone
}

// scheduledRun is a run of a scheduled action that came due.
type scheduledRun struct {
	action *ScheduledAction
	at     time.Time
}

// runScheduledLocked makes the runs that came due since the last look at the
// group, in the order they were due, each action its latest one only. Runs that
// came due while ScheduledActions is suspended are dropped. An action with
// nothing left to run is deleted.
func (m *MemoryStorage) runScheduledLocked(r *groupRecord) {
	now := m.now()
	due := []scheduledRun{}
	changed := false

	for _, name := range slices.Sorted(maps.Keys(r.ScheduledActions)) {
		a := r.ScheduledActions[name]

		next, ok := r.NextRuns[name]
		if !ok {
			// Saved before kumo ran scheduled actions: what is past stays past.
			next = nextRun(a, now)
			r.NextRuns[name], changed = next, true
		}

		if at, ok := latestRun(a, next, now); ok {
			due = append(due, scheduledRun{action: a, at: at})
			next = time.Time{}

			if a.Recurrence != "" {
				next = nextRun(a, now.Add(time.Nanosecond))
			}

			r.NextRuns[name], changed = next, true
		}

		if (a.Recurrence == "" && next.IsZero()) || (a.EndTime != nil && !now.Before(*a.EndTime)) {
			delete(r.ScheduledActions, name)
			delete(r.NextRuns, name)

			changed = true
		}
	}

	if !r.suspended(processScheduledActions) {
		slices.SortStableFunc(due, func(a, b scheduledRun) int { return a.at.Compare(b.at) })

		for _, run := range due {
			applyScheduledLocked(r, run)
		}
	}

	if changed {
		m.saveLocked()
	}
}

// applyScheduledLocked sets the sizes the action names and keeps the desired
// capacity between the bounds. Sizes whose bounds would cross are not applied.
func applyScheduledLocked(r *groupRecord, run scheduledRun) {
	low, high, desired := r.Group.MinSize, r.Group.MaxSize, r.Group.DesiredCapacity
	assign(&low, run.action.MinSize)
	assign(&high, run.action.MaxSize)
	assign(&desired, run.action.DesiredCapacity)

	if low > high {
		return
	}

	desired = min(max(desired, low), high)
	if desired != r.Group.DesiredCapacity {
		r.Cause = fmt.Sprintf("At %s a scheduled action update of AutoScalingGroup constraints changing the desired capacity from %d to %d.",
			run.at.Format(time.RFC3339), r.Group.DesiredCapacity, desired)
	}

	r.Group.MinSize, r.Group.MaxSize, r.Group.DesiredCapacity = low, high, desired
}

// checkScheduledAction checks a scheduled action that replaces previous, which
// is nil for a new one.
func checkScheduledAction(a, previous *ScheduledAction, now time.Time) error {
	switch {
	case a.ScheduledActionName == "":
		return required("ScheduledActionName")
	case a.MinSize == nil && a.MaxSize == nil && a.DesiredCapacity == nil:
		return validationError("At least one of MinSize, MaxSize or DesiredCapacity is required")
	}

	if err := checkScheduledTimes(a, previous, now); err != nil {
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
func checkScheduledTimes(a, previous *ScheduledAction, now time.Time) error {
	switch {
	case a.StartTime == nil && a.Recurrence == "":
		return validationError("StartTime or Recurrence is required")
	case a.StartTime != nil && a.StartTime.Before(now) && !startedAlready(a, previous):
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
		delete(r.NextRuns, name)

		return nil
	})
}
