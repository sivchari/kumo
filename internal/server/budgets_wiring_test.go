package server

import (
	"errors"
	"testing"

	"github.com/sivchari/kumo/internal/service/budgets"
	"github.com/sivchari/kumo/internal/service/organizations"
	"github.com/sivchari/kumo/internal/service/rds"
)

func TestBudgetActionTarget_StopRDSInstances(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	storage := rds.NewMemoryStorage()

	if _, err := storage.CreateDBInstance(ctx, &rds.CreateDBInstanceInput{
		DBInstanceIdentifier: "db",
		DBInstanceClass:      "db.t3.micro",
		Engine:               "mariadb",
	}); err != nil {
		t.Fatalf("CreateDBInstance: %v", err)
	}

	target := &budgetActionTarget{rds: storage}
	action := &budgets.Action{Definition: &budgets.Definition{SsmActionDefinition: &budgets.SsmActionDefinition{
		ActionSubType: "STOP_RDS_INSTANCES",
		InstanceIDs:   []string{"db"},
	}}}

	status := func() string {
		instances, err := storage.DescribeDBInstances(ctx, "db")
		if err != nil {
			t.Fatalf("DescribeDBInstances: %v", err)
		}

		return instances[0].DBInstanceStatus
	}

	if err := target.ApplyAction(ctx, action); err != nil {
		t.Fatalf("ApplyAction: %v", err)
	}

	if got := status(); got != rds.DBInstanceStatusStopped {
		t.Errorf("status after apply = %s, want %s", got, rds.DBInstanceStatusStopped)
	}

	if err := target.ReverseAction(ctx, action); err != nil {
		t.Fatalf("ReverseAction: %v", err)
	}

	if got := status(); got != rds.DBInstanceStatusAvailable {
		t.Errorf("status after reverse = %s, want %s", got, rds.DBInstanceStatusAvailable)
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
		PolicyID:  "p-FullAWSAccess",
		TargetIDs: []string{unit.ID},
	}}}

	// A new unit already carries the default SCP, the only one kumo has.
	if err := storage.DetachPolicy(ctx, "p-FullAWSAccess", unit.ID); err != nil {
		t.Fatalf("DetachPolicy: %v", err)
	}

	if err := target.ApplyAction(ctx, action); err != nil {
		t.Fatalf("ApplyAction: %v", err)
	}

	if err := storage.AttachPolicy(ctx, "p-FullAWSAccess", unit.ID); err == nil {
		t.Error("attaching the policy again succeeded, so apply did not attach it")
	}

	if err := target.ReverseAction(ctx, action); err != nil {
		t.Fatalf("ReverseAction: %v", err)
	}

	if err := target.ReverseAction(ctx, action); err == nil {
		t.Error("reversing twice succeeded, want an error for the detached policy")
	}
}

func TestBudgetActionTarget_UnavailableService(t *testing.T) {
	t.Parallel()

	target := &budgetActionTarget{}

	for name, d := range map[string]*budgets.Definition{
		"iam": {IamActionDefinition: &budgets.IamActionDefinition{}},
		"scp": {ScpActionDefinition: &budgets.ScpActionDefinition{}},
		"ec2": {SsmActionDefinition: &budgets.SsmActionDefinition{ActionSubType: actionSubTypeStopEC2}},
		"rds": {SsmActionDefinition: &budgets.SsmActionDefinition{}},
	} {
		action := &budgets.Action{Definition: d}

		for _, run := range []error{target.ApplyAction(t.Context(), action), target.ReverseAction(t.Context(), action)} {
			if !errors.Is(run, errActionTargetUnavailable) {
				t.Errorf("%s: error = %v, want %v", name, run, errActionTargetUnavailable)
			}
		}
	}
}
