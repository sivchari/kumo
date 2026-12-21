package kms

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/json"
	"testing"
	"testing/synctest"
	"time"
)

// materialFixture drives the import and rotation flow of one EXTERNAL
// symmetric encryption key and remembers the material it imported.
type materialFixture struct {
	*importFixture
	materials map[string][]byte
}

func newMaterialFixture(t *testing.T, storage *MemoryStorage) *materialFixture {
	t.Helper()

	return &materialFixture{importFixture: newImportFixture(t, storage), materials: make(map[string][]byte)}
}

// importWith imports material with the given ImportType and expiry.
func (f *materialFixture) importWith(material []byte, importType string, validTo *time.Time) (string, error) {
	f.t.Helper()

	token, pub := f.parameters()

	wrapped, err := rsa.EncryptOAEP(sha256.New(), rand.Reader, pub, material, nil)
	if err != nil {
		f.t.Fatal(err)
	}

	req := &ImportKeyMaterialRequest{
		KeyID:                f.keyID,
		ImportToken:          token,
		EncryptedKeyMaterial: wrapped,
		ExpirationModel:      expirationModelDoesNotExpire,
		ImportType:           importType,
	}

	if validTo != nil {
		seconds := float64(validTo.UnixNano()) / float64(time.Second)
		req.ValidTo = &seconds
		req.ExpirationModel = expirationModelExpires
	}

	imported, err := f.storage.ImportKeyMaterial(context.Background(), req)
	if err != nil {
		return "", err
	}

	f.materials[imported.KeyMaterialID] = material

	return imported.KeyMaterialID, nil
}

// importNew imports fresh random material as new key material.
func (f *materialFixture) importNew(validTo *time.Time) string {
	f.t.Helper()

	material := make([]byte, symmetricKeyMaterialBytes)
	if _, err := rand.Read(material); err != nil {
		f.t.Fatal(err)
	}

	id, err := f.importWith(material, importTypeNewKeyMaterial, validTo)
	if err != nil {
		f.t.Fatal(err)
	}

	return id
}

// importExisting reimports the material that was imported as materialID.
func (f *materialFixture) importExisting(materialID string) {
	f.t.Helper()

	if _, err := f.importWith(f.materials[materialID], importTypeExistingMaterial, nil); err != nil {
		f.t.Fatal(err)
	}
}

func (f *materialFixture) rotate() {
	f.t.Helper()

	if _, err := f.storage.RotateKeyOnDemand(context.Background(), f.keyID); err != nil {
		f.t.Fatal(err)
	}
}

func (f *materialFixture) materialStates() map[string]string {
	f.t.Helper()

	states := make(map[string]string)
	for _, m := range mustKey(f.t, f.storage, f.keyID).Materials {
		states[m.ID] = m.State
	}

	return states
}

func mustKey(t *testing.T, storage *MemoryStorage, keyID string) *Key {
	t.Helper()

	key, err := storage.GetKey(context.Background(), keyID)
	if err != nil {
		t.Fatal(err)
	}

	return key
}

// requireRoundTrips fails unless blob decrypts to want.
func requireRoundTrips(t *testing.T, storage *MemoryStorage, blob []byte, want string) {
	t.Helper()

	got, _, err := storage.Decrypt(context.Background(), blob, nil, "")
	if err != nil {
		t.Fatal(err)
	}

	if string(got) != want {
		t.Errorf("plaintext = %q, want %q", got, want)
	}
}

// createGeneratedKey creates a key with KMS-generated material and returns it
// with a function that rotates it.
func createGeneratedKey(t *testing.T, storage *MemoryStorage) (string, func()) {
	t.Helper()

	key, err := storage.CreateKey(context.Background(), &CreateKeyRequest{})
	if err != nil {
		t.Fatal(err)
	}

	return key.KeyID, func() {
		if _, err := storage.RotateKeyOnDemand(context.Background(), key.KeyID); err != nil {
			t.Fatal(err)
		}
	}
}

// createImportedKey creates an EXTERNAL key holding imported material and
// returns it with a function that rotates it through new imported material.
func createImportedKey(t *testing.T, storage *MemoryStorage) (string, func()) {
	t.Helper()

	f := newMaterialFixture(t, storage)
	f.importNew(nil)

	return f.keyID, func() {
		f.importNew(nil)
		f.rotate()
	}
}

func TestRotateKeyOnDemand_OldCiphertextsStillOpen(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	tests := []struct {
		name   string
		create func(t *testing.T, storage *MemoryStorage) (keyID string, rotate func())
	}{
		{name: "AWS_KMS", create: createGeneratedKey},
		{name: "EXTERNAL", create: createImportedKey},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			storage := NewMemoryStorage()
			keyID, rotate := tt.create(t, storage)

			before, err := storage.Encrypt(ctx, keyID, []byte("before"), nil)
			if err != nil {
				t.Fatal(err)
			}

			// A blob that predates rotation names no material and opens under the first.
			legacy := sealLegacy(t, mustKey(t, storage, keyID), []byte("legacy"))

			rotate()

			after, err := storage.Encrypt(ctx, keyID, []byte("after"), nil)
			if err != nil {
				t.Fatal(err)
			}

			requireRoundTrips(t, storage, before, "before")
			requireRoundTrips(t, storage, after, "after")
			requireRoundTrips(t, storage, legacy, "legacy")
		})
	}
}

func TestMaterialExpiry_PendingRotationIsRemoved(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		f := newMaterialFixture(t, NewMemoryStorage())
		f.importNew(nil)

		validTo := time.Now().Add(time.Hour)
		pending := f.importNew(&validTo)

		time.Sleep(2 * time.Hour)
		synctest.Wait()

		if _, ok := f.materialStates()[pending]; ok {
			t.Error("expired material pending rotation is still on the key")
		}

		if got := f.state(); got != KeyStateEnabled {
			t.Errorf("state = %s, want %s: material pending rotation is not permanently associated", got, KeyStateEnabled)
		}
	})
}

func TestMaterialExpiry_NonCurrentMaterialMakesKeyUnusable(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		ctx := context.Background()
		f := newMaterialFixture(t, NewMemoryStorage())

		validTo := time.Now().Add(time.Hour)
		first := f.importNew(&validTo)

		blob, err := f.storage.Encrypt(ctx, f.keyID, []byte("under the first"), nil)
		if err != nil {
			t.Fatal(err)
		}

		f.importNew(nil)
		f.rotate()

		if got := f.materialStates()[first]; got != keyMaterialStateNonCurrent {
			t.Fatalf("first material state = %s, want %s", got, keyMaterialStateNonCurrent)
		}

		time.Sleep(2 * time.Hour)
		synctest.Wait()

		// One missing material blocks every operation, even those that need
		// only the current one.
		if got := f.state(); got != KeyStatePendingImport {
			t.Fatalf("state = %s, want %s", got, KeyStatePendingImport)
		}

		_, err = f.storage.Encrypt(ctx, f.keyID, []byte("x"), nil)
		requireServiceErrorCode(t, err, errInvalidKeyState)

		_, _, err = f.storage.Decrypt(ctx, blob, nil, "")
		requireServiceErrorCode(t, err, errInvalidKeyState)

		// Importing the first material again restores the key and its ciphertexts.
		f.importExisting(first)

		requireRoundTrips(t, f.storage, blob, "under the first")
	})
}

func TestMigrateMaterials_LegacySymmetricKey(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	original := NewMemoryStorage()

	generated, err := original.CreateKey(ctx, &CreateKeyRequest{})
	if err != nil {
		t.Fatal(err)
	}

	blob, err := original.Encrypt(ctx, generated.KeyID, []byte("kept"), nil)
	if err != nil {
		t.Fatal(err)
	}

	// Rewrite the key the way a release without Materials saved it.
	live := original.Keys[generated.KeyID]
	legacyID := live.Materials[0].ID
	live.KeyMaterial = live.Materials[0].Material
	live.Materials = nil

	data, err := json.Marshal(original)
	if err != nil {
		t.Fatal(err)
	}

	restored := NewMemoryStorage()
	if err := json.Unmarshal(data, restored); err != nil {
		t.Fatal(err)
	}

	key := mustKey(t, restored, generated.KeyID)
	if len(key.Materials) != 1 || key.Materials[0].ID != legacyID || key.Materials[0].State != keyMaterialStateCurrent {
		t.Fatalf("migrated materials = %+v, want one current material %s", key.Materials, legacyID)
	}

	if len(key.KeyMaterial) != 0 {
		t.Error("the migrated key still holds its AES key outside Materials")
	}

	requireRoundTrips(t, restored, blob, "kept")
}

func TestMaterials_SurviveRestart(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		ctx := context.Background()
		first := NewMemoryStorage()
		f := newMaterialFixture(t, first)

		f.importNew(nil)

		blob, err := first.Encrypt(ctx, f.keyID, []byte("before"), nil)
		if err != nil {
			t.Fatal(err)
		}

		validTo := time.Now().Add(time.Hour)
		pending := f.importNew(&validTo)

		data, err := json.Marshal(first)
		if err != nil {
			t.Fatal(err)
		}

		if err := first.Close(); err != nil {
			t.Fatal(err)
		}

		restored := NewMemoryStorage()
		if err := json.Unmarshal(data, restored); err != nil {
			t.Fatal(err)
		}

		restored.armLoadedExpiries()
		f.storage = restored

		if got := f.materialStates()[pending]; got != keyMaterialStatePendingRotation {
			t.Fatalf("restored pending material state = %q, want %s", got, keyMaterialStatePendingRotation)
		}

		// The expiry of the pending material is armed again after the restart.
		time.Sleep(2 * time.Hour)
		synctest.Wait()

		if _, ok := f.materialStates()[pending]; ok {
			t.Error("the restored pending material did not expire")
		}

		requireRoundTrips(t, restored, blob, "before")
	})
}

func TestListKeyRotations_Paging(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	storage := NewMemoryStorage()

	key, err := storage.CreateKey(ctx, &CreateKeyRequest{})
	if err != nil {
		t.Fatal(err)
	}

	for range 3 {
		if _, err := storage.RotateKeyOnDemand(ctx, key.KeyID); err != nil {
			t.Fatal(err)
		}
	}

	var (
		seen   []string
		marker string
	)

	for {
		page, next, err := storage.ListKeyRotations(ctx, key.KeyID, true, 2, marker)
		if err != nil {
			t.Fatal(err)
		}

		for _, e := range page {
			seen = append(seen, e.KeyMaterialID)
		}

		if next == "" {
			break
		}

		marker = next
	}

	if len(seen) != 4 {
		t.Fatalf("listed %d materials across pages, want 4 (the first and three rotations)", len(seen))
	}

	rotationsOnly, _, err := storage.ListKeyRotations(ctx, key.KeyID, false, 0, "")
	if err != nil {
		t.Fatal(err)
	}

	if len(rotationsOnly) != 3 {
		t.Errorf("rotations only listed %d materials, want 3", len(rotationsOnly))
	}

	_, _, err = storage.ListKeyRotations(ctx, key.KeyID, true, 0, "not a marker")
	requireServiceErrorCode(t, err, errInvalidMarker)
}

func TestRotateKeyOnDemand_QuotaOf25(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	storage := NewMemoryStorage()

	key, err := storage.CreateKey(ctx, &CreateKeyRequest{})
	if err != nil {
		t.Fatal(err)
	}

	for range maxOnDemandRotations {
		if _, err := storage.RotateKeyOnDemand(ctx, key.KeyID); err != nil {
			t.Fatal(err)
		}
	}

	_, err = storage.RotateKeyOnDemand(ctx, key.KeyID)
	requireServiceErrorCode(t, err, errLimitExceeded)
}
