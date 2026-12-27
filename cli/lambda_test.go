package cli

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

// It does not run in parallel: the endpoint URL of the commands is a global.
func TestLambdaUpdateFunctionConfiguration_SentSettings(t *testing.T) {
	const (
		description = "--description"
		memorySize  = "--memory-size"
		timeout     = "--timeout"
	)

	var sent map[string]any

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sent = nil
		if err := json.NewDecoder(r.Body).Decode(&sent); err != nil {
			t.Errorf("decode request: %v", err)
		}

		_, _ = w.Write([]byte(`{}`))
	}))
	t.Cleanup(server.Close)

	for _, tt := range []struct {
		name  string
		flags []string
		want  string
	}{
		{"none", nil, `{}`},
		{"description", []string{description, "new"}, `{"Description":"new"}`},
		{"empty description", []string{description, ""}, `{"Description":""}`},
		{"sizes", []string{memorySize, "256", timeout, "30"}, `{"MemorySize":256,"Timeout":30}`},
		// The server refuses these, as AWS does.
		{"zero sizes", []string{memorySize, "0", timeout, "0"}, `{"MemorySize":0,"Timeout":0}`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			root := NewRootCmd()
			root.SetArgs(append([]string{
				"lambda", "update-function-configuration", "--endpoint-url", server.URL, "--function-name", "fn",
			}, tt.flags...))

			if err := root.ExecuteContext(t.Context()); err != nil {
				t.Fatalf("update-function-configuration %v: %v", tt.flags, err)
			}

			var want map[string]any
			if err := json.Unmarshal([]byte(tt.want), &want); err != nil {
				t.Fatalf("decode want: %v", err)
			}

			if !reflect.DeepEqual(sent, want) {
				t.Errorf("sent %v, want %v", sent, want)
			}
		})
	}
}
