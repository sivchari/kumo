package autoscaling

import (
	"context"
	"fmt"
)

// CreateGroup creates a group as CreateAutoScalingGroup does, for a service
// that runs its nodes in groups.
func (s *Service) CreateGroup(ctx context.Context, req *CreateAutoScalingGroupRequest) error {
	_, err := s.createAutoScalingGroup(ctx, req)

	return err
}

// ForceDeleteGroup deletes the group with its instances. A group that does not
// exist is not an error.
func (s *Service) ForceDeleteGroup(ctx context.Context, name string) error {
	groups, err := s.storage.Groups(ctx, []string{name})
	if err != nil {
		return fmt.Errorf("failed to read the group: %w", err)
	}

	if len(groups) == 0 {
		return nil
	}

	_, err = s.deleteAutoScalingGroup(ctx, &DeleteAutoScalingGroupRequest{AutoScalingGroupName: name, ForceDelete: true})

	return err
}
