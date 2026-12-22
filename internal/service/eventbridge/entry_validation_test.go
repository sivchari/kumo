package eventbridge

import (
	"context"
	"errors"
	"slices"
	"testing"
)

const jsonNull = "null"

// TestMemoryStorage_PutEvents_EntryValidation verifies that an entry that cannot
// be sent fails on its own, without an EventId.
func TestMemoryStorage_PutEvents_EntryValidation(t *testing.T) {
	t.Parallel()

	results, err := NewMemoryStorage().PutEvents(context.Background(), []PutEventsRequestEntry{
		{Source: "s", DetailType: "d", Detail: `{}`},
		{DetailType: "d", Detail: `{}`},
		{Source: "s", Detail: `{}`},
		{Source: "s", DetailType: "d"},
		{Source: "s", DetailType: "d", Detail: `{`},
		{Source: "s", DetailType: "d", Detail: `[1]`},
		{Source: "s", DetailType: "d", Detail: jsonNull},
	})
	if err != nil {
		t.Fatal(err)
	}

	codes := make([]string, len(results))

	for i, result := range results {
		codes[i] = result.ErrorCode

		if (result.EventID == "") == (result.ErrorCode == "") {
			t.Errorf("entry %d = %+v, want either an EventId or an ErrorCode", i, result)
		}
	}

	want := []string{
		"",
		errCodeInvalidArgument, errCodeInvalidArgument, errCodeInvalidArgument,
		errCodeMalformedDetail, errCodeMalformedDetail, errCodeMalformedDetail,
	}
	if !slices.Equal(codes, want) {
		t.Errorf("error codes = %q, want %q", codes, want)
	}
}

// TestMemoryStorage_PutEvents_NoCompleteEntry verifies that the request fails
// when no entry has every required property.
func TestMemoryStorage_PutEvents_NoCompleteEntry(t *testing.T) {
	t.Parallel()

	_, err := NewMemoryStorage().PutEvents(context.Background(), []PutEventsRequestEntry{
		{Source: "s", DetailType: "d"},
		{DetailType: "d", Detail: `{}`},
	})

	var serviceErr *ServiceError
	if !errors.As(err, &serviceErr) || serviceErr.Code != errInvalidParameter {
		t.Errorf("PutEvents() error = %v, want %s", err, errInvalidParameter)
	}
}
