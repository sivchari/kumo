package ec2

import (
	"context"
	"errors"
	"slices"
	"testing"
)

const (
	cidrTenSlash16 = "10.0.0.0/16"

	// cidrOneNineTwo is the 192.168.0.0/16 range.
	cidrOneNineTwo = "192.168.0.0/16"

	// The VPC a revoke test puts its security group in.
	vpcSetupNonDefault = "non-default VPC"
	vpcSetupDefault    = "default VPC"
	vpcSetupNone       = "no VPC ID"
)

// TestRevokeSecurityGroupIngress_RemovesMatchingCIDR exercises the
// per-CIDR revoke semantics AWS implements: revoking
// `{tcp, 22, 22, [0.0.0.0/0]}` from a rule that authorized
// `{tcp, 22, 22, [0.0.0.0/0, 10.0.0.0/8]}` leaves only the
// `10.0.0.0/8` range. terraform aws_security_group relies on this when
// it re-applies a changed cidr_blocks list.
func TestRevokeSecurityGroupIngress_RemovesMatchingCIDR(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	store := NewMemoryStorage()

	vpc, err := store.CreateVpc(ctx, &CreateVpcRequest{CidrBlock: cidrTenSlash16})
	if err != nil {
		t.Fatalf("CreateVpc: %v", err)
	}

	sg, err := store.CreateSecurityGroup(ctx, &CreateSecurityGroupRequest{
		GroupName:        "revoke-test",
		GroupDescription: "revoke-test",
		VpcID:            vpc.VpcID,
	})
	if err != nil {
		t.Fatalf("CreateSecurityGroup: %v", err)
	}

	if err := store.AuthorizeSecurityGroupIngress(ctx, sg.GroupID, "", []IPPermission{{
		IPProtocol: protocolTCP,
		FromPort:   22,
		ToPort:     22,
		IPRanges: []IPRange{
			{CidrIP: cidrAllIPv4},
			{CidrIP: cidrTenSlash8},
		},
	}}); err != nil {
		t.Fatalf("AuthorizeSecurityGroupIngress: %v", err)
	}

	if err := store.RevokeSecurityGroupIngress(ctx, sg.GroupID, "", []IPPermission{{
		IPProtocol: protocolTCP,
		FromPort:   22,
		ToPort:     22,
		IPRanges:   []IPRange{{CidrIP: cidrAllIPv4}},
	}}); err != nil {
		t.Fatalf("RevokeSecurityGroupIngress: %v", err)
	}

	got, err := store.DescribeSecurityGroups(ctx, []string{sg.GroupID}, nil)
	if err != nil || len(got) != 1 {
		t.Fatalf("DescribeSecurityGroups: err=%v len=%d", err, len(got))
	}

	if len(got[0].IngressRules) != 1 {
		t.Fatalf("expected 1 surviving rule, got %d: %+v", len(got[0].IngressRules), got[0].IngressRules)
	}

	if len(got[0].IngressRules[0].IPRanges) != 1 || got[0].IngressRules[0].IPRanges[0].CidrIP != cidrTenSlash8 {
		t.Fatalf("expected only 10.0.0.0/8 to survive, got %+v", got[0].IngressRules[0].IPRanges)
	}
}

// TestRevokeSecurityGroupIngress_DropsRuleWhenAllCIDRsRemoved verifies
// that revoking the only CIDR on a rule deletes the whole rule entry,
// not just empties its IPRanges. AWS shows the SG with no entries for
// that proto/port combo afterwards.
func TestRevokeSecurityGroupIngress_DropsRuleWhenAllCIDRsRemoved(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	store := NewMemoryStorage()

	vpc, _ := store.CreateVpc(ctx, &CreateVpcRequest{CidrBlock: cidrTenSlash16})
	sg, _ := store.CreateSecurityGroup(ctx, &CreateSecurityGroupRequest{
		GroupName:        "drop-test",
		GroupDescription: "drop-test",
		VpcID:            vpc.VpcID,
	})

	_ = store.AuthorizeSecurityGroupIngress(ctx, sg.GroupID, "", []IPPermission{{
		IPProtocol: protocolTCP, FromPort: 22, ToPort: 22,
		IPRanges: []IPRange{{CidrIP: cidrAllIPv4}},
	}})

	if err := store.RevokeSecurityGroupIngress(ctx, sg.GroupID, "", []IPPermission{{
		IPProtocol: protocolTCP, FromPort: 22, ToPort: 22,
		IPRanges: []IPRange{{CidrIP: cidrAllIPv4}},
	}}); err != nil {
		t.Fatalf("revoke: %v", err)
	}

	got, _ := store.DescribeSecurityGroups(ctx, []string{sg.GroupID}, nil)
	if len(got[0].IngressRules) != 0 {
		t.Fatalf("expected 0 rules after revoking only CIDR, got %d: %+v",
			len(got[0].IngressRules), got[0].IngressRules)
	}
}

// TestRevokeSecurityGroupEgress mirrors the ingress drop case.
func TestRevokeSecurityGroupEgress(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	store := NewMemoryStorage()

	vpc, _ := store.CreateVpc(ctx, &CreateVpcRequest{CidrBlock: cidrTenSlash16})
	sg, _ := store.CreateSecurityGroup(ctx, &CreateSecurityGroupRequest{
		GroupName:        "egress-test",
		GroupDescription: "egress-test",
		VpcID:            vpc.VpcID,
	})

	_ = store.AuthorizeSecurityGroupEgress(ctx, sg.GroupID, []IPPermission{{
		IPProtocol: "-1", FromPort: 0, ToPort: 0,
		IPRanges: []IPRange{{CidrIP: cidrAllIPv4}},
	}})

	if err := store.RevokeSecurityGroupEgress(ctx, sg.GroupID, []IPPermission{{
		IPProtocol: "-1", FromPort: 0, ToPort: 0,
		IPRanges: []IPRange{{CidrIP: cidrAllIPv4}},
	}}); err != nil {
		t.Fatalf("revoke egress: %v", err)
	}

	got, _ := store.DescribeSecurityGroups(ctx, []string{sg.GroupID}, nil)
	if len(got[0].EgressRules) != 0 {
		t.Fatalf("expected 0 egress rules after revoke, got %d", len(got[0].EgressRules))
	}
}

// TestRevokeSecurityGroup_NotFound returns the AWS-style error code
// when the SG doesn't exist. terraform doesn't currently rely on the
// distinction (it surfaces any 4xx), but staying close to AWS keeps
// the door open for stricter consumers.
func TestRevokeSecurityGroup_NotFound(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	store := NewMemoryStorage()

	err := store.RevokeSecurityGroupIngress(ctx, "sg-doesnotexist", "", nil)
	if err == nil {
		t.Fatal("expected error revoking from missing SG")
	}

	var ec2Err *Error
	if !errors.As(err, &ec2Err) || ec2Err.Code != errCodeInvalidGroupNotFound {
		t.Fatalf("expected InvalidGroup.NotFound, got %v", err)
	}
}

// newUnmatchedRevokeGroup creates a security group that holds one rule on tcp
// port 22 from 10.0.0.0/8 on the side given, in the kind of VPC the setup names.
func newUnmatchedRevokeGroup(t *testing.T, setup string, egress bool) (*MemoryStorage, string) {
	t.Helper()

	ctx := t.Context()
	store := NewMemoryStorage()
	req := &CreateSecurityGroupRequest{GroupName: "unmatched", GroupDescription: "unmatched"}

	if setup != vpcSetupNone {
		vpc, err := store.CreateVpc(ctx, &CreateVpcRequest{CidrBlock: cidrTenSlash16})
		if err != nil {
			t.Fatal(err)
		}

		store.Vpcs[vpc.VpcID].IsDefault = setup == vpcSetupDefault
		req.VpcID = vpc.VpcID
	}

	sg, err := store.CreateSecurityGroup(ctx, req)
	if err != nil {
		t.Fatal(err)
	}

	held := IPPermission{IPProtocol: protocolTCP, FromPort: 22, ToPort: 22, IPRanges: []IPRange{{CidrIP: cidrTenSlash8}}}

	if _, err := store.AuthorizeSecurityGroupRules(ctx, sg.GroupID, "", egress, []IPPermission{held}, nil); err != nil {
		t.Fatal(err)
	}

	return store, sg.GroupID
}

// authorizedRuleCount returns the number of rules of the group other than the
// default egress rule. The default group of its VPC holds rules of its own.
func authorizedRuleCount(t *testing.T, store *MemoryStorage, groupID string) int {
	t.Helper()

	all, err := store.DescribeSecurityGroupRules(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	return len(withoutDefaultEgress(slices.DeleteFunc(all, func(r *SecurityGroupRule) bool { return r.GroupID != groupID })))
}

// TestRevokeSecurityGroupRules_UnmatchedPermission checks the two outcomes AWS
// documents for a revoke that names a rule the group does not hold: an error
// that revokes nothing outside the default VPC, and a success that lists the
// unknown permissions inside it.
func TestRevokeSecurityGroupRules_UnmatchedPermission(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		setup   string
		egress  bool
		wantErr bool
	}{
		{name: "ingress in a non-default VPC", setup: vpcSetupNonDefault, wantErr: true},
		{name: "egress in a non-default VPC", setup: vpcSetupNonDefault, egress: true, wantErr: true},
		{name: "ingress in the default VPC", setup: vpcSetupDefault},
		{name: "egress in the default VPC", setup: vpcSetupDefault, egress: true},
		{name: "ingress of a group created without a VPC ID", setup: vpcSetupNone},
		{name: "egress of a group created without a VPC ID", setup: vpcSetupNone, egress: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			store, groupID := newUnmatchedRevokeGroup(t, tt.setup, tt.egress)

			held := IPPermission{IPProtocol: protocolTCP, FromPort: 22, ToPort: 22, IPRanges: []IPRange{{CidrIP: cidrTenSlash8}}}
			missing := IPPermission{IPProtocol: protocolTCP, FromPort: 80, ToPort: 80, IPRanges: []IPRange{{CidrIP: cidrOneNineTwo}}}

			res, err := store.RevokeSecurityGroupRulesDetailed(t.Context(), groupID, "", tt.egress, []IPPermission{held, missing}, nil)

			left := authorizedRuleCount(t, store, groupID)

			if tt.wantErr {
				var ec2Err *Error
				if !errors.As(err, &ec2Err) || ec2Err.Code != errCodeInvalidPermissionNotFound {
					t.Fatalf("revoke = %v, want %s", err, errCodeInvalidPermissionNotFound)
				}

				if left != 1 {
					t.Errorf("%d rules left, want the failed revoke to remove none", left)
				}

				return
			}

			if err != nil {
				t.Fatal(err)
			}

			if len(res.Revoked) != 1 || res.Revoked[0].FromPort != 22 {
				t.Errorf("revoked %+v, want only the rule that matched", res.Revoked)
			}

			if len(res.Unknown) != 1 || res.Unknown[0].FromPort != 80 || res.Unknown[0].IPRanges[0].CidrIP != cidrOneNineTwo {
				t.Errorf("unknown %+v, want the permission that matched no rule", res.Unknown)
			}

			if left != 0 {
				t.Errorf("%d rules left, want the matching rule revoked", left)
			}
		})
	}
}
