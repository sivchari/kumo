//go:build integration

package integration

import (
	"context"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/sivchari/golden"
)

func describeTestInstance(t *testing.T, client *ec2.Client, id string) types.Instance {
	t.Helper()

	out, err := client.DescribeInstances(t.Context(), &ec2.DescribeInstancesInput{InstanceIds: []string{id}})
	if err != nil {
		t.Fatal(err)
	}

	return out.Reservations[0].Instances[0]
}

func TestEC2_RebootInstances(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()

	running := runTestInstance(t, client)
	stopped := runTestInstance(t, client)
	terminated := runTestInstance(t, client)

	if _, err := client.StopInstances(ctx, &ec2.StopInstancesInput{InstanceIds: []string{stopped}}); err != nil {
		t.Fatal(err)
	}

	if _, err := client.TerminateInstances(ctx, &ec2.TerminateInstancesInput{InstanceIds: []string{terminated}}); err != nil {
		t.Fatal(err)
	}

	out, err := client.RebootInstances(ctx, &ec2.RebootInstancesInput{InstanceIds: []string{running}})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_running", out)

	if got := describeTestInstance(t, client, running).State.Name; got != types.InstanceStateNameRunning {
		t.Errorf("state after reboot = %s, want running", got)
	}

	// A terminated instance is ignored, and naming one twice reboots it once.
	if _, err := client.RebootInstances(ctx, &ec2.RebootInstancesInput{InstanceIds: []string{running, terminated, running}}); err != nil {
		t.Errorf("rebooting a terminated instance: %v", err)
	}

	_, err = client.RebootInstances(ctx, &ec2.RebootInstancesInput{InstanceIds: []string{running, stopped}})
	golden.New(t, golden.WithIgnoreFields("Message")).Assert(t.Name()+"_stopped", asEC2APIError(t, err))

	_, err = client.RebootInstances(ctx, &ec2.RebootInstancesInput{InstanceIds: []string{"i-00000000000000000"}})
	golden.New(t).Assert(t.Name()+"_unknown", asEC2APIError(t, err))

	_, err = client.RebootInstances(ctx, &ec2.RebootInstancesInput{InstanceIds: []string{}})
	golden.New(t).Assert(t.Name()+"_no_instance", asEC2APIError(t, err))
}

func TestEC2_ModifyInstanceAttribute(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()

	group, err := client.CreateSecurityGroup(ctx, &ec2.CreateSecurityGroupInput{
		GroupName:   aws.String("tf-modify-attribute"),
		Description: aws.String("tf-modify-attribute"),
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteSecurityGroup(context.Background(), &ec2.DeleteSecurityGroupInput{GroupId: group.GroupId})
	})

	// The instance comes after the group it is moved into, so that the cleanup
	// terminates it first.
	instanceID := runTestInstance(t, client)

	// The instance type only changes while the instance is stopped.
	_, err = client.ModifyInstanceAttribute(ctx, &ec2.ModifyInstanceAttributeInput{
		InstanceId:   aws.String(instanceID),
		InstanceType: &types.AttributeValue{Value: aws.String("t3.small")},
	})
	golden.New(t, golden.WithIgnoreFields("Message")).Assert(t.Name()+"_type_while_running", asEC2APIError(t, err))

	if _, err := client.StopInstances(ctx, &ec2.StopInstancesInput{InstanceIds: []string{instanceID}}); err != nil {
		t.Fatal(err)
	}

	if _, err := client.ModifyInstanceAttribute(ctx, &ec2.ModifyInstanceAttributeInput{
		InstanceId:   aws.String(instanceID),
		InstanceType: &types.AttributeValue{Value: aws.String("t3.small")},
	}); err != nil {
		t.Fatal(err)
	}

	if got := describeTestInstance(t, client, instanceID).InstanceType; got != types.InstanceType("t3.small") {
		t.Errorf("instance type = %s, want t3.small", got)
	}

	if _, err := client.ModifyInstanceAttribute(ctx, &ec2.ModifyInstanceAttributeInput{
		InstanceId: aws.String(instanceID),
		Groups:     []string{*group.GroupId},
	}); err != nil {
		t.Fatal(err)
	}

	inst := describeTestInstance(t, client, instanceID)
	if len(inst.SecurityGroups) != 1 || *inst.SecurityGroups[0].GroupId != *group.GroupId {
		t.Errorf("security groups = %+v, want %s", inst.SecurityGroups, *group.GroupId)
	}

	if _, err := client.ModifyInstanceAttribute(ctx, &ec2.ModifyInstanceAttributeInput{
		InstanceId:      aws.String(instanceID),
		SourceDestCheck: &types.AttributeBooleanValue{Value: aws.Bool(false)},
	}); err != nil {
		t.Fatal(err)
	}

	if got := aws.ToBool(describeTestInstance(t, client, instanceID).SourceDestCheck); got {
		t.Error("SourceDestCheck is still true after it was disabled")
	}

	// The legacy Attribute and Value pair names the same attribute.
	if _, err := client.ModifyInstanceAttribute(ctx, &ec2.ModifyInstanceAttributeInput{
		InstanceId: aws.String(instanceID),
		Attribute:  types.InstanceAttributeNameSourceDestCheck,
		Value:      aws.String("true"),
	}); err != nil {
		t.Fatal(err)
	}

	if got := aws.ToBool(describeTestInstance(t, client, instanceID).SourceDestCheck); !got {
		t.Error("SourceDestCheck is false after the legacy form enabled it")
	}

	if _, err := client.StartInstances(ctx, &ec2.StartInstancesInput{InstanceIds: []string{instanceID}}); err != nil {
		t.Fatal(err)
	}
}

func TestEC2_ModifyInstanceAttribute_Protection(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()

	instanceID := runTestInstance(t, client)

	if _, err := client.ModifyInstanceAttribute(ctx, &ec2.ModifyInstanceAttributeInput{
		InstanceId:            aws.String(instanceID),
		DisableApiTermination: &types.AttributeBooleanValue{Value: aws.Bool(true)},
	}); err != nil {
		t.Fatal(err)
	}

	_, err := client.TerminateInstances(ctx, &ec2.TerminateInstancesInput{InstanceIds: []string{instanceID}})
	golden.New(t, golden.WithIgnoreFields("Message")).Assert(t.Name()+"_terminate", asEC2APIError(t, err))

	if got := describeTestInstance(t, client, instanceID).State.Name; got != types.InstanceStateNameRunning {
		t.Errorf("state after a refused termination = %s, want running", got)
	}

	if _, err := client.ModifyInstanceAttribute(ctx, &ec2.ModifyInstanceAttributeInput{
		InstanceId:     aws.String(instanceID),
		DisableApiStop: &types.AttributeBooleanValue{Value: aws.Bool(true)},
	}); err != nil {
		t.Fatal(err)
	}

	_, err = client.StopInstances(ctx, &ec2.StopInstancesInput{InstanceIds: []string{instanceID}})
	golden.New(t, golden.WithIgnoreFields("Message")).Assert(t.Name()+"_stop", asEC2APIError(t, err))

	for _, attr := range []func(*ec2.ModifyInstanceAttributeInput){
		func(in *ec2.ModifyInstanceAttributeInput) {
			in.DisableApiTermination = &types.AttributeBooleanValue{Value: aws.Bool(false)}
		},
		func(in *ec2.ModifyInstanceAttributeInput) {
			in.DisableApiStop = &types.AttributeBooleanValue{Value: aws.Bool(false)}
		},
	} {
		in := &ec2.ModifyInstanceAttributeInput{InstanceId: aws.String(instanceID)}
		attr(in)

		if _, err := client.ModifyInstanceAttribute(ctx, in); err != nil {
			t.Fatal(err)
		}
	}

	if _, err := client.TerminateInstances(ctx, &ec2.TerminateInstancesInput{InstanceIds: []string{instanceID}}); err != nil {
		t.Errorf("terminating after the protection was lifted: %v", err)
	}
}

// An instance type that is not one is refused by both forms of the request.
func TestEC2_ModifyInstanceAttribute_InvalidInstanceType(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()

	instanceID := runTestInstance(t, client)
	stopTestInstance(t, client, instanceID)

	cases := map[string]*ec2.ModifyInstanceAttributeInput{
		"value": {InstanceId: aws.String(instanceID), InstanceType: &types.AttributeValue{Value: aws.String("huge")}},
		"legacy_attribute": {
			InstanceId: aws.String(instanceID), Attribute: types.InstanceAttributeNameInstanceType, Value: aws.String("huge"),
		},
	}

	for name, input := range cases {
		_, err := client.ModifyInstanceAttribute(ctx, input)
		golden.New(t).Assert(t.Name()+"_"+name, asEC2APIError(t, err))
	}
}

func TestEC2_ModifyInstanceAttribute_Errors(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()

	instanceID := runTestInstance(t, client)

	cases := map[string]*ec2.ModifyInstanceAttributeInput{
		"unknown_instance": {
			InstanceId:      aws.String("i-00000000000000000"),
			SourceDestCheck: &types.AttributeBooleanValue{Value: aws.Bool(false)},
		},
		"unknown_group": {InstanceId: aws.String(instanceID), Groups: []string{"sg-00000000000000000"}},
		"no_attribute":  {InstanceId: aws.String(instanceID)},
		"two_attributes": {
			InstanceId:            aws.String(instanceID),
			SourceDestCheck:       &types.AttributeBooleanValue{Value: aws.Bool(false)},
			DisableApiTermination: &types.AttributeBooleanValue{Value: aws.Bool(true)},
		},
		"kernel": {InstanceId: aws.String(instanceID), Kernel: &types.AttributeValue{Value: aws.String("aki-00000000")}},
		"bad_flag": {
			InstanceId: aws.String(instanceID), Attribute: types.InstanceAttributeNameDisableApiTermination, Value: aws.String("maybe"),
		},
		"not_modifiable": {InstanceId: aws.String(instanceID), Attribute: types.InstanceAttributeNameProductCodes, Value: aws.String("x")},
	}

	for name, input := range cases {
		_, err := client.ModifyInstanceAttribute(ctx, input)
		golden.New(t).Assert(t.Name()+"_"+name, asEC2APIError(t, err))
	}
}
