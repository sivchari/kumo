package ec2

import (
	"errors"
	"testing"
)

// Groups whose names differ only in case, which earlier versions accepted, keep
// loading and can each be deleted; no further spelling of the name is accepted.
func TestSecurityGroupName_StoredCaseVariants(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	store := loadState(t, `{
		"vpcs": {"vpc-1": {"VpcID": "vpc-1", "CidrBlock": "10.1.0.0/16"}},
		"securityGroups": {
			"sg-lower": {"GroupID": "sg-lower", "GroupName": "cache", "VpcID": "vpc-1"},
			"sg-upper": {"GroupID": "sg-upper", "GroupName": "Cache", "VpcID": "vpc-1"}
		}
	}`)

	_, err := store.CreateSecurityGroup(ctx, &CreateSecurityGroupRequest{
		GroupName: "CACHE", GroupDescription: "third spelling", VpcID: "vpc-1",
	})

	var ec2Err *Error
	if !errors.As(err, &ec2Err) || ec2Err.Code != errCodeInvalidGroupDuplicate {
		t.Fatalf("third spelling = %v, want %s", err, errCodeInvalidGroupDuplicate)
	}

	for _, id := range []string{"sg-lower", "sg-upper"} {
		if err := store.DeleteSecurityGroup(ctx, id, ""); err != nil {
			t.Fatalf("delete %s: %v", id, err)
		}
	}
}

// A lookup ignores case, and picks one group among stored case variants.
func TestSecurityGroupName_LookupAmongStoredCaseVariants(t *testing.T) {
	t.Parallel()

	store := loadState(t, `{
		"securityGroups": {
			"sg-b": {"GroupID": "sg-b", "GroupName": "cache"},
			"sg-a": {"GroupID": "sg-a", "GroupName": "Cache"}
		}
	}`)

	for name, want := range map[string]string{"cache": "sg-b", "Cache": "sg-a", "CACHE": "sg-a"} {
		got, err := store.DescribeSecurityGroups(t.Context(), nil, []string{name})
		if err != nil || len(got) != 1 || got[0].GroupID != want {
			t.Errorf("DescribeSecurityGroups(%q) = %v, %v; want %s", name, got, err, want)
		}
	}
}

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

// One ID or name of no group fails the whole call, and a name is of the
// default VPC.
func TestDescribeSecurityGroups_Unknown(t *testing.T) {
	t.Parallel()

	store := loadState(t, `{
		"vpcs": {"vpc-0a": {"VpcID": "vpc-0a", "CidrBlock": "10.0.0.0/16", "IsDefault": true}},
		"securityGroups": {"sg-0a": {"GroupID": "sg-0a", "GroupName": "held", "VpcID": "vpc-0a"}}
	}`)

	tests := map[string]struct {
		ids, names []string
		want       string
	}{
		"unknown ID":   {ids: []string{"sg-0a", "sg-0b"}, want: "The security group 'sg-0b' does not exist"},
		"unknown name": {names: []string{"held", "lost"}, want: "The security group 'lost' does not exist"},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			got, err := store.DescribeSecurityGroups(t.Context(), tt.ids, tt.names)

			var ec2Err *Error
			if !errors.As(err, &ec2Err) || ec2Err.Code != errCodeInvalidGroupNotFound || ec2Err.Message != tt.want {
				t.Errorf("DescribeSecurityGroups = %v, %v; want %s", got, err, tt.want)
			}
		})
	}
}
