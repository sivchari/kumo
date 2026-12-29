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
		"RollbackInstanceRefresh":   handle(s.rollbackInstanceRefresh),
		"StartInstanceRefresh":      handle(s.startInstanceRefresh),
	}
}

func (s *Service) rollbackInstanceRefresh(ctx context.Context, req *RollbackInstanceRefreshRequest) (any, error) {
	if err := requireNames(groupName(req.AutoScalingGroupName)); err != nil {
		return nil, err
	}

	s.reconcile(ctx, req.AutoScalingGroupName)

	group, err := s.storage.Group(ctx, req.AutoScalingGroupName)
	if err != nil {
		return nil, fmt.Errorf("failed to read the group: %w", err)
	}

	var current *Template

	if spec := templateOf(&group.Group); spec != nil {
		if current, err = s.compute.Template(ctx, spec); err != nil {
			return nil, fmt.Errorf("failed to read the launch template of the group: %w", err)
		}
	}

	id, err := s.storage.RollbackInstanceRefresh(ctx, req.AutoScalingGroupName, current)
	if err != nil {
		return nil, fmt.Errorf("failed to roll back the instance refresh: %w", err)
	}

	s.reconcile(ctx, req.AutoScalingGroupName)

	return &instanceRefreshResult{InstanceRefreshID: id}, nil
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

	in := &NewRefresh{Request: req}

	if err := s.resolveRefresh(ctx, &group.Group, in); err != nil {
		return nil, err
	}

	id, err := s.storage.StartInstanceRefresh(ctx, in)
	if err != nil {
		return nil, fmt.Errorf("failed to start the instance refresh: %w", err)
	}

	s.reconcile(ctx, req.AutoScalingGroupName)

	return &instanceRefreshResult{InstanceRefreshID: id}, nil
}

// resolveRefresh checks the launch template of the desired configuration, and
// reads the versions the preferences ask about: the one to match instances
// against for skip matching, the one of the group for auto rollback.
func (s *Service) resolveRefresh(ctx context.Context, group *Group, in *NewRefresh) error {
	req := in.Request
	spec := templateOf(group)

	if err := s.readCurrentTemplate(ctx, spec, in); err != nil {
		return err
	}

	if d := req.DesiredConfiguration; d != nil {
		if d.LaunchTemplate == nil && d.MixedInstancesPolicy == nil {
			return validationError("A DesiredConfiguration requires a LaunchTemplate or a MixedInstancesPolicy")
		}

		settings := &GroupSettings{LaunchTemplate: d.LaunchTemplate, MixedInstancesPolicy: d.MixedInstancesPolicy}
		if err := checkSources(settings, ""); err != nil {
			return err
		}

		if err := s.resolveTemplate(ctx, group, settings); err != nil {
			return err
		}

		if t := templateOf(&Group{LaunchTemplate: d.LaunchTemplate, MixedInstancesPolicy: d.MixedInstancesPolicy}); t != nil {
			spec = t
		}
	}

	if p := req.Preferences; spec == nil || p == nil || p.SkipMatching == nil || !*p.SkipMatching {
		return nil
	}

	template, err := s.compute.Template(ctx, spec)
	if err != nil {
		return fmt.Errorf("failed to read the launch template: %w", err)
	}

	in.Template = template

	return nil
}

// readCurrentTemplate reads the launch template version of the group, which a
// rollback would return to.
func (s *Service) readCurrentTemplate(ctx context.Context, spec *LaunchTemplateSpecification, in *NewRefresh) error {
	if p := in.Request.Preferences; spec == nil || p == nil || p.AutoRollback == nil || !*p.AutoRollback {
		return nil
	}

	template, err := s.compute.Template(ctx, spec)
	if err != nil {
		return fmt.Errorf("failed to read the launch template of the group: %w", err)
	}

	in.Current = template

	return nil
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
