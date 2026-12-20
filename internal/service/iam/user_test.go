package iam

import (
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
)

const (
	testTagName      = "Name"
	testTagNameLower = "name"

	paramSessionDuration      = "MaxSigninSessionDuration"
	paramResetSessionDuration = "ResetMaxSigninSessionDuration"
)

func TestCheckPasswordPolicy(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		password string
		wantErr  bool
	}{
		{name: "four classes", password: "Passw0rd!", wantErr: false},
		{name: "three classes", password: "Password1", wantErr: false},
		{name: "two classes", password: "password1", wantErr: true},
		{name: "one class", password: "password", wantErr: true},
		{name: "too short", password: "Pw0!", wantErr: true},
		{name: "seven characters", password: "Passw0!", wantErr: true},
		{name: "only unlisted punctuation", password: "pass~word~1", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			err := checkPasswordPolicy(tt.password)
			if (err != nil) != tt.wantErr {
				t.Fatalf("checkPasswordPolicy(%q) = %v, wantErr %v", tt.password, err, tt.wantErr)
			}

			if err != nil && err.Code != errPasswordPolicy {
				t.Errorf("code = %q, want %q", err.Code, errPasswordPolicy)
			}
		})
	}
}

func TestValidateTags(t *testing.T) {
	t.Parallel()

	many := make([]Tag, maxTagsPerEntity+1)
	for i := range many {
		many[i] = Tag{Key: strings.Repeat("k", i+1), Value: "v"}
	}

	tests := []struct {
		name     string
		tags     []Tag
		wantCode string
	}{
		{name: "valid", tags: []Tag{{Key: testTagName, Value: "x"}, {Key: "a b:c/d=e+f-g@h.i_j", Value: ""}}},
		{name: "missing", tags: nil, wantCode: errValidation},
		{name: "too many", tags: many, wantCode: errValidation},
		{name: "empty key", tags: []Tag{{Key: "", Value: "x"}}, wantCode: errValidation},
		{name: "bad key character", tags: []Tag{{Key: "a#b", Value: "x"}}, wantCode: errValidation},
		{name: "bad value character", tags: []Tag{{Key: "a", Value: "x#"}}, wantCode: errValidation},
		{name: "long key", tags: []Tag{{Key: strings.Repeat("k", maxTagKeyLength+1), Value: "x"}}, wantCode: errValidation},
		{name: "long value", tags: []Tag{{Key: "a", Value: strings.Repeat("v", maxTagValueLength+1)}}, wantCode: errValidation},
		{name: "duplicate differing in case", tags: []Tag{{Key: testTagName, Value: "x"}, {Key: testTagNameLower, Value: "y"}}, wantCode: errInvalidInput},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			err := validateTags(tt.tags)

			switch {
			case tt.wantCode == "" && err != nil:
				t.Fatalf("validateTags() = %v, want nil", err)
			case tt.wantCode != "" && (err == nil || err.Code != tt.wantCode):
				t.Fatalf("validateTags() = %v, want code %q", err, tt.wantCode)
			}
		})
	}
}

func TestMergeTags(t *testing.T) {
	t.Parallel()

	existing := []Tag{{Key: testTagName, Value: "old"}, {Key: "Owner", Value: "a"}}

	merged, err := mergeTags(existing, []Tag{{Key: testTagNameLower, Value: "new"}, {Key: "Env", Value: "dev"}}, userTagsQuota)
	if err != nil {
		t.Fatal(err)
	}

	want := []Tag{{Key: testTagNameLower, Value: "new"}, {Key: "Owner", Value: "a"}, {Key: "Env", Value: "dev"}}
	if !slices.Equal(merged, want) {
		t.Errorf("merged = %v, want %v", merged, want)
	}

	if existing[0].Value != "old" {
		t.Error("mergeTags modified its input")
	}

	full := make([]Tag, maxTagsPerEntity)
	for i := range full {
		full[i] = Tag{Key: strings.Repeat("k", i+1)}
	}

	_, err = mergeTags(full, []Tag{{Key: "extra"}}, userTagsQuota)

	var iamErr *Error
	if !errors.As(err, &iamErr) || iamErr.Code != errLimitExceeded {
		t.Errorf("mergeTags over the quota = %v, want %s", err, errLimitExceeded)
	}
}

func TestUpdateUser_RenameCarriesReferences(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	s := NewMemoryStorage()

	mustOK(t, ignoreResult(s.CreateUser(ctx, &CreateUserRequest{UserName: "old-name"})))
	mustOK(t, ignoreResult(s.CreateUser(ctx, &CreateUserRequest{UserName: "taken"})))
	mustOK(t, ignoreResult(s.CreateGroup(ctx, "devs", "")))
	mustOK(t, s.AddUserToGroup(ctx, "devs", "old-name"))
	mustOK(t, ignoreResult(s.CreateLoginProfile(ctx, "old-name", false, nil)))

	key, err := s.CreateAccessKey(ctx, "old-name")
	mustOK(t, err)

	newName, newPath, taken := "new-name", "/team/", "taken"

	err = s.UpdateUser(ctx, "old-name", nil, &taken)

	var iamErr *Error
	if !errors.As(err, &iamErr) || iamErr.Code != errEntityAlreadyExists {
		t.Fatalf("rename onto an existing user = %v, want %s", err, errEntityAlreadyExists)
	}

	mustOK(t, s.UpdateUser(ctx, "old-name", &newPath, &newName))

	if _, err := s.GetUser(ctx, "old-name"); err == nil {
		t.Error("old user name still resolves")
	}

	user, err := s.GetUser(ctx, newName)
	mustOK(t, err)

	if want := "arn:aws:iam::" + s.accountID + ":user/team/new-name"; user.Arn != want {
		t.Errorf("Arn = %q, want %q", user.Arn, want)
	}

	groups, _, err := s.ListGroupsForUser(ctx, newName, PageRequest{})
	if err != nil || len(groups) != 1 {
		t.Errorf("ListGroupsForUser(new) = %v, %v; want the renamed user to stay in its group", groups, err)
	}

	keys, err := s.ListAccessKeys(ctx, newName, 0)
	if err != nil || len(keys) != 1 || keys[0].AccessKeyID != key.AccessKeyID || keys[0].UserName != newName {
		t.Errorf("ListAccessKeys(new) = %v, %v; want the key to follow the user", keys, err)
	}

	profile, err := s.GetLoginProfile(ctx, newName)
	if err != nil || profile.UserName != newName {
		t.Errorf("GetLoginProfile(new) = %v, %v; want the profile to follow the user", profile, err)
	}

	owner, _, err := s.GetAccessKeyLastUsed(ctx, key.AccessKeyID)
	if err != nil || owner != newName {
		t.Errorf("GetAccessKeyLastUsed owner = %q, %v; want %q", owner, err, newName)
	}
}

// ignoreResult drops the value of a storage call whose error is all a test
// setup step needs.
func ignoreResult[T any](_ T, err error) error {
	return err
}

// mustOK fails the test now when err is not nil.
func mustOK(t *testing.T, err error) {
	t.Helper()

	if err != nil {
		t.Fatal(err)
	}
}

// callQuery dispatches one Query request to svc and returns the response.
func callQuery(t *testing.T, svc *Service, form url.Values) *httptest.ResponseRecorder {
	t.Helper()

	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	w := httptest.NewRecorder()
	svc.DispatchAction(w, req)

	return w
}

// TestLoginProfile_MaxSigninSessionDuration covers the session duration
// members, which the SDK version of the integration tests does not expose.
func TestLoginProfile_MaxSigninSessionDuration(t *testing.T) {
	t.Parallel()

	svc := New(NewMemoryStorage())
	if _, err := svc.storage.CreateUser(t.Context(), &CreateUserRequest{UserName: "u"}); err != nil {
		t.Fatal(err)
	}

	create := url.Values{
		"Action": {"CreateLoginProfile"}, "UserName": {"u"}, "Password": {"Passw0rd!x"}, paramSessionDuration: {"3600"},
	}

	if w := callQuery(t, svc, create); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "<MaxSigninSessionDuration>3600</MaxSigninSessionDuration>") {
		t.Fatalf("CreateLoginProfile: %d %s", w.Code, w.Body.String())
	}

	update := func(extra url.Values) *httptest.ResponseRecorder {
		form := url.Values{"Action": {"UpdateLoginProfile"}, "UserName": {"u"}}
		maps.Copy(form, extra)

		return callQuery(t, svc, form)
	}

	if w := update(url.Values{paramSessionDuration: {"7200"}}); w.Code != http.StatusOK {
		t.Fatalf("UpdateLoginProfile: %d %s", w.Code, w.Body.String())
	}

	profile, err := svc.storage.GetLoginProfile(t.Context(), "u")
	if err != nil || profile.MaxSigninSessionDuration == nil || *profile.MaxSigninSessionDuration != 7200 {
		t.Fatalf("after update: %+v, %v; want 7200", profile, err)
	}

	if w := update(url.Values{paramResetSessionDuration: {"true"}}); w.Code != http.StatusOK {
		t.Fatalf("reset: %d %s", w.Code, w.Body.String())
	}

	if profile, err = svc.storage.GetLoginProfile(t.Context(), "u"); err != nil || profile.MaxSigninSessionDuration != nil {
		t.Fatalf("after reset: %+v, %v; want no duration", profile, err)
	}

	for name, extra := range map[string]url.Values{
		"too short":        {paramSessionDuration: {"3599"}},
		"too long":         {paramSessionDuration: {"7776001"}},
		"not a number":     {paramSessionDuration: {"soon"}},
		"set and reset":    {paramSessionDuration: {"7200"}, paramResetSessionDuration: {"true"}},
		"reset not a bool": {paramResetSessionDuration: {"maybe"}},
	} {
		if w := update(extra); w.Code != http.StatusBadRequest {
			t.Errorf("%s: got %d, want 400: %s", name, w.Code, w.Body.String())
		}
	}
}

func TestPutUserPolicy_QuotaCountsWithoutWhitespace(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	s := NewMemoryStorage()

	if _, err := s.CreateUser(ctx, &CreateUserRequest{UserName: "u"}); err != nil {
		t.Fatal(err)
	}

	// Padding with white space does not push a policy over the quota.
	padded := `{"Statement":[]}` + strings.Repeat(" \n", maxUserInlinePolicySize)
	if err := s.PutUserPolicy(ctx, "u", "padded", padded); err != nil {
		t.Fatalf("white space must not count: %v", err)
	}

	big := `{"Statement":"` + strings.Repeat("a", maxUserInlinePolicySize) + `"}`

	err := s.PutUserPolicy(ctx, "u", "big", big)

	var iamErr *Error
	if !errors.As(err, &iamErr) || iamErr.Code != errLimitExceeded {
		t.Fatalf("PutUserPolicy over the quota = %v, want %s", err, errLimitExceeded)
	}

	// Replacing a policy releases its own size first.
	if err := s.PutUserPolicy(ctx, "u", "padded", `{"Statement":[]}`); err != nil {
		t.Fatal(err)
	}
}
