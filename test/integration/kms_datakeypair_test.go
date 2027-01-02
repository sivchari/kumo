//go:build integration

package integration

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/rsa"
	"crypto/x509"
	"fmt"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/kms"
	"github.com/aws/aws-sdk-go-v2/service/kms/types"
	"github.com/sivchari/golden"
)

// kmsKeyPairKind parses a PKCS#8 private key and its DER public key, fails the
// test unless they belong together and returns the key spec they are of.
func kmsKeyPairKind(t *testing.T, privateKey, publicKey []byte) string {
	t.Helper()

	private, err := x509.ParsePKCS8PrivateKey(privateKey)
	if err != nil {
		t.Fatal(err)
	}

	public, err := x509.ParsePKIXPublicKey(publicKey)
	if err != nil {
		t.Fatal(err)
	}

	switch key := private.(type) {
	case *rsa.PrivateKey:
		requireKMSPublicKey(t, &key.PublicKey, public)

		return fmt.Sprintf("RSA_%d", key.N.BitLen())
	case *ecdsa.PrivateKey:
		requireKMSPublicKey(t, &key.PublicKey, public)

		return fmt.Sprintf("ECC_NIST_P%d", key.Curve.Params().BitSize)
	default:
		t.Fatalf("private key is %T", private)

		return ""
	}
}

func requireKMSPublicKey(t *testing.T, own interface{ Equal(crypto.PublicKey) bool }, public crypto.PublicKey) {
	t.Helper()

	if !own.Equal(public) {
		t.Error("the public key does not belong to the private key")
	}
}

func TestKMS_DataKeyPair(t *testing.T) {
	client := newKMSClient(t)
	ctx := t.Context()
	keyID := createKMSTestKey(t, client, &kms.CreateKeyInput{Description: aws.String(t.Name())})
	encryptionContext := map[string]string{"purpose": "data key pair"}

	for _, spec := range []types.DataKeyPairSpec{
		types.DataKeyPairSpecRsa2048, types.DataKeyPairSpecRsa3072, types.DataKeyPairSpecRsa4096,
		types.DataKeyPairSpecEccNistP256, types.DataKeyPairSpecEccNistP384, types.DataKeyPairSpecEccNistP521,
	} {
		pair, err := client.GenerateDataKeyPair(ctx, &kms.GenerateDataKeyPairInput{
			KeyId: aws.String(keyID), KeyPairSpec: spec, EncryptionContext: encryptionContext,
		})
		if err != nil {
			t.Fatal(err)
		}

		if got := kmsKeyPairKind(t, pair.PrivateKeyPlaintext, pair.PublicKey); got != string(spec) {
			t.Errorf("GenerateDataKeyPair %s made a %s pair", spec, got)
		}

		requireKMSDecrypts(t, client, &kms.DecryptInput{CiphertextBlob: pair.PrivateKeyCiphertextBlob, EncryptionContext: encryptionContext}, pair.PrivateKeyPlaintext)
	}

	sealed, err := client.GenerateDataKeyPairWithoutPlaintext(ctx, &kms.GenerateDataKeyPairWithoutPlaintextInput{
		KeyId: aws.String(keyID), KeyPairSpec: types.DataKeyPairSpecEccNistP256,
	})
	if err != nil {
		t.Fatal(err)
	}

	opened, err := client.Decrypt(ctx, &kms.DecryptInput{CiphertextBlob: sealed.PrivateKeyCiphertextBlob})
	if err != nil {
		t.Fatal(err)
	}

	kmsKeyPairKind(t, opened.Plaintext, sealed.PublicKey)
}

func TestKMS_DataKeyPairErrors(t *testing.T) {
	client := newKMSClient(t)
	ctx := t.Context()
	keyID := createKMSTestKey(t, client, &kms.CreateKeyInput{Description: aws.String(t.Name())})
	rsaKey, _ := createKMSRSAKey(t, client)

	generate := func(keyID string, spec types.DataKeyPairSpec, dryRun bool) *kmsErrorOutcome {
		_, err := client.GenerateDataKeyPair(ctx, &kms.GenerateDataKeyPairInput{KeyId: aws.String(keyID), KeyPairSpec: spec, DryRun: aws.Bool(dryRun)})

		return kmsErrorOf(t, err)
	}
	outcomes := map[string]*kmsErrorOutcome{
		"under_a_key_pair": generate(rsaKey, types.DataKeyPairSpecEccNistP256, false),
		"secg_curve":       generate(keyID, types.DataKeyPairSpecEccSecgP256k1, false),
		"unknown_spec":     generate(keyID, "RSA_1024", false),
		"dry_run":          generate(keyID, types.DataKeyPairSpecEccNistP256, true),
	}

	if _, err := client.DisableKey(ctx, &kms.DisableKeyInput{KeyId: aws.String(keyID)}); err != nil {
		t.Fatal(err)
	}

	outcomes["disabled"] = generate(keyID, types.DataKeyPairSpecEccNistP256, false)

	golden.New(t).Assert(t.Name(), outcomes)
}
