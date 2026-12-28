package lambda

import (
	"fmt"
	"net/http"
	"testing"
)

const (
	sqsARN        = "arn:aws:sqs:us-east-1:000000000000:queue"
	kinesisARN    = "arn:aws:kinesis:us-east-1:000000000000:stream/s"
	dynamoDBARN   = "arn:aws:dynamodb:us-east-1:000000000000:table/t/stream/label"
	mskARN        = "arn:aws:kafka:us-east-1:000000000000:cluster/c/uuid"
	mqARN         = "arn:aws:mq:us-east-1:000000000000:broker:b:b-uuid"
	documentDBARN = "arn:aws:rds:us-east-1:000000000000:cluster:docdb"
	selfManaged   = `"SelfManagedEventSource": {"Endpoints": {"KAFKA_BOOTSTRAP_SERVERS": ["b:9092"]}}`
)

// sourceSettings returns the settings of a mapping of source with more settings.
func sourceSettings(source, more string) string {
	out := fmt.Sprintf(`{"EventSourceArn": %q`, source)
	if source == "" {
		out = "{" + selfManaged
	}

	if more != "" {
		out += ", " + more
	}

	return out + "}"
}

func newMappingService(t *testing.T) *Service {
	t.Helper()

	return newVersionedService(t, newTestStorageWithFunctions(t, testFunctionName))
}

func TestEventSourceMapping_SettingsOfEachSource(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct{ name, source, settings string }{
		{"SQS", sqsARN, `"ScalingConfig": {"MaximumConcurrency": 2},
			"FunctionResponseTypes": ["ReportBatchItemFailures"],
			"FilterCriteria": {"Filters": [{"Pattern": "{\"body\":{\"a\":[1]}}"}]},
			"KMSKeyArn": "arn:aws:kms:us-east-1:000000000000:key/k",
			"MetricsConfig": {"Metrics": ["EventCount"]}`},
		{"SQS provisioned", sqsARN, `"ProvisionedPollerConfig": {"MinimumPollers": 2, "MaximumPollers": 10000}`},
		{"Kinesis", kinesisARN, `"BisectBatchOnFunctionError": true,
			"DestinationConfig": {"OnFailure": {"Destination": "arn:aws:sqs:us-east-1:000000000000:dlq"}},
			"MaximumRecordAgeInSeconds": 60, "MaximumRetryAttempts": 0,
			"ParallelizationFactor": 10, "TumblingWindowInSeconds": 0`},
		{"DynamoDB", dynamoDBARN, `"MaximumRecordAgeInSeconds": 604800, "MaximumRetryAttempts": 10000,
			"TumblingWindowInSeconds": 900`},
		{"MSK", mskARN, `"Topics": ["topic"], "MaximumRetryAttempts": 3,
			"AmazonManagedKafkaEventSourceConfig": {"ConsumerGroupId": "g"},
			"ProvisionedPollerConfig": {"MinimumPollers": 1, "MaximumPollers": 2000, "PollerGroupName": "p"},
			"LoggingConfig": {"SystemLogLevel": "WARN"},
			"MetricsConfig": {"Metrics": ["EventCount", "ErrorCount", "KafkaMetrics"]}`},
		{"self-managed Kafka", "", `"BisectBatchOnFunctionError": true,
			"DestinationConfig": {"OnFailure": {"Destination": "kafka://dead"}}`},
		{"MQ", mqARN, `"Queues": ["q"], "FilterCriteria": {"Filters": [{"Pattern": "{}"}]}`},
		{"DocumentDB", documentDBARN, `"DocumentDBEventSourceConfig":
			{"DatabaseName": "db", "CollectionName": "c", "FullDocument": "UpdateLookup"}`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc := newMappingService(t)
			created := createMapping(t, svc, sourceSettings(tt.source, tt.settings), http.StatusCreated)
			want := "{" + tt.settings + "}"

			expectSettings(t, "create", created, want)

			path := fmt.Sprintf("%s/%s", mappingsPath, created["UUID"])
			expectSettings(t, "get", callMapping(t, svc.GetEventSourceMapping, http.MethodGet, path, "", http.StatusOK), want)

			updated := callMapping(t, svc.UpdateEventSourceMapping, http.MethodPut, path, `{"Enabled": false}`, http.StatusOK)
			expectSettings(t, "update", updated, want)
		})
	}
}

func TestEventSourceMapping_Defaults(t *testing.T) {
	t.Parallel()

	stream := []string{"BisectBatchOnFunctionError", "MaximumRecordAgeInSeconds", "MaximumRetryAttempts", "ParallelizationFactor"}

	for _, source := range []string{kinesisARN, dynamoDBARN} {
		created := createMapping(t, newMappingService(t), sourceSettings(source, ""), http.StatusCreated)
		expectSettings(t, source, created, `{"BisectBatchOnFunctionError": false, "MaximumRecordAgeInSeconds": -1,
			"MaximumRetryAttempts": -1, "ParallelizationFactor": 1}`)
	}

	created := createMapping(t, newMappingService(t), sourceSettings(sqsARN, ""), http.StatusCreated)
	for _, name := range append(stream, "TumblingWindowInSeconds", "DestinationConfig", "FunctionResponseTypes") {
		if value, ok := created[name]; ok {
			t.Errorf("SQS: %s = %v, want none", name, value)
		}
	}
}

func TestEventSourceMapping_InvalidSettings(t *testing.T) {
	t.Parallel()

	const onFailure = `"DestinationConfig": {"OnFailure": {"Destination": "arn:aws:sqs:us-east-1:000000000000:q"}}`

	for _, tt := range []struct{ name, source, settings string }{
		{"bisect on SQS", sqsARN, `"BisectBatchOnFunctionError": true`},
		{"destination on SQS", sqsARN, onFailure},
		{"retries on SQS", sqsARN, `"MaximumRetryAttempts": 0`},
		{"record age on MQ", mqARN, `"MaximumRecordAgeInSeconds": 60`},
		{"parallelization on MSK", mskARN, `"ParallelizationFactor": 2`},
		{"tumbling window on Kafka", "", `"TumblingWindowInSeconds": 1`},
		{"response types on MQ", mqARN, `"FunctionResponseTypes": ["ReportBatchItemFailures"]`},
		{"filters on DocumentDB", documentDBARN, `"FilterCriteria": {"Filters": [{"Pattern": "{}"}]}`},
		{"scaling on Kinesis", kinesisARN, `"ScalingConfig": {"MaximumConcurrency": 2}`},
		{"pollers on DynamoDB", dynamoDBARN, `"ProvisionedPollerConfig": {"MinimumPollers": 2}`},
		{"logging on SQS", sqsARN, `"LoggingConfig": {"SystemLogLevel": "WARN"}`},
		{"queues on SQS", sqsARN, `"Queues": ["q"]`},
		{"DocumentDB config on SQS", sqsARN, `"DocumentDBEventSourceConfig": {"DatabaseName": "d"}`},
		{"MSK config on Kinesis", kinesisARN, `"AmazonManagedKafkaEventSourceConfig": {"ConsumerGroupId": "g"}`},
		{"record age under a minute", kinesisARN, `"MaximumRecordAgeInSeconds": 59`},
		{"record age too long", kinesisARN, `"MaximumRecordAgeInSeconds": 604801`},
		{"retries below infinite", kinesisARN, `"MaximumRetryAttempts": -2`},
		{"too many retries", kinesisARN, `"MaximumRetryAttempts": 10001`},
		{"no parallelization", kinesisARN, `"ParallelizationFactor": 0`},
		{"too much parallelization", kinesisARN, `"ParallelizationFactor": 11`},
		{"negative window", kinesisARN, `"TumblingWindowInSeconds": -1`},
		{"window too long", kinesisARN, `"TumblingWindowInSeconds": 901`},
		{"concurrency of one", sqsARN, `"ScalingConfig": {"MaximumConcurrency": 1}`},
		{"concurrency too high", sqsARN, `"ScalingConfig": {"MaximumConcurrency": 1001}`},
		{"one SQS poller", sqsARN, `"ProvisionedPollerConfig": {"MinimumPollers": 1}`},
		{"too many Kafka pollers", mskARN, `"ProvisionedPollerConfig": {"MaximumPollers": 2001}`},
		{"minimum above maximum", mskARN, `"ProvisionedPollerConfig": {"MinimumPollers": 5, "MaximumPollers": 4}`},
		{"success destination", kinesisARN, `"DestinationConfig": {"OnSuccess": {"Destination": "arn:aws:x"}}`},
		{"destination not an ARN", kinesisARN, `"DestinationConfig": {"OnFailure": {"Destination": "queue"}}`},
		{"unknown response type", sqsARN, `"FunctionResponseTypes": ["Other"]`},
		{"unknown full document", documentDBARN, `"DocumentDBEventSourceConfig": {"FullDocument": "All"}`},
		{"six filters", sqsARN, `"FilterCriteria": {"Filters": [{"Pattern": "{}"}, {"Pattern": "{}"},
			{"Pattern": "{}"}, {"Pattern": "{}"}, {"Pattern": "{}"}, {"Pattern": "{}"}]}`},
		{"pattern not JSON", sqsARN, `"FilterCriteria": {"Filters": [{"Pattern": "a"}]}`},
		{"unknown metric", sqsARN, `"MetricsConfig": {"Metrics": ["Other"]}`},
		{"Kafka metric on SQS", sqsARN, `"MetricsConfig": {"Metrics": ["ErrorCount"]}`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := createMapping(t, newMappingService(t), sourceSettings(tt.source, tt.settings), http.StatusBadRequest)
			expectSettings(t, tt.name, got, `{"Type": "InvalidParameterValueException"}`)
		})
	}
}

func TestEventSourceMapping_UpdateSettings(t *testing.T) {
	t.Parallel()

	svc := newMappingService(t)
	created := createMapping(t, svc, sourceSettings(kinesisARN, `"MaximumRetryAttempts": 5, "TumblingWindowInSeconds": 5,
		"FunctionResponseTypes": ["ReportBatchItemFailures"], "KMSKeyArn": "arn:aws:kms:us-east-1:000000000000:key/k",
		"FilterCriteria": {"Filters": [{"Pattern": "{}"}]}, "MetricsConfig": {"Metrics": ["EventCount"]},
		"DestinationConfig": {"OnFailure": {"Destination": "arn:aws:sqs:us-east-1:000000000000:q"}}`), http.StatusCreated)
	path := fmt.Sprintf("%s/%s", mappingsPath, created["UUID"])

	updated := callMapping(t, svc.UpdateEventSourceMapping, http.MethodPut, path, `{"MaximumRetryAttempts": 0,
		"TumblingWindowInSeconds": 0, "BisectBatchOnFunctionError": true, "ParallelizationFactor": 2,
		"MaximumRecordAgeInSeconds": 3600}`, http.StatusOK)
	changed := `{"MaximumRetryAttempts": 0, "TumblingWindowInSeconds": 0, "BisectBatchOnFunctionError": true,
		"ParallelizationFactor": 2, "MaximumRecordAgeInSeconds": 3600}`
	expectSettings(t, "update", updated, changed)

	// A refused update changes nothing.
	callMapping(t, svc.UpdateEventSourceMapping, http.MethodPut, path,
		`{"ParallelizationFactor": 3, "TumblingWindowInSeconds": 901}`, http.StatusBadRequest)
	expectSettings(t, "get", callMapping(t, svc.GetEventSourceMapping, http.MethodGet, path, "", http.StatusOK), changed)

	removed := callMapping(t, svc.UpdateEventSourceMapping, http.MethodPut, path, `{"FunctionResponseTypes": [],
		"KMSKeyArn": "", "FilterCriteria": {}, "MetricsConfig": {}, "DestinationConfig": {"OnFailure": {}}}`, http.StatusOK)

	for _, name := range []string{"FunctionResponseTypes", "KMSKeyArn", "FilterCriteria", "MetricsConfig", "DestinationConfig"} {
		if value, ok := removed[name]; ok {
			t.Errorf("removed: %s = %v, want none", name, value)
		}
	}

	expectSettings(t, "removed", removed, changed)
}

func TestEventSourceMapping_MSKConsumerGroup(t *testing.T) {
	t.Parallel()

	svc := newMappingService(t)
	config := `"AmazonManagedKafkaEventSourceConfig": {"ConsumerGroupId": "g"}`
	created := createMapping(t, svc, sourceSettings(mskARN, config), http.StatusCreated)
	path := fmt.Sprintf("%s/%s", mappingsPath, created["UUID"])

	// The ID is unique among all Kafka event sources, and for life.
	createMapping(t, svc, sourceSettings("", `"SelfManagedKafkaEventSourceConfig": {"ConsumerGroupId": "g"}`), http.StatusConflict)
	callMapping(t, svc.UpdateEventSourceMapping, http.MethodPut, path,
		`{"AmazonManagedKafkaEventSourceConfig": {"ConsumerGroupId": "other"}}`, http.StatusBadRequest)

	registry := `{"AmazonManagedKafkaEventSourceConfig": {"SchemaRegistryConfig": {"SchemaRegistryURI": "r"}}}`
	updated := callMapping(t, svc.UpdateEventSourceMapping, http.MethodPut, path, registry, http.StatusOK)
	expectSettings(t, "update", updated, `{"AmazonManagedKafkaEventSourceConfig":
		{"ConsumerGroupId": "g", "SchemaRegistryConfig": {"SchemaRegistryURI": "r"}}}`)
}
