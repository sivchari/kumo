package kms

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func newTestSymmetricKey(t *testing.T) *Key {
	t.Helper()

	material := make([]byte, 32)
	if _, err := io.ReadFull(rand.Reader, material); err != nil {
		t.Fatal(err)
	}

	keyID := uuid.New().String()

	return &Key{KeyID: keyID, KeySpec: KeySpecSymmetricDefault, Materials: []*KeyMaterialRecord{newCurrentMaterial(keyID, material)}}
}

// sealByHand builds a ciphertext blob with the standard library alone: header,
// nonce, then the AES-GCM output.
func sealByHand(t *testing.T, material, header, plaintext, aad []byte) []byte {
	t.Helper()

	block, err := aes.NewCipher(material)
	if err != nil {
		t.Fatal(err)
	}

	gcm, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatal(err)
	}

	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		t.Fatal(err)
	}

	return gcm.Seal(slices.Concat(header, nonce), nonce, plaintext, aad)
}

// sealLegacy builds a blob in the layout used before encryption contexts were
// enforced: the header is the key ID and nothing is authenticated besides.
func sealLegacy(t *testing.T, key *Key, plaintext []byte) []byte {
	t.Helper()

	return sealByHand(t, key.firstMaterial().Material, []byte(key.KeyID), plaintext, nil)
}

// A kumo with a data directory still holds the blobs an earlier build sealed,
// so their layout and the encoding of their context are spelled out here
// instead of being taken from the code under test.
func TestOpenWithKey_StoredLayout(t *testing.T) {
	t.Parallel()

	key := newTestSymmetricKey(t)

	materialID, err := hex.DecodeString(key.firstMaterial().ID)
	if err != nil {
		t.Fatal(err)
	}

	plaintext := []byte("stored")
	encryptionContext := map[string]string{"h": "8", "b": "2", "g": "7", "a": "1", "f": "6", "c": "3", "e": "5", "d": "44"}
	// The entries in key order, each string preceded by its length.
	aad := []byte("\x01a\x011\x01b\x012\x01c\x013\x01d\x0244\x01e\x015\x01f\x016\x01g\x017\x01h\x018")

	tests := []struct {
		name   string
		header []byte
	}{
		{name: "version 1", header: slices.Concat([]byte{0x01}, []byte(key.KeyID))},
		{name: "version 2", header: slices.Concat([]byte{0x02}, []byte(key.KeyID), materialID)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			blob := sealByHand(t, key.firstMaterial().Material, tt.header, plaintext, aad)

			got, err := openWithKey(key, blob, encryptionContext)
			if err != nil {
				t.Fatal(err)
			}

			if !bytes.Equal(got, plaintext) {
				t.Errorf("plaintext = %q, want %q", got, plaintext)
			}
		})
	}
}

func TestParseCiphertext(t *testing.T) {
	t.Parallel()

	keyID := uuid.New().String()
	tail := []byte("sealed")

	materialID := bytes.Repeat([]byte{0xab}, keyMaterialIDBytes)

	tests := []struct {
		name         string
		blob         []byte
		wantOK       bool
		wantLegacy   bool
		wantMaterial string
	}{
		{name: "versioned", blob: append(append([]byte{ciphertextVersion1}, keyID...), tail...), wantOK: true},
		{
			name:         "versioned with material",
			blob:         append(append(append([]byte{ciphertextVersion2}, keyID...), materialID...), tail...),
			wantOK:       true,
			wantMaterial: strings.Repeat("ab", keyMaterialIDBytes),
		},
		{name: "legacy", blob: append([]byte(keyID), tail...), wantOK: true, wantLegacy: true},
		{name: "empty blob", blob: nil},
		{name: "versioned too short", blob: append([]byte{ciphertextVersion1}, keyID[:35]...)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, ok := parseCiphertext(tt.blob)
			if ok != tt.wantOK {
				t.Fatalf("ok = %v, want %v", ok, tt.wantOK)
			}

			if !ok {
				return
			}

			if got.legacy != tt.wantLegacy || got.keyID != keyID || got.materialID != tt.wantMaterial || !bytes.Equal(got.sealed, tail) {
				t.Errorf("parsed = %+v, want key %s, material %q, legacy %v", got, keyID, tt.wantMaterial, tt.wantLegacy)
			}
		})
	}
}

func TestOpenWithKey_LegacyBlob(t *testing.T) {
	t.Parallel()

	key := newTestSymmetricKey(t)
	plaintext := []byte("legacy")
	blob := sealLegacy(t, key, plaintext)

	// A legacy blob was sealed while the context was ignored, so it opens
	// regardless of the context supplied.
	for _, ctx := range []map[string]string{nil, {"k": "v"}} {
		got, err := openWithKey(key, blob, ctx)
		if err != nil {
			t.Fatalf("context %v: %v", ctx, err)
		}

		if !bytes.Equal(got, plaintext) {
			t.Errorf("context %v: plaintext = %q, want %q", ctx, got, plaintext)
		}
	}
}

// A client chooses the blob, so every truncation has to be refused rather than
// panic.
func TestOpenWithKey_Truncated(t *testing.T) {
	t.Parallel()

	key := newTestSymmetricKey(t)

	blob, err := sealWithKey(key, []byte("x"), nil)
	if err != nil {
		t.Fatal(err)
	}

	for length := range len(blob) {
		_, err := openWithKey(key, blob[:length], nil)

		var svcErr *ServiceError
		if !errors.As(err, &svcErr) || svcErr.Code != errInvalidCiphertext {
			t.Fatalf("first %d bytes: err = %v, want %s", length, err, errInvalidCiphertext)
		}
	}
}
