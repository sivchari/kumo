package cloudfront

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/sivchari/kumo/internal/storage"
)

func TestMemoryStorage_KeepsSigningStateAcrossRestart(t *testing.T) {
	t.Parallel()

	dataDir := t.TempDir()
	first := NewMemoryStorage(WithDataDir(dataDir))

	key, err := first.CreatePublicKey(t.Context(), &PublicKeyConfig{CallerReference: "c", Name: "k", EncodedKey: "pem", Comment: "m"})
	if err != nil {
		t.Fatalf("CreatePublicKey: %v", err)
	}

	group, err := first.CreateKeyGroup(t.Context(), &KeyGroupConfig{Name: "g", Items: []string{key.ID}})
	if err != nil {
		t.Fatalf("CreateKeyGroup: %v", err)
	}

	if err := first.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	second := NewMemoryStorage(WithDataDir(dataDir))

	gotKey, err := second.GetPublicKey(t.Context(), key.ID)
	if err != nil {
		t.Fatalf("GetPublicKey: %v", err)
	}

	assertSameJSON(t, gotKey, key)

	gotGroup, err := second.GetKeyGroup(t.Context(), group.ID)
	if err != nil {
		t.Fatalf("GetKeyGroup: %v", err)
	}

	assertSameJSON(t, gotGroup, group)

	var inUse *Error
	if err := second.DeletePublicKey(t.Context(), key.ID); !errors.As(err, &inUse) || inUse.Code != errPublicKeyInUse {
		t.Errorf("DeletePublicKey = %v, want %s", err, errPublicKeyInUse)
	}
}

// Every change has to reach the disk without a Close, which a killed process
// does not run.
func TestMemoryStorage_SavesEverySigningChange(t *testing.T) {
	t.Parallel()

	dataDir := t.TempDir()
	s := NewMemoryStorage(WithDataDir(dataDir))
	closeAtEnd(t, s)

	saved := func() *MemoryStorage {
		storage.FlushSnapshots()

		return NewMemoryStorage(WithDataDir(dataDir))
	}

	key, err := s.CreatePublicKey(t.Context(), &PublicKeyConfig{CallerReference: "c", Name: "k"})
	if err != nil {
		t.Fatalf("CreatePublicKey: %v", err)
	}

	if got := saved().ListPublicKeys(t.Context()); len(got) != 1 {
		t.Fatalf("public keys after create = %d, want 1", len(got))
	}

	group, err := s.CreateKeyGroup(t.Context(), &KeyGroupConfig{Name: "g", Items: []string{key.ID}})
	if err != nil {
		t.Fatalf("CreateKeyGroup: %v", err)
	}

	if got := saved().ListKeyGroups(t.Context()); len(got) != 1 {
		t.Fatalf("key groups after create = %d, want 1", len(got))
	}

	if err := s.DeleteKeyGroup(t.Context(), group.ID); err != nil {
		t.Fatalf("DeleteKeyGroup: %v", err)
	}

	if got := saved().ListKeyGroups(t.Context()); len(got) != 0 {
		t.Fatalf("key groups after delete = %d, want 0", len(got))
	}

	if err := s.DeletePublicKey(t.Context(), key.ID); err != nil {
		t.Fatalf("DeletePublicKey: %v", err)
	}

	if got := saved().ListPublicKeys(t.Context()); len(got) != 0 {
		t.Fatalf("public keys after delete = %d, want 0", len(got))
	}
}

func TestMemoryStorage_LoadsSnapshotWithoutSigningState(t *testing.T) {
	t.Parallel()

	for name, snapshot := range map[string]string{
		"written by an older version": `{"distributions":{},"invalidations":{}}`,
		"null fields":                 `{"distributions":{},"invalidations":{},"publicKeys":null,"keyGroups":null}`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			dataDir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dataDir, "cloudfront.json"), []byte(snapshot), 0o600); err != nil {
				t.Fatalf("write snapshot: %v", err)
			}

			s := NewMemoryStorage(WithDataDir(dataDir))
			closeAtEnd(t, s)

			key, err := s.CreatePublicKey(t.Context(), &PublicKeyConfig{CallerReference: "c", Name: "k"})
			if err != nil {
				t.Fatalf("CreatePublicKey: %v", err)
			}

			if _, err := s.CreateKeyGroup(t.Context(), &KeyGroupConfig{Name: "g", Items: []string{key.ID}}); err != nil {
				t.Fatalf("CreateKeyGroup: %v", err)
			}
		})
	}
}

// closeAtEnd closes s when the test ends, so that no scheduled save outlives
// its directory.
func closeAtEnd(t *testing.T, s *MemoryStorage) {
	t.Helper()

	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Errorf("close: %v", err)
		}
	})
}

func assertSameJSON(t *testing.T, got, want any) {
	t.Helper()

	gotJSON, err := json.Marshal(got)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}

	wantJSON, err := json.Marshal(want)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}

	if !bytes.Equal(gotJSON, wantJSON) {
		t.Errorf("got %s, want %s", gotJSON, wantJSON)
	}
}
