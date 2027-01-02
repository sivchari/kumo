package elbv2

import (
	"context"
	"fmt"
	"slices"
)

// The methods below let a service that manages instances, such as Auto
// Scaling, register them without depending on the storage types.

// CheckTargetGroups fails if one of the target groups does not exist.
func (s *Service) CheckTargetGroups(ctx context.Context, arns []string) error {
	_, err := s.namedTargetGroups(ctx, arns)

	return err
}

// RegisterInstance registers an instance with a target group on the port of
// the group.
func (s *Service) RegisterInstance(ctx context.Context, targetGroupARN, instanceID string) error {
	groups, err := s.namedTargetGroups(ctx, []string{targetGroupARN})
	if err != nil {
		return err
	}

	targets := []Target{{ID: instanceID, Port: groups[0].Port}}
	if err := s.storage.RegisterTargets(ctx, targetGroupARN, targets); err != nil {
		return fmt.Errorf("failed to register %s: %w", instanceID, err)
	}

	return nil
}

// DeregisterInstance removes an instance from a target group, on every port it
// is registered on.
func (s *Service) DeregisterInstance(ctx context.Context, targetGroupARN, instanceID string) error {
	registered, err := s.storage.DescribeTargetHealth(ctx, targetGroupARN, nil)
	if err != nil {
		return fmt.Errorf("failed to list the targets of %s: %w", targetGroupARN, err)
	}

	var targets []Target

	for i := range registered {
		if registered[i].Target.ID == instanceID {
			targets = append(targets, registered[i].Target)
		}
	}

	if err := s.storage.DeregisterTargets(ctx, targetGroupARN, targets); err != nil {
		return fmt.Errorf("failed to deregister %s: %w", instanceID, err)
	}

	return nil
}

// namedTargetGroups returns the target groups of the ARNs, failing if one is
// missing.
func (s *Service) namedTargetGroups(ctx context.Context, arns []string) ([]*TargetGroup, error) {
	groups, err := s.storage.DescribeTargetGroups(ctx, arns, nil, "")
	if err != nil {
		return nil, fmt.Errorf("failed to describe target groups: %w", err)
	}

	for _, arn := range arns {
		if !slices.ContainsFunc(groups, func(g *TargetGroup) bool { return g.TargetGroupArn == arn }) {
			return nil, &Error{Code: errTargetGroupNotFound, Message: fmt.Sprintf("Target group '%s' not found", arn)}
		}
	}

	return groups, nil
}
