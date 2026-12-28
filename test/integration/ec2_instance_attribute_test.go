//go:build integration

package integration

import (
	"encoding/base64"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/sivchari/golden"
)

// attributeIgnore are the dynamic values of the DescribeInstanceAttribute
// responses.
var attributeIgnore = []string{"InstanceId", "VolumeId", "AttachTime", "GroupId", "ResultMetadata"}

func describeAttribute(t *testing.T, client *ec2.Client, id string, attribute types.InstanceAttributeName) *ec2.DescribeInstanceAttributeOutput {
	t.Helper()

	out, err := client.DescribeInstanceAttribute(t.Context(), &ec2.DescribeInstanceAttributeInput{
		InstanceId: aws.String(id),
		Attribute:  attribute,
	})
	if err != nil {
		t.Fatalf("describe %s: %v", attribute, err)
	}

	return out
}

func TestEC2_DescribeInstanceAttribute(t *testing.T) {
	client := newEC2Client(t)

	userData := base64.StdEncoding.EncodeToString([]byte("#!/bin/sh\necho attribute\n"))

	out := runLaunchInstance(t, client, &ec2.RunInstancesInput{
		ImageId:                           aws.String("ami-0a1b2c3d4e5f60001"),
		InstanceType:                      types.InstanceTypeT3Micro,
		UserData:                          aws.String(userData),
		DisableApiTermination:             aws.Bool(true),
		DisableApiStop:                    aws.Bool(true),
		InstanceInitiatedShutdownBehavior: types.ShutdownBehaviorTerminate,
		EnclaveOptions:                    &types.EnclaveOptionsRequest{Enabled: aws.Bool(true)},
		BlockDeviceMappings: []types.BlockDeviceMapping{{
			DeviceName: aws.String("/dev/sdf"),
			Ebs:        &types.EbsBlockDevice{VolumeSize: aws.Int32(5), DeleteOnTermination: aws.Bool(false)},
		}},
	})
	id := *out.Instances[0].InstanceId

	for _, attribute := range []types.InstanceAttributeName{
		types.InstanceAttributeNameInstanceType,
		types.InstanceAttributeNameKernel,
		types.InstanceAttributeNameRamdisk,
		types.InstanceAttributeNameUserData,
		types.InstanceAttributeNameDisableApiTermination,
		types.InstanceAttributeNameDisableApiStop,
		types.InstanceAttributeNameInstanceInitiatedShutdownBehavior,
		types.InstanceAttributeNameRootDeviceName,
		types.InstanceAttributeNameBlockDeviceMapping,
		types.InstanceAttributeNameProductCodes,
		types.InstanceAttributeNameSourceDestCheck,
		types.InstanceAttributeNameGroupSet,
		types.InstanceAttributeNameEbsOptimized,
		types.InstanceAttributeNameSriovNetSupport,
		types.InstanceAttributeNameEnaSupport,
		types.InstanceAttributeNameEnclaveOptions,
	} {
		golden.New(t, golden.WithIgnoreFields(attributeIgnore...)).
			Assert(t.Name()+"_"+string(attribute), describeAttribute(t, client, id, attribute))
	}

	// An instance launched without user data or protection reads the defaults.
	plain := runLaunchInstance(t, client, &ec2.RunInstancesInput{
		ImageId:      aws.String("ami-12345678"),
		InstanceType: types.InstanceTypeT2Micro,
	})
	plainID := *plain.Instances[0].InstanceId

	for _, attribute := range []types.InstanceAttributeName{
		types.InstanceAttributeNameUserData,
		types.InstanceAttributeNameDisableApiTermination,
		types.InstanceAttributeNameInstanceInitiatedShutdownBehavior,
		types.InstanceAttributeNameEnaSupport,
		types.InstanceAttributeNameSriovNetSupport,
	} {
		golden.New(t, golden.WithIgnoreFields(attributeIgnore...)).
			Assert(t.Name()+"_plain_"+string(attribute), describeAttribute(t, client, plainID, attribute))
	}
}

func TestEC2_DescribeInstanceAttribute_Errors(t *testing.T) {
	client := newEC2Client(t)

	id := *runLaunchInstance(t, client, &ec2.RunInstancesInput{
		ImageId:      aws.String("ami-0a1b2c3d4e5f60001"),
		InstanceType: types.InstanceTypeT3Micro,
	}).Instances[0].InstanceId

	cases := map[string]*ec2.DescribeInstanceAttributeInput{
		"unknown_instance":  {InstanceId: aws.String("i-00000000000000000"), Attribute: types.InstanceAttributeNameUserData},
		"malformed_id":      {InstanceId: aws.String("i-nope"), Attribute: types.InstanceAttributeNameUserData},
		"unknown_attribute": {InstanceId: aws.String(id), Attribute: types.InstanceAttributeName("color")},
		"no_instance":       {InstanceId: aws.String(""), Attribute: types.InstanceAttributeNameUserData},
	}

	for name, input := range cases {
		_, err := client.DescribeInstanceAttribute(t.Context(), input)
		golden.New(t).Assert(t.Name()+"_"+name, asEC2APIError(t, err))
	}
}

// TestEC2_InstanceAttribute_RoundTrip changes each attribute with
// ModifyInstanceAttribute and reads it back with DescribeInstanceAttribute.
func TestEC2_InstanceAttribute_RoundTrip(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()

	id := *runLaunchInstance(t, client, &ec2.RunInstancesInput{
		ImageId:      aws.String("ami-0a1b2c3d4e5f60001"),
		InstanceType: types.InstanceTypeT3Micro,
	}).Instances[0].InstanceId

	modify := func(input *ec2.ModifyInstanceAttributeInput) {
		t.Helper()

		input.InstanceId = aws.String(id)

		if _, err := client.ModifyInstanceAttribute(ctx, input); err != nil {
			t.Fatal(err)
		}
	}

	// Changes a running instance accepts.
	modify(&ec2.ModifyInstanceAttributeInput{InstanceInitiatedShutdownBehavior: &types.AttributeValue{Value: aws.String("terminate")}})
	modify(&ec2.ModifyInstanceAttributeInput{DisableApiTermination: &types.AttributeBooleanValue{Value: aws.Bool(true)}})

	// The two protections are read apart.
	if aws.ToBool(describeAttribute(t, client, id, types.InstanceAttributeNameDisableApiStop).DisableApiStop.Value) ||
		!aws.ToBool(describeAttribute(t, client, id, types.InstanceAttributeNameDisableApiTermination).DisableApiTermination.Value) {
		t.Error("the protections read wrong while only termination is protected")
	}

	modify(&ec2.ModifyInstanceAttributeInput{DisableApiStop: &types.AttributeBooleanValue{Value: aws.Bool(true)}})
	modify(&ec2.ModifyInstanceAttributeInput{SourceDestCheck: &types.AttributeBooleanValue{Value: aws.Bool(false)}})
	modify(&ec2.ModifyInstanceAttributeInput{BlockDeviceMappings: []types.InstanceBlockDeviceMappingSpecification{{
		DeviceName: aws.String("/dev/xvda"),
		Ebs:        &types.EbsInstanceBlockDeviceSpecification{DeleteOnTermination: aws.Bool(false)},
	}}})

	if got := aws.ToString(describeAttribute(t, client, id, types.InstanceAttributeNameInstanceInitiatedShutdownBehavior).InstanceInitiatedShutdownBehavior.Value); got != "terminate" {
		t.Errorf("shutdown behavior = %q, want terminate", got)
	}

	if !aws.ToBool(describeAttribute(t, client, id, types.InstanceAttributeNameDisableApiTermination).DisableApiTermination.Value) {
		t.Error("disableApiTermination is false after it was set")
	}

	if !aws.ToBool(describeAttribute(t, client, id, types.InstanceAttributeNameDisableApiStop).DisableApiStop.Value) {
		t.Error("disableApiStop is false after it was set")
	}

	if aws.ToBool(describeAttribute(t, client, id, types.InstanceAttributeNameSourceDestCheck).SourceDestCheck.Value) {
		t.Error("sourceDestCheck is true after it was cleared")
	}

	root := describeAttribute(t, client, id, types.InstanceAttributeNameBlockDeviceMapping)
	golden.New(t, golden.WithIgnoreFields(attributeIgnore...)).Assert(t.Name()+"_root_kept", root)

	// Stopping is refused while the instance is protected from it, and the
	// attributes that need a stopped instance are refused while it runs.
	_, err := client.StopInstances(ctx, &ec2.StopInstancesInput{InstanceIds: []string{id}})
	golden.New(t, golden.WithIgnoreFields("Message")).Assert(t.Name()+"_stop_protected", asEC2APIError(t, err))

	modify(&ec2.ModifyInstanceAttributeInput{DisableApiStop: &types.AttributeBooleanValue{Value: aws.Bool(false)}})

	userData := base64.StdEncoding.EncodeToString([]byte("#!/bin/sh\necho changed\n"))

	for name, input := range map[string]*ec2.ModifyInstanceAttributeInput{
		"user_data_running": {InstanceId: aws.String(id), UserData: &types.BlobAttributeValue{Value: []byte("#!/bin/sh")}},
		"type_running":      {InstanceId: aws.String(id), InstanceType: &types.AttributeValue{Value: aws.String("t3.small")}},
		"ebs_running":       {InstanceId: aws.String(id), EbsOptimized: &types.AttributeBooleanValue{Value: aws.Bool(true)}},
	} {
		_, err := client.ModifyInstanceAttribute(ctx, input)
		golden.New(t, golden.WithIgnoreFields("Message")).Assert(t.Name()+"_"+name, asEC2APIError(t, err))
	}

	if _, err := client.StopInstances(ctx, &ec2.StopInstancesInput{InstanceIds: []string{id}}); err != nil {
		t.Fatal(err)
	}

	// The SDK base64 encodes a blob, so the stored text is the encoding.
	modify(&ec2.ModifyInstanceAttributeInput{UserData: &types.BlobAttributeValue{Value: []byte("#!/bin/sh\necho changed\n")}})
	modify(&ec2.ModifyInstanceAttributeInput{InstanceType: &types.AttributeValue{Value: aws.String("t3.small")}})

	if got := aws.ToString(describeAttribute(t, client, id, types.InstanceAttributeNameUserData).UserData.Value); got != userData {
		t.Errorf("user data = %q, want %q", got, userData)
	}

	if got := aws.ToString(describeAttribute(t, client, id, types.InstanceAttributeNameInstanceType).InstanceType.Value); got != "t3.small" {
		t.Errorf("instance type = %q, want t3.small", got)
	}

	// The legacy Attribute and Value pair names the same attributes.
	if _, err := client.ModifyInstanceAttribute(ctx, &ec2.ModifyInstanceAttributeInput{
		InstanceId: aws.String(id),
		Attribute:  types.InstanceAttributeNameInstanceInitiatedShutdownBehavior,
		Value:      aws.String("stop"),
	}); err != nil {
		t.Fatal(err)
	}

	if got := aws.ToString(describeAttribute(t, client, id, types.InstanceAttributeNameInstanceInitiatedShutdownBehavior).InstanceInitiatedShutdownBehavior.Value); got != "stop" {
		t.Errorf("shutdown behavior = %q, want stop", got)
	}
}

func TestEC2_ModifyInstanceAttribute_LaunchSettingErrors(t *testing.T) {
	client := newEC2Client(t)

	id := *runLaunchInstance(t, client, &ec2.RunInstancesInput{
		ImageId:      aws.String("ami-0a1b2c3d4e5f60001"),
		InstanceType: types.InstanceTypeT3Micro,
	}).Instances[0].InstanceId

	if _, err := client.StopInstances(t.Context(), &ec2.StopInstancesInput{InstanceIds: []string{id}}); err != nil {
		t.Fatal(err)
	}

	cases := map[string]*ec2.ModifyInstanceAttributeInput{
		"user_data_not_base64": {InstanceId: aws.String(id), Attribute: types.InstanceAttributeNameUserData, Value: aws.String("not base64!")},
		"shutdown_behavior": {
			InstanceId: aws.String(id), InstanceInitiatedShutdownBehavior: &types.AttributeValue{Value: aws.String("hibernate")},
		},
		"unknown_device": {
			InstanceId: aws.String(id),
			BlockDeviceMappings: []types.InstanceBlockDeviceMappingSpecification{{
				DeviceName: aws.String("/dev/sdz"),
				Ebs:        &types.EbsInstanceBlockDeviceSpecification{DeleteOnTermination: aws.Bool(true)},
			}},
		},
		"no_device_name": {
			InstanceId: aws.String(id),
			BlockDeviceMappings: []types.InstanceBlockDeviceMappingSpecification{{
				Ebs: &types.EbsInstanceBlockDeviceSpecification{DeleteOnTermination: aws.Bool(true)},
			}},
		},
		"suppress_device": {
			InstanceId:          aws.String(id),
			BlockDeviceMappings: []types.InstanceBlockDeviceMappingSpecification{{DeviceName: aws.String("/dev/xvda"), NoDevice: aws.String("")}},
		},
	}

	for name, input := range cases {
		_, err := client.ModifyInstanceAttribute(t.Context(), input)
		golden.New(t, golden.WithIgnoreFields("Message")).Assert(t.Name()+"_"+name, asEC2APIError(t, err))
	}
}
