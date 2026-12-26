//go:build integration

package integration

import (
	"errors"
	"net/http"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/aws-sdk-go-v2/service/ec2/types"
	awshttp "github.com/aws/smithy-go/transport/http"
	"github.com/sivchari/golden"
)

// assertDryRunRefusal checks that a DryRun request was answered with
// DryRunOperation and status 412.
func assertDryRunRefusal(t *testing.T, name string, err error) {
	t.Helper()

	var respErr *awshttp.ResponseError
	if !errors.As(err, &respErr) || respErr.HTTPStatusCode() != http.StatusPreconditionFailed {
		t.Errorf("%s: error %v, want status 412", name, err)
	}

	golden.New(t).Assert(t.Name()+"_"+name, asEC2APIError(t, err))
}

func TestEC2_DryRun(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()
	subnetID := createTestSubnet(t, client, "10.181.0.0/16", "10.181.1.0/24")
	instanceID := runTestInstanceWithGroups(t, client, subnetID)

	_, err := client.TerminateInstances(ctx, &ec2.TerminateInstancesInput{
		DryRun: aws.Bool(true), InstanceIds: []string{instanceID},
	})
	assertDryRunRefusal(t, "terminate", err)

	_, err = client.StopInstances(ctx, &ec2.StopInstancesInput{
		DryRun: aws.Bool(true), InstanceIds: []string{instanceID},
	})
	assertDryRunRefusal(t, "stop", err)

	described, err := client.DescribeInstances(ctx, &ec2.DescribeInstancesInput{InstanceIds: []string{instanceID}})
	if err != nil {
		t.Fatal(err)
	}

	if state := described.Reservations[0].Instances[0].State.Name; state != types.InstanceStateNameRunning {
		t.Errorf("instance state after dry runs = %s, want running", state)
	}

	_, err = client.DescribeInstances(ctx, &ec2.DescribeInstancesInput{DryRun: aws.Bool(true)})
	assertDryRunRefusal(t, "describe", err)

	_, err = client.DeleteSubnet(ctx, &ec2.DeleteSubnetInput{DryRun: aws.Bool(true), SubnetId: aws.String(subnetID)})
	assertDryRunRefusal(t, "delete_subnet", err)

	name := "kumo-test-dry-run-" + uniqueSuffix()
	_, err = client.CreateSecurityGroup(ctx, &ec2.CreateSecurityGroupInput{
		DryRun: aws.Bool(true), GroupName: aws.String(name), Description: aws.String(name),
	})
	assertDryRunRefusal(t, "create_security_group", err)

	if ids := describeGroupIDsByFilter(t, client, groupNameFilter(name)); len(ids) != 0 {
		t.Errorf("a dry run created security groups %v", ids)
	}

	if _, err := client.DescribeSubnets(ctx, &ec2.DescribeSubnetsInput{SubnetIds: []string{subnetID}}); err != nil {
		t.Errorf("subnet after a dry run of DeleteSubnet: %v", err)
	}
}
