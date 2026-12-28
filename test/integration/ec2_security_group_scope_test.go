//go:build integration

package integration

import (
	"context"
	"sort"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/sivchari/golden"
)

// newTestVpc creates a VPC that is deleted when the test ends and returns its
// ID. It is registered before any security group the test creates in it, so the
// groups are deleted first.
func newTestVpc(t *testing.T, client *ec2.Client, cidr string) string {
	t.Helper()

	out, err := client.CreateVpc(t.Context(), &ec2.CreateVpcInput{CidrBlock: aws.String(cidr)})
	if err != nil {
		t.Fatalf("failed to create VPC %s: %v", cidr, err)
	}

	id := aws.ToString(out.Vpc.VpcId)

	t.Cleanup(func() {
		_, _ = client.DeleteVpc(context.Background(), &ec2.DeleteVpcInput{VpcId: aws.String(id)})
	})

	return id
}

// createSecurityGroupIn creates a security group in vpcID, or in the default
// VPC when vpcID is empty, and deletes it when the test ends.
func createSecurityGroupIn(t *testing.T, client *ec2.Client, name, vpcID string) (string, error) {
	t.Helper()

	in := &ec2.CreateSecurityGroupInput{GroupName: aws.String(name), Description: aws.String(name)}
	if vpcID != "" {
		in.VpcId = aws.String(vpcID)
	}

	out, err := client.CreateSecurityGroup(t.Context(), in)
	if err != nil {
		return "", err
	}

	id := aws.ToString(out.GroupId)

	t.Cleanup(func() {
		_, _ = client.DeleteSecurityGroup(context.Background(), &ec2.DeleteSecurityGroupInput{GroupId: aws.String(id)})
	})

	return id, nil
}

func mustCreateSecurityGroupIn(t *testing.T, client *ec2.Client, name, vpcID string) string {
	t.Helper()

	id, err := createSecurityGroupIn(t, client, name, vpcID)
	if err != nil {
		t.Fatalf("failed to create security group %s in %q: %v", name, vpcID, err)
	}

	return id
}

// describeGroupIDsByFilter returns the sorted IDs of the groups the filters select.
func describeGroupIDsByFilter(t *testing.T, client *ec2.Client, filters ...types.Filter) []string {
	t.Helper()

	out, err := client.DescribeSecurityGroups(t.Context(), &ec2.DescribeSecurityGroupsInput{Filters: filters})
	if err != nil {
		t.Fatalf("failed to describe security groups: %v", err)
	}

	ids := make([]string, 0, len(out.SecurityGroups))
	for _, g := range out.SecurityGroups {
		ids = append(ids, aws.ToString(g.GroupId))
	}

	sort.Strings(ids)

	return ids
}

func sortedIDs(ids ...string) []string {
	sort.Strings(ids)

	return ids
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}

	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}

	return true
}

func groupNameFilter(name string) types.Filter {
	return types.Filter{Name: aws.String("group-name"), Values: []string{name}}
}

func vpcIDFilter(id string) types.Filter {
	return types.Filter{Name: aws.String("vpc-id"), Values: []string{id}}
}

// The names of one VPC are compared without case; another VPC may use the same
// one in any spelling.
func TestEC2_SecurityGroupName_Case(t *testing.T) {
	client := newEC2Client(t)
	vpcID := newTestVpc(t, client, "10.147.0.0/16")
	otherID := newTestVpc(t, client, "10.148.0.0/16")
	mustCreateSecurityGroupIn(t, client, "kumo-test-sg-case", vpcID)

	_, err := createSecurityGroupIn(t, client, "Kumo-Test-SG-Case", vpcID)
	golden.New(t, golden.WithIgnoreFields("Message")).Assert(t.Name()+"_duplicate", asEC2APIError(t, err))

	if !strings.Contains(err.Error(), "'Kumo-Test-SG-Case'") {
		t.Errorf("duplicate error %q does not name the requested group", err)
	}

	mustCreateSecurityGroupIn(t, client, "Kumo-Test-SG-Case", otherID)
}

// TestEC2_SecurityGroupName_LookupIgnoresCase checks that the actions that
// take a group name find the group whatever the case.
func TestEC2_SecurityGroupName_LookupIgnoresCase(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()

	const name = "kumo-test-sg-lookup"

	id := mustCreateSecurityGroupIn(t, client, name, "")
	sourceID := mustCreateSecurityGroupIn(t, client, name+"-source", "")
	otherCase := aws.String("Kumo-Test-SG-Lookup")

	described, err := client.DescribeSecurityGroups(ctx, &ec2.DescribeSecurityGroupsInput{GroupNames: []string{*otherCase}})
	if err != nil {
		t.Fatal(err)
	}

	if len(described.SecurityGroups) != 1 || aws.ToString(described.SecurityGroups[0].GroupId) != id {
		t.Errorf("GroupNames = %v, want the group %s", described.SecurityGroups, id)
	}

	permissions := []types.IpPermission{{
		IpProtocol: aws.String("tcp"),
		FromPort:   aws.Int32(22),
		ToPort:     aws.Int32(22),
		UserIdGroupPairs: []types.UserIdGroupPair{
			{GroupName: aws.String(strings.ToUpper(name) + "-SOURCE")},
		},
	}}

	authorized, err := client.AuthorizeSecurityGroupIngress(ctx, &ec2.AuthorizeSecurityGroupIngressInput{
		GroupName:     otherCase,
		IpPermissions: permissions,
	})
	if err != nil {
		t.Fatal(err)
	}

	rules := authorized.SecurityGroupRules
	if len(rules) != 1 || aws.ToString(rules[0].GroupId) != id ||
		rules[0].ReferencedGroupInfo == nil || aws.ToString(rules[0].ReferencedGroupInfo.GroupId) != sourceID {
		t.Fatalf("authorized rules = %+v, want one of %s referencing %s", rules, id, sourceID)
	}

	_, err = client.RevokeSecurityGroupIngress(ctx, &ec2.RevokeSecurityGroupIngressInput{
		GroupName:     otherCase,
		IpPermissions: permissions,
	})
	if err != nil {
		t.Fatal(err)
	}

	left, err := client.DescribeSecurityGroups(ctx, &ec2.DescribeSecurityGroupsInput{GroupIds: []string{id}})
	if err != nil {
		t.Fatal(err)
	}

	if len(left.SecurityGroups) != 1 || len(left.SecurityGroups[0].IpPermissions) != 0 {
		t.Errorf("rules after revoking by name = %+v", left.SecurityGroups)
	}

	if _, err := client.DeleteSecurityGroup(ctx, &ec2.DeleteSecurityGroupInput{GroupName: otherCase}); err != nil {
		t.Fatal(err)
	}

	_, err = client.DeleteSecurityGroup(ctx, &ec2.DeleteSecurityGroupInput{GroupName: otherCase})
	golden.New(t).Assert(t.Name()+"_delete_unknown", asEC2APIError(t, err))
}

// TestEC2_SecurityGroupName_PerVPC checks that a group name is unique within a
// VPC rather than across all of them. A group created without a VpcId lives in
// the default VPC and has a scope of its own.
func TestEC2_SecurityGroupName_PerVPC(t *testing.T) {
	client := newEC2Client(t)

	const name = "kumo-test-sg-per-vpc"

	vpcA := newTestVpc(t, client, "10.10.0.0/16")
	vpcB := newTestVpc(t, client, "10.11.0.0/16")

	inA := mustCreateSecurityGroupIn(t, client, name, vpcA)
	inB := mustCreateSecurityGroupIn(t, client, name, vpcB)
	inDefault := mustCreateSecurityGroupIn(t, client, name, "")

	_, err := createSecurityGroupIn(t, client, name, vpcA)
	golden.New(t, golden.WithIgnoreFields("Message")).Assert(t.Name()+"_duplicate_in_vpc", asEC2APIError(t, err))

	if !strings.Contains(err.Error(), vpcA) {
		t.Errorf("duplicate error %q does not name the VPC %s", err, vpcA)
	}

	_, err = createSecurityGroupIn(t, client, name, "")
	golden.New(t).Assert(t.Name()+"_duplicate_in_default_vpc", asEC2APIError(t, err))

	if got, want := describeGroupIDsByFilter(t, client, groupNameFilter(name)), sortedIDs(inA, inB, inDefault); !equalStrings(got, want) {
		t.Errorf("group-name filter = %v, want %v", got, want)
	}

	if got, want := describeGroupIDsByFilter(t, client, groupNameFilter(name), vpcIDFilter(vpcB)), []string{inB}; !equalStrings(got, want) {
		t.Errorf("group-name and vpc-id filters = %v, want %v", got, want)
	}

	if got := describeGroupIDsByFilter(t, client, groupNameFilter(name), vpcIDFilter("vpc-0123456789abcdef0")); len(got) != 0 {
		t.Errorf("filters on an unknown VPC = %v, want none", got)
	}

	// A name that a group of the default VPC does not hold selects nothing,
	// whatever the other VPCs hold.
	out, err := client.DescribeSecurityGroups(t.Context(), &ec2.DescribeSecurityGroupsInput{GroupNames: []string{name}})
	if err != nil {
		t.Fatal(err)
	}

	if len(out.SecurityGroups) != 1 || aws.ToString(out.SecurityGroups[0].GroupId) != inDefault {
		t.Errorf("GroupNames = %v, want only the default VPC group %s", out.SecurityGroups, inDefault)
	}
}

// TestEC2_DescribeSecurityGroups_NotFound checks that one ID or name of no
// group fails the call.
func TestEC2_DescribeSecurityGroups_NotFound(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()
	held := mustCreateSecurityGroupIn(t, client, "kumo-test-sg-not-found", "")

	_, err := client.DescribeSecurityGroups(ctx, &ec2.DescribeSecurityGroupsInput{
		GroupIds: []string{held, "sg-0000000000000000f"},
	})
	golden.New(t).Assert(t.Name()+"_id", asEC2APIError(t, err))

	_, err = client.DescribeSecurityGroups(ctx, &ec2.DescribeSecurityGroupsInput{
		GroupNames: []string{"kumo-test-sg-not-found", "kumo-test-sg-lost"},
	})
	golden.New(t).Assert(t.Name()+"_name", asEC2APIError(t, err))
}

// TestEC2_SecurityGroupName_ResolvesInDefaultVPC checks that every action that
// takes a GroupName finds a group of the default VPC only, as the AWS API does,
// and never a same-named group of another VPC.
func TestEC2_SecurityGroupName_ResolvesInDefaultVPC(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()

	const (
		shared    = "kumo-test-sg-by-name"
		vpcOnly   = "kumo-test-sg-by-name-vpc-only"
		cidrBlock = "192.168.0.0/16"
	)

	permission := []types.IpPermission{{
		IpProtocol: aws.String("tcp"),
		FromPort:   aws.Int32(22),
		ToPort:     aws.Int32(22),
		IpRanges:   []types.IpRange{{CidrIp: aws.String(cidrBlock)}},
	}}

	vpc := newTestVpc(t, client, "10.12.0.0/16")

	inVpc := mustCreateSecurityGroupIn(t, client, shared, vpc)
	inDefault := mustCreateSecurityGroupIn(t, client, shared, "")
	mustCreateSecurityGroupIn(t, client, vpcOnly, vpc)

	// The name of a group that lives in a VPC other than the default one names no group.
	_, err := client.AuthorizeSecurityGroupIngress(ctx, &ec2.AuthorizeSecurityGroupIngressInput{
		GroupName: aws.String(vpcOnly), IpPermissions: permission,
	})
	golden.New(t).Assert(t.Name()+"_authorize_vpc_only", asEC2APIError(t, err))

	_, err = client.RevokeSecurityGroupIngress(ctx, &ec2.RevokeSecurityGroupIngressInput{
		GroupName: aws.String(vpcOnly), IpPermissions: permission,
	})
	golden.New(t).Assert(t.Name()+"_revoke_vpc_only", asEC2APIError(t, err))

	_, err = client.DeleteSecurityGroup(ctx, &ec2.DeleteSecurityGroupInput{GroupName: aws.String(vpcOnly)})
	golden.New(t).Assert(t.Name()+"_delete_vpc_only", asEC2APIError(t, err))

	// A name held by both resolves to the group of the default VPC.
	if _, err := client.AuthorizeSecurityGroupIngress(ctx, &ec2.AuthorizeSecurityGroupIngressInput{
		GroupName: aws.String(shared), IpPermissions: permission,
	}); err != nil {
		t.Fatalf("failed to authorize by name: %v", err)
	}

	for id, wantRules := range map[string]int{inDefault: 1, inVpc: 0} {
		out, err := client.DescribeSecurityGroups(ctx, &ec2.DescribeSecurityGroupsInput{GroupIds: []string{id}})
		if err != nil {
			t.Fatal(err)
		}

		if got := len(out.SecurityGroups[0].IpPermissions); got != wantRules {
			t.Errorf("%s holds %d ingress permissions, want %d", id, got, wantRules)
		}
	}

	if _, err := client.RevokeSecurityGroupIngress(ctx, &ec2.RevokeSecurityGroupIngressInput{
		GroupName: aws.String(shared), IpPermissions: permission,
	}); err != nil {
		t.Fatalf("failed to revoke by name: %v", err)
	}

	out, err := client.DescribeSecurityGroups(ctx, &ec2.DescribeSecurityGroupsInput{GroupIds: []string{inDefault}})
	if err != nil {
		t.Fatal(err)
	}

	if got := len(out.SecurityGroups[0].IpPermissions); got != 0 {
		t.Errorf("%s holds %d ingress permissions after the revoke, want none", inDefault, got)
	}

	// Deleting by name removes the default VPC group and leaves the other.
	if _, err := client.DeleteSecurityGroup(ctx, &ec2.DeleteSecurityGroupInput{GroupName: aws.String(shared)}); err != nil {
		t.Fatalf("failed to delete by name: %v", err)
	}

	if got, want := describeGroupIDsByFilter(t, client, groupNameFilter(shared)), []string{inVpc}; !equalStrings(got, want) {
		t.Errorf("groups named %s after the delete = %v, want %v", shared, got, want)
	}

	_, err = client.DeleteSecurityGroup(ctx, &ec2.DeleteSecurityGroupInput{GroupName: aws.String(shared)})
	golden.New(t).Assert(t.Name()+"_delete_twice", asEC2APIError(t, err))
}
