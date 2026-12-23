package autoscaling

import (
	"context"
	"fmt"
	"slices"
)

const (
	defaultTargetsPageSize = 100
	maxTargetsPageSize     = 100
)

// targetGroupState is the state of a target group of a group.
type targetGroupState struct {
	LoadBalancerTargetGroupARN string `xml:"LoadBalancerTargetGroupARN"`
	State                      string `xml:"State"`
}

// trafficSourceState is the state of a traffic source of a group.
type trafficSourceState struct {
	Identifier string `xml:"Identifier"`
	Type       string `xml:"Type"`
	State      string `xml:"State"`
}

type describeTargetGroupsResult struct {
	LoadBalancerTargetGroups []targetGroupState `xml:"LoadBalancerTargetGroups>member"`
	NextToken                string             `xml:"NextToken,omitempty"`
}

type describeTrafficSourcesResult struct {
	TrafficSources []trafficSourceState `xml:"TrafficSources>member"`
	NextToken      string               `xml:"NextToken,omitempty"`
}

func (s *Service) loadBalancingOperations() map[string]operation {
	return map[string]operation{
		"AttachLoadBalancerTargetGroups":   handle(s.attachTargetGroups),
		"AttachTrafficSources":             handle(s.attachTrafficSources),
		"DescribeLoadBalancerTargetGroups": handle(s.describeTargetGroups),
		"DescribeTrafficSources":           handle(s.describeTrafficSources),
		"DetachLoadBalancerTargetGroups":   handle(s.detachTargetGroups),
		"DetachTrafficSources":             handle(s.detachTrafficSources),
	}
}

func (s *Service) checkTargetGroups(ctx context.Context, arns []string) error {
	if len(arns) == 0 {
		return nil
	}

	if err := s.loadBalancing.CheckTargetGroups(ctx, arns); err != nil {
		return validationError("Provided Target Groups may not be valid. Please ensure they exist and try again.")
	}

	return nil
}

func checkTrafficSourceTypes(sources []TrafficSource) error {
	for _, source := range sources {
		if source.Type != "" && source.Type != trafficSourceELBv2 {
			return validationError("Traffic source type %s is not supported by kumo, only %s", source.Type, trafficSourceELBv2)
		}
	}

	return nil
}

// attach attaches target groups and registers the instances in service.
func (s *Service) attach(ctx context.Context, group string, arns []string) error {
	if err := requireNames(groupName(group)); err != nil {
		return err
	}

	if len(arns) == 0 {
		return required("TargetGroupARNs")
	}

	if err := s.checkTargetGroups(ctx, arns); err != nil {
		return err
	}

	s.reconcile(ctx, group)

	if err := s.storage.AttachTargetGroups(ctx, group, arns); err != nil {
		return fmt.Errorf("failed to attach target groups: %w", err)
	}

	view, err := s.storage.Group(ctx, group)
	if err != nil {
		return fmt.Errorf("failed to read the group: %w", err)
	}

	suspended := slices.ContainsFunc(view.SuspendedProcesses, func(p SuspendedProcess) bool {
		return p.ProcessName == processAddToLoadBalancer
	})
	if !suspended {
		s.register(context.WithoutCancel(ctx), group, arns, inServiceIDs(view))
	}

	return nil
}

func inServiceIDs(view *GroupView) []string {
	var ids []string

	for _, instance := range view.Instances {
		if instance.LifecycleState == phaseInService {
			ids = append(ids, instance.InstanceID)
		}
	}

	return ids
}

// detach detaches target groups and deregisters the instances from them.
func (s *Service) detach(ctx context.Context, group string, arns []string) error {
	if err := requireNames(groupName(group)); err != nil {
		return err
	}

	if len(arns) == 0 {
		return required("TargetGroupARNs")
	}

	s.reconcile(ctx, group)

	instances, err := s.storage.DetachTargetGroups(ctx, group, arns)
	if err != nil {
		return fmt.Errorf("failed to detach target groups: %w", err)
	}

	s.deregister(context.WithoutCancel(ctx), arns, instances)

	return nil
}

func (s *Service) attachTargetGroups(ctx context.Context, req *TargetGroupsRequest) (any, error) {
	if err := s.attach(ctx, req.AutoScalingGroupName, req.TargetGroupARNs); err != nil {
		return nil, err
	}

	return struct{}{}, nil
}

func (s *Service) detachTargetGroups(ctx context.Context, req *TargetGroupsRequest) (any, error) {
	if err := s.detach(ctx, req.AutoScalingGroupName, req.TargetGroupARNs); err != nil {
		return nil, err
	}

	return struct{}{}, nil
}

func (s *Service) attachTrafficSources(ctx context.Context, req *TrafficSourcesRequest) (any, error) {
	if err := checkTrafficSourceTypes(req.TrafficSources); err != nil {
		return nil, err
	}

	if err := s.attach(ctx, req.AutoScalingGroupName, targetGroupsOf(nil, req.TrafficSources)); err != nil {
		return nil, err
	}

	return struct{}{}, nil
}

func (s *Service) detachTrafficSources(ctx context.Context, req *TrafficSourcesRequest) (any, error) {
	if err := checkTrafficSourceTypes(req.TrafficSources); err != nil {
		return nil, err
	}

	if err := s.detach(ctx, req.AutoScalingGroupName, targetGroupsOf(nil, req.TrafficSources)); err != nil {
		return nil, err
	}

	return struct{}{}, nil
}

// attachedState returns the state of the target groups of a group. They are in
// service once an instance in service is registered with them.
func (s *Service) attachedState(ctx context.Context, group string) (arns []string, state string, err error) {
	if err := requireNames(groupName(group)); err != nil {
		return nil, "", err
	}

	s.reconcile(ctx, group)

	view, err := s.storage.Group(ctx, group)
	if err != nil {
		return nil, "", fmt.Errorf("failed to read the group: %w", err)
	}

	state = trafficStateAdded
	if len(inServiceIDs(view)) > 0 {
		state = trafficStateInUse
	}

	return view.TargetGroupARNs, state, nil
}

func (s *Service) describeTargetGroups(ctx context.Context, req *DescribeTargetGroupsRequest) (any, error) {
	arns, state, err := s.attachedState(ctx, req.AutoScalingGroupName)
	if err != nil {
		return nil, err
	}

	all := make([]targetGroupState, len(arns))
	for i, arn := range arns {
		all[i] = targetGroupState{LoadBalancerTargetGroupARN: arn, State: state}
	}

	page, next, err := paginate(all, req.Page, defaultTargetsPageSize, maxTargetsPageSize)
	if err != nil {
		return nil, err
	}

	return &describeTargetGroupsResult{LoadBalancerTargetGroups: page, NextToken: next}, nil
}

func (s *Service) describeTrafficSources(ctx context.Context, req *DescribeTrafficSourcesRequest) (any, error) {
	if err := checkTrafficSourceTypes([]TrafficSource{{Type: req.TrafficSourceType}}); err != nil {
		return nil, err
	}

	arns, state, err := s.attachedState(ctx, req.AutoScalingGroupName)
	if err != nil {
		return nil, err
	}

	all := make([]trafficSourceState, len(arns))
	for i, arn := range arns {
		all[i] = trafficSourceState{Identifier: arn, Type: trafficSourceELBv2, State: state}
	}

	page, next, err := paginate(all, req.Page, defaultTargetsPageSize, maxTargetsPageSize)
	if err != nil {
		return nil, err
	}

	return &describeTrafficSourcesResult{TrafficSources: page, NextToken: next}, nil
}
