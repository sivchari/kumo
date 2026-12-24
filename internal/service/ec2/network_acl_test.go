package ec2

import (
	"slices"
	"testing"
)

// associatedSubnets returns the IDs of the subnets of the network ACL, sorted.
func associatedSubnets(acl *NetworkACL) []string {
	ids := make([]string, 0, len(acl.Associations))
	for _, a := range acl.Associations {
		ids = append(ids, a.SubnetID)
	}

	slices.Sort(ids)

	return ids
}

func TestMemoryStorage_UnmarshalJSON_DefaultNetworkACL(t *testing.T) {
	t.Parallel()

	const state = `{
		"vpcs": {"vpc-1": {"VpcID": "vpc-1", "CidrBlock": "10.1.0.0/16"}},
		"subnets": {
			"subnet-1": {"SubnetID": "subnet-1", "VpcID": "vpc-1", "CidrBlock": "10.1.1.0/24"},
			"subnet-2": {"SubnetID": "subnet-2", "VpcID": "vpc-1", "CidrBlock": "10.1.2.0/24"}
		}
	}`

	acl := loadState(t, state).defaultNetworkACLLocked("vpc-1")
	if acl == nil {
		t.Fatal("vpc-1 has no default network ACL")
	}

	if got := associatedSubnets(acl); !slices.Equal(got, []string{"subnet-1", "subnet-2"}) {
		t.Errorf("associated subnets = %v, want both of the VPC", got)
	}

	// An allow and a deny rule in each direction.
	if len(acl.Entries) != 4 {
		t.Errorf("entries = %+v, want 4", acl.Entries)
	}

	// The IDs do not depend on the state having been saved after a load.
	again := loadState(t, state).defaultNetworkACLLocked("vpc-1")
	if again.NetworkACLID != acl.NetworkACLID {
		t.Errorf("ACL ID changed between loads: %s, then %s", acl.NetworkACLID, again.NetworkACLID)
	}

	for _, a := range acl.Associations {
		if !slices.Contains(again.Associations, a) {
			t.Errorf("association %+v changed between loads: %+v", a, again.Associations)
		}
	}
}

// Loading state that has network ACLs keeps each subnet where it is.
func TestMemoryStorage_UnmarshalJSON_CustomNetworkACL(t *testing.T) {
	t.Parallel()

	store := loadState(t, `{
		"vpcs": {"vpc-1": {"VpcID": "vpc-1", "CidrBlock": "10.1.0.0/16"}},
		"subnets": {"subnet-1": {"SubnetID": "subnet-1", "VpcID": "vpc-1", "CidrBlock": "10.1.1.0/24"}},
		"networkAcls": {
			"acl-default": {"NetworkACLID": "acl-default", "VpcID": "vpc-1", "IsDefault": true},
			"acl-mine": {"NetworkACLID": "acl-mine", "VpcID": "vpc-1", "Associations": [
				{"NetworkACLAssociationID": "aclassoc-1", "NetworkACLID": "acl-mine", "SubnetID": "subnet-1"}
			]}
		}
	}`)

	if len(store.NetworkACLs) != 2 {
		t.Fatalf("network ACLs = %d, want the stored 2", len(store.NetworkACLs))
	}

	if got := associatedSubnets(store.NetworkACLs["acl-default"]); len(got) != 0 {
		t.Errorf("subnets of the default ACL = %v, want none", got)
	}

	if got := associatedSubnets(store.NetworkACLs["acl-mine"]); !slices.Equal(got, []string{"subnet-1"}) {
		t.Errorf("subnets of acl-mine = %v, want subnet-1", got)
	}
}
