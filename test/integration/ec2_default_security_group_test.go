//go:build integration

package integration

import (
	"context"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/sivchari/golden"
)

// defaultSecurityGroup returns the default security group of the VPC, looked up
// as Terraform does.
func defaultSecurityGroup(t *testing.T, client *ec2.Client, vpcID string) types.SecurityGroup {
	t.Helper()

	out, err := client.DescribeSecurityGroups(t.Context(), &ec2.DescribeSecurityGroupsInput{
		Filters: []types.Filter{groupNameFilter("default"), vpcIDFilter(vpcID)},
	})
	if err != nil {
		t.Fatal(err)
	}

	if len(out.SecurityGroups) != 1 {
		t.Fatalf("default security groups of %s = %d, want 1", vpcID, len(out.SecurityGroups))
	}

	return out.SecurityGroups[0]
}

func TestEC2_DefaultSecurityGroup(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()
	vpcID := newTestVpc(t, client, "10.140.0.0/16")
	group := defaultSecurityGroup(t, client, vpcID)
	groupID := aws.ToString(group.GroupId)

	golden.New(t, golden.WithIgnoreFields("GroupId", "VpcId", "SecurityGroupArn")).Assert(t.Name()+"_group", group)

	if pairs := group.IpPermissions[0].UserIdGroupPairs; len(pairs) != 1 || aws.ToString(pairs[0].GroupId) != groupID {
		t.Errorf("ingress source = %+v, want the group %s itself", pairs, groupID)
	}

	rules, err := client.DescribeSecurityGroupRules(ctx, &ec2.DescribeSecurityGroupRulesInput{
		Filters: []types.Filter{filter("group-id", groupID)},
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("SecurityGroupRuleId", "SecurityGroupRuleArn", "GroupId", "ResultMetadata")).
		Assert(t.Name()+"_rules", rules)

	// Terraform revokes the default egress rule by its ID.
	for _, rule := range rules.SecurityGroupRules {
		if !strings.HasPrefix(aws.ToString(rule.SecurityGroupRuleId), "sgr-") {
			t.Errorf("rule ID = %q, want sgr-...", aws.ToString(rule.SecurityGroupRuleId))
		}
	}

	_, err = client.DeleteSecurityGroup(ctx, &ec2.DeleteSecurityGroupInput{GroupId: aws.String(groupID)})
	golden.New(t, golden.WithIgnoreFields("Message")).Assert(t.Name()+"_delete", asEC2APIError(t, err))

	if !strings.Contains(err.Error(), groupID) {
		t.Errorf("delete error %q does not name the group %s", err, groupID)
	}

	_, err = client.CreateSecurityGroup(ctx, &ec2.CreateSecurityGroupInput{
		GroupName: aws.String("default"), Description: aws.String("mine"), VpcId: aws.String(vpcID),
	})
	golden.New(t).Assert(t.Name()+"_create_reserved", asEC2APIError(t, err))
}

// The default security group goes with the VPC, a custom one keeps it from
// being deleted.
func TestEC2_DeleteVpc_SecurityGroups(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()
	vpcID := newTestVpc(t, client, "10.141.0.0/16")
	custom := mustCreateSecurityGroupIn(t, client, "kumo-test-sg-blocks-vpc", vpcID)

	_, err := client.DeleteVpc(ctx, &ec2.DeleteVpcInput{VpcId: aws.String(vpcID)})
	golden.New(t).Assert(t.Name()+"_refused", asEC2APIError(t, err))

	if _, err := client.DeleteSecurityGroup(ctx, &ec2.DeleteSecurityGroupInput{GroupId: aws.String(custom)}); err != nil {
		t.Fatal(err)
	}

	if _, err := client.DeleteVpc(ctx, &ec2.DeleteVpcInput{VpcId: aws.String(vpcID)}); err != nil {
		t.Fatal(err)
	}

	if got := describeGroupIDsByFilter(t, client, vpcIDFilter(vpcID)); len(got) != 0 {
		t.Errorf("security groups of the deleted VPC = %v, want none", got)
	}
}

// A name is stored without its trailing spaces, so they get neither a second
// group of a name nor the reserved one.
func TestEC2_CreateSecurityGroup_TrailingSpaces(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()
	vpcID := newTestVpc(t, client, "10.145.0.0/16")
	groupID := mustCreateSecurityGroupIn(t, client, "kumo-test-sg-trimmed  ", vpcID)

	t.Cleanup(func() {
		_, _ = client.DeleteSecurityGroup(context.Background(), &ec2.DeleteSecurityGroupInput{GroupId: aws.String(groupID)})
	})

	out, err := client.DescribeSecurityGroups(ctx, &ec2.DescribeSecurityGroupsInput{GroupIds: []string{groupID}})
	if err != nil {
		t.Fatal(err)
	}

	if got := aws.ToString(out.SecurityGroups[0].GroupName); got != "kumo-test-sg-trimmed" {
		t.Errorf("group name = %q, want it without trailing spaces", got)
	}

	_, err = createSecurityGroupIn(t, client, "kumo-test-sg-trimmed ", vpcID)
	golden.New(t, golden.WithIgnoreFields("Message")).Assert(t.Name()+"_duplicate", asEC2APIError(t, err))

	_, err = createSecurityGroupIn(t, client, "default ", vpcID)
	golden.New(t).Assert(t.Name()+"_reserved", asEC2APIError(t, err))

	_, err = createSecurityGroupIn(t, client, "  ", vpcID)
	golden.New(t).Assert(t.Name()+"_blank", asEC2APIError(t, err))
}

// A launch into a subnet takes security groups by ID only, one without a subnet
// by name too.
func TestEC2_RunInstances_GroupName(t *testing.T) {
	client := newEC2Client(t)
	subnetID := createTestSubnet(t, client, "10.146.0.0/16", "10.146.1.0/24")

	_, err := client.RunInstances(t.Context(), &ec2.RunInstancesInput{
		ImageId: aws.String("ami-12345678"), SubnetId: aws.String(subnetID),
		SecurityGroups: []string{"default"},
		MinCount:       aws.Int32(1), MaxCount: aws.Int32(1),
	})
	golden.New(t).Assert(t.Name()+"_with_subnet", asEC2APIError(t, err))

	group, err := client.CreateSecurityGroup(t.Context(), &ec2.CreateSecurityGroupInput{
		GroupName: aws.String("kumo-launch-by-name"), Description: aws.String("launch"),
	})
	if err != nil {
		t.Fatal(err)
	}

	// Registered first, so the group is deleted after the instance is gone.
	t.Cleanup(func() {
		_, _ = client.DeleteSecurityGroup(context.Background(), &ec2.DeleteSecurityGroupInput{GroupId: group.GroupId})
	})

	launched := runLaunchInstance(t, client, &ec2.RunInstancesInput{
		ImageId: aws.String("ami-12345678"), SecurityGroups: []string{"kumo-launch-by-name"},
	})

	if got := launched.Instances[0].SecurityGroups; len(got) != 1 || aws.ToString(got[0].GroupId) != aws.ToString(group.GroupId) {
		t.Errorf("groups of the instance = %+v, want %s", got, aws.ToString(group.GroupId))
	}

	attribute := describeAttribute(t, client, aws.ToString(launched.Instances[0].InstanceId), types.InstanceAttributeNameGroupSet)
	if got := attribute.Groups; len(got) != 1 || aws.ToString(got[0].GroupId) != aws.ToString(group.GroupId) {
		t.Errorf("groupSet attribute = %+v, want %s", got, aws.ToString(group.GroupId))
	}
}

// An instance and a network interface given no security group get the default
// one of their subnet's VPC.
func TestEC2_DefaultSecurityGroup_Attached(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()
	subnetID := createTestSubnet(t, client, "10.142.0.0/16", "10.142.1.0/24")

	eni, err := client.CreateNetworkInterface(ctx, &ec2.CreateNetworkInterfaceInput{SubnetId: aws.String(subnetID)})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteNetworkInterface(context.Background(), &ec2.DeleteNetworkInterfaceInput{
			NetworkInterfaceId: eni.NetworkInterface.NetworkInterfaceId,
		})
	})

	run, err := client.RunInstances(ctx, &ec2.RunInstancesInput{
		ImageId: aws.String("ami-12345678"), SubnetId: aws.String(subnetID),
		MinCount: aws.Int32(1), MaxCount: aws.Int32(1),
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.TerminateInstances(context.Background(), &ec2.TerminateInstancesInput{
			InstanceIds: []string{aws.ToString(run.Instances[0].InstanceId)},
		})
	})

	g := golden.New(t, golden.WithIgnoreFields("GroupId"))
	g.Assert(t.Name()+"_network_interface", eni.NetworkInterface.Groups)
	g.Assert(t.Name()+"_instance", run.Instances[0].SecurityGroups)

	want := aws.ToString(defaultSecurityGroup(t, client, aws.ToString(eni.NetworkInterface.VpcId)).GroupId)
	for _, groups := range [][]types.GroupIdentifier{eni.NetworkInterface.Groups, run.Instances[0].SecurityGroups} {
		if len(groups) != 1 || aws.ToString(groups[0].GroupId) != want {
			t.Errorf("security groups = %+v, want %s", groups, want)
		}
	}
}
