package server

import (
	"errors"
	"testing"

	"github.com/sivchari/kumo/internal/service/budgets"
	"github.com/sivchari/kumo/internal/service/ec2"
	"github.com/sivchari/kumo/internal/service/iam"
	"github.com/sivchari/kumo/internal/service/organizations"
	"github.com/sivchari/kumo/internal/service/rds"
)

const defaultSCP = "p-FullAWSAccess"

func newStoppableDBs(t *testing.T, ids ...string) *rds.MemoryStorage {
	t.Helper()

	storage := rds.NewMemoryStorage()

	for _, id := range ids {
		if _, err := storage.CreateDBInstance(t.Context(), &rds.CreateDBInstanceInput{
			DBInstanceIdentifier: id,
			DBInstanceClass:      "db.t3.micro",
			Engine:               "mariadb",
		}); err != nil {
			t.Fatalf("CreateDBInstance(%s): %v", id, err)
		}
	}

	return storage
}

// newRunningInstance returns an EC2 storage holding one running instance.
func newRunningInstance(t *testing.T) (*ec2.MemoryStorage, string) {
	t.Helper()

	storage := ec2.NewMemoryStorage()

	instances, _, err := storage.RunInstances(t.Context(), &ec2.RunInstancesRequest{
		ImageID: "ami-12345678", InstanceType: "t2.micro", MinCount: 1, MaxCount: 1,
	})
	if err != nil {
		t.Fatalf("RunInstances: %v", err)
	}

	return storage, instances[0].InstanceID
}

func dbStatus(t *testing.T, storage rds.Storage, id string) string {
	t.Helper()

	instances, err := storage.DescribeDBInstances(t.Context(), id)
	if err != nil {
		t.Fatalf("DescribeDBInstances(%s): %v", id, err)
	}

	return instances[0].DBInstanceStatus
}

func stopRDSAction(ids ...string) *budgets.Action {
	return &budgets.Action{Definition: &budgets.Definition{SsmActionDefinition: &budgets.SsmActionDefinition{
		ActionSubType: "STOP_RDS_INSTANCES",
		InstanceIDs:   ids,
	}}}
}

// applyAction applies action and returns what it changed.
func applyAction(t *testing.T, target *budgetActionTarget, action *budgets.Action) []budgets.Change {
	t.Helper()

	planned, err := target.PlanAction(t.Context(), action)
	if err != nil {
		t.Fatalf("PlanAction: %v", err)
	}

	changes, err := target.ApplyAction(t.Context(), planned)
	if err != nil {
		t.Fatalf("ApplyAction: %v", err)
	}

	return changes
}

func reverseChanges(t *testing.T, target *budgetActionTarget, changes []budgets.Change) {
	t.Helper()

	if left, err := target.ReverseAction(t.Context(), changes); err != nil || len(left) != 0 {
		t.Fatalf("ReverseAction: left %v, error %v", left, err)
	}
}

// An instance that is already stopped must not make the action fail, and
// reversing must not start it.
func TestBudgetActionTarget_StopRDSInstances(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	storage := newStoppableDBs(t, "running", "stopped")

	if _, err := storage.StopDBInstance(ctx, "stopped"); err != nil {
		t.Fatalf("StopDBInstance: %v", err)
	}

	target := &budgetActionTarget{rds: storage}
	action := stopRDSAction("running", "stopped")

	changes := applyAction(t, target, action)

	if got := dbStatus(t, storage, "running"); got != rds.DBInstanceStatusStopped {
		t.Errorf("status after apply = %s, want %s", got, rds.DBInstanceStatusStopped)
	}

	reverseChanges(t, target, changes)

	if got := dbStatus(t, storage, "running"); got != rds.DBInstanceStatusAvailable {
		t.Errorf("status after reverse = %s, want %s", got, rds.DBInstanceStatusAvailable)
	}

	if got := dbStatus(t, storage, "stopped"); got != rds.DBInstanceStatusStopped {
		t.Errorf("status of the instance the action did not stop = %s, want %s", got, rds.DBInstanceStatusStopped)
	}
}

func TestBudgetActionTarget_RollsBackRDS(t *testing.T) {
	t.Parallel()

	storage := newStoppableDBs(t, "running")
	target := &budgetActionTarget{rds: storage}

	if _, err := target.PlanAction(t.Context(), stopRDSAction("running", "missing")); err == nil {
		t.Error("PlanAction with a missing instance succeeded")
	}

	// An instance that disappears between planning and applying.
	left, err := target.ApplyAction(t.Context(), definedChanges(stopRDSAction("running", "missing").Definition))
	if err == nil || len(left) != 0 {
		t.Fatalf("ApplyAction with a missing instance: left %v, error %v", left, err)
	}

	if got := dbStatus(t, storage, "running"); got != rds.DBInstanceStatusAvailable {
		t.Errorf("status after the failed apply = %s, want %s", got, rds.DBInstanceStatusAvailable)
	}
}

func TestBudgetActionTarget_RollsBackIAM(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	storage := iam.NewMemoryStorage()

	policy, err := storage.CreatePolicy(ctx, &iam.CreatePolicyRequest{PolicyName: "deny", PolicyDocument: `{}`})
	if err != nil {
		t.Fatalf("CreatePolicy: %v", err)
	}

	if _, err := storage.CreateRole(ctx, &iam.CreateRoleRequest{RoleName: "role", AssumeRolePolicyDocument: `{}`}); err != nil {
		t.Fatalf("CreateRole: %v", err)
	}

	target := &budgetActionTarget{iam: storage}
	action := &budgets.Action{Definition: &budgets.Definition{IamActionDefinition: &budgets.IamActionDefinition{
		PolicyArn: policy.Arn,
		Roles:     []string{"role", "missing"},
	}}}

	if _, err := target.ApplyAction(ctx, definedChanges(action.Definition)); err == nil {
		t.Fatal("ApplyAction with a missing role succeeded")
	}

	attached, err := storage.ListAttachedRolePolicies(ctx, "role")
	if err != nil {
		t.Fatalf("ListAttachedRolePolicies: %v", err)
	}

	if len(attached) != 0 {
		t.Errorf("policies left attached after the failed apply: %v", attached)
	}
}

func TestBudgetActionTarget_LeavesTerminatedInstances(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	storage, id := newRunningInstance(t)

	if _, err := storage.TerminateInstances(ctx, []string{id}); err != nil {
		t.Fatalf("TerminateInstances: %v", err)
	}

	target := &budgetActionTarget{ec2: storage}
	action := &budgets.Action{Definition: &budgets.Definition{SsmActionDefinition: &budgets.SsmActionDefinition{
		ActionSubType: actionSubTypeStopEC2,
		InstanceIDs:   []string{id},
	}}}

	if changes := applyAction(t, target, action); len(changes) != 0 {
		t.Errorf("changes on a terminated instance: %v", changes)
	}

	// An instance terminated after the action stopped it stays terminated.
	reverseChanges(t, target, []budgets.Change{{Kind: budgets.ChangeEC2Instance, Target: id}})

	state, err := target.ec2State(ctx, id)
	if err != nil {
		t.Fatalf("ec2State: %v", err)
	}

	if state != ec2.InstanceStateNameTerminated {
		t.Errorf("state = %s, want %s", state, ec2.InstanceStateNameTerminated)
	}
}

func TestBudgetActionTarget_AttachSCP(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	storage := organizations.NewMemoryStorage()

	if _, err := storage.CreateOrganization(ctx, "ALL"); err != nil {
		t.Fatalf("CreateOrganization: %v", err)
	}

	roots, _, err := storage.ListRoots(ctx, 1, "")
	if err != nil {
		t.Fatalf("ListRoots: %v", err)
	}

	unit, err := storage.CreateOrganizationalUnit(ctx, "workloads", roots[0].ID)
	if err != nil {
		t.Fatalf("CreateOrganizationalUnit: %v", err)
	}

	target := &budgetActionTarget{organizations: storage}
	action := &budgets.Action{Definition: &budgets.Definition{ScpActionDefinition: &budgets.ScpActionDefinition{
		PolicyID:  defaultSCP,
		TargetIDs: []string{unit.ID},
	}}}

	// A new unit already carries the default SCP, the only one kumo has.
	if err := storage.DetachPolicy(ctx, defaultSCP, unit.ID); err != nil {
		t.Fatalf("DetachPolicy: %v", err)
	}

	changes := applyAction(t, target, action)

	if err := storage.AttachPolicy(ctx, defaultSCP, unit.ID); err == nil {
		t.Error("attaching the policy again succeeded, so apply did not attach it")
	}

	reverseChanges(t, target, changes)

	if err := storage.AttachPolicy(ctx, defaultSCP, unit.ID); err != nil {
		t.Errorf("attaching after the reversal failed, so reverse did not detach it: %v", err)
	}
}

func TestBudgetActionTarget_UnavailableService(t *testing.T) {
	t.Parallel()

	target := &budgetActionTarget{}
	ids := []string{"id"}

	for name, d := range map[string]*budgets.Definition{
		"iam": {IamActionDefinition: &budgets.IamActionDefinition{Roles: ids}},
		"scp": {ScpActionDefinition: &budgets.ScpActionDefinition{TargetIDs: ids}},
		"ec2": {SsmActionDefinition: &budgets.SsmActionDefinition{ActionSubType: actionSubTypeStopEC2, InstanceIDs: ids}},
		"rds": {SsmActionDefinition: &budgets.SsmActionDefinition{InstanceIDs: ids}},
	} {
		action := &budgets.Action{Definition: d}

		_, planErr := target.PlanAction(t.Context(), action)
		_, applyErr := target.ApplyAction(t.Context(), definedChanges(d))
		_, reverseErr := target.ReverseAction(t.Context(), definedChanges(d))

		for _, err := range []error{planErr, applyErr, reverseErr} {
			if !errors.Is(err, errActionTargetUnavailable) {
				t.Errorf("%s: error = %v, want %v", name, err, errActionTargetUnavailable)
			}
		}
	}
}
