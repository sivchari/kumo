package lambda

import (
	"fmt"
	"net/http"
	"testing"
)

func TestCreateEventSourceMapping_EventSource(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name, source string
		status       int
	}{
		{"none", "", http.StatusBadRequest},
		{"empty ARN", `,"EventSourceArn":""`, http.StatusBadRequest},
		{"null self-managed", `,"SelfManagedEventSource":null`, http.StatusBadRequest},
		{"ARN", `,"EventSourceArn":"arn:aws:sqs:ap-northeast-1:000000000000:queue"`, http.StatusCreated},
		{
			"self-managed Kafka",
			`,"SelfManagedEventSource":{"Endpoints":{"KAFKA_BOOTSTRAP_SERVERS":["broker:9092"]}},"Topics":["topic"]`,
			http.StatusCreated,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc := newVersionedService(t, newTestStorageWithFunctions(t, testFunctionName))
			body := fmt.Sprintf(`{"FunctionName":%q%s}`, testFunctionName, tt.source)

			rec := serve(t, svc.CreateEventSourceMapping, http.MethodPost, "", body)
			expect(t, "create "+body, rec, tt.status)
		})
	}
}
