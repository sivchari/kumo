//go:build integration

package integration

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/eventbridge"
	ebtypes "github.com/aws/aws-sdk-go-v2/service/eventbridge/types"
	"github.com/aws/smithy-go"
	"github.com/sivchari/golden"
)

// TestEventBridge_PutEvents_FailedEntries verifies that the entries that cannot
// be sent fail on their own.
func TestEventBridge_PutEvents_FailedEntries(t *testing.T) {
	client := newEventBridgeClient(t)

	entry := func(source, detailType, detail string) ebtypes.PutEventsRequestEntry {
		return ebtypes.PutEventsRequestEntry{
			Source:     aws.String(source),
			DetailType: aws.String(detailType),
			Detail:     aws.String(detail),
		}
	}

	out, err := client.PutEvents(t.Context(), &eventbridge.PutEventsInput{Entries: []ebtypes.PutEventsRequestEntry{
		entry("test.failed.entries", "Sent", `{}`),
		entry("", "NoSource", `{}`),
		entry("test.failed.entries", "", `{}`),
		entry("test.failed.entries", "NoDetail", ""),
		entry("test.failed.entries", "Malformed", `{"a":`),
		entry("test.failed.entries", "NotAnObject", `[1]`),
	}})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("EventId", "ResultMetadata")).Assert(t.Name(), out)

	for i, result := range out.Entries {
		if (result.EventId == nil) == (result.ErrorCode == nil) {
			t.Errorf("entry %d has EventId %q and ErrorCode %q, want one of them", i, aws.ToString(result.EventId), aws.ToString(result.ErrorCode))
		}
	}

	_, err = client.PutEvents(t.Context(), &eventbridge.PutEventsInput{Entries: []ebtypes.PutEventsRequestEntry{
		entry("test.failed.entries", "NoDetail", ""),
	}})
	assertAPIErrorCode(t, err, "ValidationException")
}

// TestEventBridge_PutEvents_RequestLimits verifies the number of entries and
// the total size a PutEvents request can have.
func TestEventBridge_PutEvents_RequestLimits(t *testing.T) {
	client := newEventBridgeClient(t)

	const (
		source     = "test.request.limits"
		detailType = "Limits"
		resource   = "arn:aws:s3:::limits"
		limit      = 1 << 20
		// timeSize is what a specified Time counts towards the size.
		timeSize = 14
	)

	// sized returns an entry of the size EventBridge calculates for it.
	sized := func(size int) ebtypes.PutEventsRequestEntry {
		padding := size - timeSize - len(source) - len(detailType) - len(resource) - len(`{"p":""}`)

		return ebtypes.PutEventsRequestEntry{
			Time:       aws.Time(time.Unix(0, 0)),
			Source:     aws.String(source),
			DetailType: aws.String(detailType),
			Resources:  []string{resource},
			Detail:     aws.String(`{"p":"` + strings.Repeat("x", padding) + `"}`),
		}
	}

	results := map[string]string{}

	for name, entries := range map[string][]ebtypes.PutEventsRequestEntry{
		"no entries":     {},
		"ten entries":    slices.Repeat([]ebtypes.PutEventsRequestEntry{sized(1024)}, 10),
		"eleven entries": slices.Repeat([]ebtypes.PutEventsRequestEntry{sized(1024)}, 11),
		"at the limit":   {sized(limit)},
		"over the limit": {sized(limit + 1)},
		"together at it": {sized(limit / 2), sized(limit / 2)},
		"together over":  {sized(limit / 2), sized(limit/2 + 1)},
	} {
		out, err := client.PutEvents(t.Context(), &eventbridge.PutEventsInput{Entries: entries})
		if err == nil {
			if out.FailedEntryCount != 0 {
				t.Fatalf("%s: %d entries failed", name, out.FailedEntryCount)
			}

			results[name] = "accepted"

			continue
		}

		var apiErr smithy.APIError
		if !errors.As(err, &apiErr) {
			t.Fatalf("%s: PutEvents() error = %v, want an API error", name, err)
		}

		results[name] = apiErr.ErrorCode() + ": " + apiErr.ErrorMessage()
	}

	golden.New(t).Assert(t.Name(), results)
}
