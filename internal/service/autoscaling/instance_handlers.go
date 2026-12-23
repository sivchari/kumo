package autoscaling

import (
	"context"
	"fmt"
	"slices"
	"strings"
)

const instancesPageSize = 50

// instanceDetails is an instance as DescribeAutoScalingInstances reports it.
type instanceDetails struct {
	GroupInstance

	AutoScalingGroupName string `xml:"AutoScalingGroupName"`
}

type describeAutoScalingInstancesResult struct {
	AutoScalingInstances []instanceDetails `xml:"AutoScalingInstances>member"`
	NextToken            string            `xml:"NextToken,omitempty"`
}

type activitiesResult struct {
	Activities []*Activity `xml:"Activities>member"`
	NextToken  string      `xml:"NextToken,omitempty"`
}

type activityResult struct {
	Activity *Activity `xml:"Activity"`
}

func (s *Service) instanceOperations() map[string]operation {
	return map[string]operation{
		"AttachInstances":                     handle(s.attachInstances),
		"DescribeAutoScalingInstances":        handle(s.describeAutoScalingInstances),
		"DescribeScalingActivities":           handle(s.describeScalingActivities),
		"DetachInstances":                     handle(s.detachInstances),
		"SetInstanceHealth":                   handle(s.setInstanceHealth),
		"SetInstanceProtection":               handle(s.setInstanceProtection),
		"TerminateInstanceInAutoScalingGroup": handle(s.terminateInstance),
	}
}

// requireInstances checks that the request names a group and instances, and
// drops the IDs it repeats: each instance counts once toward the capacity.
func requireInstances(req *InstancesRequest) error {
	if err := requireNames(groupName(req.AutoScalingGroupName)); err != nil {
		return err
	}

	if len(req.InstanceIDs) == 0 {
		return required("InstanceIds")
	}

	req.InstanceIDs = distinct(req.InstanceIDs)

	return nil
}

func (s *Service) attachInstances(ctx context.Context, req *InstancesRequest) (any, error) {
	if err := requireInstances(req); err != nil {
		return nil, err
	}

	found := s.compute.Instances(ctx, req.InstanceIDs)
	instances := make([]*ComputeInstance, 0, len(req.InstanceIDs))

	for _, id := range req.InstanceIDs {
		instance, ok := found[id]
		if !ok {
			return nil, validationError("Instance %s does not exist", id)
		}

		instances = append(instances, instance)
	}

	s.reconcile(ctx, req.AutoScalingGroupName)

	if err := s.storage.AttachInstances(ctx, req.AutoScalingGroupName, instances); err != nil {
		return nil, fmt.Errorf("failed to attach instances: %w", err)
	}

	if err := s.tagAttached(ctx, req); err != nil {
		return nil, err
	}

	s.reconcile(ctx, req.AutoScalingGroupName)

	return noResult{}, nil
}

// tagAttached gives attached instances the tags of the group.
func (s *Service) tagAttached(ctx context.Context, req *InstancesRequest) error {
	group, err := s.storage.Group(ctx, req.AutoScalingGroupName)
	if err != nil {
		return fmt.Errorf("failed to read the group: %w", err)
	}

	tags := launchTags(&groupRecord{Group: group.Group, Tags: group.Tags})

	if err := s.compute.TagInstances(ctx, req.InstanceIDs, tags); err != nil {
		return fmt.Errorf("failed to tag attached instances: %w", err)
	}

	return nil
}

func (s *Service) detachInstances(ctx context.Context, req *DetachInstancesRequest) (any, error) {
	if err := requireInstances(&req.InstancesRequest); err != nil {
		return nil, err
	}

	if req.ShouldDecrementDesiredCapacity == nil {
		return nil, required("ShouldDecrementDesiredCapacity")
	}

	s.reconcile(ctx, req.AutoScalingGroupName)

	activities, err := s.storage.DetachInstances(ctx, req.AutoScalingGroupName, req.InstanceIDs, *req.ShouldDecrementDesiredCapacity)
	if err != nil {
		return nil, fmt.Errorf("failed to detach instances: %w", err)
	}

	s.reconcile(ctx, req.AutoScalingGroupName)

	return &activitiesResult{Activities: activities}, nil
}

func (s *Service) terminateInstance(ctx context.Context, req *TerminateInstanceRequest) (any, error) {
	if req.InstanceID == "" {
		return nil, required("InstanceId")
	}

	if req.ShouldDecrementDesiredCapacity == nil {
		return nil, required("ShouldDecrementDesiredCapacity")
	}

	group := s.storage.GroupOf(ctx, req.InstanceID)
	if group != "" {
		s.reconcile(ctx, group)
	}

	activity, err := s.storage.TerminateInstance(ctx, req.InstanceID, *req.ShouldDecrementDesiredCapacity)
	if err != nil {
		return nil, fmt.Errorf("failed to terminate the instance: %w", err)
	}

	s.reconcile(ctx, activity.AutoScalingGroupName)

	return &activityResult{Activity: activity}, nil
}

func (s *Service) setInstanceProtection(ctx context.Context, req *SetInstanceProtectionRequest) (any, error) {
	if err := requireInstances(&req.InstancesRequest); err != nil {
		return nil, err
	}

	if req.ProtectedFromScaleIn == nil {
		return nil, required("ProtectedFromScaleIn")
	}

	s.reconcile(ctx, req.AutoScalingGroupName)

	if err := s.storage.SetInstanceProtection(ctx, req.AutoScalingGroupName, req.InstanceIDs, *req.ProtectedFromScaleIn); err != nil {
		return nil, fmt.Errorf("failed to set instance protection: %w", err)
	}

	// Lifting protection may let a pending scale in proceed.
	s.reconcile(ctx, req.AutoScalingGroupName)

	return struct{}{}, nil
}

func (s *Service) setInstanceHealth(ctx context.Context, req *SetInstanceHealthRequest) (any, error) {
	if req.InstanceID == "" {
		return nil, required("InstanceId")
	}

	group := s.storage.GroupOf(ctx, req.InstanceID)
	if group != "" {
		s.reconcile(ctx, group)
	}

	respect := req.ShouldRespectGracePeriod == nil || *req.ShouldRespectGracePeriod
	if err := s.storage.SetInstanceHealth(ctx, req.InstanceID, req.HealthStatus, respect); err != nil {
		return nil, fmt.Errorf("failed to set instance health: %w", err)
	}

	s.reconcile(ctx, group)

	return noResult{}, nil
}

func (s *Service) describeAutoScalingInstances(ctx context.Context, req *DescribeAutoScalingInstancesRequest) (any, error) {
	s.reconcileAll(ctx)

	groups, err := s.storage.Groups(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to list groups: %w", err)
	}

	all := []instanceDetails{}

	for _, group := range groups {
		for _, instance := range slices.Concat(group.Instances, group.WarmInstances) {
			if len(req.InstanceIDs) > 0 && !slices.Contains(req.InstanceIDs, instance.InstanceID) {
				continue
			}

			// This operation alone reports the health status in capitals.
			instance.HealthStatus = strings.ToUpper(instance.HealthStatus)
			all = append(all, instanceDetails{GroupInstance: instance, AutoScalingGroupName: group.AutoScalingGroupName})
		}
	}

	page, next, err := paginate(all, req.Page, instancesPageSize, instancesPageSize)
	if err != nil {
		return nil, err
	}

	return &describeAutoScalingInstancesResult{AutoScalingInstances: page, NextToken: next}, nil
}

const activitiesPageSize = 100

func (s *Service) describeScalingActivities(ctx context.Context, req *DescribeScalingActivitiesRequest) (any, error) {
	if req.AutoScalingGroupName == "" {
		s.reconcileAll(ctx)
	} else {
		s.reconcile(ctx, req.AutoScalingGroupName)
	}

	all, err := s.storage.DescribeScalingActivities(ctx, req)
	if err != nil {
		return nil, fmt.Errorf("failed to list scaling activities: %w", err)
	}

	page, next, err := paginate(all, req.Page, activitiesPageSize, activitiesPageSize)
	if err != nil {
		return nil, err
	}

	return &activitiesResult{Activities: page, NextToken: next}, nil
}
