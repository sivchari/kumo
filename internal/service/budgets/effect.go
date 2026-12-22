package budgets

import (
	"context"
	"fmt"
)

// Kinds of resource a budget action changes.
const (
	ChangeRolePolicy  = "ROLE_POLICY"
	ChangeGroupPolicy = "GROUP_POLICY"
	ChangeUserPolicy  = "USER_POLICY"
	ChangeSCP         = "SCP"
	ChangeEC2Instance = "EC2_INSTANCE"
	ChangeRDSInstance = "RDS_INSTANCE"
)

// Change is one modification a budget action makes to one resource. Target is
// the resource (a role, group, user, SCP target or instance) and Policy the
// policy attached to it, if the change attaches one.
type Change struct {
	Kind   string `json:"kind"`
	Target string `json:"target"`
	Policy string `json:"policy,omitempty"`
}

// ActionTarget applies and reverses the effects of budget actions on the
// services that the actions target.
type ActionTarget interface {
	ApplyAction(ctx context.Context, a *Action) error
	ReverseAction(ctx context.Context, a *Action) error
}

// SetActionTarget sets what ExecuteBudgetAction acts on. Without a target an
// execution only moves the action through its statuses.
func (s *Service) SetActionTarget(target ActionTarget) {
	s.target = target
}

// runEffect performs the effect of an execution on the action's target.
func (s *Service) runEffect(ctx context.Context, e effect, a *Action) error {
	if s.target == nil || e == effectNone {
		return nil
	}

	run := s.target.ApplyAction
	if e == effectReverse {
		run = s.target.ReverseAction
	}

	if err := run(ctx, a); err != nil {
		return fmt.Errorf("budget action %s: %w", a.ActionID, err)
	}

	return nil
}
