package kms

import (
	"testing"
	"testing/synctest"
	"time"
)

const day = 24 * time.Hour

// requireKeyGone fails unless keyID names no key any more.
func requireKeyGone(t *testing.T, storage *MemoryStorage, keyID string) {
	t.Helper()

	_, err := storage.GetKey(t.Context(), keyID)
	assertServiceErrorCode(t, err, errNotFound)
}

func TestScheduleKeyDeletion_RemovesKeyAfterWindow(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		ctx := t.Context()

		storage := NewMemoryStorage()
		defer storage.stopTimers()

		deleted := newGrantTestKey(t, storage).KeyID
		canceled := newGrantTestKey(t, storage).KeyID

		if err := storage.CreateAlias(ctx, "alias/doomed", deleted); err != nil {
			t.Fatal(err)
		}

		for _, keyID := range []string{deleted, canceled} {
			if _, err := storage.ScheduleKeyDeletion(ctx, keyID, minPendingWindowDays); err != nil {
				t.Fatal(err)
			}
		}

		if _, err := storage.CancelKeyDeletion(ctx, canceled); err != nil {
			t.Fatal(err)
		}

		time.Sleep(7*day - time.Minute)
		synctest.Wait()
		mustKey(t, storage, deleted)

		time.Sleep(2 * time.Minute)
		synctest.Wait()
		requireKeyGone(t, storage, deleted)
		mustKey(t, storage, canceled)

		// The alias went with its key, so the name is free again.
		if err := storage.CreateAlias(ctx, "alias/doomed", canceled); err != nil {
			t.Errorf("CreateAlias with the name of a deleted key's alias: %v", err)
		}
	})
}

// A restarted kumo keeps to the deletion dates it had, including those that
// passed while it was stopped.
func TestNewMemoryStorage_KeepsDeletionDates(t *testing.T) {
	t.Parallel()

	// Written outside the bubble, so the goroutine that flushes saves does not
	// belong to it.
	dir := t.TempDir()
	storage := NewMemoryStorage(WithDataDir(dir))
	due := newGrantTestKey(t, storage).KeyID
	later := newGrantTestKey(t, storage).KeyID
	dates := make(map[string]time.Time)

	for keyID, days := range map[string]int32{due: minPendingWindowDays, later: maxPendingWindowDays} {
		key, err := storage.ScheduleKeyDeletion(t.Context(), keyID, days)
		if err != nil {
			t.Fatal(err)
		}

		dates[keyID] = *key.DeletionDate
	}

	if err := storage.Close(); err != nil {
		t.Fatal(err)
	}

	synctest.Test(t, func(t *testing.T) {
		time.Sleep(time.Until(dates[due]) + time.Minute)

		restarted := NewMemoryStorage(WithDataDir(dir))
		defer func() {
			if err := restarted.Close(); err != nil {
				t.Error(err)
			}
		}()

		requireKeyGone(t, restarted, due)
		mustKey(t, restarted, later)

		time.Sleep(time.Until(dates[later]) + time.Minute)
		synctest.Wait()
		requireKeyGone(t, restarted, later)
	})
}
