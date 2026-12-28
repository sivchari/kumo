//go:build integration

package integration

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/scheduler"
	"github.com/aws/aws-sdk-go-v2/service/scheduler/types"
	"github.com/sivchari/golden"
)

func newSchedulerClient(t *testing.T) *scheduler.Client {
	t.Helper()

	return scheduler.NewFromConfig(awsConfig(t), func(o *scheduler.Options) {
		o.BaseEndpoint = aws.String(testEndpoint())
	})
}

func TestScheduler_CreateAndDeleteSchedule(t *testing.T) {
	client := newSchedulerClient(t)
	ctx := t.Context()

	scheduleName := "test-schedule"

	// Create schedule.
	createOutput, err := client.CreateSchedule(ctx, &scheduler.CreateScheduleInput{
		Name:               aws.String(scheduleName),
		ScheduleExpression: aws.String("rate(1 hour)"),
		FlexibleTimeWindow: &types.FlexibleTimeWindow{
			Mode: types.FlexibleTimeWindowModeOff,
		},
		Target: &types.Target{
			Arn:     aws.String("arn:aws:sqs:us-east-1:123456789012:my-queue"),
			RoleArn: aws.String("arn:aws:iam::123456789012:role/scheduler-role"),
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ScheduleArn", "ResultMetadata")).Assert(t.Name()+"_create", createOutput)

	t.Cleanup(func() {
		_, _ = client.DeleteSchedule(context.Background(), &scheduler.DeleteScheduleInput{
			Name: aws.String(scheduleName),
		})
	})

	// Get schedule.
	getOutput, err := client.GetSchedule(ctx, &scheduler.GetScheduleInput{
		Name: aws.String(scheduleName),
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("Arn", "CreationDate", "LastModificationDate", "ResultMetadata")).Assert(t.Name()+"_get", getOutput)

	// Delete schedule.
	_, err = client.DeleteSchedule(context.Background(), &scheduler.DeleteScheduleInput{
		Name: aws.String(scheduleName),
	})
	if err != nil {
		t.Fatal(err)
	}

	// Verify schedule is deleted.
	_, err = client.GetSchedule(ctx, &scheduler.GetScheduleInput{
		Name: aws.String(scheduleName),
	})
	if err == nil {
		t.Error("expected error")
	}
}

func TestScheduler_UpdateSchedule(t *testing.T) {
	client := newSchedulerClient(t)
	ctx := t.Context()

	scheduleName := "test-schedule-update"

	// Create schedule.
	_, err := client.CreateSchedule(ctx, &scheduler.CreateScheduleInput{
		Name:               aws.String(scheduleName),
		ScheduleExpression: aws.String("rate(1 hour)"),
		FlexibleTimeWindow: &types.FlexibleTimeWindow{
			Mode: types.FlexibleTimeWindowModeOff,
		},
		Target: &types.Target{
			Arn:     aws.String("arn:aws:sqs:us-east-1:123456789012:my-queue"),
			RoleArn: aws.String("arn:aws:iam::123456789012:role/scheduler-role"),
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteSchedule(context.Background(), &scheduler.DeleteScheduleInput{
			Name: aws.String(scheduleName),
		})
	})

	// Update schedule.
	_, err = client.UpdateSchedule(ctx, &scheduler.UpdateScheduleInput{
		Name:               aws.String(scheduleName),
		ScheduleExpression: aws.String("rate(2 hours)"),
		FlexibleTimeWindow: &types.FlexibleTimeWindow{
			Mode: types.FlexibleTimeWindowModeOff,
		},
		Target: &types.Target{
			Arn:     aws.String("arn:aws:sqs:us-east-1:123456789012:my-queue-updated"),
			RoleArn: aws.String("arn:aws:iam::123456789012:role/scheduler-role"),
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Verify update.
	getOutput, err := client.GetSchedule(ctx, &scheduler.GetScheduleInput{
		Name: aws.String(scheduleName),
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("Arn", "CreationDate", "LastModificationDate", "ResultMetadata")).Assert(t.Name(), getOutput)
}

// The API carries StartDate and EndDate as seconds since the epoch, both ways.
func TestScheduler_StartAndEndDate(t *testing.T) {
	client := newSchedulerClient(t)
	ctx := t.Context()
	name := aws.String("test-schedule-dates-" + uniqueSuffix())
	window := &types.FlexibleTimeWindow{Mode: types.FlexibleTimeWindowModeOff}
	target := &types.Target{
		Arn:     aws.String("arn:aws:sqs:us-east-1:123456789012:my-queue"),
		RoleArn: aws.String("arn:aws:iam::123456789012:role/scheduler-role"),
	}

	get := func() *scheduler.GetScheduleOutput {
		t.Helper()

		out, err := client.GetSchedule(ctx, &scheduler.GetScheduleInput{Name: name})
		if err != nil {
			t.Fatal(err)
		}

		return out
	}

	// Given in another zone and to the millisecond, as an SDK may send it.
	start := time.Date(2030, 1, 2, 9, 30, 0, 250_000_000, time.FixedZone("test", 9*60*60))
	end := start.Add(48 * time.Hour)

	if _, err := client.CreateSchedule(ctx, &scheduler.CreateScheduleInput{
		Name:               name,
		ScheduleExpression: aws.String("rate(1 hour)"),
		FlexibleTimeWindow: window,
		Target:             target,
		StartDate:          &start,
		EndDate:            &end,
	}); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteSchedule(context.Background(), &scheduler.DeleteScheduleInput{Name: name})
	})

	if out := get(); !aws.ToTime(out.StartDate).Equal(start) || !aws.ToTime(out.EndDate).Equal(end) {
		t.Errorf("dates = %v, %v, want %v, %v", out.StartDate, out.EndDate, start, end)
	}

	later := end.Add(time.Hour)
	update := &scheduler.UpdateScheduleInput{
		Name:               name,
		ScheduleExpression: aws.String("rate(2 hours)"),
		FlexibleTimeWindow: window,
		Target:             target,
		EndDate:            &later,
	}

	if _, err := client.UpdateSchedule(ctx, update); err != nil {
		t.Fatal(err)
	}

	// An update replaces the schedule, so the start date it leaves out is gone.
	if out := get(); out.StartDate != nil || !aws.ToTime(out.EndDate).Equal(later) {
		t.Errorf("dates after the update = %v, %v, want none, %v", out.StartDate, out.EndDate, later)
	}
}

func TestScheduler_ListSchedules(t *testing.T) {
	client := newSchedulerClient(t)
	ctx := t.Context()

	// Create multiple schedules.
	scheduleNames := []string{"test-list-schedule-1", "test-list-schedule-2"}

	for _, name := range scheduleNames {
		_, err := client.CreateSchedule(ctx, &scheduler.CreateScheduleInput{
			Name:               aws.String(name),
			ScheduleExpression: aws.String("rate(1 hour)"),
			FlexibleTimeWindow: &types.FlexibleTimeWindow{
				Mode: types.FlexibleTimeWindowModeOff,
			},
			Target: &types.Target{
				Arn:     aws.String("arn:aws:sqs:us-east-1:123456789012:my-queue"),
				RoleArn: aws.String("arn:aws:iam::123456789012:role/scheduler-role"),
			},
		})
		if err != nil {
			t.Fatal(err)
		}
	}

	t.Cleanup(func() {
		for _, name := range scheduleNames {
			_, _ = client.DeleteSchedule(context.Background(), &scheduler.DeleteScheduleInput{
				Name: aws.String(name),
			})
		}
	})

	// List schedules.
	listOutput, err := client.ListSchedules(ctx, &scheduler.ListSchedulesInput{})
	if err != nil {
		t.Fatal(err)
	}

	if len(listOutput.Schedules) < 2 {
		t.Errorf("expected at least 2 schedules, got %d", len(listOutput.Schedules))
	}
}

// UpdateSchedule replaces the schedule: what it leaves out goes back to the
// default.
func TestScheduler_UpdateScheduleReplacesEverything(t *testing.T) {
	client := newSchedulerClient(t)
	ctx := t.Context()
	name := aws.String("test-schedule-replace")
	window := &types.FlexibleTimeWindow{Mode: types.FlexibleTimeWindowModeOff}
	target := &types.Target{
		Arn:     aws.String("arn:aws:sqs:us-east-1:123456789012:my-queue"),
		RoleArn: aws.String("arn:aws:iam::123456789012:role/scheduler-role"),
	}

	if _, err := client.CreateSchedule(ctx, &scheduler.CreateScheduleInput{
		Name:                       name,
		ScheduleExpression:         aws.String("rate(1 hour)"),
		ScheduleExpressionTimezone: aws.String("Asia/Tokyo"),
		Description:                aws.String("before"),
		KmsKeyArn:                  aws.String("arn:aws:kms:us-east-1:123456789012:key/before"),
		State:                      types.ScheduleStateDisabled,
		ActionAfterCompletion:      types.ActionAfterCompletionDelete,
		FlexibleTimeWindow:         window,
		Target:                     target,
	}); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteSchedule(context.Background(), &scheduler.DeleteScheduleInput{Name: name})
	})

	if _, err := client.UpdateSchedule(ctx, &scheduler.UpdateScheduleInput{
		Name:               name,
		ScheduleExpression: aws.String("rate(2 hours)"),
		FlexibleTimeWindow: window,
		Target:             target,
	}); err != nil {
		t.Fatal(err)
	}

	out, err := client.GetSchedule(ctx, &scheduler.GetScheduleInput{Name: name})
	if err != nil {
		t.Fatal(err)
	}

	if out.State != types.ScheduleStateEnabled || out.ActionAfterCompletion != types.ActionAfterCompletionNone {
		t.Errorf("state, action = %s, %s, want ENABLED, NONE", out.State, out.ActionAfterCompletion)
	}

	golden.New(t, golden.WithIgnoreFields("Arn", "CreationDate", "LastModificationDate", "ResultMetadata")).Assert(t.Name(), out)
}

// createSchedules creates the groups and, in the first one, a schedule of each
// name, disabled when its name says so.
func createSchedules(t *testing.T, client *scheduler.Client, groups, names []string) {
	t.Helper()

	for _, group := range groups {
		if _, err := client.CreateScheduleGroup(t.Context(), &scheduler.CreateScheduleGroupInput{Name: aws.String(group)}); err != nil {
			t.Fatal(err)
		}

		t.Cleanup(func() {
			_, _ = client.DeleteScheduleGroup(context.Background(), &scheduler.DeleteScheduleGroupInput{Name: aws.String(group)})
		})
	}

	for _, name := range names {
		state := types.ScheduleStateEnabled
		if strings.HasSuffix(name, "disabled") {
			state = types.ScheduleStateDisabled
		}

		if _, err := client.CreateSchedule(t.Context(), &scheduler.CreateScheduleInput{
			Name:               aws.String(name),
			GroupName:          aws.String(groups[0]),
			State:              state,
			ScheduleExpression: aws.String("rate(1 hour)"),
			FlexibleTimeWindow: &types.FlexibleTimeWindow{Mode: types.FlexibleTimeWindowModeOff},
			Target: &types.Target{
				Arn:     aws.String("arn:aws:sqs:us-east-1:123456789012:my-queue"),
				RoleArn: aws.String("arn:aws:iam::123456789012:role/scheduler-role"),
			},
		}); err != nil {
			t.Fatal(err)
		}

		t.Cleanup(func() {
			_, _ = client.DeleteSchedule(context.Background(), &scheduler.DeleteScheduleInput{
				Name: aws.String(name), GroupName: aws.String(groups[0]),
			})
		})
	}
}

func TestScheduler_ScheduleGroupTags(t *testing.T) {
	client := newSchedulerClient(t)
	ctx := t.Context()
	name := aws.String("test-tagged-group")

	created, err := client.CreateScheduleGroup(ctx, &scheduler.CreateScheduleGroupInput{
		Name: name,
		Tags: []types.Tag{{Key: aws.String("env"), Value: aws.String("test")}, {Key: aws.String("team"), Value: aws.String("a")}},
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteScheduleGroup(context.Background(), &scheduler.DeleteScheduleGroupInput{Name: name})
	})

	g := golden.New(t, golden.WithIgnoreFields("ResultMetadata"))
	list := func(assert string) {
		t.Helper()

		out, err := client.ListTagsForResource(ctx, &scheduler.ListTagsForResourceInput{ResourceArn: created.ScheduleGroupArn})
		if err != nil {
			t.Fatal(err)
		}

		g.Assert(t.Name()+assert, out)
	}

	list("_created")

	if _, err := client.TagResource(ctx, &scheduler.TagResourceInput{
		ResourceArn: created.ScheduleGroupArn,
		Tags:        []types.Tag{{Key: aws.String("team"), Value: aws.String("b")}, {Key: aws.String("owner"), Value: aws.String("c")}},
	}); err != nil {
		t.Fatal(err)
	}

	list("_tagged")

	if _, err := client.UntagResource(ctx, &scheduler.UntagResourceInput{
		ResourceArn: created.ScheduleGroupArn,
		TagKeys:     []string{"env", "owner", "absent"},
	}); err != nil {
		t.Fatal(err)
	}

	list("_untagged")

	var notFound *types.ResourceNotFoundException

	_, err = client.ListTagsForResource(ctx, &scheduler.ListTagsForResourceInput{
		ResourceArn: aws.String(aws.ToString(created.ScheduleGroupArn) + "-absent"),
	})
	if !errors.As(err, &notFound) {
		t.Errorf("tags of an unknown group = %v, want ResourceNotFoundException", err)
	}

	// Only schedule groups take tags.
	var invalid *types.ValidationException

	_, err = client.ListTagsForResource(ctx, &scheduler.ListTagsForResourceInput{
		ResourceArn: aws.String("arn:aws:scheduler:us-east-1:000000000000:schedule/default/a"),
	})
	if !errors.As(err, &invalid) {
		t.Errorf("tags of a schedule = %v, want ValidationException", err)
	}
}

// The parameters of an ECS target come back as they were sent.
func TestScheduler_EcsTargetParameters(t *testing.T) {
	client := newSchedulerClient(t)
	ctx := t.Context()
	name := aws.String("test-schedule-ecs")
	target := &types.Target{
		Arn:              aws.String("arn:aws:ecs:us-east-1:123456789012:cluster/my-cluster"),
		RoleArn:          aws.String("arn:aws:iam::123456789012:role/scheduler-role"),
		DeadLetterConfig: &types.DeadLetterConfig{Arn: aws.String("arn:aws:sqs:us-east-1:123456789012:dead")},
		RetryPolicy:      &types.RetryPolicy{MaximumEventAgeInSeconds: aws.Int32(60), MaximumRetryAttempts: aws.Int32(0)},
		EcsParameters:    fullEcsParameters(),
	}

	if _, err := client.CreateSchedule(ctx, &scheduler.CreateScheduleInput{
		Name:               name,
		ScheduleExpression: aws.String("rate(1 hour)"),
		FlexibleTimeWindow: &types.FlexibleTimeWindow{Mode: types.FlexibleTimeWindowModeOff},
		Target:             target,
	}); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteSchedule(context.Background(), &scheduler.DeleteScheduleInput{Name: name})
	})

	out, err := client.GetSchedule(ctx, &scheduler.GetScheduleInput{Name: name})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("CreationDate", "LastModificationDate", "ResultMetadata")).
		Assert(t.Name(), out.Target)
}

func fullEcsParameters() *types.EcsParameters {
	return &types.EcsParameters{
		TaskDefinitionArn: aws.String("arn:aws:ecs:us-east-1:123456789012:task-definition/job:1"),
		TaskCount:         aws.Int32(2),
		PlatformVersion:   aws.String("1.4.0"),
		CapacityProviderStrategy: []types.CapacityProviderStrategyItem{
			{CapacityProvider: aws.String("FARGATE_SPOT"), Base: 1, Weight: 3},
		},
		EnableECSManagedTags: aws.Bool(true),
		EnableExecuteCommand: aws.Bool(false),
		Group:                aws.String("family:job"),
		LaunchType:           types.LaunchTypeFargate,
		NetworkConfiguration: &types.NetworkConfiguration{AwsvpcConfiguration: &types.AwsVpcConfiguration{
			Subnets:        []string{"subnet-1", "subnet-2"},
			SecurityGroups: []string{"sg-1"},
			AssignPublicIp: types.AssignPublicIpDisabled,
		}},
		PlacementConstraints: []types.PlacementConstraint{
			{Type: types.PlacementConstraintTypeMemberOf, Expression: aws.String("attribute:a == b")},
		},
		PlacementStrategy: []types.PlacementStrategy{{Type: types.PlacementStrategyTypeSpread, Field: aws.String("host")}},
		PropagateTags:     types.PropagateTagsTaskDefinition,
		ReferenceId:       aws.String("ref-1"),
		Tags:              []map[string]string{{"Key": "env", "Value": "test"}},
	}
}

// Deleting a group deletes its schedules, and only those.
func TestScheduler_DeleteScheduleGroupDeletesItsSchedules(t *testing.T) {
	client := newSchedulerClient(t)
	ctx := t.Context()
	group := aws.String("test-group-with-schedules")
	createSchedules(t, client, []string{*group}, []string{"gone-a", "gone-b"})

	if _, err := client.DeleteScheduleGroup(ctx, &scheduler.DeleteScheduleGroupInput{Name: group}); err != nil {
		t.Fatal(err)
	}

	var notFound *types.ResourceNotFoundException

	_, err := client.GetSchedule(ctx, &scheduler.GetScheduleInput{Name: aws.String("gone-a"), GroupName: group})
	if !errors.As(err, &notFound) {
		t.Errorf("GetSchedule of a deleted group = %v, want ResourceNotFoundException", err)
	}

	// A new group of the same name starts empty.
	createSchedules(t, client, []string{*group}, nil)

	out, err := client.ListSchedules(ctx, &scheduler.ListSchedulesInput{GroupName: group})
	if err != nil {
		t.Fatal(err)
	}

	if len(out.Schedules) != 0 {
		t.Errorf("schedules of the new group = %d, want none", len(out.Schedules))
	}

	var invalid *types.ValidationException

	_, err = client.DeleteScheduleGroup(ctx, &scheduler.DeleteScheduleGroupInput{Name: aws.String("default")})
	if !errors.As(err, &invalid) {
		t.Errorf("DeleteScheduleGroup of default = %v, want ValidationException", err)
	}
}

func TestScheduler_ListSchedulesFiltersAndPages(t *testing.T) {
	client := newSchedulerClient(t)
	ctx := t.Context()
	group := aws.String("test-filter-group")
	createSchedules(t, client, []string{*group}, []string{"filter-a", "filter-b-disabled", "filter-c", "other"})

	g := golden.New(t, golden.WithIgnoreFields("Arn", "CreationDate", "LastModificationDate", "NextToken", "ResultMetadata"))
	list := func(assert string, input *scheduler.ListSchedulesInput) *string {
		t.Helper()

		out, err := client.ListSchedules(ctx, input)
		if err != nil {
			t.Fatal(err)
		}

		g.Assert(t.Name()+assert, out)

		return out.NextToken
	}

	input := &scheduler.ListSchedulesInput{GroupName: group, NamePrefix: aws.String("filter-"), MaxResults: aws.Int32(2)}
	input.NextToken = list("_page1", input)

	if input.NextToken == nil {
		t.Fatal("first page has no NextToken")
	}

	if next := list("_page2", input); next != nil {
		t.Errorf("last page has NextToken %q", *next)
	}

	list("_disabled", &scheduler.ListSchedulesInput{GroupName: group, State: types.ScheduleStateDisabled})

	_, err := client.ListSchedules(ctx, &scheduler.ListSchedulesInput{GroupName: aws.String("no-such-group")})

	var notFound *types.ResourceNotFoundException
	if !errors.As(err, &notFound) {
		t.Errorf("list of an unknown group = %v, want ResourceNotFoundException", err)
	}

	_, err = client.ListSchedules(ctx, &scheduler.ListSchedulesInput{MaxResults: aws.Int32(101)})

	var invalid *types.ValidationException
	if !errors.As(err, &invalid) {
		t.Errorf("list of 101 schedules = %v, want ValidationException", err)
	}
}

func TestScheduler_ListScheduleGroupsFiltersAndPages(t *testing.T) {
	client := newSchedulerClient(t)
	ctx := t.Context()
	createSchedules(t, client, []string{"test-page-group-1", "test-page-group-2"}, nil)

	g := golden.New(t, golden.WithIgnoreFields("Arn", "CreationDate", "LastModificationDate", "NextToken", "ResultMetadata"))
	input := &scheduler.ListScheduleGroupsInput{NamePrefix: aws.String("test-page-group-"), MaxResults: aws.Int32(1)}

	first, err := client.ListScheduleGroups(ctx, input)
	if err != nil {
		t.Fatal(err)
	}

	g.Assert(t.Name()+"_page1", first)

	if first.NextToken == nil {
		t.Fatal("first page has no NextToken")
	}

	input.NextToken = first.NextToken

	second, err := client.ListScheduleGroups(ctx, input)
	if err != nil {
		t.Fatal(err)
	}

	g.Assert(t.Name()+"_page2", second)

	if second.NextToken != nil {
		t.Errorf("last page has NextToken %q", *second.NextToken)
	}
}

func TestScheduler_CreateAndDeleteScheduleGroup(t *testing.T) {
	client := newSchedulerClient(t)
	ctx := t.Context()

	groupName := "test-schedule-group"

	// Create schedule group.
	createOutput, err := client.CreateScheduleGroup(ctx, &scheduler.CreateScheduleGroupInput{
		Name: aws.String(groupName),
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ScheduleGroupArn", "ResultMetadata")).Assert(t.Name()+"_create", createOutput)

	t.Cleanup(func() {
		_, _ = client.DeleteScheduleGroup(context.Background(), &scheduler.DeleteScheduleGroupInput{
			Name: aws.String(groupName),
		})
	})

	// Get schedule group.
	getOutput, err := client.GetScheduleGroup(ctx, &scheduler.GetScheduleGroupInput{
		Name: aws.String(groupName),
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("Arn", "CreationDate", "LastModificationDate", "ResultMetadata")).Assert(t.Name()+"_get", getOutput)

	// Delete schedule group.
	_, err = client.DeleteScheduleGroup(context.Background(), &scheduler.DeleteScheduleGroupInput{
		Name: aws.String(groupName),
	})
	if err != nil {
		t.Fatal(err)
	}

	// Verify schedule group is deleted.
	_, err = client.GetScheduleGroup(ctx, &scheduler.GetScheduleGroupInput{
		Name: aws.String(groupName),
	})
	if err == nil {
		t.Error("expected error")
	}
}

func TestScheduler_ListScheduleGroups(t *testing.T) {
	client := newSchedulerClient(t)
	ctx := t.Context()

	// List schedule groups (should include default group).
	listOutput, err := client.ListScheduleGroups(ctx, &scheduler.ListScheduleGroupsInput{})
	if err != nil {
		t.Fatal(err)
	}

	if len(listOutput.ScheduleGroups) < 1 {
		t.Errorf("expected at least 1 schedule group, got %d", len(listOutput.ScheduleGroups))
	}

	// Check that default group exists.
	found := false

	for _, group := range listOutput.ScheduleGroups {
		if *group.Name == "default" {
			found = true

			break
		}
	}

	if !found {
		t.Error("default schedule group should exist")
	}
}

func TestScheduler_ScheduleWithGroup(t *testing.T) {
	client := newSchedulerClient(t)
	ctx := t.Context()

	groupName := "test-schedule-group-with-schedule"
	scheduleName := "test-schedule-in-group"

	// Create schedule group.
	_, err := client.CreateScheduleGroup(ctx, &scheduler.CreateScheduleGroupInput{
		Name: aws.String(groupName),
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteSchedule(context.Background(), &scheduler.DeleteScheduleInput{
			Name:      aws.String(scheduleName),
			GroupName: aws.String(groupName),
		})
		_, _ = client.DeleteScheduleGroup(context.Background(), &scheduler.DeleteScheduleGroupInput{
			Name: aws.String(groupName),
		})
	})

	// Create schedule in the group.
	_, err = client.CreateSchedule(ctx, &scheduler.CreateScheduleInput{
		Name:               aws.String(scheduleName),
		GroupName:          aws.String(groupName),
		ScheduleExpression: aws.String("rate(1 hour)"),
		FlexibleTimeWindow: &types.FlexibleTimeWindow{
			Mode: types.FlexibleTimeWindowModeOff,
		},
		Target: &types.Target{
			Arn:     aws.String("arn:aws:sqs:us-east-1:123456789012:my-queue"),
			RoleArn: aws.String("arn:aws:iam::123456789012:role/scheduler-role"),
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Get schedule with group name.
	getOutput, err := client.GetSchedule(ctx, &scheduler.GetScheduleInput{
		Name:      aws.String(scheduleName),
		GroupName: aws.String(groupName),
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("Arn", "CreationDate", "LastModificationDate", "ResultMetadata")).Assert(t.Name(), getOutput)
}

func TestScheduler_ScheduleNotFound(t *testing.T) {
	client := newSchedulerClient(t)
	ctx := t.Context()

	// Get non-existent schedule.
	_, err := client.GetSchedule(ctx, &scheduler.GetScheduleInput{
		Name: aws.String("non-existent-schedule"),
	})
	if err == nil {
		t.Error("expected error")
	}

	// Delete non-existent schedule.
	_, err = client.DeleteSchedule(context.Background(), &scheduler.DeleteScheduleInput{
		Name: aws.String("non-existent-schedule"),
	})
	if err == nil {
		t.Error("expected error")
	}
}

func TestScheduler_ScheduleGroupNotFound(t *testing.T) {
	client := newSchedulerClient(t)
	ctx := t.Context()

	// Get non-existent schedule group.
	_, err := client.GetScheduleGroup(ctx, &scheduler.GetScheduleGroupInput{
		Name: aws.String("non-existent-group"),
	})
	if err == nil {
		t.Error("expected error")
	}

	// Delete non-existent schedule group.
	_, err = client.DeleteScheduleGroup(context.Background(), &scheduler.DeleteScheduleGroupInput{
		Name: aws.String("non-existent-group"),
	})
	if err == nil {
		t.Error("expected error")
	}
}
