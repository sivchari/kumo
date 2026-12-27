package lambda

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Alias names the tests create.
const (
	testAlias  = "live"
	takenAlias = "taken"
	freeAlias  = "spare"
)

// publish publishes $LATEST of the test function and returns the version number.
func publish(t *testing.T, s *MemoryStorage) string {
	t.Helper()

	version, err := s.PublishVersion(t.Context(), testFunctionName, &PublishVersionRequest{})
	if err != nil {
		t.Fatalf("PublishVersion: %v", err)
	}

	return version.Version
}

// describeFunction changes the description of the test function.
func describeFunction(t *testing.T, s *MemoryStorage, description string) {
	t.Helper()

	req := &UpdateFunctionConfigurationRequest{Description: &description}
	if _, err := s.UpdateFunctionConfiguration(t.Context(), testFunctionName, req); err != nil {
		t.Fatalf("UpdateFunctionConfiguration: %v", err)
	}
}

// publishTwo publishes versions 1 and 2 of the test function, described as
// their number.
func publishTwo(t *testing.T, s *MemoryStorage) {
	t.Helper()

	for _, description := range []string{"1", "2"} {
		describeFunction(t, s, description)

		if got := publish(t, s); got != description {
			t.Fatalf("published version %s, want %s", got, description)
		}
	}
}

// createLiveAlias points testAlias at version 1 and gives version 2 the weight.
func createLiveAlias(t *testing.T, s *MemoryStorage, weight float64) {
	t.Helper()

	if _, err := s.CreateAlias(t.Context(), testFunctionName, &CreateAliasRequest{
		Name:            testAlias,
		FunctionVersion: "1",
		RoutingConfig:   &AliasRoutingConfiguration{AdditionalVersionWeights: map[string]float64{"2": weight}},
	}); err != nil {
		t.Fatalf("CreateAlias: %v", err)
	}
}

func wantErrorType(t *testing.T, err error, errType string) {
	t.Helper()

	var fnErr *FunctionError
	if !errors.As(err, &fnErr) || fnErr.Type != errType {
		t.Errorf("error = %v, want %s", err, errType)
	}
}

// updateCode is a change of the code of the test function.
func updateCode(req *UpdateFunctionCodeRequest) func(*testing.T, *MemoryStorage) {
	return func(t *testing.T, s *MemoryStorage) {
		t.Helper()

		if _, err := s.UpdateFunctionCode(t.Context(), testFunctionName, req); err != nil {
			t.Fatalf("UpdateFunctionCode: %v", err)
		}
	}
}

func TestPublishVersion_Numbering(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		change func(t *testing.T, s *MemoryStorage)
		want   string
	}{
		{"nothing changed", func(*testing.T, *MemoryStorage) {}, "1"},
		{"same values written again", func(t *testing.T, s *MemoryStorage) {
			t.Helper()
			describeFunction(t, s, "")
		}, "1"},
		{"configuration changed", func(t *testing.T, s *MemoryStorage) {
			t.Helper()
			describeFunction(t, s, "changed")
		}, "2"},
		{"code changed", updateCode(&UpdateFunctionCodeRequest{ZipFile: []byte("new")}), "2"},
		{"code replaced behind the same S3 key", updateCode(&UpdateFunctionCodeRequest{S3Key: "key"}), "2"},
		{"last version deleted", func(t *testing.T, s *MemoryStorage) {
			t.Helper()

			if err := s.DeleteVersion(t.Context(), testFunctionName, "1"); err != nil {
				t.Fatalf("DeleteVersion: %v", err)
			}
		}, "2"},
		{"function created again", func(t *testing.T, s *MemoryStorage) {
			t.Helper()

			if err := s.DeleteFunction(t.Context(), testFunctionName); err != nil {
				t.Fatalf("DeleteFunction: %v", err)
			}

			req := &CreateFunctionRequest{FunctionName: testFunctionName, Role: testRoleARN}
			if _, err := s.CreateFunction(t.Context(), req); err != nil {
				t.Fatalf("CreateFunction: %v", err)
			}
		}, "2"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			s := newTestStorageWithFunctions(t, testFunctionName)
			publish(t, s)
			tt.change(t, s)

			if got := publish(t, s); got != tt.want {
				t.Errorf("version = %s, want %s", got, tt.want)
			}
		})
	}
}

func TestPublishVersion_Preconditions(t *testing.T) {
	t.Parallel()

	s := newTestStorageWithFunctions(t, testFunctionName)

	_, err := s.PublishVersion(t.Context(), testFunctionName, &PublishVersionRequest{RevisionID: "stale"})
	wantErrorType(t, err, ErrPreconditionFailed)

	_, err = s.PublishVersion(t.Context(), testFunctionName, &PublishVersionRequest{CodeSha256: "wrong"})
	wantErrorType(t, err, ErrInvalidParameterValue)

	latest, err := s.GetFunction(t.Context(), testFunctionName)
	if err != nil {
		t.Fatalf("GetFunction: %v", err)
	}

	req := &PublishVersionRequest{RevisionID: latest.RevisionID, CodeSha256: latest.CodeSha256}
	if _, err := s.PublishVersion(t.Context(), testFunctionName, req); err != nil {
		t.Errorf("PublishVersion with current values: %v", err)
	}
}

func TestResolveFunction_WeightedAlias(t *testing.T) {
	t.Parallel()

	s := newTestStorageWithFunctions(t, testFunctionName)
	publishTwo(t, s)
	createLiveAlias(t, s, 0.25)

	for _, tt := range []struct {
		draw float64
		want string
	}{{0, "2"}, {0.2499, "2"}, {0.25, "1"}, {0.99, "1"}, {primaryOnly, "1"}} {
		fn, err := s.ResolveFunction(t.Context(), testFunctionName+":live", tt.draw)
		if err != nil {
			t.Fatalf("ResolveFunction(%v): %v", tt.draw, err)
		}

		if fn.Version != tt.want || fn.Description != tt.want || !strings.HasSuffix(fn.FunctionArn, ":live") {
			t.Errorf("draw %v: version %s (%s) as %s, want version %s",
				tt.draw, fn.Version, fn.Description, fn.FunctionArn, tt.want)
		}
	}
}

func TestCreateAlias_Refused(t *testing.T) {
	t.Parallel()

	weights := func(version string, weight float64) *AliasRoutingConfiguration {
		return &AliasRoutingConfiguration{AdditionalVersionWeights: map[string]float64{version: weight}}
	}
	tests := []struct {
		name, alias, version string
		routing              *AliasRoutingConfiguration
		errType              string
	}{
		{"digits as name", "12", "1", nil, ErrInvalidParameterValue},
		{"$LATEST as name", latestVersion, "1", nil, ErrInvalidParameterValue},
		{"too long a name", strings.Repeat("a", maxAliasNameLength+1), "1", nil, ErrInvalidParameterValue},
		{"name in use", takenAlias, "1", nil, ErrResourceConflict},
		{"no version", freeAlias, "", nil, ErrInvalidParameterValue},
		{"unknown version", freeAlias, "9", nil, ErrResourceNotFound},
		{"alias of an alias", freeAlias, takenAlias, nil, ErrInvalidParameterValue},
		{"unknown weighted version", freeAlias, "1", weights("9", 0.5), ErrResourceNotFound},
		{"weighted $LATEST primary", freeAlias, latestVersion, weights("1", 0.5), ErrInvalidParameterValue},
		{"weighted $LATEST", freeAlias, "1", weights(latestVersion, 0.5), ErrInvalidParameterValue},
		{"weighted itself", freeAlias, "1", weights("1", 0.5), ErrInvalidParameterValue},
		{"weight above one", freeAlias, "1", weights("2", 1.5), ErrInvalidParameterValue},
		{"two weights", freeAlias, "1", &AliasRoutingConfiguration{
			AdditionalVersionWeights: map[string]float64{"2": 0.1, latestVersion: 0.1},
		}, ErrInvalidParameterValue},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			s := newTestStorageWithFunctions(t, testFunctionName)
			publishTwo(t, s)

			taken := &CreateAliasRequest{Name: takenAlias, FunctionVersion: "1"}
			if _, err := s.CreateAlias(t.Context(), testFunctionName, taken); err != nil {
				t.Fatalf("CreateAlias: %v", err)
			}

			_, err := s.CreateAlias(t.Context(), testFunctionName,
				&CreateAliasRequest{Name: tt.alias, FunctionVersion: tt.version, RoutingConfig: tt.routing})
			wantErrorType(t, err, tt.errType)
		})
	}
}

func TestDeleteVersion_ReferencedByAlias(t *testing.T) {
	t.Parallel()

	s := newTestStorageWithFunctions(t, testFunctionName)
	publishTwo(t, s)
	createLiveAlias(t, s, 0.5)

	wantErrorType(t, s.DeleteVersion(t.Context(), testFunctionName, "1"), ErrResourceConflict)
	wantErrorType(t, s.DeleteVersion(t.Context(), testFunctionName, "2"), ErrResourceConflict)

	empty := &UpdateAliasRequest{RoutingConfig: &AliasRoutingConfiguration{}}
	if _, err := s.UpdateAlias(t.Context(), testFunctionName, testAlias, empty); err != nil {
		t.Fatalf("UpdateAlias: %v", err)
	}

	if err := s.DeleteVersion(t.Context(), testFunctionName, "2"); err != nil {
		t.Errorf("DeleteVersion after the weight is gone: %v", err)
	}
}

func TestMemoryStorage_VersionsSurviveRestart(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	s := NewMemoryStorage(defaultBaseURL, WithDataDir(dir))

	req := &CreateFunctionRequest{FunctionName: testFunctionName, Role: testRoleARN}
	if _, err := s.CreateFunction(t.Context(), req); err != nil {
		t.Fatalf("CreateFunction: %v", err)
	}

	publishTwo(t, s)
	createLiveAlias(t, s, 0)

	if err := s.AddPermission(t.Context(), testFunctionName+":live", &PolicyStatement{Sid: "aliased"}, ""); err != nil {
		t.Fatalf("AddPermission: %v", err)
	}

	if err := s.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	restored := NewMemoryStorage(defaultBaseURL, WithDataDir(dir))

	fn, err := restored.GetFunction(t.Context(), testFunctionName+":live")
	if err != nil || fn.Version != "1" || fn.Description != "1" {
		t.Errorf("alias after restart = %+v, %v; want version 1", fn, err)
	}

	policy, err := restored.GetPolicy(t.Context(), testFunctionName+":live")
	if err != nil || policy == nil || len(policy.Statements) != 1 {
		t.Errorf("alias policy after restart = %+v, %v", policy, err)
	}

	// Unchanged since version 2, and numbering goes on from there.
	if got := publish(t, restored); got != "2" {
		t.Errorf("republished version = %s, want 2", got)
	}

	describeFunction(t, restored, "3")

	if got := publish(t, restored); got != "3" {
		t.Errorf("next version = %s, want 3", got)
	}
}

func TestMemoryStorage_LoadsSnapshotWithoutVersions(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	snapshot := `{"functions":{"my-fn":{"FunctionName":"my-fn","Version":"$LATEST",` +
		`"FunctionArn":"arn:aws:lambda:us-east-1:000000000000:function:my-fn"}}}`

	if err := os.WriteFile(filepath.Join(dir, "lambda.json"), []byte(snapshot), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	s := NewMemoryStorage(defaultBaseURL, WithDataDir(dir))

	latest, err := s.GetFunction(t.Context(), testFunctionName)
	if err != nil || latest.RevisionID == "" {
		t.Fatalf("GetFunction = %+v, %v; want a function with a RevisionID", latest, err)
	}

	if got := publish(t, s); got != "1" {
		t.Errorf("version = %s, want 1", got)
	}
}

func TestInvoke_Qualified(t *testing.T) {
	t.Parallel()

	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`"served"`))
	}))
	t.Cleanup(endpoint.Close)

	s := newTestStorageWithFunctions(t, testFunctionName)
	publishTwo(t, s)
	createLiveAlias(t, s, 0.5)

	// The endpoint is set after the versions were published and serves them.
	req := &UpdateFunctionConfigurationRequest{InvokeEndpoint: endpoint.URL}
	if _, err := s.UpdateFunctionConfiguration(t.Context(), testFunctionName, req); err != nil {
		t.Fatalf("UpdateFunctionConfiguration: %v", err)
	}

	svc := New(s, defaultBaseURL)
	svc.draw = func() float64 { return 0.1 }

	t.Cleanup(func() {
		if err := svc.Close(); err != nil {
			t.Errorf("close service: %v", err)
		}
	})

	tests := []struct {
		name, suffix, query, want string
		status                    int
	}{
		{name: "unqualified", want: latestVersion, status: http.StatusOK},
		{name: "version", query: "?Qualifier=1", want: "1", status: http.StatusOK},
		{name: "version in name", suffix: ":2", want: "2", status: http.StatusOK},
		{name: "weighted alias", query: "?Qualifier=live", want: "2", status: http.StatusOK},
		{name: "unknown", query: "?Qualifier=ghost", status: http.StatusNotFound},
		{name: "two qualifiers", suffix: ":1", query: "?Qualifier=2", status: http.StatusBadRequest},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			path := "/2015-03-31/functions/" + testFunctionName + tt.suffix + "/invocations" + tt.query
			svc.Invoke(rec, httptest.NewRequestWithContext(t.Context(), http.MethodPost, path, strings.NewReader("{}")))

			if got := rec.Header().Get("X-Amz-Executed-Version"); got != tt.want || rec.Code != tt.status {
				t.Errorf("status %d, executed version %q; want %d, %q (%s)", rec.Code, got, tt.status, tt.want, rec.Body)
			}
		})
	}
}
