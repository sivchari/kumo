//go:build integration

package integration

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/sha512"
	"hash"
	"slices"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/kms"
	"github.com/aws/aws-sdk-go-v2/service/kms/types"
	"github.com/sivchari/golden"
)

// The MACs of a key whose bytes the caller supplied can be computed outside KMS.
func TestKMS_MAC(t *testing.T) {
	c := newKMSImportClient(t)
	message := []byte("message to authenticate")

	for _, tc := range []struct {
		spec      types.KeySpec
		algorithm types.MacAlgorithmSpec
		hash      func() hash.Hash
		keyBytes  int
	}{
		{types.KeySpecHmac224, types.MacAlgorithmSpecHmacSha224, sha256.New224, 28},
		{types.KeySpecHmac256, types.MacAlgorithmSpecHmacSha256, sha256.New, 32},
		{types.KeySpecHmac384, types.MacAlgorithmSpecHmacSha384, sha512.New384, 48},
		{types.KeySpecHmac512, types.MacAlgorithmSpecHmacSha512, sha512.New, 64},
	} {
		keyID := c.createExternalKey(&kms.CreateKeyInput{
			Description: aws.String(t.Name()),
			KeySpec:     tc.spec,
			KeyUsage:    types.KeyUsageTypeGenerateVerifyMac,
		})
		material := kmsRandomBytes(t, tc.keyBytes)
		c.importMaterial(keyID, material)

		expected := hmac.New(tc.hash, material)
		expected.Write(message)
		want := expected.Sum(nil)

		generated, err := c.client.GenerateMac(c.ctx, &kms.GenerateMacInput{KeyId: aws.String(keyID), Message: message, MacAlgorithm: tc.algorithm})
		if err != nil {
			t.Fatal(err)
		}

		if !bytes.Equal(generated.Mac, want) {
			t.Errorf("GenerateMac %s = %x, want %x", tc.algorithm, generated.Mac, want)
		}

		verified, err := c.client.VerifyMac(c.ctx, &kms.VerifyMacInput{KeyId: aws.String(keyID), Message: message, Mac: want, MacAlgorithm: tc.algorithm})
		if err != nil {
			t.Fatal(err)
		}

		if !verified.MacValid {
			t.Errorf("VerifyMac %s reports the MAC invalid", tc.algorithm)
		}

		if got := c.describe(keyID).KeyMetadata.MacAlgorithms; !slices.Equal(got, []types.MacAlgorithmSpec{tc.algorithm}) {
			t.Errorf("MacAlgorithms of %s = %v", tc.spec, got)
		}
	}
}

func TestKMS_MACErrors(t *testing.T) {
	client := newKMSClient(t)
	ctx := t.Context()
	keyID := createKMSTestKey(t, client, &kms.CreateKeyInput{
		Description: aws.String(t.Name()),
		KeySpec:     types.KeySpecHmac256,
		KeyUsage:    types.KeyUsageTypeGenerateVerifyMac,
	})
	symmetric := createKMSTestKey(t, client, &kms.CreateKeyInput{Description: aws.String(t.Name())})
	message := []byte("message")

	generated, err := client.GenerateMac(ctx, &kms.GenerateMacInput{KeyId: aws.String(keyID), Message: message, MacAlgorithm: types.MacAlgorithmSpecHmacSha256})
	if err != nil {
		t.Fatal(err)
	}

	generate := func(input *kms.GenerateMacInput) *kmsErrorOutcome {
		_, err := client.GenerateMac(ctx, input)

		return kmsErrorOf(t, err)
	}
	verify := func(message, mac []byte) *kmsErrorOutcome {
		_, err := client.VerifyMac(ctx, &kms.VerifyMacInput{KeyId: aws.String(keyID), Message: message, Mac: mac, MacAlgorithm: types.MacAlgorithmSpecHmacSha256})

		return kmsErrorOf(t, err)
	}
	altered := bytes.Clone(generated.Mac)
	altered[0] ^= 0xff

	outcomes := map[string]*kmsErrorOutcome{
		"altered_mac":       verify(message, altered),
		"altered_message":   verify([]byte("Message"), generated.Mac),
		"other_algorithm":   generate(&kms.GenerateMacInput{KeyId: aws.String(keyID), Message: message, MacAlgorithm: types.MacAlgorithmSpecHmacSha512}),
		"unknown_algorithm": generate(&kms.GenerateMacInput{KeyId: aws.String(keyID), Message: message, MacAlgorithm: "HMAC_MD5"}),
		"not_an_hmac_key":   generate(&kms.GenerateMacInput{KeyId: aws.String(symmetric), Message: message, MacAlgorithm: types.MacAlgorithmSpecHmacSha256}),
		"message_too_long":  generate(&kms.GenerateMacInput{KeyId: aws.String(keyID), Message: make([]byte, 4097), MacAlgorithm: types.MacAlgorithmSpecHmacSha256}),
		"dry_run":           generate(&kms.GenerateMacInput{KeyId: aws.String(keyID), Message: message, MacAlgorithm: types.MacAlgorithmSpecHmacSha256, DryRun: aws.Bool(true)}),
	}

	if _, err := client.DisableKey(ctx, &kms.DisableKeyInput{KeyId: aws.String(keyID)}); err != nil {
		t.Fatal(err)
	}

	outcomes["disabled"] = verify(message, generated.Mac)

	golden.New(t).Assert(t.Name(), outcomes)
}
