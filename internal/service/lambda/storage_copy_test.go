package lambda

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

// addStatements gives fn one permission statement per sid.
func addStatements(t *testing.T, s *MemoryStorage, fn string, sids ...string) {
	t.Helper()

	for _, sid := range sids {
		if err := s.AddPermission(t.Context(), fn, &PolicyStatement{Sid: sid}); err != nil {
			t.Fatalf("AddPermission(%q): %v", sid, err)
		}
	}
}

func statementIDs(policy *ResourcePolicy) []string {
	ids := make([]string, 0, len(policy.Statements))
	for _, stmt := range policy.Statements {
		ids = append(ids, stmt.Sid)
	}

	return ids
}

// A handler serializes the policy after the storage lock is released.
func TestMemoryStorageGetPolicy_UnaffectedByLaterRemoval(t *testing.T) {
	t.Parallel()

	s := newTestStorageWithFunctions(t, testFunctionName)
	addStatements(t, s, testFunctionName, "a", "b", "c")

	policy, err := s.GetPolicy(t.Context(), testFunctionName)
	if err != nil {
		t.Fatalf("GetPolicy: %v", err)
	}

	if err := s.RemovePermission(t.Context(), testFunctionName, "a"); err != nil {
		t.Fatalf("RemovePermission: %v", err)
	}

	if got, want := statementIDs(policy), []string{"a", "b", "c"}; !slices.Equal(got, want) {
		t.Errorf("statements = %v, want %v", got, want)
	}
}

func TestMemoryStorageGetFunction_UnaffectedByLaterUpdates(t *testing.T) {
	t.Parallel()

	s := newTestStorageWithFunctions(t, testFunctionName)

	fn, err := s.GetFunction(t.Context(), testFunctionName)
	if err != nil {
		t.Fatalf("GetFunction: %v", err)
	}

	if _, err := s.UpdateFunctionConfiguration(t.Context(), testFunctionName,
		&UpdateFunctionConfigurationRequest{Description: "changed"}); err != nil {
		t.Fatalf("UpdateFunctionConfiguration: %v", err)
	}

	if _, err := s.UpdateFunctionCode(t.Context(), testFunctionName,
		&UpdateFunctionCodeRequest{S3Key: "changed"}); err != nil {
		t.Fatalf("UpdateFunctionCode: %v", err)
	}

	if err := s.TagResource(t.Context(), fn.FunctionArn, map[string]string{"k": "v"}); err != nil {
		t.Fatalf("TagResource: %v", err)
	}

	if fn.Description != "" || fn.Code.S3Key != "" || len(fn.Tags) != 0 {
		t.Errorf("earlier result changed: description %q, S3 key %q, tags %v", fn.Description, fn.Code.S3Key, fn.Tags)
	}
}

func TestMemoryStorageGetEventSourceMapping_UnaffectedByLaterUpdate(t *testing.T) {
	t.Parallel()

	s := newTestStorageWithFunctions(t, testFunctionName)

	created, err := s.CreateEventSourceMapping(t.Context(), &CreateEventSourceMappingRequest{FunctionName: testFunctionName})
	if err != nil {
		t.Fatalf("CreateEventSourceMapping: %v", err)
	}

	got, err := s.GetEventSourceMapping(t.Context(), created.UUID)
	if err != nil {
		t.Fatalf("GetEventSourceMapping: %v", err)
	}

	if _, err := s.UpdateEventSourceMapping(t.Context(), created.UUID,
		&UpdateEventSourceMappingRequest{BatchSize: 99}); err != nil {
		t.Fatalf("UpdateEventSourceMapping: %v", err)
	}

	if created.BatchSize != 10 || got.BatchSize != 10 {
		t.Errorf("earlier results changed: batch sizes %d and %d, want 10", created.BatchSize, got.BatchSize)
	}
}

// Reads must not race with writes of what they return; the race detector
// reports it.
func TestHandlers_ReadsDoNotRaceWithWrites(t *testing.T) {
	t.Parallel()

	const rounds = 100

	s := newTestStorageWithFunctions(t, testFunctionName)
	addStatements(t, s, testFunctionName, "seed")

	mapping, err := s.CreateEventSourceMapping(t.Context(), &CreateEventSourceMappingRequest{FunctionName: testFunctionName})
	if err != nil {
		t.Fatalf("CreateEventSourceMapping: %v", err)
	}

	svc := New(s, defaultBaseURL)

	t.Cleanup(func() {
		if err := svc.Close(); err != nil {
			t.Errorf("close service: %v", err)
		}
	})

	done := make(chan struct{})

	go func() {
		defer close(done)

		for i := range rounds {
			sid := strings.Repeat("s", i+1) + "x"
			_ = s.AddPermission(t.Context(), testFunctionName, &PolicyStatement{Sid: sid})
			_ = s.RemovePermission(t.Context(), testFunctionName, "seed")
			_, _ = s.UpdateFunctionConfiguration(t.Context(), testFunctionName, &UpdateFunctionConfigurationRequest{Description: sid})
			_, _ = s.UpdateEventSourceMapping(t.Context(), mapping.UUID, &UpdateEventSourceMappingRequest{BatchSize: i + 1})
		}
	}()

	function := "/2015-03-31/functions/" + testFunctionName
	reads := []struct {
		handler http.HandlerFunc
		path    string
	}{
		{svc.GetFunction, function},
		{svc.GetFunctionConfiguration, function + "/configuration"},
		{svc.ListFunctions, "/2015-03-31/functions"},
		{svc.GetPolicy, function + "/policy"},
		{svc.GetEventSourceMapping, "/2015-03-31/event-source-mappings/" + mapping.UUID},
		{svc.ListEventSourceMappings, "/2015-03-31/event-source-mappings"},
	}

	for range rounds {
		for _, read := range reads {
			rec := httptest.NewRecorder()
			read.handler(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, read.path, http.NoBody))

			if rec.Code != http.StatusOK {
				t.Fatalf("GET %s = %d: %s", read.path, rec.Code, rec.Body)
			}
		}
	}

	<-done
}
