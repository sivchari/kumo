//go:build integration

package integration

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	awshttp "github.com/aws/aws-sdk-go-v2/aws/transport/http"
	"github.com/aws/aws-sdk-go-v2/service/eventbridge"
	"github.com/aws/smithy-go"
	"github.com/sivchari/golden"
)

// The API reference gives HTTP 400 for every client error of EventBridge,
// including missing and existing resources.
func TestEventBridge_ClientErrorStatus(t *testing.T) {
	client := newEventBridgeClient(t)
	bus, missing := uniqueName("test-error-status-bus"), uniqueName("test-error-status-missing")

	_, err := client.CreateEventBus(t.Context(), &eventbridge.CreateEventBusInput{Name: aws.String(bus)})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteEventBus(context.Background(), &eventbridge.DeleteEventBusInput{Name: aws.String(bus)})
	})

	errorsByCall := map[string]string{}

	_, err = client.CreateEventBus(t.Context(), &eventbridge.CreateEventBusInput{Name: aws.String(bus)})
	errorsByCall["CreateEventBus of an existing bus"] = eventBridgeErrorStatus(t, err)

	_, err = client.DescribeEventBus(t.Context(), &eventbridge.DescribeEventBusInput{Name: aws.String(missing)})
	errorsByCall["DescribeEventBus of a missing bus"] = eventBridgeErrorStatus(t, err)

	_, err = client.DescribeRule(t.Context(), &eventbridge.DescribeRuleInput{Name: aws.String(missing)})
	errorsByCall["DescribeRule of a missing rule"] = eventBridgeErrorStatus(t, err)

	_, err = client.ListRules(t.Context(), &eventbridge.ListRulesInput{EventBusName: aws.String(missing)})
	errorsByCall["ListRules of a missing bus"] = eventBridgeErrorStatus(t, err)

	golden.New(t).Assert(t.Name(), errorsByCall)
}

// eventBridgeErrorStatus returns the code and HTTP status of err.
func eventBridgeErrorStatus(t *testing.T, err error) string {
	t.Helper()

	var apiErr smithy.APIError

	var respErr *awshttp.ResponseError

	if !errors.As(err, &apiErr) || !errors.As(err, &respErr) {
		t.Fatalf("expected an API error response, got %v", err)
	}

	return fmt.Sprintf("%s %d", apiErr.ErrorCode(), respErr.HTTPStatusCode())
}
