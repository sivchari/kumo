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

	// A mapping of a Kinesis stream has to say where to start.
	if source == kinesisARN {
		out += `, "StartingPosition": "LATEST"`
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

// Each kind of event source accepts the settings it has, so that a
// configuration that applies on AWS applies on kumo.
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

			created := createMapping(t, newMappingService(t), sourceSettings(tt.source, tt.settings), http.StatusCreated)
			expectSettings(t, "create", created, "{"+tt.settings+"}")
		})
	}
}

// Streams have processing defaults that queues do not.
func TestEventSourceMapping_Defaults(t *testing.T) {
	t.Parallel()

	created := createMapping(t, newMappingService(t), sourceSettings(kinesisARN, ""), http.StatusCreated)
	expectSettings(t, "Kinesis", created, `{"BisectBatchOnFunctionError": false, "MaximumRecordAgeInSeconds": -1,
		"MaximumRetryAttempts": -1, "ParallelizationFactor": 1}`)

	created = createMapping(t, newMappingService(t), sourceSettings(sqsARN, ""), http.StatusCreated)
	for _, name := range []string{"MaximumRetryAttempts", "ParallelizationFactor", "DestinationConfig"} {
		if value, ok := created[name]; ok {
			t.Errorf("SQS: %s = %v, want none", name, value)
		}
	}
}

// One refusal for each of the checks on the settings.
func TestEventSourceMapping_InvalidSettings(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct{ name, source, settings string }{
		{"setting of another source", kinesisARN, `"ScalingConfig": {"MaximumConcurrency": 2}`},
		{"number out of range", kinesisARN, `"ParallelizationFactor": 11`},
		{"record age under a minute", kinesisARN, `"MaximumRecordAgeInSeconds": 59`},
		{"minimum pollers above maximum", mskARN, `"ProvisionedPollerConfig": {"MinimumPollers": 5, "MaximumPollers": 4}`},
		{"destination not an ARN", kinesisARN, `"DestinationConfig": {"OnFailure": {"Destination": "queue"}}`},
		{"unknown response type", sqsARN, `"FunctionResponseTypes": ["Other"]`},
		{"filter pattern not JSON", sqsARN, `"FilterCriteria": {"Filters": [{"Pattern": "a"}]}`},
		{"unknown metric", mskARN, `"MetricsConfig": {"Metrics": ["Other"]}`},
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
