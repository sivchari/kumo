package lambda

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

// Values the copy tests write before and after taking a result.
const (
	seedValue  = "seed"
	laterValue = "later"
)

// addStatements gives fn one permission statement per sid.
func addStatements(t *testing.T, s *MemoryStorage, fn string, sids ...string) {
	t.Helper()

	for _, sid := range sids {
		if err := s.AddPermission(t.Context(), fn, &PolicyStatement{Sid: sid}, ""); err != nil {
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

	if err := s.RemovePermission(t.Context(), testFunctionName, "a", ""); err != nil {
		t.Fatalf("RemovePermission: %v", err)
	}

	if got, want := statementIDs(policy), []string{"a", "b", "c"}; !slices.Equal(got, want) {
		t.Errorf("statements = %v, want %v", got, want)
	}
}

// creations holds what the Create and Publish methods returned.
type creations struct {
	fn      *Function
	mapping *EventSourceMapping
	version *Function
	alias   *AliasConfiguration
}

// newCreations creates a function, a mapping for it, a version and an alias.
// The function has a tag and a permission, so that later writes have something
// to change in place.
func newCreations(t *testing.T, s *MemoryStorage) creations {
	t.Helper()

	fn, err := s.CreateFunction(t.Context(), &CreateFunctionRequest{
		FunctionName: testFunctionName,
		Role:         testRoleARN,
		Tags:         map[string]string{seedValue: seedValue},
	})
	if err != nil {
		t.Fatalf("CreateFunction: %v", err)
	}

	addStatements(t, s, testFunctionName, seedValue)

	mapping, err := s.CreateEventSourceMapping(t.Context(), &CreateEventSourceMappingRequest{FunctionName: testFunctionName})
	if err != nil {
		t.Fatalf("CreateEventSourceMapping: %v", err)
	}

	version, err := s.PublishVersion(t.Context(), testFunctionName, &PublishVersionRequest{})
	if err != nil {
		t.Fatalf("PublishVersion: %v", err)
	}

	alias, err := s.CreateAlias(t.Context(), testFunctionName,
		&CreateAliasRequest{Name: seedValue, FunctionVersion: version.Version})
	if err != nil {
		t.Fatalf("CreateAlias: %v", err)
	}

	return creations{fn: fn, mapping: mapping, version: version, alias: alias}
}

// updateEverything changes what storage holds for the function and its mapping.
func updateEverything(t *testing.T, s *MemoryStorage, c creations) {
	t.Helper()

	name, disabled := c.fn.FunctionName, false

	addStatements(t, s, name, laterValue)

	_, configErr := s.UpdateFunctionConfiguration(t.Context(), name,
		&UpdateFunctionConfigurationRequest{Description: new(laterValue)})
	_, codeErr := s.UpdateFunctionCode(t.Context(), name, &UpdateFunctionCodeRequest{S3Key: laterValue})
	_, mappingErr := s.UpdateEventSourceMapping(t.Context(), c.mapping.UUID,
		&UpdateEventSourceMappingRequest{BatchSize: 99, Enabled: &disabled})
	tagErr := s.TagResource(t.Context(), c.fn.FunctionArn, map[string]string{laterValue: laterValue})

	addStatements(t, s, name+":"+c.version.Version, laterValue)

	description := laterValue
	_, aliasErr := s.UpdateAlias(t.Context(), name, c.alias.Name, &UpdateAliasRequest{Description: &description})

	if err := errors.Join(configErr, codeErr, mappingErr, tagErr, aliasErr); err != nil {
		t.Fatalf("update: %v", err)
	}
}

// copiedResults calls every method that returns stored functions or mappings.
var copiedResults = []struct {
	name string
	call func(ctx context.Context, s *MemoryStorage, c creations) (any, error)
}{
	{"CreateFunction", func(_ context.Context, _ *MemoryStorage, c creations) (any, error) {
		return c.fn, nil
	}},
	{"GetFunction", func(ctx context.Context, s *MemoryStorage, c creations) (any, error) {
		return s.GetFunction(ctx, c.fn.FunctionName)
	}},
	{"GetFunctionByARN", func(ctx context.Context, s *MemoryStorage, c creations) (any, error) {
		return s.GetFunctionByARN(ctx, c.fn.FunctionArn)
	}},
	{"ListFunctions", func(ctx context.Context, s *MemoryStorage, _ creations) (any, error) {
		functions, _, err := s.ListFunctions(ctx, "", 0)

		return functions, err
	}},
	{"ListVersionsByFunction", func(ctx context.Context, s *MemoryStorage, c creations) (any, error) {
		return s.ListVersionsByFunction(ctx, c.fn.FunctionName)
	}},
	{"PublishVersion", func(_ context.Context, _ *MemoryStorage, c creations) (any, error) {
		return c.version, nil
	}},
	{"ResolveFunction", func(ctx context.Context, s *MemoryStorage, c creations) (any, error) {
		return s.ResolveFunction(ctx, c.fn.FunctionName+":"+c.alias.Name, primaryOnly)
	}},
	{"CreateAlias", func(_ context.Context, _ *MemoryStorage, c creations) (any, error) {
		return c.alias, nil
	}},
	{"GetAlias", func(ctx context.Context, s *MemoryStorage, c creations) (any, error) {
		return s.GetAlias(ctx, c.fn.FunctionName, c.alias.Name)
	}},
	{"ListAliases", func(ctx context.Context, s *MemoryStorage, c creations) (any, error) {
		return s.ListAliases(ctx, c.fn.FunctionName, "")
	}},
	{"UpdateFunctionCode", func(ctx context.Context, s *MemoryStorage, c creations) (any, error) {
		return s.UpdateFunctionCode(ctx, c.fn.FunctionName, &UpdateFunctionCodeRequest{S3Key: seedValue})
	}},
	{"UpdateFunctionConfiguration", func(ctx context.Context, s *MemoryStorage, c creations) (any, error) {
		return s.UpdateFunctionConfiguration(ctx, c.fn.FunctionName,
			&UpdateFunctionConfigurationRequest{Description: new(seedValue)})
	}},
	{"CreateEventSourceMapping", func(_ context.Context, _ *MemoryStorage, c creations) (any, error) {
		return c.mapping, nil
	}},
	{"GetEventSourceMapping", func(ctx context.Context, s *MemoryStorage, c creations) (any, error) {
		return s.GetEventSourceMapping(ctx, c.mapping.UUID)
	}},
	{"ListEventSourceMappings", func(ctx context.Context, s *MemoryStorage, _ creations) (any, error) {
		mappings, _, err := s.ListEventSourceMappings(ctx, "", "", "", 0)

		return mappings, err
	}},
	{"UpdateEventSourceMapping", func(ctx context.Context, s *MemoryStorage, c creations) (any, error) {
		return s.UpdateEventSourceMapping(ctx, c.mapping.UUID, &UpdateEventSourceMappingRequest{BatchSize: 5})
	}},
}

// Every method that returns stored values hands out its own copy of them.
func TestMemoryStorage_ResultsUnaffectedByLaterUpdates(t *testing.T) {
	t.Parallel()

	for _, tt := range copiedResults {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			s := newTestStorageWithFunctions(t)
			c := newCreations(t, s)

			result, err := tt.call(t.Context(), s, c)
			if err != nil {
				t.Fatalf("%s: %v", tt.name, err)
			}

			before := marshalString(t, result)
			updateEverything(t, s, c)

			if after := marshalString(t, result); after != before {
				t.Errorf("result changed with a later update:\nbefore %s\nafter  %s", before, after)
			}
		})
	}
}

func marshalString(t *testing.T, v any) string {
	t.Helper()

	data, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}

	return string(data)
}

// Reads must not race with writes of what they return; the race detector
// reports it.
func TestHandlers_ReadsDoNotRaceWithWrites(t *testing.T) {
	t.Parallel()

	const rounds = 100

	s := newTestStorageWithFunctions(t, testFunctionName)
	addStatements(t, s, testFunctionName, seedValue)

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
			_ = s.AddPermission(t.Context(), testFunctionName, &PolicyStatement{Sid: sid}, "")
			_ = s.RemovePermission(t.Context(), testFunctionName, seedValue, "")
			_, _ = s.UpdateFunctionConfiguration(t.Context(), testFunctionName, &UpdateFunctionConfigurationRequest{Description: &sid})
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
