package ec2

import (
	"errors"
	"testing"
)

// TestSecurityGroupName_DefaultVPCScope checks that a group created without a
// VPC ID and a group that names the default VPC by ID share one name scope,
// which a group of another VPC does not.
func TestSecurityGroupName_DefaultVPCScope(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	store := NewMemoryStorage()

	defaultVPC, err := store.CreateVpc(ctx, &CreateVpcRequest{CidrBlock: cidrTenSlash16})
	if err != nil {
		t.Fatal(err)
	}

	store.Vpcs[defaultVPC.VpcID].IsDefault = true

	other, err := store.CreateVpc(ctx, &CreateVpcRequest{CidrBlock: "10.1.0.0/16"})
	if err != nil {
		t.Fatal(err)
	}

	const name = "web"

	implicit, err := store.CreateSecurityGroup(ctx, &CreateSecurityGroupRequest{GroupName: name, GroupDescription: name})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := store.CreateSecurityGroup(ctx, &CreateSecurityGroupRequest{GroupName: name, GroupDescription: name, VpcID: other.VpcID}); err != nil {
		t.Fatalf("same name in another VPC: %v", err)
	}

	_, err = store.CreateSecurityGroup(ctx, &CreateSecurityGroupRequest{GroupName: name, GroupDescription: name, VpcID: defaultVPC.VpcID})

	var ec2Err *Error
	if !errors.As(err, &ec2Err) || ec2Err.Code != errCodeInvalidGroupDuplicate {
		t.Fatalf("same name in the default VPC by ID = %v, want %s", err, errCodeInvalidGroupDuplicate)
	}

	got, err := store.DescribeSecurityGroups(ctx, nil, []string{name})
	if err != nil || len(got) != 1 || got[0].GroupID != implicit.GroupID {
		t.Fatalf("DescribeSecurityGroups by name = %v, %v; want only %s", got, err, implicit.GroupID)
	}
}
