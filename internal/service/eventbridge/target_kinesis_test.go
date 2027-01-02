package eventbridge

import (
	"errors"
	"testing"
)

// An event that has nothing to partition its record by is not delivered under a
// made-up key: it fails for good, which sends it to the dead-letter queue.
func TestPartitionKey(t *testing.T) {
	t.Parallel()

	event := []byte(`{"id":"e-1","detail":{"name":"n","number":12345678901234567890,"empty":"","object":{}}}`)

	for _, tt := range []struct {
		name, path, want string
	}{
		{name: "event ID without parameters", want: "e-1"},
		{name: "string", path: "$.detail.name", want: "n"},
		{name: "number as written", path: "$.detail.number", want: "12345678901234567890"},
		{name: "missing", path: "$.detail.other"},
		{name: "empty string", path: "$.detail.empty"},
		{name: "object", path: "$.detail.object"},
	} {
		var params *KinesisParameters
		if tt.path != "" {
			params = &KinesisParameters{PartitionKeyPath: tt.path}
		}

		got, err := partitionKey(params, event)
		if got != tt.want {
			t.Errorf("%s: key = %q, want %q", tt.name, got, tt.want)
		}

		var failure *DeliveryError
		if tt.want == "" && (!errors.As(err, &failure) || failure.Retryable) {
			t.Errorf("%s: error = %v, want one that is not retried", tt.name, err)
		}
	}
}
