package lambda

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// newVersionedService returns a Service over storage, closed with the test.
func newVersionedService(t *testing.T, storage *MemoryStorage) *Service {
	t.Helper()

	svc := New(storage, defaultBaseURL)

	t.Cleanup(func() {
		if err := svc.Close(); err != nil {
			t.Errorf("close service: %v", err)
		}
	})

	return svc
}

// serve calls a handler with a request for a path below the functions.
func serve(t *testing.T, handler http.HandlerFunc, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()

	rec := httptest.NewRecorder()
	handler(rec, httptest.NewRequestWithContext(t.Context(), method, "/2015-03-31/functions/"+path, strings.NewReader(body)))

	return rec
}

// getFunction returns what a FunctionName addresses.
func getFunction(t *testing.T, s *MemoryStorage, functionName string) *Function {
	t.Helper()

	fn, err := s.GetFunction(t.Context(), functionName)
	if err != nil {
		t.Fatalf("GetFunction(%q): %v", functionName, err)
	}

	return fn
}

func TestPublishVersion_Immutable(t *testing.T) {
	t.Parallel()

	const published1 = "published"

	s := NewMemoryStorage(defaultBaseURL)
	if _, err := s.CreateFunction(t.Context(), &CreateFunctionRequest{
		FunctionName: testFunctionName,
		Role:         testRoleARN,
		Timeout:      new(7),
		Code:         FunctionCode{ZipFile: []byte(published1)},
		Environment:  &Environment{Variables: map[string]string{"KEY": published1}},
		Publish:      true,
	}); err != nil {
		t.Fatalf("CreateFunction: %v", err)
	}

	published := getFunction(t, s, testFunctionName+":1")

	if _, err := s.UpdateFunctionCode(t.Context(), testFunctionName,
		&UpdateFunctionCodeRequest{ZipFile: []byte("newer"), Architectures: []string{"arm64"}}); err != nil {
		t.Fatalf("UpdateFunctionCode: %v", err)
	}

	if _, err := s.UpdateFunctionConfiguration(t.Context(), testFunctionName, &UpdateFunctionConfigurationRequest{
		Timeout:     new(9),
		Environment: &Environment{Variables: map[string]string{"KEY": "new"}},
	}); err != nil {
		t.Fatalf("UpdateFunctionConfiguration: %v", err)
	}

	got := getFunction(t, s, testFunctionName+":1")
	if got.CodeSha256 != published.CodeSha256 || string(got.Code.ZipFile) != published1 || got.Architectures[0] != "x86_64" {
		t.Errorf("version 1 code = %s %q %v, want the published one", got.CodeSha256, got.Code.ZipFile, got.Architectures)
	}

	if got.Timeout != 7 || got.Environment.Variables["KEY"] != published1 {
		t.Errorf("version 1 timeout %d, env %v; want 7 and the published env", got.Timeout, got.Environment.Variables)
	}
}

func TestPolicy_PerVersion(t *testing.T) {
	t.Parallel()

	s := newTestStorageWithFunctions(t, testFunctionName)
	publishTwo(t, s)

	targets := map[string]string{testFunctionName: "latest", testFunctionName + ":1": "one", testFunctionName + ":2": "two"}
	for target, sid := range targets {
		addStatements(t, s, target, sid)
	}

	for target, sid := range targets {
		policy, err := s.GetPolicy(t.Context(), target)
		if err != nil || policy == nil || len(policy.Statements) != 1 || policy.Statements[0].Sid != sid {
			t.Errorf("GetPolicy(%q) = %+v, %v; want only %q", target, policy, err, sid)
		}
	}

	if err := s.DeleteVersion(t.Context(), testFunctionName, "2"); err != nil {
		t.Fatalf("DeleteVersion: %v", err)
	}

	_, err := s.GetPolicy(t.Context(), testFunctionName+":2")
	wantErrorType(t, err, ErrResourceNotFound)

	describeFunction(t, s, "3")

	policy, err := s.GetPolicy(t.Context(), testFunctionName+":"+publish(t, s))
	if err != nil || policy != nil {
		t.Errorf("policy of a new version = %+v, %v; want none", policy, err)
	}
}

func TestHandlers_ConflictingQualifiers(t *testing.T) {
	t.Parallel()

	s := newTestStorageWithFunctions(t, testFunctionName)
	publishTwo(t, s)
	createLiveAlias(t, s, 0)

	svc := newVersionedService(t, s)

	for _, target := range []struct {
		name    string
		handler http.HandlerFunc
		method  string
		path    string
	}{
		{"delete version", svc.DeleteFunction, http.MethodDelete, testFunctionName + ":2?Qualifier=1"},
		{"delete alias", svc.DeleteFunction, http.MethodDelete, testFunctionName + ":live?Qualifier=1"},
		{"delete $LATEST", svc.DeleteFunction, http.MethodDelete, testFunctionName + ":2?Qualifier=$LATEST"},
		{"create URL", svc.CreateFunctionURLConfig, http.MethodPost, testFunctionName + ":live/url?Qualifier=other"},
		{"get URL", svc.GetFunctionURLConfig, http.MethodGet, testFunctionName + ":live/url?Qualifier=other"},
		{"delete URL", svc.DeleteFunctionURLConfig, http.MethodDelete, testFunctionName + ":live/url?Qualifier=other"},
		{"list URLs", svc.ListFunctionURLConfigs, http.MethodGet, testFunctionName + ":live/urls?Qualifier=other"},
		{"get function", svc.GetFunction, http.MethodGet, testFunctionName + ":2?Qualifier=1"},
	} {
		rec := serve(t, target.handler, target.method, target.path, `{"AuthType":"NONE"}`)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "derived qualifier") {
			t.Errorf("%s: %d %s, want 400 for the two qualifiers", target.name, rec.Code, rec.Body)
		}
	}

	for _, version := range []string{":1", ":2"} {
		getFunction(t, s, testFunctionName+version)
	}

	// The same qualifier twice is one qualifier.
	rec := serve(t, svc.GetFunction, http.MethodGet, testFunctionName+":2?Qualifier=2", "")
	if rec.Code != http.StatusOK {
		t.Errorf("GetFunction with the qualifier twice = %d %s", rec.Code, rec.Body)
	}
}

func TestHandlers_StaleRevisionID(t *testing.T) {
	t.Parallel()

	s := newTestStorageWithFunctions(t, testFunctionName)
	svc := newVersionedService(t, s)
	stale := getFunction(t, s, testFunctionName).RevisionID

	// Adding the first statement moves the revision on.
	expect(t, "first add", serve(t, svc.AddPermission, http.MethodPost, ownPolicyPath, permission("a", stale)),
		http.StatusCreated)

	for step, rec := range map[string]*httptest.ResponseRecorder{
		"code": serve(t, svc.UpdateFunctionCode, http.MethodPut, codePath, `{"ZipFile":"eQ==","RevisionId":"`+stale+`"}`),
		"configuration": serve(t, svc.UpdateFunctionConfiguration, http.MethodPut, configurationPath,
			`{"Description":"stale","RevisionId":"`+stale+`"}`),
		"add":    serve(t, svc.AddPermission, http.MethodPost, ownPolicyPath, permission("b", stale)),
		"remove": serve(t, svc.RemovePermission, http.MethodDelete, ownPolicyPath+"/a?RevisionId="+stale, ""),
	} {
		expect(t, "stale "+step, rec, http.StatusPreconditionFailed)
	}

	if got := getFunction(t, s, testFunctionName); got.Description != "" || got.CodeSize != 0 {
		t.Errorf("a refused update changed the function: %q, %d bytes", got.Description, got.CodeSize)
	}
}

func TestHandlers_CurrentRevisionID(t *testing.T) {
	t.Parallel()

	s := newTestStorageWithFunctions(t, testFunctionName)
	svc := newVersionedService(t, s)
	fresh := func() string { return getFunction(t, s, testFunctionName).RevisionID }

	expect(t, "code", serve(t, svc.UpdateFunctionCode, http.MethodPut, codePath,
		`{"ZipFile":"eA==","RevisionId":"`+fresh()+`"}`), http.StatusOK)
	expect(t, "configuration", serve(t, svc.UpdateFunctionConfiguration, http.MethodPut, configurationPath,
		`{"Description":"new","RevisionId":"`+fresh()+`"}`), http.StatusOK)
	expect(t, "add", serve(t, svc.AddPermission, http.MethodPost, ownPolicyPath, permission("a", fresh())),
		http.StatusCreated)

	before := policyRevision(t, svc)
	if before != fresh() {
		t.Errorf("policy RevisionId = %q, want the function's %q", before, fresh())
	}

	expect(t, "next add", serve(t, svc.AddPermission, http.MethodPost, ownPolicyPath, permission("b", before)),
		http.StatusCreated)

	after := policyRevision(t, svc)
	if after == before {
		t.Error("adding a permission kept the RevisionId")
	}

	expect(t, "remove", serve(t, svc.RemovePermission, http.MethodDelete, ownPolicyPath+"/a?RevisionId="+after, ""),
		http.StatusNoContent)
}

const (
	codePath          = testFunctionName + "/code"
	configurationPath = testFunctionName + "/configuration"
	// ownPolicyPath is policyPath for testFunctionName.
	ownPolicyPath = testFunctionName + "/policy"
)

// permission is an AddPermission body.
func permission(sid, revisionID string) string {
	return fmt.Sprintf(`{"StatementId":%q,"Action":"lambda:InvokeFunction","Principal":"sns.amazonaws.com","RevisionId":%q}`,
		sid, revisionID)
}

// expect reports a response with another status.
func expect(t *testing.T, step string, rec *httptest.ResponseRecorder, status int) {
	t.Helper()

	if rec.Code != status {
		t.Errorf("%s: %d %s, want %d", step, rec.Code, rec.Body, status)
	}
}

// policyRevision returns the RevisionId GetPolicy answers for the function.
func policyRevision(t *testing.T, svc *Service) string {
	t.Helper()

	rec := serve(t, svc.GetPolicy, http.MethodGet, ownPolicyPath, "")

	var resp getPolicyResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("GetPolicy: %d %s", rec.Code, rec.Body)
	}

	return resp.RevisionID
}

// The API reference limits Description to 256 characters and gives
// FunctionVersion a pattern.
func TestHandlers_DocumentedConstraints(t *testing.T) {
	t.Parallel()

	s := newTestStorageWithFunctions(t, testFunctionName)
	publishTwo(t, s)
	createLiveAlias(t, s, 0)

	svc := newVersionedService(t, s)
	aliases, alias, versions := testFunctionName+"/aliases", testFunctionName+"/aliases/live", testFunctionName+"/versions"
	longest := strings.Repeat("é", maxDescriptionLength)
	tooLong := longest + "e"

	const noVersion = "one"

	tests := []struct {
		step    string
		handler http.HandlerFunc
		method  string
		path    string
		body    string
		status  int
	}{
		{"create, longest", svc.CreateAlias, http.MethodPost, aliases,
			`{"Name":"a","FunctionVersion":"1","Description":"` + longest + `"}`, http.StatusCreated},
		{"create, too long", svc.CreateAlias, http.MethodPost, aliases,
			`{"Name":"b","FunctionVersion":"1","Description":"` + tooLong + `"}`, http.StatusBadRequest},
		{"update, too long", svc.UpdateAlias, http.MethodPut, alias, `{"Description":"` + tooLong + `"}`, http.StatusBadRequest},
		{"publish, too long", svc.PublishVersion, http.MethodPost, versions,
			`{"Description":"` + tooLong + `"}`, http.StatusBadRequest},
		{"create, no version", svc.CreateAlias, http.MethodPost, aliases,
			`{"Name":"c","FunctionVersion":"` + noVersion + `"}`, http.StatusBadRequest},
		{"update, no version", svc.UpdateAlias, http.MethodPut, alias,
			`{"FunctionVersion":"` + noVersion + `"}`, http.StatusBadRequest},
		{"weight, no version", svc.UpdateAlias, http.MethodPut, alias,
			`{"RoutingConfig":{"AdditionalVersionWeights":{"` + noVersion + `":0.5}}}`, http.StatusBadRequest},
		{"list, no version", svc.ListAliases, http.MethodGet, aliases + "?FunctionVersion=" + noVersion, "", http.StatusBadRequest},
		{"list $LATEST", svc.ListAliases, http.MethodGet, aliases + "?FunctionVersion=$LATEST", "", http.StatusOK},
	}

	for _, tt := range tests {
		expect(t, tt.step, serve(t, tt.handler, tt.method, tt.path, tt.body), tt.status)
	}
}

// kumo has no $LATEST.PUBLISHED, so it cannot publish there.
func TestPublishVersion_PublishTo(t *testing.T) {
	t.Parallel()

	s := newTestStorageWithFunctions(t, testFunctionName)
	svc := newVersionedService(t, s)

	rec := serve(t, svc.PublishVersion, http.MethodPost, testFunctionName+"/versions", `{"PublishTo":"LATEST_PUBLISHED"}`)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), ErrInvalidParameterValue) {
		t.Errorf("PublishVersion with PublishTo = %d %s, want 400", rec.Code, rec.Body)
	}

	versions, err := s.ListVersionsByFunction(t.Context(), testFunctionName)
	if err != nil || len(versions) != 1 {
		t.Errorf("versions = %d, %v; want only $LATEST", len(versions), err)
	}
}

// A refused PublishTo creates and changes nothing, with Publish or without.
func TestHandlers_PublishToChangesNothing(t *testing.T) {
	t.Parallel()

	s := newTestStorageWithFunctions(t, testFunctionName)
	svc := newVersionedService(t, s)
	before := getFunction(t, s, testFunctionName)

	const refused = "refused"

	for _, publishTrue := range []bool{false, true} {
		create := fmt.Sprintf(`{"FunctionName":%q,"Role":%q,"Publish":%t,"PublishTo":"LATEST_PUBLISHED"}`,
			refused, testRoleARN, publishTrue)
		expect(t, "create", serve(t, svc.CreateFunction, http.MethodPost, "", create), http.StatusBadRequest)

		update := fmt.Sprintf(`{"ZipFile":"eA==","Publish":%t,"PublishTo":"LATEST_PUBLISHED"}`, publishTrue)
		expect(t, "update", serve(t, svc.UpdateFunctionCode, http.MethodPut, codePath, update), http.StatusBadRequest)
	}

	_, err := s.GetFunction(t.Context(), refused)
	wantErrorType(t, err, ErrResourceNotFound)

	after := getFunction(t, s, testFunctionName)
	if after.RevisionID != before.RevisionID || after.CodeSha256 != before.CodeSha256 {
		t.Errorf("a refused update changed the function: %s %s", after.RevisionID, after.CodeSha256)
	}

	versions, err := s.ListVersionsByFunction(t.Context(), testFunctionName)
	if err != nil || len(versions) != 1 {
		t.Errorf("versions = %d, %v; want only $LATEST", len(versions), err)
	}
}

// An alias invokes its main version and the one its routing weights.
func TestListAliases_ByVersion(t *testing.T) {
	t.Parallel()

	s := newTestStorageWithFunctions(t, testFunctionName)
	publishTwo(t, s)
	createLiveAlias(t, s, 0.5)
	createFirstVersionAlias(t, s, takenAlias)

	for version, want := range map[string][]string{"1": {testAlias, takenAlias}, "2": {testAlias}} {
		aliases, err := s.ListAliases(t.Context(), testFunctionName, version)
		if err != nil {
			t.Fatalf("ListAliases(%s): %v", version, err)
		}

		names := make([]string, 0, len(aliases))
		for _, alias := range aliases {
			names = append(names, alias.Name)
		}

		slices.Sort(names)

		if !slices.Equal(names, want) {
			t.Errorf("aliases of version %s = %v, want %v", version, names, want)
		}
	}
}

// The 256 character limit holds for the function itself too.
func TestHandlers_FunctionDescriptionLimit(t *testing.T) {
	t.Parallel()

	s := NewMemoryStorage(defaultBaseURL)
	svc := newVersionedService(t, s)
	longest := strings.Repeat("é", maxDescriptionLength)
	create := func(description string) string {
		return fmt.Sprintf(`{"FunctionName":%q,"Role":%q,"Description":%q}`, testFunctionName, testRoleARN, description)
	}
	update := func(description string) string {
		return fmt.Sprintf(`{"Description":%q}`, description)
	}

	expect(t, "create, too long", serve(t, svc.CreateFunction, http.MethodPost, "", create(longest+"e")),
		http.StatusBadRequest)
	expect(t, "create, longest", serve(t, svc.CreateFunction, http.MethodPost, "", create(longest)),
		http.StatusCreated)
	expect(t, "update, too long",
		serve(t, svc.UpdateFunctionConfiguration, http.MethodPut, configurationPath, update(longest+"e")),
		http.StatusBadRequest)

	if got := getFunction(t, s, testFunctionName).Description; got != longest {
		t.Errorf("a refused update left a description of %d bytes", len(got))
	}

	expect(t, "update, longest",
		serve(t, svc.UpdateFunctionConfiguration, http.MethodPut, configurationPath, update(longest)), http.StatusOK)
}

// Only ListVersionsByFunction is documented to hold 50 items at most.
func TestListAliases_MoreThanFifty(t *testing.T) {
	t.Parallel()

	const count = 60

	s := newTestStorageWithFunctions(t, testFunctionName)
	publish(t, s)

	for i := range count {
		createFirstVersionAlias(t, s, "a"+strconv.Itoa(i))
	}

	svc := newVersionedService(t, s)

	for _, query := range []string{"", "?MaxItems=100"} {
		rec := serve(t, svc.ListAliases, http.MethodGet, testFunctionName+"/aliases"+query, "")

		var page listAliasesResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil {
			t.Fatalf("ListAliases: %d %s", rec.Code, rec.Body)
		}

		if len(page.Aliases) != count || page.NextMarker != "" {
			t.Errorf("ListAliases%s = %d aliases, marker %q; want %d and none", query, len(page.Aliases), page.NextMarker, count)
		}
	}
}

// The API reference tells a permission call to read the revision with
// GetPolicy, and every other call with GetFunction or GetAlias.
func TestStaleRevision_NamesTheRead(t *testing.T) {
	t.Parallel()

	s := newTestStorageWithFunctions(t, testFunctionName)
	stmt := &PolicyStatement{Sid: "a"}

	for read, err := range map[string]error{
		"GetPolicy API": s.AddPermission(t.Context(), testFunctionName, stmt, "stale"),
		"GetFunction/GetAlias API": func() error {
			_, err := s.PublishVersion(t.Context(), testFunctionName, &PublishVersionRequest{RevisionID: "stale"})

			return err
		}(),
	} {
		wantErrorType(t, err, ErrPreconditionFailed)

		if err == nil || !strings.Contains(err.Error(), read) {
			t.Errorf("error = %v, want it to name the %s", err, read)
		}
	}
}

// startInvocation invokes target, a path below the functions, in the
// background and returns what the polling handler receives. The invocation is
// answered before the test ends.
func startInvocation(t *testing.T, svc *Service, target, invocationType string) http.Header {
	t.Helper()

	name, query, _ := strings.Cut(target, "?")
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost,
		"/2015-03-31/functions/"+name+"/invocations?"+query, bytes.NewReader([]byte(`{}`)))
	req.Header.Set("X-Amz-Invocation-Type", invocationType)

	return deliverNext(t, svc, req)
}

func TestRuntimeNext_InvokedQualifier(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name, target, invocationType, suffix string
		timeout                              time.Duration
	}{
		{"no qualifier", testFunctionName, "", "", 30 * time.Second},
		{"$LATEST", testFunctionName + "?Qualifier=$LATEST", "", ":$LATEST", 30 * time.Second},
		{"numbered version", testFunctionName + "?Qualifier=1", "", ":1", 900 * time.Second},
		{"version in the name", testFunctionName + ":1", "", ":1", 900 * time.Second},
		{"alias", testFunctionName + "?Qualifier=live", "", ":live", 900 * time.Second},
		{"async alias", testFunctionName + ":live", invocationEvent, ":live", 900 * time.Second},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc := newRuntimeTestService(t, testFunctionName, 900)

			s, ok := svc.storage.(*MemoryStorage)
			if !ok {
				t.Fatalf("storage is %T", svc.storage)
			}

			publish(t, s)
			createFirstVersionAlias(t, s, testAlias)

			if _, err := s.UpdateFunctionConfiguration(t.Context(), testFunctionName,
				&UpdateFunctionConfigurationRequest{Timeout: new(30)}); err != nil {
				t.Fatalf("UpdateFunctionConfiguration: %v", err)
			}

			header := startInvocation(t, svc, tt.target, tt.invocationType)

			want := ":function:" + testFunctionName + tt.suffix
			if arn := header.Get("Lambda-Runtime-Invoked-Function-Arn"); !strings.HasSuffix(arn, want) {
				t.Errorf("invoked ARN = %q, want suffix %q", arn, want)
			}

			deadlineMs, err := strconv.ParseInt(header.Get("Lambda-Runtime-Deadline-Ms"), 10, 64)
			if err != nil {
				t.Fatalf("parse deadline: %v", err)
			}

			if remaining := time.Until(time.UnixMilli(deadlineMs)); remaining > tt.timeout || remaining < tt.timeout-5*time.Second {
				t.Errorf("remaining time = %v, want about %v", remaining, tt.timeout)
			}
		})
	}
}

// The other services of kumo invoke through InvokeAsync, which takes a
// qualifier in the name as Invoke does.
func TestInvokeAsync_KeepsTheQualifier(t *testing.T) {
	t.Parallel()

	svc := newRuntimeTestService(t, testFunctionName, 900)

	s, ok := svc.storage.(*MemoryStorage)
	if !ok {
		t.Fatalf("storage is %T", svc.storage)
	}

	publish(t, s)
	createFirstVersionAlias(t, s, testAlias)

	next := pollNext(t, svc, testFunctionName)

	if err := svc.InvokeAsync(t.Context(), testFunctionName+":"+testAlias, []byte(`{}`)); err != nil {
		t.Fatalf("InvokeAsync: %v", err)
	}

	select {
	case rec := <-next:
		want := ":function:" + testFunctionName + ":" + testAlias
		if arn := rec.Header().Get("Lambda-Runtime-Invoked-Function-Arn"); !strings.HasSuffix(arn, want) {
			t.Errorf("invoked ARN = %q, want suffix %q", arn, want)
		}

		svc.broker.respond(testFunctionName, rec.Header().Get("Lambda-Runtime-Aws-Request-Id"), []byte(`{}`), false)
	case <-time.After(5 * time.Second):
		t.Fatal("handler never received the invocation")
	}
}

// createFirstVersionAlias creates an alias of version 1.
func createFirstVersionAlias(t *testing.T, s *MemoryStorage, name string) {
	t.Helper()

	req := &CreateAliasRequest{Name: name, FunctionVersion: "1"}
	if _, err := s.CreateAlias(t.Context(), testFunctionName, req); err != nil {
		t.Fatalf("CreateAlias: %v", err)
	}
}

// versionRecorder remembers which publication each version number stood for.
type versionRecorder struct {
	mu        sync.Mutex
	revisions map[string]string
}

func (v *versionRecorder) record(t *testing.T, version *Function) {
	t.Helper()

	v.mu.Lock()
	defer v.mu.Unlock()

	if seen, ok := v.revisions[version.Version]; ok && seen != version.RevisionID {
		t.Errorf("version %s was published twice", version.Version)
	}

	v.revisions[version.Version] = version.RevisionID
}

// publishAndMove publishes one change after another, points testAlias at each
// and deletes the version before it.
func publishAndMove(t *testing.T, s *MemoryStorage, publisher string, rounds int, versions *versionRecorder) {
	t.Helper()

	ctx := t.Context()

	for i := range rounds {
		req := &UpdateFunctionConfigurationRequest{Description: new(publisher + strconv.Itoa(i))}
		if _, err := s.UpdateFunctionConfiguration(ctx, testFunctionName, req); err != nil {
			t.Errorf("UpdateFunctionConfiguration: %v", err)

			return
		}

		version, err := s.PublishVersion(ctx, testFunctionName, &PublishVersionRequest{})
		if err != nil {
			t.Errorf("PublishVersion: %v", err)

			return
		}

		versions.record(t, version)

		// The other publisher may delete the version first, or move the alias
		// to the one this is about to delete.
		_, err = s.UpdateAlias(ctx, testFunctionName, testAlias, &UpdateAliasRequest{FunctionVersion: version.Version})
		tolerate(t, err, ErrResourceNotFound)

		number, _ := strconv.Atoi(version.Version)
		tolerate(t, s.DeleteVersion(ctx, testFunctionName, strconv.Itoa(number-1)), ErrResourceConflict)
	}
}

// tolerate reports an error other than the one a concurrent change may cause.
func tolerate(t *testing.T, err error, errType string) {
	t.Helper()

	var fnErr *FunctionError
	if err != nil && (!errors.As(err, &fnErr) || fnErr.Type != errType) {
		t.Errorf("error = %v, want none or %s", err, errType)
	}
}

func TestVersions_ConcurrentChanges(t *testing.T) {
	t.Parallel()

	const rounds = 50

	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{}`))
	}))
	t.Cleanup(endpoint.Close)

	s := newTestStorageWithFunctions(t, testFunctionName)
	publish(t, s)
	createFirstVersionAlias(t, s, testAlias)

	req := &UpdateFunctionConfigurationRequest{InvokeEndpoint: endpoint.URL}
	if _, err := s.UpdateFunctionConfiguration(t.Context(), testFunctionName, req); err != nil {
		t.Fatalf("UpdateFunctionConfiguration: %v", err)
	}

	svc := newVersionedService(t, s)
	versions := &versionRecorder{revisions: map[string]string{}}

	var wg sync.WaitGroup

	for _, publisher := range []string{"a", "b"} {
		wg.Go(func() { publishAndMove(t, s, publisher, rounds, versions) })
	}

	// The alias points at an existing version at every moment.
	wg.Go(func() {
		for range rounds {
			rec := serve(t, svc.Invoke, http.MethodPost, testFunctionName+"/invocations?Qualifier="+testAlias, "{}")
			if rec.Code != http.StatusOK {
				t.Errorf("invoke the alias: %d %s", rec.Code, rec.Body)

				return
			}
		}
	})

	wg.Wait()

	getFunction(t, s, testFunctionName+":"+testAlias)
}
