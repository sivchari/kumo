package kms

import (
	"context"
	"maps"
	"time"

	"github.com/sivchari/kumo/internal/panics"
)

// Waiting period of ScheduleKeyDeletion, in days.
const (
	minPendingWindowDays int32 = 7
	maxPendingWindowDays int32 = 30
)

// ScheduleKeyDeletion schedules a key for deletion.
func (s *MemoryStorage) ScheduleKeyDeletion(_ context.Context, keyID string, pendingWindowInDays int32) (*Key, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	key, err := s.getKeyByIDLocked(keyID)
	if err != nil {
		return nil, err
	}

	if err := rejectPendingDeletion(key); err != nil {
		return nil, err
	}

	deletionDate := time.Now().AddDate(0, 0, int(pendingWindowInDays))
	key.KeyState = KeyStatePendingDeletion
	key.Enabled = false
	key.DeletionDate = &deletionDate
	key.PendingDeletionWindow = pendingWindowInDays

	s.armDeletionLocked(key.KeyID, deletionDate)
	s.saveLocked()

	return key.snapshot(), nil
}

// CancelKeyDeletion takes a key off the deletion schedule. It comes back
// disabled, or pending import if its material is gone.
func (s *MemoryStorage) CancelKeyDeletion(_ context.Context, keyID string) (*Key, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	key, err := s.getKeyByIDLocked(keyID)
	if err != nil {
		return nil, err
	}

	if key.KeyState != KeyStatePendingDeletion {
		return nil, &ServiceError{Code: errInvalidKeyState, Message: key.Arn + " is not pending deletion."}
	}

	s.stopDeletionLocked(key.KeyID)

	key.KeyState = KeyStateDisabled
	key.DeletionDate = nil
	key.PendingDeletionWindow = 0

	if key.Origin == originExternal {
		withoutCurrent := key.usesMaterials() && key.currentMaterial() == nil
		withoutKeyPair := !key.usesMaterials() && len(key.AsymmetricKey) == 0

		if withoutCurrent || withoutKeyPair {
			key.KeyState = KeyStatePendingImport
		}

		key.syncMaterialState()
	}

	s.saveLocked()

	return key.snapshot(), nil
}

// armDeletionLocked schedules the removal of a key at its deletion date.
func (s *MemoryStorage) armDeletionLocked(keyID string, at time.Time) {
	s.stopDeletionLocked(keyID)

	s.deletions[keyID] = time.AfterFunc(max(time.Until(at), 0), func() {
		defer panics.Recover("kms: deleting a key panicked", "keyId", keyID)

		s.deleteScheduledKey(keyID, at)
	})
}

// deleteScheduledKey removes a key if it is still scheduled for deletion at at.
func (s *MemoryStorage) deleteScheduledKey(keyID string, at time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()

	key, ok := s.Keys[keyID]
	if !ok || key.KeyState != KeyStatePendingDeletion || key.DeletionDate == nil || !key.DeletionDate.Equal(at) {
		return
	}

	s.deleteKeyLocked(keyID)
	s.saveLocked()
}

// deleteKeyLocked removes a key with its material, import tokens, aliases and
// timers.
func (s *MemoryStorage) deleteKeyLocked(keyID string) {
	s.stopDeletionLocked(keyID)
	s.stopRotationLocked(keyID)

	for id := range s.expiry {
		if id.keyID == keyID {
			s.stopExpiryLocked(id.keyID, id.materialID)
		}
	}

	maps.DeleteFunc(s.ImportTokens, func(_ string, token *ImportToken) bool { return token.KeyID == keyID })
	maps.DeleteFunc(s.Aliases, func(_ string, alias *Alias) bool { return alias.TargetKeyID == keyID })
	delete(s.Keys, keyID)
}

// stopDeletionLocked cancels the scheduled removal of a key.
func (s *MemoryStorage) stopDeletionLocked(keyID string) {
	if timer, ok := s.deletions[keyID]; ok {
		timer.Stop()
		delete(s.deletions, keyID)
	}
}

// armLoadedDeletions schedules the removal of keys restored from disk, and
// removes those whose date passed while kumo was stopped.
func (s *MemoryStorage) armLoadedDeletions() {
	s.mu.Lock()
	defer s.mu.Unlock()

	for keyID, key := range s.Keys {
		switch {
		case key.KeyState != KeyStatePendingDeletion || key.DeletionDate == nil:
		case time.Now().Before(*key.DeletionDate):
			s.armDeletionLocked(keyID, *key.DeletionDate)
		default:
			s.deleteKeyLocked(keyID)
		}
	}
}
