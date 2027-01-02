package cli

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// endpointURLArg points a command under test at a fake server.
const endpointURLArg = "--endpoint-url"

// AWS CLI v2 takes blobs as base64, so a script written for it must send the
// decoded bytes. No AppSync API returns a schema definition as it was sent, so
// the request is read here. It does not run in parallel: the endpoint URL of
// the commands is a global.
func TestAppSyncStartSchemaCreation_DefinitionIsBase64(t *testing.T) {
	var sent struct {
		Definition []byte `json:"definition"`
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&sent); err != nil {
			t.Errorf("decode request: %v", err)
		}

		_, _ = w.Write([]byte(`{}`))
	}))
	t.Cleanup(server.Close)

	const schema = "type Query { a: Int }"

	root := NewRootCmd()
	root.SetArgs([]string{
		"appsync", "start-schema-creation", endpointURLArg, server.URL, "--api-id", "api",
		// base64 of schema.
		"--definition", "dHlwZSBRdWVyeSB7IGE6IEludCB9",
	})

	if err := root.ExecuteContext(t.Context()); err != nil {
		t.Fatalf("start-schema-creation: %v", err)
	}

	if got := string(sent.Definition); got != schema {
		t.Errorf("definition sent = %q, want %q", got, schema)
	}
}
