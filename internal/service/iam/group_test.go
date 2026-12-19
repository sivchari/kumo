package iam

import (
	"encoding/json"
	"encoding/xml"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

// TestDispatchAction_JSONBodyKeepsNumericNames covers requests that reach the
// service through the Query dispatcher, which turns canonical integers into
// JSON numbers: a name that looks like a number must come back unchanged, even
// when a float64 could not represent it.
func TestDispatchAction_JSONBodyKeepsNumericNames(t *testing.T) {
	t.Parallel()

	for _, name := range []string{"123", "12345678901234567890", "9007199254740993"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			svc := New(NewMemoryStorage())

			body := strings.NewReader(`{"GroupName":` + name + `}`)
			req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", body)
			req.Header.Set("Content-Type", "application/x-amz-json-1.0")
			req.Header.Set("X-Amz-Target", "iam.CreateGroup")

			w := httptest.NewRecorder()
			svc.DispatchAction(w, req)

			if w.Code != http.StatusOK {
				t.Fatalf("CreateGroup: got %d, body=%s", w.Code, w.Body.String())
			}

			var resp CreateGroupResponse
			if err := xml.Unmarshal(w.Body.Bytes(), &resp); err != nil {
				t.Fatalf("xml unmarshal: %v", err)
			}

			if got := resp.CreateGroupResult.Group.GroupName; got != name {
				t.Fatalf("GroupName: got %q, want %q", got, name)
			}
		})
	}
}

func TestPaginate(t *testing.T) {
	t.Parallel()

	identity := func(s string) string { return s }
	ascending := []string{"a", "b", "c", "d", "e"}
	descending := []string{"e", "d", "c", "b", "a"}

	tests := []struct {
		name       string
		items      []string
		descending bool
		req        PageRequest
		want       []string
		truncated  bool
	}{
		{name: "everything fits", items: ascending, req: PageRequest{MaxItems: 5}, want: ascending},
		{name: "first page", items: ascending, req: PageRequest{MaxItems: 2}, want: []string{"a", "b"}, truncated: true},
		{name: "descending first page", items: descending, descending: true, req: PageRequest{MaxItems: 2}, want: []string{"e", "d"}, truncated: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, info, err := paginate(tt.items, identity, "scope", tt.req, tt.descending)
			if err != nil {
				t.Fatal(err)
			}

			if !slices.Equal(got, tt.want) || info.IsTruncated != tt.truncated || (info.Marker != "") != tt.truncated {
				t.Fatalf("got %v %+v, want %v truncated=%v", got, info, tt.want, tt.truncated)
			}
		})
	}
}

func TestPaginate_ResumesAfterDeletedItem(t *testing.T) {
	t.Parallel()

	identity := func(s string) string { return s }

	_, info, err := paginate([]string{"a", "b", "c", "d"}, identity, "scope", PageRequest{MaxItems: 2}, false)
	if err != nil {
		t.Fatal(err)
	}

	// "b", the last item of the first page, is deleted before the next call.
	got, _, err := paginate([]string{"a", "c", "d"}, identity, "scope", PageRequest{MaxItems: 2, Marker: info.Marker}, false)
	if err != nil {
		t.Fatal(err)
	}

	if want := []string{"c", "d"}; !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestPaginate_RejectsForeignMarkers(t *testing.T) {
	t.Parallel()

	identity := func(s string) string { return s }

	_, info, err := paginate([]string{"a", "b", "c"}, identity, "scope-a", PageRequest{MaxItems: 1}, false)
	if err != nil {
		t.Fatal(err)
	}

	for name, marker := range map[string]string{"not base64": "%%%", "other scope": info.Marker} {
		scope := "scope-b"
		if name == "not base64" {
			scope = "scope-a"
		}

		if _, _, err := paginate([]string{"a", "b", "c"}, identity, scope, PageRequest{Marker: marker}, false); err == nil {
			t.Errorf("%s: expected an Invalid Marker error", name)
		}
	}
}

func TestValidateName(t *testing.T) {
	t.Parallel()

	tests := []struct {
		value string
		valid bool
	}{
		{"admins", true},
		{"Dev_Ops+1=2,x.y@z-w", true},
		{"123", true},
		{strings.Repeat("a", 128), true},
		{strings.Repeat("a", 129), false},
		{"", false},
		{"has space", false},
		{"slash/name", false},
		{"trailing\n", false},
	}

	for _, tt := range tests {
		if got := validateName("GroupName", tt.value) == nil; got != tt.valid {
			t.Errorf("validateName(%q): valid=%v, want %v", tt.value, got, tt.valid)
		}
	}
}

func TestValidatePolicyDocument(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		document string
		code     string
	}{
		{"valid", `{"Version":"2012-10-17","Statement":[]}`, ""},
		{"empty", "", errValidation},
		{"not json", "not json", errMalformedPolicy},
		{"array", `[]`, errMalformedPolicy},
		{"no statement", `{"Version":"2012-10-17"}`, errMalformedPolicy},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			err := validatePolicyDocument("PolicyDocument", tt.document)

			switch {
			case tt.code == "" && err != nil:
				t.Fatalf("unexpected error %v", err)
			case tt.code != "" && (err == nil || err.Code != tt.code):
				t.Fatalf("got %v, want code %s", err, tt.code)
			}
		})
	}
}

func TestEncodePolicyDocument(t *testing.T) {
	t.Parallel()

	got := encodePolicyDocument(`{"a": "b+c/d~e"}`)
	if want := "%7B%22a%22%3A%20%22b%2Bc%2Fd~e%22%7D"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

// TestMemoryStorage_LoadsSnapshotWithoutPolicyVersions covers snapshots written
// before policies had versions, which stored a single PolicyDocument.
func TestMemoryStorage_LoadsSnapshotWithoutPolicyVersions(t *testing.T) {
	t.Parallel()

	snapshot := `{"policies":{"arn:aws:iam::123456789012:policy/p":{"PolicyName":"p","Arn":"arn:aws:iam::123456789012:policy/p","Path":"/","DefaultVersionID":"v1","PolicyDocument":"{\"Statement\":[]}"}}}`

	s := NewMemoryStorage()
	if err := json.Unmarshal([]byte(snapshot), s); err != nil {
		t.Fatal(err)
	}

	version, err := s.GetPolicyVersion(t.Context(), "arn:aws:iam::123456789012:policy/p", "v1")
	if err != nil {
		t.Fatal(err)
	}

	if version.Document != `{"Statement":[]}` || !version.IsDefaultVersion {
		t.Fatalf("got %+v, want the legacy document as the default v1", version)
	}

	next, err := s.CreatePolicyVersion(t.Context(), "arn:aws:iam::123456789012:policy/p", `{"Statement":[]}`, false)
	if err != nil {
		t.Fatal(err)
	}

	if next.VersionID != "v2" {
		t.Fatalf("next version: got %s, want v2", next.VersionID)
	}
}

func TestMemoryStorage_GroupsSurviveSnapshotRoundTrip(t *testing.T) {
	t.Parallel()

	s := NewMemoryStorage()
	ctx := t.Context()

	if _, err := s.CreateUser(ctx, &CreateUserRequest{UserName: "u"}); err != nil {
		t.Fatal(err)
	}

	if _, err := s.CreateGroup(ctx, "G", ""); err != nil {
		t.Fatal(err)
	}

	if err := s.AddUserToGroup(ctx, "g", "u"); err != nil {
		t.Fatal(err)
	}

	if err := s.PutGroupPolicy(ctx, "G", "inline", `{"Statement":[]}`); err != nil {
		t.Fatal(err)
	}

	data, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}

	restored := NewMemoryStorage()
	if err := json.Unmarshal(data, restored); err != nil {
		t.Fatal(err)
	}

	got, err := restored.GetGroup(ctx, "G", PageRequest{})
	if err != nil {
		t.Fatal(err)
	}

	if len(got.Users) != 1 || got.Users[0].UserName != "u" {
		t.Fatalf("members after restore: %+v", got.Users)
	}

	if _, err := restored.GetGroupPolicy(ctx, "G", "inline"); err != nil {
		t.Fatalf("inline policy after restore: %v", err)
	}
}

func TestMemoryStorage_AddUserToGroup_LimitsGroupsPerUser(t *testing.T) {
	t.Parallel()

	s := NewMemoryStorage()
	ctx := t.Context()

	if _, err := s.CreateUser(ctx, &CreateUserRequest{UserName: "u"}); err != nil {
		t.Fatal(err)
	}

	names := make([]string, 0, maxGroupsPerUser+1)
	for i := range maxGroupsPerUser + 1 {
		names = append(names, "g"+string(rune('a'+i)))
	}

	for i, name := range names {
		if _, err := s.CreateGroup(ctx, name, ""); err != nil {
			t.Fatal(err)
		}

		err := s.AddUserToGroup(ctx, name, "u")

		var iamErr *Error

		switch {
		case i < maxGroupsPerUser && err != nil:
			t.Fatalf("add #%d: %v", i, err)
		case i == maxGroupsPerUser && (!errors.As(err, &iamErr) || iamErr.Code != errLimitExceeded):
			t.Fatalf("add #%d: got %v, want LimitExceeded", i, err)
		}
	}
}
