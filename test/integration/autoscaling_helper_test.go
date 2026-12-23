//go:build integration

package integration

import (
	"errors"
	"regexp"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/autoscaling"
	"github.com/aws/aws-sdk-go-v2/service/autoscaling/types"
	"github.com/aws/smithy-go"
)

var asgTimestampPattern = regexp.MustCompile(`\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}Z`)

// stableCause replaces the time and the instance IDs of the cause of an
// activity, which differ between runs.
func stableCause(cause string) string {
	return asgInstanceIDPattern.ReplaceAllString(asgTimestampPattern.ReplaceAllString(cause, "*"), "i-*")
}

// stabilizeCauses applies stableCause to every activity a response carries, so
// that goldens can record the causes.
func stabilizeCauses(value any) {
	var activities []*types.Activity

	switch out := value.(type) {
	case *autoscaling.DescribeScalingActivitiesOutput:
		for i := range out.Activities {
			activities = append(activities, &out.Activities[i])
		}
	case *autoscaling.DetachInstancesOutput:
		for i := range out.Activities {
			activities = append(activities, &out.Activities[i])
		}
	case *autoscaling.TerminateInstanceInAutoScalingGroupOutput:
		activities = append(activities, out.Activity)
	}

	for _, activity := range activities {
		activity.Cause = aws.String(stableCause(aws.ToString(activity.Cause)))
	}
}

// normalizeToken replaces a value that differs between runs in the message of
// an API error, so that goldens can record the message.
func normalizeToken(err error, value string) error {
	return rewriteMessage(err, func(message string) string {
		return strings.ReplaceAll(message, value, "*")
	})
}

// normalizeCooldown drops the time a cooldown ends from its message.
func normalizeCooldown(err error) error {
	return rewriteMessage(err, func(message string) string {
		before, _, _ := strings.Cut(message, " until ")

		return before
	})
}

func rewriteMessage(err error, rewrite func(string) string) error {
	var apiErr smithy.APIError
	if !errors.As(err, &apiErr) {
		return err
	}

	return &smithy.GenericAPIError{Code: apiErr.ErrorCode(), Message: rewrite(apiErr.ErrorMessage())}
}
