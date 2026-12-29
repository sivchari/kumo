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

// createASGSecurityGroup creates a security group in the VPC of the subnet and
// returns its ID.
func createASGSecurityGroup(t *testing.T, subnet, name string) string {
	t.Helper()

	client := newEC2Client(t)
	must := asgCheck(t)
	subnets := must(client.DescribeSubnets(t.Context(), &ec2.DescribeSubnetsInput{SubnetIds: []string{subnet}})).(*ec2.DescribeSubnetsOutput)
	group := must(client.CreateSecurityGroup(t.Context(), &ec2.CreateSecurityGroupInput{
		GroupName: aws.String(name), Description: aws.String(name), VpcId: subnets.Subnets[0].VpcId,
	})).(*ec2.CreateSecurityGroupOutput)
	t.Cleanup(func() {
		_, _ = client.DeleteSecurityGroup(context.Background(), &ec2.DeleteSecurityGroupInput{GroupId: group.GroupId})
	})

	return aws.ToString(group.GroupId)
}

// A launch configuration reaches the instances launched from it, and can be
// derived from an instance, as can a group.
func TestAutoScaling_InstancesOfLaunchConfiguration(t *testing.T) {
	client := newAutoScalingClient(t)
	ec2Client := newEC2Client(t)
	ctx := t.Context()
	must := asgCheck(t)
	name := "asg-it-lc-instance"
	subnet := createTestSubnet(t, ec2Client, "10.84.0.0/16", "10.84.1.0/24")
	securityGroup := createASGSecurityGroup(t, subnet, name)

	for _, configuration := range []string{name, name + "-derived", name + "-from-instance"} {
		t.Cleanup(func() {
			_, _ = client.DeleteLaunchConfiguration(context.Background(), &autoscaling.DeleteLaunchConfigurationInput{
				LaunchConfigurationName: aws.String(configuration),
			})
		})
	}

	must(client.CreateLaunchConfiguration(ctx, &autoscaling.CreateLaunchConfigurationInput{
		LaunchConfigurationName: aws.String(name), ImageId: aws.String(asgImageID), InstanceType: aws.String(asgInstanceType),
		KeyName: aws.String("asg-key"), SecurityGroups: []string{securityGroup},
		BlockDeviceMappings: []types.BlockDeviceMapping{{DeviceName: aws.String("/dev/sdf"), Ebs: &types.Ebs{VolumeSize: aws.Int32(20)}}},
	}))
	createASG(t, client, &autoscaling.CreateAutoScalingGroupInput{
		AutoScalingGroupName: aws.String(name), LaunchConfigurationName: aws.String(name),
		MinSize: aws.Int32(0), MaxSize: aws.Int32(1), DesiredCapacity: aws.Int32(1), VPCZoneIdentifier: aws.String(subnet),
	})

	id := asgInstanceIDs(describeASG(t, client, name))[0]
	instance := ec2InstancesByID(t, []string{id})[id]

	if len(instance.SecurityGroups) != 1 || aws.ToString(instance.SecurityGroups[0].GroupId) != securityGroup {
		t.Errorf("security groups = %+v, want %s", instance.SecurityGroups, securityGroup)
	}

	if instance.Monitoring == nil || instance.Monitoring.State != ec2types.MonitoringStateEnabled {
		t.Errorf("monitoring = %+v, want enabled by default", instance.Monitoring)
	}

	if !slices.ContainsFunc(instance.BlockDeviceMappings, func(m ec2types.InstanceBlockDeviceMapping) bool {
		return aws.ToString(m.DeviceName) == "/dev/sdf"
	}) {
		t.Errorf("block devices = %+v, want /dev/sdf among them", instance.BlockDeviceMappings)
	}

	must(client.CreateLaunchConfiguration(ctx, &autoscaling.CreateLaunchConfigurationInput{
		LaunchConfigurationName: aws.String(name + "-derived"), InstanceId: aws.String(id), InstanceType: aws.String("t3.small"),
	}))
	derived := must(client.DescribeLaunchConfigurations(ctx, &autoscaling.DescribeLaunchConfigurationsInput{
		LaunchConfigurationNames: []string{name + "-derived"},
	})).(*autoscaling.DescribeLaunchConfigurationsOutput).LaunchConfigurations

	if len(derived) != 1 || aws.ToString(derived[0].InstanceType) != "t3.small" || aws.ToString(derived[0].ImageId) != asgImageID ||
		aws.ToString(derived[0].KeyName) != "asg-key" || !slices.Equal(derived[0].SecurityGroups, []string{securityGroup}) {
		t.Errorf("derived launch configurations = %+v", derived)
	}

	createASG(t, client, &autoscaling.CreateAutoScalingGroupInput{
		AutoScalingGroupName: aws.String(name + "-from-instance"), InstanceId: aws.String(id),
		MinSize: aws.Int32(0), MaxSize: aws.Int32(1),
	})

	if got := aws.ToString(describeASG(t, client, name+"-from-instance").VPCZoneIdentifier); got != subnet {
		t.Errorf("VPCZoneIdentifier of a group from an instance = %q, want %q", got, subnet)
	}

	must(ec2Client.TerminateInstances(ctx, &ec2.TerminateInstancesInput{InstanceIds: []string{id}}))

	_, terminated := client.CreateLaunchConfiguration(ctx, &autoscaling.CreateLaunchConfigurationInput{
		LaunchConfigurationName: aws.String(name + "-terminated"), InstanceId: aws.String(id),
	})
	if terminated == nil {
		t.Error("a launch configuration was derived from a terminated instance")
	}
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
	assertEC2State(t, append(asgInstanceIDs(scaledIn), ids...), ec2types.InstanceStateNameTerminated)
	assertASG(t, "deleted", must(client.DescribeAutoScalingGroups(ctx, &autoscaling.DescribeAutoScalingGroupsInput{
		AutoScalingGroupNames: []string{name},
	})))

	kept := must(client.DescribeScalingActivities(ctx, &autoscaling.DescribeScalingActivitiesInput{
		AutoScalingGroupName: aws.String(name), IncludeDeletedGroups: aws.Bool(true),
	})).(*autoscaling.DescribeScalingActivitiesOutput)

	if !slices.ContainsFunc(kept.Activities, func(a types.Activity) bool {
		return strings.Contains(aws.ToString(a.Cause), "a user request update of AutoScalingGroup constraints")
	}) {
		t.Errorf("no activity of the deleted group says an update caused it: %+v", kept.Activities)
	}

	others := must(client.DescribeScalingActivities(ctx, &autoscaling.DescribeScalingActivitiesInput{})).(*autoscaling.DescribeScalingActivitiesOutput)
	if slices.ContainsFunc(others.Activities, func(a types.Activity) bool { return aws.ToString(a.AutoScalingGroupName) == name }) {
		t.Error("the activities of a deleted group are listed without IncludeDeletedGroups")
	}
}

// Deletion protection refuses the deletions it names.
func TestAutoScaling_DeletionProtection(t *testing.T) {
	client := newAutoScalingClient(t)
	ctx := t.Context()
	must := asgCheck(t)
	name := newTestASG(t, client, "asg-it-protected", 0, 1, 0)

	protect := func(level types.DeletionProtection) {
		t.Helper()
		must(client.UpdateAutoScalingGroup(ctx, &autoscaling.UpdateAutoScalingGroupInput{
			AutoScalingGroupName: aws.String(name), DeletionProtection: level,
		}))
	}
	remove := func(force bool) error {
		_, err := client.DeleteAutoScalingGroup(ctx, &autoscaling.DeleteAutoScalingGroupInput{
			AutoScalingGroupName: aws.String(name), ForceDelete: aws.Bool(force),
		})

		return err
	}

	protect(types.DeletionProtectionPreventAllDeletion)
	all := asgErrorOf(t, "preventAll", remove(false))

	protect(types.DeletionProtectionPreventForceDeletion)
	forced := asgErrorOf(t, "preventForce", remove(true))

	assertASG(t, "protected", describeASG(t, client, name))
	assertASG(t, "errors", []asgErrorOutcome{all, forced})

	protect(types.DeletionProtectionNone)

	if err := remove(true); err != nil {
		t.Errorf("failed to delete an unprotected group: %v", err)
	}
}

// Groups are selected by name and by their tags, a page at a time.
func TestAutoScaling_DescribeGroups(t *testing.T) {
	client := newAutoScalingClient(t)
	ctx := t.Context()
	must := asgCheck(t)
	blue, green := "asg-it-describe-blue", "asg-it-describe-green"

	createASGLaunchConfiguration(t, client, blue)

	for name, tags := range map[string]map[string]string{
		blue:  {"asg-it-env": "asg-it-blue"},
		green: {"asg-it-blue": "asg-it-green", "asg-it-color": "asg-it-green"},
	} {
		create := &autoscaling.CreateAutoScalingGroupInput{
			AutoScalingGroupName: aws.String(name), LaunchConfigurationName: aws.String(blue),
			MinSize: aws.Int32(1), MaxSize: aws.Int32(2), AvailabilityZones: []string{asgZoneA},
			NewInstancesProtectedFromScaleIn: aws.Bool(true),
		}
		for key, value := range tags {
			create.Tags = append(create.Tags, types.Tag{Key: aws.String(key), Value: aws.String(value)})
		}

		createASG(t, client, create)
	}

	describe := func(input *autoscaling.DescribeAutoScalingGroupsInput) *autoscaling.DescribeAutoScalingGroupsOutput {
		t.Helper()

		return must(client.DescribeAutoScalingGroups(ctx, input)).(*autoscaling.DescribeAutoScalingGroupsOutput)
	}
	tagged := func(filter, value string) string {
		t.Helper()

		out := describe(&autoscaling.DescribeAutoScalingGroupsInput{
			Filters: []types.Filter{{Name: aws.String(filter), Values: []string{value}}},
		})

		names := []string{}
		for _, group := range out.AutoScalingGroups {
			names = append(names, aws.ToString(group.AutoScalingGroupName))
		}

		return strings.Join(names, ",")
	}

	assertASG(t, "byTag", map[string]string{
		"key":                   tagged("tag-key", "asg-it-env"),
		"value":                 tagged("tag-value", "asg-it-blue"),
		"keyAndValue":           tagged("tag:asg-it-color", "asg-it-green"),
		"keyWithAnothersValues": tagged("tag:asg-it-env", "asg-it-green"),
	})

	// The desired capacity defaults to the minimum.
	assertASG(t, "defaults", describeASG(t, client, blue))

	page := describe(&autoscaling.DescribeAutoScalingGroupsInput{
		AutoScalingGroupNames: []string{blue, green}, MaxRecords: aws.Int32(1), IncludeInstances: aws.Bool(false),
	})
	if len(page.AutoScalingGroups) != 1 || len(page.AutoScalingGroups[0].Instances) != 0 || page.NextToken == nil {
		t.Fatalf("first page = %d groups, token %v, want one group without instances", len(page.AutoScalingGroups), page.NextToken)
	}

	rest := describe(&autoscaling.DescribeAutoScalingGroupsInput{
		AutoScalingGroupNames: []string{blue, green}, MaxRecords: aws.Int32(1), NextToken: page.NextToken,
	})
	if len(rest.AutoScalingGroups) != 1 || aws.ToString(rest.AutoScalingGroups[0].AutoScalingGroupName) != green || rest.NextToken != nil {
		t.Errorf("second page = %+v, want %s alone", rest.AutoScalingGroups, green)
	}

	limits := must(client.DescribeAccountLimits(ctx, &autoscaling.DescribeAccountLimitsInput{})).(*autoscaling.DescribeAccountLimitsOutput)
	groups := describe(&autoscaling.DescribeAutoScalingGroupsInput{}).AutoScalingGroups
	configurations := must(client.DescribeLaunchConfigurations(ctx, &autoscaling.DescribeLaunchConfigurationsInput{})).(*autoscaling.DescribeLaunchConfigurationsOutput)

	if int(aws.ToInt32(limits.NumberOfAutoScalingGroups)) != len(groups) ||
		int(aws.ToInt32(limits.NumberOfLaunchConfigurations)) != len(configurations.LaunchConfigurations) {
		t.Errorf("limits count %d groups and %d configurations, want %d and %d", aws.ToInt32(limits.NumberOfAutoScalingGroups),
			aws.ToInt32(limits.NumberOfLaunchConfigurations), len(groups), len(configurations.LaunchConfigurations))
	}
}

// runningASGInstances returns what EC2 runs for the group, asking Auto Scaling
// nothing.
func runningASGInstances(t *testing.T, name string) []string {
	t.Helper()

	out, err := newEC2Client(t).DescribeInstances(t.Context(), &ec2.DescribeInstancesInput{
		Filters: []ec2types.Filter{
			{Name: aws.String("tag:" + asgGroupNameTag), Values: []string{name}},
			{Name: aws.String("instance-state-name"), Values: []string{"running"}},
		},
	})
	if err != nil {
		t.Fatalf("failed to describe instances: %v", err)
	}

	ids := []string{}

	for _, reservation := range out.Reservations {
		for _, instance := range reservation.Instances {
			ids = append(ids, aws.ToString(instance.InstanceId))
		}
	}

	return ids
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

	if running := runningASGInstances(t, name); len(running) != 2 {
		t.Errorf("EC2 runs %v before Auto Scaling is asked, want a replacement among two", running)
	}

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

	// Termination protection of EC2 does not bind Auto Scaling.
	must(newEC2Client(t).ModifyInstanceAttribute(ctx, &ec2.ModifyInstanceAttributeInput{
		InstanceId: aws.String(ids[0]), DisableApiTermination: &ec2types.AttributeBooleanValue{Value: aws.Bool(true)},
	}))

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

	activities := must(client.DescribeScalingActivities(ctx, &autoscaling.DescribeScalingActivitiesInput{
		AutoScalingGroupName: aws.String(name),
	})).(*autoscaling.DescribeScalingActivitiesOutput)
	assertASG(t, "activities", activities)

	// The goldens cannot hold a description, which names its instance.
	for _, activity := range activities.Activities {
		if !strings.Contains(aws.ToString(activity.Description), "EC2 instance: i-") {
			t.Errorf("description = %q, want it to name the instance", aws.ToString(activity.Description))
		}
	}

	found := func(input autoscaling.DescribeScalingActivitiesInput) int {
		t.Helper()

		input.AutoScalingGroupName = aws.String(name)

		return len(must(client.DescribeScalingActivities(ctx, &input)).(*autoscaling.DescribeScalingActivitiesOutput).Activities)
	}
	filtered := func(filter, value string) int {
		return found(autoscaling.DescribeScalingActivitiesInput{Filters: []types.Filter{{Name: aws.String(filter), Values: []string{value}}}})
	}

	if got := found(autoscaling.DescribeScalingActivitiesInput{ActivityIds: []string{aws.ToString(activities.Activities[0].ActivityId)}}); got != 1 {
		t.Errorf("%d activities for one ID, want 1", got)
	}

	if got := filtered("Status", "Failed"); got != 0 {
		t.Errorf("%d failed activities, want none", got)
	}

	if got := filtered("StartTimeLowerBound", "2099-01-01T00:00:00Z"); got != 0 {
		t.Errorf("%d activities started after 2099, want none", got)
	}

	_, belowMin := client.TerminateInstanceInAutoScalingGroup(ctx, &autoscaling.TerminateInstanceInAutoScalingGroupInput{
		InstanceId: aws.String(ids[1]), ShouldDecrementDesiredCapacity: aws.Bool(true),
	})
	_, detachBelowMin := client.DetachInstances(ctx, &autoscaling.DetachInstancesInput{
		AutoScalingGroupName: aws.String(name), InstanceIds: ids[1:], ShouldDecrementDesiredCapacity: aws.Bool(true),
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
		asgErrorOf(t, "detachBelowMinSize", detachBelowMin),
	})

	// A grace period holds off an unhealthy report unless told not to.
	must(client.UpdateAutoScalingGroup(ctx, &autoscaling.UpdateAutoScalingGroupInput{
		AutoScalingGroupName: aws.String(name), HealthCheckGracePeriod: aws.Int32(3600),
	}))

	report := &autoscaling.SetInstanceHealthInput{InstanceId: aws.String(ids[1]), HealthStatus: aws.String("Unhealthy")}
	must(client.SetInstanceHealth(ctx, report))

	if got := asgInstanceIDs(describeASG(t, client, name)); !slices.Equal(got, ids[1:]) {
		t.Errorf("instances = %v after a report within the grace period, want %v", got, ids[1:])
	}

	report.ShouldRespectGracePeriod = aws.Bool(false)
	must(client.SetInstanceHealth(ctx, report))

	if got := asgInstanceIDs(describeASG(t, client, name)); len(got) != 1 || got[0] == ids[1] {
		t.Errorf("instances = %v after a report past the grace period, want %s replaced", got, ids[1])
	}
}

// A suspended process holds back what it does.
func TestAutoScaling_SuspendedProcesses(t *testing.T) {
	client := newAutoScalingClient(t)
	ctx := t.Context()
	must := asgCheck(t)
	name := newTestASG(t, client, "asg-it-suspend", 0, 2, 2)
	ids := asgInstanceIDs(describeASG(t, client, name))
	processes := []string{"Terminate", "HealthCheck"}

	must(client.SuspendProcesses(ctx, &autoscaling.SuspendProcessesInput{
		AutoScalingGroupName: aws.String(name), ScalingProcesses: processes,
	}))
	must(client.SetDesiredCapacity(ctx, &autoscaling.SetDesiredCapacityInput{AutoScalingGroupName: aws.String(name), DesiredCapacity: aws.Int32(1)}))
	must(newEC2Client(t).StopInstances(ctx, &ec2.StopInstancesInput{InstanceIds: ids[:1]}))

	group := describeASG(t, client, name)
	if got := asgInstanceIDs(group); !slices.Equal(got, ids) {
		t.Errorf("instances = %v with %v suspended, want %v", got, processes, ids)
	}

	assertASG(t, "suspended", group)

	must(client.ResumeProcesses(ctx, &autoscaling.ResumeProcessesInput{
		AutoScalingGroupName: aws.String(name), ScalingProcesses: processes,
	}))

	if got := asgInstanceIDs(describeASG(t, client, name)); !slices.Equal(got, ids[1:]) {
		t.Errorf("instances = %v after resuming, want the stopped one gone, %v", got, ids[1:])
	}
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

	// Rebalancing into a new zone leaves protected instances where they are,
	// and launches nothing when there is none it may replace.
	must(client.SetInstanceProtection(ctx, &autoscaling.SetInstanceProtectionInput{
		AutoScalingGroupName: aws.String(name), InstanceIds: asgInstanceIDs(group), ProtectedFromScaleIn: aws.Bool(true),
	}))

	activities := func() int {
		out := must(client.DescribeScalingActivities(ctx, &autoscaling.DescribeScalingActivitiesInput{
			AutoScalingGroupName: aws.String(name),
		})).(*autoscaling.DescribeScalingActivitiesOutput)

		return len(out.Activities)
	}
	before := activities()

	must(client.UpdateAutoScalingGroup(ctx, &autoscaling.UpdateAutoScalingGroupInput{
		AutoScalingGroupName: aws.String(name),
		VPCZoneIdentifier:    aws.String(strings.Join(subnets, ",")),
	}))

	if got := asgInstanceIDs(describeASG(t, client, name)); !slices.Equal(got, asgInstanceIDs(group)) {
		t.Errorf("instances = %v, want the protected %v", got, asgInstanceIDs(group))
	}

	if after := activities(); after != before {
		t.Errorf("%d activities after adding a zone beside protected instances, want %d", after, before)
	}

	// A subnet the group did not have, in another zone, takes the instances.
	ec2Client := newEC2Client(t)
	other := must(ec2Client.DescribeSubnets(ctx, &ec2.DescribeSubnetsInput{SubnetIds: subnets[1:]})).(*ec2.DescribeSubnetsOutput).Subnets[0]
	created := must(ec2Client.CreateSubnet(ctx, &ec2.CreateSubnetInput{
		VpcId: other.VpcId, CidrBlock: aws.String("10.57.3.0/24"), AvailabilityZone: other.AvailabilityZone,
	})).(*ec2.CreateSubnetOutput)
	added := aws.ToString(created.Subnet.SubnetId)
	t.Cleanup(func() {
		_, _ = ec2Client.DeleteSubnet(context.Background(), &ec2.DeleteSubnetInput{SubnetId: aws.String(added)})
	})
	must(client.UpdateAutoScalingGroup(ctx, &autoscaling.UpdateAutoScalingGroupInput{
		AutoScalingGroupName: aws.String(name),
		VPCZoneIdentifier:    aws.String(added),
	}))
	must(client.SetInstanceProtection(ctx, &autoscaling.SetInstanceProtectionInput{
		AutoScalingGroupName: aws.String(name), InstanceIds: asgInstanceIDs(group), ProtectedFromScaleIn: aws.Bool(false),
	}))

	for _, instance := range ec2InstancesByID(t, asgInstanceIDs(describeASG(t, client, name))) {
		if aws.ToString(instance.SubnetId) != added {
			t.Errorf("instance is in subnet %s, want %s", aws.ToString(instance.SubnetId), added)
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

	launch := func(zone string, count int32) []string {
		t.Helper()

		out := must(ec2Client.RunInstances(ctx, &ec2.RunInstancesInput{
			ImageId: aws.String(asgImageID), MinCount: aws.Int32(count), MaxCount: aws.Int32(count),
			Placement: &ec2types.Placement{AvailabilityZone: aws.String(zone)},
		})).(*ec2.RunInstancesOutput)

		ids := []string{}
		for _, instance := range out.Instances {
			ids = append(ids, aws.ToString(instance.InstanceId))
		}

		t.Cleanup(func() {
			_, _ = ec2Client.TerminateInstances(context.Background(), &ec2.TerminateInstancesInput{InstanceIds: ids})
		})

		return ids
	}
	attachNew := func(ids []string) error {
		_, err := client.AttachInstances(ctx, &autoscaling.AttachInstancesInput{AutoScalingGroupName: aws.String(name), InstanceIds: ids})

		return err
	}

	stopped := launch(asgZoneA, 1)
	must(ec2Client.StopInstances(ctx, &ec2.StopInstancesInput{InstanceIds: stopped}))

	assertASG(t, "errors", []asgErrorOutcome{
		asgErrorOf(t, "attachedAlready", again),
		asgErrorOf(t, "protectNonMember", notMember),
		asgErrorOf(t, "detachNonMember", detachOutsider),
		asgErrorOf(t, "attachUnknown", unknown),
		asgErrorOf(t, "attachStopped", attachNew(stopped)),
		asgErrorOf(t, "attachFromAnotherZone", attachNew(launch("us-east-1c", 1))),
		asgErrorOf(t, "attachAboveMaxSize", attachNew(launch(asgZoneA, 4))),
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
	set.HealthCheckType = aws.String("ELB")
	set.CapacityRebalance = aws.Bool(true)
	set.TerminationPolicies = []string{"OldestInstance", "Default"}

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

	assertASG(t, "byKey", must(client.DescribeTags(ctx, &autoscaling.DescribeTagsInput{Filters: []types.Filter{
		{Name: aws.String("auto-scaling-group"), Values: []string{name}}, {Name: aws.String("key"), Values: []string{"app"}},
	}})))

	// A request with one bad tag changes nothing.
	_, partly := client.CreateOrUpdateTags(ctx, &autoscaling.CreateOrUpdateTagsInput{Tags: []types.Tag{tag("team", "a"), tag("aws:name", "x")}})
	if partly == nil {
		t.Error("a reserved key was accepted")
	}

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
