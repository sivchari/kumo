package server

import (
	"context"
	"errors"
	"fmt"
	"slices"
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

// errInstanceStopping reports an instance that cannot be started again yet, so
// its change has to stay on record.
var errInstanceStopping = errors.New("server: the instance is still stopping")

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

// PlanAction returns the policies an action has to attach or the instances it
// has to stop; targets already in that state are left out. BLOCK_SERVICE
// actions have nothing to change.
func (t *budgetActionTarget) PlanAction(ctx context.Context, a *budgets.Action) ([]budgets.Change, error) {
	var planned []budgets.Change

	for _, c := range definedChanges(a.Definition) {
		needed, err := t.needed(ctx, c)
		if err != nil {
			return nil, fmt.Errorf("failed to apply the action to %s: %w", c.Target, err)
		}

		if needed {
			planned = append(planned, c)
		}
	}

	return planned, nil
}

// ApplyAction makes the changes still needed and returns the ones it made:
// someone else may have changed a target since the action was planned. If one
// fails, it undoes the earlier ones before returning the error.
func (t *budgetActionTarget) ApplyAction(ctx context.Context, changes []budgets.Change) ([]budgets.Change, error) {
	var made []budgets.Change

	for _, c := range changes {
		changed, err := t.applyIfNeeded(ctx, c)
		if err != nil {
			left, rollbackErr := t.ReverseAction(ctx, made)

			return left, errors.Join(fmt.Errorf("failed to apply the action to %s: %w", c.Target, err), rollbackErr)
		}

		if changed {
			made = append(made, c)
		}
	}

	return made, nil
}

// applyIfNeeded makes one change unless its target is already in that state,
// and reports whether it did.
func (t *budgetActionTarget) applyIfNeeded(ctx context.Context, c budgets.Change) (bool, error) {
	needed, err := t.needed(ctx, c)
	if err != nil || !needed {
		return false, err
	}

	return t.apply(ctx, c)
}

// ReverseAction detaches the policies or starts the instances that changes
// records, returning the ones it could not undo.
func (t *budgetActionTarget) ReverseAction(ctx context.Context, changes []budgets.Change) ([]budgets.Change, error) {
	var (
		left []budgets.Change
		errs []error
	)

	for _, c := range changes {
		if err := t.undo(ctx, c); err != nil {
			left = append(left, c)
			errs = append(errs, fmt.Errorf("failed to reverse the action on %s: %w", c.Target, err))
		}
	}

	return left, errors.Join(errs...)
}

// definedChanges lists the modifications the definition of an action asks for.
// Principals may carry their IAM path, which the IAM storage does not key on.
func definedChanges(d *budgets.Definition) []budgets.Change {
	var changes []budgets.Change

	add := func(kind, policy string, targets []string) {
		for _, target := range targets {
			c := budgets.Change{Kind: kind, Target: target[strings.LastIndex(target, "/")+1:], Policy: policy}
			if !slices.Contains(changes, c) {
				changes = append(changes, c)
			}
		}
	}

	switch {
	case d.IamActionDefinition != nil:
		iamDef := d.IamActionDefinition
		add(budgets.ChangeRolePolicy, iamDef.PolicyArn, iamDef.Roles)
		add(budgets.ChangeGroupPolicy, iamDef.PolicyArn, iamDef.Groups)
		add(budgets.ChangeUserPolicy, iamDef.PolicyArn, iamDef.Users)
	case d.ScpActionDefinition != nil:
		add(budgets.ChangeSCP, d.ScpActionDefinition.PolicyID, d.ScpActionDefinition.TargetIDs)
	case d.SsmActionDefinition != nil:
		kind := budgets.ChangeRDSInstance
		if d.SsmActionDefinition.ActionSubType == actionSubTypeStopEC2 {
			kind = budgets.ChangeEC2Instance
		}

		add(kind, "", d.SsmActionDefinition.InstanceIDs)
	}

	return changes
}

// needed reports whether the target of c is not yet in the state c asks for.
// A terminated instance cannot be stopped, so it needs nothing.
func (t *budgetActionTarget) needed(ctx context.Context, c budgets.Change) (bool, error) {
	switch c.Kind {
	case budgets.ChangeEC2Instance:
		state, err := t.ec2State(ctx, c.Target)

		return state == ec2.InstanceStateNameRunning || state == ec2.InstanceStateNamePending, err
	case budgets.ChangeRDSInstance:
		status, err := t.rdsStatus(ctx, c.Target)

		return status != rds.DBInstanceStatusStopped && status != rds.DBInstanceStatusStopping, err
	case budgets.ChangeSCP:
		if t.organizations == nil {
			return false, errActionTargetUnavailable
		}

		return !t.organizations.IsPolicyAttached(ctx, c.Policy, c.Target), nil
	default:
		attached, err := t.iamAttached(ctx, c)

		return !attached, err
	}
}

// apply makes one change that needed reported, so the service of c is known to
// be available. It reports false when the service answers that the target was
// already in that state. An instance that cannot be stopped is an error.
func (t *budgetActionTarget) apply(ctx context.Context, c budgets.Change) (bool, error) {
	var err error

	made := true

	switch c.Kind {
	case budgets.ChangeEC2Instance:
		var states []ec2.InstanceStateChange

		states, err = t.ec2.StopInstances(ctx, []string{c.Target})
		made = slices.ContainsFunc(states, func(s ec2.InstanceStateChange) bool { return s.PreviousState != s.CurrentState })
	case budgets.ChangeRDSInstance:
		_, err = t.rds.StopDBInstance(ctx, c.Target)
	case budgets.ChangeSCP:
		err = t.organizations.AttachPolicy(ctx, c.Policy, c.Target)
		if organizationsCode(err) == "DuplicatePolicyAttachmentException" {
			return false, nil
		}
	default:
		err = t.attachIAM(ctx, c)
	}

	if err != nil {
		return false, fmt.Errorf("failed to change the target: %w", err)
	}

	return made, nil
}

// undo reverts one change. A target that no longer exists, or is already in
// its former state, needs nothing.
func (t *budgetActionTarget) undo(ctx context.Context, c budgets.Change) error {
	switch c.Kind {
	case budgets.ChangeEC2Instance:
		return t.startEC2(ctx, c.Target)
	case budgets.ChangeRDSInstance:
		return t.startRDS(ctx, c.Target)
	case budgets.ChangeSCP:
		return t.detachSCP(ctx, c)
	default:
		return t.detachIAM(ctx, c)
	}
}

// maxAttachedPolicies is a page size above any quota of attached policies.
const maxAttachedPolicies = 1000

// iamAttached reports whether the policy of c is attached to its principal.
func (t *budgetActionTarget) iamAttached(ctx context.Context, c budgets.Change) (bool, error) {
	if t.iam == nil {
		return false, errActionTargetUnavailable
	}

	var (
		attached []iam.AttachedPolicy
		err      error
	)

	page := iam.PageRequest{MaxItems: maxAttachedPolicies}

	switch c.Kind {
	case budgets.ChangeRolePolicy:
		attached, err = t.iam.ListAttachedRolePolicies(ctx, c.Target)
	case budgets.ChangeGroupPolicy:
		attached, _, err = t.iam.ListAttachedGroupPolicies(ctx, c.Target, "", page)
	default:
		attached, _, err = t.iam.ListAttachedUserPolicies(ctx, c.Target, "", page)
	}

	if err != nil {
		return false, fmt.Errorf("failed to list the attached policies: %w", err)
	}

	return slices.ContainsFunc(attached, func(p iam.AttachedPolicy) bool { return p.PolicyArn == c.Policy }), nil
}

func (t *budgetActionTarget) attachIAM(ctx context.Context, c budgets.Change) error {
	attach := t.iam.AttachUserPolicy

	switch c.Kind {
	case budgets.ChangeRolePolicy:
		attach = t.iam.AttachRolePolicy
	case budgets.ChangeGroupPolicy:
		attach = t.iam.AttachGroupPolicy
	}

	if err := attach(ctx, c.Target, c.Policy); err != nil {
		return fmt.Errorf("failed to attach the policy: %w", err)
	}

	return nil
}

func (t *budgetActionTarget) detachIAM(ctx context.Context, c budgets.Change) error {
	attached, err := t.iamAttached(ctx, c)

	var iamErr *iam.Error
	if errors.As(err, &iamErr) && iamErr.Code == "NoSuchEntity" {
		return nil
	}

	if err != nil || !attached {
		return err
	}

	detach := t.iam.DetachUserPolicy

	switch c.Kind {
	case budgets.ChangeRolePolicy:
		detach = t.iam.DetachRolePolicy
	case budgets.ChangeGroupPolicy:
		detach = t.iam.DetachGroupPolicy
	}

	if err := detach(ctx, c.Target, c.Policy); err != nil {
		return fmt.Errorf("failed to detach the policy: %w", err)
	}

	return nil
}

// organizationsCode returns the error code of an Organizations error.
func organizationsCode(err error) string {
	var orgErr *organizations.Error
	if errors.As(err, &orgErr) {
		return orgErr.Code
	}

	return ""
}

func (t *budgetActionTarget) detachSCP(ctx context.Context, c budgets.Change) error {
	if t.organizations == nil {
		return errActionTargetUnavailable
	}

	err := t.organizations.DetachPolicy(ctx, c.Policy, c.Target)

	switch organizationsCode(err) {
	case "PolicyNotAttachedException", "PolicyNotFoundException", "AWSOrganizationsNotInUseException":
		return nil
	}

	if err != nil {
		return fmt.Errorf("failed to detach the SCP: %w", err)
	}

	return nil
}

// actionSubTypeStopEC2 is the SSM action sub-type that targets EC2 instances;
// the other one targets RDS instances.
const actionSubTypeStopEC2 = "STOP_EC2_INSTANCES"

// ec2State returns the state name of an instance.
func (t *budgetActionTarget) ec2State(ctx context.Context, id string) (string, error) {
	if t.ec2 == nil {
		return "", errActionTargetUnavailable
	}

	reservations, err := t.ec2.DescribeInstances(ctx, []string{id})
	if err != nil {
		return "", fmt.Errorf("failed to describe the instance: %w", err)
	}

	for _, r := range reservations {
		for _, instance := range r.Instances {
			return instance.State.Name, nil
		}
	}

	return "", nil
}

// startEC2 starts a stopped instance. A terminated instance stays as it is,
// and one that is still stopping is an error.
func (t *budgetActionTarget) startEC2(ctx context.Context, id string) error {
	state, err := t.ec2State(ctx, id)

	var ec2Err *ec2.Error
	if errors.As(err, &ec2Err) && ec2Err.Code == "InvalidInstanceID.NotFound" {
		return nil
	}

	if state == ec2.InstanceStateNameStopping {
		return errInstanceStopping
	}

	if err != nil || state != ec2.InstanceStateNameStopped {
		return err
	}

	if _, err := t.ec2.StartInstances(ctx, []string{id}); err != nil {
		return fmt.Errorf("failed to start the instance: %w", err)
	}

	return nil
}

// rdsStatus returns the status of a DB instance.
func (t *budgetActionTarget) rdsStatus(ctx context.Context, id string) (string, error) {
	if t.rds == nil {
		return "", errActionTargetUnavailable
	}

	instances, err := t.rds.DescribeDBInstances(ctx, id)
	if err != nil {
		return "", fmt.Errorf("failed to describe the DB instance: %w", err)
	}

	if len(instances) == 0 {
		return "", nil
	}

	return instances[0].DBInstanceStatus, nil
}

func (t *budgetActionTarget) startRDS(ctx context.Context, id string) error {
	status, err := t.rdsStatus(ctx, id)

	var rdsErr *rds.Error
	if errors.As(err, &rdsErr) && rdsErr.Code == "DBInstanceNotFound" {
		return nil
	}

	if status == rds.DBInstanceStatusStopping {
		return errInstanceStopping
	}

	if err != nil || status != rds.DBInstanceStatusStopped {
		return err
	}

	if _, err := t.rds.StartDBInstance(ctx, id); err != nil {
		return fmt.Errorf("failed to start the DB instance: %w", err)
	}

	return nil
}
