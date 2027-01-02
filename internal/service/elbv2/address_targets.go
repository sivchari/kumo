package elbv2

import (
	"context"
	"fmt"
)

// The methods below let a service that runs tasks, such as ECS, register their
// addresses without depending on the storage types.

// TargetGroupUse returns the type of the targets of a target group and whether
// a load balancer uses it.
func (s *Service) TargetGroupUse(ctx context.Context, targetGroupARN string) (targetType string, used bool, err error) {
	groups, err := s.namedTargetGroups(ctx, []string{targetGroupARN})
	if err != nil {
		return "", false, err
	}

	return groups[0].TargetType, len(groups[0].LoadBalancerArns) > 0, nil
}

// RegisterAddress registers an IP address and port with a target group.
func (s *Service) RegisterAddress(ctx context.Context, targetGroupARN, address string, port int) error {
	if err := s.storage.RegisterTargets(ctx, targetGroupARN, []Target{{ID: address, Port: port}}); err != nil {
		return fmt.Errorf("failed to register %s: %w", address, err)
	}

	return nil
}

// DeregisterAddress removes an IP address and port from a target group.
func (s *Service) DeregisterAddress(ctx context.Context, targetGroupARN, address string, port int) error {
	if err := s.storage.DeregisterTargets(ctx, targetGroupARN, []Target{{ID: address, Port: port}}); err != nil {
		return fmt.Errorf("failed to deregister %s: %w", address, err)
	}

	return nil
}
