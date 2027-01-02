package secretsmanager

import (
	"errors"
	"fmt"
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

	testName = "unit"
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
		SecretString:       "one",
		ClientRequestToken: tokenV1,
	})
	if err != nil {
		t.Fatalf("CreateSecret: %v", err)
	}

	return secret
}

// A unit test, as the clock has to be told to move between the changes.
func TestMemoryStorage_ChangesMoveLastChangedDate(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	store := NewMemoryStorage(WithClock(func() time.Time { return now }))
	newTestSecret(t, store)

	// The changes build on one another, in order.
	changes := []struct {
		name   string
		change func() error
	}{
		{"UpdateSecretVersionStage", func() error {
			_, err := store.UpdateSecretVersionStage(t.Context(),
				&UpdateSecretVersionStageRequest{SecretID: testName, VersionStage: "mine", MoveToVersionID: tokenV1})

			return err
		}},
		{"RestoreSecret", func() error {
			if _, err := store.DeleteSecret(t.Context(), testName, 7, false); err != nil {
				return err
			}

			now = now.Add(time.Hour)
			_, err := store.RestoreSecret(t.Context(), testName)

			return err
		}},
		{"RotateSecret", func() error {
			_, err := store.RotateSecret(t.Context(), &RotateSecretRequest{SecretID: testName, RotationLambdaARN: lambdaARN})

			return err
		}},
	}

	for _, c := range changes {
		now = now.Add(time.Hour)

		if err := c.change(); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}

		secret, err := store.DescribeSecret(t.Context(), testName)
		if err != nil {
			t.Fatal(err)
		}

		if !secret.LastChangedDate.Equal(now) {
			t.Errorf("%s: LastChangedDate = %v, want %v", c.name, secret.LastChangedDate, now)
		}
	}
}

func TestDeleteSecret_RecoveryWindow(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	store := NewMemoryStorage(WithClock(func() time.Time { return now }))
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

	// A restored secret outlives the window it was restored from.
	if _, err := store.RestoreSecret(t.Context(), testName); err != nil {
		t.Fatal(err)
	}

	now = now.AddDate(0, 0, 7)

	if _, err := store.PutResourcePolicy(t.Context(), testName, `{"Version":"2012-10-17","Statement":[]}`); err != nil {
		t.Fatalf("restored secret after the old window: %v", err)
	}

	// Once the window of a new delete has elapsed, the secret is gone and its
	// name is free again.
	if _, err := store.DeleteSecret(t.Context(), testName, 7, false); err != nil {
		t.Fatal(err)
	}

	now = now.AddDate(0, 0, 7)

	_, err = store.DescribeSecret(t.Context(), testName)

	var sErr *SecretError
	if !errors.As(err, &sErr) || sErr.Code != errResourceNotFound {
		t.Fatalf("describe after window: err = %v, want %s", err, errResourceNotFound)
	}

	listed, _, err := store.SearchSecrets(t.Context(), &SecretQuery{IncludePlannedDeletion: true})
	if err != nil || len(listed) != 0 {
		t.Errorf("list after window = %d secrets, %v, want none", len(listed), err)
	}

	newTestSecret(t, store)

	if _, policy, err := store.GetResourcePolicy(t.Context(), testName); err != nil || policy != "" {
		t.Errorf("new secret of the same name has policy %q, %v, want none", policy, err)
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

// putValues stores count new versions, a second apart.
func putValues(t *testing.T, store *MemoryStorage, now *time.Time, count int) {
	t.Helper()

	for range count {
		*now = now.Add(time.Second)

		if _, _, err := store.PutSecretValue(t.Context(), testName, "", "more", nil, nil); err != nil {
			t.Fatal(err)
		}
	}
}

func TestPutSecretValue_PrunesDeprecatedVersions(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)
	store := NewMemoryStorage(WithClock(func() time.Time { return now }))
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

	// AWS keeps about 100 versions.
	got, secret := versionCount()
	if got != 100 {
		t.Errorf("versions = %d, want 100", got)
	}

	if secret.VersionIDs[tokenV1] == nil {
		t.Error("a labelled version was removed")
	}

	if secret.VersionIDs[tokenV2] != nil {
		t.Error("the oldest deprecated version was kept")
	}
}
