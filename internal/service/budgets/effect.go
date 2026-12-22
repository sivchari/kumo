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
	// PlanAction returns the changes applying a would make, leaving out the
	// targets already in the wanted state.
	PlanAction(ctx context.Context, a *Action) ([]Change, error)
	// ApplyAction makes changes and returns those left in effect: all of them
	// when it succeeds, and those it could not roll back when it fails.
	ApplyAction(ctx context.Context, changes []Change) ([]Change, error)
	// ReverseAction undoes changes and returns those it could not undo.
	ReverseAction(ctx context.Context, changes []Change) ([]Change, error)
}

// SetActionTarget sets what ExecuteBudgetAction acts on. Without a target an
// execution only moves the action through its statuses.
func (s *Service) SetActionTarget(target ActionTarget) {
	s.target = target
}

// completeExecution runs the effect of an execution and records its outcome.
// Only one runs at a time: actions may name the same target, and one that
// rolls back must not undo what another has found already in place. The effect
// runs outside the storage lock because it takes the locks of other services.
func (s *Service) completeExecution(ctx context.Context, x *Execution) {
	s.executing <- struct{}{}
	defer func() { <-s.executing }()

	changes, err := s.runEffect(ctx, x)

	s.storage.FinishExecution(x, changes, err)
}

// runEffect performs the effect of an execution on the action's target and
// returns the changes FinishExecution has to record. Reversing works on the
// changes recorded earlier, not on the current definition of the action, which
// may have been updated since.
func (s *Service) runEffect(ctx context.Context, x *Execution) ([]Change, error) {
	if s.target == nil || x.effect == effectNone {
		return nil, nil
	}

	var (
		changes []Change
		err     error
	)

	if x.effect == effectReverse {
		changes, err = s.target.ReverseAction(ctx, x.applied)
	} else {
		changes, err = s.apply(ctx, x)
	}

	if err != nil {
		return changes, fmt.Errorf("budget action %s: %w", x.action.ActionID, err)
	}

	return changes, nil
}

// apply records what the action is about to change before changing it, so that
// it can still be reversed if kumo stops midway.
func (s *Service) apply(ctx context.Context, x *Execution) ([]Change, error) {
	planned, err := s.target.PlanAction(ctx, x.action)
	if err != nil {
		return nil, fmt.Errorf("failed to plan the changes: %w", err)
	}

	if err := s.storage.RecordPending(x, planned); err != nil {
		return nil, fmt.Errorf("failed to record the changes: %w", err)
	}

	left, err := s.target.ApplyAction(ctx, planned)
	if err != nil {
		return left, fmt.Errorf("failed to apply the changes: %w", err)
	}

	return left, nil
}
