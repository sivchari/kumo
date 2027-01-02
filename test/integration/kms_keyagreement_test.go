//go:build integration

package integration

import (
	"bytes"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/x509"
	"slices"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/kms"
	"github.com/aws/aws-sdk-go-v2/service/kms/types"
	"github.com/sivchari/golden"
)

// kmsECDHPeer returns a key pair made outside KMS and its DER public key.
func kmsECDHPeer(t *testing.T, curve ecdh.Curve) (*ecdh.PrivateKey, []byte) {
	t.Helper()

	private, err := curve.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}

	public, err := x509.MarshalPKIXPublicKey(private.PublicKey())
	if err != nil {
		t.Fatal(err)
	}

	return private, public
}

// The peer must derive the same secret from the public key KMS hands out.
func TestKMS_DeriveSharedSecret(t *testing.T) {
	client := newKMSClient(t)
	ctx := t.Context()

	for _, tc := range []struct {
		spec  types.KeySpec
		curve ecdh.Curve
	}{
		{types.KeySpecEccNistP256, ecdh.P256()},
		{types.KeySpecEccNistP384, ecdh.P384()},
		{types.KeySpecEccNistP521, ecdh.P521()},
	} {
		keyID := createKMSTestKey(t, client, &kms.CreateKeyInput{
			Description: aws.String(t.Name()),
			KeySpec:     tc.spec,
			KeyUsage:    types.KeyUsageTypeKeyAgreement,
		})
		peer, peerPublic := kmsECDHPeer(t, tc.curve)

		derived, err := client.DeriveSharedSecret(ctx, &kms.DeriveSharedSecretInput{
			KeyId:                 aws.String(keyID),
			KeyAgreementAlgorithm: types.KeyAgreementAlgorithmSpecEcdh,
			PublicKey:             peerPublic,
		})
		if err != nil {
			t.Fatal(err)
		}

		public, err := client.GetPublicKey(ctx, &kms.GetPublicKeyInput{KeyId: aws.String(keyID)})
		if err != nil {
			t.Fatal(err)
		}

		parsed, err := x509.ParsePKIXPublicKey(public.PublicKey)
		if err != nil {
			t.Fatal(err)
		}

		ecdsaPublic, ok := parsed.(*ecdsa.PublicKey)
		if !ok {
			t.Fatalf("public key is %T", parsed)
		}

		own, err := ecdsaPublic.ECDH()
		if err != nil {
			t.Fatal(err)
		}

		want, err := peer.ECDH(own)
		if err != nil {
			t.Fatal(err)
		}

		if !bytes.Equal(derived.SharedSecret, want) {
			t.Errorf("%s: shared secret = %x, want %x", tc.spec, derived.SharedSecret, want)
		}

		ecdhOnly := []types.KeyAgreementAlgorithmSpec{types.KeyAgreementAlgorithmSpecEcdh}
		if described := describeKMSKey(t, client, keyID).KeyAgreementAlgorithms; !slices.Equal(described, ecdhOnly) {
			t.Errorf("%s: DescribeKey KeyAgreementAlgorithms = %v", tc.spec, described)
		}

		if !slices.Equal(public.KeyAgreementAlgorithms, ecdhOnly) {
			t.Errorf("%s: GetPublicKey KeyAgreementAlgorithms = %v", tc.spec, public.KeyAgreementAlgorithms)
		}
	}
}

func TestKMS_DeriveSharedSecretErrors(t *testing.T) {
	client := newKMSClient(t)
	ctx := t.Context()
	keyID := createKMSTestKey(t, client, &kms.CreateKeyInput{
		Description: aws.String(t.Name()),
		KeySpec:     types.KeySpecEccNistP256,
		KeyUsage:    types.KeyUsageTypeKeyAgreement,
	})
	signing := createKMSTestKey(t, client, &kms.CreateKeyInput{
		Description: aws.String(t.Name()),
		KeySpec:     types.KeySpecEccNistP256,
		KeyUsage:    types.KeyUsageTypeSignVerify,
	})
	_, peer := kmsECDHPeer(t, ecdh.P256())
	_, otherCurve := kmsECDHPeer(t, ecdh.P384())
	_, rsaPublic := createKMSRSAKey(t, client)

	derive := func(keyID string, public []byte, algorithm types.KeyAgreementAlgorithmSpec, dryRun bool) *kmsErrorOutcome {
		_, err := client.DeriveSharedSecret(ctx, &kms.DeriveSharedSecretInput{
			KeyId:                 aws.String(keyID),
			KeyAgreementAlgorithm: algorithm,
			PublicKey:             public,
			DryRun:                aws.Bool(dryRun),
		})

		return kmsErrorOf(t, err)
	}
	ecdhAlgorithm := types.KeyAgreementAlgorithmSpecEcdh

	golden.New(t).Assert(t.Name(), map[string]*kmsErrorOutcome{
		"signing_key":       derive(signing, peer, ecdhAlgorithm, false),
		"other_curve":       derive(keyID, otherCurve, ecdhAlgorithm, false),
		"rsa_public_key":    derive(keyID, rsaPublic, ecdhAlgorithm, false),
		"not_a_public_key":  derive(keyID, []byte("not a key"), ecdhAlgorithm, false),
		"unknown_algorithm": derive(keyID, peer, "DH", false),
		"dry_run":           derive(keyID, peer, ecdhAlgorithm, true),
	})
}
