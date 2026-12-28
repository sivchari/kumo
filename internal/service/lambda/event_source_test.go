package lambda

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

const (
	mappingsPath = "/2015-03-31/event-source-mappings"

	// kafkaSettings are the settings of a self-managed Apache Kafka mapping.
	kafkaSettings = `{
		"SelfManagedEventSource": {"Endpoints": {"KAFKA_BOOTSTRAP_SERVERS": ["b:9092", "a:9092"]}},
		"Topics": ["topic"],
		"SourceAccessConfigurations": [{"Type": "SASL_SCRAM_512_AUTH", "URI": "secret"}],
		"SelfManagedKafkaEventSourceConfig": {
			"ConsumerGroupId": "group",
			"SchemaRegistryConfig": {"SchemaRegistryURI": "registry"}
		},
		"StartingPosition": "AT_TIMESTAMP",
		"StartingPositionTimestamp": 1700000000
	}`
)

// jsonObject decodes a JSON object.
func jsonObject(t *testing.T, data []byte) map[string]any {
	t.Helper()

	var object map[string]any
	if err := json.Unmarshal(data, &object); err != nil {
		t.Fatalf("decode %s: %v", data, err)
	}

	return object
}

// callMapping sends a request to an event source mapping handler and returns
// the response, which must have the status.
func callMapping(t *testing.T, handler http.HandlerFunc, method, path, body string, status int) map[string]any {
	t.Helper()

	rec := httptest.NewRecorder()
	handler(rec, httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body)))
	expect(t, method+" "+path+" "+body, rec, status)

	return jsonObject(t, rec.Body.Bytes())
}

// createMapping creates a mapping of testFunctionName from a JSON object of
// further settings.
func createMapping(t *testing.T, svc *Service, settings string, status int) map[string]any {
	t.Helper()

	request := jsonObject(t, []byte(settings))
	request["FunctionName"] = testFunctionName

	body, err := json.Marshal(request)
	if err != nil {
		t.Fatalf("encode request: %v", err)
	}

	return callMapping(t, svc.CreateEventSourceMapping, http.MethodPost, mappingsPath, string(body), status)
}

// expectSettings reports the settings of want that got does not carry.
func expectSettings(t *testing.T, step string, got map[string]any, want string) {
	t.Helper()

	for name, value := range jsonObject(t, []byte(want)) {
		if !reflect.DeepEqual(got[name], value) {
			t.Errorf("%s: %s = %v, want %v", step, name, got[name], value)
		}
	}
}

func TestUpdateEventSourceMapping_SelfManagedSettings(t *testing.T) {
	t.Parallel()

	const (
		access   = `{"SourceAccessConfigurations": [{"Type": "BASIC_AUTH", "URI": "other"}]}`
		registry = `{"SelfManagedKafkaEventSourceConfig": {"ConsumerGroupId": "group", "SchemaRegistryConfig": {"SchemaRegistryURI": "new"}}}`
	)

	for _, tt := range []struct {
		name, request string
		status        int
		want          string
	}{
		{"access", access, http.StatusOK, access},
		{"schema registry", registry, http.StatusOK, registry},
		{"other group", `{"SelfManagedKafkaEventSourceConfig": {"ConsumerGroupId": "other"}}`, http.StatusBadRequest, kafkaSettings},
		{"other mode", `{"SelfManagedKafkaEventSourceConfig": {"ConsumptionMode": "Queue"}}`, http.StatusBadRequest, kafkaSettings},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc := newVersionedService(t, newTestStorageWithFunctions(t, testFunctionName))
			created := createMapping(t, svc, kafkaSettings, http.StatusCreated)
			path := fmt.Sprintf("%s/%s", mappingsPath, created["UUID"])

			callMapping(t, svc.UpdateEventSourceMapping, http.MethodPut, path, tt.request, tt.status)

			got := callMapping(t, svc.GetEventSourceMapping, http.MethodGet, path, "", http.StatusOK)
			expectSettings(t, "get", got, tt.want)
		})
	}
}
