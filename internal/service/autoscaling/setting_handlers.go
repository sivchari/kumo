package autoscaling

import (
	"context"
	"fmt"
	"strings"
)

const (
	defaultNotificationsPageSize = 50
	maxNotificationsPageSize     = 100
)

type describeNotificationsResult struct {
	NotificationConfigurations []NotificationConfiguration `xml:"NotificationConfigurations>member"`
	NextToken                  string                      `xml:"NextToken,omitempty"`
}

func (s *Service) settingOperations() map[string]operation {
	return map[string]operation{
		"DeleteNotificationConfiguration":    handle(s.deleteNotification),
		"DescribeNotificationConfigurations": handle(s.describeNotifications),
		"DisableMetricsCollection":           handle(s.disableMetrics),
		"EnableMetricsCollection":            handle(s.enableMetrics),
		"PutNotificationConfiguration":       handle(s.putNotification),
		"ResumeProcesses":                    handle(s.resumeProcesses),
		"SuspendProcesses":                   handle(s.suspendProcesses),
	}
}

func (s *Service) setMetrics(ctx context.Context, req *MetricsCollectionRequest, enable bool) (any, error) {
	if err := requireNames(groupName(req.AutoScalingGroupName)); err != nil {
		return nil, err
	}

	if err := s.storage.SetMetrics(ctx, req.AutoScalingGroupName, req.Metrics, enable); err != nil {
		return nil, fmt.Errorf("failed to set metrics collection: %w", err)
	}

	return noResult{}, nil
}

func (s *Service) enableMetrics(ctx context.Context, req *MetricsCollectionRequest) (any, error) {
	if req.Granularity != granularityMinute {
		return nil, validationError("Granularity must be %s", granularityMinute)
	}

	return s.setMetrics(ctx, req, true)
}

func (s *Service) disableMetrics(ctx context.Context, req *MetricsCollectionRequest) (any, error) {
	return s.setMetrics(ctx, req, false)
}

func (s *Service) suspendProcesses(ctx context.Context, req *ScalingProcessesRequest) (any, error) {
	if err := requireNames(groupName(req.AutoScalingGroupName)); err != nil {
		return nil, err
	}

	if err := s.storage.SetProcesses(ctx, req.AutoScalingGroupName, req.ScalingProcesses, true); err != nil {
		return nil, fmt.Errorf("failed to suspend processes: %w", err)
	}

	return noResult{}, nil
}

func (s *Service) resumeProcesses(ctx context.Context, req *ScalingProcessesRequest) (any, error) {
	if err := requireNames(groupName(req.AutoScalingGroupName)); err != nil {
		return nil, err
	}

	if err := s.storage.SetProcesses(ctx, req.AutoScalingGroupName, req.ScalingProcesses, false); err != nil {
		return nil, fmt.Errorf("failed to resume processes: %w", err)
	}

	// What the suspension held back happens now.
	s.reconcile(ctx, req.AutoScalingGroupName)

	return noResult{}, nil
}

func (s *Service) putNotification(ctx context.Context, req *PutNotificationConfigurationRequest) (any, error) {
	if err := requireNames(groupName(req.AutoScalingGroupName), [2]string{"TopicARN", req.TopicARN}); err != nil {
		return nil, err
	}

	if !strings.HasPrefix(req.TopicARN, snsARNPrefix) {
		return nil, validationError("TopicARN must be the ARN of an SNS topic")
	}

	if _, err := s.storage.Group(ctx, req.AutoScalingGroupName); err != nil {
		return nil, fmt.Errorf("failed to read the group: %w", err)
	}

	if err := s.testTarget(ctx, req.AutoScalingGroupName, req.TopicARN); err != nil {
		return nil, err
	}

	if err := s.storage.PutNotificationConfiguration(ctx, req.AutoScalingGroupName, req.TopicARN, req.NotificationTypes); err != nil {
		return nil, fmt.Errorf("failed to put the notification configuration: %w", err)
	}

	return noResult{}, nil
}

func (s *Service) deleteNotification(ctx context.Context, req *DeleteNotificationConfigurationRequest) (any, error) {
	if err := requireNames(groupName(req.AutoScalingGroupName), [2]string{"TopicARN", req.TopicARN}); err != nil {
		return nil, err
	}

	if err := s.storage.DeleteNotificationConfiguration(ctx, req.AutoScalingGroupName, req.TopicARN); err != nil {
		return nil, fmt.Errorf("failed to delete the notification configuration: %w", err)
	}

	return noResult{}, nil
}

func (s *Service) describeNotifications(ctx context.Context, req *DescribeNotificationConfigurationsRequest) (any, error) {
	all, err := s.storage.DescribeNotificationConfigurations(ctx, req.AutoScalingGroupNames)
	if err != nil {
		return nil, fmt.Errorf("failed to list notification configurations: %w", err)
	}

	page, next, err := paginate(all, req.Page, defaultNotificationsPageSize, maxNotificationsPageSize)
	if err != nil {
		return nil, err
	}

	return &describeNotificationsResult{NotificationConfigurations: page, NextToken: next}, nil
}
