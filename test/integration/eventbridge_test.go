//go:build integration

package integration

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awshttp "github.com/aws/aws-sdk-go-v2/aws/transport/http"
	"github.com/aws/aws-sdk-go-v2/service/eventbridge"
	"github.com/aws/aws-sdk-go-v2/service/eventbridge/types"
	"github.com/aws/smithy-go"
	"github.com/sivchari/golden"
)

func newEventBridgeClient(t *testing.T) *eventbridge.Client {
	t.Helper()

	return eventbridge.NewFromConfig(awsConfig(t), func(o *eventbridge.Options) {
		o.BaseEndpoint = aws.String(testEndpoint())
	})
}

// createEventBus creates a bus that is deleted when the test ends.
func createEventBus(t *testing.T, client *eventbridge.Client, input *eventbridge.CreateEventBusInput) *eventbridge.CreateEventBusOutput {
	t.Helper()

	out, err := client.CreateEventBus(t.Context(), input)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteEventBus(context.Background(), &eventbridge.DeleteEventBusInput{Name: input.Name})
	})

	return out
}

// TestEventBridge_EventBus verifies what a bus reads back as, and that deleting
// it deletes its rules and their targets.
func TestEventBridge_EventBus(t *testing.T) {
	client := newEventBridgeClient(t)
	ctx := t.Context()
	// The lookalike has the name of the bus inside its own, not at the start.
	name := aws.String("eb-read-back-bus")
	createEventBus(t, client, &eventbridge.CreateEventBusInput{Name: aws.String("not-" + *name)})

	g := golden.New(t, golden.WithIgnoreFields("CreationTime", "LastModifiedTime", "ResultMetadata"))
	g.Assert(t.Name()+"_create", createEventBus(t, client, &eventbridge.CreateEventBusInput{
		Name: name, Description: aws.String("orders"),
	}))

	described, err := client.DescribeEventBus(ctx, &eventbridge.DescribeEventBusInput{Name: name})
	if err != nil {
		t.Fatal(err)
	}

	g.Assert(t.Name()+"_describe", described)

	listed, err := client.ListEventBuses(ctx, &eventbridge.ListEventBusesInput{NamePrefix: name})
	if err != nil {
		t.Fatal(err)
	}

	g.Assert(t.Name()+"_list", listed)

	defaultBus, err := client.DescribeEventBus(ctx, &eventbridge.DescribeEventBusInput{})
	if err != nil {
		t.Fatal(err)
	}

	g.Assert(t.Name()+"_default", defaultBus)

	rule := &eventbridge.PutRuleInput{
		Name: aws.String("rule"), EventBusName: name, EventPattern: aws.String(`{"source":["eb.bus"]}`),
	}
	if _, err := client.PutRule(ctx, rule); err != nil {
		t.Fatal(err)
	}

	if _, err := client.PutTargets(ctx, &eventbridge.PutTargetsInput{
		Rule: rule.Name, EventBusName: name,
		Targets: []types.Target{{Id: aws.String("target"), Arn: aws.String(ebQueueARNPrefix + "eb-bus")}},
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := client.DeleteEventBus(ctx, &eventbridge.DeleteEventBusInput{Name: name}); err != nil {
		t.Fatal(err)
	}

	_, err = client.DescribeRule(ctx, &eventbridge.DescribeRuleInput{Name: rule.Name, EventBusName: name})
	assertAPIErrorCode(t, err, "ResourceNotFoundException")

	// A new bus of the same name starts empty.
	createEventBus(t, client, &eventbridge.CreateEventBusInput{Name: name})

	if _, err := client.PutRule(ctx, rule); err != nil {
		t.Fatal(err)
	}

	targets, err := client.ListTargetsByRule(ctx, &eventbridge.ListTargetsByRuleInput{Rule: rule.Name, EventBusName: name})
	if err != nil {
		t.Fatal(err)
	}

	if len(targets.Targets) != 0 {
		t.Errorf("targets of the new rule = %d, want none", len(targets.Targets))
	}
}

// TestEventBridge_EventBusByARN verifies that every operation that names a bus
// takes its ARN and acts on the bus of that name.
func TestEventBridge_EventBusByARN(t *testing.T) {
	client := newEventBridgeClient(t)
	queues := newSQSClient(t)
	ctx := t.Context()
	name := "eb-by-arn-bus"
	bus := createEventBus(t, client, &eventbridge.CreateEventBusInput{Name: aws.String(name)}).EventBusArn
	queueURL := createEventBridgeQueue(t, queues, "eb-by-arn", nil)
	rule := aws.String("by-arn")

	described, err := client.DescribeEventBus(ctx, &eventbridge.DescribeEventBusInput{Name: bus})
	if err != nil {
		t.Fatal(err)
	}

	if aws.ToString(described.Name) != name {
		t.Errorf("DescribeEventBus name = %q, want %q", aws.ToString(described.Name), name)
	}

	if _, err := client.PutRule(ctx, &eventbridge.PutRuleInput{
		Name: rule, EventBusName: bus, EventPattern: aws.String(`{"source":["eb.by.arn"]}`),
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := client.PutTargets(ctx, &eventbridge.PutTargetsInput{
		Rule: rule, EventBusName: bus,
		Targets: []types.Target{{Id: aws.String("queue"), Arn: aws.String(ebQueueARNPrefix + "eb-by-arn")}},
	}); err != nil {
		t.Fatal(err)
	}

	read, err := client.DescribeRule(ctx, &eventbridge.DescribeRuleInput{Name: rule, EventBusName: bus})
	if err != nil {
		t.Fatal(err)
	}

	if aws.ToString(read.EventBusName) != name {
		t.Errorf("DescribeRule bus = %q, want %q", aws.ToString(read.EventBusName), name)
	}

	rules, err := client.ListRules(ctx, &eventbridge.ListRulesInput{EventBusName: bus})
	if err != nil {
		t.Fatal(err)
	}

	targets, err := client.ListTargetsByRule(ctx, &eventbridge.ListTargetsByRuleInput{Rule: rule, EventBusName: bus})
	if err != nil {
		t.Fatal(err)
	}

	if len(rules.Rules) != 1 || len(targets.Targets) != 1 {
		t.Errorf("listed by ARN: %d rules and %d targets, want 1 and 1", len(rules.Rules), len(targets.Targets))
	}

	putEventBridgeOrderEvent(t, client, aws.ToString(bus), "eb.by.arn")

	if got := receiveEventBridgeMessage(t, queues, queueURL); got.Source != "eb.by.arn" {
		t.Errorf("delivered source = %q, want eb.by.arn", got.Source)
	}

	if _, err := client.RemoveTargets(ctx, &eventbridge.RemoveTargetsInput{
		Rule: rule, EventBusName: bus, Ids: []string{"queue"},
	}); err != nil {
		t.Fatal(err)
	}

	targets, err = client.ListTargetsByRule(ctx, &eventbridge.ListTargetsByRuleInput{Rule: rule, EventBusName: aws.String(name)})
	if err != nil {
		t.Fatal(err)
	}

	if len(targets.Targets) != 0 {
		t.Errorf("targets after RemoveTargets by ARN = %d, want 0", len(targets.Targets))
	}

	if _, err := client.DeleteRule(ctx, &eventbridge.DeleteRuleInput{Name: rule, EventBusName: bus}); err != nil {
		t.Fatal(err)
	}

	_, err = client.DescribeRule(ctx, &eventbridge.DescribeRuleInput{Name: rule, EventBusName: aws.String(name)})
	assertAPIErrorCode(t, err, "ResourceNotFoundException")
}

// TestEventBridge_ListRulesPageSize verifies that ListRules without a Limit
// answers 100 rules and the token of the rest.
func TestEventBridge_ListRulesPageSize(t *testing.T) {
	client := newEventBridgeClient(t)
	ctx := t.Context()
	bus := aws.String("eb-page-size-bus")
	createEventBus(t, client, &eventbridge.CreateEventBusInput{Name: bus})

	for i := range 101 {
		name := aws.String(fmt.Sprintf("eb-page-size-%03d", i))
		if _, err := client.PutRule(ctx, &eventbridge.PutRuleInput{
			Name: name, EventBusName: bus, EventPattern: aws.String(`{"source":["eb.page.size"]}`),
		}); err != nil {
			t.Fatal(err)
		}
	}

	page, err := client.ListRules(ctx, &eventbridge.ListRulesInput{EventBusName: bus})
	if err != nil {
		t.Fatal(err)
	}

	if len(page.Rules) != 100 || page.NextToken == nil {
		t.Fatalf("first page = %d rules, token %v, want 100 rules and a token", len(page.Rules), page.NextToken)
	}

	rest, err := client.ListRules(ctx, &eventbridge.ListRulesInput{EventBusName: bus, NextToken: page.NextToken})
	if err != nil {
		t.Fatal(err)
	}

	if len(rest.Rules) != 1 || rest.NextToken != nil {
		t.Errorf("second page = %d rules, token %v, want the last rule and no token", len(rest.Rules), rest.NextToken)
	}
}

// TestEventBridge_Rule verifies what a rule reads back as, that PutRule
// replaces it and keeps its targets, and that a deleted rule is gone.
func TestEventBridge_Rule(t *testing.T) {
	client := newEventBridgeClient(t)
	ctx := t.Context()
	// The lookalike has the name of the rule inside its own, not at the start.
	name := aws.String("eb-read-back-rule")
	pattern := aws.String(`{"source":["eb.rule"]}`)

	for _, rule := range []*string{aws.String("not-" + *name), name} {
		t.Cleanup(func() {
			_, _ = client.RemoveTargets(context.Background(), &eventbridge.RemoveTargetsInput{Rule: rule, Ids: []string{"target"}})
			_, _ = client.DeleteRule(context.Background(), &eventbridge.DeleteRuleInput{Name: rule})
		})
	}

	if _, err := client.PutRule(ctx, &eventbridge.PutRuleInput{Name: aws.String("not-" + *name), EventPattern: pattern}); err != nil {
		t.Fatal(err)
	}

	g := golden.New(t, golden.WithIgnoreFields("ResultMetadata"))
	describe := func(assert string, bus *string) {
		t.Helper()

		out, err := client.DescribeRule(ctx, &eventbridge.DescribeRuleInput{Name: name, EventBusName: bus})
		if err != nil {
			t.Fatal(err)
		}

		g.Assert(t.Name()+assert, out)
	}
	list := func(assert string, bus *string) {
		t.Helper()

		out, err := client.ListRules(ctx, &eventbridge.ListRulesInput{NamePrefix: name, EventBusName: bus})
		if err != nil {
			t.Fatal(err)
		}

		g.Assert(t.Name()+assert, out)
	}

	full := &eventbridge.PutRuleInput{
		Name:               name,
		Description:        aws.String("orders"),
		RoleArn:            aws.String("arn:aws:iam::000000000000:role/events"),
		EventPattern:       pattern,
		ScheduleExpression: aws.String("rate(5 minutes)"),
		State:              types.RuleStateDisabled,
		Tags:               []types.Tag{{Key: aws.String("env"), Value: aws.String("test")}},
	}

	put, err := client.PutRule(ctx, full)
	if err != nil {
		t.Fatal(err)
	}

	g.Assert(t.Name()+"_put", put)
	describe("_describe", nil)
	list("_list", nil)

	tags, err := client.ListTagsForResource(ctx, &eventbridge.ListTagsForResourceInput{ResourceARN: put.RuleArn})
	if err != nil {
		t.Fatal(err)
	}

	g.Assert(t.Name()+"_tags", tags)

	if _, err := client.PutTargets(ctx, &eventbridge.PutTargetsInput{
		Rule: name, Targets: []types.Target{{Id: aws.String("target"), Arn: aws.String(ebQueueARNPrefix + "eb-rule")}},
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := client.PutRule(ctx, &eventbridge.PutRuleInput{Name: name, EventPattern: pattern}); err != nil {
		t.Fatal(err)
	}

	describe("_replaced", nil)

	targets, err := client.ListTargetsByRule(ctx, &eventbridge.ListTargetsByRuleInput{Rule: name})
	if err != nil {
		t.Fatal(err)
	}

	g.Assert(t.Name()+"_targets", targets)

	if _, err := client.RemoveTargets(ctx, &eventbridge.RemoveTargetsInput{Rule: name, Ids: []string{"target"}}); err != nil {
		t.Fatal(err)
	}

	if _, err := client.DeleteRule(ctx, &eventbridge.DeleteRuleInput{Name: name}); err != nil {
		t.Fatal(err)
	}

	_, err = client.DescribeRule(ctx, &eventbridge.DescribeRuleInput{Name: name})
	assertAPIErrorCode(t, err, "ResourceNotFoundException")

	// The ARN of a rule on another bus than default names the bus.
	bus := aws.String("eb-rule-bus")
	createEventBus(t, client, &eventbridge.CreateEventBusInput{Name: bus})

	custom, err := client.PutRule(ctx, &eventbridge.PutRuleInput{Name: name, EventBusName: bus, EventPattern: pattern})
	if err != nil {
		t.Fatal(err)
	}

	g.Assert(t.Name()+"_custom", custom)
	describe("_customDescribe", bus)
	list("_customList", bus)
}

// TestEventBridge_RuleStateWithCloudTrail verifies that the state that adds
// CloudTrail events reads back as written and leaves the rule enabled.
func TestEventBridge_RuleStateWithCloudTrail(t *testing.T) {
	client := newEventBridgeClient(t)
	queues := newSQSClient(t)
	queueURL := createEventBridgeQueue(t, queues, "eb-cloudtrail-state", nil)

	const name, source = "eb-cloudtrail-state", "eb.cloudtrail.state"

	bus := putEventBridgeTargetRule(t, client, name, source, types.Target{
		Id: aws.String("queue"), Arn: aws.String(ebQueueARNPrefix + "eb-cloudtrail-state"),
	})
	rule := aws.String(name + "-rule")

	if _, err := client.PutRule(t.Context(), &eventbridge.PutRuleInput{
		Name: rule, EventBusName: aws.String(bus), EventPattern: aws.String(`{"source":["` + source + `"]}`),
		State: types.RuleStateEnabledWithAllCloudtrailManagementEvents,
	}); err != nil {
		t.Fatal(err)
	}

	read, err := client.DescribeRule(t.Context(), &eventbridge.DescribeRuleInput{Name: rule, EventBusName: aws.String(bus)})
	if err != nil {
		t.Fatal(err)
	}

	if read.State != types.RuleStateEnabledWithAllCloudtrailManagementEvents {
		t.Errorf("State = %q, want the written one", read.State)
	}

	putEventBridgeOrderEvent(t, client, bus, source)

	if got := receiveEventBridgeMessage(t, queues, queueURL); got.Source != source {
		t.Errorf("delivered source = %q, want %s", got.Source, source)
	}
}

// TestEventBridge_DeleteRule verifies that a rule with targets is not deleted,
// that deleting a rule again succeeds, and that its targets cannot be removed
// once it is gone.
func TestEventBridge_DeleteRule(t *testing.T) {
	client := newEventBridgeClient(t)
	ctx := t.Context()
	bus, rule := aws.String("eb-delete-rule-bus"), aws.String("rule")
	createEventBus(t, client, &eventbridge.CreateEventBusInput{Name: bus})

	if _, err := client.PutRule(ctx, &eventbridge.PutRuleInput{
		Name: rule, EventBusName: bus, EventPattern: aws.String(`{"source":["eb.delete.rule"]}`),
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := client.PutTargets(ctx, &eventbridge.PutTargetsInput{
		Rule: rule, EventBusName: bus,
		Targets: []types.Target{{Id: aws.String("target"), Arn: aws.String(ebQueueARNPrefix + "eb-delete-rule")}},
	}); err != nil {
		t.Fatal(err)
	}

	remove := &eventbridge.DeleteRuleInput{Name: rule, EventBusName: bus}
	_, err := client.DeleteRule(ctx, remove)
	assertAPIErrorCode(t, err, "ValidationException")

	if _, err := client.DescribeRule(ctx, &eventbridge.DescribeRuleInput{Name: rule, EventBusName: bus}); err != nil {
		t.Errorf("the refused rule is gone: %v", err)
	}

	targets := &eventbridge.RemoveTargetsInput{Rule: rule, EventBusName: bus, Ids: []string{"target"}}
	if _, err := client.RemoveTargets(ctx, targets); err != nil {
		t.Fatal(err)
	}

	for range 2 {
		if _, err := client.DeleteRule(ctx, remove); err != nil {
			t.Errorf("DeleteRule: %v", err)
		}
	}

	_, err = client.RemoveTargets(ctx, targets)
	assertAPIErrorCode(t, err, "ResourceNotFoundException")
}

// TestEventBridge_TargetLimits verifies that PutTargets refuses the whole
// request for an invalid entry and for more targets than a request or a rule
// may have.
func TestEventBridge_TargetLimits(t *testing.T) {
	client := newEventBridgeClient(t)
	ctx := t.Context()
	bus, rule := aws.String("eb-target-limits-bus"), aws.String("rule")
	createEventBus(t, client, &eventbridge.CreateEventBusInput{Name: bus})

	if _, err := client.PutRule(ctx, &eventbridge.PutRuleInput{
		Name: rule, EventBusName: bus, EventPattern: aws.String(`{"source":["eb.target.limits"]}`),
	}); err != nil {
		t.Fatal(err)
	}

	arn := aws.String(ebQueueARNPrefix + "eb-target-limits")
	targets := func(n int) []types.Target {
		list := make([]types.Target, n)
		for i := range list {
			list[i] = types.Target{Id: aws.String(fmt.Sprintf("target-%02d", i)), Arn: arn}
		}

		return list
	}
	put := func(list []types.Target) error {
		_, err := client.PutTargets(ctx, &eventbridge.PutTargetsInput{Rule: rule, EventBusName: bus, Targets: list})

		return err
	}

	valid := targets(1)[0]
	with := func(change func(*types.Target)) []types.Target {
		target := valid
		change(&target)

		return []types.Target{valid, target}
	}

	for name, tt := range map[string]struct {
		targets []types.Target
		code    string
	}{
		"eleven entries":    {targets: targets(11), code: "ValidationException"},
		"six targets":       {targets: targets(6), code: "LimitExceededException"},
		"an Id with spaces": {targets: with(func(t *types.Target) { t.Id = aws.String("a b") }), code: "ValidationException"},
		"an empty Arn":      {targets: with(func(t *types.Target) { t.Arn = aws.String("") }), code: "ValidationException"},
		"an Input that is not JSON": {
			targets: with(func(t *types.Target) { t.Input = aws.String("text") }), code: "ValidationException",
		},
		"an InputPath without $": {
			targets: with(func(t *types.Target) { t.InputPath = aws.String("detail") }), code: "ValidationException",
		},
	} {
		t.Run(name, func(t *testing.T) {
			assertAPIErrorCode(t, put(tt.targets), tt.code)
		})
	}

	listed, err := client.ListTargetsByRule(ctx, &eventbridge.ListTargetsByRuleInput{Rule: rule, EventBusName: bus})
	if err != nil {
		t.Fatal(err)
	}

	if len(listed.Targets) != 0 {
		t.Errorf("refused requests stored %d targets", len(listed.Targets))
	}

	ids := []string{"target-00", "target-01", "target-02", "target-03", "target-04"}
	t.Cleanup(func() {
		_, _ = client.RemoveTargets(context.Background(), &eventbridge.RemoveTargetsInput{Rule: rule, EventBusName: bus, Ids: ids})
	})

	// Five fit, and replacing one of them is not a sixth.
	for _, list := range [][]types.Target{targets(5), targets(1)} {
		if err := put(list); err != nil {
			t.Fatal(err)
		}
	}

	sixth := valid
	sixth.Id = aws.String("sixth")
	assertAPIErrorCode(t, put([]types.Target{sixth}), "LimitExceededException")

	_, err = client.RemoveTargets(ctx, &eventbridge.RemoveTargetsInput{Rule: rule, EventBusName: bus, Ids: make([]string, 11)})
	assertAPIErrorCode(t, err, "ValidationException")
}

// TestEventBridge_TagsFollowResource verifies that a bus and a rule start with
// the tags of the request that creates them, that PutRule leaves the tags of an
// existing rule, and that the tags go with the resource.
func TestEventBridge_TagsFollowResource(t *testing.T) {
	client := newEventBridgeClient(t)
	ctx := t.Context()
	bus, rule := aws.String("eb-tag-lifetime-bus"), aws.String("rule")
	tags := func(value string) []types.Tag {
		return []types.Tag{{Key: aws.String("env"), Value: aws.String(value)}}
	}
	arn := createEventBus(t, client, &eventbridge.CreateEventBusInput{Name: bus, Tags: tags("bus")}).EventBusArn
	putRule := func(input []types.Tag) *string {
		t.Helper()

		out, err := client.PutRule(ctx, &eventbridge.PutRuleInput{
			Name: rule, EventBusName: bus, EventPattern: aws.String(`{"source":["eb.tags"]}`), Tags: input,
		})
		if err != nil {
			t.Fatal(err)
		}

		return out.RuleArn
	}
	assertTags := func(step string, resource *string, want ...string) {
		t.Helper()

		out, err := client.ListTagsForResource(ctx, &eventbridge.ListTagsForResourceInput{ResourceARN: resource})
		if err != nil {
			t.Fatal(err)
		}

		var got []string
		for _, tag := range out.Tags {
			got = append(got, aws.ToString(tag.Value))
		}

		if !slices.Equal(got, want) {
			t.Errorf("tags %s = %q, want %q", step, got, want)
		}
	}

	assertTags("of a new bus", arn, "bus")

	ruleARN := putRule(tags("first"))
	putRule(tags("second"))
	assertTags("after PutRule of an existing rule", ruleARN, "first")

	if _, err := client.DeleteRule(ctx, &eventbridge.DeleteRuleInput{Name: rule, EventBusName: bus}); err != nil {
		t.Fatal(err)
	}

	putRule(nil)
	assertTags("of a rule put again", ruleARN)

	if _, err := client.TagResource(ctx, &eventbridge.TagResourceInput{ResourceARN: ruleARN, Tags: tags("rule")}); err != nil {
		t.Fatal(err)
	}

	if _, err := client.DeleteEventBus(ctx, &eventbridge.DeleteEventBusInput{Name: bus}); err != nil {
		t.Fatal(err)
	}

	createEventBus(t, client, &eventbridge.CreateEventBusInput{Name: bus})
	putRule(nil)
	assertTags("of a bus created again", arn)
	assertTags("of a rule whose bus was deleted", ruleARN)
}

// TestEventBridge_Targets verifies what targets read back as, that PutTargets
// replaces the one with the same Id, and that RemoveTargets removes only the
// named ones.
func TestEventBridge_Targets(t *testing.T) {
	client := newEventBridgeClient(t)
	ctx := t.Context()
	bus, rule := aws.String("eb-read-back-targets"), aws.String("rule")

	createEventBus(t, client, &eventbridge.CreateEventBusInput{Name: bus})

	if _, err := client.PutRule(ctx, &eventbridge.PutRuleInput{
		Name: rule, EventBusName: bus, EventPattern: aws.String(`{"source":["eb.targets"]}`),
	}); err != nil {
		t.Fatal(err)
	}

	g := golden.New(t, golden.WithIgnoreFields("ResultMetadata"))
	put := func(assert string, targets ...types.Target) {
		t.Helper()

		out, err := client.PutTargets(ctx, &eventbridge.PutTargetsInput{Rule: rule, EventBusName: bus, Targets: targets})
		if err != nil {
			t.Fatal(err)
		}

		g.Assert(t.Name()+assert+"Result", out)

		listed, err := client.ListTargetsByRule(ctx, &eventbridge.ListTargetsByRuleInput{Rule: rule, EventBusName: bus})
		if err != nil {
			t.Fatal(err)
		}

		g.Assert(t.Name()+assert, listed)
	}

	input := types.Target{
		Id:    aws.String("input"),
		Arn:   aws.String("arn:aws:lambda:us-east-1:000000000000:function:eb-targets"),
		Input: aws.String(`{"a":1}`),
	}

	put("_put", types.Target{
		Id:               aws.String("all"),
		Arn:              aws.String(ebQueueARNPrefix + "eb-targets.fifo"),
		RoleArn:          aws.String("arn:aws:iam::000000000000:role/events"),
		InputPath:        aws.String("$.detail"),
		DeadLetterConfig: &types.DeadLetterConfig{Arn: aws.String(ebQueueARNPrefix + "eb-targets-dlq")},
		RetryPolicy:      &types.RetryPolicy{MaximumRetryAttempts: aws.Int32(0), MaximumEventAgeInSeconds: aws.Int32(60)},
		SqsParameters:    &types.SqsParameters{MessageGroupId: aws.String("orders")},
		HttpParameters: &types.HttpParameters{
			HeaderParameters:      map[string]string{"x-header": "h"},
			QueryStringParameters: map[string]string{"q": "v"},
			PathParameterValues:   []string{"first"},
		},
	}, input, types.Target{
		Id:  aws.String("transformer"),
		Arn: aws.String("arn:aws:sns:us-east-1:000000000000:eb-targets"),
		InputTransformer: &types.InputTransformer{
			InputPathsMap: map[string]string{"id": "$.detail.id"},
			InputTemplate: aws.String(`{"id": <id>}`),
		},
	})

	input.Input = aws.String(`{"a":2}`)
	put("_replaced", input)

	removed, err := client.RemoveTargets(ctx, &eventbridge.RemoveTargetsInput{
		Rule: rule, EventBusName: bus, Ids: []string{"all", "transformer"},
	})
	if err != nil {
		t.Fatal(err)
	}

	g.Assert(t.Name()+"_removed", removed)

	left, err := client.ListTargetsByRule(ctx, &eventbridge.ListTargetsByRuleInput{Rule: rule, EventBusName: bus})
	if err != nil {
		t.Fatal(err)
	}

	g.Assert(t.Name()+"_left", left)
}

// TestEventBridge_ConnectionAndAPIDestination verifies what a connection and an
// API destination read back as, and that deleted ones are gone.
func TestEventBridge_ConnectionAndAPIDestination(t *testing.T) {
	client := newEventBridgeClient(t)
	ctx := t.Context()
	name := aws.String("eb-read-back-" + uniqueSuffix())
	// The times have second precision.
	before := time.Now().Truncate(time.Second)

	connectionInput := &eventbridge.CreateConnectionInput{
		Name:              name,
		AuthorizationType: types.ConnectionAuthorizationTypeApiKey,
		AuthParameters: &types.CreateConnectionAuthRequestParameters{
			ApiKeyAuthParameters: &types.CreateConnectionApiKeyAuthRequestParameters{
				ApiKeyName: aws.String("x-api-key"), ApiKeyValue: aws.String("secret"),
			},
		},
	}

	connection, err := client.CreateConnection(ctx, connectionInput)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteConnection(context.Background(), &eventbridge.DeleteConnectionInput{Name: name})
	})

	described, err := client.DescribeConnection(ctx, &eventbridge.DescribeConnectionInput{Name: name})
	if err != nil {
		t.Fatal(err)
	}

	if arn := aws.ToString(connection.ConnectionArn); !strings.Contains(arn, ":connection/"+*name) || arn != aws.ToString(described.ConnectionArn) {
		t.Errorf("ConnectionArn = %q, described %q", arn, aws.ToString(described.ConnectionArn))
	}

	if at := aws.ToTime(described.CreationTime); at.Before(before) || at.After(time.Now()) {
		t.Errorf("CreationTime = %s, want the time of CreateConnection", at)
	}

	g := golden.New(t)
	g.Assert(t.Name()+"_connection", map[string]any{
		"CreateState":       connection.ConnectionState,
		"Name":              aws.ToString(described.Name) == *name,
		"State":             described.ConnectionState,
		"AuthorizationType": described.AuthorizationType,
	})

	destinationInput := &eventbridge.CreateApiDestinationInput{
		Name:               name,
		ConnectionArn:      connection.ConnectionArn,
		InvocationEndpoint: aws.String("https://example.com/orders"),
		HttpMethod:         types.ApiDestinationHttpMethodPut,
	}

	destination, err := client.CreateApiDestination(ctx, destinationInput)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteApiDestination(context.Background(), &eventbridge.DeleteApiDestinationInput{Name: name})
	})

	read, err := client.DescribeApiDestination(ctx, &eventbridge.DescribeApiDestinationInput{Name: name})
	if err != nil {
		t.Fatal(err)
	}

	if arn := aws.ToString(destination.ApiDestinationArn); !strings.Contains(arn, ":api-destination/"+*name) || arn != aws.ToString(read.ApiDestinationArn) {
		t.Errorf("ApiDestinationArn = %q, described %q", arn, aws.ToString(read.ApiDestinationArn))
	}

	g.Assert(t.Name()+"_destination", map[string]any{
		"CreateState":   destination.ApiDestinationState,
		"Name":          aws.ToString(read.Name) == *name,
		"ConnectionArn": aws.ToString(read.ConnectionArn) == aws.ToString(connection.ConnectionArn),
		"State":         read.ApiDestinationState,
		"Endpoint":      aws.ToString(read.InvocationEndpoint),
		"Method":        read.HttpMethod,
		"Rate":          aws.ToInt32(read.InvocationRateLimitPerSecond),
	})

	_, err = client.CreateConnection(ctx, connectionInput)
	assertAPIErrorCode(t, err, "ResourceAlreadyExistsException")

	_, err = client.CreateApiDestination(ctx, destinationInput)
	assertAPIErrorCode(t, err, "ResourceAlreadyExistsException")

	if _, err := client.DeleteApiDestination(ctx, &eventbridge.DeleteApiDestinationInput{Name: name}); err != nil {
		t.Fatal(err)
	}

	deleted, err := client.DeleteConnection(ctx, &eventbridge.DeleteConnectionInput{Name: name})
	if err != nil {
		t.Fatal(err)
	}

	g.Assert(t.Name()+"_deleted", deleted.ConnectionState)

	for _, call := range []func() error{
		func() error {
			_, err := client.DescribeConnection(ctx, &eventbridge.DescribeConnectionInput{Name: name})

			return err
		},
		func() error {
			_, err := client.DeleteConnection(ctx, &eventbridge.DeleteConnectionInput{Name: name})

			return err
		},
		func() error {
			_, err := client.DescribeApiDestination(ctx, &eventbridge.DescribeApiDestinationInput{Name: name})

			return err
		},
		func() error {
			_, err := client.DeleteApiDestination(ctx, &eventbridge.DeleteApiDestinationInput{Name: name})

			return err
		},
	} {
		assertAPIErrorCode(t, call(), "ResourceNotFoundException")
	}
}

// TestEventBridge_Errors verifies the error code and status of the requests that
// kumo refuses.
func TestEventBridge_Errors(t *testing.T) {
	client := newEventBridgeClient(t)
	ctx := t.Context()
	missing := aws.String("eb-errors-missing")
	existing := aws.String("eb-errors-bus")
	createEventBus(t, client, &eventbridge.CreateEventBusInput{Name: existing})

	putRule := func(input eventbridge.PutRuleInput) func() error {
		return func() error {
			_, err := client.PutRule(ctx, &input)

			return err
		}
	}
	pattern := aws.String(`{"source":["eb.errors"]}`)
	missingARN := aws.String("arn:aws:events:us-east-1:000000000000:rule/eb-errors-missing")

	tests := []struct {
		name string
		call func() error
		code string
	}{
		{name: "create_existing_bus", code: "ResourceAlreadyExistsException", call: func() error {
			_, err := client.CreateEventBus(ctx, &eventbridge.CreateEventBusInput{Name: existing})

			return err
		}},
		{name: "describe_missing_bus", code: "ResourceNotFoundException", call: func() error {
			_, err := client.DescribeEventBus(ctx, &eventbridge.DescribeEventBusInput{Name: missing})

			return err
		}},
		{name: "delete_missing_bus", code: "ResourceNotFoundException", call: func() error {
			_, err := client.DeleteEventBus(ctx, &eventbridge.DeleteEventBusInput{Name: missing})

			return err
		}},
		{name: "delete_default_bus", code: "ValidationException", call: func() error {
			_, err := client.DeleteEventBus(ctx, &eventbridge.DeleteEventBusInput{Name: aws.String("default")})

			return err
		}},
		{name: "rule_on_missing_bus", code: "ResourceNotFoundException", call: putRule(eventbridge.PutRuleInput{
			Name: missing, EventBusName: missing, EventPattern: pattern,
		})},
		{name: "rule_without_pattern_or_schedule", code: "ValidationException", call: putRule(eventbridge.PutRuleInput{
			Name: missing, EventBusName: existing, Description: aws.String("nothing to match"),
		})},
		{name: "rule_with_invalid_pattern", code: "InvalidEventPatternException", call: putRule(eventbridge.PutRuleInput{
			Name: missing, EventBusName: existing, EventPattern: aws.String(`{"source":"eb"}`),
		})},
		{name: "bus_name_with_a_slash", code: "ValidationException", call: func() error {
			_, err := client.CreateEventBus(ctx, &eventbridge.CreateEventBusInput{Name: aws.String("eb/errors")})

			return err
		}},
		{name: "rule_name_with_a_space", code: "ValidationException", call: putRule(eventbridge.PutRuleInput{
			Name: aws.String("eb errors"), EventBusName: existing, EventPattern: pattern,
		})},
		{name: "rule_name_too_long", code: "ValidationException", call: putRule(eventbridge.PutRuleInput{
			Name: aws.String(strings.Repeat("r", 65)), EventBusName: existing, EventPattern: pattern,
		})},
		{name: "rule_with_invalid_schedule", code: "ValidationException", call: putRule(eventbridge.PutRuleInput{
			Name: missing, ScheduleExpression: aws.String("rate(5 minute)"),
		})},
		{name: "schedule_on_a_custom_bus", code: "ValidationException", call: putRule(eventbridge.PutRuleInput{
			Name: missing, EventBusName: existing, ScheduleExpression: aws.String("rate(5 minutes)"),
		})},
		{name: "rule_with_unknown_state", code: "ValidationException", call: putRule(eventbridge.PutRuleInput{
			Name: missing, EventBusName: existing, EventPattern: pattern, State: "BOGUS",
		})},
		{name: "describe_missing_rule", code: "ResourceNotFoundException", call: func() error {
			_, err := client.DescribeRule(ctx, &eventbridge.DescribeRuleInput{Name: missing})

			return err
		}},
		{name: "delete_rule_on_missing_bus", code: "ResourceNotFoundException", call: func() error {
			_, err := client.DeleteRule(ctx, &eventbridge.DeleteRuleInput{Name: missing, EventBusName: missing})

			return err
		}},
		{name: "list_rules_of_missing_bus", code: "ResourceNotFoundException", call: func() error {
			_, err := client.ListRules(ctx, &eventbridge.ListRulesInput{EventBusName: missing})

			return err
		}},
		{name: "put_targets_on_missing_rule", code: "ResourceNotFoundException", call: func() error {
			_, err := client.PutTargets(ctx, &eventbridge.PutTargetsInput{
				Rule: missing, Targets: []types.Target{{Id: aws.String("target"), Arn: aws.String(ebQueueARNPrefix + "q")}},
			})

			return err
		}},
		{name: "list_targets_of_missing_rule", code: "ResourceNotFoundException", call: func() error {
			_, err := client.ListTargetsByRule(ctx, &eventbridge.ListTargetsByRuleInput{Rule: missing})

			return err
		}},
		{name: "list_targets_of_an_empty_rule_name", code: "ValidationException", call: func() error {
			_, err := client.ListTargetsByRule(ctx, &eventbridge.ListTargetsByRuleInput{Rule: aws.String("")})

			return err
		}},
		{name: "tag_a_missing_resource", code: "ResourceNotFoundException", call: func() error {
			_, err := client.TagResource(ctx, &eventbridge.TagResourceInput{
				ResourceARN: missingARN, Tags: []types.Tag{{Key: aws.String("env"), Value: aws.String("test")}},
			})

			return err
		}},
		{name: "untag_a_missing_resource", code: "ResourceNotFoundException", call: func() error {
			_, err := client.UntagResource(ctx, &eventbridge.UntagResourceInput{ResourceARN: missingARN, TagKeys: []string{"env"}})

			return err
		}},
		{name: "list_tags_of_a_missing_resource", code: "ResourceNotFoundException", call: func() error {
			_, err := client.ListTagsForResource(ctx, &eventbridge.ListTagsForResourceInput{ResourceARN: missingARN})

			return err
		}},
		{name: "api_destination_without_its_connection", code: "ResourceNotFoundException", call: func() error {
			_, err := client.CreateApiDestination(ctx, &eventbridge.CreateApiDestinationInput{
				Name: missing, InvocationEndpoint: aws.String("http://localhost:1"), HttpMethod: types.ApiDestinationHttpMethodPost,
				ConnectionArn: aws.String("arn:aws:events:us-east-1:000000000000:connection/eb-errors-missing"),
			})

			return err
		}},
		{name: "api_destination_with_an_unknown_method", code: "ValidationException", call: func() error {
			_, err := client.CreateApiDestination(ctx, &eventbridge.CreateApiDestinationInput{
				Name: missing, InvocationEndpoint: aws.String("http://localhost:1"), HttpMethod: "BOGUS",
				ConnectionArn: aws.String("arn:aws:events:us-east-1:000000000000:connection/eb-errors-missing"),
			})

			return err
		}},
		{name: "operation_kumo_lacks", code: "InvalidAction", call: func() error {
			_, err := client.PutPartnerEvents(ctx, &eventbridge.PutPartnerEventsInput{
				Entries: []types.PutPartnerEventsRequestEntry{{Source: aws.String("eb.errors")}},
			})

			return err
		}},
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

			if apiErr.ErrorCode() != tt.code || response.HTTPStatusCode() != http.StatusBadRequest || apiErr.ErrorMessage() == "" {
				t.Errorf("error = %d %s %q, want %d %s with a message",
					response.HTTPStatusCode(), apiErr.ErrorCode(), apiErr.ErrorMessage(), http.StatusBadRequest, tt.code)
			}
		})
	}
}

// TestEventBridge_TagOperations verifies that TagResource adds and overwrites
// tags, and that UntagResource removes only the named ones.
func TestEventBridge_TagOperations(t *testing.T) {
	client := newEventBridgeClient(t)
	ctx := t.Context()
	// Tags outlive their bus, so another run must not use the same ARN.
	bus := createEventBus(t, client, &eventbridge.CreateEventBusInput{Name: aws.String("eb-tags-" + uniqueSuffix())})

	g := golden.New(t, golden.WithIgnoreFields("ResultMetadata"))
	list := func(assert string) {
		t.Helper()

		out, err := client.ListTagsForResource(ctx, &eventbridge.ListTagsForResourceInput{ResourceARN: bus.EventBusArn})
		if err != nil {
			t.Fatal(err)
		}

		g.Assert(t.Name()+assert, out)
	}
	tag := func(tags ...types.Tag) {
		t.Helper()

		if _, err := client.TagResource(ctx, &eventbridge.TagResourceInput{ResourceARN: bus.EventBusArn, Tags: tags}); err != nil {
			t.Fatal(err)
		}
	}

	list("_empty")
	tag(types.Tag{Key: aws.String("env"), Value: aws.String("test")}, types.Tag{Key: aws.String("team"), Value: aws.String("a")})
	tag(types.Tag{Key: aws.String("team"), Value: aws.String("b")}, types.Tag{Key: aws.String("owner"), Value: aws.String("c")})
	list("_tagged")

	if _, err := client.UntagResource(ctx, &eventbridge.UntagResourceInput{
		ResourceARN: bus.EventBusArn, TagKeys: []string{"env", "owner"},
	}); err != nil {
		t.Fatal(err)
	}

	list("_untagged")
}

// TestEventBridge_PutEvents_FanOut verifies that every target of an enabled rule
// receives the event, and that a disabled rule receives none.
func TestEventBridge_PutEvents_FanOut(t *testing.T) {
	client := newEventBridgeClient(t)
	queues := newSQSClient(t)
	ctx := t.Context()

	const source = "eb.fan.out"

	first := createEventBridgeQueue(t, queues, "eb-fan-out-first", nil)
	second := createEventBridgeQueue(t, queues, "eb-fan-out-second", nil)
	bus := putEventBridgeTargetRule(t, client, "eb-fan-out", source, types.Target{
		Id: aws.String("first"), Arn: aws.String(ebQueueARNPrefix + "eb-fan-out-first"),
	})

	disabled := aws.String("eb-fan-out-disabled")
	if _, err := client.PutRule(ctx, &eventbridge.PutRuleInput{
		Name: disabled, EventBusName: aws.String(bus), State: types.RuleStateDisabled,
		EventPattern: aws.String(`{"source":["` + source + `"]}`),
	}); err != nil {
		t.Fatal(err)
	}

	for rule, id := range map[string]string{"eb-fan-out-rule": "second", *disabled: "disabled"} {
		if _, err := client.PutTargets(ctx, &eventbridge.PutTargetsInput{
			Rule: aws.String(rule), EventBusName: aws.String(bus),
			Targets: []types.Target{{Id: aws.String(id), Arn: aws.String(ebQueueARNPrefix + "eb-fan-out-second")}},
		}); err != nil {
			t.Fatal(err)
		}
	}

	out, err := client.PutEvents(ctx, &eventbridge.PutEventsInput{Entries: []types.PutEventsRequestEntry{{
		EventBusName: aws.String(bus), Source: aws.String(source), DetailType: aws.String("Tick"), Detail: aws.String(`{}`),
	}}})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t).Assert(t.Name(), map[string]any{
		"first":  receiveEventBridgeMessage(t, queues, first),
		"second": receiveEventBridgeMessage(t, queues, second),
		"rules":  deliveredRuleNames(t, aws.ToString(out.Entries[0].EventId)),
	})
}
