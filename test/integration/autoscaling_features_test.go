//go:build integration

package integration

import (
	"context"
	"encoding/json"
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/autoscaling"
	"github.com/aws/aws-sdk-go-v2/service/autoscaling/types"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
	elbv2 "github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2"
	elbv2types "github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2/types"
	"github.com/aws/aws-sdk-go-v2/service/sns"
	"github.com/aws/aws-sdk-go-v2/service/sqs"
	sqstypes "github.com/aws/aws-sdk-go-v2/service/sqs/types"
	"github.com/sivchari/golden"
)

// asgScheduleIgnore lists the dynamic fields of scheduled actions, whose times
// the tests fix.
var asgScheduleIgnore = []string{"ScheduledActionARN", "ResultMetadata"}

// asgSettingIgnore lists the dynamic fields of responses naming resources of
// other services.
var asgSettingIgnore = []string{
	"TopicARN", "NotificationTargetARN", "LoadBalancerTargetGroupARN", "Identifier",
	"InstanceId", "ResultMetadata",
}

func assertASGSetting(t *testing.T, name string, value any) {
	t.Helper()

	golden.New(t, golden.WithIgnoreFields(asgSettingIgnore...)).Assert(t.Name()+"_"+name, value)
}

func TestAutoScaling_ScalingPolicies(t *testing.T) {
	client := newAutoScalingClient(t)
	ctx := t.Context()
	must := asgCheck(t)
	name := newTestASG(t, client, "asg-it-policy", 1, 10, 2)

	simple := must(client.PutScalingPolicy(ctx, &autoscaling.PutScalingPolicyInput{
		AutoScalingGroupName: aws.String(name), PolicyName: aws.String("simple"),
		AdjustmentType: aws.String("ChangeInCapacity"), ScalingAdjustment: aws.Int32(1), Cooldown: aws.Int32(600),
	}))
	assertASG(t, "put", simple)

	must(client.PutScalingPolicy(ctx, &autoscaling.PutScalingPolicyInput{
		AutoScalingGroupName: aws.String(name), PolicyName: aws.String("step"), PolicyType: aws.String("StepScaling"),
		AdjustmentType: aws.String("PercentChangeInCapacity"), MinAdjustmentMagnitude: aws.Int32(2),
		StepAdjustments: []types.StepAdjustment{
			{MetricIntervalLowerBound: aws.Float64(0), MetricIntervalUpperBound: aws.Float64(20), ScalingAdjustment: aws.Int32(10)},
			{MetricIntervalLowerBound: aws.Float64(20), ScalingAdjustment: aws.Int32(100)},
		},
	}))
	tracking := &autoscaling.PutScalingPolicyInput{
		AutoScalingGroupName: aws.String(name), PolicyName: aws.String("tracking"), PolicyType: aws.String("TargetTrackingScaling"),
		TargetTrackingConfiguration: &types.TargetTrackingConfiguration{
			PredefinedMetricSpecification: &types.PredefinedMetricSpecification{
				PredefinedMetricType: types.MetricTypeASGAverageCPUUtilization,
			},
			TargetValue: aws.Float64(50),
		},
	}
	must(client.PutScalingPolicy(ctx, tracking))

	described := must(client.DescribePolicies(ctx, &autoscaling.DescribePoliciesInput{AutoScalingGroupName: aws.String(name)})).(*autoscaling.DescribePoliciesOutput)
	assertASG(t, "describe", described)

	execute := &autoscaling.ExecutePolicyInput{AutoScalingGroupName: aws.String(name), PolicyName: aws.String("simple")}
	must(client.ExecutePolicy(ctx, execute))
	assertASG(t, "executedSimple", describeASG(t, client, name))

	execute.HonorCooldown = aws.Bool(true)
	_, cooldown := client.ExecutePolicy(ctx, execute)

	must(client.ExecutePolicy(ctx, &autoscaling.ExecutePolicyInput{
		PolicyName: described.ScalingPolicies[1].PolicyARN, MetricValue: aws.Float64(75), BreachThreshold: aws.Float64(50),
	}))
	assertASG(t, "executedStep", describeASG(t, client, name))

	_, executeTracking := client.ExecutePolicy(ctx, &autoscaling.ExecutePolicyInput{
		AutoScalingGroupName: aws.String(name), PolicyName: aws.String("tracking"),
	})
	_, noMetric := client.ExecutePolicy(ctx, &autoscaling.ExecutePolicyInput{
		AutoScalingGroupName: aws.String(name), PolicyName: aws.String("step"),
	})
	_, noAdjustment := client.PutScalingPolicy(ctx, &autoscaling.PutScalingPolicyInput{
		AutoScalingGroupName: aws.String(name), PolicyName: aws.String("broken"), AdjustmentType: aws.String("ChangeInCapacity"),
	})

	tracking.TargetTrackingConfiguration.TargetValue = aws.Float64(math.NaN())
	_, notANumber := client.PutScalingPolicy(ctx, tracking)
	tracking.TargetTrackingConfiguration.TargetValue = aws.Float64(math.Inf(1))
	_, infinite := client.PutScalingPolicy(ctx, tracking)

	// Putting a policy again keeps its ARN. An older name of
	// MinAdjustmentMagnitude is reported as that, and a step policy takes a
	// cooldown of zero.
	again := must(client.PutScalingPolicy(ctx, &autoscaling.PutScalingPolicyInput{
		AutoScalingGroupName: aws.String(name), PolicyName: aws.String("simple"),
		AdjustmentType: aws.String("ExactCapacity"), ScalingAdjustment: aws.Int32(50), Cooldown: aws.Int32(0),
	})).(*autoscaling.PutScalingPolicyOutput)
	if got, want := aws.ToString(again.PolicyARN), aws.ToString(simple.(*autoscaling.PutScalingPolicyOutput).PolicyARN); got != want {
		t.Errorf("PolicyARN = %s after putting the policy again, want %s", got, want)
	}

	must(client.PutScalingPolicy(ctx, &autoscaling.PutScalingPolicyInput{
		AutoScalingGroupName: aws.String(name), PolicyName: aws.String("minimum"), PolicyType: aws.String("StepScaling"),
		AdjustmentType: aws.String("PercentChangeInCapacity"), MinAdjustmentStep: aws.Int32(3), Cooldown: aws.Int32(0),
		StepAdjustments: []types.StepAdjustment{{MetricIntervalLowerBound: aws.Float64(0), ScalingAdjustment: aws.Int32(-10)}},
	}))
	assertASG(t, "byName", must(client.DescribePolicies(ctx, &autoscaling.DescribePoliciesInput{
		AutoScalingGroupName: aws.String(name), PolicyNames: []string{"minimum"},
	})))

	// An execution is clamped to the bounds of the group, and starts the
	// cooldown of its policy, here none.
	execute.HonorCooldown = nil
	must(client.ExecutePolicy(ctx, execute))
	assertASG(t, "executedExact", describeASG(t, client, name))

	execute.HonorCooldown = aws.Bool(true)
	must(client.ExecutePolicy(ctx, execute))

	// Executing by ARN alone takes effect in EC2 at once.
	must(client.ExecutePolicy(ctx, &autoscaling.ExecutePolicyInput{
		PolicyName: described.ScalingPolicies[1].PolicyARN, MetricValue: aws.Float64(75), BreachThreshold: aws.Float64(50),
	}))
	setASGCapacity(t, client, name, 2)
	must(client.ExecutePolicy(ctx, &autoscaling.ExecutePolicyInput{
		PolicyName: again.PolicyARN,
	}))

	if running := runningASGInstances(t, name); len(running) != 10 {
		t.Errorf("EC2 runs %d instances after executing by ARN, want 10", len(running))
	}

	_, desiredCooldown := client.SetDesiredCapacity(ctx, &autoscaling.SetDesiredCapacityInput{
		AutoScalingGroupName: aws.String(name), DesiredCapacity: aws.Int32(3), HonorCooldown: aws.Bool(true),
	})
	if desiredCooldown != nil {
		t.Errorf("SetDesiredCapacity after a cooldown of zero = %v, want success", desiredCooldown)
	}

	_, desiredCooldown = client.SetDesiredCapacity(ctx, &autoscaling.SetDesiredCapacityInput{
		AutoScalingGroupName: aws.String(name), DesiredCapacity: aws.Int32(4), HonorCooldown: aws.Bool(true),
	})

	must(client.DeletePolicy(ctx, &autoscaling.DeletePolicyInput{AutoScalingGroupName: aws.String(name), PolicyName: aws.String("simple")}))
	_, gone := client.DeletePolicy(ctx, &autoscaling.DeletePolicyInput{AutoScalingGroupName: aws.String(name), PolicyName: aws.String("simple")})
	assertASG(t, "errors", []asgErrorOutcome{
		asgErrorOf(t, "cooldown", normalizeCooldown(cooldown)),
		asgErrorOf(t, "desiredCapacityInCooldown", normalizeCooldown(desiredCooldown)),
		asgErrorOf(t, "executeTargetTracking", executeTracking),
		asgErrorOf(t, "stepWithoutMetric", noMetric),
		asgErrorOf(t, "missingAdjustment", noAdjustment),
		asgErrorOf(t, "deleteUnknown", gone),
		asgErrorOf(t, "targetValueNaN", notANumber),
		asgErrorOf(t, "targetValueInfinite", infinite),
	})
}

func TestAutoScaling_ScheduledActions(t *testing.T) {
	client := newAutoScalingClient(t)
	ctx := t.Context()
	must := asgCheck(t)
	name := newTestASG(t, client, "asg-it-schedule", 0, 2, 0)
	start := time.Date(2099, time.January, 1, 0, 0, 0, 0, time.UTC)
	assert := func(suffix string, value any) {
		t.Helper()
		golden.New(t, golden.WithIgnoreFields(asgScheduleIgnore...)).Assert(t.Name()+"_"+suffix, value)
	}

	must(client.PutScheduledUpdateGroupAction(ctx, &autoscaling.PutScheduledUpdateGroupActionInput{
		AutoScalingGroupName: aws.String(name), ScheduledActionName: aws.String("morning"),
		StartTime: aws.Time(start), EndTime: aws.Time(start.AddDate(0, 1, 0)), Recurrence: aws.String("0 9 * * *"),
		TimeZone: aws.String("Asia/Tokyo"), MinSize: aws.Int32(1), MaxSize: aws.Int32(2), DesiredCapacity: aws.Int32(1),
	}))

	batch := must(client.BatchPutScheduledUpdateGroupAction(ctx, &autoscaling.BatchPutScheduledUpdateGroupActionInput{
		AutoScalingGroupName: aws.String(name),
		ScheduledUpdateGroupActions: []types.ScheduledUpdateGroupActionRequest{
			{ScheduledActionName: aws.String("night"), Recurrence: aws.String("0 21 * * *"), DesiredCapacity: aws.Int32(0)},
			{ScheduledActionName: aws.String("past"), StartTime: aws.Time(time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)), MinSize: aws.Int32(1)},
		},
	}))
	assert("batchPut", batch)

	describe := &autoscaling.DescribeScheduledActionsInput{AutoScalingGroupName: aws.String(name)}
	before := must(client.DescribeScheduledActions(ctx, describe)).(*autoscaling.DescribeScheduledActionsOutput)
	assert("describe", before)

	ranged := must(client.DescribeScheduledActions(ctx, &autoscaling.DescribeScheduledActionsInput{
		AutoScalingGroupName: aws.String(name), StartTime: aws.Time(start.AddDate(1, 0, 0)),
	})).(*autoscaling.DescribeScheduledActionsOutput)
	for _, action := range ranged.ScheduledUpdateGroupActions {
		if aws.ToString(action.ScheduledActionName) == "morning" {
			t.Errorf("an action starting at %s is in a range starting a year later", aws.ToTime(action.StartTime))
		}
	}

	must(client.PutScheduledUpdateGroupAction(ctx, &autoscaling.PutScheduledUpdateGroupActionInput{
		AutoScalingGroupName: aws.String(name), ScheduledActionName: aws.String("night"), Recurrence: aws.String("0 22 * * *"), DesiredCapacity: aws.Int32(0),
	}))
	night := func(out *autoscaling.DescribeScheduledActionsOutput) string {
		for _, action := range out.ScheduledUpdateGroupActions {
			if aws.ToString(action.ScheduledActionName) == "night" {
				return aws.ToString(action.ScheduledActionARN)
			}
		}

		return ""
	}

	after := must(client.DescribeScheduledActions(ctx, describe)).(*autoscaling.DescribeScheduledActionsOutput)
	if night(after) != night(before) {
		t.Errorf("ARN = %s after putting the action again, want %s", night(after), night(before))
	}

	must(client.DeleteScheduledAction(ctx, &autoscaling.DeleteScheduledActionInput{
		AutoScalingGroupName: aws.String(name), ScheduledActionName: aws.String("morning"),
	}))
	assert("batchDelete", must(client.BatchDeleteScheduledAction(ctx, &autoscaling.BatchDeleteScheduledActionInput{
		AutoScalingGroupName: aws.String(name), ScheduledActionNames: []string{"night", "morning"},
	})))
	assert("afterDelete", must(client.DescribeScheduledActions(ctx, describe)))

	_, gone := client.DeleteScheduledAction(ctx, &autoscaling.DeleteScheduledActionInput{
		AutoScalingGroupName: aws.String(name), ScheduledActionName: aws.String("morning"),
	})
	_, noSize := client.PutScheduledUpdateGroupAction(ctx, &autoscaling.PutScheduledUpdateGroupActionInput{
		AutoScalingGroupName: aws.String(name), ScheduledActionName: aws.String("empty"), Recurrence: aws.String("0 9 * * *"),
	})
	_, unknownGroup := client.BatchDeleteScheduledAction(ctx, &autoscaling.BatchDeleteScheduledActionInput{
		AutoScalingGroupName: aws.String(name + "-missing"), ScheduledActionNames: []string{"night"},
	})
	_, badRecurrence := client.PutScheduledUpdateGroupAction(ctx, &autoscaling.PutScheduledUpdateGroupActionInput{
		AutoScalingGroupName: aws.String(name), ScheduledActionName: aws.String("garbage"),
		Recurrence: aws.String("a b c d e"), MinSize: aws.Int32(0),
	})
	assert("errors", []asgErrorOutcome{
		asgErrorOf(t, "deleteUnknown", gone),
		asgErrorOf(t, "noSize", noSize),
		asgErrorOf(t, "unknownGroup", unknownGroup),
		asgErrorOf(t, "badRecurrence", badRecurrence),
	})
}

// createASGQueue creates a queue and returns its URL and ARN.
func createASGQueue(t *testing.T, name string) (url, arn string) {
	t.Helper()

	client := newSQSClient(t)
	must := asgCheck(t)
	queue := must(client.CreateQueue(t.Context(), &sqs.CreateQueueInput{QueueName: aws.String(name)})).(*sqs.CreateQueueOutput)
	t.Cleanup(func() {
		_, _ = client.DeleteQueue(context.Background(), &sqs.DeleteQueueInput{QueueUrl: queue.QueueUrl})
	})

	attributes := must(client.GetQueueAttributes(t.Context(), &sqs.GetQueueAttributesInput{
		QueueUrl: queue.QueueUrl, AttributeNames: []sqstypes.QueueAttributeName{sqstypes.QueueAttributeNameQueueArn},
	})).(*sqs.GetQueueAttributesOutput)

	return aws.ToString(queue.QueueUrl), attributes.Attributes[string(sqstypes.QueueAttributeNameQueueArn)]
}

// drainASGQueue receives the messages of the queue and deletes them.
func drainASGQueue(t *testing.T, url string) []string {
	t.Helper()

	client := newSQSClient(t)
	must := asgCheck(t)

	var bodies []string

	for {
		out := must(client.ReceiveMessage(t.Context(), &sqs.ReceiveMessageInput{
			QueueUrl: aws.String(url), MaxNumberOfMessages: 10,
		})).(*sqs.ReceiveMessageOutput)
		if len(out.Messages) == 0 {
			return bodies
		}

		for _, message := range out.Messages {
			bodies = append(bodies, aws.ToString(message.Body))
			must(client.DeleteMessage(t.Context(), &sqs.DeleteMessageInput{
				QueueUrl: aws.String(url), ReceiptHandle: message.ReceiptHandle,
			}))
		}
	}
}

// asgLifecycleToken returns the token of the lifecycle notification of the
// queue.
func asgLifecycleToken(t *testing.T, url string) (instanceID, token string) {
	t.Helper()

	for _, body := range drainASGQueue(t, url) {
		var message struct {
			InstanceID           string `json:"EC2InstanceId"`
			LifecycleActionToken string
		}
		if err := json.Unmarshal([]byte(body), &message); err != nil {
			t.Fatalf("unexpected message %s: %v", body, err)
		}

		if message.LifecycleActionToken != "" {
			return message.InstanceID, message.LifecycleActionToken
		}
	}

	t.Fatal("no lifecycle notification")

	return "", ""
}

// An instance that leaves while a launching hook still holds it must not leave
// its launch activity unfinished.
func TestAutoScaling_TerminatedWhilePending(t *testing.T) {
	client := newAutoScalingClient(t)
	ctx := t.Context()
	must := asgCheck(t)
	name := newTestASG(t, client, "asg-it-pending-leave", 0, 2, 0)

	must(client.PutLifecycleHook(ctx, &autoscaling.PutLifecycleHookInput{
		AutoScalingGroupName: aws.String(name), LifecycleHookName: aws.String("launch"),
		LifecycleTransition: aws.String("autoscaling:EC2_INSTANCE_LAUNCHING"), HeartbeatTimeout: aws.Int32(3600),
	}))
	must(client.SetDesiredCapacity(ctx, &autoscaling.SetDesiredCapacityInput{AutoScalingGroupName: aws.String(name), DesiredCapacity: aws.Int32(1)}))

	ids := asgInstanceIDs(describeASG(t, client, name))
	if len(ids) != 1 {
		t.Fatalf("expected one pending instance, got %v", ids)
	}

	_, detachPending := client.DetachInstances(ctx, &autoscaling.DetachInstancesInput{
		AutoScalingGroupName: aws.String(name), InstanceIds: ids, ShouldDecrementDesiredCapacity: aws.Bool(true),
	})
	assertASG(t, "errors", []asgErrorOutcome{asgErrorOf(t, "detachPending", detachPending)})

	must(client.TerminateInstanceInAutoScalingGroup(ctx, &autoscaling.TerminateInstanceInAutoScalingGroupInput{
		InstanceId: aws.String(ids[0]), ShouldDecrementDesiredCapacity: aws.Bool(true),
	}))

	activities := must(client.DescribeScalingActivities(ctx, &autoscaling.DescribeScalingActivitiesInput{
		AutoScalingGroupName: aws.String(name),
	})).(*autoscaling.DescribeScalingActivitiesOutput)
	assertASG(t, "activities", activities)

	for _, activity := range activities.Activities {
		if activity.EndTime == nil {
			t.Errorf("activity %q is unfinished: %s", aws.ToString(activity.Description), activity.StatusCode)
		}
	}
}

// asgZoneStates returns the zone and lifecycle state of the instances of the
// group.
func asgZoneStates(group types.AutoScalingGroup) []string {
	states := make([]string, len(group.Instances))
	for i, instance := range group.Instances {
		states[i] = aws.ToString(instance.AvailabilityZone) + " " + string(instance.LifecycleState)
	}

	slices.Sort(states)

	return states
}

// A rebalance that is still launching holds back the scale in of the one
// instance it replaces, not of the rest of the surplus.
func TestAutoScaling_ScaleInWhileRebalancing(t *testing.T) {
	client := newAutoScalingClient(t)
	ctx := t.Context()
	must := asgCheck(t)
	name := newTestASG(t, client, "asg-it-rebalance-scale-in", 0, 8, 8)

	must(client.PutLifecycleHook(ctx, &autoscaling.PutLifecycleHookInput{
		AutoScalingGroupName: aws.String(name), LifecycleHookName: aws.String("launch"),
		LifecycleTransition: aws.String("autoscaling:EC2_INSTANCE_LAUNCHING"), HeartbeatTimeout: aws.Int32(3600),
	}))

	// Two instances fewer in one zone have the group rebalance.
	terminated := 0

	for _, instance := range describeASG(t, client, name).Instances {
		if aws.ToString(instance.AvailabilityZone) != asgZoneA || terminated == 2 {
			continue
		}

		must(client.TerminateInstanceInAutoScalingGroup(ctx, &autoscaling.TerminateInstanceInAutoScalingGroupInput{
			InstanceId: instance.InstanceId, ShouldDecrementDesiredCapacity: aws.Bool(true),
		}))

		terminated++
	}

	golden.New(t).Assert(t.Name()+"_rebalancing", asgZoneStates(describeASG(t, client, name)))

	must(client.SetDesiredCapacity(ctx, &autoscaling.SetDesiredCapacityInput{AutoScalingGroupName: aws.String(name), DesiredCapacity: aws.Int32(2)}))

	group := describeASG(t, client, name)
	golden.New(t).Assert(t.Name()+"_scaledIn", asgZoneStates(group))

	for _, instance := range group.Instances {
		if instance.LifecycleState != types.LifecycleStatePendingWait {
			continue
		}

		must(client.CompleteLifecycleAction(ctx, &autoscaling.CompleteLifecycleActionInput{
			AutoScalingGroupName: aws.String(name), LifecycleHookName: aws.String("launch"),
			InstanceId: instance.InstanceId, LifecycleActionResult: aws.String("CONTINUE"),
		}))
	}

	golden.New(t).Assert(t.Name()+"_rebalanced", asgZoneStates(describeASG(t, client, name)))
}

func TestAutoScaling_LifecycleHooks(t *testing.T) {
	client := newAutoScalingClient(t)
	ctx := t.Context()
	name := "asg-it-hooks"
	queueURL, queueARN := createASGQueue(t, name)
	must := asgCheck(t)

	newTestASG(t, client, name, 0, 2, 0)

	must(client.PutLifecycleHook(ctx, &autoscaling.PutLifecycleHookInput{
		AutoScalingGroupName: aws.String(name), LifecycleHookName: aws.String("launch"),
		LifecycleTransition: aws.String("autoscaling:EC2_INSTANCE_LAUNCHING"), HeartbeatTimeout: aws.Int32(60),
		NotificationTargetARN: aws.String(queueARN), RoleARN: aws.String("arn:aws:iam::000000000000:role/asg"),
		NotificationMetadata: aws.String("metadata"),
	}))
	must(client.PutLifecycleHook(ctx, &autoscaling.PutLifecycleHookInput{
		AutoScalingGroupName: aws.String(name), LifecycleHookName: aws.String("terminate"),
		LifecycleTransition: aws.String("autoscaling:EC2_INSTANCE_TERMINATING"), DefaultResult: aws.String("CONTINUE"),
	}))
	assertASGSetting(t, "describe", must(client.DescribeLifecycleHooks(ctx, &autoscaling.DescribeLifecycleHooksInput{
		AutoScalingGroupName: aws.String(name),
	})))

	must(client.SetDesiredCapacity(ctx, &autoscaling.SetDesiredCapacityInput{AutoScalingGroupName: aws.String(name), DesiredCapacity: aws.Int32(1)}))
	assertASG(t, "pendingWait", describeASG(t, client, name))

	id, token := asgLifecycleToken(t, queueURL)
	action := &autoscaling.RecordLifecycleActionHeartbeatInput{
		AutoScalingGroupName: aws.String(name), LifecycleHookName: aws.String("launch"), LifecycleActionToken: aws.String(token),
	}
	must(client.RecordLifecycleActionHeartbeat(ctx, action))

	complete := &autoscaling.CompleteLifecycleActionInput{
		AutoScalingGroupName: aws.String(name), LifecycleHookName: aws.String("launch"),
		InstanceId: aws.String(id), LifecycleActionResult: aws.String("CONTINUE"),
	}
	must(client.CompleteLifecycleAction(ctx, complete))
	assertASG(t, "inService", describeASG(t, client, name))

	_, completed := client.CompleteLifecycleAction(ctx, complete)
	_, noAction := client.RecordLifecycleActionHeartbeat(ctx, action)

	must(client.SetDesiredCapacity(ctx, &autoscaling.SetDesiredCapacityInput{AutoScalingGroupName: aws.String(name), DesiredCapacity: aws.Int32(0)}))
	assertASG(t, "terminatingWait", describeASG(t, client, name))
	assertEC2State(t, []string{id}, ec2types.InstanceStateNameRunning)

	// Deleting the hook lets the termination continue.
	must(client.DeleteLifecycleHook(ctx, &autoscaling.DeleteLifecycleHookInput{
		AutoScalingGroupName: aws.String(name), LifecycleHookName: aws.String("terminate"),
	}))
	assertEC2State(t, []string{id}, ec2types.InstanceStateNameTerminated)

	_, unknownHook := client.DeleteLifecycleHook(ctx, &autoscaling.DeleteLifecycleHookInput{
		AutoScalingGroupName: aws.String(name), LifecycleHookName: aws.String("terminate"),
	})
	_, badTransition := client.PutLifecycleHook(ctx, &autoscaling.PutLifecycleHookInput{
		AutoScalingGroupName: aws.String(name), LifecycleHookName: aws.String("bad"), LifecycleTransition: aws.String("nope"),
	})
	_, badTarget := client.PutLifecycleHook(ctx, &autoscaling.PutLifecycleHookInput{
		AutoScalingGroupName: aws.String(name), LifecycleHookName: aws.String("bad"),
		LifecycleTransition:   aws.String("autoscaling:EC2_INSTANCE_LAUNCHING"),
		NotificationTargetARN: aws.String("arn:aws:sqs:us-east-1:000000000000:asg-it-missing"),
	})
	_, unknownGroup := client.DescribeLifecycleHooks(ctx, &autoscaling.DescribeLifecycleHooksInput{AutoScalingGroupName: aws.String(name + "-missing")})
	assertASG(t, "errors", []asgErrorOutcome{
		asgErrorOf(t, "completedAlready", completed),
		asgErrorOf(t, "heartbeatWithoutAction", normalizeToken(noAction, token)),
		asgErrorOf(t, "deleteUnknownHook", unknownHook),
		asgErrorOf(t, "badTransition", badTransition),
		asgErrorOf(t, "badTarget", badTarget),
		asgErrorOf(t, "unknownGroup", unknownGroup),
	})
}

// Every launching hook holds an instance, a second put of a hook keeps what it
// does not name, and deleting the hook still waited for abandons the launch.
func TestAutoScaling_LifecycleHooks_Several(t *testing.T) {
	client := newAutoScalingClient(t)
	ctx := t.Context()
	must := asgCheck(t)
	name := "asg-it-several-hooks"
	queueURL, queueARN := createASGQueue(t, name)

	createASGLaunchConfiguration(t, client, name)
	createASG(t, client, &autoscaling.CreateAutoScalingGroupInput{
		AutoScalingGroupName: aws.String(name), LaunchConfigurationName: aws.String(name),
		MinSize: aws.Int32(0), MaxSize: aws.Int32(1), AvailabilityZones: []string{asgZoneA},
		LifecycleHookSpecificationList: []types.LifecycleHookSpecification{{
			LifecycleHookName: aws.String("first"), LifecycleTransition: aws.String("autoscaling:EC2_INSTANCE_LAUNCHING"),
			NotificationTargetARN: aws.String(queueARN), RoleARN: aws.String("arn:aws:iam::000000000000:role/asg"),
		}},
	})
	must(client.PutLifecycleHook(ctx, &autoscaling.PutLifecycleHookInput{
		AutoScalingGroupName: aws.String(name), LifecycleHookName: aws.String("first"), HeartbeatTimeout: aws.Int32(600),
	}))
	must(client.PutLifecycleHook(ctx, &autoscaling.PutLifecycleHookInput{
		AutoScalingGroupName: aws.String(name), LifecycleHookName: aws.String("second"),
		LifecycleTransition: aws.String("autoscaling:EC2_INSTANCE_LAUNCHING"),
	}))
	assertASGSetting(t, "describe", must(client.DescribeLifecycleHooks(ctx, &autoscaling.DescribeLifecycleHooksInput{
		AutoScalingGroupName: aws.String(name),
	})))
	drainASGQueue(t, queueURL)

	setASGCapacity(t, client, name, 1)
	id := asgInstanceIDs(describeASG(t, client, name))[0]

	if messages := strings.Join(drainASGQueue(t, queueURL), "\n"); !strings.Contains(messages, `"Origin":"EC2"`) ||
		!strings.Contains(messages, `"Destination":"AutoScalingGroup"`) {
		t.Errorf("notification of a launch = %s, want from EC2 to AutoScalingGroup", messages)
	}

	complete := &autoscaling.CompleteLifecycleActionInput{
		AutoScalingGroupName: aws.String(name), LifecycleHookName: aws.String("first"),
		LifecycleActionToken: aws.String("00000000-0000-0000-0000-000000000000"), LifecycleActionResult: aws.String("CONTINUE"),
	}
	if _, err := client.CompleteLifecycleAction(ctx, complete); err == nil {
		t.Error("a token of no action completed one")
	}

	complete.LifecycleActionToken, complete.InstanceId = nil, aws.String(id)
	must(client.CompleteLifecycleAction(ctx, complete))
	assertASG(t, "waitingForSecond", describeASG(t, client, name))

	must(client.DeleteLifecycleHook(ctx, &autoscaling.DeleteLifecycleHookInput{
		AutoScalingGroupName: aws.String(name), LifecycleHookName: aws.String("second"),
	}))
	assertEC2State(t, []string{id}, ec2types.InstanceStateNameTerminated)
}

func TestAutoScaling_WarmPool(t *testing.T) {
	client := newAutoScalingClient(t)
	ctx := t.Context()
	must := asgCheck(t)
	name := newTestASG(t, client, "asg-it-warm", 0, 3, 1)

	must(client.PutWarmPool(ctx, &autoscaling.PutWarmPoolInput{
		AutoScalingGroupName: aws.String(name), MinSize: aws.Int32(1), MaxGroupPreparedCapacity: aws.Int32(2),
	}))

	describe := &autoscaling.DescribeWarmPoolInput{AutoScalingGroupName: aws.String(name)}
	pool := must(client.DescribeWarmPool(ctx, describe)).(*autoscaling.DescribeWarmPoolOutput)
	assertASG(t, "describe", pool)

	warm := aws.ToString(pool.Instances[0].InstanceId)
	assertEC2State(t, []string{warm}, ec2types.InstanceStateNameStopped)
	assertASG(t, "warmInstance", must(client.DescribeAutoScalingInstances(ctx, &autoscaling.DescribeAutoScalingInstancesInput{
		InstanceIds: []string{warm},
	})))

	// Scaling out starts the instance of the warm pool and refills the pool.
	must(client.SetDesiredCapacity(ctx, &autoscaling.SetDesiredCapacityInput{AutoScalingGroupName: aws.String(name), DesiredCapacity: aws.Int32(2)}))

	group := describeASG(t, client, name)
	assertASG(t, "scaledOut", group)

	if ids := asgInstanceIDs(group); len(ids) != 2 || !strings.Contains(strings.Join(ids, ","), warm) {
		t.Errorf("expected the warm instance %s in service, got %v", warm, ids)
	}

	assertEC2State(t, []string{warm}, ec2types.InstanceStateNameRunning)

	put := func(step string, input autoscaling.PutWarmPoolInput) []string {
		t.Helper()

		input.AutoScalingGroupName = aws.String(name)
		must(client.PutWarmPool(ctx, &input))

		out := must(client.DescribeWarmPool(ctx, describe)).(*autoscaling.DescribeWarmPoolOutput)
		assertASG(t, step, out)

		ids := []string{}
		for _, instance := range out.Instances {
			ids = append(ids, aws.ToString(instance.InstanceId))
		}

		return ids
	}

	// What a later call leaves out stays, and the pool shrinks and grows with
	// its sizes, of which -1 removes the limit.
	grown := put("grown", autoscaling.PutWarmPoolInput{MinSize: aws.Int32(2)})
	put("shrunk", autoscaling.PutWarmPoolInput{MinSize: aws.Int32(0)})
	assertEC2State(t, grown, ec2types.InstanceStateNameTerminated)
	put("unlimited", autoscaling.PutWarmPoolInput{MaxGroupPreparedCapacity: aws.Int32(-1)})

	must(client.SuspendProcesses(ctx, &autoscaling.SuspendProcessesInput{
		AutoScalingGroupName: aws.String(name), ScalingProcesses: []string{"Launch"},
	}))
	refill := put("launchSuspended", autoscaling.PutWarmPoolInput{MinSize: aws.Int32(2)})
	must(client.ResumeProcesses(ctx, &autoscaling.ResumeProcessesInput{AutoScalingGroupName: aws.String(name)}))

	must(client.DeleteWarmPool(ctx, &autoscaling.DeleteWarmPoolInput{AutoScalingGroupName: aws.String(name)}))
	assertASG(t, "deleted", must(client.DescribeWarmPool(ctx, describe)))
	assertEC2State(t, refill, ec2types.InstanceStateNameTerminated)

	// A forced deletion does not wait for terminating hooks.
	forced := put("again", autoscaling.PutWarmPoolInput{MinSize: aws.Int32(1)})
	must(client.PutLifecycleHook(ctx, &autoscaling.PutLifecycleHookInput{
		AutoScalingGroupName: aws.String(name), LifecycleHookName: aws.String("drain"),
		LifecycleTransition: aws.String("autoscaling:EC2_INSTANCE_TERMINATING"),
	}))
	must(client.DeleteWarmPool(ctx, &autoscaling.DeleteWarmPoolInput{AutoScalingGroupName: aws.String(name), ForceDelete: aws.Bool(true)}))
	assertEC2State(t, forced, ec2types.InstanceStateNameTerminated)

	createASGTemplate(t, name, asgTemplateData())
	put("beforeMixedPolicy", autoscaling.PutWarmPoolInput{})
	_, mixed := client.UpdateAutoScalingGroup(ctx, &autoscaling.UpdateAutoScalingGroupInput{
		AutoScalingGroupName: aws.String(name), MixedInstancesPolicy: mixedPolicy(name),
	})
	must(client.DeleteWarmPool(ctx, &autoscaling.DeleteWarmPoolInput{AutoScalingGroupName: aws.String(name), ForceDelete: aws.Bool(true)}))

	_, noPool := client.DeleteWarmPool(ctx, &autoscaling.DeleteWarmPoolInput{AutoScalingGroupName: aws.String(name)})
	_, hibernated := client.PutWarmPool(ctx, &autoscaling.PutWarmPoolInput{
		AutoScalingGroupName: aws.String(name), PoolState: types.WarmPoolStateHibernated,
	})
	_, unknownGroup := client.DescribeWarmPool(ctx, &autoscaling.DescribeWarmPoolInput{AutoScalingGroupName: aws.String(name + "-missing")})
	assertASG(t, "errors", []asgErrorOutcome{
		asgErrorOf(t, "noWarmPool", noPool),
		asgErrorOf(t, "hibernated", hibernated),
		asgErrorOf(t, "unknownGroup", unknownGroup),
		asgErrorOf(t, "mixedPolicyWithWarmPool", mixed),
	})
}

// asgEvents returns the events the notifications of the queue report.
func asgEvents(t *testing.T, url string) []string {
	t.Helper()

	events := []string{}

	for _, body := range drainASGQueue(t, url) {
		var envelope struct{ Message string }

		var message struct{ Event string }

		if err := json.Unmarshal([]byte(body), &envelope); err != nil {
			t.Fatalf("unexpected message %s: %v", body, err)
		}

		if err := json.Unmarshal([]byte(envelope.Message), &message); err != nil {
			t.Fatalf("unexpected notification %s: %v", envelope.Message, err)
		}

		events = append(events, message.Event)
	}

	return events
}

func TestAutoScaling_MetricsProcessesAndNotifications(t *testing.T) {
	client := newAutoScalingClient(t)
	ctx := t.Context()
	name := "asg-it-settings"
	queueURL, queueARN := createASGQueue(t, name)
	snsClient := newSNSClient(t)
	must := asgCheck(t)
	topic := must(snsClient.CreateTopic(ctx, &sns.CreateTopicInput{Name: aws.String(name)})).(*sns.CreateTopicOutput)

	t.Cleanup(func() {
		_, _ = snsClient.DeleteTopic(context.Background(), &sns.DeleteTopicInput{TopicArn: topic.TopicArn})
	})
	must(snsClient.Subscribe(ctx, &sns.SubscribeInput{
		TopicArn: topic.TopicArn, Protocol: aws.String("sqs"), Endpoint: aws.String(queueARN),
	}))

	newTestASG(t, client, name, 0, 3, 0)

	must(client.EnableMetricsCollection(ctx, &autoscaling.EnableMetricsCollectionInput{
		AutoScalingGroupName: aws.String(name), Granularity: aws.String("1Minute"),
		Metrics: []string{"GroupMinSize", "GroupMaxSize", "GroupDesiredCapacity"},
	}))
	must(client.DisableMetricsCollection(ctx, &autoscaling.DisableMetricsCollectionInput{
		AutoScalingGroupName: aws.String(name), Metrics: []string{"GroupMaxSize"},
	}))
	must(client.SuspendProcesses(ctx, &autoscaling.SuspendProcessesInput{
		AutoScalingGroupName: aws.String(name), ScalingProcesses: []string{"Launch", "AZRebalance"},
	}))
	notify := func(group string, kinds ...string) {
		t.Helper()
		must(client.PutNotificationConfiguration(ctx, &autoscaling.PutNotificationConfigurationInput{
			AutoScalingGroupName: aws.String(group), TopicARN: topic.TopicArn, NotificationTypes: kinds,
		}))
	}
	launchType, terminateType := "autoscaling:EC2_INSTANCE_LAUNCH", "autoscaling:EC2_INSTANCE_TERMINATE"
	failing := name + "-failing"
	ec2Client := newEC2Client(t)
	subnet := createTestSubnet(t, ec2Client, "10.86.0.0/16", "10.86.1.0/24")
	createASG(t, client, &autoscaling.CreateAutoScalingGroupInput{
		AutoScalingGroupName: aws.String(failing), LaunchConfigurationName: aws.String(name),
		MinSize: aws.Int32(0), MaxSize: aws.Int32(1), VPCZoneIdentifier: aws.String(subnet),
	})
	notify(failing, launchType, "autoscaling:EC2_INSTANCE_LAUNCH_ERROR")

	// The second configuration of a topic replaces the first.
	notify(name, launchType, terminateType)
	notify(name, launchType, terminateType)
	assertASGSetting(t, "notifications", must(client.DescribeNotificationConfigurations(ctx,
		&autoscaling.DescribeNotificationConfigurationsInput{AutoScalingGroupNames: []string{name}})))

	setASGCapacity(t, client, name, 1)
	// Launch is suspended, so no instance appears.
	assertASG(t, "suspended", describeASG(t, client, name))
	drainASGQueue(t, queueURL)

	must(client.ResumeProcesses(ctx, &autoscaling.ResumeProcessesInput{
		AutoScalingGroupName: aws.String(name), ScalingProcesses: []string{"Launch"},
	}))
	assertASG(t, "resumed", describeASG(t, client, name))

	expect := func(step string, want ...string) {
		t.Helper()

		if got := asgEvents(t, queueURL); !slices.Equal(got, want) {
			t.Errorf("events of %s = %v, want %v", step, got, want)
		}
	}
	expect("a launch", launchType)

	setASGCapacity(t, client, name, 0)
	describeASG(t, client, name)
	expect("a termination", terminateType)

	notify(name, terminateType)
	drainASGQueue(t, queueURL)
	setASGCapacity(t, client, name, 1)
	describeASG(t, client, name)
	expect("a launch nobody asked for")

	must(ec2Client.DeleteSubnet(ctx, &ec2.DeleteSubnetInput{SubnetId: aws.String(subnet)}))
	setASGCapacity(t, client, failing, 1)

	if got := asgEvents(t, queueURL); len(got) == 0 || got[0] != "autoscaling:EC2_INSTANCE_LAUNCH_ERROR" {
		t.Errorf("events of a failed launch = %v, want a launch error", got)
	}

	must(client.DeleteNotificationConfiguration(ctx, &autoscaling.DeleteNotificationConfigurationInput{
		AutoScalingGroupName: aws.String(name), TopicARN: topic.TopicArn,
	}))

	_, gone := client.DeleteNotificationConfiguration(ctx, &autoscaling.DeleteNotificationConfigurationInput{
		AutoScalingGroupName: aws.String(name), TopicARN: topic.TopicArn,
	})
	_, badTopic := client.PutNotificationConfiguration(ctx, &autoscaling.PutNotificationConfigurationInput{
		AutoScalingGroupName: aws.String(name), TopicARN: aws.String("arn:aws:sns:us-east-1:000000000000:asg-it-missing"),
		NotificationTypes: []string{"autoscaling:EC2_INSTANCE_LAUNCH"},
	})
	_, badMetric := client.EnableMetricsCollection(ctx, &autoscaling.EnableMetricsCollectionInput{
		AutoScalingGroupName: aws.String(name), Granularity: aws.String("1Minute"), Metrics: []string{"CPU"},
	})
	_, badGranularity := client.EnableMetricsCollection(ctx, &autoscaling.EnableMetricsCollectionInput{
		AutoScalingGroupName: aws.String(name), Granularity: aws.String("5Minute"),
	})
	_, badProcess := client.SuspendProcesses(ctx, &autoscaling.SuspendProcessesInput{
		AutoScalingGroupName: aws.String(name), ScalingProcesses: []string{"Nap"},
	})
	_, unknownGroup := client.ResumeProcesses(ctx, &autoscaling.ResumeProcessesInput{AutoScalingGroupName: aws.String(name + "-missing")})
	_, disableUnknown := client.DisableMetricsCollection(ctx, &autoscaling.DisableMetricsCollectionInput{AutoScalingGroupName: aws.String(name + "-missing")})
	assertASGSetting(t, "errors", []asgErrorOutcome{
		asgErrorOf(t, "deleteUnknownNotification", normalizeToken(gone, aws.ToString(topic.TopicArn))),
		asgErrorOf(t, "unknownTopic", badTopic),
		asgErrorOf(t, "badMetric", badMetric),
		asgErrorOf(t, "badGranularity", badGranularity),
		asgErrorOf(t, "badProcess", badProcess),
		asgErrorOf(t, "resumeUnknownGroup", unknownGroup),
		asgErrorOf(t, "disableUnknownGroup", disableUnknown),
	})
}

// createASGTargetGroup creates a target group and returns its ARN.
func createASGTargetGroup(t *testing.T, name string) string {
	t.Helper()

	client := newELBv2Client(t)
	out := asgCheck(t)(client.CreateTargetGroup(t.Context(), &elbv2.CreateTargetGroupInput{
		Name: aws.String(name), Protocol: elbv2types.ProtocolEnumHttp, Port: aws.Int32(80),
		VpcId: aws.String("vpc-12345678"), TargetType: elbv2types.TargetTypeEnumInstance,
	})).(*elbv2.CreateTargetGroupOutput)
	arn := aws.ToString(out.TargetGroups[0].TargetGroupArn)

	t.Cleanup(func() {
		_, _ = client.DeleteTargetGroup(context.Background(), &elbv2.DeleteTargetGroupInput{TargetGroupArn: aws.String(arn)})
	})

	return arn
}

func assertASGTargets(t *testing.T, arn string, want ...string) {
	t.Helper()

	client := newELBv2Client(t)
	out := asgCheck(t)(client.DescribeTargetHealth(t.Context(), &elbv2.DescribeTargetHealthInput{TargetGroupArn: aws.String(arn)})).(*elbv2.DescribeTargetHealthOutput)

	got := make([]string, len(out.TargetHealthDescriptions))
	for i, description := range out.TargetHealthDescriptions {
		got[i] = aws.ToString(description.Target.Id)
	}

	slices.Sort(got)

	want = slices.Clone(want)
	slices.Sort(want)

	if !slices.Equal(got, want) {
		t.Errorf("targets = %v, want %v", got, want)
	}
}

func TestAutoScaling_LoadBalancing(t *testing.T) {
	client := newAutoScalingClient(t)
	ctx := t.Context()
	name := "asg-it-lb"
	arn := createASGTargetGroup(t, name)
	must := asgCheck(t)

	createASGLaunchConfiguration(t, client, name)
	createASG(t, client, &autoscaling.CreateAutoScalingGroupInput{
		AutoScalingGroupName: aws.String(name), LaunchConfigurationName: aws.String(name),
		MinSize: aws.Int32(0), MaxSize: aws.Int32(3), DesiredCapacity: aws.Int32(1),
		AvailabilityZones: []string{asgZoneA}, TargetGroupARNs: []string{arn}, HealthCheckType: aws.String("ELB"),
	})

	id := asgInstanceIDs(describeASG(t, client, name))[0]
	assertASGTargets(t, arn, id)

	// The instance is registered on the port of the target group.
	health := must(newELBv2Client(t).DescribeTargetHealth(ctx, &elbv2.DescribeTargetHealthInput{TargetGroupArn: aws.String(arn)})).(*elbv2.DescribeTargetHealthOutput)
	if port := aws.ToInt32(health.TargetHealthDescriptions[0].Target.Port); port != 80 {
		t.Errorf("the instance is registered on port %d, want 80", port)
	}

	targets := &autoscaling.DescribeLoadBalancerTargetGroupsInput{AutoScalingGroupName: aws.String(name)}
	assertASGSetting(t, "targetGroups", must(client.DescribeLoadBalancerTargetGroups(ctx, targets)))

	must(client.DetachLoadBalancerTargetGroups(ctx, &autoscaling.DetachLoadBalancerTargetGroupsInput{
		AutoScalingGroupName: aws.String(name), TargetGroupARNs: []string{arn},
	}))
	assertASGTargets(t, arn)

	must(client.AttachLoadBalancerTargetGroups(ctx, &autoscaling.AttachLoadBalancerTargetGroupsInput{
		AutoScalingGroupName: aws.String(name), TargetGroupARNs: []string{arn},
	}))
	assertASGTargets(t, arn, id)

	source := []types.TrafficSourceIdentifier{{Identifier: aws.String(arn), Type: aws.String("elbv2")}}
	must(client.DetachTrafficSources(ctx, &autoscaling.DetachTrafficSourcesInput{AutoScalingGroupName: aws.String(name), TrafficSources: source}))
	assertASGTargets(t, arn)
	must(client.AttachTrafficSources(ctx, &autoscaling.AttachTrafficSourcesInput{AutoScalingGroupName: aws.String(name), TrafficSources: source}))
	assertASGTargets(t, arn, id)
	assertASGSetting(t, "trafficSources", must(client.DescribeTrafficSources(ctx, &autoscaling.DescribeTrafficSourcesInput{
		AutoScalingGroupName: aws.String(name),
	})))

	// An instance leaves the target group when it leaves the group.
	setASGCapacity(t, client, name, 2)
	ids := asgInstanceIDs(describeASG(t, client, name))
	must(client.TerminateInstanceInAutoScalingGroup(ctx, &autoscaling.TerminateInstanceInAutoScalingGroupInput{
		InstanceId: aws.String(ids[1]), ShouldDecrementDesiredCapacity: aws.Bool(true),
	}))
	assertASGTargets(t, arn, ids[0])
	must(client.DetachInstances(ctx, &autoscaling.DetachInstancesInput{
		AutoScalingGroupName: aws.String(name), InstanceIds: ids[:1], ShouldDecrementDesiredCapacity: aws.Bool(false),
	}))
	t.Cleanup(func() {
		_, _ = newEC2Client(t).TerminateInstances(context.Background(), &ec2.TerminateInstancesInput{InstanceIds: ids[:1]})
	})

	replacement := asgInstanceIDs(describeASG(t, client, name))
	assertASGTargets(t, arn, replacement...)

	// Nothing registers while AddToLoadBalancer is suspended.
	processes := []string{"AddToLoadBalancer"}
	must(client.SuspendProcesses(ctx, &autoscaling.SuspendProcessesInput{
		AutoScalingGroupName: aws.String(name), ScalingProcesses: processes,
	}))
	setASGCapacity(t, client, name, 2)
	assertASGTargets(t, arn, replacement...)
	must(client.DetachTrafficSources(ctx, &autoscaling.DetachTrafficSourcesInput{AutoScalingGroupName: aws.String(name), TrafficSources: source}))
	must(client.AttachTrafficSources(ctx, &autoscaling.AttachTrafficSourcesInput{AutoScalingGroupName: aws.String(name), TrafficSources: source}))
	assertASGTargets(t, arn)

	must(client.ResumeProcesses(ctx, &autoscaling.ResumeProcessesInput{
		AutoScalingGroupName: aws.String(name), ScalingProcesses: processes,
	}))
	must(client.DetachTrafficSources(ctx, &autoscaling.DetachTrafficSourcesInput{AutoScalingGroupName: aws.String(name), TrafficSources: source}))
	must(client.AttachTrafficSources(ctx, &autoscaling.AttachTrafficSourcesInput{AutoScalingGroupName: aws.String(name), TrafficSources: source}))
	assertASGTargets(t, arn, asgInstanceIDs(describeASG(t, client, name))...)

	missing := arn + "-missing"
	_, unknown := client.AttachLoadBalancerTargetGroups(ctx, &autoscaling.AttachLoadBalancerTargetGroupsInput{
		AutoScalingGroupName: aws.String(name), TargetGroupARNs: []string{missing},
	})
	_, notAttached := client.DetachLoadBalancerTargetGroups(ctx, &autoscaling.DetachLoadBalancerTargetGroupsInput{
		AutoScalingGroupName: aws.String(name), TargetGroupARNs: []string{missing},
	})
	_, lattice := client.AttachTrafficSources(ctx, &autoscaling.AttachTrafficSourcesInput{
		AutoScalingGroupName: aws.String(name),
		TrafficSources:       []types.TrafficSourceIdentifier{{Identifier: aws.String("tg"), Type: aws.String("vpc-lattice")}},
	})
	_, detachLattice := client.DetachTrafficSources(ctx, &autoscaling.DetachTrafficSourcesInput{
		AutoScalingGroupName: aws.String(name),
		TrafficSources:       []types.TrafficSourceIdentifier{{Identifier: aws.String("tg"), Type: aws.String("vpc-lattice")}},
	})
	_, classic := client.CreateAutoScalingGroup(ctx, &autoscaling.CreateAutoScalingGroupInput{
		AutoScalingGroupName: aws.String(name + "-classic"), LaunchConfigurationName: aws.String(name),
		MinSize: aws.Int32(0), MaxSize: aws.Int32(1), AvailabilityZones: []string{asgZoneA}, LoadBalancerNames: []string{"elb"},
	})
	_, unknownGroup := client.DescribeTrafficSources(ctx, &autoscaling.DescribeTrafficSourcesInput{AutoScalingGroupName: aws.String(name + "-missing")})
	_, unknownTargets := client.DescribeLoadBalancerTargetGroups(ctx, &autoscaling.DescribeLoadBalancerTargetGroupsInput{AutoScalingGroupName: aws.String(name + "-missing")})
	assertASGSetting(t, "errors", []asgErrorOutcome{
		asgErrorOf(t, "attachUnknown", normalizeToken(unknown, missing)),
		asgErrorOf(t, "detachNotAttached", notAttached),
		asgErrorOf(t, "latticeSource", lattice),
		asgErrorOf(t, "detachLatticeSource", detachLattice),
		asgErrorOf(t, "classicLoadBalancer", classic),
		asgErrorOf(t, "trafficSourcesOfUnknownGroup", unknownGroup),
		asgErrorOf(t, "targetGroupsOfUnknownGroup", unknownTargets),
	})

	must(client.DeleteAutoScalingGroup(ctx, &autoscaling.DeleteAutoScalingGroupInput{
		AutoScalingGroupName: aws.String(name), ForceDelete: aws.Bool(true),
	}))
	assertASGTargets(t, arn)
}
