//go:build integration

package integration

import (
	"errors"
	"net/http"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	awshttp "github.com/aws/aws-sdk-go-v2/aws/transport/http"
	"github.com/aws/aws-sdk-go-v2/service/eventbridge"
)

// The API reference gives HTTP 400 for every client error of EventBridge,
// including missing resources.
func TestEventBridge_ClientErrorStatus(t *testing.T) {
	_, err := newEventBridgeClient(t).DescribeRule(t.Context(), &eventbridge.DescribeRuleInput{
		Name: aws.String(uniqueName("test-error-status-missing")),
	})

	var respErr *awshttp.ResponseError
	if !errors.As(err, &respErr) || respErr.HTTPStatusCode() != http.StatusBadRequest {
		t.Errorf("DescribeRule of a missing rule = %v, want HTTP 400", err)
	}
}
