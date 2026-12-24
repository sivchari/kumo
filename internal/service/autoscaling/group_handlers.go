package autoscaling

import (
	"context"
	"fmt"
	"slices"
	"strings"
)

const (
	defaultGroupsPageSize = 50
	maxGroupsPageSize     = 100
)

// Filter names of DescribeAutoScalingGroups.
const (
	groupFilterTagKey    = "tag-key"
	groupFilterTagValue  = "tag-value"
	groupFilterTagPrefix = "tag:"
)

type describeAutoScalingGroupsResult struct {
	AutoScalingGroups []*GroupView `xml:"AutoScalingGroups>member"`
	NextToken         string       `xml:"NextToken,omitempty"`
}

func (s *Service) groupOperations() map[string]operation {
	return map[string]operation{
		"CreateAutoScalingGroup":    handle(s.createAutoScalingGroup),
		"DeleteAutoScalingGroup":    handle(s.deleteAutoScalingGroup),
		"DescribeAutoScalingGroups": handle(s.describeAutoScalingGroups),
		"SetDesiredCapacity":        handle(s.setDesiredCapacity),
		"UpdateAutoScalingGroup":    handle(s.updateAutoScalingGroup),
	}
}

func (s *Service) createAutoScalingGroup(ctx context.Context, req *CreateAutoScalingGroupRequest) (any, error) {
	if err := s.checkCreate(ctx, req); err != nil {
		return nil, err
	}

	network, err := s.network(ctx, &req.GroupSettings, "")
	if err != nil {
		return nil, err
	}

	in := &NewGroup{Request: req, Network: network}

	if err := checkSources(&req.GroupSettings, req.InstanceID); err != nil {
		return nil, err
	}

	if req.InstanceID != "" {
		if in.LaunchConfiguration, err = s.derivedConfiguration(ctx, req); err != nil {
			return nil, err
		}
	} else if err := s.resolveTemplate(ctx, nil, &req.GroupSettings); err != nil {
		return nil, err
	}

	if err := s.storage.CreateGroup(ctx, in); err != nil {
		return nil, fmt.Errorf("failed to create the group: %w", err)
	}

	s.reconcile(ctx, req.AutoScalingGroupName)

	return noResult{}, nil
}

// checkCreate checks what a new group names in other services.
func (s *Service) checkCreate(ctx context.Context, req *CreateAutoScalingGroupRequest) error {
	if len(req.LoadBalancerNames) > 0 {
		return validationError("LoadBalancerNames is not supported: kumo has no Classic Load Balancer. Use TargetGroupARNs.")
	}

	if err := s.checkTargetGroups(ctx, targetGroupsOf(req.TargetGroupARNs, req.TrafficSources)); err != nil {
		return err
	}

	if err := checkTrafficSourceTypes(req.TrafficSources); err != nil {
		return err
	}

	for i := range req.LifecycleHookSpecificationList {
		if err := s.testHookTarget(ctx, req.AutoScalingGroupName, &req.LifecycleHookSpecificationList[i]); err != nil {
			return err
		}
	}

	return nil
}

// derivedConfiguration builds the launch configuration Auto Scaling creates,
// named after the group, when a group is made from an instance.
func (s *Service) derivedConfiguration(ctx context.Context, req *CreateAutoScalingGroupRequest) (*LaunchConfiguration, error) {
	lc, instance, err := s.compute.LaunchConfigurationOf(ctx, req.InstanceID)
	if err != nil {
		return nil, invalidInstanceID(req.InstanceID)
	}

	lc.LaunchConfigurationName = req.AutoScalingGroupName

	if req.VPCZoneIdentifier == nil && len(req.AvailabilityZones) == 0 {
		if instance.SubnetID == "" {
			req.AvailabilityZones = []string{instance.AvailabilityZone}
		} else {
			req.VPCZoneIdentifier = &instance.SubnetID
		}
	}

	if err := checkLaunchConfiguration(lc); err != nil {
		return nil, err
	}

	return lc, nil
}

// network resolves the subnets of a request, or else those the group already
// has.
func (s *Service) network(ctx context.Context, settings *GroupSettings, current string) (Network, error) {
	network := Network{Zones: s.compute.ZoneNames(ctx)}

	identifier := current
	if settings.VPCZoneIdentifier != nil {
		identifier = *settings.VPCZoneIdentifier
	}

	subnets := subnetsOf(&Group{VPCZoneIdentifier: identifier})
	if len(subnets) == 0 {
		return network, nil
	}

	zones, err := s.compute.SubnetZones(ctx, subnets)
	if err != nil {
		return network, validationError("The VPCZoneIdentifier %s names a subnet that does not exist", identifier)
	}

	network.SubnetZones = zones

	return network, nil
}

func (s *Service) updateAutoScalingGroup(ctx context.Context, req *UpdateAutoScalingGroupRequest) (any, error) {
	if err := requireNames(groupName(req.AutoScalingGroupName)); err != nil {
		return nil, err
	}

	group, err := s.storage.Group(ctx, req.AutoScalingGroupName)
	if err != nil {
		return nil, fmt.Errorf("failed to read the group: %w", err)
	}

	network, err := s.network(ctx, &req.GroupSettings, group.VPCZoneIdentifier)
	if err != nil {
		return nil, err
	}

	if err := checkSources(&req.GroupSettings, ""); err != nil {
		return nil, err
	}

	if err := s.resolveTemplate(ctx, &group.Group, &req.GroupSettings); err != nil {
		return nil, err
	}

	change := &GroupChange{Settings: &req.GroupSettings, Network: network}
	if err := s.storage.UpdateGroup(ctx, req.AutoScalingGroupName, change); err != nil {
		return nil, fmt.Errorf("failed to update the group: %w", err)
	}

	s.reconcile(ctx, req.AutoScalingGroupName)

	return noResult{}, nil
}

func (s *Service) deleteAutoScalingGroup(ctx context.Context, req *DeleteAutoScalingGroupRequest) (any, error) {
	if err := requireNames(groupName(req.AutoScalingGroupName)); err != nil {
		return nil, err
	}

	s.reconcile(ctx, req.AutoScalingGroupName)

	deleted, err := s.storage.DeleteGroup(ctx, req.AutoScalingGroupName, req.ForceDelete)
	if err != nil {
		return nil, fmt.Errorf("failed to delete the group: %w", err)
	}

	ctx = context.WithoutCancel(ctx)
	s.deregister(ctx, deleted.TargetGroupARNs, deleted.InstanceIDs)
	s.terminate(ctx, deleted.InstanceIDs...)
	s.send(ctx)

	return noResult{}, nil
}

func (s *Service) setDesiredCapacity(ctx context.Context, req *SetDesiredCapacityRequest) (any, error) {
	if err := requireNames(groupName(req.AutoScalingGroupName)); err != nil {
		return nil, err
	}

	if req.DesiredCapacity == nil {
		return nil, required("DesiredCapacity")
	}

	s.reconcile(ctx, req.AutoScalingGroupName)

	if err := s.storage.SetDesiredCapacity(ctx, req.AutoScalingGroupName, *req.DesiredCapacity, req.HonorCooldown); err != nil {
		return nil, fmt.Errorf("failed to set the desired capacity: %w", err)
	}

	s.reconcile(ctx, req.AutoScalingGroupName)

	return noResult{}, nil
}

func (s *Service) describeAutoScalingGroups(ctx context.Context, req *DescribeAutoScalingGroupsRequest) (any, error) {
	if err := checkGroupFilters(req.Filters); err != nil {
		return nil, err
	}

	s.reconcileAll(ctx, req.AutoScalingGroupNames...)

	groups, err := s.storage.Groups(ctx, req.AutoScalingGroupNames)
	if err != nil {
		return nil, fmt.Errorf("failed to list groups: %w", err)
	}

	groups = slices.DeleteFunc(groups, func(g *GroupView) bool { return !groupMatches(g, req.Filters) })

	page, next, err := paginate(groups, req.Page, defaultGroupsPageSize, maxGroupsPageSize)
	if err != nil {
		return nil, err
	}

	if req.IncludeInstances != nil && !*req.IncludeInstances {
		for _, group := range page {
			group.Instances = nil
		}
	}

	return &describeAutoScalingGroupsResult{AutoScalingGroups: page, NextToken: next}, nil
}

func checkGroupFilters(filters []Filter) error {
	for _, filter := range filters {
		if filter.Name != groupFilterTagKey && filter.Name != groupFilterTagValue && !strings.HasPrefix(filter.Name, groupFilterTagPrefix) {
			return validationError("Unsupported filter: %s", filter.Name)
		}
	}

	return nil
}

// groupMatches reports whether every filter matches a tag of the group.
func groupMatches(group *GroupView, filters []Filter) bool {
	for _, filter := range filters {
		if !slices.ContainsFunc(group.Tags, func(tag Tag) bool { return filterMatchesTag(filter, &tag) }) {
			return false
		}
	}

	return true
}

func filterMatchesTag(filter Filter, tag *Tag) bool {
	switch filter.Name {
	case groupFilterTagKey:
		return slices.Contains(filter.Values, tag.Key)
	case groupFilterTagValue:
		return slices.Contains(filter.Values, tag.Value)
	default:
		return tag.Key == strings.TrimPrefix(filter.Name, groupFilterTagPrefix) && slices.Contains(filter.Values, tag.Value)
	}
}
