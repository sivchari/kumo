package lambda

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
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
		Environment:  &Environment{Variables: map[string]string{envKey: published1}},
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
		Environment: &Environment{Variables: map[string]string{envKey: "new"}},
	}); err != nil {
		t.Fatalf("UpdateFunctionConfiguration: %v", err)
	}

	got := getFunction(t, s, testFunctionName+":1")
	if got.CodeSha256 != published.CodeSha256 || string(got.Code.ZipFile) != published1 || got.Architectures[0] != "x86_64" {
		t.Errorf("version 1 code = %s %q %v, want the published one", got.CodeSha256, got.Code.ZipFile, got.Architectures)
	}

	if got.Timeout != 7 || got.Environment.Variables[envKey] != published1 {
		t.Errorf("version 1 timeout %d, env %v; want 7 and the published env", got.Timeout, got.Environment.Variables)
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

// kumo has no $LATEST.PUBLISHED, so a PublishTo is refused and creates and
// changes nothing.
func TestHandlers_PublishToChangesNothing(t *testing.T) {
	t.Parallel()

	s := newTestStorageWithFunctions(t, testFunctionName)
	svc := newVersionedService(t, s)
	before := getFunction(t, s, testFunctionName)

	const refused = "refused"

	create := fmt.Sprintf(`{"FunctionName":%q,"Role":%q,"Publish":true,"PublishTo":"LATEST_PUBLISHED"}`,
		refused, testRoleARN)
	expect(t, "create", serve(t, svc.CreateFunction, http.MethodPost, "", create), http.StatusBadRequest)

	const update = `{"ZipFile":"eA==","Publish":true,"PublishTo":"LATEST_PUBLISHED"}`

	expect(t, "update", serve(t, svc.UpdateFunctionCode, http.MethodPut, codePath, update), http.StatusBadRequest)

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

// Descriptions are limited to 256 characters, not bytes.
func TestHandlers_DescriptionLimit(t *testing.T) {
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

	publish(t, s)

	alias := `{"Name":"a","FunctionVersion":"1","Description":"` + longest + `e"}`
	expect(t, "alias, too long", serve(t, svc.CreateAlias, http.MethodPost, testFunctionName+"/aliases", alias),
		http.StatusBadRequest)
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
