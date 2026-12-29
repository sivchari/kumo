//go:build integration

package integration

import (
	"context"
	"encoding/base64"
	"slices"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/autoscaling"
	"github.com/aws/aws-sdk-go-v2/service/autoscaling/types"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/aws/aws-sdk-go-v2/service/ssm"
	ssmtypes "github.com/aws/aws-sdk-go-v2/service/ssm/types"
	"github.com/sivchari/golden"
)

// assertASGTemplate is assertASG for responses that name a launch template,
// whose ID differs between runs.
func assertASGTemplate(t *testing.T, name string, value any) {
	t.Helper()

	stabilizeCauses(value)
	golden.New(t, golden.WithIgnoreFields(append(slices.Clone(asgIgnore), "LaunchTemplateId")...)).Assert(t.Name()+"_"+name, value)
}

// createASGTemplate creates a launch template and deletes it on cleanup. It
// returns its ID.
func createASGTemplate(t *testing.T, name string, data *ec2types.RequestLaunchTemplateData) string {
	t.Helper()

	out := createTestLaunchTemplate(t, newEC2Client(t), &ec2.CreateLaunchTemplateInput{
		LaunchTemplateName: aws.String(name),
		LaunchTemplateData: data,
	})

	return aws.ToString(out.LaunchTemplate.LaunchTemplateId)
}

func asgTemplateData() *ec2types.RequestLaunchTemplateData {
	return &ec2types.RequestLaunchTemplateData{
		ImageId:      aws.String(asgImageID),
		InstanceType: ec2types.InstanceTypeT3Micro,
	}
}

func namedTemplate(name, version string) *types.LaunchTemplateSpecification {
	spec := &types.LaunchTemplateSpecification{LaunchTemplateName: aws.String(name)}
	if version != "" {
		spec.Version = aws.String(version)
	}

	return spec
}

// templateGroup is a request for a group of one instance in one zone.
func templateGroup(name string) *autoscaling.CreateAutoScalingGroupInput {
	return &autoscaling.CreateAutoScalingGroupInput{
		AutoScalingGroupName: aws.String(name),
		LaunchTemplate:       namedTemplate(name, ""),
		MinSize:              aws.Int32(0),
		MaxSize:              aws.Int32(8),
		DesiredCapacity:      aws.Int32(1),
		AvailabilityZones:    []string{asgZoneA},
	}
}

func setASGCapacity(t *testing.T, client *autoscaling.Client, name string, desired int32) {
	t.Helper()

	_, err := client.SetDesiredCapacity(t.Context(), &autoscaling.SetDesiredCapacityInput{
		AutoScalingGroupName: aws.String(name), DesiredCapacity: aws.Int32(desired),
	})
	if err != nil {
		t.Fatalf("failed to set the desired capacity: %v", err)
	}
}

// latestASGActivity returns the newest activity of a group, with the ID of its
// launch template masked.
func latestASGActivity(t *testing.T, client *autoscaling.Client, name, templateID string) []string {
	t.Helper()

	out, err := client.DescribeScalingActivities(t.Context(), &autoscaling.DescribeScalingActivitiesInput{
		AutoScalingGroupName: aws.String(name), MaxRecords: aws.Int32(1),
	})
	if err != nil {
		t.Fatalf("failed to describe activities: %v", err)
	}

	if len(out.Activities) != 1 {
		t.Fatalf("expected one activity, got %d", len(out.Activities))
	}

	activity := out.Activities[0]
	message := aws.ToString(activity.StatusMessage)

	if templateID != "" {
		message = strings.ReplaceAll(message, templateID, "LAUNCH_TEMPLATE_ID")
	}

	return []string{string(activity.StatusCode), message}
}

// instanceOfEachVersion lists the instance type and template version of each
// instance of a group, in the order of the response.
func instanceOfEachVersion(group types.AutoScalingGroup) []string {
	out := make([]string, len(group.Instances))

	for i, instance := range group.Instances {
		version := aws.ToString(instance.LaunchConfigurationName)
		if instance.LaunchTemplate != nil {
			version = aws.ToString(instance.LaunchTemplate.LaunchTemplateName) + ":" + aws.ToString(instance.LaunchTemplate.Version)
		}

		out[i] = aws.ToString(instance.InstanceType) + " " + version
	}

	slices.Sort(out)

	return out
}

func TestAutoScaling_LaunchTemplate_Versions(t *testing.T) {
	client := newAutoScalingClient(t)
	ec2Client := newEC2Client(t)
	ctx := t.Context()
	name := "asg-it-lt-versions"
	must := asgCheck(t)
	userData := base64.StdEncoding.EncodeToString([]byte("#!/bin/sh\necho asg\n"))

	data := asgTemplateData()
	data.UserData = aws.String(userData)
	data.IamInstanceProfile = &ec2types.LaunchTemplateIamInstanceProfileSpecificationRequest{Name: aws.String(name)}
	data.TagSpecifications = []ec2types.LaunchTemplateTagSpecificationRequest{{
		ResourceType: ec2types.ResourceTypeInstance,
		Tags:         tags("Name", "from-template", "Team", "platform"),
	}}
	templateID := createASGTemplate(t, name, data)

	create := templateGroup(name)
	create.Tags = []types.Tag{{Key: aws.String("Name"), Value: aws.String("web"), PropagateAtLaunch: aws.Bool(true)}}
	createASG(t, client, create)

	group := describeASG(t, client, name)
	assertASGTemplate(t, "default", group)

	id := asgInstanceIDs(group)[0]
	launched := ec2InstancesByID(t, []string{id})[id]

	golden.New(t).Assert(t.Name()+"_instanceTags", []string{
		ec2TagValue(launched, "Name"), ec2TagValue(launched, "Team"), ec2TagValue(launched, asgGroupNameTag),
		ec2TagValue(launched, "aws:ec2launchtemplate:version"),
	})

	if got := ec2TagValue(launched, "aws:ec2launchtemplate:id"); got != templateID {
		t.Errorf("template tag = %q, want %q", got, templateID)
	}

	attribute, err := ec2Client.DescribeInstanceAttribute(ctx, &ec2.DescribeInstanceAttributeInput{
		InstanceId: aws.String(id), Attribute: ec2types.InstanceAttributeNameUserData,
	})
	if err != nil {
		t.Fatal(err)
	}

	if got := aws.ToString(attribute.UserData.Value); got != userData {
		t.Errorf("user data = %q, want that of the template", got)
	}

	if launched.IamInstanceProfile == nil {
		t.Error("the instance has no instance profile")
	}

	createTestLaunchTemplateVersion(t, ec2Client, &ec2.CreateLaunchTemplateVersionInput{
		LaunchTemplateId:   aws.String(templateID),
		SourceVersion:      aws.String("1"),
		LaunchTemplateData: &ec2types.RequestLaunchTemplateData{InstanceType: ec2types.InstanceTypeT3Small},
	})

	// A new version is not the default one.
	setASGCapacity(t, client, name, 2)
	golden.New(t).Assert(t.Name()+"_stillDefault", instanceOfEachVersion(describeASG(t, client, name)))

	must(client.UpdateAutoScalingGroup(ctx, &autoscaling.UpdateAutoScalingGroupInput{
		AutoScalingGroupName: aws.String(name), LaunchTemplate: namedTemplate(name, "$Latest"),
	}))
	setASGCapacity(t, client, name, 3)
	assertASGTemplate(t, "latest", describeASG(t, client, name))

	// The version is resolved at each launch.
	createTestLaunchTemplateVersion(t, ec2Client, &ec2.CreateLaunchTemplateVersionInput{
		LaunchTemplateId:   aws.String(templateID),
		SourceVersion:      aws.String("2"),
		LaunchTemplateData: &ec2types.RequestLaunchTemplateData{InstanceType: ec2types.InstanceTypeT3Medium},
	})
	setASGCapacity(t, client, name, 4)
	golden.New(t).Assert(t.Name()+"_nextLatest", instanceOfEachVersion(describeASG(t, client, name)))

	instances, err := client.DescribeAutoScalingInstances(ctx, &autoscaling.DescribeAutoScalingInstancesInput{InstanceIds: []string{id}})
	if err != nil {
		t.Fatal(err)
	}

	assertASGTemplate(t, "instances", instances)

	_, err = ec2Client.DeleteLaunchTemplate(ctx, &ec2.DeleteLaunchTemplateInput{LaunchTemplateId: aws.String(templateID)})
	if err != nil {
		t.Fatal(err)
	}

	// The instances stay, and each launch that fails is one activity.
	setASGCapacity(t, client, name, 5)
	golden.New(t).Assert(t.Name()+"_deletedActivity", latestASGActivity(t, client, name, templateID))
	golden.New(t).Assert(t.Name()+"_deleted", instanceOfEachVersion(describeASG(t, client, name)))

	// Changes that name no template still apply.
	must(client.UpdateAutoScalingGroup(ctx, &autoscaling.UpdateAutoScalingGroupInput{
		AutoScalingGroupName: aws.String(name), DesiredCapacity: aws.Int32(2),
	}))
	golden.New(t).Assert(t.Name()+"_scaledIn", instanceOfEachVersion(describeASG(t, client, name)))
}

func TestAutoScaling_LaunchTemplate_SwitchSource(t *testing.T) {
	client := newAutoScalingClient(t)
	ctx := t.Context()
	name := "asg-it-lt-switch"
	must := asgCheck(t)

	data := asgTemplateData()
	data.InstanceType = ec2types.InstanceTypeT3Small
	createASGTemplate(t, name, data)
	createASGLaunchConfiguration(t, client, name)

	create := templateGroup(name)
	create.LaunchTemplate, create.LaunchConfigurationName = nil, aws.String(name)
	createASG(t, client, create)

	must(client.UpdateAutoScalingGroup(ctx, &autoscaling.UpdateAutoScalingGroupInput{
		AutoScalingGroupName: aws.String(name), LaunchTemplate: namedTemplate(name, "1"),
	}))
	setASGCapacity(t, client, name, 2)
	assertASGTemplate(t, "toTemplate", describeASG(t, client, name))

	// The instance of the launch configuration leaves first.
	setASGCapacity(t, client, name, 1)
	golden.New(t).Assert(t.Name()+"_scaledIn", instanceOfEachVersion(describeASG(t, client, name)))

	must(client.UpdateAutoScalingGroup(ctx, &autoscaling.UpdateAutoScalingGroupInput{
		AutoScalingGroupName: aws.String(name), LaunchConfigurationName: aws.String(name),
	}))
	setASGCapacity(t, client, name, 2)
	assertASGTemplate(t, "toConfiguration", describeASG(t, client, name))
}

func TestAutoScaling_LaunchTemplate_GroupTakesPrecedence(t *testing.T) {
	client := newAutoScalingClient(t)
	ec2Client := newEC2Client(t)
	name := "asg-it-lt-precedence"
	parameter := "/asg-it/lt-precedence/ami"
	templateSubnet := createTestSubnet(t, ec2Client, "10.81.0.0/16", "10.81.1.0/24")
	groupSubnet := createTestSubnet(t, ec2Client, "10.82.0.0/16", "10.82.1.0/24")

	ssmClient := newSSMClient(t)

	_, err := ssmClient.PutParameter(t.Context(), &ssm.PutParameterInput{
		Name: aws.String(parameter), Value: aws.String("ami-0a1b2c3d4e5f60001"), Type: ssmtypes.ParameterTypeString,
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = ssmClient.DeleteParameter(context.Background(), &ssm.DeleteParameterInput{Name: aws.String(parameter)})
	})

	data := asgTemplateData()
	data.ImageId = aws.String("resolve:ssm:" + parameter)
	data.InstanceMarketOptions = &ec2types.LaunchTemplateInstanceMarketOptionsRequest{MarketType: ec2types.MarketTypeSpot}
	data.NetworkInterfaces = []ec2types.LaunchTemplateInstanceNetworkInterfaceSpecificationRequest{{
		DeviceIndex: aws.Int32(0), SubnetId: aws.String(templateSubnet),
	}}
	createASGTemplate(t, name, data)

	create := templateGroup(name)
	create.AvailabilityZones, create.VPCZoneIdentifier = nil, aws.String(groupSubnet)
	createASG(t, client, create)

	ids := asgInstanceIDs(describeASG(t, client, name))
	if len(ids) != 1 {
		t.Fatalf("instances = %v, want one", ids)
	}

	launched := ec2InstancesByID(t, ids)[ids[0]]
	if got := aws.ToString(launched.SubnetId); got != groupSubnet {
		t.Errorf("subnet = %q, want that of the group %q", got, groupSubnet)
	}

	golden.New(t).Assert(t.Name(), []string{aws.ToString(launched.ImageId), string(launched.InstanceLifecycle)})
}

// A template that names security groups by name cannot launch into the subnet
// of a group, which only shows when the launch fails.
func TestAutoScaling_LaunchTemplate_SecurityGroupNames(t *testing.T) {
	client := newAutoScalingClient(t)
	name := "asg-it-lt-groupname"
	subnet := createTestSubnet(t, newEC2Client(t), "10.83.0.0/16", "10.83.1.0/24")

	data := asgTemplateData()
	data.SecurityGroups = []string{"default"}
	createASGTemplate(t, name, data)

	create := templateGroup(name)
	create.AvailabilityZones, create.VPCZoneIdentifier = nil, aws.String(subnet)
	createASG(t, client, create)

	golden.New(t).Assert(t.Name()+"_activity", latestASGActivity(t, client, name, ""))
	golden.New(t).Assert(t.Name()+"_instances", instanceOfEachVersion(describeASG(t, client, name)))
}

func TestAutoScaling_LaunchTemplate_Errors(t *testing.T) {
	client := newAutoScalingClient(t)
	ctx := t.Context()
	name := "asg-it-lt-errors"

	createASGTemplate(t, name, asgTemplateData())
	createASGTemplate(t, name+"-noimage", &ec2types.RequestLaunchTemplateData{InstanceType: ec2types.InstanceTypeT3Micro})
	createASGTemplate(t, name+"-notype", &ec2types.RequestLaunchTemplateData{ImageId: aws.String(asgImageID)})

	host := asgTemplateData()
	host.Placement = &ec2types.LaunchTemplatePlacementRequest{HostId: aws.String("h-0123456789abcdef0"), Tenancy: ec2types.TenancyHost}
	createASGTemplate(t, name+"-host", host)

	createWith := func(spec *types.LaunchTemplateSpecification, mutate func(*autoscaling.CreateAutoScalingGroupInput)) error {
		input := templateGroup(name + "-refused")
		input.LaunchTemplate = spec

		if mutate != nil {
			mutate(input)
		}

		_, err := client.CreateAutoScalingGroup(ctx, input)

		return err
	}

	outcomes := []asgErrorOutcome{
		asgErrorOf(t, "neitherIDNorName", createWith(&types.LaunchTemplateSpecification{Version: aws.String("1")}, nil)),
		asgErrorOf(t, "idAndName", createWith(&types.LaunchTemplateSpecification{
			LaunchTemplateId: aws.String("lt-0123456789abcdef0"), LaunchTemplateName: aws.String(name),
		}, nil)),
		asgErrorOf(t, "unknownName", createWith(namedTemplate(name+"-missing", ""), nil)),
		asgErrorOf(t, "noImage", createWith(namedTemplate(name+"-noimage", ""), nil)),
		asgErrorOf(t, "noInstanceType", createWith(namedTemplate(name+"-notype", ""), nil)),
		asgErrorOf(t, "dedicatedHost", createWith(namedTemplate(name+"-host", ""), nil)),
		asgErrorOf(t, "andConfiguration", createWith(namedTemplate(name, ""), func(in *autoscaling.CreateAutoScalingGroupInput) {
			in.LaunchConfigurationName = aws.String(name)
		})),
		asgErrorOf(t, "andInstance", createWith(namedTemplate(name, ""), func(in *autoscaling.CreateAutoScalingGroupInput) {
			in.InstanceId = aws.String("i-0123456789abcdef0")
		})),
		asgErrorOf(t, "nothingToLaunch", createWith(nil, nil)),
	}

	golden.New(t).Assert(t.Name(), outcomes)

	// The message about a version names the ID of the template.
	err := createWith(namedTemplate(name, "9"), nil)
	out, describeErr := newEC2Client(t).DescribeLaunchTemplates(ctx, &ec2.DescribeLaunchTemplatesInput{LaunchTemplateNames: []string{name}})
	if describeErr != nil {
		t.Fatal(describeErr)
	}

	id := aws.ToString(out.LaunchTemplates[0].LaunchTemplateId)
	golden.New(t).Assert(t.Name()+"_unknownVersion", asgErrorOf(t, "unknownVersion", normalizeToken(err, id)))
}

// mixedPolicy is a policy of the template with two instance types, one
// On-Demand base instance and half of the rest On-Demand.
func mixedPolicy(name string) *types.MixedInstancesPolicy {
	return &types.MixedInstancesPolicy{
		LaunchTemplate: &types.LaunchTemplate{
			LaunchTemplateSpecification: namedTemplate(name, "$Latest"),
			Overrides: []types.LaunchTemplateOverrides{
				{InstanceType: aws.String("t3.small")},
				{InstanceType: aws.String("t3.medium")},
			},
		},
		InstancesDistribution: &types.InstancesDistribution{
			OnDemandBaseCapacity:                aws.Int32(1),
			OnDemandPercentageAboveBaseCapacity: aws.Int32(50),
			SpotAllocationStrategy:              aws.String("capacity-optimized"),
		},
	}
}

// purchaseOptions lists the instance type and purchase option of each instance
// of a group.
func purchaseOptions(t *testing.T, client *autoscaling.Client, name string) []string {
	t.Helper()

	ids := asgInstanceIDs(describeASG(t, client, name))
	instances := ec2InstancesByID(t, ids)
	out := make([]string, len(ids))

	for i, id := range ids {
		option := "on-demand"
		if instances[id].InstanceLifecycle == ec2types.InstanceLifecycleTypeSpot {
			option = "spot"
		}

		out[i] = string(instances[id].InstanceType) + " " + option
	}

	slices.Sort(out)

	return out
}

func TestAutoScaling_MixedInstancesPolicy(t *testing.T) {
	client := newAutoScalingClient(t)
	ctx := t.Context()
	name := "asg-it-mixed"
	must := asgCheck(t)

	createASGTemplate(t, name, asgTemplateData())

	create := templateGroup(name)
	create.LaunchTemplate, create.MixedInstancesPolicy = nil, mixedPolicy(name)
	create.DesiredCapacity = aws.Int32(4)
	createASG(t, client, create)

	assertASGTemplate(t, "created", describeASG(t, client, name))
	golden.New(t).Assert(t.Name()+"_createdInstances", purchaseOptions(t, client, name))

	// A change of the distribution replaces instances.
	must(client.UpdateAutoScalingGroup(ctx, &autoscaling.UpdateAutoScalingGroupInput{
		AutoScalingGroupName: aws.String(name),
		MixedInstancesPolicy: &types.MixedInstancesPolicy{
			InstancesDistribution: &types.InstancesDistribution{OnDemandPercentageAboveBaseCapacity: aws.Int32(0)},
		},
	}))
	assertASGTemplate(t, "redistributed", describeASG(t, client, name))
	golden.New(t).Assert(t.Name()+"_redistributedInstances", purchaseOptions(t, client, name))

	// Scaling in keeps the On-Demand base.
	setASGCapacity(t, client, name, 1)
	golden.New(t).Assert(t.Name()+"_scaledIn", purchaseOptions(t, client, name))

	// An update replaces the overrides it gives, and an empty price removes the
	// one set before.
	must(client.UpdateAutoScalingGroup(ctx, &autoscaling.UpdateAutoScalingGroupInput{
		AutoScalingGroupName: aws.String(name),
		MixedInstancesPolicy: &types.MixedInstancesPolicy{
			InstancesDistribution: &types.InstancesDistribution{SpotMaxPrice: aws.String("0.05")},
		},
	}))
	must(client.UpdateAutoScalingGroup(ctx, &autoscaling.UpdateAutoScalingGroupInput{
		AutoScalingGroupName: aws.String(name),
		MixedInstancesPolicy: &types.MixedInstancesPolicy{
			LaunchTemplate:        &types.LaunchTemplate{Overrides: []types.LaunchTemplateOverrides{{InstanceType: aws.String("t3.large")}}},
			InstancesDistribution: &types.InstancesDistribution{SpotMaxPrice: aws.String("")},
		},
	}))
	assertASGTemplate(t, "replaced", describeASG(t, client, name))
}

// mixedSwitch is what a group reports around its switch from a launch
// configuration to a mixed instances policy.
type mixedSwitch struct {
	Before        []string
	After         []string
	AfterSources  []string
	StoredWeights []string
}

// The instances of a launch configuration with a Spot price count as Spot ones
// for the distribution of the policy that replaces it.
func TestAutoScaling_MixedInstancesPolicy_FromSpotConfiguration(t *testing.T) {
	client := newAutoScalingClient(t)
	ctx := t.Context()
	name := "asg-it-mixed-switch"
	must := asgCheck(t)

	createASGTemplate(t, name, asgTemplateData())
	must(client.CreateLaunchConfiguration(ctx, &autoscaling.CreateLaunchConfigurationInput{
		LaunchConfigurationName: aws.String(name), ImageId: aws.String(asgImageID),
		InstanceType: aws.String(asgInstanceType), SpotPrice: aws.String("0.05"),
	}))
	t.Cleanup(func() {
		_, _ = client.DeleteLaunchConfiguration(context.Background(), &autoscaling.DeleteLaunchConfigurationInput{
			LaunchConfigurationName: aws.String(name),
		})
	})

	create := templateGroup(name)
	create.LaunchTemplate, create.LaunchConfigurationName = nil, aws.String(name)
	create.DesiredCapacity = aws.Int32(2)
	createASG(t, client, create)

	record := mixedSwitch{Before: purchaseOptions(t, client, name)}

	// A weight of one for every type counts instances.
	policy := mixedPolicy(name)
	for i := range policy.LaunchTemplate.Overrides {
		policy.LaunchTemplate.Overrides[i].WeightedCapacity = aws.String("1")
	}

	policy.InstancesDistribution.OnDemandPercentageAboveBaseCapacity = aws.Int32(0)

	must(client.UpdateAutoScalingGroup(ctx, &autoscaling.UpdateAutoScalingGroupInput{
		AutoScalingGroupName: aws.String(name), MixedInstancesPolicy: policy,
	}))

	group := describeASG(t, client, name)
	record.After = purchaseOptions(t, client, name)
	record.AfterSources = instanceOfEachVersion(group)

	for _, override := range group.MixedInstancesPolicy.LaunchTemplate.Overrides {
		record.StoredWeights = append(record.StoredWeights, aws.ToString(override.WeightedCapacity))
	}

	golden.New(t).Assert(t.Name(), record)
}

func TestAutoScaling_MixedInstancesPolicy_Errors(t *testing.T) {
	client := newAutoScalingClient(t)
	ctx := t.Context()
	name := "asg-it-mixed-errors"

	createASGTemplate(t, name, asgTemplateData())

	spot := asgTemplateData()
	spot.InstanceMarketOptions = &ec2types.LaunchTemplateInstanceMarketOptionsRequest{MarketType: ec2types.MarketTypeSpot}
	createASGTemplate(t, name+"-spot", spot)

	createWith := func(mutate func(*types.MixedInstancesPolicy)) error {
		input := templateGroup(name + "-refused")
		input.LaunchTemplate, input.MixedInstancesPolicy = nil, mixedPolicy(name)
		mutate(input.MixedInstancesPolicy)

		_, err := client.CreateAutoScalingGroup(ctx, input)

		return err
	}

	create := templateGroup(name)
	create.LaunchTemplate, create.MixedInstancesPolicy = nil, mixedPolicy(name)
	createASG(t, client, create)

	_, warmPool := client.PutWarmPool(ctx, &autoscaling.PutWarmPoolInput{AutoScalingGroupName: aws.String(name)})

	weighted := templateGroup(name + "-weighted")
	weighted.LaunchTemplate, weighted.MixedInstancesPolicy = nil, mixedPolicy(name)
	weighted.MixedInstancesPolicy.InstancesDistribution = nil
	weighted.MixedInstancesPolicy.LaunchTemplate.Overrides = []types.LaunchTemplateOverrides{
		{InstanceType: aws.String("t3.small"), WeightedCapacity: aws.String("1")},
	}
	createASG(t, client, weighted)

	_, weightedWarmPool := client.PutWarmPool(ctx, &autoscaling.PutWarmPoolInput{AutoScalingGroupName: weighted.AutoScalingGroupName})

	golden.New(t).Assert(t.Name(), []asgErrorOutcome{
		asgErrorOf(t, "spotTemplate", createWith(func(p *types.MixedInstancesPolicy) {
			p.LaunchTemplate.LaunchTemplateSpecification = namedTemplate(name+"-spot", "")
		})),
		asgErrorOf(t, "noLaunchTemplate", createWith(func(p *types.MixedInstancesPolicy) {
			p.LaunchTemplate = nil
		})),
		asgErrorOf(t, "weightedCapacity", createWith(func(p *types.MixedInstancesPolicy) {
			p.LaunchTemplate.Overrides[0].WeightedCapacity = aws.String("2")
		})),
		asgErrorOf(t, "instanceRequirements", createWith(func(p *types.MixedInstancesPolicy) {
			p.LaunchTemplate.Overrides = []types.LaunchTemplateOverrides{{InstanceRequirements: &types.InstanceRequirements{
				VCpuCount: &types.VCpuCountRequest{Min: aws.Int32(1)}, MemoryMiB: &types.MemoryMiBRequest{Min: aws.Int32(1024)},
			}}}
		})),
		asgErrorOf(t, "lowestPriceOnDemand", createWith(func(p *types.MixedInstancesPolicy) {
			p.InstancesDistribution.OnDemandAllocationStrategy = aws.String("lowest-price")
		})),
		asgErrorOf(t, "unknownSpotStrategy", createWith(func(p *types.MixedInstancesPolicy) {
			p.InstancesDistribution.SpotAllocationStrategy = aws.String("cheapest")
		})),
		asgErrorOf(t, "percentageAbove100", createWith(func(p *types.MixedInstancesPolicy) {
			p.InstancesDistribution.OnDemandPercentageAboveBaseCapacity = aws.Int32(101)
		})),
		asgErrorOf(t, "poolsWithoutLowestPrice", createWith(func(p *types.MixedInstancesPolicy) {
			p.InstancesDistribution.SpotInstancePools = aws.Int32(3)
		})),
		asgErrorOf(t, "warmPool", warmPool),
		asgErrorOf(t, "weightedWarmPool", weightedWarmPool),
	})
}
