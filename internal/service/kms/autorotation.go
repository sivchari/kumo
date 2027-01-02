package kms

import "time"

// rotateIfDueLocked rotates the material of key if automatic rotation is on and
// its date has come, and schedules the next date. A key that is not enabled is
// left alone: enabling it calls this again, which rotates it at once when it
// missed its date. The caller must hold s.mu.
func (s *MemoryStorage) rotateIfDueLocked(key *Key) {
	s.stopRotationLocked(key.KeyID)

	if !key.RotationEnabled || key.NextRotationDate == nil || key.KeyState != KeyStateEnabled {
		return
	}

	now := time.Now()

	if now.Before(*key.NextRotationDate) {
		keyID := key.KeyID
		s.rotations[keyID] = time.AfterFunc(key.NextRotationDate.Sub(now), func() { s.rotateDueKey(keyID) })

		return
	}

	material, _, err := generateKeyMaterial(key.KeySpec)
	if err != nil {
		return
	}

	next := newCurrentMaterial(key.KeyID, material)
	key.Materials = append(key.Materials, next)
	key.makeCurrent(next, rotationTypeAutomatic, now)

	// The schedule keeps to the days it was set on, however late this rotation
	// is.
	period := int(max(key.RotationPeriodInDays, minRotationPeriodInDays))
	date := *key.NextRotationDate

	for !date.After(now) {
		date = date.AddDate(0, 0, period)
	}

	key.NextRotationDate = &date

	s.rotateIfDueLocked(key)
	s.saveLocked()
}

// rotateDueKey is rotateIfDueLocked for the timer of a key.
func (s *MemoryStorage) rotateDueKey(keyID string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if key, ok := s.Keys[keyID]; ok {
		s.rotateIfDueLocked(key)
	}
}

// stopRotationLocked cancels the scheduled rotation of a key.
func (s *MemoryStorage) stopRotationLocked(keyID string) {
	if timer, ok := s.rotations[keyID]; ok {
		timer.Stop()
		delete(s.rotations, keyID)
	}
}

// armLoadedRotations schedules the rotation of keys restored from disk, and
// rotates those whose date passed while kumo was stopped.
func (s *MemoryStorage) armLoadedRotations() {
	s.mu.Lock()
	defer s.mu.Unlock()

	for _, key := range s.Keys {
		s.rotateIfDueLocked(key)
	}
}

// makeCurrent makes next the material that encrypts new data, as a rotation of
// rotationType made at the given time.
func (k *Key) makeCurrent(next *KeyMaterialRecord, rotationType string, at time.Time) {
	if current := k.currentMaterial(); current != nil {
		current.State = keyMaterialStateNonCurrent
	}

	next.State = keyMaterialStateCurrent
	next.RotationDate = &at
	next.RotationType = rotationType

	k.syncMaterialState()
}
