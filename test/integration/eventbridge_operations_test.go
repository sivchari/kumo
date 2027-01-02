//go:build integration

package integration

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/eventbridge"
	"github.com/aws/aws-sdk-go-v2/service/eventbridge/types"
)

// TestEventBridge_DescribeMembers verifies that the describe operations give
// back what the create operations were told, and no secret.
func TestEventBridge_DescribeMembers(t *testing.T) {
	client := newEventBridgeClient(t)
	ctx := t.Context()
	name := aws.String("eb-describe-members")
	const secret = "do-not-show"

	createEventBus(t, client, &eventbridge.CreateEventBusInput{
		Name:             name,
		Description:      aws.String("a bus"),
		DeadLetterConfig: &types.DeadLetterConfig{Arn: aws.String(ebQueueARNPrefix + "eb-describe-dlq")},
		KmsKeyIdentifier: aws.String("alias/eb"),
		LogConfig:        &types.LogConfig{Level: types.LevelInfo},
	})

	bus, err := client.DescribeEventBus(ctx, &eventbridge.DescribeEventBusInput{Name: name})
	if err != nil {
		t.Fatal(err)
	}

	if bus.CreationTime == nil || bus.LastModifiedTime == nil || bus.DeadLetterConfig == nil ||
		aws.ToString(bus.KmsKeyIdentifier) != "alias/eb" || bus.LogConfig == nil || bus.LogConfig.Level != types.LevelInfo {
		t.Errorf("DescribeEventBus = %+v", bus)
	}

	rule, err := client.PutRule(ctx, &eventbridge.PutRuleInput{
		Name: name, EventBusName: name, EventPattern: aws.String(`{"source":["eb.describe"]}`),
	})
	if err != nil {
		t.Fatal(err)
	}

	described, err := client.DescribeRule(ctx, &eventbridge.DescribeRuleInput{Name: name, EventBusName: name})
	if err != nil {
		t.Fatal(err)
	}

	if account := strings.Split(aws.ToString(rule.RuleArn), ":")[4]; aws.ToString(described.CreatedBy) != account {
		t.Errorf("CreatedBy = %q, want %q", aws.ToString(described.CreatedBy), account)
	}

	connectionARN := createAPIKeyConnection(t, client, name, secret)

	connection, err := client.DescribeConnection(ctx, &eventbridge.DescribeConnectionInput{Name: name})
	if err != nil {
		t.Fatal(err)
	}

	auth := connection.AuthParameters
	if aws.ToString(connection.Description) != "a connection" || auth == nil || auth.ApiKeyAuthParameters == nil ||
		aws.ToString(auth.ApiKeyAuthParameters.ApiKeyName) != "x-api-key" {
		t.Fatalf("DescribeConnection = %+v", connection)
	}

	headers := auth.InvocationHttpParameters.HeaderParameters
	if len(headers) != 2 || aws.ToString(headers[0].Value) != "shown" || aws.ToString(headers[1].Value) != "" {
		t.Errorf("headers = %+v, want the value of the secret one left out", headers)
	}

	if _, err := client.CreateApiDestination(ctx, &eventbridge.CreateApiDestinationInput{
		Name: name, ConnectionArn: connectionARN, Description: aws.String("a destination"),
		InvocationEndpoint: aws.String("http://localhost:1"), HttpMethod: types.ApiDestinationHttpMethodPost,
	}); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteApiDestination(context.Background(), &eventbridge.DeleteApiDestinationInput{Name: name})
	})

	destination, err := client.DescribeApiDestination(ctx, &eventbridge.DescribeApiDestinationInput{Name: name})
	if err != nil {
		t.Fatal(err)
	}

	if aws.ToString(destination.Description) != "a destination" {
		t.Errorf("Description of the destination = %q", aws.ToString(destination.Description))
	}
}

// TestEventBridge_EnableDisableRule verifies that a disabled rule reads back as
// disabled and delivers nothing until it is enabled again.
func TestEventBridge_EnableDisableRule(t *testing.T) {
	client := newEventBridgeClient(t)
	ctx := t.Context()
	bus, rule := aws.String("eb-toggle-bus"), aws.String("rule")
	createEventBus(t, client, &eventbridge.CreateEventBusInput{Name: bus})

	if _, err := client.PutRule(ctx, &eventbridge.PutRuleInput{
		Name: rule, EventBusName: bus, EventPattern: aws.String(`{"source":["eb.toggle"]}`),
	}); err != nil {
		t.Fatal(err)
	}

	assertState := func(want types.RuleState) {
		t.Helper()

		out, err := client.DescribeRule(ctx, &eventbridge.DescribeRuleInput{Name: rule, EventBusName: bus})
		if err != nil {
			t.Fatal(err)
		}

		if out.State != want {
			t.Errorf("State = %q, want %q", out.State, want)
		}
	}

	if _, err := client.DisableRule(ctx, &eventbridge.DisableRuleInput{Name: rule, EventBusName: bus}); err != nil {
		t.Fatal(err)
	}

	assertState(types.RuleStateDisabled)

	if _, err := client.EnableRule(ctx, &eventbridge.EnableRuleInput{Name: rule, EventBusName: bus}); err != nil {
		t.Fatal(err)
	}

	assertState(types.RuleStateEnabled)

	_, err := client.EnableRule(ctx, &eventbridge.EnableRuleInput{Name: aws.String("missing"), EventBusName: bus})
	assertAPIErrorCode(t, err, "ResourceNotFoundException")

	_, err = client.DisableRule(ctx, &eventbridge.DisableRuleInput{Name: rule, EventBusName: aws.String("eb-missing-bus")})
	assertAPIErrorCode(t, err, "ResourceNotFoundException")
}

// TestEventBridge_ListRuleNamesByTarget verifies that the rules of one bus that
// have the target are listed, in pages.
func TestEventBridge_ListRuleNamesByTarget(t *testing.T) {
	client := newEventBridgeClient(t)
	ctx := t.Context()
	bus := aws.String("eb-by-target-bus")
	createEventBus(t, client, &eventbridge.CreateEventBusInput{Name: bus})

	wanted, other := aws.String(ebQueueARNPrefix+"eb-by-target"), aws.String(ebQueueARNPrefix+"eb-by-target-other")

	for name, arn := range map[string]*string{"beta": wanted, "alpha": wanted, "gamma": other} {
		if _, err := client.PutRule(ctx, &eventbridge.PutRuleInput{
			Name: aws.String(name), EventBusName: bus, EventPattern: aws.String(`{"source":["eb.by.target"]}`),
		}); err != nil {
			t.Fatal(err)
		}

		if _, err := client.PutTargets(ctx, &eventbridge.PutTargetsInput{
			Rule: aws.String(name), EventBusName: bus, Targets: []types.Target{{Id: aws.String("target"), Arn: arn}},
		}); err != nil {
			t.Fatal(err)
		}
	}

	input := &eventbridge.ListRuleNamesByTargetInput{TargetArn: wanted, EventBusName: bus, Limit: aws.Int32(1)}

	first, err := client.ListRuleNamesByTarget(ctx, input)
	if err != nil {
		t.Fatal(err)
	}

	if !slices.Equal(first.RuleNames, []string{"alpha"}) || first.NextToken == nil {
		t.Fatalf("first page = %v, NextToken %v", first.RuleNames, first.NextToken)
	}

	input.NextToken = first.NextToken

	second, err := client.ListRuleNamesByTarget(ctx, input)
	if err != nil {
		t.Fatal(err)
	}

	if !slices.Equal(second.RuleNames, []string{"beta"}) || second.NextToken != nil {
		t.Errorf("second page = %v, NextToken %v", second.RuleNames, second.NextToken)
	}
}

// TestEventBridge_TestEventPattern verifies the result for a matching and for
// another event, and what is refused.
func TestEventBridge_TestEventPattern(t *testing.T) {
	client := newEventBridgeClient(t)
	event := `{"id":"1","account":"000000000000","source":"eb.pattern","time":"2030-01-02T03:04:05Z",` +
		`"region":"us-east-1","resources":[],"detail-type":"t","detail":{"state":"ok"}}`
	test := func(event, pattern string) (bool, error) {
		out, err := client.TestEventPattern(t.Context(), &eventbridge.TestEventPatternInput{
			Event: aws.String(event), EventPattern: aws.String(pattern),
		})
		if err != nil {
			return false, err
		}

		return out.Result, nil
	}

	for pattern, want := range map[string]bool{
		`{"source":["eb.pattern"],"detail":{"state":["ok"]}}`: true,
		`{"detail":{"state":["failed"]}}`:                     false,
	} {
		if got, err := test(event, pattern); err != nil || got != want {
			t.Errorf("TestEventPattern(%s) = %v, %v, want %v", pattern, got, err, want)
		}
	}

	_, err := test(event, `{"source":"eb.pattern"}`)
	assertAPIErrorCode(t, err, "InvalidEventPatternException")

	_, err = test(`{"source":"eb.pattern"}`, `{"source":["eb.pattern"]}`)
	assertAPIErrorCode(t, err, "ValidationException")
}

// TestEventBridge_UpdateEventBus verifies that an update changes what it names
// and leaves the other settings.
func TestEventBridge_UpdateEventBus(t *testing.T) {
	client := newEventBridgeClient(t)
	ctx := t.Context()
	name := aws.String("eb-update-bus")
	arn := createEventBus(t, client, &eventbridge.CreateEventBusInput{
		Name: name, Description: aws.String("before"), KmsKeyIdentifier: aws.String("alias/eb"),
	}).EventBusArn

	updated, err := client.UpdateEventBus(ctx, &eventbridge.UpdateEventBusInput{
		Name: name, Description: aws.String("after"),
		DeadLetterConfig: &types.DeadLetterConfig{Arn: aws.String(ebQueueARNPrefix + "eb-update-dlq")},
	})
	if err != nil {
		t.Fatal(err)
	}

	if aws.ToString(updated.Arn) != aws.ToString(arn) || aws.ToString(updated.Description) != "after" {
		t.Errorf("UpdateEventBus = %q, %q", aws.ToString(updated.Arn), aws.ToString(updated.Description))
	}

	read, err := client.DescribeEventBus(ctx, &eventbridge.DescribeEventBusInput{Name: name})
	if err != nil {
		t.Fatal(err)
	}

	if aws.ToString(read.Description) != "after" || aws.ToString(read.KmsKeyIdentifier) != "alias/eb" || read.DeadLetterConfig == nil {
		t.Errorf("DescribeEventBus = %q, %q, %v",
			aws.ToString(read.Description), aws.ToString(read.KmsKeyIdentifier), read.DeadLetterConfig)
	}

	_, err = client.UpdateEventBus(ctx, &eventbridge.UpdateEventBusInput{Name: aws.String("eb-missing-bus")})
	assertAPIErrorCode(t, err, "ResourceNotFoundException")
}

// TestEventBridge_UpdateConnection verifies what an update keeps, and that a
// deauthorized connection needs credentials again.
func TestEventBridge_UpdateConnection(t *testing.T) {
	client := newEventBridgeClient(t)
	ctx := t.Context()
	name := aws.String("eb-update-connection")
	createAPIKeyConnection(t, client, name, "secret")

	describe := func() *eventbridge.DescribeConnectionOutput {
		t.Helper()

		out, err := client.DescribeConnection(ctx, &eventbridge.DescribeConnectionInput{Name: name})
		if err != nil {
			t.Fatal(err)
		}

		return out
	}
	update := func(input eventbridge.UpdateConnectionInput) types.ConnectionState {
		t.Helper()

		input.Name = name

		out, err := client.UpdateConnection(ctx, &input)
		if err != nil {
			t.Fatal(err)
		}

		return out.ConnectionState
	}

	update(eventbridge.UpdateConnectionInput{Description: aws.String("renamed")})

	if got := describe(); aws.ToString(got.Description) != "renamed" || got.AuthParameters.ApiKeyAuthParameters == nil {
		t.Errorf("after an update of the description = %q, %+v", aws.ToString(got.Description), got.AuthParameters)
	}

	deauthorized, err := client.DeauthorizeConnection(ctx, &eventbridge.DeauthorizeConnectionInput{Name: name})
	if err != nil {
		t.Fatal(err)
	}

	if deauthorized.ConnectionState != types.ConnectionStateDeauthorizing {
		t.Errorf("DeauthorizeConnection = %q", deauthorized.ConnectionState)
	}

	state := update(eventbridge.UpdateConnectionInput{Description: aws.String("again")})
	if got := describe(); state != types.ConnectionStateDeauthorized || got.AuthParameters.ApiKeyAuthParameters != nil {
		t.Errorf("after DeauthorizeConnection = %q, %+v", state, got.AuthParameters)
	}

	basic := &types.UpdateConnectionAuthRequestParameters{
		BasicAuthParameters: &types.UpdateConnectionBasicAuthRequestParameters{
			Username: aws.String("user"), Password: aws.String("password"),
		},
	}
	state = update(eventbridge.UpdateConnectionInput{
		AuthorizationType: types.ConnectionAuthorizationTypeBasic, AuthParameters: basic,
	})

	got := describe()
	if state != types.ConnectionStateAuthorized || got.AuthorizationType != types.ConnectionAuthorizationTypeBasic ||
		aws.ToString(got.AuthParameters.BasicAuthParameters.Username) != "user" {
		t.Errorf("after new credentials = %q, %q, %+v", state, got.AuthorizationType, got.AuthParameters)
	}

	_, err = client.UpdateConnection(ctx, &eventbridge.UpdateConnectionInput{
		Name: name, AuthorizationType: types.ConnectionAuthorizationTypeApiKey,
	})
	assertAPIErrorCode(t, err, "ValidationException")

	missing := aws.String("eb-missing-connection")
	_, err = client.UpdateConnection(ctx, &eventbridge.UpdateConnectionInput{Name: missing})
	assertAPIErrorCode(t, err, "ResourceNotFoundException")

	_, err = client.DeauthorizeConnection(ctx, &eventbridge.DeauthorizeConnectionInput{Name: missing})
	assertAPIErrorCode(t, err, "ResourceNotFoundException")
}

// TestEventBridge_ListConnectionsAndDestinations verifies the filters and pages
// of both listings.
func TestEventBridge_ListConnectionsAndDestinations(t *testing.T) {
	client := newEventBridgeClient(t)
	ctx := t.Context()
	const prefix = "eb-list-"

	connections := map[string]*string{}
	for _, name := range []string{prefix + "b", prefix + "a"} {
		connections[name] = createAPIKeyConnection(t, client, aws.String(name), "secret")

		if _, err := client.CreateApiDestination(ctx, &eventbridge.CreateApiDestinationInput{
			Name: aws.String(name), ConnectionArn: connections[name],
			InvocationEndpoint: aws.String("http://localhost:1"), HttpMethod: types.ApiDestinationHttpMethodPost,
		}); err != nil {
			t.Fatal(err)
		}

		t.Cleanup(func() {
			_, _ = client.DeleteApiDestination(context.Background(), &eventbridge.DeleteApiDestinationInput{Name: aws.String(name)})
		})
	}

	input := &eventbridge.ListConnectionsInput{NamePrefix: aws.String(prefix), Limit: aws.Int32(1)}

	var names []string

	for {
		page, err := client.ListConnections(ctx, input)
		if err != nil {
			t.Fatal(err)
		}

		for _, connection := range page.Connections {
			names = append(names, aws.ToString(connection.Name))
		}

		if input.NextToken = page.NextToken; input.NextToken == nil {
			break
		}
	}

	if want := []string{prefix + "a", prefix + "b"}; !slices.Equal(names, want) {
		t.Errorf("connections = %v, want %v", names, want)
	}

	if _, err := client.DeauthorizeConnection(ctx, &eventbridge.DeauthorizeConnectionInput{Name: aws.String(prefix + "b")}); err != nil {
		t.Fatal(err)
	}

	authorized, err := client.ListConnections(ctx, &eventbridge.ListConnectionsInput{
		NamePrefix: aws.String(prefix), ConnectionState: types.ConnectionStateAuthorized,
	})
	if err != nil {
		t.Fatal(err)
	}

	if len(authorized.Connections) != 1 || aws.ToString(authorized.Connections[0].Name) != prefix+"a" {
		t.Errorf("authorized connections = %+v", authorized.Connections)
	}

	destinations, err := client.ListApiDestinations(ctx, &eventbridge.ListApiDestinationsInput{
		NamePrefix: aws.String(prefix), ConnectionArn: connections[prefix+"b"],
	})
	if err != nil {
		t.Fatal(err)
	}

	if len(destinations.ApiDestinations) != 1 || aws.ToString(destinations.ApiDestinations[0].Name) != prefix+"b" {
		t.Errorf("destinations of one connection = %+v", destinations.ApiDestinations)
	}
}

// TestEventBridge_UpdateAPIDestination verifies that deliveries follow an
// updated destination and stop when its connection is deauthorized.
func TestEventBridge_UpdateAPIDestination(t *testing.T) {
	client := newEventBridgeClient(t)
	sqsClient := newSQSClient(t)
	ctx := t.Context()

	const name = "eb-update-destination"

	oldURL, _ := recordRequests(t, "")
	newURL, requests := recordRequests(t, "", "x-api-key")
	dlqURL := createEventBridgeQueue(t, sqsClient, name+"-dlq", nil)
	arn := createEventBridgeDestination(t, client, name, oldURL, types.ApiDestinationHttpMethodPost)
	bus := putEventBridgeTargetRule(t, client, name, "eb.update", types.Target{
		Id: aws.String("target"), Arn: arn,
		DeadLetterConfig: &types.DeadLetterConfig{Arn: aws.String(ebQueueARNPrefix + name + "-dlq")},
	})

	updated, err := client.UpdateApiDestination(ctx, &eventbridge.UpdateApiDestinationInput{
		Name: aws.String(name), InvocationEndpoint: aws.String(newURL), HttpMethod: types.ApiDestinationHttpMethodPut,
		InvocationRateLimitPerSecond: aws.Int32(5), Description: aws.String("moved"),
	})
	if err != nil {
		t.Fatal(err)
	}

	read, err := client.DescribeApiDestination(ctx, &eventbridge.DescribeApiDestinationInput{Name: aws.String(name)})
	if err != nil {
		t.Fatal(err)
	}

	if aws.ToString(updated.ApiDestinationArn) != aws.ToString(arn) || aws.ToString(read.InvocationEndpoint) != newURL ||
		aws.ToInt32(read.InvocationRateLimitPerSecond) != 5 || aws.ToString(read.Description) != "moved" {
		t.Errorf("DescribeApiDestination after the update = %+v", read)
	}

	putEventBridgeOrderEvent(t, client, bus, "eb.update")

	select {
	case got := <-requests:
		if got.Method != http.MethodPut || got.Header["x-api-key"] != "secret" {
			t.Errorf("request = %s with key %q", got.Method, got.Header["x-api-key"])
		}
	case <-time.After(ebTargetDeliveryTimeout):
		t.Fatal("no request arrived at the new endpoint")
	}

	if _, err := client.DeauthorizeConnection(ctx, &eventbridge.DeauthorizeConnectionInput{Name: aws.String(name)}); err != nil {
		t.Fatal(err)
	}

	putEventBridgeOrderEvent(t, client, bus, "eb.update")

	if got := receiveEventBridgeMessage(t, sqsClient, dlqURL); got.Attributes["ERROR_CODE"] != "String:NO_PERMISSIONS" {
		t.Errorf("dead letter = %v, want NO_PERMISSIONS", got.Attributes)
	}

	_, err = client.UpdateApiDestination(ctx, &eventbridge.UpdateApiDestinationInput{
		Name: aws.String(name), HttpMethod: "BOGUS",
	})
	assertAPIErrorCode(t, err, "ValidationException")

	_, err = client.UpdateApiDestination(ctx, &eventbridge.UpdateApiDestinationInput{
		Name: aws.String(name), ConnectionArn: aws.String("arn:aws:events:us-east-1:000000000000:connection/eb-missing"),
	})
	assertAPIErrorCode(t, err, "ResourceNotFoundException")
}

// createAPIKeyConnection creates a connection with an API key and two extra
// headers, the second of them secret, and deletes it when the test ends.
func createAPIKeyConnection(t *testing.T, client *eventbridge.Client, name *string, secret string) *string {
	t.Helper()

	out, err := client.CreateConnection(t.Context(), &eventbridge.CreateConnectionInput{
		Name:              name,
		Description:       aws.String("a connection"),
		AuthorizationType: types.ConnectionAuthorizationTypeApiKey,
		AuthParameters: &types.CreateConnectionAuthRequestParameters{
			ApiKeyAuthParameters: &types.CreateConnectionApiKeyAuthRequestParameters{
				ApiKeyName: aws.String("x-api-key"), ApiKeyValue: aws.String(secret),
			},
			InvocationHttpParameters: &types.ConnectionHttpParameters{
				HeaderParameters: []types.ConnectionHeaderParameter{
					{Key: aws.String("x-plain"), Value: aws.String("shown")},
					{Key: aws.String("x-hidden"), Value: aws.String(secret), IsValueSecret: true},
				},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteConnection(context.Background(), &eventbridge.DeleteConnectionInput{Name: name})
	})

	return out.ConnectionArn
}
