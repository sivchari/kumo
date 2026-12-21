package sns

import (
	"fmt"
	"maps"
	"slices"
	"testing"
)

const (
	testPushCredential = "test-secret-credential"
	testTeamID         = "TEAM"
	testChannelID      = "channel-1"
)

func gcmApplication(t *testing.T, store *MemoryStorage, name string) *PlatformApplication {
	t.Helper()

	application, err := store.CreatePlatformApplication(t.Context(), name, platformGCM, map[string]string{attrPlatformCredential: testPushCredential})
	if err != nil {
		t.Fatalf("CreatePlatformApplication(%s): %v", name, err)
	}

	return application
}

func TestPlatformApplication_PublicAttributesHideTheCredential(t *testing.T) {
	t.Parallel()

	store := NewMemoryStorage("")

	application, err := store.CreatePlatformApplication(t.Context(), "app", platformAPNS, map[string]string{
		attrPlatformCredential:    testPushCredential,
		attrPlatformPrincipal:     "principal",
		attrApplePlatformTeamID:   testTeamID,
		attrApplePlatformBundleID: "bundle",
	})
	if err != nil {
		t.Fatal(err)
	}

	got := application.publicAttributes()
	want := map[string]string{attrApplePlatformTeamID: testTeamID, attrApplePlatformBundleID: "bundle"}

	if !maps.Equal(got, want) {
		t.Errorf("publicAttributes() = %v, want %v", got, want)
	}

	if application.Attributes[attrPlatformCredential] != testPushCredential {
		t.Error("the credential must stay stored")
	}
}

func TestPlatformApplication_StateSurvivesARestart(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	first := NewMemoryStorage("", WithDataDir(dir))

	application := gcmApplication(t, first, "persisted")

	endpoint, err := first.CreatePlatformEndpoint(t.Context(), application.ARN, "token", map[string]string{attrEndpointCustomUserData: "data"})
	if err != nil {
		t.Fatal(err)
	}

	first.OptedOutPhoneNumbers["+15555550100"] = struct{}{}

	if err := first.Close(); err != nil {
		t.Fatal(err)
	}

	second := NewMemoryStorage("", WithDataDir(dir))

	restored, err := second.GetPlatformApplication(t.Context(), application.ARN)
	if err != nil {
		t.Fatal(err)
	}

	if restored.Attributes[attrPlatformCredential] != testPushCredential {
		t.Errorf("restored credential = %q, want it kept", restored.Attributes[attrPlatformCredential])
	}

	gotEndpoint, err := second.GetEndpoint(t.Context(), endpoint.ARN)
	if err != nil {
		t.Fatal(err)
	}

	if got := gotEndpoint.Attributes[attrEndpointCustomUserData]; got != "data" {
		t.Errorf("restored CustomUserData = %q, want data", got)
	}

	optedOut, err := second.IsPhoneNumberOptedOut(t.Context(), "+15555550100")
	if err != nil || !optedOut {
		t.Errorf("IsPhoneNumberOptedOut = %v, %v; want true, nil", optedOut, err)
	}
}

func TestSMSOptOut_FollowsTheRecordedNumbers(t *testing.T) {
	t.Parallel()

	store := NewMemoryStorage("")
	store.OptedOutPhoneNumbers["+15555550100"] = struct{}{}
	store.OptedOutPhoneNumbers["+15555550101"] = struct{}{}

	listed, next, err := store.ListOptedOutPhoneNumbers(t.Context(), "")
	if err != nil {
		t.Fatal(err)
	}

	if want := []string{"+15555550100", "+15555550101"}; !slices.Equal(listed, want) || next != "" {
		t.Errorf("ListOptedOutPhoneNumbers = %v, %q; want %v and no token", listed, next, want)
	}

	if err := store.OptInPhoneNumber(t.Context(), "+15555550100"); err != nil {
		t.Fatal(err)
	}

	optedOut, err := store.IsPhoneNumberOptedOut(t.Context(), "+15555550100")
	if err != nil || optedOut {
		t.Errorf("after opt-in IsPhoneNumberOptedOut = %v, %v; want false, nil", optedOut, err)
	}

	optedOut, err = store.IsPhoneNumberOptedOut(t.Context(), "+15555550101")
	if err != nil || !optedOut {
		t.Errorf("untouched number IsPhoneNumberOptedOut = %v, %v; want true, nil", optedOut, err)
	}
}

func TestSMSOptOut_ListPaginates(t *testing.T) {
	t.Parallel()

	store := NewMemoryStorage("")

	for i := range listPageSize + 1 {
		store.OptedOutPhoneNumbers[fmt.Sprintf("+1555555%04d", i)] = struct{}{}
	}

	first, next, err := store.ListOptedOutPhoneNumbers(t.Context(), "")
	if err != nil {
		t.Fatal(err)
	}

	if len(first) != listPageSize || next == "" {
		t.Fatalf("first page = %d numbers, token %q; want %d and a token", len(first), next, listPageSize)
	}

	second, next, err := store.ListOptedOutPhoneNumbers(t.Context(), next)
	if err != nil {
		t.Fatal(err)
	}

	if len(second) != 1 || next != "" {
		t.Fatalf("second page = %d numbers, token %q; want 1 and no token", len(second), next)
	}
}

func TestPlatformEndpoint_CreateIsIdempotentOnTokenAndSettings(t *testing.T) {
	t.Parallel()

	store := NewMemoryStorage("")
	application := gcmApplication(t, store, "idempotent")

	first, err := store.CreatePlatformEndpoint(t.Context(), application.ARN, "token", nil)
	if err != nil {
		t.Fatal(err)
	}

	// An absent Enabled is the same as true.
	again, err := store.CreatePlatformEndpoint(t.Context(), application.ARN, "token", map[string]string{attrEndpointEnabled: "TRUE"})
	if err != nil {
		t.Fatal(err)
	}

	if again.ARN != first.ARN {
		t.Errorf("same token and settings returned %s, want %s", again.ARN, first.ARN)
	}

	_, err = store.CreatePlatformEndpoint(t.Context(), application.ARN, "token", map[string]string{attrEndpointEnabled: "false"})
	expectTopicErrorCode(t, err, errInvalidParameter)

	// Another application may register the same token.
	other := gcmApplication(t, store, "idempotent-other")

	second, err := store.CreatePlatformEndpoint(t.Context(), other.ARN, "token", nil)
	if err != nil {
		t.Fatal(err)
	}

	if second.ARN == first.ARN {
		t.Error("two applications share an endpoint")
	}
}

func TestPlatformEndpoint_DisabledEndpointRefusesPublish(t *testing.T) {
	t.Parallel()

	store := NewMemoryStorage("")
	application := gcmApplication(t, store, "publish")

	endpoint, err := store.CreatePlatformEndpoint(t.Context(), application.ARN, "token", nil)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := store.PublishMessage(t.Context(), endpoint.ARN, &PublishBatchEntry{Message: "m"}); err != nil {
		t.Fatalf("publish to an enabled endpoint: %v", err)
	}

	if err := store.SetEndpointAttributes(t.Context(), endpoint.ARN, map[string]string{attrEndpointEnabled: attrValueFalse}); err != nil {
		t.Fatal(err)
	}

	_, err = store.PublishMessage(t.Context(), endpoint.ARN, &PublishBatchEntry{Message: "m"})
	expectTopicErrorCode(t, err, errEndpointDisabled)

	// The message is validated before the endpoint is looked at.
	_, err = store.PublishMessage(t.Context(), endpoint.ARN, &PublishBatchEntry{Message: ""})
	expectTopicErrorCode(t, err, errInvalidParameter)
}

func TestPlatformApplication_PlatformRules(t *testing.T) {
	t.Parallel()

	tests := []struct {
		platform       string
		needsPrincipal bool
		apple          bool
	}{
		{platformADM, true, false},
		{platformAPNS, true, true},
		{platformAPNSSandbox, true, true},
		{platformAPNSVoIP, true, true},
		{platformAPNSVoIPSandbox, true, true},
		{platformMacOS, true, true},
		{platformMacOSSandbox, true, true},
		{platformBaidu, true, false},
		{platformWNS, true, false},
		{platformGCM, false, false},
		{platformMPNS, false, false},
	}

	for _, tt := range tests {
		t.Run(tt.platform, func(t *testing.T) {
			t.Parallel()

			store := NewMemoryStorage("")

			credentialOnly := map[string]string{attrPlatformCredential: testPushCredential}

			_, err := store.CreatePlatformApplication(t.Context(), "app", tt.platform, credentialOnly)
			if tt.needsPrincipal {
				expectTopicErrorCode(t, err, errInvalidParameter)
			} else if err != nil {
				t.Errorf("credential alone: %v", err)
			}

			withTeam := map[string]string{
				attrPlatformCredential:  testPushCredential,
				attrPlatformPrincipal:   "principal",
				attrApplePlatformTeamID: testTeamID,
			}

			_, err = store.CreatePlatformApplication(t.Context(), "app-team", tt.platform, withTeam)
			if tt.apple && err != nil {
				t.Errorf("ApplePlatformTeamID on an Apple platform: %v", err)
			}

			if !tt.apple {
				expectTopicErrorCode(t, err, errInvalidParameter)
			}
		})
	}
}

func TestPlatformApplication_RefusesAnUnknownPlatform(t *testing.T) {
	t.Parallel()

	store := NewMemoryStorage("")

	_, err := store.CreatePlatformApplication(t.Context(), "app", "SMOKE_SIGNAL", map[string]string{attrPlatformCredential: testPushCredential})
	expectTopicErrorCode(t, err, errInvalidParameter)
}

func TestPlatformEndpoint_BaiduNeedsChannelAndUser(t *testing.T) {
	t.Parallel()

	store := NewMemoryStorage("")

	application, err := store.CreatePlatformApplication(t.Context(), "baidu", platformBaidu, map[string]string{
		attrPlatformCredential: testPushCredential,
		attrPlatformPrincipal:  "api-key",
	})
	if err != nil {
		t.Fatal(err)
	}

	_, err = store.CreatePlatformEndpoint(t.Context(), application.ARN, testChannelID, nil)
	expectTopicErrorCode(t, err, errInvalidParameter)

	_, err = store.CreatePlatformEndpoint(t.Context(), application.ARN, "other", map[string]string{attrEndpointChannelID: testChannelID, attrEndpointUserID: "user-1"})
	expectTopicErrorCode(t, err, errInvalidParameter)

	attrs := map[string]string{attrEndpointChannelID: testChannelID, attrEndpointUserID: "user-1"}

	first, err := store.CreatePlatformEndpoint(t.Context(), application.ARN, testChannelID, attrs)
	if err != nil {
		t.Fatal(err)
	}

	again, err := store.CreatePlatformEndpoint(t.Context(), application.ARN, testChannelID, attrs)
	if err != nil || again.ARN != first.ARN {
		t.Errorf("idempotent create = %v, %v; want %s", again, err, first.ARN)
	}

	_, err = store.CreatePlatformEndpoint(t.Context(), application.ARN, testChannelID, map[string]string{attrEndpointChannelID: testChannelID, attrEndpointUserID: "user-2"})
	expectTopicErrorCode(t, err, errInvalidParameter)
}

func TestPageOfSorted_ResumesAfterADeletedKey(t *testing.T) {
	t.Parallel()

	keys := make([]string, 0, listPageSize+2)
	for i := range listPageSize + 2 {
		keys = append(keys, fmt.Sprintf("k%04d", i))
	}

	_, token := pageOfSorted(keys, "")
	if token != keys[listPageSize] {
		t.Fatalf("token = %q, want %q", token, keys[listPageSize])
	}

	// The key the token names is gone by the time the next page is asked for.
	remaining := slices.Delete(slices.Clone(keys), listPageSize, listPageSize+1)

	page, next := pageOfSorted(remaining, token)
	if want := []string{keys[listPageSize+1]}; !slices.Equal(page, want) || next != "" {
		t.Errorf("page = %v, token %q; want %v and no token", page, next, want)
	}
}
