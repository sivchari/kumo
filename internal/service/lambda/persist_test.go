package lambda

import (
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	storedEndpoint = "http://localhost:1"
	storedTagKey   = "team"
	storedAlias    = testFunctionName + ":" + testAlias
)

// createStored creates a function with two versions, an alias, a statement on
// each, a function URL on the alias and a tagged event source mapping. It
// returns the URL ID and the ARN of the mapping.
func createStored(t *testing.T, s *MemoryStorage) (string, string) {
	t.Helper()

	create := &CreateFunctionRequest{
		FunctionName:   testFunctionName,
		Role:           testRoleARN,
		InvokeEndpoint: storedEndpoint,
		Tags:           map[string]string{storedTagKey: "a"},
	}
	if _, err := s.CreateFunction(t.Context(), create); err != nil {
		t.Fatalf("CreateFunction: %v", err)
	}

	publishTwo(t, s)
	createLiveAlias(t, s, 0)
	addStatements(t, s, testFunctionName, "own")
	addStatements(t, s, storedAlias, "aliased")

	url, err := s.CreateFunctionURLConfig(t.Context(), storedAlias, FunctionURLConfigSpec{AuthType: authTypeNone})
	if err != nil {
		t.Fatalf("CreateFunctionURLConfig: %v", err)
	}

	mapping, err := s.CreateEventSourceMapping(t.Context(), &CreateEventSourceMappingRequest{
		FunctionName: testFunctionName,
		Tags:         map[string]string{storedTagKey: "b"},
	})
	if err != nil {
		t.Fatalf("CreateEventSourceMapping: %v", err)
	}

	return url.URLID, mapping.EventSourceMappingArn
}

// Everything a caller made is there again after a restart, and version
// numbering goes on.
func TestMemoryStorage_SurvivesRestart(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	dir := t.TempDir()
	s := NewMemoryStorage(defaultBaseURL, WithDataDir(dir))
	urlID, mappingARN := createStored(t, s)

	if err := s.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	restored := NewMemoryStorage(defaultBaseURL, WithDataDir(dir))

	url, err := restored.GetFunctionURLConfig(ctx, storedAlias)
	if err != nil {
		t.Fatalf("GetFunctionURLConfig: %v", err)
	}

	tags, err := restored.ListTags(ctx, mappingARN)
	if err != nil {
		t.Fatalf("ListTags: %v", err)
	}

	latest := getFunction(t, restored, testFunctionName)
	got := map[string]string{
		"endpoint":        latest.InvokeEndpoint,
		"function tag":    latest.Tags[storedTagKey],
		"aliased version": getFunction(t, restored, storedAlias).Version,
		"URL":             url.URLID,
		"mapping tag":     tags[storedTagKey],
		// Unchanged since version 2, and numbering goes on from there.
		"republished": publish(t, restored),
	}

	describeFunction(t, restored, "3")
	got["next version"] = publish(t, restored)

	for _, target := range []string{testFunctionName, storedAlias} {
		policy, err := restored.GetPolicy(ctx, target)
		if err != nil || policy == nil {
			t.Fatalf("GetPolicy(%s) = %+v, %v", target, policy, err)
		}

		got["policy of "+target] = strings.Join(statementIDs(policy), ",")
	}

	want := map[string]string{
		"endpoint": storedEndpoint, "function tag": "a", "aliased version": "1", "URL": urlID, "mapping tag": "b",
		"republished": "2", "next version": "3",
		"policy of " + testFunctionName: "own", "policy of " + storedAlias: "aliased",
	}
	if !maps.Equal(got, want) {
		t.Errorf("after the restart = %v, want %v", got, want)
	}
}

// A snapshot of an earlier kumo, without versions, function URLs and the later
// fields, loads with what Terraform and tagging need.
func TestMemoryStorage_LoadsOldSnapshot(t *testing.T) {
	t.Parallel()

	const (
		arn      = "arn:aws:lambda:us-east-1:000000000000:function:" + testFunctionName
		uuid     = "12345678-1234-1234-1234-123456789012"
		snapshot = `{"functions":{"` + testFunctionName + `":{"FunctionName":"` + testFunctionName + `",` +
			`"FunctionArn":"` + arn + `","Version":"$LATEST"}},` +
			`"eventSourceMappings":{"` + uuid + `":{"UUID":"` + uuid + `","FunctionArn":"` + arn + `","BatchSize":10}}}`
	)

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "lambda.json"), []byte(snapshot), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	ctx := t.Context()
	s := NewMemoryStorage(defaultBaseURL, WithDataDir(dir))

	fn := getFunction(t, s, testFunctionName)
	if fn.LastUpdateStatus != "Successful" || fn.RevisionID == "" {
		t.Errorf("function = LastUpdateStatus %q, RevisionId %q", fn.LastUpdateStatus, fn.RevisionID)
	}

	mapping, err := s.GetEventSourceMapping(ctx, uuid)
	if err != nil || mapping.EventSourceMappingArn == "" || mapping.BatchSize != 10 {
		t.Fatalf("mapping = %+v, %v; want an ARN and the saved batch size", mapping, err)
	}

	if _, err := s.CreateFunctionURLConfig(ctx, testFunctionName, FunctionURLConfigSpec{AuthType: authTypeNone}); err != nil {
		t.Errorf("CreateFunctionURLConfig: %v", err)
	}

	if got := publish(t, s); got != "1" {
		t.Errorf("version = %s, want 1", got)
	}
}
