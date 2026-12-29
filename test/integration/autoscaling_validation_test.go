//go:build integration

package integration

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	awshttp "github.com/aws/aws-sdk-go-v2/aws/transport/http"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/autoscaling"
	"github.com/aws/aws-sdk-go-v2/service/autoscaling/types"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/aws/aws-sdk-go-v2/service/sns"
)

// Requests AWS refuses are refused, so that a mistake shows before it reaches
// AWS.
func TestAutoScaling_RejectedRequests(t *testing.T) {
	client := newAutoScalingClient(t)
	ctx := t.Context()
	name := newTestASG(t, client, "asg-it-rejected", 0, 1, 0)
	subnet := createTestSubnet(t, newEC2Client(t), "10.85.0.0/16", "10.85.1.0/24")

	group := func(change func(*autoscaling.CreateAutoScalingGroupInput)) error {
		input := &autoscaling.CreateAutoScalingGroupInput{
			AutoScalingGroupName: aws.String(name + "-new"), LaunchConfigurationName: aws.String(name),
			MinSize: aws.Int32(0), MaxSize: aws.Int32(1), AvailabilityZones: []string{asgZoneA},
		}
		change(input)

		_, err := client.CreateAutoScalingGroup(ctx, input)

		return err
	}
	configuration := func(userData string) error {
		_, err := client.CreateLaunchConfiguration(ctx, &autoscaling.CreateLaunchConfigurationInput{
			LaunchConfigurationName: aws.String(name + "-data"), ImageId: aws.String(asgImageID),
			InstanceType: aws.String(asgInstanceType), UserData: aws.String(userData),
		})

		return err
	}
	hook := func(change func(*autoscaling.PutLifecycleHookInput)) error {
		input := &autoscaling.PutLifecycleHookInput{
			AutoScalingGroupName: aws.String(name), LifecycleHookName: aws.String("hook"),
			LifecycleTransition: aws.String("autoscaling:EC2_INSTANCE_LAUNCHING"),
		}
		change(input)

		_, err := client.PutLifecycleHook(ctx, input)

		return err
	}
	scheduled := func(change func(*autoscaling.PutScheduledUpdateGroupActionInput)) error {
		input := &autoscaling.PutScheduledUpdateGroupActionInput{
			AutoScalingGroupName: aws.String(name), ScheduledActionName: aws.String("action"),
			Recurrence: aws.String("0 9 * * *"),
		}
		change(input)

		_, err := client.PutScheduledUpdateGroupAction(ctx, input)

		return err
	}
	tags := func(keys ...string) error {
		input := &autoscaling.CreateOrUpdateTagsInput{}
		for _, key := range keys {
			input.Tags = append(input.Tags, types.Tag{
				ResourceId: aws.String(name), ResourceType: aws.String("auto-scaling-group"), Key: aws.String(key),
			})
		}

		_, err := client.CreateOrUpdateTags(ctx, input)

		return err
	}

	tooManyTags := []string{}
	for i := range 51 {
		tooManyTags = append(tooManyTags, fmt.Sprint("key", i))
	}

	_, emptyName := client.SetDesiredCapacity(ctx, &autoscaling.SetDesiredCapacityInput{
		AutoScalingGroupName: aws.String(""), DesiredCapacity: aws.Int32(0),
	})
	_, stepAdjusted := client.PutScalingPolicy(ctx, &autoscaling.PutScalingPolicyInput{
		AutoScalingGroupName: aws.String(name), PolicyName: aws.String("step"), PolicyType: aws.String("StepScaling"),
		AdjustmentType: aws.String("ChangeInCapacity"), ScalingAdjustment: aws.Int32(1),
		StepAdjustments: []types.StepAdjustment{{MetricIntervalLowerBound: aws.Float64(0), ScalingAdjustment: aws.Int32(1)}},
	})
	_, stepCooldown := client.PutScalingPolicy(ctx, &autoscaling.PutScalingPolicyInput{
		AutoScalingGroupName: aws.String(name), PolicyName: aws.String("step"), PolicyType: aws.String("StepScaling"),
		AdjustmentType: aws.String("ChangeInCapacity"), Cooldown: aws.Int32(60),
		StepAdjustments: []types.StepAdjustment{{MetricIntervalLowerBound: aws.Float64(0), ScalingAdjustment: aws.Int32(1)}},
	})
	topic, err := newSNSClient(t).CreateTopic(ctx, &sns.CreateTopicInput{Name: aws.String(name)})
	if err != nil {
		t.Fatalf("failed to create the topic: %v", err)
	}

	_, notificationType := client.PutNotificationConfiguration(ctx, &autoscaling.PutNotificationConfigurationInput{
		AutoScalingGroupName: aws.String(name), TopicARN: topic.TopicArn,
		NotificationTypes: []string{"autoscaling:EC2_INSTANCE_NAP"},
	})

	outsideZones := asgErrorOf(t, "subnetOutsideZones", group(func(in *autoscaling.CreateAutoScalingGroupInput) {
		in.AvailabilityZones, in.VPCZoneIdentifier = []string{asgZoneB}, aws.String(subnet)
	}))
	outsideZones.Message = strings.ReplaceAll(outsideZones.Message, subnet, "subnet-*")

	_, missingTopic := client.PutNotificationConfiguration(ctx, &autoscaling.PutNotificationConfigurationInput{
		AutoScalingGroupName: aws.String(name), TopicARN: aws.String(aws.ToString(topic.TopicArn) + "-missing"),
		NotificationTypes: []string{"autoscaling:EC2_INSTANCE_LAUNCH"},
	})

	assertASG(t, "errors", []asgErrorOutcome{
		asgErrorOf(t, "emptyName", emptyName),
		asgErrorOf(t, "colonInName", group(func(in *autoscaling.CreateAutoScalingGroupInput) {
			in.AutoScalingGroupName = aws.String(name + ":new")
		})),
		asgErrorOf(t, "unknownZone", group(func(in *autoscaling.CreateAutoScalingGroupInput) {
			in.AvailabilityZones = []string{"us-east-1z"}
		})),
		outsideZones,
		asgErrorOf(t, "unknownTargetGroup", group(func(in *autoscaling.CreateAutoScalingGroupInput) {
			in.TargetGroupARNs = []string{"arn:aws:elasticloadbalancing:us-east-1:000000000000:targetgroup/asg-it-none/0"}
		})),
		asgErrorOf(t, "unknownTerminationPolicy", group(func(in *autoscaling.CreateAutoScalingGroupInput) {
			in.TerminationPolicies = []string{"Largest"}
		})),
		asgErrorOf(t, "shortLifetime", group(func(in *autoscaling.CreateAutoScalingGroupInput) {
			in.MaxInstanceLifetime = aws.Int32(3600)
		})),
		asgErrorOf(t, "unknownDeletionProtection", group(func(in *autoscaling.CreateAutoScalingGroupInput) {
			in.DeletionProtection = "always"
		})),
		asgErrorOf(t, "capacityInVCPUs", group(func(in *autoscaling.CreateAutoScalingGroupInput) {
			in.DesiredCapacityType = aws.String("vcpu")
		})),
		asgErrorOf(t, "instanceLifecyclePolicy", group(func(in *autoscaling.CreateAutoScalingGroupInput) {
			in.InstanceLifecyclePolicy = &types.InstanceLifecyclePolicy{
				RetentionTriggers: &types.RetentionTriggers{TerminateHookAbandon: types.RetentionActionRetain},
			}
		})),
		asgErrorOf(t, "hookTargetMissing", group(func(in *autoscaling.CreateAutoScalingGroupInput) {
			in.LifecycleHookSpecificationList = []types.LifecycleHookSpecification{{
				LifecycleHookName: aws.String("hook"), LifecycleTransition: aws.String("autoscaling:EC2_INSTANCE_LAUNCHING"),
				NotificationTargetARN: aws.String("arn:aws:sqs:us-east-1:000000000000:asg-it-missing"),
			}}
		})),
		asgErrorOf(t, "userDataNotBase64", configuration("#!/bin/sh")),
		asgErrorOf(t, "userDataTooLarge", configuration(strings.Repeat("YWFh", 6000))),
		asgErrorOf(t, "hookName", hook(func(in *autoscaling.PutLifecycleHookInput) { in.LifecycleHookName = aws.String("a hook") })),
		asgErrorOf(t, "heartbeatTooShort", hook(func(in *autoscaling.PutLifecycleHookInput) { in.HeartbeatTimeout = aws.Int32(1) })),
		asgErrorOf(t, "hookTargetOfAnotherService", hook(func(in *autoscaling.PutLifecycleHookInput) {
			in.NotificationTargetARN = aws.String("arn:aws:lambda:us-east-1:000000000000:function:asg-it")
		})),
		asgErrorOf(t, "endBeforeStart", scheduled(func(in *autoscaling.PutScheduledUpdateGroupActionInput) {
			start := time.Date(2099, time.January, 2, 0, 0, 0, 0, time.UTC)
			in.MinSize, in.StartTime, in.EndTime = aws.Int32(0), &start, aws.Time(start.Add(-time.Hour))
		})),
		asgErrorOf(t, "minAboveMax", scheduled(func(in *autoscaling.PutScheduledUpdateGroupActionInput) {
			in.MinSize, in.MaxSize = aws.Int32(2), aws.Int32(1)
		})),
		asgErrorOf(t, "tagKeyTooLong", tags(strings.Repeat("k", 129))),
		asgErrorOf(t, "tooManyTags", tags(tooManyTags...)),
		asgErrorOf(t, "adjustmentOfStepPolicy", stepAdjusted),
		asgErrorOf(t, "cooldownOfStepPolicy", stepCooldown),
		asgErrorOf(t, "notificationType", notificationType),
		asgErrorOf(t, "missingTopic", missingTopic),
	})

	var response *awshttp.ResponseError
	if !errors.As(emptyName, &response) || response.HTTPStatusCode() != http.StatusBadRequest {
		t.Errorf("status of a refused request = %v, want 400", emptyName)
	}
}

// Instances of a warm pool take no scale-in protection and are not terminated
// one by one, and nothing is attached while Launch is suspended.
func TestAutoScaling_RejectedInstanceRequests(t *testing.T) {
	client := newAutoScalingClient(t)
	ctx := t.Context()
	must := asgCheck(t)
	name := newTestASG(t, client, "asg-it-rejected-instances", 0, 2, 0)

	must(client.PutWarmPool(ctx, &autoscaling.PutWarmPoolInput{AutoScalingGroupName: aws.String(name), MinSize: aws.Int32(1)}))

	pool := must(client.DescribeWarmPool(ctx, &autoscaling.DescribeWarmPoolInput{
		AutoScalingGroupName: aws.String(name),
	})).(*autoscaling.DescribeWarmPoolOutput)
	warm := aws.ToString(pool.Instances[0].InstanceId)

	_, protect := client.SetInstanceProtection(ctx, &autoscaling.SetInstanceProtectionInput{
		AutoScalingGroupName: aws.String(name), InstanceIds: []string{warm}, ProtectedFromScaleIn: aws.Bool(true),
	})
	_, terminate := client.TerminateInstanceInAutoScalingGroup(ctx, &autoscaling.TerminateInstanceInAutoScalingGroupInput{
		InstanceId: aws.String(warm), ShouldDecrementDesiredCapacity: aws.Bool(false),
	})

	run := must(newEC2Client(t).RunInstances(ctx, &ec2.RunInstancesInput{
		ImageId: aws.String(asgImageID), InstanceType: ec2types.InstanceTypeT3Micro,
		MinCount: aws.Int32(1), MaxCount: aws.Int32(1),
		Placement: &ec2types.Placement{AvailabilityZone: aws.String(asgZoneA)},
	})).(*ec2.RunInstancesOutput)
	outside := aws.ToString(run.Instances[0].InstanceId)

	t.Cleanup(func() {
		_, _ = newEC2Client(t).TerminateInstances(context.Background(), &ec2.TerminateInstancesInput{InstanceIds: []string{outside}})
	})

	must(client.SuspendProcesses(ctx, &autoscaling.SuspendProcessesInput{
		AutoScalingGroupName: aws.String(name), ScalingProcesses: []string{"Launch"},
	}))

	_, attach := client.AttachInstances(ctx, &autoscaling.AttachInstancesInput{
		AutoScalingGroupName: aws.String(name), InstanceIds: []string{outside},
	})

	assertASG(t, "errors", []asgErrorOutcome{
		asgErrorOf(t, "protectWarm", protect),
		asgErrorOf(t, "terminateWarm", terminate),
		asgErrorOf(t, "attachWhileLaunchSuspended", attach),
	})
}

// The activity time filters take a time with or without a zone, the latter
// being UTC, and one value each.
func TestAutoScaling_ActivityTimeFilters(t *testing.T) {
	client := newAutoScalingClient(t)
	ctx := t.Context()
	name := newTestASG(t, client, "asg-it-activity-filters", 0, 1, 1)

	count := func(filter string, values ...string) (int, error) {
		out, err := client.DescribeScalingActivities(ctx, &autoscaling.DescribeScalingActivitiesInput{
			AutoScalingGroupName: aws.String(name),
			Filters:              []types.Filter{{Name: aws.String(filter), Values: values}},
		})
		if err != nil {
			return 0, err
		}

		return len(out.Activities), nil
	}

	for _, tc := range []struct {
		filter, value string
		want          int
	}{
		{filter: "StartTimeLowerBound", value: "2000-01-18T08:15:00", want: 1},
		{filter: "StartTimeLowerBound", value: "2099-01-18T08:15:00", want: 0},
		{filter: "StartTimeUpperBound", value: "2099-01-18T16:15:00+08:00", want: 1},
		{filter: "StartTimeUpperBound", value: "2000-01-18T08:15:00Z", want: 0},
	} {
		got, err := count(tc.filter, tc.value)
		if err != nil || got != tc.want {
			t.Errorf("%s %s = %d activities, %v; want %d", tc.filter, tc.value, got, err, tc.want)
		}
	}

	_, two := count("StartTimeLowerBound", "2000-01-18T08:15:00Z", "2099-01-18T08:15:00Z")
	_, notATime := count("StartTimeUpperBound", "yesterday")

	assertASG(t, "errors", []asgErrorOutcome{
		asgErrorOf(t, "twoValues", two),
		asgErrorOf(t, "notATime", notATime),
	})
}
