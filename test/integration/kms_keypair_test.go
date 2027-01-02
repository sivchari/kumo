//go:build integration

package integration

import (
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/x509"
	"hash"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/kms"
	"github.com/aws/aws-sdk-go-v2/service/kms/types"
	"github.com/sivchari/golden"
)

// kmsOAEPEncrypt encrypts plaintext with the DER public key outside KMS, as a
// holder of nothing but the public key does.
func kmsOAEPEncrypt(t *testing.T, publicKeyDER []byte, h hash.Hash, plaintext []byte) []byte {
	t.Helper()

	parsed, err := x509.ParsePKIXPublicKey(publicKeyDER)
	if err != nil {
		t.Fatal(err)
	}

	pub, ok := parsed.(*rsa.PublicKey)
	if !ok {
		t.Fatalf("public key is %T, want *rsa.PublicKey", parsed)
	}

	ciphertext, err := rsa.EncryptOAEP(h, rand.Reader, pub, plaintext, nil)
	if err != nil {
		t.Fatal(err)
	}

	return ciphertext
}

// createKMSRSAKey creates an RSA key for encryption and returns its ID and
// public key.
func createKMSRSAKey(t *testing.T, client *kms.Client) (keyID string, publicKeyDER []byte) {
	t.Helper()

	keyID = createKMSTestKey(t, client, &kms.CreateKeyInput{
		Description: aws.String(t.Name()),
		KeySpec:     types.KeySpecRsa2048,
		KeyUsage:    types.KeyUsageTypeEncryptDecrypt,
	})

	public, err := client.GetPublicKey(t.Context(), &kms.GetPublicKeyInput{KeyId: aws.String(keyID)})
	if err != nil {
		t.Fatal(err)
	}

	return keyID, public.PublicKey
}

// requireKMSDecrypts fails the test unless Decrypt of input returns want.
func requireKMSDecrypts(t *testing.T, client *kms.Client, input *kms.DecryptInput, want []byte) {
	t.Helper()

	out, err := client.Decrypt(t.Context(), input)
	if err != nil {
		t.Fatal(err)
	}

	if !bytes.Equal(out.Plaintext, want) {
		t.Errorf("Decrypt = %x, want %x", out.Plaintext, want)
	}
}

func TestKMS_RSAEncryption(t *testing.T) {
	client := newKMSClient(t)
	ctx := t.Context()
	keyID, publicKey := createKMSRSAKey(t, client)

	// The largest plaintext of a 2048 bit key is 256 bytes less two hashes and
	// two bytes.
	for _, tc := range []struct {
		algorithm types.EncryptionAlgorithmSpec
		hash      func() hash.Hash
		largest   int
	}{
		{types.EncryptionAlgorithmSpecRsaesOaepSha1, sha1.New, 214},
		{types.EncryptionAlgorithmSpecRsaesOaepSha256, sha256.New, 190},
	} {
		plaintext := kmsRandomBytes(t, tc.largest)

		encrypted, err := client.Encrypt(ctx, &kms.EncryptInput{KeyId: aws.String(keyID), Plaintext: plaintext, EncryptionAlgorithm: tc.algorithm})
		if err != nil {
			t.Fatal(err)
		}

		if encrypted.EncryptionAlgorithm != tc.algorithm {
			t.Errorf("Encrypt reports %s, want %s", encrypted.EncryptionAlgorithm, tc.algorithm)
		}

		for _, ciphertext := range [][]byte{encrypted.CiphertextBlob, kmsOAEPEncrypt(t, publicKey, tc.hash(), plaintext)} {
			requireKMSDecrypts(t, client, &kms.DecryptInput{KeyId: aws.String(keyID), CiphertextBlob: ciphertext, EncryptionAlgorithm: tc.algorithm}, plaintext)
		}
	}
}

func TestKMS_RSAReEncrypt(t *testing.T) {
	client := newKMSClient(t)
	ctx := t.Context()
	pair, publicKey := createKMSRSAKey(t, client)
	symmetric := createKMSTestKey(t, client, &kms.CreateKeyInput{Description: aws.String(t.Name())})
	plaintext := []byte("moved between keys")

	fromPair, err := client.ReEncrypt(ctx, &kms.ReEncryptInput{
		CiphertextBlob:            kmsOAEPEncrypt(t, publicKey, sha256.New(), plaintext),
		SourceKeyId:               aws.String(pair),
		SourceEncryptionAlgorithm: types.EncryptionAlgorithmSpecRsaesOaepSha256,
		DestinationKeyId:          aws.String(symmetric),
	})
	if err != nil {
		t.Fatal(err)
	}

	requireKMSDecrypts(t, client, &kms.DecryptInput{CiphertextBlob: fromPair.CiphertextBlob}, plaintext)

	toPair, err := client.ReEncrypt(ctx, &kms.ReEncryptInput{
		CiphertextBlob:                 fromPair.CiphertextBlob,
		DestinationKeyId:               aws.String(pair),
		DestinationEncryptionAlgorithm: types.EncryptionAlgorithmSpecRsaesOaepSha1,
	})
	if err != nil {
		t.Fatal(err)
	}

	requireKMSDecrypts(t, client, &kms.DecryptInput{
		KeyId:               aws.String(pair),
		CiphertextBlob:      toPair.CiphertextBlob,
		EncryptionAlgorithm: types.EncryptionAlgorithmSpecRsaesOaepSha1,
	}, plaintext)
}

func TestKMS_RSAEncryptionErrors(t *testing.T) {
	client := newKMSClient(t)
	ctx := t.Context()
	keyID, publicKey := createKMSRSAKey(t, client)
	other, _ := createKMSRSAKey(t, client)
	ciphertext := kmsOAEPEncrypt(t, publicKey, sha256.New(), []byte("data"))

	encrypt := func(size int, algorithm types.EncryptionAlgorithmSpec, encryptionContext map[string]string) *kmsErrorOutcome {
		_, err := client.Encrypt(ctx, &kms.EncryptInput{
			KeyId:               aws.String(keyID),
			Plaintext:           make([]byte, size),
			EncryptionAlgorithm: algorithm,
			EncryptionContext:   encryptionContext,
		})

		return kmsErrorOf(t, err)
	}
	decrypt := func(keyID *string, algorithm types.EncryptionAlgorithmSpec) *kmsErrorOutcome {
		_, err := client.Decrypt(ctx, &kms.DecryptInput{KeyId: keyID, CiphertextBlob: ciphertext, EncryptionAlgorithm: algorithm})

		return kmsErrorOf(t, err)
	}

	golden.New(t).Assert(t.Name(), map[string]*kmsErrorOutcome{
		"sha1_too_much":   encrypt(215, types.EncryptionAlgorithmSpecRsaesOaepSha1, nil),
		"sha256_too_much": encrypt(191, types.EncryptionAlgorithmSpecRsaesOaepSha256, nil),
		"context":         encrypt(1, types.EncryptionAlgorithmSpecRsaesOaepSha256, map[string]string{"a": "b"}),
		"other_key":       decrypt(aws.String(other), types.EncryptionAlgorithmSpecRsaesOaepSha256),
		"other_algorithm": decrypt(aws.String(keyID), types.EncryptionAlgorithmSpecRsaesOaepSha1),
		"no_key_id":       decrypt(nil, types.EncryptionAlgorithmSpecRsaesOaepSha256),
	})
}
