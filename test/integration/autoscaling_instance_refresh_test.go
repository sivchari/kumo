//go:build integration

package integration

import (
	"context"
	"slices"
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

// assertASGRefresh is assertASGTemplate for responses that name an instance
// refresh, whose ID differs between runs.
func assertASGRefresh(t *testing.T, name string, value any) {
	t.Helper()

	ignore := append(slices.Clone(asgIgnore), "LaunchTemplateId", "InstanceRefreshId")
	golden.New(t, golden.WithIgnoreFields(ignore...)).Assert(t.Name()+"_"+name, value)
}

// createRefreshGroup creates a group of two instances of version 1 of a launch
// template, and a version 2 of another instance type to refresh it to.
func createRefreshGroup(t *testing.T, client *autoscaling.Client, name string, maxSize int32) {
	t.Helper()

	createASGTemplate(t, name, asgTemplateData())

	_, err := newEC2Client(t).CreateLaunchTemplateVersion(t.Context(), &ec2.CreateLaunchTemplateVersionInput{
		LaunchTemplateName: aws.String(name),
		LaunchTemplateData: &ec2types.RequestLaunchTemplateData{
			ImageId:      aws.String(asgImageID),
			InstanceType: ec2types.InstanceTypeT3Small,
		},
	})
	if err != nil {
		t.Fatalf("failed to create a launch template version: %v", err)
	}

	input := templateGroup(name)
	input.LaunchTemplate = namedTemplate(name, "1")
	input.MaxSize = aws.Int32(maxSize)
	input.DesiredCapacity = aws.Int32(2)

	createASG(t, client, input)
}

// createParameterImageGroup creates an empty group whose launch template takes
// its image from a Systems Manager parameter.
func createParameterImageGroup(t *testing.T, client *autoscaling.Client, name string) string {
	t.Helper()

	ssmClient := newSSMClient(t)
	parameter := "/" + name + "/ami"

	_, err := ssmClient.PutParameter(t.Context(), &ssm.PutParameterInput{
		Name: aws.String(parameter), Value: aws.String(asgImageID), Type: ssmtypes.ParameterTypeString,
	})
	if err != nil {
		t.Fatalf("failed to put the parameter: %v", err)
	}

	t.Cleanup(func() {
		_, _ = ssmClient.DeleteParameter(context.Background(), &ssm.DeleteParameterInput{Name: aws.String(parameter)})
	})

	data := asgTemplateData()
	data.ImageId = aws.String("resolve:ssm:" + parameter)
	createASGTemplate(t, name, data)

	create := templateGroup(name)
	create.LaunchTemplate = namedTemplate(name, "1")
	create.DesiredCapacity = aws.Int32(0)

	return createASG(t, client, create)
}

// refreshTo asks to replace the instances of a group with those of a launch
// template version, keeping half of them healthy and without a warmup.
func refreshTo(name, version string) *autoscaling.StartInstanceRefreshInput {
	input := &autoscaling.StartInstanceRefreshInput{
		AutoScalingGroupName: aws.String(name),
		Preferences: &types.RefreshPreferences{
			MinHealthyPercentage: aws.Int32(50),
			InstanceWarmup:       aws.Int32(0),
		},
	}

	if version != "" {
		input.DesiredConfiguration = &types.DesiredConfiguration{LaunchTemplate: namedTemplate(name, version)}
	}

	return input
}

func TestAutoScaling_InstanceRefresh_Success(t *testing.T) {
	client := newAutoScalingClient(t)
	ctx := t.Context()
	name := "asg-it-refresh-success"
	must := asgCheck(t)

	createRefreshGroup(t, client, name, 4)

	// Without hooks or a warmup the refresh is over when the call returns.
	first, err := client.StartInstanceRefresh(ctx, refreshTo(name, "2"))
	assertASGRefresh(t, "start", must(first, err))

	described, err := client.DescribeInstanceRefreshes(ctx, &autoscaling.DescribeInstanceRefreshesInput{
		AutoScalingGroupName: aws.String(name),
	})
	assertASGRefresh(t, "describe", must(described, err))

	group := describeASG(t, client, name)
	golden.New(t).Assert(t.Name()+"_instances", instanceOfEachVersion(group))
	golden.New(t).Assert(t.Name()+"_groupVersion", aws.ToString(group.LaunchTemplate.Version))

	second, err := client.StartInstanceRefresh(ctx, refreshTo(name, ""))
	must(second, err)

	page, err := client.DescribeInstanceRefreshes(ctx, &autoscaling.DescribeInstanceRefreshesInput{
		AutoScalingGroupName: aws.String(name), MaxRecords: aws.Int32(1),
	})
	assertASGRefresh(t, "newestPage", must(page, err))

	rest, err := client.DescribeInstanceRefreshes(ctx, &autoscaling.DescribeInstanceRefreshesInput{
		AutoScalingGroupName: aws.String(name), MaxRecords: aws.Int32(1), NextToken: page.NextToken,
	})
	assertASGRefresh(t, "oldestPage", must(rest, err))

	byID, err := client.DescribeInstanceRefreshes(ctx, &autoscaling.DescribeInstanceRefreshesInput{
		AutoScalingGroupName: aws.String(name), InstanceRefreshIds: []string{aws.ToString(first.InstanceRefreshId)},
	})
	must(byID, err)

	ids := []string{
		aws.ToString(page.InstanceRefreshes[0].InstanceRefreshId),
		aws.ToString(rest.InstanceRefreshes[0].InstanceRefreshId),
	}
	if want := []string{aws.ToString(second.InstanceRefreshId), aws.ToString(first.InstanceRefreshId)}; !slices.Equal(ids, want) {
		t.Errorf("refreshes = %v, want the newest first %v", ids, want)
	}

	if len(byID.InstanceRefreshes) != 1 || aws.ToString(byID.InstanceRefreshes[0].InstanceRefreshId) != ids[1] {
		t.Errorf("refreshes by ID = %d, want only %s", len(byID.InstanceRefreshes), ids[1])
	}
}

func TestAutoScaling_InstanceRefresh_SkipMatching(t *testing.T) {
	client := newAutoScalingClient(t)
	ctx := t.Context()
	name := "asg-it-refresh-skip"
	must := asgCheck(t)

	createRefreshGroup(t, client, name, 4)

	input := refreshTo(name, "2")
	input.Preferences.SkipMatching = aws.Bool(true)
	input.Preferences.AutoRollback = aws.Bool(true)

	_, err := client.StartInstanceRefresh(ctx, input)
	if err != nil {
		t.Fatalf("failed to start the refresh: %v", err)
	}

	replaced := asgInstanceIDs(describeASG(t, client, name))

	// Every instance already matches, so none is replaced again.
	_, err = client.StartInstanceRefresh(ctx, input)
	if err != nil {
		t.Fatalf("failed to start the second refresh: %v", err)
	}

	if kept := asgInstanceIDs(describeASG(t, client, name)); !slices.Equal(kept, replaced) {
		t.Errorf("instances = %v, want the matching %v kept", kept, replaced)
	}

	described, err := client.DescribeInstanceRefreshes(ctx, &autoscaling.DescribeInstanceRefreshesInput{
		AutoScalingGroupName: aws.String(name),
	})
	assertASGRefresh(t, "describe", must(described, err))

	// A version of the same type and another image matches no instance.
	must(newEC2Client(t).CreateLaunchTemplateVersion(ctx, &ec2.CreateLaunchTemplateVersionInput{
		LaunchTemplateName: aws.String(name),
		LaunchTemplateData: &ec2types.RequestLaunchTemplateData{
			ImageId: aws.String("ami-0fedcba9876543210"), InstanceType: ec2types.InstanceTypeT3Small,
		},
	}))

	input.DesiredConfiguration.LaunchTemplate = namedTemplate(name, "3")
	must(client.StartInstanceRefresh(ctx, input))

	for _, id := range asgInstanceIDs(describeASG(t, client, name)) {
		if slices.Contains(replaced, id) {
			t.Errorf("instance %s of version 2 was kept for version 3", id)
		}
	}
}

// The preferences a refresh leaves out come from the group.
func TestAutoScaling_InstanceRefresh_Preferences(t *testing.T) {
	client := newAutoScalingClient(t)
	ctx := t.Context()
	name := "asg-it-refresh-preferences"
	must := asgCheck(t)

	createRefreshGroup(t, client, name, 4)

	start := &autoscaling.StartInstanceRefreshInput{AutoScalingGroupName: aws.String(name)}
	latest := &autoscaling.DescribeInstanceRefreshesInput{AutoScalingGroupName: aws.String(name), MaxRecords: aws.Int32(1)}

	must(client.StartInstanceRefresh(ctx, start))
	assertASGRefresh(t, "withoutPolicy", must(client.DescribeInstanceRefreshes(ctx, latest)))

	must(client.UpdateAutoScalingGroup(ctx, &autoscaling.UpdateAutoScalingGroupInput{
		AutoScalingGroupName: aws.String(name), DefaultInstanceWarmup: aws.Int32(600),
		InstanceMaintenancePolicy: &types.InstanceMaintenancePolicy{MinHealthyPercentage: aws.Int32(50), MaxHealthyPercentage: aws.Int32(150)},
	}))
	must(client.StartInstanceRefresh(ctx, start))
	assertASGRefresh(t, "fromGroup", must(client.DescribeInstanceRefreshes(ctx, latest)))
}

func TestAutoScaling_InstanceRefresh_Cancel(t *testing.T) {
	client := newAutoScalingClient(t)
	ctx := t.Context()
	name := "asg-it-refresh-cancel"
	must := asgCheck(t)
	hook := aws.String("hold")

	createRefreshGroup(t, client, name, 2)

	_, err := client.PutLifecycleHook(ctx, &autoscaling.PutLifecycleHookInput{
		AutoScalingGroupName: aws.String(name),
		LifecycleHookName:    hook,
		LifecycleTransition:  aws.String("autoscaling:EC2_INSTANCE_TERMINATING"),
		DefaultResult:        aws.String("CONTINUE"),
	})
	if err != nil {
		t.Fatalf("failed to put the lifecycle hook: %v", err)
	}

	describe := func(step string) {
		t.Helper()

		out, err := client.DescribeInstanceRefreshes(ctx, &autoscaling.DescribeInstanceRefreshesInput{
			AutoScalingGroupName: aws.String(name),
		})
		assertASGRefresh(t, step, must(out, err))
	}

	_, err = client.StartInstanceRefresh(ctx, refreshTo(name, "2"))
	if err != nil {
		t.Fatalf("failed to start the refresh: %v", err)
	}

	describe("inProgress")

	_, secondErr := client.StartInstanceRefresh(ctx, refreshTo(name, "2"))
	_, updateErr := client.UpdateAutoScalingGroup(ctx, &autoscaling.UpdateAutoScalingGroupInput{
		AutoScalingGroupName: aws.String(name), LaunchTemplate: namedTemplate(name, "2"),
	})

	golden.New(t).Assert(t.Name()+"_refused", []asgErrorOutcome{
		asgErrorOf(t, "alreadyInProgress", secondErr),
		asgErrorOf(t, "updateLaunchTemplate", updateErr),
	})

	cancelled, err := client.CancelInstanceRefresh(ctx, &autoscaling.CancelInstanceRefreshInput{
		AutoScalingGroupName: aws.String(name),
	})
	assertASGRefresh(t, "cancel", must(cancelled, err))

	describe("cancelling")

	for _, instance := range describeASG(t, client, name).Instances {
		if instance.LifecycleState != types.LifecycleStateTerminatingWait {
			continue
		}

		_, err := client.CompleteLifecycleAction(ctx, &autoscaling.CompleteLifecycleActionInput{
			AutoScalingGroupName:  aws.String(name),
			LifecycleHookName:     hook,
			InstanceId:            instance.InstanceId,
			LifecycleActionResult: aws.String("CONTINUE"),
		})
		if err != nil {
			t.Fatalf("failed to complete the lifecycle action: %v", err)
		}
	}

	describe("cancelled")

	// A cancelled refresh leaves the group on its version.
	group := describeASG(t, client, name)
	golden.New(t).Assert(t.Name()+"_groupVersion", aws.ToString(group.LaunchTemplate.Version))

	// A cancel that does not wait ends the refresh beside a waiting hook.
	_, err = client.StartInstanceRefresh(ctx, refreshTo(name, "2"))
	if err != nil {
		t.Fatalf("failed to start the refresh: %v", err)
	}

	must(client.CancelInstanceRefresh(ctx, &autoscaling.CancelInstanceRefreshInput{
		AutoScalingGroupName: aws.String(name), WaitForTransitioningInstances: aws.Bool(false),
	}))
	describe("cancelledAtOnce")
}

// A rollback asked for returns the group to the version it was refreshed from.
func TestAutoScaling_InstanceRefresh_Rollback(t *testing.T) {
	client := newAutoScalingClient(t)
	ctx := t.Context()
	name := "asg-it-refresh-rollback"
	must := asgCheck(t)
	rollback := &autoscaling.RollbackInstanceRefreshInput{AutoScalingGroupName: aws.String(name)}
	latest := &autoscaling.DescribeInstanceRefreshesInput{AutoScalingGroupName: aws.String(name), MaxRecords: aws.Int32(1)}
	ignore := append(slices.Clone(asgIgnore), "LaunchTemplateId", "InstanceRefreshId", "RollbackStartTime")
	describe := func(step string) {
		t.Helper()

		out, err := client.DescribeInstanceRefreshes(ctx, latest)
		golden.New(t, golden.WithIgnoreFields(ignore...)).Assert(t.Name()+"_"+step, must(out, err))
	}

	createRefreshGroup(t, client, name, 4)

	_, nothing := client.RollbackInstanceRefresh(ctx, rollback)

	holdASGLaunches(t, client, name)
	must(client.StartInstanceRefresh(ctx, refreshTo(name, "")))

	_, noConfiguration := client.RollbackInstanceRefresh(ctx, rollback)

	// A group on $Latest has no version to go back to.
	latestGroup := templateGroup(name + "-latest")
	latestGroup.LaunchTemplate = namedTemplate(name, "$Latest")
	latestGroup.DesiredCapacity = aws.Int32(1)
	createASG(t, client, latestGroup)
	holdASGLaunches(t, client, name+"-latest")

	toFirst := refreshTo(name+"-latest", "")
	toFirst.DesiredConfiguration = &types.DesiredConfiguration{LaunchTemplate: namedTemplate(name, "1")}
	must(client.StartInstanceRefresh(ctx, toFirst))

	_, movingVersion := client.RollbackInstanceRefresh(ctx, &autoscaling.RollbackInstanceRefreshInput{
		AutoScalingGroupName: latestGroup.AutoScalingGroupName,
	})

	golden.New(t).Assert(t.Name()+"_refused", []asgErrorOutcome{
		asgErrorOf(t, "noRefresh", nothing),
		asgErrorOf(t, "noDesiredConfiguration", noConfiguration),
		asgErrorOf(t, "latestVersion", movingVersion),
	})

	must(client.CancelInstanceRefresh(ctx, &autoscaling.CancelInstanceRefreshInput{
		AutoScalingGroupName: aws.String(name), WaitForTransitioningInstances: aws.Bool(false),
	}))

	// Lifting the hook lets the cancelled launches finish.
	must(client.DeleteLifecycleHook(ctx, &autoscaling.DeleteLifecycleHookInput{
		AutoScalingGroupName: aws.String(name), LifecycleHookName: aws.String("hold"),
	}))
	holdASGLaunches(t, client, name)

	started := must(client.StartInstanceRefresh(ctx, refreshTo(name, "2"))).(*autoscaling.StartInstanceRefreshOutput)
	rolled := must(client.RollbackInstanceRefresh(ctx, rollback)).(*autoscaling.RollbackInstanceRefreshOutput)

	if aws.ToString(rolled.InstanceRefreshId) != aws.ToString(started.InstanceRefreshId) {
		t.Errorf("rolled back %s, want %s", aws.ToString(rolled.InstanceRefreshId), aws.ToString(started.InstanceRefreshId))
	}

	describe("rollingBack")

	_, again := client.RollbackInstanceRefresh(ctx, rollback)
	golden.New(t).Assert(t.Name()+"_again", asgErrorOf(t, "rollingBack", again))

	must(client.DeleteLifecycleHook(ctx, &autoscaling.DeleteLifecycleHookInput{
		AutoScalingGroupName: aws.String(name), LifecycleHookName: aws.String("hold"),
	}))
	describe("rolledBack")

	group := describeASG(t, client, name)
	golden.New(t).Assert(t.Name()+"_instances", instanceOfEachVersion(group))
}

// holdASGLaunches keeps what the group launches pending until the lifecycle
// action of the hook named hold is completed.
func holdASGLaunches(t *testing.T, client *autoscaling.Client, name string) {
	t.Helper()

	_, err := client.PutLifecycleHook(t.Context(), &autoscaling.PutLifecycleHookInput{
		AutoScalingGroupName: aws.String(name),
		LifecycleHookName:    aws.String("hold"),
		LifecycleTransition:  aws.String("autoscaling:EC2_INSTANCE_LAUNCHING"),
		HeartbeatTimeout:     aws.Int32(7200),
	})
	if err != nil {
		t.Fatalf("failed to put the lifecycle hook: %v", err)
	}
}

func asgLifecycleStates(group types.AutoScalingGroup) []string {
	states := make([]string, len(group.Instances))
	for i, instance := range group.Instances {
		states[i] = string(instance.LifecycleState)
	}

	slices.Sort(states)

	return states
}

// A scale in gives up the replacements launched ahead that the healthy maximum
// no longer allows.
func TestAutoScaling_InstanceRefresh_ScaleInWhileLaunchingAhead(t *testing.T) {
	client := newAutoScalingClient(t)
	ctx := t.Context()
	name := "asg-it-refresh-scale-in"

	createRefreshGroup(t, client, name, 8)

	_, err := client.SetDesiredCapacity(ctx, &autoscaling.SetDesiredCapacityInput{
		AutoScalingGroupName: aws.String(name), DesiredCapacity: aws.Int32(4),
	})
	if err != nil {
		t.Fatalf("failed to scale out: %v", err)
	}

	holdASGLaunches(t, client, name)

	input := refreshTo(name, "2")
	input.Preferences.MinHealthyPercentage, input.Preferences.MaxHealthyPercentage = aws.Int32(100), aws.Int32(150)

	_, err = client.StartInstanceRefresh(ctx, input)
	if err != nil {
		t.Fatalf("failed to start the refresh: %v", err)
	}

	golden.New(t).Assert(t.Name()+"_launchedAhead", asgLifecycleStates(describeASG(t, client, name)))

	_, err = client.SetDesiredCapacity(ctx, &autoscaling.SetDesiredCapacityInput{
		AutoScalingGroupName: aws.String(name), DesiredCapacity: aws.Int32(2),
	})
	if err != nil {
		t.Fatalf("failed to scale in: %v", err)
	}

	golden.New(t).Assert(t.Name()+"_scaledIn", asgLifecycleStates(describeASG(t, client, name)))
}

func TestAutoScaling_InstanceRefresh_Errors(t *testing.T) {
	client := newAutoScalingClient(t)
	ctx := t.Context()
	name := "asg-it-refresh-errors"
	missing := aws.String(name + "-missing")

	createRefreshGroup(t, client, name, 2)
	newTestASG(t, client, name+"-lc", 0, 2, 1)

	latest := templateGroup(name + "-latest")
	latest.LaunchTemplate = namedTemplate(name, "$Latest")
	createASG(t, client, latest)

	parameterImage := createParameterImageGroup(t, client, name+"-ssm")

	byDefault := templateGroup(name + "-default")
	byDefault.LaunchTemplate = namedTemplate(name, "$Default")
	createASG(t, client, byDefault)

	bounded := templateGroup(name + "-bounded")
	bounded.LaunchTemplate = namedTemplate(name, "1")
	bounded.InstanceMaintenancePolicy = &types.InstanceMaintenancePolicy{
		MinHealthyPercentage: aws.Int32(100), MaxHealthyPercentage: aws.Int32(200),
	}
	createASG(t, client, bounded)

	start := func(mutate func(*autoscaling.StartInstanceRefreshInput)) error {
		input := refreshTo(name, "")
		mutate(input)

		_, err := client.StartInstanceRefresh(ctx, input)

		return err
	}
	prefer := func(mutate func(*types.RefreshPreferences)) error {
		return start(func(in *autoscaling.StartInstanceRefreshInput) { mutate(in.Preferences) })
	}

	_, cancelErr := client.CancelInstanceRefresh(ctx, &autoscaling.CancelInstanceRefreshInput{AutoScalingGroupName: aws.String(name)})
	_, cancelMissingErr := client.CancelInstanceRefresh(ctx, &autoscaling.CancelInstanceRefreshInput{AutoScalingGroupName: missing})
	_, describeMissingErr := client.DescribeInstanceRefreshes(ctx, &autoscaling.DescribeInstanceRefreshesInput{AutoScalingGroupName: missing})
	_, tokenErr := client.DescribeInstanceRefreshes(ctx, &autoscaling.DescribeInstanceRefreshesInput{
		AutoScalingGroupName: aws.String(name), NextToken: aws.String("not a token"),
	})

	golden.New(t).Assert(t.Name(), []asgErrorOutcome{
		asgErrorOf(t, "startUnknownGroup", start(func(in *autoscaling.StartInstanceRefreshInput) { in.AutoScalingGroupName = missing })),
		asgErrorOf(t, "replaceRootVolume", start(func(in *autoscaling.StartInstanceRefreshInput) {
			in.Strategy = types.RefreshStrategyReplaceRootVolume
		})),
		asgErrorOf(t, "rollbackWithoutDesiredConfiguration", prefer(func(p *types.RefreshPreferences) { p.AutoRollback = aws.Bool(true) })),
		asgErrorOf(t, "rollbackOfLatestVersion", start(func(in *autoscaling.StartInstanceRefreshInput) {
			in.AutoScalingGroupName = latest.AutoScalingGroupName
			in.Preferences.AutoRollback = aws.Bool(true)
			in.DesiredConfiguration = &types.DesiredConfiguration{LaunchTemplate: namedTemplate(name, "2")}
		})),
		asgErrorOf(t, "rollbackOfDefaultVersion", start(func(in *autoscaling.StartInstanceRefreshInput) {
			in.AutoScalingGroupName = byDefault.AutoScalingGroupName
			in.Preferences.AutoRollback = aws.Bool(true)
			in.DesiredConfiguration = &types.DesiredConfiguration{LaunchTemplate: namedTemplate(name, "2")}
		})),
		// The maximum of the group is too far from the minimum of the request.
		asgErrorOf(t, "mergedPercentages", start(func(in *autoscaling.StartInstanceRefreshInput) {
			in.AutoScalingGroupName = bounded.AutoScalingGroupName
			in.Preferences.MinHealthyPercentage = aws.Int32(0)
		})),
		asgErrorOf(t, "rollbackToParameterImage", start(func(in *autoscaling.StartInstanceRefreshInput) {
			in.AutoScalingGroupName = aws.String(parameterImage)
			in.Preferences.AutoRollback = aws.Bool(true)
			in.DesiredConfiguration = &types.DesiredConfiguration{LaunchTemplate: namedTemplate(name, "2")}
		})),
		asgErrorOf(t, "skipMatchingLaunchConfiguration", start(func(in *autoscaling.StartInstanceRefreshInput) {
			in.AutoScalingGroupName = aws.String(name + "-lc")
			in.Preferences.SkipMatching = aws.Bool(true)
		})),
		asgErrorOf(t, "checkpoints", prefer(func(p *types.RefreshPreferences) { p.CheckpointPercentages = []int32{50, 100} })),
		asgErrorOf(t, "bakeTime", prefer(func(p *types.RefreshPreferences) { p.BakeTime = aws.Int32(60) })),
		asgErrorOf(t, "alarms", prefer(func(p *types.RefreshPreferences) {
			p.AlarmSpecification = &types.AlarmSpecification{Alarms: []string{"errors"}}
		})),
		asgErrorOf(t, "negativeWarmup", prefer(func(p *types.RefreshPreferences) { p.InstanceWarmup = aws.Int32(-1) })),
		asgErrorOf(t, "minHealthyOutOfRange", prefer(func(p *types.RefreshPreferences) { p.MinHealthyPercentage = aws.Int32(101) })),
		asgErrorOf(t, "maxHealthyOutOfRange", prefer(func(p *types.RefreshPreferences) { p.MaxHealthyPercentage = aws.Int32(99) })),
		asgErrorOf(t, "maxHealthyWithoutMin", prefer(func(p *types.RefreshPreferences) {
			p.MinHealthyPercentage, p.MaxHealthyPercentage = nil, aws.Int32(110)
		})),
		asgErrorOf(t, "protectedInstances", prefer(func(p *types.RefreshPreferences) { p.ScaleInProtectedInstances = "Delete" })),
		asgErrorOf(t, "standbyInstances", prefer(func(p *types.RefreshPreferences) { p.StandbyInstances = "Delete" })),
		asgErrorOf(t, "unknownTemplate", start(func(in *autoscaling.StartInstanceRefreshInput) {
			in.DesiredConfiguration = &types.DesiredConfiguration{LaunchTemplate: namedTemplate(name+"-missing", "")}
		})),
		asgErrorOf(t, "cancelNothing", cancelErr),
		asgErrorOf(t, "cancelUnknownGroup", cancelMissingErr),
		asgErrorOf(t, "describeUnknownGroup", describeMissingErr),
		asgErrorOf(t, "invalidNextToken", tokenErr),
	})
}
