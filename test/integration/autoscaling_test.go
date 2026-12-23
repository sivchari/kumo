//go:build integration

package integration

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/autoscaling"
	"github.com/aws/aws-sdk-go-v2/service/autoscaling/types"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/aws/smithy-go"
	"github.com/sivchari/golden"
)

const (
	asgZoneA        = "us-east-1a"
	asgZoneB        = "us-east-1b"
	asgImageID      = "ami-0123456789abcdef0"
	asgInstanceType = "t3.micro"
	asgGroupNameTag = "aws:autoscaling:groupName"
)

// asgIgnore lists the fields of Auto Scaling responses that differ between
// runs.
var asgIgnore = []string{
	"InstanceId", "AutoScalingGroupARN", "LaunchConfigurationARN", "PolicyARN", "CreatedTime",
	"ActivityId", "StartTime", "EndTime", "Description", "Details", "VPCZoneIdentifier",
	"SuspensionReason", "NextToken", "ResultMetadata",
}

var asgInstanceIDPattern = regexp.MustCompile(`i-[0-9a-f]+`)

func newAutoScalingClient(t *testing.T) *autoscaling.Client {
	t.Helper()

	return autoscaling.NewFromConfig(awsConfig(t), func(o *autoscaling.Options) {
		o.BaseEndpoint = aws.String(testEndpoint())
	})
}

func assertASG(t *testing.T, name string, value any) {
	t.Helper()

	stabilizeCauses(value)
	golden.New(t, golden.WithIgnoreFields(asgIgnore...)).Assert(t.Name()+"_"+name, value)
}

// asgErrorOutcome is the code and message of a failed Auto Scaling call,
// recorded in goldens.
type asgErrorOutcome struct {
	Name    string
	Code    string
	Message string
}

// asgErrorOf returns the outcome of err, which must be an API error.
func asgErrorOf(t *testing.T, name string, err error) asgErrorOutcome {
	t.Helper()

	var apiErr smithy.APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("%s: expected an API error, got %v", name, err)
	}

	return asgErrorOutcome{
		Name:    name,
		Code:    apiErr.ErrorCode(),
		Message: asgInstanceIDPattern.ReplaceAllString(apiErr.ErrorMessage(), "i-*"),
	}
}

// asgCheck returns a function that fails the test if a call failed and passes
// its output through.
func asgCheck(t *testing.T) func(out any, err error) any {
	t.Helper()

	return func(out any, err error) any {
		t.Helper()

		if err != nil {
			t.Fatal(err)
		}

		return out
	}
}

// createASGLaunchConfiguration creates a launch configuration and deletes it
// on cleanup.
func createASGLaunchConfiguration(t *testing.T, client *autoscaling.Client, name string) {
	t.Helper()

	_, err := client.CreateLaunchConfiguration(t.Context(), &autoscaling.CreateLaunchConfigurationInput{
		LaunchConfigurationName: aws.String(name),
		ImageId:                 aws.String(asgImageID),
		InstanceType:            aws.String(asgInstanceType),
	})
	if err != nil {
		t.Fatalf("failed to create launch configuration: %v", err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteLaunchConfiguration(context.Background(), &autoscaling.DeleteLaunchConfigurationInput{
			LaunchConfigurationName: aws.String(name),
		})
	})
}

// createASG creates a group and force deletes it on cleanup.
func createASG(t *testing.T, client *autoscaling.Client, input *autoscaling.CreateAutoScalingGroupInput) string {
	t.Helper()

	name := aws.ToString(input.AutoScalingGroupName)

	if _, err := client.CreateAutoScalingGroup(t.Context(), input); err != nil {
		t.Fatalf("failed to create group: %v", err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteAutoScalingGroup(context.Background(), &autoscaling.DeleteAutoScalingGroupInput{
			AutoScalingGroupName: aws.String(name),
			ForceDelete:          aws.Bool(true),
		})
	})

	return name
}

// newTestASG creates a launch configuration and a group over two zones, both
// named after name.
func newTestASG(t *testing.T, client *autoscaling.Client, name string, minSize, maxSize, desired int32) string {
	t.Helper()

	createASGLaunchConfiguration(t, client, name)

	return createASG(t, client, &autoscaling.CreateAutoScalingGroupInput{
		AutoScalingGroupName:    aws.String(name),
		LaunchConfigurationName: aws.String(name),
		MinSize:                 aws.Int32(minSize),
		MaxSize:                 aws.Int32(maxSize),
		DesiredCapacity:         aws.Int32(desired),
		AvailabilityZones:       []string{asgZoneA, asgZoneB},
	})
}

func describeASG(t *testing.T, client *autoscaling.Client, name string) types.AutoScalingGroup {
	t.Helper()

	out, err := client.DescribeAutoScalingGroups(t.Context(), &autoscaling.DescribeAutoScalingGroupsInput{
		AutoScalingGroupNames: []string{name},
	})
	if err != nil {
		t.Fatalf("failed to describe group: %v", err)
	}

	if len(out.AutoScalingGroups) != 1 {
		t.Fatalf("expected group %s, got %d groups", name, len(out.AutoScalingGroups))
	}

	return out.AutoScalingGroups[0]
}

func asgInstanceIDs(group types.AutoScalingGroup) []string {
	ids := make([]string, len(group.Instances))
	for i, instance := range group.Instances {
		ids[i] = aws.ToString(instance.InstanceId)
	}

	return ids
}

// ec2InstancesByID returns what EC2 reports about the instances.
func ec2InstancesByID(t *testing.T, ids []string) map[string]ec2types.Instance {
	t.Helper()

	out, err := newEC2Client(t).DescribeInstances(t.Context(), &ec2.DescribeInstancesInput{InstanceIds: ids})
	if err != nil {
		t.Fatalf("failed to describe instances: %v", err)
	}

	instances := map[string]ec2types.Instance{}

	for _, reservation := range out.Reservations {
		for _, instance := range reservation.Instances {
			instances[aws.ToString(instance.InstanceId)] = instance
		}
	}

	return instances
}

func ec2TagValue(instance ec2types.Instance, key string) string {
	for _, tag := range instance.Tags {
		if aws.ToString(tag.Key) == key {
			return aws.ToString(tag.Value)
		}
	}

	return ""
}

func assertEC2State(t *testing.T, ids []string, state ec2types.InstanceStateName) {
	t.Helper()

	for id, instance := range ec2InstancesByID(t, ids) {
		if instance.State.Name != state {
			t.Errorf("instance %s: state %s, want %s", id, instance.State.Name, state)
		}
	}
}

func TestAutoScaling_LaunchConfiguration(t *testing.T) {
	client := newAutoScalingClient(t)
	ctx := t.Context()
	must := asgCheck(t)
	name := "asg-it-lc"

	create := &autoscaling.CreateLaunchConfigurationInput{
		LaunchConfigurationName: aws.String(name),
		ImageId:                 aws.String(asgImageID),
		InstanceType:            aws.String(asgInstanceType),
		KeyName:                 aws.String("asg-key"),
		SecurityGroups:          []string{"sg-12345678"},
		UserData:                aws.String("IyEvYmluL3No"),
		IamInstanceProfile:      aws.String("asg-profile"),
		EbsOptimized:            aws.Bool(true),
		BlockDeviceMappings: []types.BlockDeviceMapping{{
			DeviceName: aws.String("/dev/xvda"),
			Ebs:        &types.Ebs{VolumeSize: aws.Int32(20), VolumeType: aws.String("gp3")},
		}},
		MetadataOptions: &types.InstanceMetadataOptions{HttpTokens: types.InstanceMetadataHttpTokensStateRequired},
	}

	must(client.CreateLaunchConfiguration(ctx, create))
	t.Cleanup(func() {
		_, _ = client.DeleteLaunchConfiguration(context.Background(), &autoscaling.DeleteLaunchConfigurationInput{
			LaunchConfigurationName: aws.String(name),
		})
	})

	described := must(client.DescribeLaunchConfigurations(ctx, &autoscaling.DescribeLaunchConfigurationsInput{
		LaunchConfigurationNames: []string{name},
	}))
	assertASG(t, "describe", described)

	_, duplicate := client.CreateLaunchConfiguration(ctx, create)
	_, noImage := client.CreateLaunchConfiguration(ctx, &autoscaling.CreateLaunchConfigurationInput{
		LaunchConfigurationName: aws.String(name + "-noimage"),
		InstanceType:            aws.String(asgInstanceType),
	})
	_, unknown := client.DeleteLaunchConfiguration(ctx, &autoscaling.DeleteLaunchConfigurationInput{
		LaunchConfigurationName: aws.String(name + "-missing"),
	})
	assertASG(t, "errors", []asgErrorOutcome{
		asgErrorOf(t, "duplicate", duplicate),
		asgErrorOf(t, "noImage", noImage),
		asgErrorOf(t, "deleteUnknown", unknown),
	})

	must(client.DeleteLaunchConfiguration(ctx, &autoscaling.DeleteLaunchConfigurationInput{
		LaunchConfigurationName: aws.String(name),
	}))
}

func TestAutoScaling_GroupLifecycle(t *testing.T) {
	client := newAutoScalingClient(t)
	ctx := t.Context()
	name := "asg-it-group"
	must := asgCheck(t)

	createASGLaunchConfiguration(t, client, name)

	create := &autoscaling.CreateAutoScalingGroupInput{
		AutoScalingGroupName:    aws.String(name),
		LaunchConfigurationName: aws.String(name),
		MinSize:                 aws.Int32(1),
		MaxSize:                 aws.Int32(4),
		DesiredCapacity:         aws.Int32(2),
		AvailabilityZones:       []string{asgZoneA, asgZoneB},
		HealthCheckGracePeriod:  aws.Int32(300),
		Tags: []types.Tag{
			{Key: aws.String("Name"), Value: aws.String("web"), PropagateAtLaunch: aws.Bool(true)},
			{Key: aws.String("Owner"), Value: aws.String("team"), PropagateAtLaunch: aws.Bool(false)},
		},
	}
	createASG(t, client, create)

	group := describeASG(t, client, name)
	assertASG(t, "describe", group)

	ids := asgInstanceIDs(group)
	for id, instance := range ec2InstancesByID(t, ids) {
		if got := ec2TagValue(instance, asgGroupNameTag); got != name {
			t.Errorf("instance %s: %s = %q, want %q", id, asgGroupNameTag, got, name)
		}

		if ec2TagValue(instance, "Name") != "web" || ec2TagValue(instance, "Owner") != "" {
			t.Errorf("instance %s: unexpected tags %v", id, instance.Tags)
		}
	}

	_, duplicate := client.CreateAutoScalingGroup(ctx, create)
	_, inUse := client.DeleteLaunchConfiguration(ctx, &autoscaling.DeleteLaunchConfigurationInput{LaunchConfigurationName: aws.String(name)})
	_, tooMany := client.SetDesiredCapacity(ctx, &autoscaling.SetDesiredCapacityInput{AutoScalingGroupName: aws.String(name), DesiredCapacity: aws.Int32(5)})
	_, notEmpty := client.DeleteAutoScalingGroup(ctx, &autoscaling.DeleteAutoScalingGroupInput{AutoScalingGroupName: aws.String(name)})
	_, badSize := client.UpdateAutoScalingGroup(ctx, &autoscaling.UpdateAutoScalingGroupInput{AutoScalingGroupName: aws.String(name), MinSize: aws.Int32(9)})
	_, template := client.UpdateAutoScalingGroup(ctx, &autoscaling.UpdateAutoScalingGroupInput{
		AutoScalingGroupName: aws.String(name),
		LaunchTemplate:       &types.LaunchTemplateSpecification{LaunchTemplateName: aws.String("lt")},
	})
	_, missing := client.SetDesiredCapacity(ctx, &autoscaling.SetDesiredCapacityInput{AutoScalingGroupName: aws.String(name + "-missing"), DesiredCapacity: aws.Int32(1)})
	_, noZone := client.CreateAutoScalingGroup(ctx, &autoscaling.CreateAutoScalingGroupInput{
		AutoScalingGroupName:    aws.String(name + "-nozone"),
		LaunchConfigurationName: aws.String(name),
		MinSize:                 aws.Int32(0),
		MaxSize:                 aws.Int32(1),
	})
	_, noConfig := client.CreateAutoScalingGroup(ctx, &autoscaling.CreateAutoScalingGroupInput{
		AutoScalingGroupName:    aws.String(name + "-noconfig"),
		LaunchConfigurationName: aws.String(name + "-missing"),
		MinSize:                 aws.Int32(0),
		MaxSize:                 aws.Int32(1),
		AvailabilityZones:       []string{asgZoneA},
	})
	assertASG(t, "errors", []asgErrorOutcome{
		asgErrorOf(t, "duplicate", duplicate),
		asgErrorOf(t, "configurationInUse", inUse),
		asgErrorOf(t, "desiredAboveMax", tooMany),
		asgErrorOf(t, "deleteNotEmpty", notEmpty),
		asgErrorOf(t, "minAboveMax", badSize),
		asgErrorOf(t, "launchTemplate", template),
		asgErrorOf(t, "unknownGroup", missing),
		asgErrorOf(t, "noZone", noZone),
		asgErrorOf(t, "unknownConfiguration", noConfig),
	})

	must(client.SetDesiredCapacity(ctx, &autoscaling.SetDesiredCapacityInput{AutoScalingGroupName: aws.String(name), DesiredCapacity: aws.Int32(4)}))
	assertASG(t, "scaledOut", describeASG(t, client, name))

	must(client.UpdateAutoScalingGroup(ctx, &autoscaling.UpdateAutoScalingGroupInput{
		AutoScalingGroupName: aws.String(name),
		MaxSize:              aws.Int32(1),
	}))
	scaledIn := describeASG(t, client, name)
	assertASG(t, "scaledIn", scaledIn)
	assertEC2State(t, asgInstanceIDs(scaledIn), ec2types.InstanceStateNameRunning)

	must(client.DeleteAutoScalingGroup(ctx, &autoscaling.DeleteAutoScalingGroupInput{
		AutoScalingGroupName: aws.String(name),
		ForceDelete:          aws.Bool(true),
	}))
	assertEC2State(t, ids, ec2types.InstanceStateNameTerminated)
	assertASG(t, "deleted", must(client.DescribeAutoScalingGroups(ctx, &autoscaling.DescribeAutoScalingGroupsInput{
		AutoScalingGroupNames: []string{name},
	})))
}

// assertReplaced checks that the group has replaced the instance and is back
// at two instances EC2 runs.
func assertReplaced(t *testing.T, client *autoscaling.Client, name, replaced string) []string {
	t.Helper()

	ids := asgInstanceIDs(describeASG(t, client, name))
	if len(ids) != 2 || slices.Contains(ids, replaced) {
		t.Fatalf("expected %s to be replaced, got %v", replaced, ids)
	}

	assertEC2State(t, ids, ec2types.InstanceStateNameRunning)
	assertEC2State(t, []string{replaced}, ec2types.InstanceStateNameTerminated)

	return ids
}

func TestAutoScaling_Replacement(t *testing.T) {
	client := newAutoScalingClient(t)
	ctx := t.Context()
	must := asgCheck(t)
	name := newTestASG(t, client, "asg-it-replace", 1, 3, 2)
	ids := asgInstanceIDs(describeASG(t, client, name))

	// Terminated in EC2: the replacement is visible there at once.
	must(newEC2Client(t).TerminateInstances(ctx, &ec2.TerminateInstancesInput{InstanceIds: ids[:1]}))
	ids = assertReplaced(t, client, name, ids[0])

	// Stopped in EC2.
	stopped := ids[0]
	must(newEC2Client(t).StopInstances(ctx, &ec2.StopInstancesInput{InstanceIds: []string{stopped}}))
	ids = assertReplaced(t, client, name, stopped)

	// Marked unhealthy, with scale-in protection, which does not prevent it.
	must(client.SetInstanceProtection(ctx, &autoscaling.SetInstanceProtectionInput{
		AutoScalingGroupName: aws.String(name), InstanceIds: ids[:1], ProtectedFromScaleIn: aws.Bool(true),
	}))
	must(client.SetInstanceHealth(ctx, &autoscaling.SetInstanceHealthInput{InstanceId: aws.String(ids[0]), HealthStatus: aws.String("Unhealthy")}))
	ids = assertReplaced(t, client, name, ids[0])

	terminated := must(client.TerminateInstanceInAutoScalingGroup(ctx, &autoscaling.TerminateInstanceInAutoScalingGroupInput{
		InstanceId: aws.String(ids[0]), ShouldDecrementDesiredCapacity: aws.Bool(false),
	})).(*autoscaling.TerminateInstanceInAutoScalingGroupOutput)
	assertASG(t, "terminate", terminated)

	if description := aws.ToString(terminated.Activity.Description); description != "Terminating EC2 instance: "+ids[0] {
		t.Errorf("unexpected description %q", description)
	}

	ids = assertReplaced(t, client, name, ids[0])

	must(client.TerminateInstanceInAutoScalingGroup(ctx, &autoscaling.TerminateInstanceInAutoScalingGroupInput{
		InstanceId: aws.String(ids[0]), ShouldDecrementDesiredCapacity: aws.Bool(true),
	}))
	assertASG(t, "decremented", describeASG(t, client, name))

	assertASG(t, "activities", must(client.DescribeScalingActivities(ctx, &autoscaling.DescribeScalingActivitiesInput{
		AutoScalingGroupName: aws.String(name),
	})))

	_, belowMin := client.TerminateInstanceInAutoScalingGroup(ctx, &autoscaling.TerminateInstanceInAutoScalingGroupInput{
		InstanceId: aws.String(ids[1]), ShouldDecrementDesiredCapacity: aws.Bool(true),
	})
	_, unknown := client.TerminateInstanceInAutoScalingGroup(ctx, &autoscaling.TerminateInstanceInAutoScalingGroupInput{
		InstanceId: aws.String("i-0000000000"), ShouldDecrementDesiredCapacity: aws.Bool(true),
	})
	_, badStatus := client.SetInstanceHealth(ctx, &autoscaling.SetInstanceHealthInput{InstanceId: aws.String(ids[1]), HealthStatus: aws.String("Sick")})
	_, unknownHealth := client.SetInstanceHealth(ctx, &autoscaling.SetInstanceHealthInput{InstanceId: aws.String("i-0000000000"), HealthStatus: aws.String("Healthy")})
	_, badFilter := client.DescribeScalingActivities(ctx, &autoscaling.DescribeScalingActivitiesInput{
		Filters: []types.Filter{{Name: aws.String("Color"), Values: []string{"red"}}},
	})
	assertASG(t, "errors", []asgErrorOutcome{
		asgErrorOf(t, "belowMinSize", belowMin),
		asgErrorOf(t, "terminateUnknown", unknown),
		asgErrorOf(t, "badHealthStatus", badStatus),
		asgErrorOf(t, "healthOfUnknown", unknownHealth),
		asgErrorOf(t, "badActivityFilter", badFilter),
	})
}

// createASGSubnets creates a VPC with a subnet in each of two zones.
func createASGSubnets(t *testing.T) []string {
	t.Helper()

	client := newEC2Client(t)
	must := asgCheck(t)

	vpc := must(client.CreateVpc(t.Context(), &ec2.CreateVpcInput{CidrBlock: aws.String("10.57.0.0/16")})).(*ec2.CreateVpcOutput)
	t.Cleanup(func() {
		_, _ = client.DeleteVpc(context.Background(), &ec2.DeleteVpcInput{VpcId: vpc.Vpc.VpcId})
	})

	var ids []string

	for zone, cidr := range map[string]string{asgZoneA: "10.57.1.0/24", asgZoneB: "10.57.2.0/24"} {
		subnet := must(client.CreateSubnet(t.Context(), &ec2.CreateSubnetInput{
			VpcId: vpc.Vpc.VpcId, CidrBlock: aws.String(cidr), AvailabilityZone: aws.String(zone),
		})).(*ec2.CreateSubnetOutput)
		t.Cleanup(func() {
			_, _ = client.DeleteSubnet(context.Background(), &ec2.DeleteSubnetInput{SubnetId: subnet.Subnet.SubnetId})
		})

		ids = append(ids, aws.ToString(subnet.Subnet.SubnetId))
	}

	return ids
}

func TestAutoScaling_Subnets(t *testing.T) {
	client := newAutoScalingClient(t)
	ctx := t.Context()
	name := "asg-it-subnets"
	must := asgCheck(t)
	subnets := createASGSubnets(t)

	createASGLaunchConfiguration(t, client, name)
	createASG(t, client, &autoscaling.CreateAutoScalingGroupInput{
		AutoScalingGroupName:    aws.String(name),
		LaunchConfigurationName: aws.String(name),
		MinSize:                 aws.Int32(0),
		MaxSize:                 aws.Int32(4),
		DesiredCapacity:         aws.Int32(2),
		VPCZoneIdentifier:       aws.String(strings.Join(subnets, ",")),
	})

	group := describeASG(t, client, name)
	assertASG(t, "describe", group)

	used := []string{}
	for _, instance := range ec2InstancesByID(t, asgInstanceIDs(group)) {
		used = append(used, aws.ToString(instance.SubnetId))
	}

	slices.Sort(used)
	slices.Sort(subnets)

	if !slices.Equal(used, subnets) {
		t.Errorf("instances are in subnets %v, want one in each of %v", used, subnets)
	}

	// Leaving a zone moves its instances to the remaining one.
	must(client.UpdateAutoScalingGroup(ctx, &autoscaling.UpdateAutoScalingGroupInput{
		AutoScalingGroupName: aws.String(name),
		VPCZoneIdentifier:    aws.String(subnets[0]),
	}))

	group = describeASG(t, client, name)
	if len(group.Instances) != 2 || len(group.AvailabilityZones) != 1 {
		t.Fatalf("unexpected group after leaving a zone: %d instances in %v", len(group.Instances), group.AvailabilityZones)
	}

	for _, instance := range ec2InstancesByID(t, asgInstanceIDs(group)) {
		if aws.ToString(instance.SubnetId) != subnets[0] {
			t.Errorf("instance is in subnet %s, want %s", aws.ToString(instance.SubnetId), subnets[0])
		}
	}

	_, unknown := client.UpdateAutoScalingGroup(ctx, &autoscaling.UpdateAutoScalingGroupInput{
		AutoScalingGroupName: aws.String(name), VPCZoneIdentifier: aws.String("subnet-missing"),
	})
	outcome := asgErrorOf(t, "unknownSubnet", unknown)

	if outcome.Code != "ValidationError" {
		t.Errorf("unexpected error code %s", outcome.Code)
	}
}

func TestAutoScaling_AttachDetachAndProtection(t *testing.T) {
	client := newAutoScalingClient(t)
	ctx := t.Context()
	ec2Client := newEC2Client(t)
	must := asgCheck(t)
	name := newTestASG(t, client, "asg-it-attach", 0, 3, 1)

	run := must(ec2Client.RunInstances(ctx, &ec2.RunInstancesInput{
		ImageId: aws.String(asgImageID), MinCount: aws.Int32(1), MaxCount: aws.Int32(1),
		Placement: &ec2types.Placement{AvailabilityZone: aws.String(asgZoneB)},
	})).(*ec2.RunInstancesOutput)
	outside := aws.ToString(run.Instances[0].InstanceId)
	t.Cleanup(func() {
		_, _ = ec2Client.TerminateInstances(context.Background(), &ec2.TerminateInstancesInput{InstanceIds: []string{outside}})
	})

	attach := &autoscaling.AttachInstancesInput{AutoScalingGroupName: aws.String(name), InstanceIds: []string{outside}}
	must(client.AttachInstances(ctx, attach))
	assertASG(t, "attached", describeASG(t, client, name))

	if got := ec2TagValue(ec2InstancesByID(t, []string{outside})[outside], asgGroupNameTag); got != name {
		t.Errorf("attached instance: %s = %q, want %q", asgGroupNameTag, got, name)
	}

	assertASG(t, "instances", must(client.DescribeAutoScalingInstances(ctx, &autoscaling.DescribeAutoScalingInstancesInput{
		InstanceIds: []string{outside},
	})))

	_, again := client.AttachInstances(ctx, attach)

	detached := must(client.DetachInstances(ctx, &autoscaling.DetachInstancesInput{
		AutoScalingGroupName: aws.String(name), InstanceIds: []string{outside}, ShouldDecrementDesiredCapacity: aws.Bool(true),
	}))
	assertASG(t, "detach", detached)

	instance := ec2InstancesByID(t, []string{outside})[outside]
	if instance.State.Name != ec2types.InstanceStateNameRunning || ec2TagValue(instance, asgGroupNameTag) != "" {
		t.Errorf("detached instance: state %s, tags %v", instance.State.Name, instance.Tags)
	}

	// The protected instance survives the scale in.
	must(client.SetDesiredCapacity(ctx, &autoscaling.SetDesiredCapacityInput{AutoScalingGroupName: aws.String(name), DesiredCapacity: aws.Int32(3)}))
	ids := asgInstanceIDs(describeASG(t, client, name))
	must(client.SetInstanceProtection(ctx, &autoscaling.SetInstanceProtectionInput{
		AutoScalingGroupName: aws.String(name), InstanceIds: ids[:1], ProtectedFromScaleIn: aws.Bool(true),
	}))
	must(client.SetDesiredCapacity(ctx, &autoscaling.SetDesiredCapacityInput{AutoScalingGroupName: aws.String(name), DesiredCapacity: aws.Int32(0)}))

	group := describeASG(t, client, name)
	if got := asgInstanceIDs(group); !slices.Equal(got, ids[:1]) {
		t.Errorf("expected only the protected instance %s, got %v", ids[0], got)
	}

	assertASG(t, "protected", group)

	_, notMember := client.SetInstanceProtection(ctx, &autoscaling.SetInstanceProtectionInput{
		AutoScalingGroupName: aws.String(name), InstanceIds: []string{outside}, ProtectedFromScaleIn: aws.Bool(true),
	})
	_, detachOutsider := client.DetachInstances(ctx, &autoscaling.DetachInstancesInput{
		AutoScalingGroupName: aws.String(name), InstanceIds: []string{outside}, ShouldDecrementDesiredCapacity: aws.Bool(true),
	})
	_, unknown := client.AttachInstances(ctx, &autoscaling.AttachInstancesInput{
		AutoScalingGroupName: aws.String(name), InstanceIds: []string{"i-0000000000"},
	})
	assertASG(t, "errors", []asgErrorOutcome{
		asgErrorOf(t, "attachedAlready", again),
		asgErrorOf(t, "protectNonMember", notMember),
		asgErrorOf(t, "detachNonMember", detachOutsider),
		asgErrorOf(t, "attachUnknown", unknown),
	})
}

func TestAutoScaling_RepeatedInstanceIDs(t *testing.T) {
	client := newAutoScalingClient(t)
	ctx := t.Context()
	ec2Client := newEC2Client(t)
	must := asgCheck(t)
	name := newTestASG(t, client, "asg-it-repeated", 0, 5, 0)

	run := must(ec2Client.RunInstances(ctx, &ec2.RunInstancesInput{
		ImageId: aws.String(asgImageID), MinCount: aws.Int32(1), MaxCount: aws.Int32(1),
		Placement: &ec2types.Placement{AvailabilityZone: aws.String(asgZoneA)},
	})).(*ec2.RunInstancesOutput)
	outside := aws.ToString(run.Instances[0].InstanceId)
	t.Cleanup(func() {
		_, _ = ec2Client.TerminateInstances(context.Background(), &ec2.TerminateInstancesInput{InstanceIds: []string{outside}})
	})

	repeated := []string{outside, outside, outside}

	must(client.AttachInstances(ctx, &autoscaling.AttachInstancesInput{AutoScalingGroupName: aws.String(name), InstanceIds: repeated}))
	assertASG(t, "attached", describeASG(t, client, name))
	assertEC2State(t, []string{outside}, ec2types.InstanceStateNameRunning)

	must(client.SetInstanceProtection(ctx, &autoscaling.SetInstanceProtectionInput{
		AutoScalingGroupName: aws.String(name), InstanceIds: repeated, ProtectedFromScaleIn: aws.Bool(true),
	}))
	must(client.SetDesiredCapacity(ctx, &autoscaling.SetDesiredCapacityInput{AutoScalingGroupName: aws.String(name), DesiredCapacity: aws.Int32(4)}))

	assertASG(t, "detach", must(client.DetachInstances(ctx, &autoscaling.DetachInstancesInput{
		AutoScalingGroupName: aws.String(name), InstanceIds: repeated, ShouldDecrementDesiredCapacity: aws.Bool(true),
	})))

	group := describeASG(t, client, name)
	assertASG(t, "detached", group)
	assertEC2State(t, append(asgInstanceIDs(group), outside), ec2types.InstanceStateNameRunning)
}

// The values the API documents for clearing a setting.
func TestAutoScaling_ClearedSettings(t *testing.T) {
	client := newAutoScalingClient(t)
	ctx := t.Context()
	name := newTestASG(t, client, "asg-it-clear", 0, 1, 0)

	update := func(input autoscaling.UpdateAutoScalingGroupInput) error {
		input.AutoScalingGroupName = aws.String(name)
		_, err := client.UpdateAutoScalingGroup(ctx, &input)

		return err
	}
	policy := func(low, high *int32) autoscaling.UpdateAutoScalingGroupInput {
		return autoscaling.UpdateAutoScalingGroupInput{
			InstanceMaintenancePolicy: &types.InstanceMaintenancePolicy{MinHealthyPercentage: low, MaxHealthyPercentage: high},
		}
	}

	set := policy(aws.Int32(90), aws.Int32(120))
	set.DefaultInstanceWarmup = aws.Int32(60)
	set.MaxInstanceLifetime = aws.Int32(86400)
	set.Context = aws.String("blue")

	if err := update(set); err != nil {
		t.Fatal(err)
	}

	assertASG(t, "set", describeASG(t, client, name))

	cleared := policy(aws.Int32(-1), aws.Int32(-1))
	cleared.DefaultInstanceWarmup = aws.Int32(-1)
	cleared.MaxInstanceLifetime = aws.Int32(0)
	cleared.Context = aws.String("")

	if err := update(cleared); err != nil {
		t.Fatal(err)
	}

	assertASG(t, "cleared", describeASG(t, client, name))

	assertASG(t, "errors", []asgErrorOutcome{
		asgErrorOf(t, "onlyMinimum", update(policy(aws.Int32(90), nil))),
		asgErrorOf(t, "onlyOneCleared", update(policy(aws.Int32(-1), aws.Int32(120)))),
		asgErrorOf(t, "tooFarApart", update(policy(aws.Int32(50), aws.Int32(200)))),
		asgErrorOf(t, "maximumBelowHundred", update(policy(aws.Int32(50), aws.Int32(90)))),
	})
}

func TestAutoScaling_Tags(t *testing.T) {
	client := newAutoScalingClient(t)
	ctx := t.Context()
	must := asgCheck(t)
	name := newTestASG(t, client, "asg-it-tags", 0, 1, 0)

	tag := func(key, value string) types.Tag {
		return types.Tag{
			ResourceId: aws.String(name), ResourceType: aws.String("auto-scaling-group"),
			Key: aws.String(key), Value: aws.String(value), PropagateAtLaunch: aws.Bool(true),
		}
	}
	describe := &autoscaling.DescribeTagsInput{Filters: []types.Filter{{Name: aws.String("auto-scaling-group"), Values: []string{name}}}}

	must(client.CreateOrUpdateTags(ctx, &autoscaling.CreateOrUpdateTagsInput{Tags: []types.Tag{tag("env", "dev"), tag("app", "web")}}))
	must(client.CreateOrUpdateTags(ctx, &autoscaling.CreateOrUpdateTagsInput{Tags: []types.Tag{tag("env", "prod")}}))
	assertASG(t, "describe", must(client.DescribeTags(ctx, describe)))

	filtered := must(client.DescribeAutoScalingGroups(ctx, &autoscaling.DescribeAutoScalingGroupsInput{
		Filters: []types.Filter{{Name: aws.String("tag:env"), Values: []string{"prod"}}},
	})).(*autoscaling.DescribeAutoScalingGroupsOutput)
	assertASG(t, "filteredGroups", len(filtered.AutoScalingGroups))

	must(client.DeleteTags(ctx, &autoscaling.DeleteTagsInput{Tags: []types.Tag{tag("env", "prod")}}))
	assertASG(t, "afterDelete", must(client.DescribeTags(ctx, describe)))

	missing := tag("env", "dev")
	missing.ResourceId = aws.String(name + "-missing")
	_, unknownGroup := client.CreateOrUpdateTags(ctx, &autoscaling.CreateOrUpdateTagsInput{Tags: []types.Tag{missing}})
	_, reserved := client.CreateOrUpdateTags(ctx, &autoscaling.CreateOrUpdateTagsInput{Tags: []types.Tag{tag("aws:name", "x")}})
	_, deleteMissing := client.DeleteTags(ctx, &autoscaling.DeleteTagsInput{Tags: []types.Tag{missing}})
	_, badFilter := client.DescribeTags(ctx, &autoscaling.DescribeTagsInput{Filters: []types.Filter{{Name: aws.String("color"), Values: []string{"red"}}}})
	assertASG(t, "errors", []asgErrorOutcome{
		asgErrorOf(t, "unknownGroup", unknownGroup),
		asgErrorOf(t, "reservedKey", reserved),
		asgErrorOf(t, "deleteFromUnknownGroup", deleteMissing),
		asgErrorOf(t, "badFilter", badFilter),
	})
}

func TestAutoScaling_StaticDescriptions(t *testing.T) {
	client := newAutoScalingClient(t)
	ctx := t.Context()
	must := asgCheck(t)

	assertASG(t, "adjustmentTypes", must(client.DescribeAdjustmentTypes(ctx, &autoscaling.DescribeAdjustmentTypesInput{})))
	assertASG(t, "notificationTypes", must(client.DescribeAutoScalingNotificationTypes(ctx, &autoscaling.DescribeAutoScalingNotificationTypesInput{})))
	assertASG(t, "lifecycleHookTypes", must(client.DescribeLifecycleHookTypes(ctx, &autoscaling.DescribeLifecycleHookTypesInput{})))
	assertASG(t, "metricCollectionTypes", must(client.DescribeMetricCollectionTypes(ctx, &autoscaling.DescribeMetricCollectionTypesInput{})))
	assertASG(t, "scalingProcessTypes", must(client.DescribeScalingProcessTypes(ctx, &autoscaling.DescribeScalingProcessTypesInput{})))
	assertASG(t, "terminationPolicyTypes", must(client.DescribeTerminationPolicyTypes(ctx, &autoscaling.DescribeTerminationPolicyTypesInput{})))

	limits := must(client.DescribeAccountLimits(ctx, &autoscaling.DescribeAccountLimitsInput{}))
	golden.New(t, golden.WithIgnoreFields("NumberOfAutoScalingGroups", "NumberOfLaunchConfigurations", "ResultMetadata")).
		Assert(t.Name()+"_accountLimits", limits)

	_, badToken := client.DescribeAutoScalingGroups(ctx, &autoscaling.DescribeAutoScalingGroupsInput{NextToken: aws.String("nonsense")})
	_, badPage := client.DescribeAutoScalingInstances(ctx, &autoscaling.DescribeAutoScalingInstancesInput{MaxRecords: aws.Int32(500)})
	assertASG(t, "errors", []asgErrorOutcome{
		asgErrorOf(t, "badNextToken", badToken),
		asgErrorOf(t, "badMaxRecords", badPage),
	})
}
