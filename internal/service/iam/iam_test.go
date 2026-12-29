package iam

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/sivchari/kumo/internal/service"
)

func TestCheckPasswordPolicy(t *testing.T) {
	t.Parallel()

	tests := []struct {
		password string
		valid    bool
	}{
		{password: "Passw0rd!", valid: true},
		{password: "Password1", valid: true},
		{password: "password1", valid: false},
		{password: "Passw0!", valid: false},
		{password: "pass~word~1", valid: false},
	}

	for _, tt := range tests {
		if got := checkPasswordPolicy(tt.password) == nil; got != tt.valid {
			t.Errorf("checkPasswordPolicy(%q): valid=%v, want %v", tt.password, got, tt.valid)
		}
	}
}

// TestValidateName covers the characters IAM allows in a name besides letters
// and digits.
func TestValidateName(t *testing.T) {
	t.Parallel()

	for value, valid := range map[string]bool{
		"Dev_Ops+1=2,x.y@z-w":    true,
		strings.Repeat("a", 128): true,
		"":                       false,
		"slash/name":             false,
		"trailing\n":             false,
	} {
		if got := validateName("GroupName", value) == nil; got != valid {
			t.Errorf("validateName(%q): valid=%v, want %v", value, got, valid)
		}
	}
}

func TestPaginate_DefaultLimit(t *testing.T) {
	t.Parallel()

	items := make([]string, 101)
	for i := range items {
		items[i] = fmt.Sprintf("%03d", i)
	}

	got, info, err := paginate(items, func(s string) string { return s }, "scope", PageRequest{}, false)
	if err != nil {
		t.Fatal(err)
	}

	if !slices.Equal(got, items[:100]) || !info.IsTruncated || info.Marker == "" {
		t.Fatalf("got %d items, %+v; want the first 100 and a marker", len(got), info)
	}
}

// TestLoginProfile_MaxSigninSessionDuration covers the session duration
// members, which the SDK version of the integration tests does not expose.
func TestLoginProfile_MaxSigninSessionDuration(t *testing.T) {
	t.Parallel()

	svc := New(NewMemoryStorage())
	answer(t, svc, "Action=CreateUser", "UserName=u")

	update := func(members ...string) {
		t.Helper()
		answer(t, svc, append([]string{"Action=UpdateLoginProfile", "UserName=u"}, members...)...)
	}
	profile := func() string { return answer(t, svc, "Action=GetLoginProfile", "UserName=u") }
	duration := func(seconds string) string {
		return "<MaxSigninSessionDuration>" + seconds + "</MaxSigninSessionDuration>"
	}

	created := answer(t, svc, "Action=CreateLoginProfile", "UserName=u", "Password=Passw0rd!x", "MaxSigninSessionDuration=3600")
	if !strings.Contains(created, duration("3600")) {
		t.Errorf("CreateLoginProfile: %s", created)
	}

	update("MaxSigninSessionDuration=7200")
	update("PasswordResetRequired=true")

	if got := profile(); !strings.Contains(got, duration("7200")) {
		t.Errorf("after updating: %s", got)
	}

	update("ResetMaxSigninSessionDuration=true")

	if got := profile(); strings.Contains(got, "MaxSigninSessionDuration") {
		t.Errorf("after resetting: %s", got)
	}

	for _, members := range [][]string{
		{"MaxSigninSessionDuration=3599"},
		{"MaxSigninSessionDuration=7776001"},
		{"MaxSigninSessionDuration=soon"},
		{"MaxSigninSessionDuration=7200", "ResetMaxSigninSessionDuration=true"},
		{"ResetMaxSigninSessionDuration=maybe"},
	} {
		w := callQuery(t, svc, append([]string{"Action=UpdateLoginProfile", "UserName=u"}, members...)...)
		if w.Code != http.StatusBadRequest {
			t.Errorf("%v: got %d, want 400", members, w.Code)
		}
	}
}

const (
	sharedUser  = "UserName=shared"
	sharedRole  = "RoleName=shared"
	sharedGroup = "GroupName=shared"
)

// parallelWrites returns the writes one worker makes, to resources of its own
// and to the shared ones.
func parallelWrites(own, policy string) [][]string {
	inline := "PolicyName=" + own
	tagKey, tagValue := "Tags.member.1.Key="+own, "Tags.member.1.Value=v"

	return [][]string{
		{"Action=CreateUser", "UserName=" + own},
		{"Action=CreateRole", "RoleName=" + own, testTrust},
		{"Action=CreateGroup", "GroupName=" + own},
		{"Action=CreateInstanceProfile", "InstanceProfileName=" + own},
		{"Action=CreateOpenIDConnectProvider", "Url=https://" + own},
		{"Action=CreateAccessKey", sharedUser},
		{"Action=AddUserToGroup", sharedGroup, "UserName=" + own},
		{"Action=AttachUserPolicy", "UserName=" + own, policy},
		{"Action=AttachRolePolicy", "RoleName=" + own, policy},
		{"Action=AttachGroupPolicy", "GroupName=" + own, policy},
		{"Action=PutUserPolicy", sharedUser, inline, testPolicy},
		{"Action=PutRolePolicy", sharedRole, inline, testPolicy},
		{"Action=PutGroupPolicy", sharedGroup, inline, testPolicy},
		{"Action=TagUser", sharedUser, tagKey, tagValue},
		{"Action=TagRole", sharedRole, tagKey, tagValue},
		{createPolicyVersion, policy, testPolicy},
	}
}

// TestService_ConcurrentWrites runs the writes a parallel apply makes. Under
// the race detector it fails when a write does not hold the lock, and without
// it a lost update shows in the counts.
func TestService_ConcurrentWrites(t *testing.T) {
	t.Parallel()

	const (
		workers = 8
		member  = "<member>"
	)

	svc := New(NewMemoryStorage())
	policy := "PolicyArn=arn:aws:iam::" + service.AccountID() + ":policy/shared"

	answer(t, svc, "Action=CreateUser", sharedUser)
	answer(t, svc, "Action=CreateRole", sharedRole, testTrust)
	answer(t, svc, "Action=CreateGroup", sharedGroup)
	answer(t, svc, "Action=CreatePolicy", "PolicyName=shared", testPolicy)

	var wg sync.WaitGroup

	for i := range workers {
		wg.Go(func() {
			for _, write := range parallelWrites(fmt.Sprintf("w%d", i), policy) {
				// Quotas refuse some of these, which the counts below check.
				callQuery(t, svc, write...)
			}
		})
	}

	wg.Wait()

	for _, check := range []struct {
		read    []string
		element string
		want    int
	}{
		{[]string{"Action=ListAccessKeys", sharedUser}, "<AccessKeyId>", 2},
		{[]string{"Action=GetGroup", sharedGroup}, "<UserId>", workers},
		{[]string{"Action=ListUserTags", sharedUser}, "<Key>", workers},
		{[]string{"Action=ListRoleTags", sharedRole}, "<Key>", workers},
		{[]string{"Action=ListUserPolicies", sharedUser}, member, workers},
		{[]string{"Action=ListRolePolicies", sharedRole}, member, workers},
		{[]string{"Action=ListGroupPolicies", sharedGroup}, member, workers},
		{[]string{"Action=ListPolicyVersions", policy}, "<VersionId>", 5},
		{[]string{"Action=GetPolicy", policy}, fmt.Sprintf("<AttachmentCount>%d</AttachmentCount>", 3*workers), 1},
	} {
		if got := strings.Count(answer(t, svc, check.read...), check.element); got != check.want {
			t.Errorf("%v: %d %s, want %d", check.read, got, check.element, check.want)
		}
	}
}
