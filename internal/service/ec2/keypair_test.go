package ec2

import (
	"crypto"
	"crypto/ed25519"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"testing"

	"golang.org/x/crypto/ssh"
)

// A created key pair has the type asked for, and the fingerprint EC2 gives a
// key of that type.
// https://docs.aws.amazon.com/AWSEC2/latest/UserGuide/verify-keys.html
func TestCreateKeyPair_TypeAndFingerprint(t *testing.T) {
	t.Parallel()

	for requested, want := range map[string]string{"": keyTypeRSA, keyTypeED25519: keyTypeED25519} {
		t.Run(want, func(t *testing.T) {
			t.Parallel()

			kp, err := NewMemoryStorage().CreateKeyPair(t.Context(), "key", requested)
			if err != nil {
				t.Fatal(err)
			}

			private, err := ssh.ParseRawPrivateKey([]byte(kp.KeyMaterial))
			if err != nil {
				t.Fatal(err)
			}

			var keyType, fingerprint string

			switch key := private.(type) {
			case *rsa.PrivateKey:
				keyType, fingerprint = keyTypeRSA, createdRSAFingerprint(t, key)
			case *ed25519.PrivateKey:
				public, err := ssh.NewPublicKey(key.Public())
				if err != nil {
					t.Fatal(err)
				}

				sum := sha256.Sum256(public.Marshal())
				keyType, fingerprint = keyTypeED25519, base64.StdEncoding.EncodeToString(sum[:])
			}

			if keyType != want || kp.KeyType != want {
				t.Errorf("private key %T, KeyType %q, want %s", private, kp.KeyType, want)
			}

			if kp.KeyFingerprint != fingerprint {
				t.Errorf("fingerprint = %s, want %s", kp.KeyFingerprint, fingerprint)
			}
		})
	}
}

// createdRSAFingerprint is the SHA-1 digest of the private key in PKCS#8, which
// "openssl pkcs8 -topk8 -nocrypt -outform DER | openssl sha1 -c" prints.
func createdRSAFingerprint(t *testing.T, key *rsa.PrivateKey) string {
	t.Helper()

	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}

	h := crypto.SHA1.New()
	_, _ = h.Write(der)

	return colonHex(h.Sum(nil))
}

func TestCreateKeyPair_UnknownType(t *testing.T) {
	t.Parallel()

	_, err := NewMemoryStorage().CreateKeyPair(t.Context(), "key", "dsa")

	var ec2Err *Error
	if !errors.As(err, &ec2Err) || ec2Err.Code != errInvalidParameter {
		t.Errorf("error = %v, want %s", err, errInvalidParameter)
	}
}
