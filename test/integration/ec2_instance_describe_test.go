//go:build integration

package integration

import (
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/sivchari/golden"
)

// privateAddressing is the private addressing of an instance with the address
// itself, which differs on every run, left out.
type privateAddressing struct {
	State         types.InstanceStateName
	HasPrivateIP  bool
	HasPrivateDNS bool
}

func describePrivateAddressing(t *testing.T, client *ec2.Client, id string) privateAddressing {
	t.Helper()

	inst := describeTestInstance(t, client, id)

	return privateAddressing{
		State:         inst.State.Name,
		HasPrivateIP:  aws.ToString(inst.PrivateIpAddress) != "",
		HasPrivateDNS: aws.ToString(inst.PrivateDnsName) != "",
	}
}

// A terminated instance has released its private IP address.
func TestEC2_DescribeInstances_TerminatedPrivateIP(t *testing.T) {
	client := newEC2Client(t)
	id := runTestInstance(t, client)

	golden.New(t).Assert(t.Name()+"_running", describePrivateAddressing(t, client, id))

	if _, err := client.TerminateInstances(t.Context(), &ec2.TerminateInstancesInput{InstanceIds: []string{id}}); err != nil {
		t.Fatal(err)
	}

	golden.New(t).Assert(t.Name()+"_terminated", describePrivateAddressing(t, client, id))
}
