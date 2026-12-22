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

// An instance that is already stopped must not make the action fail.
func TestBudgetActionTarget_StopRDSInstances(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	storage := newStoppableDBs(t, "running", "stopped")

	if _, err := storage.StopDBInstance(ctx, "stopped"); err != nil {
		t.Fatalf("StopDBInstance: %v", err)
	}

	target := &budgetActionTarget{rds: storage}
	action := stopRDSAction("running", "stopped")

	if err := target.ApplyAction(ctx, action); err != nil {
		t.Fatalf("ApplyAction: %v", err)
	}

	if got := dbStatus(t, storage, "running"); got != rds.DBInstanceStatusStopped {
		t.Errorf("status after apply = %s, want %s", got, rds.DBInstanceStatusStopped)
	}

	if err := target.ReverseAction(ctx, action); err != nil {
		t.Fatalf("ReverseAction: %v", err)
	}

	if got := dbStatus(t, storage, "running"); got != rds.DBInstanceStatusAvailable {
		t.Errorf("status after reverse = %s, want %s", got, rds.DBInstanceStatusAvailable)
	}
}

func TestBudgetActionTarget_RollsBackRDS(t *testing.T) {
	t.Parallel()

	storage := newStoppableDBs(t, "running")
	target := &budgetActionTarget{rds: storage}

	if err := target.ApplyAction(t.Context(), stopRDSAction("running", "missing")); err == nil {
		t.Fatal("ApplyAction with a missing instance succeeded")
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

	if err := target.ApplyAction(ctx, action); err == nil {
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
	storage := ec2.NewMemoryStorage()

	instances, _, err := storage.RunInstances(ctx, &ec2.RunInstancesRequest{
		ImageID: "ami-12345678", InstanceType: "t2.micro", MinCount: 1, MaxCount: 1,
	})
	if err != nil {
		t.Fatalf("RunInstances: %v", err)
	}

	id := instances[0].InstanceID

	if _, err := storage.TerminateInstances(ctx, []string{id}); err != nil {
		t.Fatalf("TerminateInstances: %v", err)
	}

	target := &budgetActionTarget{ec2: storage}
	action := &budgets.Action{Definition: &budgets.Definition{SsmActionDefinition: &budgets.SsmActionDefinition{
		ActionSubType: actionSubTypeStopEC2,
		InstanceIDs:   []string{id},
	}}}

	for _, run := range []error{target.ApplyAction(ctx, action), target.ReverseAction(ctx, action)} {
		if run != nil {
			t.Fatalf("executing on a terminated instance: %v", run)
		}
	}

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

	if err := target.ApplyAction(ctx, action); err != nil {
		t.Fatalf("ApplyAction: %v", err)
	}

	if err := storage.AttachPolicy(ctx, defaultSCP, unit.ID); err == nil {
		t.Error("attaching the policy again succeeded, so apply did not attach it")
	}

	if err := target.ReverseAction(ctx, action); err != nil {
		t.Fatalf("ReverseAction: %v", err)
	}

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

		for _, run := range []error{target.ApplyAction(t.Context(), action), target.ReverseAction(t.Context(), action)} {
			if !errors.Is(run, errActionTargetUnavailable) {
				t.Errorf("%s: error = %v, want %v", name, run, errActionTargetUnavailable)
			}
		}
	}
}
