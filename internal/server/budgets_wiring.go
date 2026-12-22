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

// ApplyAction attaches the policies of an action or stops its instances. It
// leaves alone the targets already in that state and, if one target fails,
// undoes the others before returning the error. BLOCK_SERVICE actions have
// nothing to apply to.
func (t *budgetActionTarget) ApplyAction(ctx context.Context, a *budgets.Action) error {
	var done []budgets.Change

	for _, c := range plannedChanges(a.Definition) {
		changed, err := t.apply(ctx, c)
		if err != nil {
			return errors.Join(fmt.Errorf("failed to apply the action to %s: %w", c.Target, err), t.undoAll(ctx, done))
		}

		if changed {
			done = append(done, c)
		}
	}

	return nil
}

// ReverseAction detaches the policies of an action or starts its instances
// again.
func (t *budgetActionTarget) ReverseAction(ctx context.Context, a *budgets.Action) error {
	return t.undoAll(ctx, plannedChanges(a.Definition))
}

// undoAll undoes every change it can and reports the ones that failed.
func (t *budgetActionTarget) undoAll(ctx context.Context, changes []budgets.Change) error {
	var errs []error

	for _, c := range changes {
		if err := t.undo(ctx, c); err != nil {
			errs = append(errs, fmt.Errorf("failed to reverse the action on %s: %w", c.Target, err))
		}
	}

	return errors.Join(errs...)
}

// plannedChanges lists the modifications the definition of an action asks for.
// Principals may carry their IAM path, which the IAM storage does not key on.
func plannedChanges(d *budgets.Definition) []budgets.Change {
	var changes []budgets.Change

	add := func(kind, policy string, targets []string) {
		for _, target := range targets {
			changes = append(changes, budgets.Change{Kind: kind, Target: target[strings.LastIndex(target, "/")+1:], Policy: policy})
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

// apply makes one change and reports whether the target needed it.
func (t *budgetActionTarget) apply(ctx context.Context, c budgets.Change) (bool, error) {
	switch c.Kind {
	case budgets.ChangeEC2Instance:
		return t.stopEC2(ctx, c.Target)
	case budgets.ChangeRDSInstance:
		return t.stopRDS(ctx, c.Target)
	case budgets.ChangeSCP:
		return t.attachSCP(ctx, c)
	default:
		return t.attachIAM(ctx, c)
	}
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

func (t *budgetActionTarget) attachIAM(ctx context.Context, c budgets.Change) (bool, error) {
	attached, err := t.iamAttached(ctx, c)
	if err != nil || attached {
		return false, err
	}

	attach := t.iam.AttachUserPolicy

	switch c.Kind {
	case budgets.ChangeRolePolicy:
		attach = t.iam.AttachRolePolicy
	case budgets.ChangeGroupPolicy:
		attach = t.iam.AttachGroupPolicy
	}

	if err := attach(ctx, c.Target, c.Policy); err != nil {
		return false, fmt.Errorf("failed to attach the policy: %w", err)
	}

	return true, nil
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

func (t *budgetActionTarget) attachSCP(ctx context.Context, c budgets.Change) (bool, error) {
	if t.organizations == nil {
		return false, errActionTargetUnavailable
	}

	err := t.organizations.AttachPolicy(ctx, c.Policy, c.Target)
	if organizationsCode(err) == "DuplicatePolicyAttachmentException" {
		return false, nil
	}

	if err != nil {
		return false, fmt.Errorf("failed to attach the SCP: %w", err)
	}

	return true, nil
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

// stopEC2 stops a pending or running instance. A terminated instance stays as
// it is.
func (t *budgetActionTarget) stopEC2(ctx context.Context, id string) (bool, error) {
	state, err := t.ec2State(ctx, id)
	if err != nil || (state != ec2.InstanceStateNameRunning && state != ec2.InstanceStateNamePending) {
		return false, err
	}

	if _, err := t.ec2.StopInstances(ctx, []string{id}); err != nil {
		return false, fmt.Errorf("failed to stop the instance: %w", err)
	}

	return true, nil
}

// startEC2 starts a stopping or stopped instance. A terminated instance stays
// as it is.
func (t *budgetActionTarget) startEC2(ctx context.Context, id string) error {
	state, err := t.ec2State(ctx, id)

	var ec2Err *ec2.Error
	if errors.As(err, &ec2Err) && ec2Err.Code == "InvalidInstanceID.NotFound" {
		return nil
	}

	if err != nil || (state != ec2.InstanceStateNameStopped && state != ec2.InstanceStateNameStopping) {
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

// stopRDS stops a DB instance. One that cannot be stopped in its current
// status is an error.
func (t *budgetActionTarget) stopRDS(ctx context.Context, id string) (bool, error) {
	status, err := t.rdsStatus(ctx, id)
	if err != nil || status == rds.DBInstanceStatusStopped || status == rds.DBInstanceStatusStopping {
		return false, err
	}

	if _, err := t.rds.StopDBInstance(ctx, id); err != nil {
		return false, fmt.Errorf("failed to stop the DB instance: %w", err)
	}

	return true, nil
}

func (t *budgetActionTarget) startRDS(ctx context.Context, id string) error {
	status, err := t.rdsStatus(ctx, id)

	var rdsErr *rds.Error
	if errors.As(err, &rdsErr) && rdsErr.Code == "DBInstanceNotFound" {
		return nil
	}

	if err != nil || status != rds.DBInstanceStatusStopped {
		return err
	}

	if _, err := t.rds.StartDBInstance(ctx, id); err != nil {
		return fmt.Errorf("failed to start the DB instance: %w", err)
	}

	return nil
}
