package cloudfront

import (
	"context"
	"encoding/json"
	"slices"
	"testing"
)

func testFunctionSource(code string) *FunctionSource {
	return &FunctionSource{Runtime: functionRuntimeJS2, Comment: "c", Code: []byte(code)}
}

func createTestFunction(t *testing.T, s *MemoryStorage, name string) *Function {
	t.Helper()

	fn, err := s.CreateFunction(context.Background(), name, testFunctionSource("function handler(e) { return e.request; }"), nil)
	if err != nil {
		t.Fatalf("CreateFunction: %v", err)
	}

	return fn
}

func TestFunctionPublishKeepsDevelopmentETag(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	s := NewMemoryStorage()

	created := createTestFunction(t, s, "fn")
	devETag := created.Stages[FunctionStageDevelopment].ETag

	if created.Status != functionStatusUnpublished {
		t.Errorf("Status after create = %q, want %q", created.Status, functionStatusUnpublished)
	}

	if _, err := s.DescribeFunction(ctx, "fn", FunctionStageLive); errorCode(t, err) != errNoSuchFunctionExists {
		t.Errorf("DescribeFunction(LIVE) before publish: err = %v, want NoSuchFunctionExists", err)
	}

	published, err := s.PublishFunction(ctx, "fn", devETag)
	if err != nil {
		t.Fatalf("PublishFunction: %v", err)
	}

	if got := published.Stages[FunctionStageDevelopment].ETag; got != devETag {
		t.Errorf("DEVELOPMENT ETag after publish = %q, want %q", got, devETag)
	}

	if got := published.Stages[FunctionStageLive].ETag; got != devETag {
		t.Errorf("LIVE ETag after publish = %q, want the DEVELOPMENT ETag %q", got, devETag)
	}

	if published.Status != functionStatusUnassociated {
		t.Errorf("Status after publish = %q, want %q", published.Status, functionStatusUnassociated)
	}

	updated, err := s.UpdateFunction(ctx, "fn", testFunctionSource("function handler(e) { return e.response; }"), devETag)
	if err != nil {
		t.Fatalf("UpdateFunction: %v", err)
	}

	if updated.Stages[FunctionStageDevelopment].ETag == devETag {
		t.Error("UpdateFunction kept the DEVELOPMENT ETag")
	}

	if got := string(updated.Stages[FunctionStageLive].Code); got != "function handler(e) { return e.request; }" {
		t.Errorf("LIVE code after an unpublished update = %q, want the published code", got)
	}
}

func TestFunctionIfMatch(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	s := NewMemoryStorage()
	created := createTestFunction(t, s, "fn")

	cases := []struct {
		name, ifMatch, fn, want string
	}{
		{"missing", "", "fn", errInvalidIfMatchVersion},
		{"stale", "Estale", "fn", errPreconditionFailed},
		{"missing function", created.Stages[FunctionStageDevelopment].ETag, "other", errNoSuchFunctionExists},
	}

	for _, tc := range cases {
		if _, err := s.UpdateFunction(ctx, tc.fn, testFunctionSource("x"), tc.ifMatch); err == nil || errorCode(t, err) != tc.want {
			t.Errorf("UpdateFunction %s: err = %v, want %s", tc.name, err, tc.want)
		}

		if _, err := s.PublishFunction(ctx, tc.fn, tc.ifMatch); err == nil || errorCode(t, err) != tc.want {
			t.Errorf("PublishFunction %s: err = %v, want %s", tc.name, err, tc.want)
		}

		if err := s.DeleteFunction(ctx, tc.fn, tc.ifMatch); err == nil || errorCode(t, err) != tc.want {
			t.Errorf("DeleteFunction %s: err = %v, want %s", tc.name, err, tc.want)
		}
	}

	if _, err := s.CreateFunction(ctx, "fn", testFunctionSource("x"), nil); err == nil || errorCode(t, err) != errFunctionAlreadyExists {
		t.Errorf("CreateFunction duplicate: err = %v, want FunctionAlreadyExists", err)
	}

	if _, err := s.CreateFunction(ctx, "bad-runtime", &FunctionSource{Runtime: "nodejs20.x", Code: []byte("x")}, nil); err == nil || errorCode(t, err) != errInvalidArgument {
		t.Errorf("CreateFunction bad runtime: err = %v, want InvalidArgument", err)
	}
}

func TestListFunctionsPages(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	s := NewMemoryStorage()

	for _, name := range []string{"c", "a", "b"} {
		createTestFunction(t, s, name)
	}

	page, next, err := s.ListFunctions(ctx, FunctionStageDevelopment, "", 2)
	if err != nil {
		t.Fatalf("ListFunctions: %v", err)
	}

	if len(page) != 2 || page[0].Name != "a" || page[1].Name != "b" || next != "b" {
		t.Errorf("first page = %v, next = %q", functionNames(page), next)
	}

	page, next, err = s.ListFunctions(ctx, FunctionStageDevelopment, next, 2)
	if err != nil {
		t.Fatalf("ListFunctions: %v", err)
	}

	if len(page) != 1 || page[0].Name != "c" || next != "" {
		t.Errorf("second page = %v, next = %q", functionNames(page), next)
	}
}

func TestListFunctionsByStage(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	s := NewMemoryStorage()

	createTestFunction(t, s, "a")
	b := createTestFunction(t, s, "b")

	if _, err := s.PublishFunction(ctx, "b", b.Stages[FunctionStageDevelopment].ETag); err != nil {
		t.Fatalf("PublishFunction: %v", err)
	}

	live, _, err := s.ListFunctions(ctx, FunctionStageLive, "", 0)
	if err != nil {
		t.Fatalf("ListFunctions(LIVE): %v", err)
	}

	if len(live) != 1 || live[0].Name != "b" {
		t.Errorf("LIVE functions = %v, want [b]", functionNames(live))
	}
}

func TestListFunctionsWithoutStage(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	s := NewMemoryStorage()

	// "a-b" sorts after "a" by name.
	for _, name := range []string{"a-b", "a"} {
		fn := createTestFunction(t, s, name)
		if _, err := s.PublishFunction(ctx, name, fn.Stages[FunctionStageDevelopment].ETag); err != nil {
			t.Fatalf("PublishFunction: %v", err)
		}
	}

	createTestFunction(t, s, "b")

	var got []string

	for marker := ""; ; {
		page, next, err := s.ListFunctions(ctx, "", marker, 2)
		if err != nil {
			t.Fatalf("ListFunctions: %v", err)
		}

		for _, f := range page {
			got = append(got, f.Name+" "+f.Stage)
		}

		if next == "" {
			break
		}

		marker = next
	}

	want := []string{"a DEVELOPMENT", "a LIVE", "a-b DEVELOPMENT", "a-b LIVE", "b DEVELOPMENT"}
	if !slices.Equal(got, want) {
		t.Errorf("functions = %q, want %q", got, want)
	}
}

func TestFunctionTagsAndSnapshot(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	s := NewMemoryStorage()

	fn, err := s.CreateFunction(ctx, "fn", testFunctionSource("function handler(e) { return e.request; }"), map[string]string{"env": "unit"})
	if err != nil {
		t.Fatalf("CreateFunction: %v", err)
	}

	if err := s.TagResource(ctx, fn.ARN, map[string]string{"team": "edge"}); err != nil {
		t.Fatalf("TagResource: %v", err)
	}

	data, err := json.Marshal(s)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}

	restored := NewMemoryStorage()
	if err := json.Unmarshal(data, restored); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}

	tags, err := restored.ListTagsForResource(ctx, fn.ARN)
	if err != nil {
		t.Fatalf("ListTagsForResource: %v", err)
	}

	if len(tags) != 2 || tags["env"] != "unit" || tags["team"] != "edge" {
		t.Errorf("tags after restore = %v", tags)
	}

	got, err := restored.DescribeFunction(ctx, "fn", FunctionStageDevelopment)
	if err != nil {
		t.Fatalf("DescribeFunction after restore: %v", err)
	}

	if string(got.Stages[FunctionStageDevelopment].Code) != "function handler(e) { return e.request; }" ||
		got.Stages[FunctionStageDevelopment].ETag != fn.Stages[FunctionStageDevelopment].ETag {
		t.Errorf("restored DEVELOPMENT stage = %+v", got.Stages[FunctionStageDevelopment])
	}
}

func functionNames(fns []ListedFunction) []string {
	names := make([]string, 0, len(fns))
	for _, fn := range fns {
		names = append(names, fn.Name)
	}

	return names
}
