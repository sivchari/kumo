package kms

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/json"
	"errors"
	"testing"
	"testing/synctest"
	"time"
)

// importFixture drives the import flow of one EXTERNAL key.
type importFixture struct {
	t        *testing.T
	storage  *MemoryStorage
	keyID    string
	material []byte
}

func newImportFixture(t *testing.T, storage *MemoryStorage) *importFixture {
	t.Helper()

	key, err := storage.CreateKey(context.Background(), &CreateKeyRequest{Origin: originExternal})
	if err != nil {
		t.Fatal(err)
	}

	material := make([]byte, symmetricKeyMaterialBytes)
	if _, err := rand.Read(material); err != nil {
		t.Fatal(err)
	}

	return &importFixture{t: t, storage: storage, keyID: key.KeyID, material: material}
}

// parameters requests a fresh import token and returns it with its wrapping key.
func (f *importFixture) parameters() ([]byte, *rsa.PublicKey) {
	f.t.Helper()

	params, err := f.storage.GetParametersForImport(context.Background(), f.keyID, wrappingAlgorithmOAEPSHA256, wrappingKeySpecRSA2048)
	if err != nil {
		f.t.Fatal(err)
	}

	parsed, err := x509.ParsePKIXPublicKey(params.PublicKey)
	if err != nil {
		f.t.Fatal(err)
	}

	pub, ok := parsed.(*rsa.PublicKey)
	if !ok {
		f.t.Fatalf("wrapping key is %T, want *rsa.PublicKey", parsed)
	}

	return params.ImportToken, pub
}

// importMaterial imports f.material with the given expiry, using a fresh token.
func (f *importFixture) importMaterial(validTo *time.Time) error {
	f.t.Helper()

	token, pub := f.parameters()

	return f.importWithToken(token, pub, validTo)
}

func (f *importFixture) importWithToken(token []byte, pub *rsa.PublicKey, validTo *time.Time) error {
	f.t.Helper()

	wrapped, err := rsa.EncryptOAEP(sha256.New(), rand.Reader, pub, f.material, nil)
	if err != nil {
		f.t.Fatal(err)
	}

	req := &ImportKeyMaterialRequest{
		KeyID:                f.keyID,
		ImportToken:          token,
		EncryptedKeyMaterial: wrapped,
		ExpirationModel:      expirationModelDoesNotExpire,
	}

	if validTo != nil {
		seconds := float64(validTo.UnixNano()) / float64(time.Second)
		req.ValidTo = &seconds
		req.ExpirationModel = expirationModelExpires
	}

	_, err = f.storage.ImportKeyMaterial(context.Background(), req)

	return err
}

func (f *importFixture) state() KeyState {
	f.t.Helper()

	key, err := f.storage.GetKey(context.Background(), f.keyID)
	if err != nil {
		f.t.Fatal(err)
	}

	return key.KeyState
}

func requireServiceErrorCode(t *testing.T, err error, code string) {
	t.Helper()

	var svcErr *ServiceError
	if !errors.As(err, &svcErr) || svcErr.Code != code {
		t.Fatalf("error = %v, want code %s", err, code)
	}
}

func TestImportKeyMaterial_ExpiresAtValidTo(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		ctx := context.Background()
		storage := NewMemoryStorage()
		f := newImportFixture(t, storage)

		validTo := time.Now().Add(time.Hour)
		if err := f.importMaterial(&validTo); err != nil {
			t.Fatal(err)
		}

		ciphertext, err := storage.Encrypt(ctx, f.keyID, []byte("before expiry"), nil)
		if err != nil {
			t.Fatal(err)
		}

		time.Sleep(59 * time.Minute)
		synctest.Wait()

		if got := f.state(); got != KeyStateEnabled {
			t.Fatalf("state before ValidTo = %s, want %s", got, KeyStateEnabled)
		}

		time.Sleep(2 * time.Minute)
		synctest.Wait()

		if got := f.state(); got != KeyStatePendingImport {
			t.Fatalf("state after ValidTo = %s, want %s", got, KeyStatePendingImport)
		}

		_, err = storage.Encrypt(ctx, f.keyID, []byte("after expiry"), nil)
		requireServiceErrorCode(t, err, errInvalidKeyState)

		_, _, err = storage.Decrypt(ctx, ciphertext, nil, "")
		requireServiceErrorCode(t, err, errInvalidKeyState)

		// Reimporting the same material restores the key and old ciphertexts.
		if err := f.importMaterial(nil); err != nil {
			t.Fatal(err)
		}

		plaintext, _, err := storage.Decrypt(ctx, ciphertext, nil, "")
		if err != nil {
			t.Fatal(err)
		}

		if string(plaintext) != "before expiry" {
			t.Errorf("plaintext = %q, want %q", plaintext, "before expiry")
		}

		// The reimport without expiry must not be undone by the old timer.
		time.Sleep(2 * time.Hour)
		synctest.Wait()

		if got := f.state(); got != KeyStateEnabled {
			t.Errorf("state after the old ValidTo = %s, want %s", got, KeyStateEnabled)
		}
	})
}

func TestImportKeyMaterial_ReimportExtendsValidTo(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		f := newImportFixture(t, NewMemoryStorage())

		first := time.Now().Add(time.Hour)
		if err := f.importMaterial(&first); err != nil {
			t.Fatal(err)
		}

		second := time.Now().Add(3 * time.Hour)
		if err := f.importMaterial(&second); err != nil {
			t.Fatal(err)
		}

		time.Sleep(2 * time.Hour)
		synctest.Wait()

		if got := f.state(); got != KeyStateEnabled {
			t.Fatalf("state after the first ValidTo = %s, want %s", got, KeyStateEnabled)
		}

		time.Sleep(2 * time.Hour)
		synctest.Wait()

		if got := f.state(); got != KeyStatePendingImport {
			t.Errorf("state after the second ValidTo = %s, want %s", got, KeyStatePendingImport)
		}
	})
}

func TestImportKeyMaterial_RestoredExpiry(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		first := NewMemoryStorage()
		f := newImportFixture(t, first)

		validTo := time.Now().Add(time.Hour)
		if err := f.importMaterial(&validTo); err != nil {
			t.Fatal(err)
		}

		saved, err := json.Marshal(first)
		if err != nil {
			t.Fatal(err)
		}

		if err := first.Close(); err != nil {
			t.Fatal(err)
		}

		restored := NewMemoryStorage()
		if err := json.Unmarshal(saved, restored); err != nil {
			t.Fatal(err)
		}

		restored.armLoadedExpiries()
		f.storage = restored

		if got := f.state(); got != KeyStateEnabled {
			t.Fatalf("restored state = %s, want %s", got, KeyStateEnabled)
		}

		time.Sleep(2 * time.Hour)
		synctest.Wait()

		if got := f.state(); got != KeyStatePendingImport {
			t.Errorf("state after the restored ValidTo = %s, want %s", got, KeyStatePendingImport)
		}

		if err := f.importMaterial(nil); err != nil {
			t.Errorf("reimport after restore: %v", err)
		}
	})
}

func TestImportKeyMaterial_ImportTokenExpiry(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		f := newImportFixture(t, NewMemoryStorage())

		token, pub := f.parameters()

		time.Sleep(importParametersValidity - time.Minute)

		if err := f.importWithToken(token, pub, nil); err != nil {
			t.Fatalf("import just before the token expires: %v", err)
		}

		time.Sleep(2 * time.Minute)

		err := f.importWithToken(token, pub, nil)
		requireServiceErrorCode(t, err, errExpiredImportToken)

		// An expired token is forgotten one validity period later.
		time.Sleep(importParametersValidity)

		f.parameters()

		err = f.importWithToken(token, pub, nil)
		requireServiceErrorCode(t, err, errInvalidImportToken)
	})
}

func TestImportKeyMaterial_RejectsDifferentMaterial(t *testing.T) {
	t.Parallel()

	f := newImportFixture(t, NewMemoryStorage())

	if err := f.importMaterial(nil); err != nil {
		t.Fatal(err)
	}

	if _, err := f.storage.DeleteImportedKeyMaterial(context.Background(), f.keyID, ""); err != nil {
		t.Fatal(err)
	}

	f.material = bytes.Repeat([]byte{1}, symmetricKeyMaterialBytes)

	requireServiceErrorCode(t, f.importMaterial(nil), errIncorrectKeyMaterial)
}
