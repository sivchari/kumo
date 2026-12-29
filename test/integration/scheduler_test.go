//go:build integration

package integration

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awshttp "github.com/aws/aws-sdk-go-v2/aws/transport/http"
	"github.com/aws/aws-sdk-go-v2/service/scheduler"
	"github.com/aws/aws-sdk-go-v2/service/scheduler/types"
	"github.com/aws/smithy-go"
	"github.com/sivchari/golden"
)

func newSchedulerClient(t *testing.T) *scheduler.Client {
	t.Helper()

	return scheduler.NewFromConfig(awsConfig(t), func(o *scheduler.Options) {
		o.BaseEndpoint = aws.String(testEndpoint())
	})
}

func schedulerTarget() *types.Target {
	return &types.Target{
		Arn:     aws.String("arn:aws:sqs:us-east-1:123456789012:my-queue"),
		RoleArn: aws.String("arn:aws:iam::123456789012:role/scheduler-role"),
	}
}

// assertRecent fails the test unless every date is between since and now.
func assertRecent(t *testing.T, since time.Time, dates ...*time.Time) {
	t.Helper()

	for _, date := range dates {
		if at := aws.ToTime(date); at.Before(since) || at.After(time.Now()) {
			t.Errorf("date = %s, want one since %s", at, since)
		}
	}
}

// TestScheduler_Schedule verifies what a schedule reads back as, and that
// UpdateSchedule replaces it: what it leaves out goes back to the default.
func TestScheduler_Schedule(t *testing.T) {
	client := newSchedulerClient(t)
	ctx := t.Context()
	group := aws.String("test-read-back-group")
	createSchedules(t, client, []string{*group}, nil)

	// Every kind of character a name may have.
	name := aws.String("Test_schedule.read-back")
	window := &types.FlexibleTimeWindow{
		Mode: types.FlexibleTimeWindowModeFlexible, MaximumWindowInMinutes: aws.Int32(15),
	}
	// The dates have second precision.
	before := time.Now().Truncate(time.Second)
	g := golden.New(t, golden.WithIgnoreFields("CreationDate", "LastModificationDate", "ResultMetadata"))
	get := func(assert string) {
		t.Helper()

		out, err := client.GetSchedule(ctx, &scheduler.GetScheduleInput{Name: name, GroupName: group})
		if err != nil {
			t.Fatal(err)
		}

		g.Assert(t.Name()+assert, out)
		assertRecent(t, before, out.CreationDate, out.LastModificationDate)
	}

	input := &scheduler.CreateScheduleInput{
		Name:                       name,
		GroupName:                  group,
		Description:                aws.String("orders"),
		ScheduleExpression:         aws.String("rate(1 hour)"),
		ScheduleExpressionTimezone: aws.String("Asia/Tokyo"),
		State:                      types.ScheduleStateDisabled,
		ActionAfterCompletion:      types.ActionAfterCompletionDelete,
		KmsKeyArn:                  aws.String("arn:aws:kms:us-east-1:123456789012:key/orders"),
		FlexibleTimeWindow:         window,
		Target:                     schedulerTarget(),
	}

	created, err := client.CreateSchedule(ctx, input)
	if err != nil {
		t.Fatal(err)
	}

	g.Assert(t.Name()+"_create", created)
	get("_get")

	listed, err := client.ListSchedules(ctx, &scheduler.ListSchedulesInput{GroupName: group})
	if err != nil {
		t.Fatal(err)
	}

	g.Assert(t.Name()+"_list", listed)

	for _, summary := range listed.Schedules {
		assertRecent(t, before, summary.CreationDate, summary.LastModificationDate)
	}

	target := schedulerTarget()
	target.Arn = aws.String("arn:aws:sqs:us-east-1:123456789012:other-queue")

	updated, err := client.UpdateSchedule(ctx, &scheduler.UpdateScheduleInput{
		Name:               name,
		GroupName:          group,
		ScheduleExpression: aws.String("rate(2 hours)"),
		FlexibleTimeWindow: &types.FlexibleTimeWindow{Mode: types.FlexibleTimeWindowModeOff},
		Target:             target,
	})
	if err != nil {
		t.Fatal(err)
	}

	g.Assert(t.Name()+"_update", updated)
	get("_updated")

	if _, err := client.DeleteSchedule(ctx, &scheduler.DeleteScheduleInput{Name: name, GroupName: group}); err != nil {
		t.Fatal(err)
	}

	_, err = client.GetSchedule(ctx, &scheduler.GetScheduleInput{Name: name, GroupName: group})
	assertAPIErrorCode(t, err, "ResourceNotFoundException")
}

// TestScheduler_InvalidSchedule verifies that CreateSchedule and UpdateSchedule
// refuse the values the API refuses.
func TestScheduler_InvalidSchedule(t *testing.T) {
	client := newSchedulerClient(t)
	ctx := t.Context()
	valid := func(name string) *scheduler.CreateScheduleInput {
		return &scheduler.CreateScheduleInput{
			Name:               aws.String(name),
			ScheduleExpression: aws.String("rate(1 hour)"),
			FlexibleTimeWindow: &types.FlexibleTimeWindow{Mode: types.FlexibleTimeWindowModeOff},
			Target:             schedulerTarget(),
		}
	}

	for name, change := range map[string]func(*scheduler.CreateScheduleInput){
		"expression":     func(in *scheduler.CreateScheduleInput) { in.ScheduleExpression = aws.String("every hour") },
		"crontab line":   func(in *scheduler.CreateScheduleInput) { in.ScheduleExpression = aws.String("cron(0 12 * * *)") },
		"time zone":      func(in *scheduler.CreateScheduleInput) { in.ScheduleExpressionTimezone = aws.String("Mars/Olympus") },
		"host time zone": func(in *scheduler.CreateScheduleInput) { in.ScheduleExpressionTimezone = aws.String("Local") },
		"state":          func(in *scheduler.CreateScheduleInput) { in.State = "PAUSED" },
		"completion":     func(in *scheduler.CreateScheduleInput) { in.ActionAfterCompletion = "KEEP" },
		"description":    func(in *scheduler.CreateScheduleInput) { in.Description = aws.String(strings.Repeat("a", 513)) },
		"client token":   func(in *scheduler.CreateScheduleInput) { in.ClientToken = aws.String("not a token") },
		"window mode":    func(in *scheduler.CreateScheduleInput) { in.FlexibleTimeWindow.Mode = "SOMETIMES" },
		"window too long": func(in *scheduler.CreateScheduleInput) {
			in.FlexibleTimeWindow.MaximumWindowInMinutes = aws.Int32(1441)
		},
		"target ARN": func(in *scheduler.CreateScheduleInput) { in.Target.Arn = aws.String("") },
		"role ARN":   func(in *scheduler.CreateScheduleInput) { in.Target.RoleArn = aws.String("scheduler-role") },
		"retry attempts": func(in *scheduler.CreateScheduleInput) {
			in.Target.RetryPolicy = &types.RetryPolicy{MaximumRetryAttempts: aws.Int32(186)}
		},
		"event age": func(in *scheduler.CreateScheduleInput) {
			in.Target.RetryPolicy = &types.RetryPolicy{MaximumEventAgeInSeconds: aws.Int32(59)}
		},
	} {
		t.Run(name, func(t *testing.T) {
			// A name per case, so that a case that is accepted leaves the others alone.
			input := valid("test-schedule-invalid-" + uniqueSuffix())
			change(input)

			_, err := client.CreateSchedule(ctx, input)
			assertAPIErrorCode(t, err, "ValidationException")
		})
	}

	name := "test-schedule-valid-" + uniqueSuffix()
	input := valid(name)
	input.ScheduleExpression = aws.String("cron(30 8 ? * MON-FRI *)")
	input.ScheduleExpressionTimezone = aws.String("America/New_York")

	if _, err := client.CreateSchedule(ctx, input); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteSchedule(context.Background(), &scheduler.DeleteScheduleInput{Name: aws.String(name)})
	})

	update := &scheduler.UpdateScheduleInput{
		Name:               input.Name,
		ScheduleExpression: aws.String("at(2030-01-02T03:04:05)"),
		FlexibleTimeWindow: input.FlexibleTimeWindow,
		Target:             input.Target,
	}
	if _, err := client.UpdateSchedule(ctx, update); err != nil {
		t.Fatal(err)
	}

	update.ScheduleExpression = aws.String("at(tomorrow)")
	_, err := client.UpdateSchedule(ctx, update)
	assertAPIErrorCode(t, err, "ValidationException")
}

// TestScheduler_ClientToken verifies that a request repeated with its client
// token is answered like the first one, and that no other request is.
func TestScheduler_ClientToken(t *testing.T) {
	client := newSchedulerClient(t)
	ctx := t.Context()
	suffix := uniqueSuffix()
	group := &scheduler.CreateScheduleGroupInput{
		Name: aws.String("test-token-group-" + suffix), ClientToken: aws.String("group-token"),
	}
	schedule := &scheduler.CreateScheduleInput{
		Name:               aws.String("test-token-schedule-" + suffix),
		GroupName:          group.Name,
		ClientToken:        aws.String("schedule-token"),
		ScheduleExpression: aws.String("rate(1 hour)"),
		FlexibleTimeWindow: &types.FlexibleTimeWindow{Mode: types.FlexibleTimeWindowModeOff},
		Target:             schedulerTarget(),
	}
	createGroup := func() (string, error) {
		out, err := client.CreateScheduleGroup(ctx, group)
		if err != nil {
			return "", err
		}

		return aws.ToString(out.ScheduleGroupArn), nil
	}
	createSchedule := func() (string, error) {
		out, err := client.CreateSchedule(ctx, schedule)
		if err != nil {
			return "", err
		}

		return aws.ToString(out.ScheduleArn), nil
	}

	t.Cleanup(func() {
		_, _ = client.DeleteScheduleGroup(context.Background(), &scheduler.DeleteScheduleGroupInput{Name: group.Name})
	})

	for _, create := range []func() (string, error){createGroup, createSchedule} {
		first, err := create()
		if err != nil {
			t.Fatal(err)
		}

		if again, err := create(); err != nil || again != first {
			t.Errorf("repeated request = %q, %v, want %q", again, err, first)
		}
	}

	schedule.ScheduleExpression = aws.String("rate(2 hours)")
	_, err := createSchedule()
	assertAPIErrorCode(t, err, "ConflictException")

	schedule.ScheduleExpression = aws.String("rate(1 hour)")
	schedule.ClientToken, group.ClientToken = aws.String("another-token"), aws.String("another-token")

	for _, create := range []func() (string, error){createGroup, createSchedule} {
		_, err := create()
		assertAPIErrorCode(t, err, "ConflictException")
	}
}

// TestScheduler_ScheduleDefaults verifies what a schedule gets for the settings
// it is created without.
func TestScheduler_ScheduleDefaults(t *testing.T) {
	client := newSchedulerClient(t)
	name := aws.String("test-schedule-defaults")

	if _, err := client.CreateSchedule(t.Context(), &scheduler.CreateScheduleInput{
		Name:               name,
		ScheduleExpression: aws.String("rate(1 hour)"),
		FlexibleTimeWindow: &types.FlexibleTimeWindow{Mode: types.FlexibleTimeWindowModeOff},
		Target:             schedulerTarget(),
	}); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteSchedule(context.Background(), &scheduler.DeleteScheduleInput{Name: name})
	})

	out, err := client.GetSchedule(t.Context(), &scheduler.GetScheduleInput{Name: name})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("CreationDate", "LastModificationDate", "ResultMetadata")).Assert(t.Name(), out)
}

// The API carries StartDate and EndDate as seconds since the epoch, both ways.
func TestScheduler_StartAndEndDate(t *testing.T) {
	client := newSchedulerClient(t)
	ctx := t.Context()
	name := aws.String("test-schedule-dates-" + uniqueSuffix())
	window := &types.FlexibleTimeWindow{Mode: types.FlexibleTimeWindowModeOff}
	target := schedulerTarget()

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

		// Deleting the group deletes the schedule.
		if _, err := client.CreateSchedule(t.Context(), &scheduler.CreateScheduleInput{
			Name:               aws.String(name),
			GroupName:          aws.String(groups[0]),
			State:              state,
			ScheduleExpression: aws.String("rate(1 hour)"),
			FlexibleTimeWindow: &types.FlexibleTimeWindow{Mode: types.FlexibleTimeWindowModeOff},
			Target:             schedulerTarget(),
		}); err != nil {
			t.Fatal(err)
		}
	}
}

// TestScheduler_ScheduleGroup verifies what a schedule group reads back as, and
// that a deleted group is gone.
func TestScheduler_ScheduleGroup(t *testing.T) {
	client := newSchedulerClient(t)
	ctx := t.Context()
	name := aws.String("test-read-back-schedule-group")
	before := time.Now().Truncate(time.Second)
	g := golden.New(t, golden.WithIgnoreFields("CreationDate", "LastModificationDate", "ResultMetadata"))

	created, err := client.CreateScheduleGroup(ctx, &scheduler.CreateScheduleGroupInput{Name: name})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteScheduleGroup(context.Background(), &scheduler.DeleteScheduleGroupInput{Name: name})
	})

	g.Assert(t.Name()+"_create", created)

	out, err := client.GetScheduleGroup(ctx, &scheduler.GetScheduleGroupInput{Name: name})
	if err != nil {
		t.Fatal(err)
	}

	g.Assert(t.Name()+"_get", out)
	assertRecent(t, before, out.CreationDate, out.LastModificationDate)

	listed, err := client.ListScheduleGroups(ctx, &scheduler.ListScheduleGroupsInput{NamePrefix: name})
	if err != nil {
		t.Fatal(err)
	}

	g.Assert(t.Name()+"_list", listed)

	for _, summary := range listed.ScheduleGroups {
		assertRecent(t, before, summary.CreationDate, summary.LastModificationDate)
	}

	if _, err := client.DeleteScheduleGroup(ctx, &scheduler.DeleteScheduleGroupInput{Name: name}); err != nil {
		t.Fatal(err)
	}

	_, err = client.GetScheduleGroup(ctx, &scheduler.GetScheduleGroupInput{Name: name})
	assertAPIErrorCode(t, err, "ResourceNotFoundException")
}

// TestScheduler_Errors verifies the error code and status of the requests that
// kumo refuses.
func TestScheduler_Errors(t *testing.T) {
	client := newSchedulerClient(t)
	ctx := t.Context()
	group := aws.String("test-errors-group")
	createSchedules(t, client, []string{*group}, []string{"existing"})

	missing := aws.String("test-errors-missing")
	window := &types.FlexibleTimeWindow{Mode: types.FlexibleTimeWindowModeOff}
	createSchedule := func(name string, group *string) func() error {
		return func() error {
			_, err := client.CreateSchedule(ctx, &scheduler.CreateScheduleInput{
				Name: aws.String(name), GroupName: group, ScheduleExpression: aws.String("rate(1 hour)"),
				FlexibleTimeWindow: window, Target: schedulerTarget(),
			})

			return err
		}
	}
	createGroup := func(name string) func() error {
		return func() error {
			_, err := client.CreateScheduleGroup(ctx, &scheduler.CreateScheduleGroupInput{Name: aws.String(name)})

			return err
		}
	}
	list := func(input scheduler.ListSchedulesInput) func() error {
		return func() error {
			_, err := client.ListSchedules(ctx, &input)

			return err
		}
	}

	tests := []struct {
		name   string
		status int
		code   string
		call   func() error
	}{
		{"get_missing_schedule", http.StatusNotFound, "ResourceNotFoundException", func() error {
			_, err := client.GetSchedule(ctx, &scheduler.GetScheduleInput{Name: missing})

			return err
		}},
		{"update_missing_schedule", http.StatusNotFound, "ResourceNotFoundException", func() error {
			_, err := client.UpdateSchedule(ctx, &scheduler.UpdateScheduleInput{
				Name: missing, ScheduleExpression: aws.String("rate(1 hour)"),
				FlexibleTimeWindow: window, Target: schedulerTarget(),
			})

			return err
		}},
		{"delete_missing_schedule", http.StatusNotFound, "ResourceNotFoundException", func() error {
			_, err := client.DeleteSchedule(ctx, &scheduler.DeleteScheduleInput{Name: missing})

			return err
		}},
		{"create_existing_schedule", http.StatusConflict, "ConflictException", createSchedule("existing", group)},
		{"create_in_missing_group", http.StatusNotFound, "ResourceNotFoundException", createSchedule("existing", missing)},
		{"schedule_name_too_long", http.StatusBadRequest, "ValidationException", createSchedule(strings.Repeat("a", 65), group)},
		{"schedule_name_with_space", http.StatusBadRequest, "ValidationException", createSchedule("a b", group)},
		{"get_missing_group", http.StatusNotFound, "ResourceNotFoundException", func() error {
			_, err := client.GetScheduleGroup(ctx, &scheduler.GetScheduleGroupInput{Name: missing})

			return err
		}},
		{"delete_missing_group", http.StatusNotFound, "ResourceNotFoundException", func() error {
			_, err := client.DeleteScheduleGroup(ctx, &scheduler.DeleteScheduleGroupInput{Name: missing})

			return err
		}},
		{"create_existing_group", http.StatusConflict, "ConflictException", createGroup(*group)},
		{"group_name_with_space", http.StatusBadRequest, "ValidationException", createGroup("a b")},
		{"list_unknown_group", http.StatusNotFound, "ResourceNotFoundException", list(scheduler.ListSchedulesInput{GroupName: missing})},
		{"list_of_0", http.StatusBadRequest, "ValidationException", list(scheduler.ListSchedulesInput{MaxResults: aws.Int32(0)})},
		{"list_of_101", http.StatusBadRequest, "ValidationException", list(scheduler.ListSchedulesInput{MaxResults: aws.Int32(101)})},
		{"list_empty_token", http.StatusBadRequest, "ValidationException", list(scheduler.ListSchedulesInput{NextToken: aws.String("")})},
		{"list_invalid_prefix", http.StatusBadRequest, "ValidationException", list(scheduler.ListSchedulesInput{NamePrefix: aws.String("a b")})},
		{"list_invalid_state", http.StatusBadRequest, "ValidationException", list(scheduler.ListSchedulesInput{State: "PAUSED"})},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.call()

			var (
				apiErr   smithy.APIError
				response *awshttp.ResponseError
			)

			if !errors.As(err, &apiErr) || !errors.As(err, &response) {
				t.Fatalf("error = %v, want an API error", err)
			}

			if apiErr.ErrorCode() != tt.code || response.HTTPStatusCode() != tt.status || apiErr.ErrorMessage() == "" {
				t.Errorf("error = %d %s %q, want %d %s with a message",
					response.HTTPStatusCode(), apiErr.ErrorCode(), apiErr.ErrorMessage(), tt.status, tt.code)
			}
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

	tags := []types.Tag{{Key: aws.String("team"), Value: aws.String("b")}, {Key: aws.String("owner"), Value: aws.String("c")}}
	if _, err := client.TagResource(ctx, &scheduler.TagResourceInput{ResourceArn: created.ScheduleGroupArn, Tags: tags}); err != nil {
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

	_, err = client.ListTagsForResource(ctx, &scheduler.ListTagsForResourceInput{
		ResourceArn: aws.String(aws.ToString(created.ScheduleGroupArn) + "-absent"),
	})
	assertAPIErrorCode(t, err, "ResourceNotFoundException")

	// Only schedule groups take tags.
	_, err = client.TagResource(ctx, &scheduler.TagResourceInput{
		ResourceArn: aws.String("arn:aws:scheduler:us-east-1:000000000000:schedule/test-tagged-group/any"),
		Tags:        tags,
	})
	assertAPIErrorCode(t, err, "ValidationException")
}

// TestScheduler_TargetParameters verifies that the parameters of each kind of
// target come back as they were sent.
func TestScheduler_TargetParameters(t *testing.T) {
	client := newSchedulerClient(t)

	tests := []struct {
		name   string
		target types.Target
	}{
		{name: "ecs", target: types.Target{
			DeadLetterConfig: &types.DeadLetterConfig{Arn: aws.String("arn:aws:sqs:us-east-1:123456789012:dead")},
			RetryPolicy:      &types.RetryPolicy{MaximumEventAgeInSeconds: aws.Int32(60), MaximumRetryAttempts: aws.Int32(0)},
			EcsParameters:    fullEcsParameters(),
		}},
		{name: "input_and_sqs", target: types.Target{
			Input:         aws.String(`{"a":1}`),
			SqsParameters: &types.SqsParameters{MessageGroupId: aws.String("orders")},
		}},
		{name: "eventbridge", target: types.Target{
			EventBridgeParameters: &types.EventBridgeParameters{DetailType: aws.String("Order"), Source: aws.String("orders")},
		}},
		{name: "kinesis", target: types.Target{
			KinesisParameters: &types.KinesisParameters{PartitionKey: aws.String("orders")},
		}},
		{name: "sagemaker", target: types.Target{
			SageMakerPipelineParameters: &types.SageMakerPipelineParameters{
				PipelineParameterList: []types.SageMakerPipelineParameter{{Name: aws.String("day"), Value: aws.String("1")}},
			},
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			name := aws.String("test-schedule-target-" + strings.ReplaceAll(tt.name, "_", "-"))
			target := tt.target
			target.Arn = schedulerTarget().Arn
			target.RoleArn = schedulerTarget().RoleArn

			if _, err := client.CreateSchedule(t.Context(), &scheduler.CreateScheduleInput{
				Name:               name,
				ScheduleExpression: aws.String("rate(1 hour)"),
				FlexibleTimeWindow: &types.FlexibleTimeWindow{Mode: types.FlexibleTimeWindowModeOff},
				Target:             &target,
			}); err != nil {
				t.Fatal(err)
			}

			t.Cleanup(func() {
				_, _ = client.DeleteSchedule(context.Background(), &scheduler.DeleteScheduleInput{Name: name})
			})

			out, err := client.GetSchedule(t.Context(), &scheduler.GetScheduleInput{Name: name})
			if err != nil {
				t.Fatal(err)
			}

			golden.New(t).Assert(t.Name(), out.Target)
		})
	}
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
	createSchedules(t, client, []string{"test-group-left-alone"}, []string{"kept"})

	if _, err := client.DeleteScheduleGroup(ctx, &scheduler.DeleteScheduleGroupInput{Name: group}); err != nil {
		t.Fatal(err)
	}

	_, err := client.GetSchedule(ctx, &scheduler.GetScheduleInput{Name: aws.String("gone-a"), GroupName: group})
	assertAPIErrorCode(t, err, "ResourceNotFoundException")

	kept := &scheduler.GetScheduleInput{Name: aws.String("kept"), GroupName: aws.String("test-group-left-alone")}
	if _, err := client.GetSchedule(ctx, kept); err != nil {
		t.Errorf("GetSchedule of another group = %v, want it kept", err)
	}

	_, err = client.DeleteScheduleGroup(ctx, &scheduler.DeleteScheduleGroupInput{Name: aws.String("default")})
	assertAPIErrorCode(t, err, "ValidationException")
}

func TestScheduler_ListSchedulesFiltersAndPages(t *testing.T) {
	client := newSchedulerClient(t)
	ctx := t.Context()
	group := aws.String("test-filter-group")
	createSchedules(t, client, []string{*group}, []string{"filter-a", "filter-b-disabled", "filter-c", "other"})
	// A name that three groups have.
	createSchedules(t, client, []string{"test-filter-group-2"}, []string{"filter-a"})
	createSchedules(t, client, []string{"test-filter-group-3"}, []string{"filter-a"})

	g := golden.New(t, golden.WithIgnoreFields("CreationDate", "LastModificationDate", "NextToken", "ResultMetadata"))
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
	token := list("_page1", input)

	if token == nil {
		t.Fatal("first page has no NextToken")
	}

	// 100 is the largest page there is.
	list("_disabled", &scheduler.ListSchedulesInput{GroupName: group, State: types.ScheduleStateDisabled, MaxResults: aws.Int32(100)})

	// A token is only good for the listing that returned it.
	for _, other := range []scheduler.ListSchedulesInput{
		{GroupName: group, NamePrefix: aws.String("filter-"), State: types.ScheduleStateEnabled},
		{GroupName: group, NamePrefix: aws.String("other")},
	} {
		other.NextToken = token
		_, err := client.ListSchedules(ctx, &other)
		assertAPIErrorCode(t, err, "ValidationException")
	}

	// The next page does not depend on the schedule the token was issued at.
	if _, err := client.DeleteSchedule(ctx, &scheduler.DeleteScheduleInput{
		Name: aws.String("filter-b-disabled"), GroupName: group,
	}); err != nil {
		t.Fatal(err)
	}

	input.NextToken = token
	if next := list("_page2", input); next != nil {
		t.Errorf("last page has NextToken %q", *next)
	}

	// Without a group, each schedule is listed once, in a stable order, also
	// those of the same name.
	var arns []string

	across := &scheduler.ListSchedulesInput{NamePrefix: aws.String("filter-"), MaxResults: aws.Int32(1)}

	for range 6 {
		out, err := client.ListSchedules(ctx, across)
		if err != nil {
			t.Fatal(err)
		}

		for _, summary := range out.Schedules {
			arns = append(arns, aws.ToString(summary.Arn))
		}

		if across.NextToken = out.NextToken; across.NextToken == nil {
			break
		}
	}

	if across.NextToken != nil {
		t.Error("the listing across groups does not end")
	}

	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name()+"_acrossGroups", arns)
}

func TestScheduler_ListScheduleGroupsFiltersAndPages(t *testing.T) {
	client := newSchedulerClient(t)
	ctx := t.Context()
	createSchedules(t, client, []string{"test-page-group-1", "test-page-group-2"}, nil)

	g := golden.New(t, golden.WithIgnoreFields("CreationDate", "LastModificationDate", "NextToken", "ResultMetadata"))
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

	_, err = client.ListScheduleGroups(ctx, &scheduler.ListScheduleGroupsInput{
		NamePrefix: aws.String("test-page-"), NextToken: first.NextToken,
	})
	assertAPIErrorCode(t, err, "ValidationException")
}
