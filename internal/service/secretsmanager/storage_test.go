package secretsmanager

import (
	"slices"
	"testing"

	"github.com/sivchari/kumo/internal/storage"
)

func TestMemoryStorage_KeepsSecretsAcrossRestart(t *testing.T) {
	// Not parallel: FlushSnapshots writes the pending snapshots of every storage.
	dir := t.TempDir()
	before := NewMemoryStorage("", WithDataDir(dir))
	newTestSecret(t, before)

	const policy = `{"Version":"2012-10-17","Statement":[]}`

	if _, err := before.PutResourcePolicy(t.Context(), testName, policy); err != nil {
		t.Fatal(err)
	}

	// What the background flush wrote is all that is left after a crash.
	storage.FlushSnapshots()

	after := NewMemoryStorage("", WithDataDir(dir))

	_, version, err := after.GetSecretValue(t.Context(), testName, "", "")
	if err != nil {
		t.Fatal(err)
	}

	_, got, err := after.GetResourcePolicy(t.Context(), testName)
	if err != nil {
		t.Fatal(err)
	}

	if version.SecretString != "one" || got != policy {
		t.Errorf("after restart: value %q, policy %q", version.SecretString, got)
	}

	// Closing the service saves what has not been flushed yet.
	if _, _, err := after.PutSecretValue(t.Context(), testName, tokenV2, "two", nil, nil); err != nil {
		t.Fatal(err)
	}

	if err := New(after, "").Close(); err != nil {
		t.Fatal(err)
	}

	_, version, err = NewMemoryStorage("", WithDataDir(dir)).GetSecretValue(t.Context(), testName, "", "")
	if err != nil || version.SecretString != "two" {
		t.Errorf("after close: %+v, %v, want value two", version, err)
	}
}

// Handlers read what the storage returns after it released its lock, so later
// writes must not reach it.
func TestMemoryStorage_ReturnsCopies(t *testing.T) {
	t.Parallel()

	store := NewMemoryStorage("")
	newTestSecret(t, store)

	described, err := store.DescribeSecret(t.Context(), testName)
	if err != nil {
		t.Fatal(err)
	}

	listed, _, err := store.SearchSecrets(t.Context(), &SecretQuery{})
	if err != nil {
		t.Fatal(err)
	}

	if _, _, err := store.PutSecretValue(t.Context(), testName, tokenV2, "two", nil, nil); err != nil {
		t.Fatal(err)
	}

	for name, secret := range map[string]*Secret{"described": described, "listed": listed[0]} {
		got := stagesByVersion(secret)
		if len(got) != 1 || !slices.Equal(got[tokenV1], []string{stageCurrent}) {
			t.Errorf("%s secret changed under its reader: %v", name, got)
		}
	}
}
