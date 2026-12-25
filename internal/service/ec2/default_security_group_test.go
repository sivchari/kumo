package ec2

import "testing"

// defaultGroups returns the groups named "default" of the VPC.
func defaultGroups(store *MemoryStorage, vpcID string) []*SecurityGroup {
	var out []*SecurityGroup

	for _, sg := range store.SecurityGroups {
		if sg.VpcID == vpcID && sg.GroupName == DefaultSecurityGroupName {
			out = append(out, sg)
		}
	}

	return out
}

func TestMemoryStorage_UnmarshalJSON_DefaultSecurityGroup(t *testing.T) {
	t.Parallel()

	const state = `{"vpcs": {"vpc-1": {"VpcID": "vpc-1", "CidrBlock": "10.1.0.0/16"}}}`

	store := loadState(t, state)

	got := defaultGroups(store, "vpc-1")
	if len(got) != 1 || len(got[0].IngressRules) != 1 || len(got[0].EgressRules) != 1 {
		t.Fatalf("default groups of vpc-1 = %+v, want one with its rules", got)
	}

	ingress := got[0].IngressRules[0].UserIDGroupPairs
	if len(ingress) != 1 || ingress[0].GroupID != got[0].GroupID || ingress[0].RuleID == "" {
		t.Errorf("ingress = %+v, want the group itself with a rule ID", ingress)
	}

	// The IDs do not depend on the state having been saved after a load.
	again := defaultGroups(loadState(t, state), "vpc-1")
	if again[0].GroupID != got[0].GroupID || again[0].IngressRules[0].UserIDGroupPairs[0].RuleID != ingress[0].RuleID ||
		again[0].EgressRules[0].IPRanges[0].RuleID != got[0].EgressRules[0].IPRanges[0].RuleID {
		t.Errorf("IDs changed between loads: %+v, then %+v", got[0], again[0])
	}
}

// A group the user named "default" in a VPC is the VPC's default group from the
// next load on.
func TestMemoryStorage_UnmarshalJSON_UserGroupNamedDefault(t *testing.T) {
	t.Parallel()

	store := loadState(t, `{
		"vpcs": {"vpc-2": {"VpcID": "vpc-2", "CidrBlock": "10.2.0.0/16"}},
		"securityGroups": {"sg-mine": {"GroupID": "sg-mine", "GroupName": "default", "Description": "mine", "VpcID": "vpc-2"}}
	}`)

	mine := defaultGroups(store, "vpc-2")
	if len(mine) != 1 || mine[0].GroupID != "sg-mine" || mine[0].Description != "mine" || len(mine[0].IngressRules) != 0 {
		t.Fatalf("default groups of vpc-2 = %+v, want the stored one unchanged", mine)
	}

	if err := store.DeleteSecurityGroup(t.Context(), "sg-mine", ""); err == nil {
		t.Error("the stored group can be deleted, want it to be the VPC's default group")
	}

	if err := store.DeleteVpc(t.Context(), "vpc-2"); err != nil {
		t.Fatal(err)
	}

	if _, ok := store.SecurityGroups["sg-mine"]; ok {
		t.Error("the default group outlived its VPC")
	}
}

// Of several groups named "default" in a VPC, which only an edited state holds,
// the one with the smallest ID is the default and the others are ordinary.
func TestMemoryStorage_UnmarshalJSON_SeveralGroupsNamedDefault(t *testing.T) {
	t.Parallel()

	store := loadState(t, `{
		"vpcs": {"vpc-3": {"VpcID": "vpc-3", "CidrBlock": "10.3.0.0/16"}},
		"securityGroups": {
			"sg-b": {"GroupID": "sg-b", "GroupName": "default", "VpcID": "vpc-3"},
			"sg-a": {"GroupID": "sg-a", "GroupName": "default", "VpcID": "vpc-3"}
		}
	}`)

	if got := len(defaultGroups(store, "vpc-3")); got != 2 {
		t.Fatalf("groups named default = %d, want the two stored ones only", got)
	}

	if err := store.DeleteSecurityGroup(t.Context(), "sg-a", ""); err == nil {
		t.Error("sg-a can be deleted, want it to be the VPC's default group")
	}

	if err := store.DeleteVpc(t.Context(), "vpc-3"); err == nil {
		t.Fatal("the VPC was deleted with another group left in it")
	}

	if err := store.DeleteSecurityGroup(t.Context(), "sg-b", ""); err != nil {
		t.Fatal(err)
	}

	if err := store.DeleteVpc(t.Context(), "vpc-3"); err != nil {
		t.Fatal(err)
	}

	if len(store.SecurityGroups) != 0 {
		t.Errorf("groups left = %v, want none", store.SecurityGroups)
	}
}

// A group named "default" whose VPC is gone, which earlier versions could
// leave behind, is an ordinary group.
func TestMemoryStorage_DeleteSecurityGroup_OrphanedDefault(t *testing.T) {
	t.Parallel()

	store := loadState(t, `{"securityGroups": {"sg-1": {"GroupID": "sg-1", "GroupName": "default", "VpcID": "vpc-gone"}}}`)

	if err := store.DeleteSecurityGroup(t.Context(), "sg-1", ""); err != nil {
		t.Fatal(err)
	}
}
