package autoscaling

import (
	"context"
	"fmt"
	"slices"
)

type instanceRefreshResult struct {
	InstanceRefreshID string `xml:"InstanceRefreshId"`
}

type describeInstanceRefreshesResult struct {
	InstanceRefreshes []*InstanceRefresh `xml:"InstanceRefreshes>member"`
	NextToken         string             `xml:"NextToken,omitempty"`
}

func (s *Service) refreshOperations() map[string]operation {
	return map[string]operation{
		"CancelInstanceRefresh":     handle(s.cancelInstanceRefresh),
		"DescribeInstanceRefreshes": handle(s.describeInstanceRefreshes),
		"StartInstanceRefresh":      handle(s.startInstanceRefresh),
	}
}

func (s *Service) startInstanceRefresh(ctx context.Context, req *StartInstanceRefreshRequest) (any, error) {
	if err := requireNames(groupName(req.AutoScalingGroupName)); err != nil {
		return nil, err
	}

	s.reconcile(ctx, req.AutoScalingGroupName)

	group, err := s.storage.Group(ctx, req.AutoScalingGroupName)
	if err != nil {
		return nil, fmt.Errorf("failed to read the group: %w", err)
	}

	if d := req.DesiredConfiguration; d != nil {
		if err := s.checkDesiredConfiguration(ctx, &group.Group, d); err != nil {
			return nil, err
		}
	}

	id, err := s.storage.StartInstanceRefresh(ctx, req)
	if err != nil {
		return nil, fmt.Errorf("failed to start the instance refresh: %w", err)
	}

	s.reconcile(ctx, req.AutoScalingGroupName)

	return &instanceRefreshResult{InstanceRefreshID: id}, nil
}

// checkDesiredConfiguration checks the launch template of a desired
// configuration and completes its specification.
func (s *Service) checkDesiredConfiguration(ctx context.Context, group *Group, d *DesiredConfiguration) error {
	if d.LaunchTemplate == nil && d.MixedInstancesPolicy == nil {
		return validationError("A DesiredConfiguration requires a LaunchTemplate or a MixedInstancesPolicy")
	}

	settings := &GroupSettings{LaunchTemplate: d.LaunchTemplate, MixedInstancesPolicy: d.MixedInstancesPolicy}
	if err := checkSources(settings, ""); err != nil {
		return err
	}

	return s.resolveTemplate(ctx, group, settings)
}

func (s *Service) cancelInstanceRefresh(ctx context.Context, req *CancelInstanceRefreshRequest) (any, error) {
	if err := requireNames(groupName(req.AutoScalingGroupName)); err != nil {
		return nil, err
	}

	s.reconcile(ctx, req.AutoScalingGroupName)

	wait := req.WaitForTransitioningInstances == nil || *req.WaitForTransitioningInstances

	id, err := s.storage.CancelInstanceRefresh(ctx, req.AutoScalingGroupName, wait)
	if err != nil {
		return nil, fmt.Errorf("failed to cancel the instance refresh: %w", err)
	}

	s.reconcile(ctx, req.AutoScalingGroupName)

	return &instanceRefreshResult{InstanceRefreshID: id}, nil
}

func (s *Service) describeInstanceRefreshes(ctx context.Context, req *DescribeInstanceRefreshesRequest) (any, error) {
	if err := requireNames(groupName(req.AutoScalingGroupName)); err != nil {
		return nil, err
	}

	s.reconcile(ctx, req.AutoScalingGroupName)

	refreshes, err := s.storage.InstanceRefreshes(ctx, req.AutoScalingGroupName)
	if err != nil {
		return nil, fmt.Errorf("failed to list instance refreshes: %w", err)
	}

	if len(req.InstanceRefreshIDs) > 0 {
		refreshes = slices.DeleteFunc(refreshes, func(f *InstanceRefresh) bool {
			return !slices.Contains(req.InstanceRefreshIDs, f.InstanceRefreshID)
		})
	}

	page, next, err := paginate(refreshes, req.Page, defaultRefreshesPage, maxRefreshesPage)
	if err != nil {
		return nil, err
	}

	return &describeInstanceRefreshesResult{InstanceRefreshes: page, NextToken: next}, nil
}
