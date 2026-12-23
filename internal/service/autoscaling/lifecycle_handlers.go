package autoscaling

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/sivchari/kumo/internal/service"
)

const (
	snsARNPrefix = "arn:aws:sns:"
	sqsARNPrefix = "arn:aws:sqs:"
)

type describeLifecycleHooksResult struct {
	LifecycleHooks []*LifecycleHook `xml:"LifecycleHooks>member"`
}

type describeWarmPoolResult struct {
	WarmPoolConfiguration *WarmPoolView   `xml:"WarmPoolConfiguration,omitempty"`
	Instances             []GroupInstance `xml:"Instances>member"`
	NextToken             string          `xml:"NextToken,omitempty"`
}

func (s *Service) lifecycleOperations() map[string]operation {
	return map[string]operation{
		"CompleteLifecycleAction":        handle(s.completeLifecycleAction),
		"DeleteLifecycleHook":            handle(s.deleteLifecycleHook),
		"DeleteWarmPool":                 handle(s.deleteWarmPool),
		"DescribeLifecycleHooks":         handle(s.describeLifecycleHooks),
		"DescribeWarmPool":               handle(s.describeWarmPool),
		"PutLifecycleHook":               handle(s.putLifecycleHook),
		"PutWarmPool":                    handle(s.putWarmPool),
		"RecordLifecycleActionHeartbeat": handle(s.recordHeartbeat),
	}
}

// testTarget publishes the test notification AWS sends to a new notification
// target, which fails for a target that does not exist.
func (s *Service) testTarget(ctx context.Context, group, target string) error {
	body, err := json.Marshal(map[string]string{
		memberAccountID: service.AccountID(),
		memberGroupName: group,
		"Event":         notifyTest,
		"Service":       "AWS Auto Scaling",
	})
	if err != nil {
		return fmt.Errorf("failed to encode the test notification: %w", err)
	}

	if err := s.notifier.Notify(ctx, target, "Auto Scaling: test notification", string(body)); err != nil {
		return validationError("Unable to publish test message to notification target %s. Please check your target and role configuration and try again.", target)
	}

	return nil
}

// testHookTarget checks the notification target a hook specification names.
func (s *Service) testHookTarget(ctx context.Context, group string, spec *LifecycleHookSpecification) error {
	if spec.NotificationTargetARN == nil || *spec.NotificationTargetARN == "" {
		return nil
	}

	target := *spec.NotificationTargetARN
	if !strings.HasPrefix(target, snsARNPrefix) && !strings.HasPrefix(target, sqsARNPrefix) {
		return validationError("kumo supports only SNS topics and SQS queues as notification targets")
	}

	return s.testTarget(ctx, group, target)
}

func (s *Service) putLifecycleHook(ctx context.Context, req *PutLifecycleHookRequest) (any, error) {
	if err := requireNames(groupName(req.AutoScalingGroupName), [2]string{memberHookName, req.LifecycleHookName}); err != nil {
		return nil, err
	}

	if _, err := s.storage.Group(ctx, req.AutoScalingGroupName); err != nil {
		return nil, fmt.Errorf("failed to read the group: %w", err)
	}

	if err := s.testHookTarget(ctx, req.AutoScalingGroupName, &req.LifecycleHookSpecification); err != nil {
		return nil, err
	}

	if err := s.storage.PutLifecycleHook(ctx, req.AutoScalingGroupName, &req.LifecycleHookSpecification); err != nil {
		return nil, fmt.Errorf("failed to put the lifecycle hook: %w", err)
	}

	return struct{}{}, nil
}

func (s *Service) describeLifecycleHooks(ctx context.Context, req *DescribeLifecycleHooksRequest) (any, error) {
	if err := requireNames(groupName(req.AutoScalingGroupName)); err != nil {
		return nil, err
	}

	hooks, err := s.storage.DescribeLifecycleHooks(ctx, req.AutoScalingGroupName, req.LifecycleHookNames)
	if err != nil {
		return nil, fmt.Errorf("failed to list lifecycle hooks: %w", err)
	}

	return &describeLifecycleHooksResult{LifecycleHooks: hooks}, nil
}

func (s *Service) deleteLifecycleHook(ctx context.Context, req *LifecycleHookNameRequest) (any, error) {
	if err := requireNames(groupName(req.AutoScalingGroupName), [2]string{memberHookName, req.LifecycleHookName}); err != nil {
		return nil, err
	}

	if err := s.storage.DeleteLifecycleHook(ctx, req.AutoScalingGroupName, req.LifecycleHookName); err != nil {
		return nil, fmt.Errorf("failed to delete the lifecycle hook: %w", err)
	}

	s.reconcile(ctx, req.AutoScalingGroupName)

	return struct{}{}, nil
}

func (s *Service) completeLifecycleAction(ctx context.Context, req *LifecycleActionRequest) (any, error) {
	if err := requireNames(groupName(req.AutoScalingGroupName)); err != nil {
		return nil, err
	}

	if err := s.storage.CompleteLifecycleAction(ctx, req); err != nil {
		return nil, fmt.Errorf("failed to complete the lifecycle action: %w", err)
	}

	s.reconcile(ctx, req.AutoScalingGroupName)

	return struct{}{}, nil
}

func (s *Service) recordHeartbeat(ctx context.Context, req *LifecycleActionRequest) (any, error) {
	if err := requireNames(groupName(req.AutoScalingGroupName)); err != nil {
		return nil, err
	}

	if err := s.storage.RecordLifecycleActionHeartbeat(ctx, req); err != nil {
		return nil, fmt.Errorf("failed to record the heartbeat: %w", err)
	}

	return struct{}{}, nil
}

func (s *Service) putWarmPool(ctx context.Context, req *PutWarmPoolRequest) (any, error) {
	if err := requireNames(groupName(req.AutoScalingGroupName)); err != nil {
		return nil, err
	}

	if err := s.storage.PutWarmPool(ctx, req); err != nil {
		return nil, fmt.Errorf("failed to put the warm pool: %w", err)
	}

	s.reconcile(ctx, req.AutoScalingGroupName)

	return struct{}{}, nil
}

func (s *Service) deleteWarmPool(ctx context.Context, req *DeleteWarmPoolRequest) (any, error) {
	if err := requireNames(groupName(req.AutoScalingGroupName)); err != nil {
		return nil, err
	}

	s.reconcile(ctx, req.AutoScalingGroupName)

	deleted, err := s.storage.DeleteWarmPool(ctx, req.AutoScalingGroupName, req.ForceDelete)
	if err != nil {
		return nil, fmt.Errorf("failed to delete the warm pool: %w", err)
	}

	s.terminate(context.WithoutCancel(ctx), deleted.InstanceIDs...)
	s.reconcile(ctx, req.AutoScalingGroupName)

	return struct{}{}, nil
}

func (s *Service) describeWarmPool(ctx context.Context, req *DescribeWarmPoolRequest) (any, error) {
	if err := requireNames(groupName(req.AutoScalingGroupName)); err != nil {
		return nil, err
	}

	s.reconcile(ctx, req.AutoScalingGroupName)

	group, err := s.storage.Group(ctx, req.AutoScalingGroupName)
	if err != nil {
		return nil, fmt.Errorf("failed to read the group: %w", err)
	}

	page, next, err := paginate(group.WarmInstances, req.Page, instancesPageSize, instancesPageSize)
	if err != nil {
		return nil, err
	}

	return &describeWarmPoolResult{WarmPoolConfiguration: group.WarmPoolConfiguration, Instances: page, NextToken: next}, nil
}
