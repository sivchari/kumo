//go:build integration

package integration

import (
	"context"
	"strings"
	"testing"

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
