package lambda

import (
	"fmt"
	"net/http"
	"testing"
)

// The defaults per source:
// https://docs.aws.amazon.com/lambda/latest/api/API_CreateEventSourceMapping.html
func TestCreateEventSourceMapping_DefaultBatchSize(t *testing.T) {
	t.Parallel()

	const prefix = ":ap-northeast-1:000000000000:"

	for _, tt := range []struct {
		name, source, settings string
		want                   float64
	}{
		{"SQS", "arn:aws:sqs" + prefix + "queue", "", 10},
		{"Kinesis", "arn:aws:kinesis" + prefix + "stream/name", "", 100},
		{"DynamoDB", "arn:aws:dynamodb" + prefix + "table/name/stream/label", "", 100},
		{"MSK", "arn:aws:kafka" + prefix + "cluster/name/id", "", 100},
		{"Amazon MQ", "arn:aws:mq" + prefix + "broker:name:id", "", 100},
		{"DocumentDB", "arn:aws:rds" + prefix + "cluster:name", "", 100},
		{"SQS given", "arn:aws:sqs" + prefix + "queue", `,"BatchSize":5`, 5},
		{"Kinesis given", "arn:aws:kinesis" + prefix + "stream/name", `,"BatchSize":5`, 5},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc := newVersionedService(t, newTestStorageWithFunctions(t, testFunctionName))
			settings := fmt.Sprintf(`{"EventSourceArn":%q%s}`, tt.source, tt.settings)

			if got := createMapping(t, svc, settings, http.StatusCreated)["BatchSize"]; got != tt.want {
				t.Errorf("BatchSize = %v, want %v", got, tt.want)
			}
		})
	}
}
