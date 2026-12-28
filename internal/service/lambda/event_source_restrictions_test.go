package lambda

import (
	"fmt"
	"net/http"
	"testing"
)

func TestCreateEventSourceMapping_Restrictions(t *testing.T) {
	t.Parallel()

	const (
		queueMode = `"SelfManagedKafkaEventSourceConfig": {"ConsumptionMode": "Queue"}`
		grouped   = `"ProvisionedPollerConfig": {"PollerGroupName": "group"}`
	)

	for _, tt := range []struct {
		name, source, settings string
		status                 int
	}{
		{"queue mode", "", queueMode, accepted},
		{"queue mode with a window", "", queueMode + `, "MaximumBatchingWindowInSeconds": 1`, refused},
		{"queue mode retrying for ever", "", queueMode + `, "MaximumRetryAttempts": -1`, refused},
		{"queue mode retrying once", "", queueMode + `, "MaximumRetryAttempts": 1`, accepted},
		{"poller group of MSK", mskARN, grouped, accepted},
		{"poller group of self-managed Kafka", "", grouped, accepted},
		{"poller group of SQS", sqsARN, grouped, refused},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			createMapping(t, newMappingService(t), sourceSettings(tt.source, tt.settings), tt.status)
		})
	}
}

func TestUpdateEventSourceMapping_EmptyLoggingConfigRemovesIt(t *testing.T) {
	t.Parallel()

	svc := newMappingService(t)
	created := createMapping(t, svc,
		sourceSettings(mskARN, `"LoggingConfig": {"SystemLogLevel": "WARN"}`), accepted)
	path := fmt.Sprintf("%s/%s", mappingsPath, created["UUID"])

	updated := callMapping(t, svc.UpdateEventSourceMapping, http.MethodPut, path, `{"LoggingConfig": {}}`, http.StatusOK)
	if got, ok := updated["LoggingConfig"]; ok {
		t.Errorf("LoggingConfig = %v, want none", got)
	}
}
