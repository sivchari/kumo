package budgets

import (
	"context"
	"fmt"
)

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
