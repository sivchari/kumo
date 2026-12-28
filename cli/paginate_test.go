package cli

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
)

// scanTwoPages runs dynamodb scan against a table of two pages, and returns the
// printed response and the ExclusiveStartKey of each request, as sent.
func scanTwoPages(t *testing.T, args []string) (map[string]any, []string) {
	t.Helper()

	const (
		first  = `{"Items":[{"id":{"S":"a"}}],"Count":1,"ScannedCount":2,"LastEvaluatedKey":{"id":{"S":"a"}}}`
		second = `{"Items":[{"id":{"S":"b"}}],"Count":1,"ScannedCount":3}`
	)

	var startKeys []string

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request map[string]json.RawMessage
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Errorf("request body: %v", err)
		}

		startKeys = append(startKeys, string(request["ExclusiveStartKey"]))

		page := first
		if len(startKeys) > 1 {
			page = second
		}

		w.Header().Set("Content-Type", "application/x-amz-json-1.0")
		_, _ = io.WriteString(w, page)
	}))
	defer server.Close()

	root := NewRootCmd()
	root.SetArgs(append([]string{"dynamodb", "scan", "--table-name", "t", "--endpoint-url=" + server.URL}, args...))

	output := captureStdout(t, func() {
		if err := root.Execute(); err != nil {
			t.Errorf("execute: %v", err)
		}
	})

	var printed map[string]any
	if err := json.Unmarshal([]byte(output), &printed); err != nil {
		t.Fatalf("output %q: %v", output, err)
	}

	return printed, startKeys
}

// The test does not run in parallel: NewRootCmd binds its flags to package
// variables.
func TestPagination(t *testing.T) {
	ignoreUserAWSFiles(t)

	tests := []struct {
		name string
		args []string
		// startKeys are the ExclusiveStartKey of each request, as sent.
		startKeys []string
		items     int
		scanned   float64
		more      bool
	}{
		{name: "every page", startKeys: []string{"", `{"id":{"S":"a"}}`}, items: 2, scanned: 5},
		{name: "no-paginate", args: []string{"--no-paginate"}, startKeys: []string{""}, items: 1, scanned: 2, more: true},
		{name: "page size given", args: []string{"--limit", "1"}, startKeys: []string{""}, items: 1, scanned: 2, more: true},
		{
			name: "token given", args: []string{"--exclusive-start-key", `{"id":{"S":"z"}}`},
			startKeys: []string{`{"id":{"S":"z"}}`}, items: 1, scanned: 2, more: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, startKeys := scanTwoPages(t, tt.args)

			if !slices.Equal(startKeys, tt.startKeys) {
				t.Errorf("asked from %q, want %q", startKeys, tt.startKeys)
			}

			items, _ := got["Items"].([]any)
			if len(items) != tt.items || got["Count"] != float64(tt.items) || got["ScannedCount"] != tt.scanned {
				t.Errorf("printed %d items, Count %v, ScannedCount %v, want %d, %d, %v",
					len(items), got["Count"], got["ScannedCount"], tt.items, tt.items, tt.scanned)
			}

			if more := got["LastEvaluatedKey"] != nil; more != tt.more {
				t.Errorf("LastEvaluatedKey is %v", got["LastEvaluatedKey"])
			}
		})
	}
}
