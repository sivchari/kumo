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
	tagsPath = "/2017-03-31/tags/"
	envTag   = `"Tags": {"env": "dev"}`
)

// envTags is what ListTags returns for a resource tagged with envTag.
var envTags = map[string]any{"env": "dev"}

// expectTags reports tags of the resource that are not want.
func expectTags(t *testing.T, svc *Service, arn, step string, want map[string]any) {
	t.Helper()

	got := callMapping(t, svc.ListTags, http.MethodGet, tagsPath+arn, "", http.StatusOK)
	if !reflect.DeepEqual(got["Tags"], want) {
		t.Errorf("%s: tags = %v, want %v", step, got["Tags"], want)
	}
}

// changeTags sends a TagResource or UntagResource request, which has no body in
// its response.
func changeTags(t *testing.T, handler http.HandlerFunc, method, path, body string) {
	t.Helper()

	rec := httptest.NewRecorder()
	handler(rec, httptest.NewRequestWithContext(t.Context(), method, tagsPath+path, strings.NewReader(body)))
	expect(t, method+" "+path, rec, http.StatusNoContent)
}

func TestEventSourceMapping_Tags(t *testing.T) {
	t.Parallel()

	storage := newTestStorageWithFunctions(t, testFunctionName)
	svc := newVersionedService(t, storage)
	created := createMapping(t, svc, sourceSettings(sqsARN, envTag), http.StatusCreated)
	path := fmt.Sprintf("%s/%s", mappingsPath, created["UUID"])
	arn := fmt.Sprintf("arn:aws:lambda:ap-northeast-1:000000000000:event-source-mapping:%s", created["UUID"])

	expectSettings(t, "create", created, fmt.Sprintf(`{"EventSourceMappingArn": %q}`, arn))

	// Only ListTags returns the tags.
	got := callMapping(t, svc.GetEventSourceMapping, http.MethodGet, path, "", http.StatusOK)
	for _, response := range []map[string]any{created, got} {
		if tags, ok := response["Tags"]; ok {
			t.Errorf("Tags = %v in a mapping response", tags)
		}
	}

	expectTags(t, svc, arn, "create", envTags)

	changeTags(t, svc.TagResource, http.MethodPost, arn, `{"Tags": {"team": "a"}}`)
	callMapping(t, svc.UpdateEventSourceMapping, http.MethodPut, path, `{"Enabled": false}`, http.StatusOK)
	expectTags(t, svc, arn, "tag and update", map[string]any{"env": "dev", "team": "a"})

	changeTags(t, svc.UntagResource, http.MethodDelete, arn+"?tagKeys=env", "")
	expectTags(t, svc, arn, "untag", map[string]any{"team": "a"})

	callMapping(t, svc.DeleteEventSourceMapping, http.MethodDelete, path, "", http.StatusOK)
	callMapping(t, svc.ListTags, http.MethodGet, tagsPath+arn, "", http.StatusNotFound)
}

func TestMemoryStorage_EventSourceMappingARNAndTagsPersist(t *testing.T) {
	t.Parallel()

	storage := newTestStorageWithFunctions(t, testFunctionName)
	created := createMapping(t, newVersionedService(t, storage), sourceSettings(sqsARN, envTag), http.StatusCreated)

	arn, ok := created["EventSourceMappingArn"].(string)
	if !ok {
		t.Fatalf("EventSourceMappingArn = %v", created["EventSourceMappingArn"])
	}

	data, err := json.Marshal(storage)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}

	// A snapshot written before mappings had an ARN.
	older := strings.Replace(string(data), `"EventSourceMappingArn":"`+arn+`",`, "", 1)
	if older == string(data) {
		t.Fatalf("no ARN in the snapshot %s", data)
	}

	for name, snapshot := range map[string]string{"current": string(data), "without ARN": older} {
		restored := NewMemoryStorage(defaultBaseURL)
		if err := json.Unmarshal([]byte(snapshot), restored); err != nil {
			t.Fatalf("%s: unmarshal: %v", name, err)
		}

		expectTags(t, newVersionedService(t, restored), arn, name, envTags)
	}
}
