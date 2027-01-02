//go:build integration

package integration

import (
	"context"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/eventbridge"
	"github.com/sivchari/golden"
)

// put-targets takes the KinesisParameters of a stream target.
func TestCLI_Events_KinesisTarget(t *testing.T) {
	name := "test-cli-events-kinesis"

	runCLI(t, "events", "create-event-bus", "--name", name)
	runCLI(t, "events", "put-rule", "--name", name, "--event-bus-name", name, "--event-pattern", `{"source":["cli.test"]}`)

	client := newEventBridgeClient(t)
	t.Cleanup(func() {
		ctx := context.Background()
		_, _ = client.RemoveTargets(ctx, &eventbridge.RemoveTargetsInput{
			Rule: aws.String(name), EventBusName: aws.String(name), Ids: []string{"stream"},
		})
		_, _ = client.DeleteRule(ctx, &eventbridge.DeleteRuleInput{Name: aws.String(name), EventBusName: aws.String(name)})
		_, _ = client.DeleteEventBus(ctx, &eventbridge.DeleteEventBusInput{Name: aws.String(name)})
	})

	targets := `[{"Id":"stream","Arn":"` + kinesisARNPrefix + name + `","KinesisParameters":{"PartitionKeyPath":"$.detail.id"}}]`
	runCLI(t, "events", "put-targets", "--rule", name, "--event-bus-name", name, "--targets", targets)

	listed := runCLI(t, "events", "list-targets-by-rule", "--rule", name, "--event-bus-name", name)
	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name(), listed)
}
