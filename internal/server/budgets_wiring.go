package server

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/sivchari/kumo/internal/service"
	"github.com/sivchari/kumo/internal/service/budgets"
	"github.com/sivchari/kumo/internal/service/ec2"
	"github.com/sivchari/kumo/internal/service/iam"
	"github.com/sivchari/kumo/internal/service/organizations"
	"github.com/sivchari/kumo/internal/service/rds"
)

// errActionTargetUnavailable reports a budget action whose target service is
// not registered.
var errActionTargetUnavailable = errors.New("server: the target service of the budget action is not available")

// wireBudgetsActions lets budget actions change the IAM, Organizations, EC2
// and RDS resources they name. A service that is not registered leaves its
// storage nil, and actions on it fail.
func wireBudgetsActions(registry *service.Registry) {
	budgetsSvc, ok := registry.Get("budgets")
	if !ok {
		return
	}

	budgetsTyped, ok := budgetsSvc.(*budgets.Service)
	if !ok {
		return
	}

	target := &budgetActionTarget{}

	if svc, ok := registry.Get("iam"); ok {
		if typed, ok := svc.(*iam.Service); ok {
			target.iam = typed.Storage()
		}
	}

	if svc, ok := registry.Get("organizations"); ok {
		if typed, ok := svc.(*organizations.Service); ok {
			target.organizations = typed.Storage()
		}
	}

	if svc, ok := registry.Get("ec2"); ok {
		if typed, ok := svc.(*ec2.Service); ok {
			target.ec2 = typed.Storage()
		}
	}

	if svc, ok := registry.Get("rds"); ok {
		if typed, ok := svc.(*rds.Service); ok {
			target.rds = typed.Storage()
		}
	}

	budgetsTyped.SetActionTarget(target)
}

// budgetActionTarget adapts the storage layers of other services to the
// budgets.ActionTarget interface.
type budgetActionTarget struct {
	iam           iam.Storage
	organizations organizations.Storage
	ec2           ec2.Storage
	rds           rds.Storage
}

// ApplyAction attaches the policy of an action or stops its instances.
// BLOCK_SERVICE actions have nothing to apply to.
func (t *budgetActionTarget) ApplyAction(ctx context.Context, a *budgets.Action) error {
	switch d := a.Definition; {
	case d.IamActionDefinition != nil:
		if t.iam == nil {
			return errActionTargetUnavailable
		}

		return forEachPrincipal(ctx, d.IamActionDefinition, t.iam.AttachRolePolicy, t.iam.AttachGroupPolicy, t.iam.AttachUserPolicy)
	case d.ScpActionDefinition != nil:
		if t.organizations == nil {
			return errActionTargetUnavailable
		}

		return forEachTarget(ctx, d.ScpActionDefinition, t.organizations.AttachPolicy)
	case d.SsmActionDefinition != nil:
		return t.stopInstances(ctx, d.SsmActionDefinition)
	default:
		return nil
	}
}

// ReverseAction detaches the policy of an action or starts its instances
// again.
func (t *budgetActionTarget) ReverseAction(ctx context.Context, a *budgets.Action) error {
	switch d := a.Definition; {
	case d.IamActionDefinition != nil:
		if t.iam == nil {
			return errActionTargetUnavailable
		}

		return forEachPrincipal(ctx, d.IamActionDefinition, t.iam.DetachRolePolicy, t.iam.DetachGroupPolicy, t.iam.DetachUserPolicy)
	case d.ScpActionDefinition != nil:
		if t.organizations == nil {
			return errActionTargetUnavailable
		}

		return forEachTarget(ctx, d.ScpActionDefinition, t.organizations.DetachPolicy)
	case d.SsmActionDefinition != nil:
		return t.startInstances(ctx, d.SsmActionDefinition)
	default:
		return nil
	}
}

// policyChange attaches or detaches a policy on one principal or target.
type policyChange func(ctx context.Context, first, second string) error

// forEachPrincipal runs the change matching each role, group and user of d.
// Principals may carry their IAM path, which the IAM storage does not key on.
func forEachPrincipal(ctx context.Context, d *budgets.IamActionDefinition, role, group, user policyChange) error {
	changes := []struct {
		names  []string
		change policyChange
	}{{d.Roles, role}, {d.Groups, group}, {d.Users, user}}

	var errs []error

	for _, c := range changes {
		for _, name := range c.names {
			if err := c.change(ctx, name[strings.LastIndex(name, "/")+1:], d.PolicyArn); err != nil {
				errs = append(errs, fmt.Errorf("failed to change the policies of %s: %w", name, err))
			}
		}
	}

	return errors.Join(errs...)
}

// forEachTarget runs change for the SCP of d on each of its targets.
func forEachTarget(ctx context.Context, d *budgets.ScpActionDefinition, change policyChange) error {
	var errs []error

	for _, target := range d.TargetIDs {
		if err := change(ctx, d.PolicyID, target); err != nil {
			errs = append(errs, fmt.Errorf("failed to change the policies of %s: %w", target, err))
		}
	}

	return errors.Join(errs...)
}

// actionSubTypeStopEC2 is the SSM action sub-type that targets EC2 instances;
// the other one targets RDS instances.
const actionSubTypeStopEC2 = "STOP_EC2_INSTANCES"

func (t *budgetActionTarget) stopInstances(ctx context.Context, d *budgets.SsmActionDefinition) error {
	if d.ActionSubType == actionSubTypeStopEC2 {
		if t.ec2 == nil {
			return errActionTargetUnavailable
		}

		if _, err := t.ec2.StopInstances(ctx, d.InstanceIDs); err != nil {
			return fmt.Errorf("failed to stop instances: %w", err)
		}

		return nil
	}

	if t.rds == nil {
		return errActionTargetUnavailable
	}

	return forEachDBInstance(ctx, d.InstanceIDs, t.rds.StopDBInstance)
}

func (t *budgetActionTarget) startInstances(ctx context.Context, d *budgets.SsmActionDefinition) error {
	if d.ActionSubType == actionSubTypeStopEC2 {
		if t.ec2 == nil {
			return errActionTargetUnavailable
		}

		if _, err := t.ec2.StartInstances(ctx, d.InstanceIDs); err != nil {
			return fmt.Errorf("failed to start instances: %w", err)
		}

		return nil
	}

	if t.rds == nil {
		return errActionTargetUnavailable
	}

	return forEachDBInstance(ctx, d.InstanceIDs, t.rds.StartDBInstance)
}

func forEachDBInstance(ctx context.Context, ids []string, change func(context.Context, string) (*rds.DBInstance, error)) error {
	var errs []error

	for _, id := range ids {
		if _, err := change(ctx, id); err != nil {
			errs = append(errs, fmt.Errorf("failed to change DB instance %s: %w", id, err))
		}
	}

	return errors.Join(errs...)
}
