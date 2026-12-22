package server

import (
	"testing"

	"github.com/sivchari/kumo/internal/service/budgets"
	"github.com/sivchari/kumo/internal/service/ec2"
	"github.com/sivchari/kumo/internal/service/organizations"
)

// What someone else does between planning and applying is not the action's
// change, so reversing must leave it alone.
func TestBudgetActionTarget_SkipsInstanceStoppedAfterPlanning(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	storage, id := newRunningInstance(t)
	target := &budgetActionTarget{ec2: storage}

	planned, err := target.PlanAction(ctx, &budgets.Action{Definition: &budgets.Definition{
		SsmActionDefinition: &budgets.SsmActionDefinition{ActionSubType: actionSubTypeStopEC2, InstanceIDs: []string{id}},
	}})
	if err != nil {
		t.Fatalf("PlanAction: %v", err)
	}

	if _, err := storage.StopInstances(ctx, []string{id}); err != nil {
		t.Fatalf("StopInstances: %v", err)
	}

	changes, err := target.ApplyAction(ctx, planned)
	if err != nil || len(changes) != 0 {
		t.Errorf("ApplyAction = %v, %v, want no changes", changes, err)
	}
}

func TestBudgetActionTarget_SkipsSCPAttachedAfterPlanning(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	storage, unit := newUnitWithoutSCP(t)
	target := &budgetActionTarget{organizations: storage}

	planned, err := target.PlanAction(ctx, &budgets.Action{Definition: &budgets.Definition{
		ScpActionDefinition: &budgets.ScpActionDefinition{PolicyID: defaultSCP, TargetIDs: []string{unit}},
	}})
	if err != nil {
		t.Fatalf("PlanAction: %v", err)
	}

	if err := storage.AttachPolicy(ctx, defaultSCP, unit); err != nil {
		t.Fatalf("AttachPolicy: %v", err)
	}

	changes, err := target.ApplyAction(ctx, planned)
	if err != nil || len(changes) != 0 {
		t.Errorf("ApplyAction = %v, %v, want no changes", changes, err)
	}
}

func TestBudgetActionTarget_StopsRunningInstance(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	storage, id := newRunningInstance(t)
	target := &budgetActionTarget{ec2: storage}
	changes := applyAction(t, target, &budgets.Action{Definition: &budgets.Definition{
		SsmActionDefinition: &budgets.SsmActionDefinition{ActionSubType: actionSubTypeStopEC2, InstanceIDs: []string{id}},
	}})

	if len(changes) != 1 {
		t.Fatalf("changes = %v, want the stopped instance", changes)
	}

	reverseChanges(t, target, changes)

	state, err := target.ec2State(ctx, id)
	if err != nil {
		t.Fatalf("ec2State: %v", err)
	}

	if state != ec2.InstanceStateNameRunning {
		t.Errorf("state after reversing = %s, want %s", state, ec2.InstanceStateNameRunning)
	}
}

// newUnitWithoutSCP returns an organizational unit that does not carry the
// default SCP, the only one kumo has.
func newUnitWithoutSCP(t *testing.T) (*organizations.MemoryStorage, string) {
	t.Helper()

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

	if err := storage.DetachPolicy(ctx, defaultSCP, unit.ID); err != nil {
		t.Fatalf("DetachPolicy: %v", err)
	}

	return storage, unit.ID
}
