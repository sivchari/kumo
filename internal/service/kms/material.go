package kms

import (
	"context"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
	"time"
)

// Rotation limits and list defaults from the RotateKeyOnDemand and
// ListKeyRotations API references.
const (
	// maxOnDemandRotations is how often a key may be rotated on demand.
	maxOnDemandRotations = 25
	// defaultRotationsPageSize is the ListKeyRotations Limit when none is given.
	defaultRotationsPageSize = 100
	// rotationsMarkerPrefix tags the opaque ListKeyRotations marker.
	rotationsMarkerPrefix = "rotations/1/"
)

// IncludeKeyMaterial values of the ListKeyRotations API reference.
const (
	includeAllKeyMaterial = "ALL_KEY_MATERIAL"
	includeRotationsOnly  = "ROTATIONS_ONLY"
)

// RotationEntry is one key material of a key as ListKeyRotations reports it.
type RotationEntry struct {
	KeyID           string
	KeyMaterialID   string
	State           string
	ImportState     string
	ExpirationModel string
	ValidTo         *time.Time
	Description     string
	RotationDate    *time.Time
	RotationType    string
}

// usesMaterials reports whether the key keeps its AES keys in Materials, which
// is the case for every symmetric encryption key.
func (k *Key) usesMaterials() bool {
	return k.KeySpec == KeySpecSymmetricDefault
}

// firstMaterial returns the material the key was created or first imported
// with, which every ciphertext predating rotation was sealed under.
func (k *Key) firstMaterial() *KeyMaterialRecord {
	if len(k.Materials) == 0 {
		return nil
	}

	return k.Materials[0]
}

// currentMaterial returns the material that encrypts new data.
func (k *Key) currentMaterial() *KeyMaterialRecord {
	return k.materialInState(keyMaterialStateCurrent)
}

// pendingMaterial returns the material imported for the next rotation.
func (k *Key) pendingMaterial() *KeyMaterialRecord {
	return k.materialInState(keyMaterialStatePendingRotation)
}

func (k *Key) materialInState(state string) *KeyMaterialRecord {
	for _, m := range k.Materials {
		if m.State == state {
			return m
		}
	}

	return nil
}

// materialByID returns the material with the given ID, or nil.
func (k *Key) materialByID(id string) *KeyMaterialRecord {
	for _, m := range k.Materials {
		if m.ID == id {
			return m
		}
	}

	return nil
}

// currentMaterialID returns the ID of the current material, or empty when the
// key has none yet.
func (k *Key) currentMaterialID() string {
	if m := k.currentMaterial(); m != nil {
		return m.ID
	}

	return ""
}

// snapshotMaterials replaces the materials of a shallow key copy with copies,
// since imported material can expire while a caller reads the snapshot.
func (k *Key) snapshotMaterials() {
	if k.Materials == nil {
		return
	}

	materials := make([]*KeyMaterialRecord, len(k.Materials))
	for i, m := range k.Materials {
		materials[i] = m.clone()
	}

	k.Materials = materials
}

// syncMaterialState brings what an EXTERNAL symmetric key reports in line with
// its materials: the key is unusable while any permanently associated material
// is not imported, and ValidTo and ExpirationModel describe the imported ones.
// A material pending rotation is not permanently associated, so it affects
// neither.
func (k *Key) syncMaterialState() {
	if !k.usesMaterials() || k.Origin != originExternal {
		return
	}

	var (
		earliest  *time.Time
		imported  bool
		missing   bool
		permanent bool
	)

	for _, m := range k.Materials {
		if m.State == keyMaterialStatePendingRotation {
			continue
		}

		permanent = true

		if !m.imported() {
			missing = true

			continue
		}

		imported = true

		if m.ValidTo != nil && (earliest == nil || m.ValidTo.Before(*earliest)) {
			earliest = m.ValidTo
		}
	}

	k.ValidTo, k.ExpirationModel = nil, ""

	switch {
	case earliest != nil:
		validTo := *earliest
		k.ValidTo, k.ExpirationModel = &validTo, expirationModelExpires
	case imported:
		k.ExpirationModel = expirationModelDoesNotExpire
	}

	if k.KeyState == KeyStatePendingDeletion {
		return
	}

	switch {
	case missing:
		k.KeyState, k.Enabled = KeyStatePendingImport, false
	case permanent && k.KeyState == KeyStatePendingImport:
		k.KeyState, k.Enabled = KeyStateEnabled, true
	}
}

// discard drops the material of m and the expiry of that import. The record
// stays, since only the same material may be imported into it again.
func (m *KeyMaterialRecord) discard() {
	m.Material = nil
	m.ExpirationModel = ""
	m.ValidTo = nil
}

// migrateMaterials moves the AES key that a symmetric encryption key saved
// before Materials existed kept on the key itself into a record.
func (k *Key) migrateMaterials() {
	if !k.usesMaterials() || len(k.Materials) > 0 {
		return
	}

	if len(k.KeyMaterial) == 0 && k.ImportedKeyMaterialID == "" {
		return
	}

	id := k.ImportedKeyMaterialID
	if id == "" {
		id = keyMaterialID(k.KeyID, k.KeyMaterial, nil)
	}

	record := &KeyMaterialRecord{
		ID:          id,
		Material:    k.KeyMaterial,
		State:       keyMaterialStateCurrent,
		Description: k.KeyMaterialDescription,
	}

	if len(k.KeyMaterial) > 0 && k.Origin == originExternal {
		record.ExpirationModel = k.ExpirationModel
		record.ValidTo = k.ValidTo
	}

	k.Materials = []*KeyMaterialRecord{record}
	k.KeyMaterial, k.ImportedKeyMaterialID, k.KeyMaterialDescription = nil, "", ""
	k.syncMaterialState()
}

// adoptGeneratedMaterial moves the AES key a new symmetric encryption key was
// created with into its first material record. An EXTERNAL key has none until
// key material is imported.
func (k *Key) adoptGeneratedMaterial() {
	if !k.usesMaterials() || len(k.KeyMaterial) == 0 {
		return
	}

	k.Materials = []*KeyMaterialRecord{newCurrentMaterial(k.KeyID, k.KeyMaterial)}
	k.KeyMaterial = nil
}

// newCurrentMaterial returns the record of the first material of a key.
func newCurrentMaterial(keyID string, material []byte) *KeyMaterialRecord {
	return &KeyMaterialRecord{ID: keyMaterialID(keyID, material, nil), Material: material, State: keyMaterialStateCurrent}
}

// importSymmetricLocked applies an ImportKeyMaterial request for a symmetric
// encryption key. The first import becomes the current material. Afterwards
// NEW_KEY_MATERIAL stages material pending rotation and EXISTING_KEY_MATERIAL
// restores or refreshes material the key already knows.
func (s *MemoryStorage) importSymmetricLocked(key *Key, req *ImportKeyMaterialRequest, materialID string, material []byte, validTo time.Time) error {
	hasHistory := len(key.Materials) > 0

	importType := req.ImportType
	if importType == "" {
		importType = importTypeExistingMaterial
		if !hasHistory {
			importType = importTypeNewKeyMaterial
		}
	}

	var target *KeyMaterialRecord

	switch importType {
	case importTypeNewKeyMaterial:
		if req.KeyMaterialID != "" {
			return &ServiceError{Code: errValidation, Message: "KeyMaterialId cannot be specified with ImportType " + importTypeNewKeyMaterial + "."}
		}

		record, err := s.stageNewMaterial(key, materialID)
		if err != nil {
			return err
		}

		target = record
	default:
		record, err := knownMaterial(key, req, materialID, hasHistory)
		if err != nil {
			return err
		}

		target = record
	}

	target.Material = material
	target.ExpirationModel = req.ExpirationModel
	target.ValidTo = nil

	if !validTo.IsZero() {
		target.ValidTo = &validTo
	}

	if req.KeyMaterialDescription != nil {
		target.Description = *req.KeyMaterialDescription
	}

	s.armExpiryLocked(key.KeyID, target.ID, target.ValidTo)
	key.syncMaterialState()

	return nil
}

// stageNewMaterial adds the record for material that is new to the key: the
// first material, or one that waits for RotateKeyOnDemand.
func (*MemoryStorage) stageNewMaterial(key *Key, materialID string) (*KeyMaterialRecord, error) {
	if key.materialByID(materialID) != nil {
		return nil, &ServiceError{Code: errIncorrectKeyMaterial, Message: "Expected new key material, but the key material is already associated with the KMS key."}
	}

	state := keyMaterialStateCurrent

	if len(key.Materials) > 0 {
		if key.pendingMaterial() != nil {
			return nil, &ServiceError{Code: errInvalidKeyState, Message: key.Arn + " already has key material in " + keyMaterialStatePendingRotation + " state. Delete it or rotate the key before importing other new key material."}
		}

		state = keyMaterialStatePendingRotation
	}

	record := &KeyMaterialRecord{ID: materialID, State: state}
	key.Materials = append(key.Materials, record)

	return record, nil
}

// knownMaterial returns the record of the material an EXISTING_KEY_MATERIAL
// import names, checking the KeyMaterialId of req against it.
func knownMaterial(key *Key, req *ImportKeyMaterialRequest, materialID string, hasHistory bool) (*KeyMaterialRecord, error) {
	if !hasHistory {
		return nil, &ServiceError{Code: errIncorrectKeyMaterial, Message: "No key material has been imported into the KMS key, so there is none to reimport."}
	}

	record := key.materialByID(materialID)
	if record == nil {
		return nil, &ServiceError{Code: errIncorrectKeyMaterial, Message: "The key material is not the same key material that was previously imported into the KMS key."}
	}

	if req.KeyMaterialID != "" && req.KeyMaterialID != materialID {
		return nil, &ServiceError{Code: errIncorrectKeyMaterial, Message: "The KeyMaterialId does not match the key material being imported."}
	}

	return record, nil
}

// deleteSymmetricMaterialLocked deletes the material of a symmetric encryption
// key named by keyMaterialID, or the current material when it is empty, and
// returns its ID. A material pending rotation is removed outright because it is
// not permanently associated with the key; any other material stays as a record
// to be imported again, which leaves the key in PendingImport.
func (s *MemoryStorage) deleteSymmetricMaterialLocked(key *Key, keyMaterialID string) (string, error) {
	target := key.currentMaterial()

	if keyMaterialID != "" {
		target = key.materialByID(keyMaterialID)
		if target == nil {
			return "", &ServiceError{Code: errNotFound, Message: "Key material " + keyMaterialID + " is not found."}
		}
	}

	if target == nil {
		return "", nil
	}

	s.stopExpiryLocked(key.KeyID, target.ID)

	if target.State == keyMaterialStatePendingRotation {
		key.Materials = slices.DeleteFunc(key.Materials, func(m *KeyMaterialRecord) bool { return m == target })
	} else {
		target.discard()
	}

	key.syncMaterialState()

	return target.ID, nil
}

// RotateKeyOnDemand makes the next key material of a symmetric encryption key
// current and returns the key. A key with KMS-generated material gets a freshly
// generated one; an EXTERNAL key needs imported material pending rotation. The
// rotation completes immediately.
func (s *MemoryStorage) RotateKeyOnDemand(_ context.Context, keyID string) (*Key, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	key, err := s.getKeyByIDLocked(keyID)
	if err != nil {
		return nil, err
	}

	if err := requireRotationSupport(key, "on-demand key rotation"); err != nil {
		return nil, err
	}

	if err := requireEnabled(key); err != nil {
		return nil, err
	}

	if onDemandRotations(key) >= maxOnDemandRotations {
		return nil, &ServiceError{Code: errLimitExceeded, Message: fmt.Sprintf("%s has reached the quota of %d on-demand key rotations.", key.Arn, maxOnDemandRotations)}
	}

	next := key.pendingMaterial()

	if key.Origin == originExternal {
		if next == nil {
			return nil, &ServiceError{Code: errInvalidKeyState, Message: key.Arn + " has no key material in " + keyMaterialStatePendingRotation + " state. Import new key material with ImportType " + importTypeNewKeyMaterial + " before rotating the key."}
		}
	} else {
		material, _, err := generateKeyMaterial(key.KeySpec)
		if err != nil {
			return nil, err
		}

		next = newCurrentMaterial(key.KeyID, material)
		key.Materials = append(key.Materials, next)
	}

	if current := key.currentMaterial(); current != nil {
		current.State = keyMaterialStateNonCurrent
	}

	rotatedAt := time.Now()
	next.State = keyMaterialStateCurrent
	next.RotationDate = &rotatedAt
	next.RotationType = rotationTypeOnDemand

	key.syncMaterialState()
	s.saveLocked()

	return key.snapshot(), nil
}

// requireRotationSupport rejects keys that have no rotatable key materials:
// only symmetric encryption keys have them.
func requireRotationSupport(key *Key, operation string) error {
	if !key.usesMaterials() {
		return &ServiceError{Code: errUnsupported, Message: key.Arn + " does not support " + operation + "; only symmetric encryption KMS keys do."}
	}

	return nil
}

// onDemandRotations counts the completed on-demand rotations of key.
func onDemandRotations(key *Key) int {
	n := 0

	for _, m := range key.Materials {
		if m.RotationType == rotationTypeOnDemand {
			n++
		}
	}

	return n
}

// ListKeyRotations returns the key materials of a symmetric encryption key in
// the order they were added. Unless includeAll is set it lists only the
// materials that rotation made current. A marker resumes after the material ID
// it names.
func (s *MemoryStorage) ListKeyRotations(_ context.Context, keyID string, includeAll bool, limit int, marker string) ([]RotationEntry, string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	key, err := s.getKeyByIDLocked(keyID)
	if err != nil {
		return nil, "", err
	}

	if err := rejectPendingDeletion(key); err != nil {
		return nil, "", err
	}

	if err := requireRotationSupport(key, "key rotation"); err != nil {
		return nil, "", err
	}

	entries := make([]RotationEntry, 0, len(key.Materials))

	for _, m := range key.Materials {
		if includeAll || m.RotationDate != nil {
			entries = append(entries, newRotationEntry(key, m))
		}
	}

	start := 0

	if marker != "" {
		after, ok := decodeRotationsMarker(marker)
		if !ok {
			return nil, "", &ServiceError{Code: errInvalidMarker, Message: "The marker is not valid."}
		}

		at := slices.IndexFunc(entries, func(e RotationEntry) bool { return e.KeyMaterialID == after })
		if at < 0 {
			return nil, "", &ServiceError{Code: errInvalidMarker, Message: "The marker is not valid."}
		}

		start = at + 1
	}

	if limit < 1 {
		limit = defaultRotationsPageSize
	}

	end := min(start+limit, len(entries))
	page := entries[start:end]

	if end == len(entries) {
		return page, "", nil
	}

	return page, encodeRotationsMarker(page[len(page)-1].KeyMaterialID), nil
}

// newRotationEntry describes material m of key as ListKeyRotations reports it.
func newRotationEntry(key *Key, m *KeyMaterialRecord) RotationEntry {
	entry := RotationEntry{
		KeyID:         key.KeyID,
		KeyMaterialID: m.ID,
		State:         m.State,
		RotationDate:  m.RotationDate,
		RotationType:  m.RotationType,
	}

	if key.Origin != originExternal {
		return entry
	}

	entry.Description = m.Description
	entry.ImportState = importStatePendingImport

	if m.imported() {
		entry.ImportState = importStateImported
		entry.ExpirationModel = m.ExpirationModel
		entry.ValidTo = m.ValidTo
	}

	return entry
}

// encodeRotationsMarker returns the opaque marker that resumes a listing after
// the material with the given ID.
func encodeRotationsMarker(materialID string) string {
	return hex.EncodeToString([]byte(rotationsMarkerPrefix + materialID))
}

// decodeRotationsMarker returns the material ID a marker resumes after.
func decodeRotationsMarker(marker string) (string, bool) {
	decoded, err := hex.DecodeString(marker)
	if err != nil {
		return "", false
	}

	id, ok := strings.CutPrefix(string(decoded), rotationsMarkerPrefix)

	return id, ok && id != ""
}
