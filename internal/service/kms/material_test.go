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

// TestRotateKeyOnDemand_CiphertextNamesItsMaterial checks that a blob records
// the material it was sealed under, and that one from before it did still opens.
func TestRotateKeyOnDemand_CiphertextNamesItsMaterial(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	storage := NewMemoryStorage()
	keyID := newGrantTestKey(t, storage).KeyID

	// A blob that predates rotation names no material and opens under the first.
	legacy := sealLegacy(t, mustKey(t, storage, keyID), []byte("legacy"))

	if _, err := storage.RotateKeyOnDemand(ctx, keyID); err != nil {
		t.Fatal(err)
	}

	after, err := storage.Encrypt(ctx, keyID, []byte("after"), nil)
	if err != nil {
		t.Fatal(err)
	}

	requireRoundTrips(t, storage, legacy, "legacy")

	parsed, ok := parseCiphertext(after)
	if current := mustKey(t, storage, keyID).currentMaterialID(); !ok || parsed.materialID != current {
		t.Errorf("blob names material %q, want the current one %q", parsed.materialID, current)
	}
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

		if got := mustKey(t, f.storage, f.keyID).materialByID(first).State; got != keyMaterialStateNonCurrent {
			t.Fatalf("first material state = %s, want %s", got, keyMaterialStateNonCurrent)
		}

		// One missing material blocks every operation, even those that need
		// only the current one.
		f.requireStateTwoHoursLater(KeyStatePendingImport)

		_, err = f.storage.Encrypt(ctx, f.keyID, []byte("x"), nil)
		requireServiceErrorCode(t, err, errInvalidKeyState)

		_, _, err = f.storage.Decrypt(ctx, blob, nil, "")
		requireServiceErrorCode(t, err, errInvalidKeyState)

		// Importing the first material again restores the key and its ciphertexts.
		f.importExisting(first)

		requireRoundTrips(t, f.storage, blob, "under the first")
	})
}

// TestUnmarshalJSON_MigratesKeyMaterial loads state saved by a release that
// kept the material of a symmetric key on the key itself.
func TestUnmarshalJSON_MigratesKeyMaterial(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	original := NewMemoryStorage()
	generated := newGrantTestKey(t, original).KeyID

	imported := newMaterialFixture(t, original)
	validTo := time.Now().Add(time.Hour).Truncate(time.Second)
	imported.importNew(&validTo)

	ids := []string{generated, imported.keyID}
	blobs := make(map[string][]byte, len(ids))
	materialIDs := make(map[string]string, len(ids))

	for _, id := range ids {
		blob, err := original.Encrypt(ctx, id, []byte("kept"), nil)
		if err != nil {
			t.Fatal(err)
		}

		// Rewrite the key the way that release saved it.
		live := original.Keys[id]
		blobs[id], materialIDs[id] = blob, live.Materials[0].ID
		live.KeyMaterial = live.Materials[0].Material
		live.Materials = nil
	}

	legacy := original.Keys[imported.keyID]
	legacy.ImportedKeyMaterialID = materialIDs[imported.keyID]
	legacy.KeyMaterialDescription = "first"

	data, err := json.Marshal(original)
	if err != nil {
		t.Fatal(err)
	}

	restored := NewMemoryStorage()
	if err := json.Unmarshal(data, restored); err != nil {
		t.Fatal(err)
	}

	for _, id := range ids {
		key := mustKey(t, restored, id)
		if len(key.Materials) != 1 || key.Materials[0].ID != materialIDs[id] || key.Materials[0].State != keyMaterialStateCurrent {
			t.Fatalf("migrated materials = %+v, want one current material %s", key.Materials, materialIDs[id])
		}

		requireRoundTrips(t, restored, blobs[id], "kept")
	}

	got := mustKey(t, restored, imported.keyID).Materials[0]
	if got.Description != "first" || got.ValidTo == nil || !got.ValidTo.Equal(validTo) || got.ExpirationModel != expirationModelExpires {
		t.Errorf("migrated imported material = %+v, want its description and its expiry at %s", got, validTo)
	}
}
