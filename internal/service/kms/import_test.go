package kms

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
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

// newECCImportFixture is newImportFixture for a P-256 signing key, which holds
// one private key instead of a list of key materials.
func newECCImportFixture(t *testing.T, storage *MemoryStorage) *importFixture {
	t.Helper()

	key, err := storage.CreateKey(context.Background(), &CreateKeyRequest{
		Origin: originExternal, KeySpec: string(KeySpecECCNistP256), KeyUsage: string(KeyUsageSignVerify),
	})
	if err != nil {
		t.Fatal(err)
	}

	private, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}

	material, err := x509.MarshalPKCS8PrivateKey(private)
	if err != nil {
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

// requireStateTwoHoursLater sleeps for two hours and fails the test unless the
// key is then in state want.
func (f *importFixture) requireStateTwoHoursLater(want KeyState) {
	f.t.Helper()

	time.Sleep(2 * time.Hour)
	synctest.Wait()

	if got := f.state(); got != want {
		f.t.Fatalf("state = %s, want %s", got, want)
	}
}

func TestImportKeyMaterial_ExpiresAtValidTo(t *testing.T) {
	t.Parallel()

	for name, newFixture := range map[string]func(*testing.T, *MemoryStorage) *importFixture{
		"symmetric": newImportFixture,
		"ecc":       newECCImportFixture,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				f := newFixture(t, NewMemoryStorage())

				first := time.Now().Add(time.Hour)
				if err := f.importMaterial(&first); err != nil {
					t.Fatal(err)
				}

				// Importing again moves the expiry.
				second := time.Now().Add(3 * time.Hour)
				if err := f.importMaterial(&second); err != nil {
					t.Fatal(err)
				}

				f.requireStateTwoHoursLater(KeyStateEnabled)
				f.requireStateTwoHoursLater(KeyStatePendingImport)

				third := time.Now().Add(time.Hour)
				if err := f.importMaterial(&third); err != nil {
					t.Fatal(err)
				}

				// An import without an expiry is not undone by the earlier one.
				if err := f.importMaterial(nil); err != nil {
					t.Fatal(err)
				}

				f.requireStateTwoHoursLater(KeyStateEnabled)
			})
		})
	}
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

		// Issuing another token does not forget one that just expired.
		f.parameters()

		err := f.importWithToken(token, pub, nil)
		requireServiceErrorCode(t, err, errExpiredImportToken)

		// An expired token is forgotten one validity period later.
		time.Sleep(importParametersValidity)

		f.parameters()

		err = f.importWithToken(token, pub, nil)
		requireServiceErrorCode(t, err, errInvalidImportToken)
	})
}
