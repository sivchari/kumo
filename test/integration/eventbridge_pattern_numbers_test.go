//go:build integration

package integration

import (
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	ebtypes "github.com/aws/aws-sdk-go-v2/service/eventbridge/types"
	"github.com/sivchari/golden"
)

// TestEventBridge_PutEvents_LargeNumbers verifies that an event with a number
// that numeric cannot compare is accepted and not taken for a number.
func TestEventBridge_PutEvents_LargeNumbers(t *testing.T) {
	client := newEventBridgeClient(t)

	const bus = "eb-pattern-numbers"

	putRecordedRules(t, client, bus, map[string]string{
		"numeric": `{"detail":{"n":[{"numeric":[">",0]}]}}`,
		"exists":  `{"detail":{"n":[{"exists":true}]}}`,
	})

	entry := func(detailType, detail string) ebtypes.PutEventsRequestEntry {
		return ebtypes.PutEventsRequestEntry{
			EventBusName: aws.String(bus),
			Source:       aws.String("kumo.test"),
			DetailType:   aws.String(detailType),
			Detail:       aws.String(detail),
		}
	}

	matched := matchedRules(t, client, []ebtypes.PutEventsRequestEntry{
		entry("small", `{"n":5}`),
		entry("too large for a double", `{"n":1e400}`),
		entry("integer beyond 2^53", `{"n":9007199254740993}`),
	})

	golden.New(t).Assert(t.Name(), matched)
}
