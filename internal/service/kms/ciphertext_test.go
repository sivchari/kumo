package kms

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/google/uuid"
)

const (
	testPurposeKey   = "purpose"
	testPurposeValue = "test"
	testTenantKey    = "tenant"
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

// sealLegacy builds a blob in the layout used before encryption contexts were
// enforced: key ID, nonce, then GCM output with no additional data.
func sealLegacy(t *testing.T, key *Key, plaintext []byte) []byte {
	t.Helper()

	block, err := aes.NewCipher(key.firstMaterial().Material)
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

	blob := append([]byte(key.KeyID), nonce...)

	return gcm.Seal(blob, nonce, plaintext, nil)
}

func TestEncodeEncryptionContext(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		ctx  map[string]string
		want []byte
	}{
		{name: "nil", ctx: nil, want: nil},
		{name: "empty map", ctx: map[string]string{}, want: nil},
		{name: "single", ctx: map[string]string{"a": "b"}, want: []byte{1, 'a', 1, 'b'}},
		{name: "sorted by key", ctx: map[string]string{"b": "2", "a": "1"}, want: []byte{1, 'a', 1, '1', 1, 'b', 1, '2'}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := encodeEncryptionContext(tt.ctx)
			if err != nil {
				t.Fatal(err)
			}

			if !bytes.Equal(got, tt.want) {
				t.Errorf("encodeEncryptionContext() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestEncodeEncryptionContext_Unambiguous(t *testing.T) {
	t.Parallel()

	// Length prefixes keep entries from bleeding into each other.
	pairs := [][2]map[string]string{
		{{"ab": "c"}, {"a": "bc"}},
		{{"a": "bc", "d": "e"}, {"a": "b", "cd": "e"}},
		{{"a": "b"}, {"a": "b", "c": "d"}},
		{{"a": "b"}, {"a": "B"}},
		{{"a": "b"}, {"A": "b"}},
	}

	for _, pair := range pairs {
		first, err := encodeEncryptionContext(pair[0])
		if err != nil {
			t.Fatal(err)
		}

		second, err := encodeEncryptionContext(pair[1])
		if err != nil {
			t.Fatal(err)
		}

		if bytes.Equal(first, second) {
			t.Errorf("%v and %v share the encoding %v", pair[0], pair[1], first)
		}
	}
}

func TestEncodeEncryptionContext_Invalid(t *testing.T) {
	t.Parallel()

	for name, ctx := range map[string]map[string]string{
		"empty key":   {"": "v"},
		"empty value": {"k": ""},
	} {
		_, err := encodeEncryptionContext(ctx)

		var svcErr *ServiceError
		if !errors.As(err, &svcErr) || svcErr.Code != errValidation {
			t.Errorf("%s: err = %v, want %s", name, err, errValidation)
		}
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
		{name: "material too short", blob: append(append([]byte{ciphertextVersion2}, keyID...), materialID[:31]...)},
		{name: "legacy", blob: append([]byte(keyID), tail...), wantOK: true, wantLegacy: true},
		{name: "multi-Region legacy", blob: append([]byte(multiRegionKeyIDPrefix+strings.Repeat("a", 32)), tail...), wantOK: true, wantLegacy: true},
		{name: "empty blob", blob: nil},
		{name: "versioned too short", blob: append([]byte{ciphertextVersion1}, keyID[:35]...)},
		{name: "legacy too short", blob: []byte(keyID[:35])},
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

			if got.legacy != tt.wantLegacy {
				t.Errorf("legacy = %v, want %v", got.legacy, tt.wantLegacy)
			}

			if !strings.HasPrefix(tt.name, "multi-Region") && got.keyID != keyID {
				t.Errorf("keyID = %q, want %q", got.keyID, keyID)
			}

			if got.materialID != tt.wantMaterial {
				t.Errorf("materialID = %q, want %q", got.materialID, tt.wantMaterial)
			}

			if !bytes.Equal(got.sealed, tail) {
				t.Errorf("sealed = %q, want %q", got.sealed, tail)
			}
		})
	}
}

func TestParseCiphertext_KeyIDNeverLooksVersioned(t *testing.T) {
	t.Parallel()

	// Every key ID starts with a character that is not the version byte, so a
	// legacy blob is never mistaken for a versioned one.
	for range 1000 {
		blob := []byte(uuid.New().String() + "x")
		if blob[0] == ciphertextVersion1 || blob[0] == ciphertextVersion2 {
			t.Fatalf("UUID %q starts with a version byte", blob)
		}
	}

	if got := multiRegionKeyIDPrefix[0]; got == ciphertextVersion1 || got == ciphertextVersion2 {
		t.Fatalf("multi-Region prefix starts with the version byte %#x", got)
	}
}

func TestSealOpen_EncryptionContext(t *testing.T) {
	t.Parallel()

	key := newTestSymmetricKey(t)
	plaintext := []byte("secret")
	bound := map[string]string{testPurposeKey: testPurposeValue, testTenantKey: "a"}

	blob, err := sealWithKey(key, plaintext, bound)
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name string
		ctx  map[string]string
		ok   bool
	}{
		{name: "same", ctx: map[string]string{testPurposeKey: testPurposeValue, testTenantKey: "a"}, ok: true},
		{name: "different value", ctx: map[string]string{testPurposeKey: testPurposeValue, testTenantKey: "b"}},
		{name: "different key", ctx: map[string]string{testPurposeKey: testPurposeValue, "owner": "a"}},
		{name: "missing", ctx: nil},
		{name: "subset", ctx: map[string]string{testPurposeKey: testPurposeValue}},
		{name: "superset", ctx: map[string]string{testPurposeKey: testPurposeValue, testTenantKey: "a", "extra": "x"}},
		{name: "case differs", ctx: map[string]string{"Purpose": testPurposeValue, testTenantKey: "a"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := openWithKey(key, blob, tt.ctx)
			if tt.ok {
				if err != nil {
					t.Fatal(err)
				}

				if !bytes.Equal(got, plaintext) {
					t.Errorf("plaintext = %q, want %q", got, plaintext)
				}

				return
			}

			var svcErr *ServiceError
			if !errors.As(err, &svcErr) || svcErr.Code != errInvalidCiphertext {
				t.Errorf("err = %v, want %s", err, errInvalidCiphertext)
			}
		})
	}
}

func TestSealOpen_AbsentAndEmptyContextAreEquivalent(t *testing.T) {
	t.Parallel()

	key := newTestSymmetricKey(t)

	blob, err := sealWithKey(key, []byte("x"), map[string]string{})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := openWithKey(key, blob, nil); err != nil {
		t.Errorf("nil context: %v", err)
	}

	if _, err := openWithKey(key, blob, map[string]string{"k": "v"}); err == nil {
		t.Error("non-empty context opened a ciphertext sealed without one")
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

func TestOpenWithKey_Malformed(t *testing.T) {
	t.Parallel()

	key := newTestSymmetricKey(t)

	blob, err := sealWithKey(key, []byte("x"), nil)
	if err != nil {
		t.Fatal(err)
	}

	tampered := bytes.Clone(blob)
	tampered[len(tampered)-1] ^= 0xff

	for name, input := range map[string][]byte{
		"truncated nonce": blob[:1+keyIDLength+5],
		"tampered":        tampered,
		"empty blob":      nil,
	} {
		_, err := openWithKey(key, input, nil)

		var svcErr *ServiceError
		if !errors.As(err, &svcErr) || svcErr.Code != errInvalidCiphertext {
			t.Errorf("%s: err = %v, want %s", name, err, errInvalidCiphertext)
		}
	}
}

func TestMemoryStorage_ReEncryptContexts(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	storage := NewMemoryStorage()

	source, err := storage.CreateKey(ctx, &CreateKeyRequest{})
	if err != nil {
		t.Fatal(err)
	}

	destination, err := storage.CreateKey(ctx, &CreateKeyRequest{})
	if err != nil {
		t.Fatal(err)
	}

	srcCtx := map[string]string{"from": "source"}
	dstCtx := map[string]string{"to": "destination"}

	blob, err := storage.Encrypt(ctx, source.KeyID, []byte("data"), srcCtx)
	if err != nil {
		t.Fatal(err)
	}

	if _, _, _, err := storage.ReEncrypt(ctx, blob, "", destination.KeyID, dstCtx, dstCtx); err == nil {
		t.Error("ReEncrypt accepted a source context that does not match")
	}

	reEncrypted, _, _, err := storage.ReEncrypt(ctx, blob, "", destination.KeyID, srcCtx, dstCtx)
	if err != nil {
		t.Fatal(err)
	}

	if _, _, err := storage.Decrypt(ctx, reEncrypted, srcCtx, ""); err == nil {
		t.Error("destination ciphertext decrypts under the source context")
	}

	got, _, err := storage.Decrypt(ctx, reEncrypted, dstCtx, "")
	if err != nil {
		t.Fatal(err)
	}

	if string(got) != "data" {
		t.Errorf("plaintext = %q, want %q", got, "data")
	}
}
