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

	// kafkaSettings are the settings of a self-managed Apache Kafka mapping, as
	// both the request and every response carry them.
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

func TestEventSourceMapping_SelfManagedSettings(t *testing.T) {
	t.Parallel()

	svc := newVersionedService(t, newTestStorageWithFunctions(t, testFunctionName))
	created := createMapping(t, svc, kafkaSettings, http.StatusCreated)
	path := fmt.Sprintf("%s/%s", mappingsPath, created["UUID"])

	expectSettings(t, "create", created, kafkaSettings)
	expectSettings(t, "create", created, `{"BatchSize": 100}`)

	got := callMapping(t, svc.GetEventSourceMapping, http.MethodGet, path, "", http.StatusOK)
	expectSettings(t, "get", got, kafkaSettings)

	updated := callMapping(t, svc.UpdateEventSourceMapping, http.MethodPut, path, `{"Enabled": false}`, http.StatusOK)
	expectSettings(t, "update", updated, kafkaSettings)

	list := callMapping(t, svc.ListEventSourceMappings, http.MethodGet, mappingsPath, "", http.StatusOK)

	mappings, ok := list["EventSourceMappings"].([]any)
	if !ok || len(mappings) != 1 {
		t.Fatalf("list = %v, want one mapping", list)
	}

	listed, ok := mappings[0].(map[string]any)
	if !ok {
		t.Fatalf("list entry = %v", mappings[0])
	}

	expectSettings(t, "list", listed, kafkaSettings)

	deleted := callMapping(t, svc.DeleteEventSourceMapping, http.MethodDelete, path, "", http.StatusOK)
	expectSettings(t, "delete", deleted, kafkaSettings)
}

func TestMemoryStorage_EventSourceMappingsPersist(t *testing.T) {
	t.Parallel()

	s := newTestStorageWithFunctions(t, testFunctionName)
	created := createMapping(t, newVersionedService(t, s), kafkaSettings, http.StatusCreated)

	data, err := json.Marshal(s)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}

	restored := NewMemoryStorage(defaultBaseURL)
	if err := json.Unmarshal(data, restored); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	path := fmt.Sprintf("%s/%s", mappingsPath, created["UUID"])
	got := callMapping(t, newVersionedService(t, restored).GetEventSourceMapping, http.MethodGet, path, "", http.StatusOK)
	expectSettings(t, "restored", got, kafkaSettings)
}

func TestMemoryStorage_OldEventSourceMappingSnapshot(t *testing.T) {
	t.Parallel()

	const (
		uuid     = "12345678-1234-1234-1234-123456789012"
		snapshot = `{"eventSourceMappings":{"` + uuid + `":{"UUID":"` + uuid + `","FunctionArn":"arn","State":"Enabled","BatchSize":10}}}`
	)

	s := NewMemoryStorage(defaultBaseURL)
	if err := json.Unmarshal([]byte(snapshot), s); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	svc := newVersionedService(t, s)
	got := callMapping(t, svc.GetEventSourceMapping, http.MethodGet, mappingsPath+"/"+uuid, "", http.StatusOK)

	// The defaults apply to new mappings only.
	expectSettings(t, "restored", got, `{"BatchSize": 10}`)

	for name := range jsonObject(t, []byte(kafkaSettings)) {
		if _, ok := got[name]; ok {
			t.Errorf("%s = %v, want it left out", name, got[name])
		}
	}
}

func TestCreateEventSourceMapping_ConsumerGroup(t *testing.T) {
	t.Parallel()

	const source = `"SelfManagedEventSource": {"Endpoints": {"KAFKA_BOOTSTRAP_SERVERS": ["a:9092"]}}, "Topics": ["topic"]`

	group := func(id string) string {
		return `{` + source + `, "SelfManagedKafkaEventSourceConfig": {"ConsumerGroupId": "` + id + `"}}`
	}

	svc := newVersionedService(t, newTestStorageWithFunctions(t, testFunctionName))

	createMapping(t, svc, group("one"), http.StatusCreated)
	createMapping(t, svc, group("one"), http.StatusConflict)
	createMapping(t, svc, group("two"), http.StatusCreated)

	// Without a group ID, Lambda gives every mapping its own.
	createMapping(t, svc, `{`+source+`}`, http.StatusCreated)
	createMapping(t, svc, `{`+source+`}`, http.StatusCreated)
}

func TestUpdateEventSourceMapping_SelfManagedSettings(t *testing.T) {
	t.Parallel()

	const access = `{"SourceAccessConfigurations": [{"Type": "BASIC_AUTH", "URI": "other"}]}`

	for _, tt := range []struct {
		name, request string
		status        int
		want          string
	}{
		{"access", access, http.StatusOK, access},
		{"no access", `{"SourceAccessConfigurations": []}`, http.StatusOK, `{"SourceAccessConfigurations": null}`},
		{
			"schema registry",
			`{"SelfManagedKafkaEventSourceConfig": {"ConsumerGroupId": "group", "SchemaRegistryConfig": {"SchemaRegistryURI": "new"}}}`,
			http.StatusOK,
			`{"SelfManagedKafkaEventSourceConfig": {"ConsumerGroupId": "group", "SchemaRegistryConfig": {"SchemaRegistryURI": "new"}}}`,
		},
		{"same mode", `{"SelfManagedKafkaEventSourceConfig": {"ConsumptionMode": "Stream"}}`, http.StatusOK, kafkaSettings},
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

// A mapping created without a consumer group ID cannot be given one.
func TestUpdateEventSourceMapping_NewConsumerGroup(t *testing.T) {
	t.Parallel()

	svc := newVersionedService(t, newTestStorageWithFunctions(t, testFunctionName))
	source := `{"SelfManagedEventSource": {"Endpoints": {"KAFKA_BOOTSTRAP_SERVERS": ["a:9092"]}}}`
	path := fmt.Sprintf("%s/%s", mappingsPath, createMapping(t, svc, source, http.StatusCreated)["UUID"])

	callMapping(t, svc.UpdateEventSourceMapping, http.MethodPut, path,
		`{"SelfManagedKafkaEventSourceConfig": {"ConsumerGroupId": "new"}}`, http.StatusBadRequest)

	got := callMapping(t, svc.GetEventSourceMapping, http.MethodGet, path, "", http.StatusOK)
	expectSettings(t, "get", got, `{"SelfManagedKafkaEventSourceConfig": null}`)
}

func TestUpdateEventSourceMapping_BatchingWindow(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name, request string
		status        int
		want          any // nil when the response leaves it out
	}{
		{"absent", `{}`, http.StatusOK, 30.0},
		{"changed", `{"MaximumBatchingWindowInSeconds": 5}`, http.StatusOK, 5.0},
		{"removed", `{"MaximumBatchingWindowInSeconds": 0}`, http.StatusOK, nil},
		{"negative", `{"MaximumBatchingWindowInSeconds": -1}`, http.StatusBadRequest, 30.0},
		{"over the limit", `{"MaximumBatchingWindowInSeconds": 301}`, http.StatusBadRequest, 30.0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc := newVersionedService(t, newTestStorageWithFunctions(t, testFunctionName))
			settings := `{"EventSourceArn": "arn:aws:sqs:ap-northeast-1:000000000000:queue", "MaximumBatchingWindowInSeconds": 30}`
			path := fmt.Sprintf("%s/%s", mappingsPath, createMapping(t, svc, settings, http.StatusCreated)["UUID"])

			callMapping(t, svc.UpdateEventSourceMapping, http.MethodPut, path, tt.request, tt.status)

			got := callMapping(t, svc.GetEventSourceMapping, http.MethodGet, path, "", http.StatusOK)
			if got["MaximumBatchingWindowInSeconds"] != tt.want {
				t.Errorf("MaximumBatchingWindowInSeconds = %v, want %v", got["MaximumBatchingWindowInSeconds"], tt.want)
			}
		})
	}
}
