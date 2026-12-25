package autoscaling

import (
	"context"
	"slices"
)

const maxTargetGroupsPerCall = 10

// metricTypes lists the group metrics Auto Scaling knows.
func metricTypes() []string {
	return []string{
		"GroupMinSize", "GroupMaxSize", "GroupDesiredCapacity", "GroupInServiceInstances",
		"GroupPendingInstances", "GroupStandbyInstances", "GroupTerminatingInstances", "GroupTotalInstances",
		"GroupInServiceCapacity", "GroupPendingCapacity", "GroupStandbyCapacity", "GroupTerminatingCapacity",
		"GroupTotalCapacity", "WarmPoolDesiredCapacity", "WarmPoolWarmedCapacity", "WarmPoolPendingCapacity",
		"WarmPoolTerminatingCapacity", "WarmPoolTotalCapacity", "GroupAndWarmPoolDesiredCapacity",
		"GroupAndWarmPoolTotalCapacity",
	}
}

// scalingProcessTypes lists the scaling processes that can be suspended.
func scalingProcessTypes() []string {
	return []string{
		processAZRebalance, processAddToLoadBalancer, processAlarmNotification, processHealthCheck,
		processInstanceRefresh, processLaunch, processReplaceUnhealthy, processScheduledActions,
		processTerminate,
	}
}

// notificationTypes lists the events a group can notify about.
func notificationTypes() []string {
	return []string{notifyLaunch, notifyLaunchError, notifyTerminate, notifyTerminateError, notifyTest}
}

// distinct returns the values without repeats, in the order each first appears.
func distinct(values []string) []string {
	out := make([]string, 0, len(values))

	for _, value := range values {
		if !slices.Contains(out, value) {
			out = append(out, value)
		}
	}

	return out
}

// chosen returns the requested values, or all of them if none is requested.
func chosen(requested, all []string) ([]string, error) {
	if len(requested) == 0 {
		return all, nil
	}

	for _, value := range requested {
		if !slices.Contains(all, value) {
			return nil, validationError("Invalid value: %s", value)
		}
	}

	return distinct(requested), nil
}

// SetMetrics enables or disables the collection of group metrics. kumo records
// the setting and publishes no metrics.
func (m *MemoryStorage) SetMetrics(_ context.Context, group string, metrics []string, enable bool) error {
	selected, err := chosen(metrics, metricTypes())
	if err != nil {
		return err
	}

	return m.withGroup(group, func(r *groupRecord) error {
		r.EnabledMetrics = slices.DeleteFunc(r.EnabledMetrics, func(metric string) bool { return slices.Contains(selected, metric) })
		if enable {
			r.EnabledMetrics = append(r.EnabledMetrics, selected...)
		}

		slices.Sort(r.EnabledMetrics)
		r.EnabledMetrics = slices.Compact(r.EnabledMetrics)

		return nil
	})
}

// SetProcesses suspends or resumes scaling processes, all of them if none is
// named.
func (m *MemoryStorage) SetProcesses(_ context.Context, group string, processes []string, suspend bool) error {
	selected, err := chosen(processes, scalingProcessTypes())
	if err != nil {
		return err
	}

	return m.withGroup(group, func(r *groupRecord) error {
		// No request may have come while the refresh was paused, so this is the
		// last chance to restart its clock before the pause ends.
		pauseClock(r, r.activeRefresh())

		for _, process := range selected {
			switch {
			case !suspend:
				delete(r.Suspended, process)
			case !r.suspended(process):
				r.Suspended[process] = m.now()
			}
		}

		return nil
	})
}

// PutNotificationConfiguration sets the events of a group sent to a topic.
func (m *MemoryStorage) PutNotificationConfiguration(_ context.Context, group, topic string, types []string) error {
	if len(types) == 0 {
		return required("NotificationTypes")
	}

	selected, err := chosen(types, notificationTypes())
	if err != nil {
		return err
	}

	return m.withGroup(group, func(r *groupRecord) error {
		r.Notifications = withoutTopic(r.Notifications, topic)
		for _, kind := range selected {
			r.Notifications = append(r.Notifications, NotificationConfiguration{
				AutoScalingGroupName: group,
				TopicARN:             topic,
				NotificationType:     kind,
			})
		}

		return nil
	})
}

func withoutTopic(configs []NotificationConfiguration, topic string) []NotificationConfiguration {
	return slices.DeleteFunc(configs, func(c NotificationConfiguration) bool { return c.TopicARN == topic })
}

// DeleteNotificationConfiguration stops notifying a topic.
func (m *MemoryStorage) DeleteNotificationConfiguration(_ context.Context, group, topic string) error {
	return m.withGroup(group, func(r *groupRecord) error {
		n := len(r.Notifications)
		r.Notifications = withoutTopic(r.Notifications, topic)

		if len(r.Notifications) == n {
			return validationError("Notification Topic %s doesn't exist for AutoScalingGroup %s", topic, group)
		}

		return nil
	})
}

// DescribeNotificationConfigurations returns the notification configurations
// of the named groups, or of all of them.
func (m *MemoryStorage) DescribeNotificationConfigurations(_ context.Context, groups []string) ([]NotificationConfiguration, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	out := []NotificationConfiguration{}

	for _, name := range m.groupNamesLocked() {
		if len(groups) == 0 || slices.Contains(groups, name) {
			out = append(out, m.GroupRecords[name].Notifications...)
		}
	}

	return out, nil
}

// AttachTargetGroups attaches target groups to a group.
func (m *MemoryStorage) AttachTargetGroups(_ context.Context, group string, arns []string) error {
	if len(arns) > maxTargetGroupsPerCall {
		return validationError("You can attach at most %d target groups at a time", maxTargetGroupsPerCall)
	}

	return m.withGroup(group, func(r *groupRecord) error {
		for _, arn := range arns {
			if !slices.Contains(r.Group.TargetGroupARNs, arn) {
				r.Group.TargetGroupARNs = append(r.Group.TargetGroupARNs, arn)
			}
		}

		return nil
	})
}

// DetachTargetGroups detaches target groups from a group and returns the
// instances to deregister from them.
func (m *MemoryStorage) DetachTargetGroups(_ context.Context, group string, arns []string) ([]string, error) {
	var instances []string

	err := m.withGroup(group, func(r *groupRecord) error {
		for _, arn := range arns {
			if !slices.Contains(r.Group.TargetGroupARNs, arn) {
				return validationError("Trying to remove Load Balancers that are not part of the group.")
			}
		}

		r.Group.TargetGroupARNs = slices.DeleteFunc(slices.Clone(r.Group.TargetGroupARNs),
			func(arn string) bool { return slices.Contains(arns, arn) })

		for _, inst := range r.Instances {
			if inst.ID != "" && !inst.Warm {
				instances = append(instances, inst.ID)
			}
		}

		return nil
	})

	return instances, err
}
