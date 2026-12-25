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

	must(client.DeletePolicy(ctx, &autoscaling.DeletePolicyInput{AutoScalingGroupName: aws.String(name), PolicyName: aws.String("simple")}))
	_, gone := client.DeletePolicy(ctx, &autoscaling.DeletePolicyInput{AutoScalingGroupName: aws.String(name), PolicyName: aws.String("simple")})
	assertASG(t, "errors", []asgErrorOutcome{
		asgErrorOf(t, "cooldown", normalizeCooldown(cooldown)),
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
	assert("describe", must(client.DescribeScheduledActions(ctx, describe)))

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

	// Scaling out starts the instance of the warm pool and refills the pool.
	must(client.SetDesiredCapacity(ctx, &autoscaling.SetDesiredCapacityInput{AutoScalingGroupName: aws.String(name), DesiredCapacity: aws.Int32(2)}))

	group := describeASG(t, client, name)
	assertASG(t, "scaledOut", group)

	if ids := asgInstanceIDs(group); len(ids) != 2 || !strings.Contains(strings.Join(ids, ","), warm) {
		t.Errorf("expected the warm instance %s in service, got %v", warm, ids)
	}

	assertEC2State(t, []string{warm}, ec2types.InstanceStateNameRunning)

	pool = must(client.DescribeWarmPool(ctx, describe)).(*autoscaling.DescribeWarmPoolOutput)
	refill := aws.ToString(pool.Instances[0].InstanceId)

	must(client.DeleteWarmPool(ctx, &autoscaling.DeleteWarmPoolInput{AutoScalingGroupName: aws.String(name)}))
	assertASG(t, "deleted", must(client.DescribeWarmPool(ctx, describe)))
	assertEC2State(t, []string{refill}, ec2types.InstanceStateNameTerminated)

	_, noPool := client.DeleteWarmPool(ctx, &autoscaling.DeleteWarmPoolInput{AutoScalingGroupName: aws.String(name)})
	_, hibernated := client.PutWarmPool(ctx, &autoscaling.PutWarmPoolInput{
		AutoScalingGroupName: aws.String(name), PoolState: types.WarmPoolStateHibernated,
	})
	_, unknownGroup := client.DescribeWarmPool(ctx, &autoscaling.DescribeWarmPoolInput{AutoScalingGroupName: aws.String(name + "-missing")})
	assertASG(t, "errors", []asgErrorOutcome{
		asgErrorOf(t, "noWarmPool", noPool),
		asgErrorOf(t, "hibernated", hibernated),
		asgErrorOf(t, "unknownGroup", unknownGroup),
	})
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
	must(client.PutNotificationConfiguration(ctx, &autoscaling.PutNotificationConfigurationInput{
		AutoScalingGroupName: aws.String(name), TopicARN: topic.TopicArn,
		NotificationTypes: []string{"autoscaling:EC2_INSTANCE_LAUNCH", "autoscaling:EC2_INSTANCE_TERMINATE"},
	}))
	assertASGSetting(t, "notifications", must(client.DescribeNotificationConfigurations(ctx,
		&autoscaling.DescribeNotificationConfigurationsInput{AutoScalingGroupNames: []string{name}})))

	must(client.SetDesiredCapacity(ctx, &autoscaling.SetDesiredCapacityInput{AutoScalingGroupName: aws.String(name), DesiredCapacity: aws.Int32(1)}))
	// Launch is suspended, so no instance appears.
	assertASG(t, "suspended", describeASG(t, client, name))
	drainASGQueue(t, queueURL)

	must(client.ResumeProcesses(ctx, &autoscaling.ResumeProcessesInput{
		AutoScalingGroupName: aws.String(name), ScalingProcesses: []string{"Launch"},
	}))
	assertASG(t, "resumed", describeASG(t, client, name))

	if messages := strings.Join(drainASGQueue(t, queueURL), "\n"); !strings.Contains(messages, "autoscaling:EC2_INSTANCE_LAUNCH") {
		t.Errorf("expected a launch notification, got %q", messages)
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

	if strings.Join(got, ",") != strings.Join(want, ",") {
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
		MinSize: aws.Int32(0), MaxSize: aws.Int32(2), DesiredCapacity: aws.Int32(1),
		AvailabilityZones: []string{asgZoneA}, TargetGroupARNs: []string{arn}, HealthCheckType: aws.String("ELB"),
	})

	id := asgInstanceIDs(describeASG(t, client, name))[0]
	assertASGTargets(t, arn, id)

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
}
