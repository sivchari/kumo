package lambda

import (
	"encoding/json"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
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

// The settings a function was created with are returned after a restart.
func TestHandlers_SettingsSurviveRestart(t *testing.T) {
	t.Parallel()

	const (
		create = `{"FunctionName":"my-fn","Role":"arn:aws:iam::000000000000:role/r",` +
			`"Layers":["arn:aws:lambda:us-east-1:000000000000:layer:l:1"],` +
			`"VpcConfig":{"SubnetIds":["subnet-1"],"SecurityGroupIds":["sg-1"]},` +
			`"TracingConfig":{"Mode":"Active"},"DeadLetterConfig":{"TargetArn":"arn:aws:sqs:::q"},` +
			`"EphemeralStorage":{"Size":1024},"LoggingConfig":{"LogFormat":"JSON"},` +
			`"ImageConfig":{"Command":["c"]},"KMSKeyArn":"arn:aws:kms:::key/k",` +
			`"SnapStart":{"ApplyOn":"PublishedVersions"},` +
			`"FileSystemConfigs":[{"Arn":"arn:fs","LocalMountPath":"/mnt/a"}]}`
		returned = `{"Layers":[{"Arn":"arn:aws:lambda:us-east-1:000000000000:layer:l:1"}],` +
			`"VpcConfig":{"SubnetIds":["subnet-1"],"SecurityGroupIds":["sg-1"],"Ipv6AllowedForDualStack":false},` +
			`"TracingConfig":{"Mode":"Active"},"DeadLetterConfig":{"TargetArn":"arn:aws:sqs:::q"},` +
			`"EphemeralStorage":{"Size":1024},"LoggingConfig":{"LogFormat":"JSON",` +
			`"ApplicationLogLevel":"INFO","SystemLogLevel":"INFO","LogGroup":"/aws/lambda/my-fn"},` +
			`"ImageConfigResponse":{"ImageConfig":{"Command":["c"]}},"KMSKeyArn":"arn:aws:kms:::key/k",` +
			`"SnapStart":{"ApplyOn":"PublishedVersions","OptimizationStatus":"Off"},` +
			`"FileSystemConfigs":[{"Arn":"arn:fs","LocalMountPath":"/mnt/a"}]}`
	)

	dir := t.TempDir()
	svc := New(NewMemoryStorage(defaultBaseURL, WithDataDir(dir)), defaultBaseURL)

	expect(t, "create", serve(t, svc.CreateFunction, http.MethodPost, "", create), http.StatusCreated)

	if err := svc.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	restored := newVersionedService(t, NewMemoryStorage(defaultBaseURL, WithDataDir(dir)))
	rec := serve(t, restored.GetFunctionConfiguration, http.MethodGet, testFunctionName+"/configuration", "")

	var got, want map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("GetFunctionConfiguration: %d %s", rec.Code, rec.Body)
	}

	if err := json.Unmarshal([]byte(returned), &want); err != nil {
		t.Fatal(err)
	}

	for name, value := range want {
		if !reflect.DeepEqual(got[name], value) {
			t.Errorf("%s after the restart = %v, want %v", name, got[name], value)
		}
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
