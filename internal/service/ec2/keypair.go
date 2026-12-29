package ec2

import (
	"context"
	"fmt"
	"slices"
	"time"
)

// CreateKeyPair creates a new key pair of the key type, which is RSA when
// empty.
func (m *MemoryStorage) CreateKeyPair(_ context.Context, keyName, keyType string) (*KeyPair, error) {
	key, err := newKey(keyType, keyName)
	if err != nil {
		return nil, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	for _, kp := range m.KeyPairs {
		if kp.KeyName == keyName {
			return nil, &Error{
				Code:    "InvalidKeyPair.Duplicate",
				Message: fmt.Sprintf("The keypair '%s' already exists", keyName),
			}
		}
	}

	kp := &KeyPair{
		KeyName:        keyName,
		KeyFingerprint: key.fingerprint,
		KeyPairID:      newResourceID(keyPairIDPrefix),
		KeyMaterial:    key.material,
		CreateTime:     time.Now(),
		KeyType:        key.keyType,
		PublicKey:      key.publicKey,
	}

	m.KeyPairs[kp.KeyPairID] = kp

	m.saveLocked()

	return kp.clone(), nil
}

// DeleteKeyPair deletes the key pair of the ID, or of the name without one.
// Deleting a key pair that does not exist succeeds.
func (m *MemoryStorage) DeleteKeyPair(_ context.Context, keyName, keyPairID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if keyPairID == "" {
		for id, kp := range m.KeyPairs {
			if kp.KeyName == keyName {
				keyPairID = id

				break
			}
		}
	}

	delete(m.KeyPairs, keyPairID)

	m.saveLocked()

	return nil
}

// DescribeKeyPairs describes key pairs.
func (m *MemoryStorage) DescribeKeyPairs(_ context.Context, keyNames, keyPairIDs []string) ([]*KeyPair, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	if len(keyNames) == 0 && len(keyPairIDs) == 0 {
		return m.listAllKeyPairs(), nil
	}

	keyPairSet, err := m.collectKeyPairs(keyNames, keyPairIDs)
	if err != nil {
		return nil, err
	}

	return m.keyPairSetToSlice(keyPairSet), nil
}

// listAllKeyPairs returns all key pairs without KeyMaterial.
func (m *MemoryStorage) listAllKeyPairs() []*KeyPair {
	keyPairs := make([]*KeyPair, 0, len(m.KeyPairs))

	for _, kp := range m.KeyPairs {
		keyPairs = append(keyPairs, copyKeyPairInfo(kp))
	}

	return keyPairs
}

// collectKeyPairs collects key pairs by names and IDs.
func (m *MemoryStorage) collectKeyPairs(keyNames, keyPairIDs []string) (map[string]*KeyPair, error) {
	keyPairSet := make(map[string]*KeyPair)

	for _, name := range keyNames {
		kp, err := m.findKeyPairByName(name)
		if err != nil {
			return nil, err
		}

		keyPairSet[kp.KeyPairID] = kp
	}

	for _, id := range keyPairIDs {
		kp, exists := m.KeyPairs[id]
		if !exists {
			return nil, &Error{
				Code:    errCodeInvalidKeyPairNotFound,
				Message: fmt.Sprintf("The key pair '%s' does not exist", id),
			}
		}

		keyPairSet[kp.KeyPairID] = kp
	}

	return keyPairSet, nil
}

// findKeyPairByName finds a key pair by name.
func (m *MemoryStorage) findKeyPairByName(name string) (*KeyPair, error) {
	for _, kp := range m.KeyPairs {
		if kp.KeyName == name {
			return kp, nil
		}
	}

	return nil, &Error{
		Code:    errCodeInvalidKeyPairNotFound,
		Message: fmt.Sprintf("The key pair '%s' does not exist", name),
	}
}

// keyPairSetToSlice converts a key pair set to a slice without KeyMaterial.
func (m *MemoryStorage) keyPairSetToSlice(keyPairSet map[string]*KeyPair) []*KeyPair {
	keyPairs := make([]*KeyPair, 0, len(keyPairSet))

	for _, kp := range keyPairSet {
		keyPairs = append(keyPairs, copyKeyPairInfo(kp))
	}

	return keyPairs
}

// copyKeyPairInfo copies key pair info without KeyMaterial.
func copyKeyPairInfo(kp *KeyPair) *KeyPair {
	return &KeyPair{
		KeyName:        kp.KeyName,
		KeyFingerprint: kp.KeyFingerprint,
		KeyPairID:      kp.KeyPairID,
		CreateTime:     kp.CreateTime,
		KeyType:        kp.KeyType,
		PublicKey:      kp.PublicKey,
		Tags:           slices.Clone(kp.Tags),
	}
}
