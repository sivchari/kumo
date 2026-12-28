package lambda

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
)

// kumo v0.35.0 took any batch size, and saved this much of a mapping.
func TestUpdateEventSourceMapping_SavedBeforeBatchRules(t *testing.T) {
	t.Parallel()

	const uuid = "0ad5aa5e-1f2b-4c3d-8e9f-000000000001"

	snapshot := fmt.Sprintf(`{"functions": {%[1]q: {"FunctionName": %[1]q, "FunctionArn": "arn"}},
		"eventSourceMappings": {%[2]q: {"UUID": %[2]q, "FunctionArn": "arn", "EventSourceArn": %[3]q,
		"State": "Enabled", "Enabled": true, "BatchSize": 100}}}`, testFunctionName, uuid, sqsARN)

	const noWindow = `{"MaximumBatchingWindowInSeconds": 0}`

	for _, tt := range []struct {
		request string
		status  int
	}{
		{`{"Enabled": false}`, http.StatusOK},
		{fmt.Sprintf(`{"FunctionName": %q}`, testFunctionName), http.StatusOK},
		{`{"BatchSize": 100}`, refused},
		{noWindow, refused},
		{`{"MaximumBatchingWindowInSeconds": 1}`, http.StatusOK},
	} {
		t.Run(tt.request, func(t *testing.T) {
			t.Parallel()

			storage := NewMemoryStorage(defaultBaseURL)
			if err := json.Unmarshal([]byte(snapshot), storage); err != nil {
				t.Fatalf("unmarshal: %v", err)
			}

			callMapping(t, newVersionedService(t, storage).UpdateEventSourceMapping,
				http.MethodPut, mappingsPath+"/"+uuid, tt.request, tt.status)
		})
	}
}

const (
	fifoARN = sqsARN + ".fifo"

	// accepted and refused are the statuses of a create with the settings.
	accepted = http.StatusCreated
	refused  = http.StatusBadRequest

	provisioned = `"ProvisionedPollerConfig": {"MinimumPollers": 2}`
)

func TestCreateEventSourceMapping_BatchLimits(t *testing.T) {
	t.Parallel()

	const (
		window = `"MaximumBatchingWindowInSeconds": %d`
		both   = `"BatchSize": %d, "MaximumBatchingWindowInSeconds": %d`
	)

	for _, tt := range []struct {
		name, source, settings string
		status                 int
	}{
		{"negative size", sqsARN, `"BatchSize": -1`, refused},
		{"size over the limit", kinesisARN, `"BatchSize": 10001`, refused},
		{"largest size", kinesisARN, `"BatchSize": 10000`, accepted},
		{"negative window", kinesisARN, fmt.Sprintf(window, -1), refused},
		{"window over the limit", sqsARN, fmt.Sprintf(window, 301), refused},
		{"largest window", sqsARN, fmt.Sprintf(window, 300), accepted},
		{"SQS 10 without a window", sqsARN, `"BatchSize": 10`, accepted},
		{"SQS 11 without a window", sqsARN, `"BatchSize": 11`, refused},
		{"SQS 11 with a window", sqsARN, fmt.Sprintf(both, 11, 1), accepted},
		{"SQS 10000 with a window", sqsARN, fmt.Sprintf(both, 10000, 1), accepted},
		// The CDK gives its stream mappings these.
		{"stream 100 without a window", kinesisARN, `"BatchSize": 100`, accepted},
		{"FIFO defaults", fifoARN, `"Enabled": true`, accepted},
		{"FIFO over 10", fifoARN, fmt.Sprintf(both, 11, 1), refused},
		{"FIFO with a window", fifoARN, fmt.Sprintf(window, 1), refused},
		{"provisioned FIFO", fifoARN, fmt.Sprintf(both, 100, 1) + ", " + provisioned, accepted},
		{"provisioned FIFO without a window", fifoARN, `"BatchSize": 11, ` + provisioned, refused},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			createMapping(t, newMappingService(t), sourceSettings(tt.source, tt.settings), tt.status)
		})
	}
}

func TestUpdateEventSourceMapping_BatchLimits(t *testing.T) {
	t.Parallel()

	svc := newMappingService(t)
	created := createMapping(t, svc, sourceSettings(sqsARN, `"Enabled": true`), accepted)
	path := fmt.Sprintf("%s/%s", mappingsPath, created["UUID"])

	for _, tt := range []struct {
		request string
		status  int
	}{
		{`{"BatchSize": -1}`, refused},
		{`{"BatchSize": 50}`, refused},
		{`{"BatchSize": 50, "MaximumBatchingWindowInSeconds": 1}`, http.StatusOK},
		{`{"MaximumBatchingWindowInSeconds": 0}`, refused},
		{`{"BatchSize": 10, "MaximumBatchingWindowInSeconds": 0}`, http.StatusOK},
	} {
		callMapping(t, svc.UpdateEventSourceMapping, http.MethodPut, path, tt.request, tt.status)
	}
}
