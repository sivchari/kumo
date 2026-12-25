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

// asEC2APIErrorMasked returns the API error with the resource ID in its message
// replaced, so that a golden file holds the whole message.
func asEC2APIErrorMasked(t *testing.T, err error, id string) ec2APIError {
	t.Helper()

	apiErr := asEC2APIError(t, err)
	apiErr.Message = strings.ReplaceAll(apiErr.Message, id, "RESOURCE_ID")

	return apiErr
}

// runTestInstanceWithGroups launches one instance into the subnet with the
// groups and terminates it when the test ends.
func runTestInstanceWithGroups(t *testing.T, client *ec2.Client, subnetID string, groupIDs ...string) string {
	t.Helper()

	out, err := client.RunInstances(t.Context(), &ec2.RunInstancesInput{
		ImageId:          aws.String("ami-12345678"),
		InstanceType:     types.InstanceTypeT2Micro,
		MinCount:         aws.Int32(1),
		MaxCount:         aws.Int32(1),
		SubnetId:         aws.String(subnetID),
		SecurityGroupIds: groupIDs,
	})
	if err != nil {
		t.Fatal(err)
	}

	id := aws.ToString(out.Instances[0].InstanceId)

	t.Cleanup(func() {
		_, _ = client.TerminateInstances(context.Background(), &ec2.TerminateInstancesInput{InstanceIds: []string{id}})
	})

	return id
}

// referencingPermission is a rule that admits the members of the group.
func referencingPermission(groupID string) []types.IpPermission {
	return []types.IpPermission{{
		IpProtocol:       aws.String("tcp"),
		FromPort:         aws.Int32(5432),
		ToPort:           aws.Int32(5432),
		UserIdGroupPairs: []types.UserIdGroupPair{{GroupId: aws.String(groupID)}},
	}}
}

// deleteGroupError deletes the group, which has to fail, and returns the error.
func deleteGroupError(t *testing.T, client *ec2.Client, groupID string) ec2APIError {
	t.Helper()

	_, err := client.DeleteSecurityGroup(t.Context(), &ec2.DeleteSecurityGroupInput{GroupId: aws.String(groupID)})

	return asEC2APIErrorMasked(t, err, groupID)
}

func mustDeleteGroup(t *testing.T, client *ec2.Client, groupID string) {
	t.Helper()

	if _, err := client.DeleteSecurityGroup(t.Context(), &ec2.DeleteSecurityGroupInput{GroupId: aws.String(groupID)}); err != nil {
		t.Fatalf("failed to delete security group %s: %v", groupID, err)
	}
}

func TestEC2_DeleteSecurityGroup_UsedByInstance(t *testing.T) {
	client := newEC2Client(t)
	vpcID := newTestVpc(t, client, "10.81.0.0/16")
	subnetID := mustCreateSubnetIn(t, client, vpcID, "10.81.1.0/24")
	groupID := mustCreateSecurityGroupIn(t, client, "dependency-instance", vpcID)
	instanceID := runTestInstanceWithGroups(t, client, subnetID, groupID)

	golden.New(t).Assert(t.Name()+"_running", deleteGroupError(t, client, groupID))

	stopTestInstance(t, client, instanceID)
	golden.New(t).Assert(t.Name()+"_stopped", deleteGroupError(t, client, groupID))

	terminateTestInstance(t, client, instanceID)
	mustDeleteGroup(t, client, groupID)
}

func TestEC2_DeleteSecurityGroup_UsedByNetworkInterface(t *testing.T) {
	client := newEC2Client(t)
	vpcID := newTestVpc(t, client, "10.82.0.0/16")
	subnetID := mustCreateSubnetIn(t, client, vpcID, "10.82.1.0/24")
	groupID := mustCreateSecurityGroupIn(t, client, "dependency-interface", vpcID)

	eni, err := client.CreateNetworkInterface(t.Context(), &ec2.CreateNetworkInterfaceInput{
		SubnetId: aws.String(subnetID),
		Groups:   []string{groupID},
	})
	if err != nil {
		t.Fatal(err)
	}

	eniID := eni.NetworkInterface.NetworkInterfaceId

	t.Cleanup(func() {
		_, _ = client.DeleteNetworkInterface(context.Background(), &ec2.DeleteNetworkInterfaceInput{NetworkInterfaceId: eniID})
	})

	golden.New(t).Assert(t.Name()+"_attached", deleteGroupError(t, client, groupID))

	if _, err := client.DeleteNetworkInterface(t.Context(), &ec2.DeleteNetworkInterfaceInput{NetworkInterfaceId: eniID}); err != nil {
		t.Fatal(err)
	}

	mustDeleteGroup(t, client, groupID)
}

// A rule of another group of the VPC holds a group; a rule of the group itself
// and a rule of a group of another VPC do not.
func TestEC2_DeleteSecurityGroup_ReferencedByRule(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()
	vpcID := newTestVpc(t, client, "10.83.0.0/16")
	otherVPCID := newTestVpc(t, client, "10.84.0.0/16")
	groupID := mustCreateSecurityGroupIn(t, client, "dependency-referenced", vpcID)
	ingressID := mustCreateSecurityGroupIn(t, client, "dependency-ingress", vpcID)
	egressID := mustCreateSecurityGroupIn(t, client, "dependency-egress", vpcID)
	foreignID := mustCreateSecurityGroupIn(t, client, "dependency-foreign", otherVPCID)

	for _, id := range []string{groupID, ingressID, foreignID} {
		if _, err := client.AuthorizeSecurityGroupIngress(ctx, &ec2.AuthorizeSecurityGroupIngressInput{
			GroupId:       aws.String(id),
			IpPermissions: referencingPermission(groupID),
		}); err != nil {
			t.Fatal(err)
		}
	}

	if _, err := client.AuthorizeSecurityGroupEgress(ctx, &ec2.AuthorizeSecurityGroupEgressInput{
		GroupId:       aws.String(egressID),
		IpPermissions: referencingPermission(groupID),
	}); err != nil {
		t.Fatal(err)
	}

	golden.New(t).Assert(t.Name()+"_ingress_and_egress", deleteGroupError(t, client, groupID))

	if _, err := client.RevokeSecurityGroupIngress(ctx, &ec2.RevokeSecurityGroupIngressInput{
		GroupId:       aws.String(ingressID),
		IpPermissions: referencingPermission(groupID),
	}); err != nil {
		t.Fatal(err)
	}

	golden.New(t).Assert(t.Name()+"_egress", deleteGroupError(t, client, groupID))

	if _, err := client.RevokeSecurityGroupEgress(ctx, &ec2.RevokeSecurityGroupEgressInput{
		GroupId:       aws.String(egressID),
		IpPermissions: referencingPermission(groupID),
	}); err != nil {
		t.Fatal(err)
	}

	mustDeleteGroup(t, client, groupID)
}

func TestEC2_DeleteSubnet_UsedByNatGateway(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()
	vpcID := newTestVpc(t, client, "10.86.0.0/16")
	subnetID := mustCreateSubnetIn(t, client, vpcID, "10.86.1.0/24")

	nat, err := client.CreateNatGateway(ctx, &ec2.CreateNatGatewayInput{
		SubnetId:         aws.String(subnetID),
		ConnectivityType: types.ConnectivityTypePrivate,
	})
	if err != nil {
		t.Fatal(err)
	}

	natID := nat.NatGateway.NatGatewayId

	t.Cleanup(func() {
		_, _ = client.DeleteNatGateway(context.Background(), &ec2.DeleteNatGatewayInput{NatGatewayId: natID})
	})

	deleteSubnet := &ec2.DeleteSubnetInput{SubnetId: aws.String(subnetID)}

	_, err = client.DeleteSubnet(ctx, deleteSubnet)
	golden.New(t).Assert(t.Name()+"_refused", asEC2APIErrorMasked(t, err, subnetID))

	if _, err := client.DeleteNatGateway(ctx, &ec2.DeleteNatGatewayInput{NatGatewayId: natID}); err != nil {
		t.Fatal(err)
	}

	if _, err := client.DeleteSubnet(ctx, deleteSubnet); err != nil {
		t.Fatalf("failed to delete the subnet of a deleted NAT gateway: %v", err)
	}
}

// A subnet, and with it its VPC, outlives its instances until they are
// terminated.
func TestEC2_DeleteSubnet_UsedByInstance(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()
	vpcID := newTestVpc(t, client, "10.85.0.0/16")
	subnetID := mustCreateSubnetIn(t, client, vpcID, "10.85.1.0/24")
	instanceID := runTestInstanceWithGroups(t, client, subnetID)
	deleteSubnet := &ec2.DeleteSubnetInput{SubnetId: aws.String(subnetID)}

	_, err := client.DeleteSubnet(ctx, deleteSubnet)
	golden.New(t).Assert(t.Name()+"_running", asEC2APIErrorMasked(t, err, subnetID))

	stopTestInstance(t, client, instanceID)

	_, err = client.DeleteSubnet(ctx, deleteSubnet)
	golden.New(t).Assert(t.Name()+"_stopped", asEC2APIErrorMasked(t, err, subnetID))

	_, err = client.DeleteVpc(ctx, &ec2.DeleteVpcInput{VpcId: aws.String(vpcID)})
	golden.New(t).Assert(t.Name()+"_vpc", asEC2APIError(t, err))

	terminateTestInstance(t, client, instanceID)

	if _, err := client.DeleteSubnet(ctx, deleteSubnet); err != nil {
		t.Fatalf("failed to delete the subnet of a terminated instance: %v", err)
	}

	if _, err := client.DeleteVpc(ctx, &ec2.DeleteVpcInput{VpcId: aws.String(vpcID)}); err != nil {
		t.Fatalf("failed to delete the VPC: %v", err)
	}
}
