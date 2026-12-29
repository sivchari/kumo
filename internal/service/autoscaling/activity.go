package autoscaling

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/sivchari/kumo/internal/service"
)

// Status codes of a scaling activity.
const (
	activityInProgress = "InProgress"
	activityWaiting    = "MidLifecycleAction"
	activitySuccessful = "Successful"
	activityFailed     = "Failed"
	activityCancelled  = "Cancelled"
)

// Notification types of a group.
const (
	notifyLaunch         = "autoscaling:EC2_INSTANCE_LAUNCH"
	notifyLaunchError    = "autoscaling:EC2_INSTANCE_LAUNCH_ERROR"
	notifyTerminate      = "autoscaling:EC2_INSTANCE_TERMINATE"
	notifyTerminateError = "autoscaling:EC2_INSTANCE_TERMINATE_ERROR"
	notifyTest           = "autoscaling:TEST_NOTIFICATION"
)

const (
	describeLaunch     = "Launching a new EC2 instance"
	describeTerminate  = "Terminating EC2 instance"
	describeDetach     = "Detaching EC2 instance"
	describeAttach     = "Attaching an existing EC2 instance"
	describeWarmLaunch = "Launching a new EC2 instance into warm pool"

	// Member names of notifications.
	memberAccountID   = "AccountId"
	memberGroupName   = "AutoScalingGroupName"
	memberHookName    = "LifecycleHookName"
	groupStateDeleted = "Deleted"
	maxActivities     = 1000
	progressDone      = 100
	progressWaiting   = 50
	progressStarted   = 30
)

// startActivityLocked records a new activity of the instance. An instance has
// one activity at a time, so one still unfinished is cancelled: the instance
// is leaving before it got there.
func (m *MemoryStorage) startActivityLocked(r *groupRecord, inst *instance, description, cause string) *Activity {
	now := m.now()

	m.endActivityLocked(r, inst, activityCancelled, "")

	if inst.ID != "" {
		description += ": " + inst.ID
	}

	activity := &Activity{
		ActivityID:           newID(),
		AutoScalingGroupName: r.Group.AutoScalingGroupName,
		AutoScalingGroupARN:  r.Group.AutoScalingGroupARN,
		Description:          description,
		Cause:                cause,
		StartTime:            now,
		StatusCode:           activityInProgress,
		Progress:             progressStarted,
		Details:              activityDetails(inst),
	}
	inst.ActivityID = activity.ActivityID

	m.Activities = append(m.Activities, activity)
	if extra := len(m.Activities) - maxActivities; extra > 0 {
		m.Activities = slices.Delete(m.Activities, 0, extra)
	}

	return activity
}

func activityDetails(inst *instance) string {
	details := map[string]string{"Availability Zone": inst.AvailabilityZone}
	if inst.SubnetID != "" {
		details["Subnet ID"] = inst.SubnetID
	}

	data, err := json.Marshal(details)
	if err != nil {
		return ""
	}

	return string(data)
}

func (m *MemoryStorage) activityLocked(id string) *Activity {
	for _, activity := range m.Activities {
		if activity.ActivityID == id {
			return activity
		}
	}

	return nil
}

func (m *MemoryStorage) waitActivityLocked(inst *instance) {
	if activity := m.activityLocked(inst.ActivityID); activity != nil && activity.EndTime == nil {
		activity.StatusCode = activityWaiting
		activity.Progress = progressWaiting
	}
}

// endActivityLocked finishes the activity of the instance and queues the
// notification of the group for it.
func (m *MemoryStorage) endActivityLocked(r *groupRecord, inst *instance, status, message string) {
	activity := m.activityLocked(inst.ActivityID)
	if activity == nil || activity.EndTime != nil {
		return
	}

	now := m.now()
	activity.EndTime = &now
	activity.StatusCode = status
	activity.StatusMessage = message
	activity.Progress = progressDone
	activity.Details = activityDetails(inst)

	if inst.ID != "" && !strings.Contains(activity.Description, inst.ID) {
		activity.Description += ": " + inst.ID
	}

	m.queueActivityNotificationLocked(r, inst, activity)
}

// endUnfinishedLocked cancels the activity of a launch a restart interrupted.
func (m *MemoryStorage) endUnfinishedLocked(inst *instance) {
	activity := m.activityLocked(inst.ActivityID)
	if activity == nil || activity.EndTime != nil {
		return
	}

	now := m.now()
	activity.EndTime = &now
	activity.StatusCode = activityCancelled
	activity.Progress = progressDone
}

func notificationTypeOf(activity *Activity) string {
	failed := activity.StatusCode == activityFailed

	switch {
	case activity.StatusCode == activityCancelled:
		return ""
	case strings.HasPrefix(activity.Description, describeTerminate) && failed:
		return notifyTerminateError
	case strings.HasPrefix(activity.Description, describeTerminate):
		return notifyTerminate
	case strings.HasPrefix(activity.Description, describeLaunch) && failed:
		return notifyLaunchError
	case strings.HasPrefix(activity.Description, describeLaunch):
		return notifyLaunch
	default:
		return ""
	}
}

func (m *MemoryStorage) queueActivityNotificationLocked(r *groupRecord, inst *instance, activity *Activity) {
	kind := notificationTypeOf(activity)

	for _, config := range r.Notifications {
		if config.NotificationType != kind {
			continue
		}

		m.queueLocked(config.TopicARN, "Auto Scaling: "+activity.Description, map[string]any{
			"Event":               kind,
			memberAccountID:       service.AccountID(),
			memberGroupName:       activity.AutoScalingGroupName,
			"AutoScalingGroupARN": activity.AutoScalingGroupARN,
			"ActivityId":          activity.ActivityID,
			"Description":         activity.Description,
			"Cause":               activity.Cause,
			"StartTime":           activity.StartTime,
			"EndTime":             activity.EndTime,
			"StatusCode":          activity.StatusCode,
			"StatusMessage":       activity.StatusMessage,
			"Progress":            activity.Progress,
			"EC2InstanceId":       inst.ID,
			"Details":             json.RawMessage(activity.Details),
		})
	}
}

// queueLocked adds a message carrying the common members of an Auto Scaling
// notification.
func (m *MemoryStorage) queueLocked(targetARN, subject string, members map[string]any) {
	members["Service"] = "AWS Auto Scaling"
	members["Time"] = m.now()
	members["RequestId"] = newID()

	body, err := json.Marshal(members)
	if err != nil {
		return
	}

	m.messages = append(m.messages, Message{TargetARN: targetARN, Subject: subject, Body: string(body)})
}

// TakeMessages returns the queued notifications and forgets them.
func (m *MemoryStorage) TakeMessages(_ context.Context) []Message {
	m.mu.Lock()
	defer m.mu.Unlock()

	messages := m.messages
	m.messages = nil

	return messages
}

// closeActivitiesLocked marks the activities of a deleted group.
func (m *MemoryStorage) closeActivitiesLocked(group string) {
	now := m.now()

	for _, activity := range m.Activities {
		if activity.AutoScalingGroupName != group || activity.AutoScalingGroupState == groupStateDeleted {
			continue
		}

		activity.AutoScalingGroupState = groupStateDeleted

		if activity.EndTime == nil {
			activity.EndTime = &now
			activity.StatusCode = activityCancelled
			activity.Progress = progressDone
		}
	}
}

// Filter names of DescribeScalingActivities.
const (
	filterStartTimeLower = "StartTimeLowerBound"
	filterStartTimeUpper = "StartTimeUpperBound"
	filterStatus         = "Status"
)

// DescribeScalingActivities returns the activities the request selects, newest
// first.
func (m *MemoryStorage) DescribeScalingActivities(_ context.Context, req *DescribeScalingActivitiesRequest) ([]*Activity, error) {
	match, err := activityFilter(req)
	if err != nil {
		return nil, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if name := req.AutoScalingGroupName; name != "" && !req.IncludeDeletedGroups {
		if _, ok := m.GroupRecords[name]; !ok {
			return nil, groupNotFound(name)
		}
	}

	out := []*Activity{}
	oldest := m.now().Add(-activityHistory)

	for i := len(m.Activities) - 1; i >= 0; i-- {
		if !m.Activities[i].StartTime.Before(oldest) && match(m.Activities[i]) {
			out = append(out, clone(m.Activities[i]))
		}
	}

	return out, nil
}
