package iam

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/sivchari/kumo/internal/service"
)

const (
	testDocument = `{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Action":"s3:GetObject","Resource":"*"}]}`
	testPolicy   = "PolicyDocument=" + testDocument
	testTrust    = "AssumeRolePolicyDocument=" +
		`{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Principal":{"Service":"ec2.amazonaws.com"},"Action":"sts:AssumeRole"}]}`

	createUser          = "Action=CreateUser"
	createRole          = "Action=CreateRole"
	createPolicyVersion = "Action=CreatePolicyVersion"
	getRole             = "Action=GetRole"
)

var requestIDPattern = regexp.MustCompile(`<RequestId>[^<]*</RequestId>`)

// callQuery dispatches one Query request, written as "Key=Value" pairs, to svc.
func callQuery(t *testing.T, svc *Service, pairs ...string) *httptest.ResponseRecorder {
	t.Helper()

	form := url.Values{}

	for _, pair := range pairs {
		key, value, _ := strings.Cut(pair, "=")
		form.Set(key, value)
	}

	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	w := httptest.NewRecorder()
	svc.DispatchAction(w, req)

	return w
}

// answer returns the body of a request that must succeed, without its request ID.
func answer(t *testing.T, svc *Service, pairs ...string) string {
	t.Helper()

	w := callQuery(t, svc, pairs...)
	if w.Code != http.StatusOK {
		t.Fatalf("%v: %d %s", pairs, w.Code, w.Body.String())
	}

	return requestIDPattern.ReplaceAllString(w.Body.String(), "")
}

// createOneOfEverything creates a resource of every kind and returns the
// requests that read them back.
func createOneOfEverything(t *testing.T, svc *Service, policy string) [][]string {
	t.Helper()

	const (
		user    = "UserName=u"
		group   = "GroupName=g"
		role    = "RoleName=r"
		profile = "InstanceProfileName=i"
		inline  = "PolicyName=inline"
		key     = "Tags.member.1.Key=k"
		value   = "Tags.member.1.Value=v"
	)

	for _, write := range [][]string{
		{createUser, user, "Path=/team/", key, value},
		{"Action=CreateLoginProfile", user, "Password=Passw0rd!x", "PasswordResetRequired=true", "MaxSigninSessionDuration=3600"},
		{"Action=CreateGroup", group},
		{"Action=AddUserToGroup", group, user},
		{createRole, role, testTrust, "Description=d", "MaxSessionDuration=7200", key, value},
		{"Action=CreatePolicy", "PolicyName=p", testPolicy, "Description=d"},
		{createPolicyVersion, policy, testPolicy},
		{createPolicyVersion, policy, testPolicy, "SetAsDefault=true"},
		{"Action=DeletePolicyVersion", policy, "VersionId=v2"},
		{"Action=AttachUserPolicy", user, policy},
		{"Action=AttachRolePolicy", role, policy},
		{"Action=AttachGroupPolicy", group, policy},
		{"Action=PutUserPolicy", user, inline, testPolicy},
		{"Action=PutRolePolicy", role, inline, testPolicy},
		{"Action=PutGroupPolicy", group, inline, testPolicy},
		{"Action=CreateInstanceProfile", profile},
		{"Action=AddRoleToInstanceProfile", profile, role},
		{"Action=CreateOpenIDConnectProvider", "Url=https://example.com", "ClientIDList.member.1=c", "ThumbprintList.member.1=" + strings.Repeat("a", 40)},
	} {
		answer(t, svc, write...)
	}

	created := answer(t, svc, "Action=CreateAccessKey", user)
	keyID := "AccessKeyId=" + regexp.MustCompile(`<AccessKeyId>([^<]+)`).FindStringSubmatch(created)[1]
	answer(t, svc, "Action=UpdateAccessKey", user, keyID, "Status=Inactive")

	oidc := "OpenIDConnectProviderArn=arn:aws:iam::" + service.AccountID() + ":oidc-provider/example.com"

	return [][]string{
		{"Action=GetUser", user},
		{"Action=GetLoginProfile", user},
		{"Action=ListAccessKeys", user},
		{"Action=GetAccessKeyLastUsed", keyID},
		{"Action=GetGroup", group},
		{getRole, role},
		{"Action=GetPolicy", policy},
		{"Action=ListPolicyVersions", policy},
		{"Action=GetPolicyVersion", policy, "VersionId=v3"},
		{"Action=ListAttachedUserPolicies", user},
		{"Action=ListAttachedRolePolicies", role},
		{"Action=ListAttachedGroupPolicies", group},
		{"Action=GetUserPolicy", user, inline},
		{"Action=GetRolePolicy", role, inline},
		{"Action=GetGroupPolicy", group, inline},
		{"Action=GetInstanceProfile", profile},
		{"Action=GetOpenIDConnectProvider", oidc},
	}
}

// TestService_RestartKeepsEveryResource reads every kind of resource before and
// after a restart from the data directory: the answers must not change.
func TestService_RestartKeepsEveryResource(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	svc := New(NewMemoryStorage(WithDataDir(dir)))
	policy := "PolicyArn=arn:aws:iam::" + service.AccountID() + ":policy/p"
	reads := createOneOfEverything(t, svc, policy)

	before := make([]string, len(reads))
	for i, read := range reads {
		before[i] = answer(t, svc, read...)
	}

	if err := svc.Close(); err != nil {
		t.Fatal(err)
	}

	restarted := New(NewMemoryStorage(WithDataDir(dir)))

	for i, read := range reads {
		if after := answer(t, restarted, read...); after != before[i] {
			t.Errorf("%v changed:\n before %s\n after  %s", read, before[i], after)
		}
	}

	// A version number is not issued twice across a restart.
	next := answer(t, restarted, createPolicyVersion, policy, testPolicy)
	if !strings.Contains(next, "<VersionId>v4</VersionId>") {
		t.Errorf("version after the restart: %s", next)
	}
}

// TestMemoryStorage_LoadsNamesThatDifferOnlyInCase covers snapshots written
// while names were distinguished by case, and roles could be deleted while an
// instance profile held them.
func TestMemoryStorage_LoadsNamesThatDifferOnlyInCase(t *testing.T) {
	t.Parallel()

	snapshot := `{"users":{"dev":{"UserName":"dev"},"Dev":{"UserName":"Dev"}},` +
		`"roles":{"app":{"RoleName":"app"},"App":{"RoleName":"App"}},` +
		`"instanceProfiles":{"p":{"InstanceProfileName":"p","Roles":[{"RoleName":"gone"}]}}}`

	s := NewMemoryStorage()
	if err := json.Unmarshal([]byte(snapshot), s); err != nil {
		t.Fatal(err)
	}

	svc := New(s)

	// Each spelling selects its own entity, any other the first in byte order.
	const capitalized = "Dev"

	for requested, want := range map[string]string{"dev": "dev", capitalized: capitalized, "DEV": capitalized} {
		if got := answer(t, svc, "Action=GetUser", "UserName="+requested); !strings.Contains(got, "<UserName>"+want+"</UserName>") {
			t.Errorf("GetUser %s: %s", requested, got)
		}
	}

	for _, create := range [][]string{
		{createUser, "UserName=DEV"},
		{createRole, "RoleName=APP", testTrust},
	} {
		if w := callQuery(t, svc, create...); w.Code != http.StatusConflict {
			t.Errorf("%v: %d, want 409", create, w.Code)
		}
	}

	answer(t, svc, "Action=DeleteUser", "UserName=dev")
	answer(t, svc, "Action=GetUser", "UserName=Dev")
	answer(t, svc, "Action=DeleteRole", "RoleName=app")
	answer(t, svc, getRole, "RoleName=App")

	// The deleted role the profile still named is gone.
	answer(t, svc, "Action=DeleteInstanceProfile", "InstanceProfileName=P")
}

// TestMemoryStorage_LoadsOlderSnapshot covers a snapshot written before
// policies had versions, and before groups and access keys existed.
func TestMemoryStorage_LoadsOlderSnapshot(t *testing.T) {
	t.Parallel()

	const arn = "arn:aws:iam::123456789012:policy/p"

	snapshot := `{"users":{"u":{"UserName":"u"}},"policies":{"` + arn + `":{"PolicyName":"p","Arn":"` + arn +
		`","Path":"/","DefaultVersionID":"v1","PolicyDocument":"{\"Statement\":[]}"}}}`

	s := NewMemoryStorage()
	if err := json.Unmarshal([]byte(snapshot), s); err != nil {
		t.Fatal(err)
	}

	svc := New(s)

	got := answer(t, svc, "Action=GetPolicyVersion", "PolicyArn="+arn, "VersionId=v1")
	if !strings.Contains(got, "<IsDefaultVersion>true</IsDefaultVersion>") || !strings.Contains(got, "%22Statement%22") {
		t.Errorf("legacy document: %s", got)
	}

	next := answer(t, svc, createPolicyVersion, "PolicyArn="+arn, testPolicy)
	if !strings.Contains(next, "<VersionId>v2</VersionId>") {
		t.Errorf("next version: %s", next)
	}

	answer(t, svc, "Action=CreateAccessKey", "UserName=u")
	answer(t, svc, "Action=CreateGroup", "GroupName=g")
}
