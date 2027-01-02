package kms

import (
	"bytes"
	"testing"
	"testing/synctest"
	"time"
)

// requireAutomaticRotations fails the test unless the key has been rotated
// automatically want times.
func requireAutomaticRotations(t *testing.T, s *MemoryStorage, keyID string, want int) {
	t.Helper()

	entries, _, err := s.ListKeyRotations(t.Context(), keyID, false, 0, "")
	if err != nil {
		t.Fatal(err)
	}

	got := 0

	for i := range entries {
		if entries[i].RotationType == rotationTypeAutomatic {
			got++
		}
	}

	if got != want {
		t.Fatalf("automatic rotations = %d, want %d", got, want)
	}
}

// newSymmetricKey returns a new symmetric encryption key of s.
func newSymmetricKey(t *testing.T, s *MemoryStorage) *Key {
	t.Helper()

	key, err := s.CreateKey(t.Context(), &CreateKeyRequest{})
	if err != nil {
		t.Fatal(err)
	}

	return key
}

// nextRotation returns the date the key is to be rotated next.
func nextRotation(t *testing.T, s *MemoryStorage, keyID string) time.Time {
	t.Helper()

	status, err := s.GetKeyRotationStatus(t.Context(), keyID)
	if err != nil {
		t.Fatal(err)
	}

	if status.NextRotationDate == nil {
		t.Fatal("no next rotation date")
	}

	return *status.NextRotationDate
}

func TestAutomaticRotation_RotatesOnEachDate(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := NewMemoryStorage()
		defer func() { _ = s.Close() }()

		key := newSymmetricKey(t, s)

		sealed, err := s.Encrypt(t.Context(), key.KeyID, []byte("before rotation"), nil)
		if err != nil {
			t.Fatal(err)
		}

		if err := s.EnableKeyRotation(t.Context(), key.KeyID, ptr(int32(90))); err != nil {
			t.Fatal(err)
		}

		first := nextRotation(t, s, key.KeyID)

		for rotations := 1; rotations <= 2; rotations++ {
			time.Sleep(time.Until(nextRotation(t, s, key.KeyID)))
			synctest.Wait()
			requireAutomaticRotations(t, s, key.KeyID, rotations)
		}

		if got, want := nextRotation(t, s, key.KeyID), first.AddDate(0, 0, 180); !got.Equal(want) {
			t.Errorf("next rotation = %v, want %v", got, want)
		}

		opened, _, err := s.Decrypt(t.Context(), sealed, nil, "")
		if err != nil || !bytes.Equal(opened, []byte("before rotation")) {
			t.Errorf("Decrypt after rotation = %q, %v", opened, err)
		}
	})
}

// A disabled key is not rotated; it catches up when it is enabled, and keeps
// its schedule.
func TestAutomaticRotation_WaitsForDisabledKey(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := NewMemoryStorage()
		defer func() { _ = s.Close() }()

		key := newSymmetricKey(t, s)

		if err := s.EnableKeyRotation(t.Context(), key.KeyID, ptr(int32(90))); err != nil {
			t.Fatal(err)
		}

		first := nextRotation(t, s, key.KeyID)

		if err := s.DisableKey(t.Context(), key.KeyID); err != nil {
			t.Fatal(err)
		}

		time.Sleep(time.Until(first) + 24*time.Hour)
		synctest.Wait()
		requireAutomaticRotations(t, s, key.KeyID, 0)

		if err := s.EnableKey(t.Context(), key.KeyID); err != nil {
			t.Fatal(err)
		}

		requireAutomaticRotations(t, s, key.KeyID, 1)

		if got, want := nextRotation(t, s, key.KeyID), first.AddDate(0, 0, 90); !got.Equal(want) {
			t.Errorf("next rotation = %v, want %v", got, want)
		}
	})
}

// A rotation date that passed while kumo was stopped is made up on the next
// start.
func TestAutomaticRotation_AfterRestart(t *testing.T) {
	dir := t.TempDir()
	s := NewMemoryStorage(WithDataDir(dir))
	key := newSymmetricKey(t, s)

	if err := s.EnableKeyRotation(t.Context(), key.KeyID, nil); err != nil {
		t.Fatal(err)
	}

	passed := time.Now().Add(-time.Hour)
	s.Keys[key.KeyID].NextRotationDate = &passed

	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	restarted := NewMemoryStorage(WithDataDir(dir))
	defer func() { _ = restarted.Close() }()

	requireAutomaticRotations(t, restarted, key.KeyID, 1)
}
