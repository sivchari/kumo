package secretsmanager

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"testing"
	"time"
)

const (
	tokenV1 = "11111111-1111-1111-1111-111111111111"
	tokenV2 = "22222222-2222-2222-2222-222222222222"
	tokenV3 = "33333333-3333-3333-3333-333333333333"

	labelBlue = "blue"
	tagKeyEnv = "env"

	testName    = "unit"
	testValue   = "one"
	nameMissing = "missing"
	nameNoValue = "no-value"
	nameDoomed  = "doomed"
)

// stagesByVersion flattens a secret into version -> sorted labels.
func stagesByVersion(s *Secret) map[string][]string {
	out := make(map[string][]string, len(s.VersionIDs))

	for id, v := range s.VersionIDs {
		out[id] = slices.Sorted(slices.Values(v.VersionStages))
	}

	return out
}

func newTestSecret(t *testing.T, store *MemoryStorage) *Secret {
	t.Helper()

	secret, err := store.CreateSecret(t.Context(), &CreateSecretRequest{
		Name:               testName,
		SecretString:       testValue,
		ClientRequestToken: tokenV1,
	})
	if err != nil {
		t.Fatalf("CreateSecret: %v", err)
	}

	return secret
}

func TestPutSecretValue_StageMovement(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		stages []string
		want   map[string][]string
	}{
		{
			name:   "default stage moves AWSCURRENT and sets AWSPREVIOUS",
			stages: nil,
			want: map[string][]string{
				tokenV1: {stagePrevious},
				tokenV2: {stageCurrent},
			},
		},
		{
			name:   "AWSPENDING leaves AWSCURRENT in place",
			stages: []string{stagePending},
			want: map[string][]string{
				tokenV1: {stageCurrent},
				tokenV2: {stagePending},
			},
		},
		{
			name:   "custom label alongside AWSCURRENT",
			stages: []string{stageCurrent, labelBlue},
			want: map[string][]string{
				tokenV1: {stagePrevious},
				tokenV2: {stageCurrent, labelBlue},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			store := NewMemoryStorage("")
			newTestSecret(t, store)

			if _, _, err := store.PutSecretValue(t.Context(), testName, tokenV2, "two", nil, tt.stages); err != nil {
				t.Fatalf("PutSecretValue: %v", err)
			}

			got, err := store.DescribeSecret(t.Context(), testName)
			if err != nil {
				t.Fatal(err)
			}

			if !maps.EqualFunc(stagesByVersion(got), tt.want, slices.Equal) {
				t.Errorf("stages = %v, want %v", stagesByVersion(got), tt.want)
			}
		})
	}
}

func TestPutSecretValue_OnlyOnePreviousVersion(t *testing.T) {
	t.Parallel()

	store := NewMemoryStorage("")
	newTestSecret(t, store)

	for _, step := range []struct{ token, value string }{{tokenV2, "two"}, {tokenV3, "three"}} {
		if _, _, err := store.PutSecretValue(t.Context(), testName, step.token, step.value, nil, nil); err != nil {
			t.Fatalf("PutSecretValue(%s): %v", step.value, err)
		}
	}

	got, err := store.DescribeSecret(t.Context(), testName)
	if err != nil {
		t.Fatal(err)
	}

	want := map[string][]string{
		tokenV1: {},
		tokenV2: {stagePrevious},
		tokenV3: {stageCurrent},
	}
	if !maps.EqualFunc(stagesByVersion(got), want, slices.Equal) {
		t.Errorf("stages = %v, want %v", stagesByVersion(got), want)
	}
}

func TestPutSecretValue_Idempotency(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		value    string
		wantCode string
	}{
		{name: "same value is a no-op", value: testValue},
		{name: "different value is rejected", value: "other", wantCode: errResourceExists},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			store := NewMemoryStorage("")
			newTestSecret(t, store)

			_, version, err := store.PutSecretValue(t.Context(), testName, tokenV1, tt.value, nil, nil)

			if tt.wantCode == "" {
				if err != nil {
					t.Fatalf("PutSecretValue: %v", err)
				}

				if !slices.Equal(version.VersionStages, []string{stageCurrent}) {
					t.Errorf("stages = %v, want [AWSCURRENT]", version.VersionStages)
				}

				return
			}

			var sErr *SecretError
			if !errors.As(err, &sErr) || sErr.Code != tt.wantCode {
				t.Fatalf("err = %v, want code %s", err, tt.wantCode)
			}
		})
	}
}

func TestGetSecretValue_PlaceholderVersionHasNoValue(t *testing.T) {
	t.Parallel()

	store := NewMemoryStorage("")
	newTestSecret(t, store)

	store.mu.Lock()
	live := store.Secrets[testName]
	live.VersionIDs[tokenV2] = &SecretVersion{VersionID: tokenV2, CreatedDate: time.Now()}

	if err := live.attachStage(tokenV2, stagePending); err != nil {
		store.mu.Unlock()
		t.Fatal(err)
	}

	store.mu.Unlock()

	_, _, err := store.GetSecretValue(t.Context(), testName, "", stagePending)

	var sErr *SecretError
	if !errors.As(err, &sErr) || sErr.Code != errResourceNotFound {
		t.Fatalf("err = %v, want %s", err, errResourceNotFound)
	}
}

func TestDeleteSecret_RecoveryWindow(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	store := NewMemoryStorage("", WithClock(func() time.Time { return now }))
	newTestSecret(t, store)

	deleted, err := store.DeleteSecret(t.Context(), testName, 7, false)
	if err != nil {
		t.Fatal(err)
	}

	if want := now.AddDate(0, 0, 7); !deleted.ScheduledDeletionDate.Equal(want) {
		t.Errorf("scheduled = %v, want %v", deleted.ScheduledDeletionDate, want)
	}

	// A repeated delete keeps the original deletion date.
	now = now.AddDate(0, 0, 1)

	again, err := store.DeleteSecret(t.Context(), testName, 30, false)
	if err != nil {
		t.Fatal(err)
	}

	if !again.ScheduledDeletionDate.Equal(*deleted.ScheduledDeletionDate) {
		t.Errorf("repeated delete moved the date to %v", again.ScheduledDeletionDate)
	}

	// Once the window has elapsed the secret is gone.
	now = deleted.ScheduledDeletionDate.Add(time.Second)

	_, err = store.DescribeSecret(t.Context(), testName)

	var sErr *SecretError
	if !errors.As(err, &sErr) || sErr.Code != errResourceNotFound {
		t.Fatalf("describe after window: err = %v, want %s", err, errResourceNotFound)
	}
}

func TestDeleteSecret_ForceDeleteMissingSucceeds(t *testing.T) {
	t.Parallel()

	store := NewMemoryStorage("")

	got, err := store.DeleteSecret(t.Context(), "never-created", 0, true)
	if err != nil {
		t.Fatalf("force delete of a missing secret: %v", err)
	}

	if got.Name != "never-created" || got.DeletedDate == nil {
		t.Errorf("got %+v, want name never-created with a deletion date", got)
	}

	if _, err := store.DeleteSecret(t.Context(), "never-created", 0, false); err == nil {
		t.Error("scheduled delete of a missing secret succeeded, want ResourceNotFoundException")
	}
}

// labels returns count distinct custom staging labels.
func labels(prefix string, count int) []string {
	out := make([]string, count)
	for i := range out {
		out[i] = fmt.Sprintf("%s-%d", prefix, i)
	}

	return out
}

func TestStageLabelQuota(t *testing.T) {
	t.Parallel()

	store := NewMemoryStorage("")
	newTestSecret(t, store)

	// AWSCURRENT plus 19 custom labels fill the secret's quota.
	if _, _, err := store.PutSecretValue(t.Context(), testName, tokenV2, "two", nil, labels("a", maxStageLabels-1)); err != nil {
		t.Fatal(err)
	}

	// Moving AWSCURRENT would add AWSPREVIOUS, a 21st label.
	_, err := store.UpdateSecretVersionStage(t.Context(), &UpdateSecretVersionStageRequest{
		SecretID: testName, VersionStage: stageCurrent, MoveToVersionID: tokenV2, RemoveFromVersionID: tokenV1,
	})
	assertSecretError(t, err, errLimitExceeded)

	// A refused put leaves nothing behind, even when its first labels fit.
	_, _, err = store.PutSecretValue(t.Context(), testName, tokenV3, "three", nil, []string{"a-0", "one-too-many"})
	assertSecretError(t, err, errLimitExceeded)

	got, err := store.DescribeSecret(t.Context(), testName)
	if err != nil {
		t.Fatal(err)
	}

	if len(got.VersionIDs) != 2 || got.currentVersionID() != tokenV1 || len(got.VersionIDs[tokenV2].VersionStages) != maxStageLabels-1 {
		t.Errorf("stages = %v, want them untouched by the refused calls", stagesByVersion(got))
	}

	// Moving an existing label does not grow the count.
	if _, _, err := store.PutSecretValue(t.Context(), testName, tokenV3, "three", nil, []string{"a-0"}); err != nil {
		t.Fatal(err)
	}
}

// assertSecretError checks that err carries the error code.
func assertSecretError(t *testing.T, err error, code string) {
	t.Helper()

	var sErr *SecretError
	if !errors.As(err, &sErr) || sErr.Code != code {
		t.Fatalf("err = %v, want code %s", err, code)
	}
}

// putValues stores count new versions, a second apart.
func putValues(t *testing.T, store *MemoryStorage, now *time.Time, count int) {
	t.Helper()

	for range count {
		*now = now.Add(time.Second)

		if _, _, err := store.PutSecretValue(t.Context(), testName, "", testValue, nil, nil); err != nil {
			t.Fatal(err)
		}
	}
}

func TestPutSecretValue_PrunesDeprecatedVersions(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)
	store := NewMemoryStorage("", WithClock(func() time.Time { return now }))
	newTestSecret(t, store)

	// The oldest version keeps a label, the second oldest is the first to go.
	if _, err := store.UpdateSecretVersionStage(t.Context(), &UpdateSecretVersionStageRequest{
		SecretID: testName, VersionStage: labelBlue, MoveToVersionID: tokenV1,
	}); err != nil {
		t.Fatal(err)
	}

	now = now.Add(time.Second)

	if _, _, err := store.PutSecretValue(t.Context(), testName, tokenV2, "two", nil, nil); err != nil {
		t.Fatal(err)
	}

	versionCount := func() (int, *Secret) {
		secret, err := store.DescribeSecret(t.Context(), testName)
		if err != nil {
			t.Fatal(err)
		}

		return len(secret.VersionIDs), secret
	}

	// Versions younger than 24 hours are all kept.
	putValues(t, store, &now, maxVersionsPerSecret+3)

	if got, _ := versionCount(); got != maxVersionsPerSecret+5 {
		t.Fatalf("versions = %d, want %d while all are recent", got, maxVersionsPerSecret+5)
	}

	now = now.Add(versionRetention + time.Second)
	putValues(t, store, &now, 1)

	got, secret := versionCount()
	if got != maxVersionsPerSecret {
		t.Errorf("versions = %d, want %d", got, maxVersionsPerSecret)
	}

	if secret.VersionIDs[tokenV1] == nil {
		t.Error("a labelled version was removed")
	}

	if secret.VersionIDs[tokenV2] != nil {
		t.Error("the oldest deprecated version was kept")
	}
}
