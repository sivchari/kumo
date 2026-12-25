//go:build integration

package integration

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/kms"
	"github.com/aws/aws-sdk-go-v2/service/kms/types"
	"github.com/aws/smithy-go"
	"github.com/sivchari/golden"
)

func newKMSClient(t *testing.T) *kms.Client {
	t.Helper()

	return kms.NewFromConfig(awsConfig(t), func(o *kms.Options) {
		o.BaseEndpoint = aws.String(testEndpoint())
	})
}

func TestKMS_CreateAndDescribeKey(t *testing.T) {
	client := newKMSClient(t)
	ctx := t.Context()

	// Create key.
	createOutput, err := client.CreateKey(ctx, &kms.CreateKeyInput{
		Description: aws.String("Test key"),
		KeyUsage:    types.KeyUsageTypeEncryptDecrypt,
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata", "KeyId", "Arn", "CreationDate", "CurrentKeyMaterialId")).Assert(t.Name()+"_create", createOutput)

	keyID := *createOutput.KeyMetadata.KeyId

	// Describe key.
	describeOutput, err := client.DescribeKey(ctx, &kms.DescribeKeyInput{
		KeyId: aws.String(keyID),
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata", "KeyId", "Arn", "CreationDate", "CurrentKeyMaterialId")).Assert(t.Name()+"_describe", describeOutput)
}

func TestKMS_ListKeys(t *testing.T) {
	client := newKMSClient(t)
	ctx := t.Context()

	// Create a key first.
	createOutput, err := client.CreateKey(ctx, &kms.CreateKeyInput{
		Description: aws.String("Test list key"),
	})
	if err != nil {
		t.Fatal(err)
	}

	keyID := *createOutput.KeyMetadata.KeyId

	// List keys. Other tests leave keys behind, so request the KMS maximum
	// to keep the lookup independent of test order.
	listOutput, err := client.ListKeys(ctx, &kms.ListKeysInput{
		Limit: aws.Int32(1000),
	})
	if err != nil {
		t.Fatal(err)
	}

	// Find our key.
	found := false
	for _, key := range listOutput.Keys {
		if *key.KeyId == keyID {
			found = true

			break
		}
	}

	if !found {
		t.Errorf("created key %s not found in list", keyID)
	}
}

func TestKMS_EnableDisableKey(t *testing.T) {
	client := newKMSClient(t)
	ctx := t.Context()

	// Create key.
	createOutput, err := client.CreateKey(ctx, &kms.CreateKeyInput{
		Description: aws.String("Test enable/disable key"),
	})
	if err != nil {
		t.Fatal(err)
	}

	keyID := *createOutput.KeyMetadata.KeyId

	// Disable key.
	_, err = client.DisableKey(ctx, &kms.DisableKeyInput{
		KeyId: aws.String(keyID),
	})
	if err != nil {
		t.Fatal(err)
	}

	// Verify disabled.
	describeAfterDisable, err := client.DescribeKey(ctx, &kms.DescribeKeyInput{
		KeyId: aws.String(keyID),
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata", "KeyId", "Arn", "CreationDate", "CurrentKeyMaterialId")).Assert(t.Name()+"_disabled", describeAfterDisable)

	// Enable key.
	_, err = client.EnableKey(ctx, &kms.EnableKeyInput{
		KeyId: aws.String(keyID),
	})
	if err != nil {
		t.Fatal(err)
	}

	// Verify enabled.
	describeAfterEnable, err := client.DescribeKey(ctx, &kms.DescribeKeyInput{
		KeyId: aws.String(keyID),
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata", "KeyId", "Arn", "CreationDate", "CurrentKeyMaterialId")).Assert(t.Name()+"_enabled", describeAfterEnable)
}

func TestKMS_ScheduleKeyDeletion(t *testing.T) {
	client := newKMSClient(t)
	ctx := t.Context()

	// Create key.
	createOutput, err := client.CreateKey(ctx, &kms.CreateKeyInput{
		Description: aws.String("Test deletion key"),
	})
	if err != nil {
		t.Fatal(err)
	}

	keyID := *createOutput.KeyMetadata.KeyId

	// Schedule deletion.
	deleteOutput, err := client.ScheduleKeyDeletion(ctx, &kms.ScheduleKeyDeletionInput{
		KeyId:               aws.String(keyID),
		PendingWindowInDays: aws.Int32(7),
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata", "KeyId", "DeletionDate")).Assert(t.Name()+"_schedule", deleteOutput)

	// Verify pending deletion.
	describeOutput, err := client.DescribeKey(ctx, &kms.DescribeKeyInput{
		KeyId: aws.String(keyID),
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata", "KeyId", "Arn", "CreationDate", "DeletionDate", "CurrentKeyMaterialId")).Assert(t.Name()+"_describe", describeOutput)
}

func TestKMS_EncryptDecrypt(t *testing.T) {
	client := newKMSClient(t)
	ctx := t.Context()

	// Create key.
	createOutput, err := client.CreateKey(ctx, &kms.CreateKeyInput{
		Description: aws.String("Test encrypt/decrypt key"),
		KeyUsage:    types.KeyUsageTypeEncryptDecrypt,
	})
	if err != nil {
		t.Fatal(err)
	}

	keyID := *createOutput.KeyMetadata.KeyId
	plaintext := []byte("Hello, KMS!")

	// Encrypt.
	encryptOutput, err := client.Encrypt(ctx, &kms.EncryptInput{
		KeyId:     aws.String(keyID),
		Plaintext: plaintext,
	})
	if err != nil {
		t.Fatal(err)
	}

	if len(encryptOutput.CiphertextBlob) == 0 {
		t.Fatal("ciphertext is empty")
	}

	// Decrypt.
	decryptOutput, err := client.Decrypt(ctx, &kms.DecryptInput{
		CiphertextBlob: encryptOutput.CiphertextBlob,
	})
	if err != nil {
		t.Fatal(err)
	}

	if string(decryptOutput.Plaintext) != string(plaintext) {
		t.Errorf("plaintext mismatch: got %s, want %s", decryptOutput.Plaintext, plaintext)
	}
}

func TestKMS_GenerateDataKey(t *testing.T) {
	client := newKMSClient(t)
	ctx := t.Context()

	// Create key.
	createOutput, err := client.CreateKey(ctx, &kms.CreateKeyInput{
		Description: aws.String("Test generate data key"),
		KeyUsage:    types.KeyUsageTypeEncryptDecrypt,
	})
	if err != nil {
		t.Fatal(err)
	}

	keyID := *createOutput.KeyMetadata.KeyId

	// Generate data key.
	dataKeyOutput, err := client.GenerateDataKey(ctx, &kms.GenerateDataKeyInput{
		KeyId:   aws.String(keyID),
		KeySpec: types.DataKeySpecAes256,
	})
	if err != nil {
		t.Fatal(err)
	}

	if len(dataKeyOutput.Plaintext) == 0 {
		t.Fatal("plaintext data key is empty")
	}

	if len(dataKeyOutput.CiphertextBlob) == 0 {
		t.Fatal("ciphertext data key is empty")
	}

	if len(dataKeyOutput.Plaintext) != 32 {
		t.Errorf("plaintext data key should be 32 bytes, got %d", len(dataKeyOutput.Plaintext))
	}

	// Verify we can decrypt the ciphertext blob.
	decryptOutput, err := client.Decrypt(ctx, &kms.DecryptInput{
		CiphertextBlob: dataKeyOutput.CiphertextBlob,
	})
	if err != nil {
		t.Fatal(err)
	}

	if string(decryptOutput.Plaintext) != string(dataKeyOutput.Plaintext) {
		t.Error("decrypted data key does not match original plaintext")
	}
}

func TestKMS_CreateAndDeleteAlias(t *testing.T) {
	client := newKMSClient(t)
	ctx := t.Context()

	// Create key.
	createOutput, err := client.CreateKey(ctx, &kms.CreateKeyInput{
		Description: aws.String("Test alias key"),
	})
	if err != nil {
		t.Fatal(err)
	}

	keyID := *createOutput.KeyMetadata.KeyId
	aliasName := "alias/test-alias"

	// Create alias.
	_, err = client.CreateAlias(ctx, &kms.CreateAliasInput{
		AliasName:   aws.String(aliasName),
		TargetKeyId: aws.String(keyID),
	})
	if err != nil {
		t.Fatal(err)
	}

	// List aliases.
	listOutput, err := client.ListAliases(ctx, &kms.ListAliasesInput{
		KeyId: aws.String(keyID),
	})
	if err != nil {
		t.Fatal(err)
	}

	found := false
	for _, alias := range listOutput.Aliases {
		if *alias.AliasName == aliasName {
			found = true

			break
		}
	}

	if !found {
		t.Errorf("alias %s not found in list", aliasName)
	}

	// Delete alias.
	_, err = client.DeleteAlias(ctx, &kms.DeleteAliasInput{
		AliasName: aws.String(aliasName),
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestKMS_KeyNotFound(t *testing.T) {
	client := newKMSClient(t)
	ctx := t.Context()

	// Try to describe a non-existent key.
	_, err := client.DescribeKey(ctx, &kms.DescribeKeyInput{
		KeyId: aws.String("non-existent-key-id"),
	})
	if err == nil {
		t.Fatal("expected error for non-existent key")
	}
}

func TestKMS_EncryptWithAlias(t *testing.T) {
	client := newKMSClient(t)
	ctx := t.Context()

	// Create key.
	createOutput, err := client.CreateKey(ctx, &kms.CreateKeyInput{
		Description: aws.String("Test encrypt with alias"),
		KeyUsage:    types.KeyUsageTypeEncryptDecrypt,
	})
	if err != nil {
		t.Fatal(err)
	}

	keyID := *createOutput.KeyMetadata.KeyId
	aliasName := "alias/test-encrypt-alias"

	// Create alias.
	_, err = client.CreateAlias(ctx, &kms.CreateAliasInput{
		AliasName:   aws.String(aliasName),
		TargetKeyId: aws.String(keyID),
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteAlias(context.Background(), &kms.DeleteAliasInput{
			AliasName: aws.String(aliasName),
		})
	})

	plaintext := []byte("Hello via alias!")

	// Encrypt using alias.
	encryptOutput, err := client.Encrypt(ctx, &kms.EncryptInput{
		KeyId:     aws.String(aliasName),
		Plaintext: plaintext,
	})
	if err != nil {
		t.Fatal(err)
	}

	// Decrypt.
	decryptOutput, err := client.Decrypt(ctx, &kms.DecryptInput{
		CiphertextBlob: encryptOutput.CiphertextBlob,
	})
	if err != nil {
		t.Fatal(err)
	}

	if string(decryptOutput.Plaintext) != string(plaintext) {
		t.Errorf("plaintext mismatch: got %s, want %s", decryptOutput.Plaintext, plaintext)
	}
}

func TestKMS_KeyPolicy(t *testing.T) {
	client := newKMSClient(t)
	ctx := t.Context()

	customPolicy := `{"Version":"2012-10-17","Statement":[{"Sid":"Custom","Effect":"Allow","Principal":{"AWS":"*"},"Action":"kms:*","Resource":"*"}]}`

	createOutput, err := client.CreateKey(ctx, &kms.CreateKeyInput{
		Description: aws.String("test-key-policy"),
		Policy:      aws.String(customPolicy),
	})
	if err != nil {
		t.Fatal(err)
	}

	keyID := *createOutput.KeyMetadata.KeyId

	t.Cleanup(func() {
		_, _ = client.ScheduleKeyDeletion(context.Background(), &kms.ScheduleKeyDeletionInput{
			KeyId:               aws.String(keyID),
			PendingWindowInDays: aws.Int32(7),
		})
	})

	// GetKeyPolicy should return the custom policy.
	getOutput, err := client.GetKeyPolicy(ctx, &kms.GetKeyPolicyInput{
		KeyId: aws.String(keyID),
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_get", getOutput)

	// PutKeyPolicy with a new policy.
	newPolicy := `{"Version":"2012-10-17","Statement":[{"Sid":"Updated","Effect":"Allow","Principal":{"AWS":"*"},"Action":"kms:Encrypt","Resource":"*"}]}`
	_, err = client.PutKeyPolicy(ctx, &kms.PutKeyPolicyInput{
		KeyId:  aws.String(keyID),
		Policy: aws.String(newPolicy),
	})
	if err != nil {
		t.Fatal(err)
	}

	// GetKeyPolicy should return the updated policy.
	getOutput2, err := client.GetKeyPolicy(ctx, &kms.GetKeyPolicyInput{
		KeyId: aws.String(keyID),
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_updated", getOutput2)

	// ListKeyPolicies should always return ["default"].
	listOutput, err := client.ListKeyPolicies(ctx, &kms.ListKeyPoliciesInput{
		KeyId: aws.String(keyID),
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_list", listOutput)
}

func TestKMS_SignVerify(t *testing.T) {
	client := newKMSClient(t)
	ctx := t.Context()

	// Create an RSA asymmetric signing key.
	createOutput, err := client.CreateKey(ctx, &kms.CreateKeyInput{
		Description: aws.String("Test RSA signing key"),
		KeyUsage:    types.KeyUsageTypeSignVerify,
		KeySpec:     types.KeySpecRsa2048,
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata", "KeyId", "Arn", "CreationDate", "CurrentKeyMaterialId")).Assert(t.Name()+"_create", createOutput)

	keyID := *createOutput.KeyMetadata.KeyId

	t.Cleanup(func() {
		_, _ = client.ScheduleKeyDeletion(context.Background(), &kms.ScheduleKeyDeletionInput{
			KeyId:               aws.String(keyID),
			PendingWindowInDays: aws.Int32(7),
		})
	})

	message := []byte("CloudFront signed cookie payload")

	// Sign the message.
	signOutput, err := client.Sign(ctx, &kms.SignInput{
		KeyId:            aws.String(keyID),
		Message:          message,
		SigningAlgorithm: types.SigningAlgorithmSpecRsassaPkcs1V15Sha256,
	})
	if err != nil {
		t.Fatal(err)
	}

	if len(signOutput.Signature) == 0 {
		t.Fatal("signature is empty")
	}

	// Verify the signature.
	verifyOutput, err := client.Verify(ctx, &kms.VerifyInput{
		KeyId:            aws.String(keyID),
		Message:          message,
		Signature:        signOutput.Signature,
		SigningAlgorithm: types.SigningAlgorithmSpecRsassaPkcs1V15Sha256,
	})
	if err != nil {
		t.Fatal(err)
	}

	if !verifyOutput.SignatureValid {
		t.Error("expected signature to be valid")
	}

	// Verifying a tampered message must fail.
	_, err = client.Verify(ctx, &kms.VerifyInput{
		KeyId:            aws.String(keyID),
		Message:          []byte("tampered payload"),
		Signature:        signOutput.Signature,
		SigningAlgorithm: types.SigningAlgorithmSpecRsassaPkcs1V15Sha256,
	})
	if err == nil {
		t.Error("expected verification of tampered message to fail")
	}
}

func TestKMS_SignVerifyECC(t *testing.T) {
	client := newKMSClient(t)
	ctx := t.Context()

	createOutput, err := client.CreateKey(ctx, &kms.CreateKeyInput{
		Description: aws.String("Test ECC signing key"),
		KeyUsage:    types.KeyUsageTypeSignVerify,
		KeySpec:     types.KeySpecEccNistP256,
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata", "KeyId", "Arn", "CreationDate", "CurrentKeyMaterialId")).Assert(t.Name()+"_create", createOutput)

	keyID := *createOutput.KeyMetadata.KeyId

	t.Cleanup(func() {
		_, _ = client.ScheduleKeyDeletion(context.Background(), &kms.ScheduleKeyDeletionInput{
			KeyId:               aws.String(keyID),
			PendingWindowInDays: aws.Int32(7),
		})
	})

	message := []byte("hello ecc")

	signOutput, err := client.Sign(ctx, &kms.SignInput{
		KeyId:            aws.String(keyID),
		Message:          message,
		SigningAlgorithm: types.SigningAlgorithmSpecEcdsaSha256,
	})
	if err != nil {
		t.Fatal(err)
	}

	verifyOutput, err := client.Verify(ctx, &kms.VerifyInput{
		KeyId:            aws.String(keyID),
		Message:          message,
		Signature:        signOutput.Signature,
		SigningAlgorithm: types.SigningAlgorithmSpecEcdsaSha256,
	})
	if err != nil {
		t.Fatal(err)
	}

	if !verifyOutput.SignatureValid {
		t.Error("expected signature to be valid")
	}
}

func TestKMS_GetPublicKey(t *testing.T) {
	client := newKMSClient(t)
	ctx := t.Context()

	createOutput, err := client.CreateKey(ctx, &kms.CreateKeyInput{
		Description: aws.String("Test get public key"),
		KeyUsage:    types.KeyUsageTypeSignVerify,
		KeySpec:     types.KeySpecRsa2048,
	})
	if err != nil {
		t.Fatal(err)
	}

	keyID := *createOutput.KeyMetadata.KeyId

	t.Cleanup(func() {
		_, _ = client.ScheduleKeyDeletion(context.Background(), &kms.ScheduleKeyDeletionInput{
			KeyId:               aws.String(keyID),
			PendingWindowInDays: aws.Int32(7),
		})
	})

	pubOutput, err := client.GetPublicKey(ctx, &kms.GetPublicKeyInput{
		KeyId: aws.String(keyID),
	})
	if err != nil {
		t.Fatal(err)
	}

	if len(pubOutput.PublicKey) == 0 {
		t.Fatal("public key is empty")
	}

	// The returned public key must be a parseable DER SubjectPublicKeyInfo and
	// must verify a signature produced by the same key (offline verification).
	pubKey, err := x509.ParsePKIXPublicKey(pubOutput.PublicKey)
	if err != nil {
		t.Fatalf("failed to parse public key: %v", err)
	}

	rsaPub, ok := pubKey.(*rsa.PublicKey)
	if !ok {
		t.Fatalf("expected RSA public key, got %T", pubKey)
	}

	message := []byte("offline verification")
	signOutput, err := client.Sign(ctx, &kms.SignInput{
		KeyId:            aws.String(keyID),
		Message:          message,
		SigningAlgorithm: types.SigningAlgorithmSpecRsassaPkcs1V15Sha256,
	})
	if err != nil {
		t.Fatal(err)
	}

	digest := sha256.Sum256(message)
	if err := rsa.VerifyPKCS1v15(rsaPub, crypto.SHA256, digest[:], signOutput.Signature); err != nil {
		t.Errorf("offline verification failed: %v", err)
	}

	// PublicKey and key identifiers are dynamic; assert the stable shape only.
	golden.New(t, golden.WithIgnoreFields("ResultMetadata", "KeyId", "PublicKey")).Assert(t.Name(), pubOutput)
}

func TestKMS_TagOperations(t *testing.T) {
	client := newKMSClient(t)
	ctx := t.Context()

	// Create a key with initial tags.
	createOutput, err := client.CreateKey(ctx, &kms.CreateKeyInput{
		Description: aws.String("test-tag-operations"),
		Tags: []types.Tag{
			{TagKey: aws.String("Env"), TagValue: aws.String("test")},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	keyID := *createOutput.KeyMetadata.KeyId

	t.Cleanup(func() {
		_, _ = client.ScheduleKeyDeletion(context.Background(), &kms.ScheduleKeyDeletionInput{
			KeyId:               aws.String(keyID),
			PendingWindowInDays: aws.Int32(7),
		})
	})

	// ListResourceTags should return the initial tag.
	listOutput, err := client.ListResourceTags(ctx, &kms.ListResourceTagsInput{
		KeyId: aws.String(keyID),
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_initial", listOutput)

	// TagResource adds more tags.
	_, err = client.TagResource(ctx, &kms.TagResourceInput{
		KeyId: aws.String(keyID),
		Tags: []types.Tag{
			{TagKey: aws.String("Team"), TagValue: aws.String("platform")},
			{TagKey: aws.String("Project"), TagValue: aws.String("kumo")},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	// ListResourceTags should now return 3 tags.
	listOutput2, err := client.ListResourceTags(ctx, &kms.ListResourceTagsInput{
		KeyId: aws.String(keyID),
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("ResultMetadata", "Tags")).Assert(t.Name()+"_after_tag", listOutput2)

	// Verify that all 3 tags are present.
	if len(listOutput2.Tags) != 3 {
		t.Errorf("expected 3 tags, got %d", len(listOutput2.Tags))
	}

	// UntagResource removes one tag.
	_, err = client.UntagResource(ctx, &kms.UntagResourceInput{
		KeyId:   aws.String(keyID),
		TagKeys: []string{"Team"},
	})
	if err != nil {
		t.Fatal(err)
	}

	// ListResourceTags should now return 2 tags.
	listOutput3, err := client.ListResourceTags(ctx, &kms.ListResourceTagsInput{
		KeyId: aws.String(keyID),
	})
	if err != nil {
		t.Fatal(err)
	}
	golden.New(t, golden.WithIgnoreFields("ResultMetadata", "Tags")).Assert(t.Name()+"_after_untag", listOutput3)

	// Verify that 2 tags remain.
	if len(listOutput3.Tags) != 2 {
		t.Errorf("expected 2 tags, got %d", len(listOutput3.Tags))
	}
}

// kmsErrorOutcome is the code and message of a failed KMS call, recorded in
// goldens.
type kmsErrorOutcome struct {
	Code    string
	Message string
}

// kmsARNPattern matches key and alias ARNs, whose key IDs and region differ
// between runs.
var kmsARNPattern = regexp.MustCompile(`arn:aws:kms:[^:]+:[^:]+:(key/[0-9a-f-]{36}|alias/)`)

// kmsErrorOf returns the code and normalized message of err, which must be a
// KMS API error.
func kmsErrorOf(t *testing.T, err error) *kmsErrorOutcome {
	t.Helper()

	var apiErr smithy.APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("expected an API error, got %v", err)
	}

	message := kmsARNPattern.ReplaceAllStringFunc(apiErr.ErrorMessage(), func(m string) string {
		if strings.HasSuffix(m, "alias/") {
			return "<ALIAS_ARN_PREFIX>alias/"
		}

		return "<KEY_ARN>"
	})

	return &kmsErrorOutcome{Code: apiErr.ErrorCode(), Message: message}
}

// kmsMissingKeyID is a well-formed key ID that no test creates.
const kmsMissingKeyID = "00000000-0000-0000-0000-000000000000"

// createKMSTestKey creates a key and schedules its deletion when the test ends.
func createKMSTestKey(t *testing.T, client *kms.Client, input *kms.CreateKeyInput) string {
	t.Helper()

	out, err := client.CreateKey(t.Context(), input)
	if err != nil {
		t.Fatal(err)
	}

	keyID := aws.ToString(out.KeyMetadata.KeyId)

	t.Cleanup(func() {
		_, _ = client.ScheduleKeyDeletion(context.Background(), &kms.ScheduleKeyDeletionInput{
			KeyId:               aws.String(keyID),
			PendingWindowInDays: aws.Int32(7),
		})
	})

	return keyID
}

func TestKMS_KeyRotation(t *testing.T) {
	client := newKMSClient(t)
	ctx := t.Context()

	keyID := createKMSTestKey(t, client, &kms.CreateKeyInput{Description: aws.String("Test key rotation")})
	ignore := golden.WithIgnoreFields("ResultMetadata", "KeyId", "NextRotationDate")

	status, err := client.GetKeyRotationStatus(ctx, &kms.GetKeyRotationStatusInput{KeyId: aws.String(keyID)})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, ignore).Assert(t.Name()+"_initial", status)

	// Enabling without a period selects the 365 day default.
	if _, err := client.EnableKeyRotation(ctx, &kms.EnableKeyRotationInput{KeyId: aws.String(keyID)}); err != nil {
		t.Fatal(err)
	}

	status, err = client.GetKeyRotationStatus(ctx, &kms.GetKeyRotationStatusInput{KeyId: aws.String(keyID)})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, ignore).Assert(t.Name()+"_enabled_default", status)

	if got := aws.ToString(status.KeyId); got != keyID {
		t.Errorf("KeyId = %q, want %q", got, keyID)
	}

	// Enabling again with a custom period replaces the period.
	if _, err := client.EnableKeyRotation(ctx, &kms.EnableKeyRotationInput{
		KeyId:                aws.String(keyID),
		RotationPeriodInDays: aws.Int32(90),
	}); err != nil {
		t.Fatal(err)
	}

	status, err = client.GetKeyRotationStatus(ctx, &kms.GetKeyRotationStatusInput{KeyId: aws.String(keyID)})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, ignore).Assert(t.Name()+"_enabled_custom", status)

	if status.NextRotationDate == nil {
		t.Fatal("NextRotationDate is missing while rotation is enabled")
	}

	if until := time.Until(*status.NextRotationDate); until < 89*24*time.Hour || until > 91*24*time.Hour {
		t.Errorf("NextRotationDate is %v away, want about 90 days", until)
	}

	// Disabling clears the status and the period.
	if _, err := client.DisableKeyRotation(ctx, &kms.DisableKeyRotationInput{KeyId: aws.String(keyID)}); err != nil {
		t.Fatal(err)
	}

	status, err = client.GetKeyRotationStatus(ctx, &kms.GetKeyRotationStatusInput{KeyId: aws.String(keyID)})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, ignore).Assert(t.Name()+"_disabled", status)
}

func TestKMS_KeyRotationErrors(t *testing.T) {
	client := newKMSClient(t)
	ctx := t.Context()

	symmetric := createKMSTestKey(t, client, &kms.CreateKeyInput{Description: aws.String("Rotation errors symmetric")})
	disabled := createKMSTestKey(t, client, &kms.CreateKeyInput{Description: aws.String("Rotation errors disabled")})
	pending := createKMSTestKey(t, client, &kms.CreateKeyInput{Description: aws.String("Rotation errors pending deletion")})
	asymmetric := createKMSTestKey(t, client, &kms.CreateKeyInput{
		Description: aws.String("Rotation errors asymmetric"),
		KeyUsage:    types.KeyUsageTypeSignVerify,
		KeySpec:     types.KeySpecEccNistP256,
	})

	if _, err := client.DisableKey(ctx, &kms.DisableKeyInput{KeyId: aws.String(disabled)}); err != nil {
		t.Fatal(err)
	}

	if _, err := client.ScheduleKeyDeletion(ctx, &kms.ScheduleKeyDeletionInput{
		KeyId:               aws.String(pending),
		PendingWindowInDays: aws.Int32(7),
	}); err != nil {
		t.Fatal(err)
	}

	enable := func(keyID string, period *int32) func() error {
		return func() error {
			_, err := client.EnableKeyRotation(ctx, &kms.EnableKeyRotationInput{KeyId: aws.String(keyID), RotationPeriodInDays: period})
			if err != nil {
				return fmt.Errorf("EnableKeyRotation: %w", err)
			}

			return nil
		}
	}
	disable := func(keyID string) func() error {
		return func() error {
			_, err := client.DisableKeyRotation(ctx, &kms.DisableKeyRotationInput{KeyId: aws.String(keyID)})
			if err != nil {
				return fmt.Errorf("DisableKeyRotation: %w", err)
			}

			return nil
		}
	}
	status := func(keyID string) func() error {
		return func() error {
			_, err := client.GetKeyRotationStatus(ctx, &kms.GetKeyRotationStatusInput{KeyId: aws.String(keyID)})
			if err != nil {
				return fmt.Errorf("GetKeyRotationStatus: %w", err)
			}

			return nil
		}
	}

	cases := map[string]func() error{
		"enable_period_below_minimum":     enable(symmetric, aws.Int32(89)),
		"enable_period_above_maximum":     enable(symmetric, aws.Int32(2561)),
		"enable_not_found":                enable(kmsMissingKeyID, nil),
		"enable_disabled_key":             enable(disabled, nil),
		"enable_pending_deletion_key":     enable(pending, nil),
		"enable_asymmetric_key":           enable(asymmetric, nil),
		"disable_not_found":               disable(kmsMissingKeyID),
		"disable_disabled_key":            disable(disabled),
		"disable_pending_deletion_key":    disable(pending),
		"disable_asymmetric_key":          disable(asymmetric),
		"get_status_not_found":            status(kmsMissingKeyID),
		"get_status_asymmetric_key":       status(asymmetric),
		"get_status_pending_deletion_key": status(pending),
	}
	outcomes := make(map[string]*kmsErrorOutcome, len(cases))

	for name, call := range cases {
		err := call()
		if err == nil {
			t.Fatalf("%s: expected an error", name)
		}

		outcomes[name] = kmsErrorOf(t, err)
	}

	golden.New(t).Assert(t.Name(), outcomes)

	// A rejected request must leave rotation untouched.
	out, err := client.GetKeyRotationStatus(ctx, &kms.GetKeyRotationStatusInput{KeyId: aws.String(symmetric)})
	if err != nil {
		t.Fatal(err)
	}

	if out.KeyRotationEnabled {
		t.Error("rotation enabled after rejected EnableKeyRotation calls")
	}
}

func TestKMS_GenerateDataKeyWithoutPlaintext(t *testing.T) {
	client := newKMSClient(t)
	ctx := t.Context()

	keyID := createKMSTestKey(t, client, &kms.CreateKeyInput{Description: aws.String("Test data key without plaintext")})

	cases := []struct {
		name  string
		input *kms.GenerateDataKeyWithoutPlaintextInput
		size  int
	}{
		{"aes256", &kms.GenerateDataKeyWithoutPlaintextInput{KeyId: aws.String(keyID), KeySpec: types.DataKeySpecAes256}, 32},
		{"aes128", &kms.GenerateDataKeyWithoutPlaintextInput{KeyId: aws.String(keyID), KeySpec: types.DataKeySpecAes128}, 16},
		{"number_of_bytes", &kms.GenerateDataKeyWithoutPlaintextInput{KeyId: aws.String(keyID), NumberOfBytes: aws.Int32(64)}, 64},
	}

	for _, tc := range cases {
		out, err := client.GenerateDataKeyWithoutPlaintext(ctx, tc.input)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}

		golden.New(t, golden.WithIgnoreFields("ResultMetadata", "KeyId", "CiphertextBlob")).Assert(t.Name()+"_"+tc.name, out)

		if len(out.CiphertextBlob) == 0 {
			t.Fatalf("%s: ciphertext is empty", tc.name)
		}

		// The encrypted key decrypts to a key of the requested size.
		decrypted, err := client.Decrypt(ctx, &kms.DecryptInput{CiphertextBlob: out.CiphertextBlob})
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}

		if len(decrypted.Plaintext) != tc.size {
			t.Errorf("%s: data key is %d bytes, want %d", tc.name, len(decrypted.Plaintext), tc.size)
		}
	}
}

func TestKMS_GenerateDataKeyWithoutPlaintextErrors(t *testing.T) {
	client := newKMSClient(t)
	ctx := t.Context()

	symmetric := createKMSTestKey(t, client, &kms.CreateKeyInput{Description: aws.String("Data key errors symmetric")})
	disabled := createKMSTestKey(t, client, &kms.CreateKeyInput{Description: aws.String("Data key errors disabled")})
	signing := createKMSTestKey(t, client, &kms.CreateKeyInput{
		Description: aws.String("Data key errors signing"),
		KeyUsage:    types.KeyUsageTypeSignVerify,
		KeySpec:     types.KeySpecRsa2048,
	})
	rsaEncrypt := createKMSTestKey(t, client, &kms.CreateKeyInput{
		Description: aws.String("Data key errors RSA encryption"),
		KeyUsage:    types.KeyUsageTypeEncryptDecrypt,
		KeySpec:     types.KeySpecRsa2048,
	})

	if _, err := client.DisableKey(ctx, &kms.DisableKeyInput{KeyId: aws.String(disabled)}); err != nil {
		t.Fatal(err)
	}

	cases := map[string]*kms.GenerateDataKeyWithoutPlaintextInput{
		"not_found":                {KeyId: aws.String(kmsMissingKeyID), KeySpec: types.DataKeySpecAes256},
		"disabled_key":             {KeyId: aws.String(disabled), KeySpec: types.DataKeySpecAes256},
		"signing_key":              {KeyId: aws.String(signing), KeySpec: types.DataKeySpecAes256},
		"asymmetric_encryption":    {KeyId: aws.String(rsaEncrypt), KeySpec: types.DataKeySpecAes256},
		"neither_spec_nor_bytes":   {KeyId: aws.String(symmetric)},
		"both_spec_and_bytes":      {KeyId: aws.String(symmetric), KeySpec: types.DataKeySpecAes256, NumberOfBytes: aws.Int32(32)},
		"number_of_bytes_zero":     {KeyId: aws.String(symmetric), NumberOfBytes: aws.Int32(0)},
		"number_of_bytes_too_many": {KeyId: aws.String(symmetric), NumberOfBytes: aws.Int32(1025)},
		"invalid_key_spec":         {KeyId: aws.String(symmetric), KeySpec: types.DataKeySpec("AES_512")},
	}
	outcomes := make(map[string]*kmsErrorOutcome, len(cases))

	for name, input := range cases {
		_, err := client.GenerateDataKeyWithoutPlaintext(ctx, input)
		if err == nil {
			t.Fatalf("%s: expected an error", name)
		}

		outcomes[name] = kmsErrorOf(t, err)
	}

	golden.New(t).Assert(t.Name(), outcomes)
}

func TestKMS_GenerateRandom(t *testing.T) {
	client := newKMSClient(t)
	ctx := t.Context()

	out, err := client.GenerateRandom(ctx, &kms.GenerateRandomInput{NumberOfBytes: aws.Int32(32)})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata", "Plaintext")).Assert(t.Name()+"_32", out)

	if len(out.Plaintext) != 32 {
		t.Errorf("got %d bytes, want 32", len(out.Plaintext))
	}

	maxOut, err := client.GenerateRandom(ctx, &kms.GenerateRandomInput{NumberOfBytes: aws.Int32(1024)})
	if err != nil {
		t.Fatal(err)
	}

	if len(maxOut.Plaintext) != 1024 {
		t.Errorf("got %d bytes, want 1024", len(maxOut.Plaintext))
	}

	// Two draws must differ, otherwise the bytes are not random.
	again, err := client.GenerateRandom(ctx, &kms.GenerateRandomInput{NumberOfBytes: aws.Int32(32)})
	if err != nil {
		t.Fatal(err)
	}

	if bytes.Equal(out.Plaintext, again.Plaintext) {
		t.Error("two GenerateRandom calls returned identical bytes")
	}

	cases := map[string]*kms.GenerateRandomInput{
		"missing":  {},
		"zero":     {NumberOfBytes: aws.Int32(0)},
		"too_many": {NumberOfBytes: aws.Int32(1025)},
	}
	outcomes := make(map[string]*kmsErrorOutcome, len(cases))

	for name, input := range cases {
		_, err := client.GenerateRandom(ctx, input)
		if err == nil {
			t.Fatalf("%s: expected an error", name)
		}

		outcomes[name] = kmsErrorOf(t, err)
	}

	golden.New(t).Assert(t.Name()+"_errors", outcomes)
}

func TestKMS_UpdateKeyDescription(t *testing.T) {
	client := newKMSClient(t)
	ctx := t.Context()

	keyID := createKMSTestKey(t, client, &kms.CreateKeyInput{Description: aws.String("Before update")})
	ignore := golden.WithIgnoreFields("ResultMetadata", "KeyId", "Arn", "CreationDate", "CurrentKeyMaterialId")

	updateOut, err := client.UpdateKeyDescription(ctx, &kms.UpdateKeyDescriptionInput{
		KeyId:       aws.String(keyID),
		Description: aws.String("After update"),
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, ignore).Assert(t.Name()+"_update", updateOut)

	describeOut, err := client.DescribeKey(ctx, &kms.DescribeKeyInput{KeyId: aws.String(keyID)})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, ignore).Assert(t.Name()+"_described", describeOut)

	// An empty description is valid and clears the description.
	if _, err := client.UpdateKeyDescription(ctx, &kms.UpdateKeyDescriptionInput{
		KeyId:       aws.String(keyID),
		Description: aws.String(""),
	}); err != nil {
		t.Fatal(err)
	}

	describeOut, err = client.DescribeKey(ctx, &kms.DescribeKeyInput{KeyId: aws.String(keyID)})
	if err != nil {
		t.Fatal(err)
	}

	if got := aws.ToString(describeOut.KeyMetadata.Description); got != "" {
		t.Errorf("Description = %q, want empty", got)
	}

	// The 8192 limit counts characters, not bytes: 8192 three-byte runes fit.
	if _, err := client.UpdateKeyDescription(ctx, &kms.UpdateKeyDescriptionInput{
		KeyId:       aws.String(keyID),
		Description: aws.String(strings.Repeat("あ", 8192)),
	}); err != nil {
		t.Fatalf("update with 8192 multibyte characters: %v", err)
	}

	// A disabled key can still be updated.
	if _, err := client.DisableKey(ctx, &kms.DisableKeyInput{KeyId: aws.String(keyID)}); err != nil {
		t.Fatal(err)
	}

	if _, err := client.UpdateKeyDescription(ctx, &kms.UpdateKeyDescriptionInput{
		KeyId:       aws.String(keyID),
		Description: aws.String("Updated while disabled"),
	}); err != nil {
		t.Fatalf("update of a disabled key: %v", err)
	}
}

func TestKMS_UpdateKeyDescriptionErrors(t *testing.T) {
	client := newKMSClient(t)
	ctx := t.Context()

	keyID := createKMSTestKey(t, client, &kms.CreateKeyInput{Description: aws.String("Update description errors")})
	pending := createKMSTestKey(t, client, &kms.CreateKeyInput{Description: aws.String("Update description pending deletion")})

	if _, err := client.ScheduleKeyDeletion(ctx, &kms.ScheduleKeyDeletionInput{
		KeyId:               aws.String(pending),
		PendingWindowInDays: aws.Int32(7),
	}); err != nil {
		t.Fatal(err)
	}

	tooLong := strings.Repeat("a", 8193)
	tooLongMultibyte := strings.Repeat("あ", 8193)
	cases := map[string]*kms.UpdateKeyDescriptionInput{
		"not_found":          {KeyId: aws.String(kmsMissingKeyID), Description: aws.String("x")},
		"pending_deletion":   {KeyId: aws.String(pending), Description: aws.String("x")},
		"too_long":           {KeyId: aws.String(keyID), Description: aws.String(tooLong)},
		"too_long_multibyte": {KeyId: aws.String(keyID), Description: aws.String(tooLongMultibyte)},
	}
	outcomes := make(map[string]*kmsErrorOutcome, len(cases))

	for name, input := range cases {
		_, err := client.UpdateKeyDescription(ctx, input)
		if err == nil {
			t.Fatalf("%s: expected an error", name)
		}

		outcome := kmsErrorOf(t, err)
		// The message echoes the rejected description; record only its shape.
		outcome.Message = strings.ReplaceAll(outcome.Message, tooLong, "<DESCRIPTION>")
		outcome.Message = strings.ReplaceAll(outcome.Message, tooLongMultibyte, "<DESCRIPTION>")
		outcomes[name] = outcome
	}

	golden.New(t).Assert(t.Name(), outcomes)
}

func TestKMS_UpdateAlias(t *testing.T) {
	client := newKMSClient(t)
	ctx := t.Context()

	first := createKMSTestKey(t, client, &kms.CreateKeyInput{Description: aws.String("Update alias first")})
	second := createKMSTestKey(t, client, &kms.CreateKeyInput{Description: aws.String("Update alias second")})
	aliasName := "alias/test-update-alias"

	if _, err := client.CreateAlias(ctx, &kms.CreateAliasInput{AliasName: aws.String(aliasName), TargetKeyId: aws.String(first)}); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteAlias(context.Background(), &kms.DeleteAliasInput{AliasName: aws.String(aliasName)})
	})

	updateOut, err := client.UpdateAlias(ctx, &kms.UpdateAliasInput{AliasName: aws.String(aliasName), TargetKeyId: aws.String(second)})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_update", updateOut)

	// The alias now resolves to the second key and no longer lists under the first.
	describeOut, err := client.DescribeKey(ctx, &kms.DescribeKeyInput{KeyId: aws.String(aliasName)})
	if err != nil {
		t.Fatal(err)
	}

	if got := aws.ToString(describeOut.KeyMetadata.KeyId); got != second {
		t.Errorf("alias resolves to %q, want %q", got, second)
	}

	listOut, err := client.ListAliases(ctx, &kms.ListAliasesInput{KeyId: aws.String(first)})
	if err != nil {
		t.Fatal(err)
	}

	for _, alias := range listOut.Aliases {
		if aws.ToString(alias.AliasName) == aliasName {
			t.Errorf("alias %s still lists under the first key", aliasName)
		}
	}

	listOut, err = client.ListAliases(ctx, &kms.ListAliasesInput{KeyId: aws.String(second)})
	if err != nil {
		t.Fatal(err)
	}

	var found *types.AliasListEntry

	for i := range listOut.Aliases {
		if aws.ToString(listOut.Aliases[i].AliasName) == aliasName {
			found = &listOut.Aliases[i]
		}
	}

	if found == nil {
		t.Fatalf("alias %s not listed under the second key", aliasName)
	}

	if found.LastUpdatedDate == nil || found.CreationDate == nil {
		t.Fatal("alias dates are missing")
	}

	if found.LastUpdatedDate.Before(*found.CreationDate) {
		t.Error("LastUpdatedDate is before CreationDate")
	}
}

func TestKMS_UpdateAliasErrors(t *testing.T) {
	client := newKMSClient(t)
	ctx := t.Context()

	keyID := createKMSTestKey(t, client, &kms.CreateKeyInput{Description: aws.String("Update alias errors")})
	pending := createKMSTestKey(t, client, &kms.CreateKeyInput{Description: aws.String("Update alias pending deletion")})
	aliasName := "alias/test-update-alias-errors"

	if _, err := client.CreateAlias(ctx, &kms.CreateAliasInput{AliasName: aws.String(aliasName), TargetKeyId: aws.String(keyID)}); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteAlias(context.Background(), &kms.DeleteAliasInput{AliasName: aws.String(aliasName)})
	})

	if _, err := client.ScheduleKeyDeletion(ctx, &kms.ScheduleKeyDeletionInput{
		KeyId:               aws.String(pending),
		PendingWindowInDays: aws.Int32(7),
	}); err != nil {
		t.Fatal(err)
	}

	cases := map[string]*kms.UpdateAliasInput{
		"alias_not_found":    {AliasName: aws.String("alias/test-update-alias-missing"), TargetKeyId: aws.String(keyID)},
		"key_not_found":      {AliasName: aws.String(aliasName), TargetKeyId: aws.String(kmsMissingKeyID)},
		"key_pending_delete": {AliasName: aws.String(aliasName), TargetKeyId: aws.String(pending)},
	}
	outcomes := make(map[string]*kmsErrorOutcome, len(cases))

	for name, input := range cases {
		_, err := client.UpdateAlias(ctx, input)
		if err == nil {
			t.Fatalf("%s: expected an error", name)
		}

		outcomes[name] = kmsErrorOf(t, err)
	}

	golden.New(t).Assert(t.Name(), outcomes)

	// Rejected updates must leave the alias on its original key.
	describeOut, err := client.DescribeKey(ctx, &kms.DescribeKeyInput{KeyId: aws.String(aliasName)})
	if err != nil {
		t.Fatal(err)
	}

	if got := aws.ToString(describeOut.KeyMetadata.KeyId); got != keyID {
		t.Errorf("alias resolves to %q after rejected updates, want %q", got, keyID)
	}
}

func TestKMS_UpdateAliasKeyKind(t *testing.T) {
	client := newKMSClient(t)
	ctx := t.Context()

	symmetric := createKMSTestKey(t, client, &kms.CreateKeyInput{Description: aws.String("Update alias kind symmetric")})
	symmetricOther := createKMSTestKey(t, client, &kms.CreateKeyInput{Description: aws.String("Update alias kind symmetric other")})
	rsaSign2048 := createKMSTestKey(t, client, &kms.CreateKeyInput{
		Description: aws.String("Update alias kind rsa sign 2048"),
		KeySpec:     types.KeySpecRsa2048,
		KeyUsage:    types.KeyUsageTypeSignVerify,
	})
	rsaSign4096 := createKMSTestKey(t, client, &kms.CreateKeyInput{
		Description: aws.String("Update alias kind rsa sign 4096"),
		KeySpec:     types.KeySpecRsa4096,
		KeyUsage:    types.KeyUsageTypeSignVerify,
	})
	rsaEncrypt := createKMSTestKey(t, client, &kms.CreateKeyInput{
		Description: aws.String("Update alias kind rsa encrypt"),
		KeySpec:     types.KeySpecRsa2048,
		KeyUsage:    types.KeyUsageTypeEncryptDecrypt,
	})
	hmac := createKMSTestKey(t, client, &kms.CreateKeyInput{
		Description: aws.String("Update alias kind hmac"),
		KeySpec:     types.KeySpecHmac256,
		KeyUsage:    types.KeyUsageTypeGenerateVerifyMac,
	})

	cases := []struct {
		name   string
		source string
		target string
	}{
		{"symmetric_to_asymmetric", symmetric, rsaSign2048},
		{"asymmetric_usage_mismatch", rsaSign2048, rsaEncrypt},
		{"hmac_to_symmetric", hmac, symmetric},
		{"asymmetric_to_symmetric", rsaEncrypt, symmetric},
		{"symmetric_to_symmetric", symmetric, symmetricOther},
		{"asymmetric_same_usage_other_spec", rsaSign2048, rsaSign4096},
	}
	outcomes := make(map[string]*kmsErrorOutcome, len(cases))

	for _, tc := range cases {
		aliasName := "alias/test-update-alias-kind-" + strings.ReplaceAll(tc.name, "_", "-")

		if _, err := client.CreateAlias(ctx, &kms.CreateAliasInput{AliasName: aws.String(aliasName), TargetKeyId: aws.String(tc.source)}); err != nil {
			t.Fatal(err)
		}

		t.Cleanup(func() {
			_, _ = client.DeleteAlias(context.Background(), &kms.DeleteAliasInput{AliasName: aws.String(aliasName)})
		})

		_, err := client.UpdateAlias(ctx, &kms.UpdateAliasInput{AliasName: aws.String(aliasName), TargetKeyId: aws.String(tc.target)})

		wantKey := tc.source

		if err == nil {
			wantKey = tc.target
			outcomes[tc.name] = &kmsErrorOutcome{}
		} else {
			outcomes[tc.name] = kmsErrorOf(t, err)
		}

		// A rejected update must leave the alias on its original key.
		describeOut, err := client.DescribeKey(ctx, &kms.DescribeKeyInput{KeyId: aws.String(aliasName)})
		if err != nil {
			t.Fatal(err)
		}

		if got := aws.ToString(describeOut.KeyMetadata.KeyId); got != wantKey {
			t.Errorf("%s: alias resolves to %q, want %q", tc.name, got, wantKey)
		}
	}

	golden.New(t).Assert(t.Name(), outcomes)
}

func TestKMS_ReEncrypt(t *testing.T) {
	client := newKMSClient(t)
	ctx := t.Context()

	source := createKMSTestKey(t, client, &kms.CreateKeyInput{Description: aws.String("ReEncrypt source")})
	destination := createKMSTestKey(t, client, &kms.CreateKeyInput{Description: aws.String("ReEncrypt destination")})
	plaintext := []byte("re-encrypt me")

	encrypted, err := client.Encrypt(ctx, &kms.EncryptInput{KeyId: aws.String(source), Plaintext: plaintext})
	if err != nil {
		t.Fatal(err)
	}

	reEncrypted, err := client.ReEncrypt(ctx, &kms.ReEncryptInput{
		CiphertextBlob:   encrypted.CiphertextBlob,
		SourceKeyId:      aws.String(source),
		DestinationKeyId: aws.String(destination),
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata", "CiphertextBlob", "KeyId", "SourceKeyId")).Assert(t.Name(), reEncrypted)

	if !strings.HasSuffix(aws.ToString(reEncrypted.SourceKeyId), source) || !strings.HasSuffix(aws.ToString(reEncrypted.KeyId), destination) {
		t.Errorf("unexpected key IDs: source=%s destination=%s", aws.ToString(reEncrypted.SourceKeyId), aws.ToString(reEncrypted.KeyId))
	}

	if bytes.Equal(reEncrypted.CiphertextBlob, encrypted.CiphertextBlob) {
		t.Error("re-encrypted ciphertext equals the original")
	}

	// The new ciphertext decrypts under the destination key only.
	decrypted, err := client.Decrypt(ctx, &kms.DecryptInput{CiphertextBlob: reEncrypted.CiphertextBlob, KeyId: aws.String(destination)})
	if err != nil {
		t.Fatal(err)
	}

	if !bytes.Equal(decrypted.Plaintext, plaintext) {
		t.Errorf("plaintext = %q, want %q", decrypted.Plaintext, plaintext)
	}

	if _, err := client.Decrypt(ctx, &kms.DecryptInput{CiphertextBlob: reEncrypted.CiphertextBlob, KeyId: aws.String(source)}); err == nil {
		t.Error("ciphertext still decrypts under the source key")
	}

	// SourceKeyId may be omitted for symmetric ciphertext.
	if _, err := client.ReEncrypt(ctx, &kms.ReEncryptInput{
		CiphertextBlob:   encrypted.CiphertextBlob,
		DestinationKeyId: aws.String(destination),
	}); err != nil {
		t.Fatalf("ReEncrypt without SourceKeyId: %v", err)
	}
}

func TestKMS_ReEncryptErrors(t *testing.T) {
	client := newKMSClient(t)
	ctx := t.Context()

	source := createKMSTestKey(t, client, &kms.CreateKeyInput{Description: aws.String("ReEncrypt errors source")})
	other := createKMSTestKey(t, client, &kms.CreateKeyInput{Description: aws.String("ReEncrypt errors other")})
	disabled := createKMSTestKey(t, client, &kms.CreateKeyInput{Description: aws.String("ReEncrypt errors disabled")})
	signing := createKMSTestKey(t, client, &kms.CreateKeyInput{
		Description: aws.String("ReEncrypt errors signing"),
		KeyUsage:    types.KeyUsageTypeSignVerify,
		KeySpec:     types.KeySpecRsa2048,
	})
	hmacKey := createKMSTestKey(t, client, &kms.CreateKeyInput{
		Description: aws.String("ReEncrypt errors HMAC"),
		KeyUsage:    types.KeyUsageTypeGenerateVerifyMac,
		KeySpec:     types.KeySpecHmac256,
	})
	rsaEncrypt := createKMSTestKey(t, client, &kms.CreateKeyInput{
		Description: aws.String("ReEncrypt errors RSA encryption"),
		KeyUsage:    types.KeyUsageTypeEncryptDecrypt,
		KeySpec:     types.KeySpecRsa2048,
	})

	if _, err := client.DisableKey(ctx, &kms.DisableKeyInput{KeyId: aws.String(disabled)}); err != nil {
		t.Fatal(err)
	}

	encrypted, err := client.Encrypt(ctx, &kms.EncryptInput{KeyId: aws.String(source), Plaintext: []byte("data")})
	if err != nil {
		t.Fatal(err)
	}

	blob := encrypted.CiphertextBlob

	tampered := bytes.Clone(blob)
	tampered[len(tampered)-1] ^= 0xff

	cases := map[string]*kms.ReEncryptInput{
		"destination_not_found": {CiphertextBlob: blob, DestinationKeyId: aws.String(kmsMissingKeyID)},
		"destination_disabled":  {CiphertextBlob: blob, DestinationKeyId: aws.String(disabled)},
		"destination_signing":   {CiphertextBlob: blob, DestinationKeyId: aws.String(signing)},
		"source_key_mismatch":   {CiphertextBlob: blob, SourceKeyId: aws.String(other), DestinationKeyId: aws.String(other)},
		"source_key_not_found":  {CiphertextBlob: blob, SourceKeyId: aws.String(kmsMissingKeyID), DestinationKeyId: aws.String(other)},
		"invalid_ciphertext":    {CiphertextBlob: []byte("not a ciphertext"), DestinationKeyId: aws.String(other)},
		// The 36-byte header names no key, so the ciphertext cannot be one of ours.
		"unknown_ciphertext_key":    {CiphertextBlob: []byte(kmsMissingKeyID + strings.Repeat("x", 40)), DestinationKeyId: aws.String(other)},
		"ciphertext_asymmetric_key": {CiphertextBlob: []byte(rsaEncrypt + strings.Repeat("x", 40)), DestinationKeyId: aws.String(other)},
		"ciphertext_hmac_key":       {CiphertextBlob: []byte(hmacKey + strings.Repeat("x", 40)), DestinationKeyId: aws.String(other)},
		"ciphertext_tampered":       {CiphertextBlob: tampered, DestinationKeyId: aws.String(other)},
	}
	outcomes := make(map[string]*kmsErrorOutcome, len(cases)+1)

	for name, input := range cases {
		_, err := client.ReEncrypt(ctx, input)
		if err == nil {
			t.Fatalf("%s: expected an error", name)
		}

		outcomes[name] = kmsErrorOf(t, err)
	}

	// A disabled source key cannot decrypt either.
	if _, err := client.DisableKey(ctx, &kms.DisableKeyInput{KeyId: aws.String(source)}); err != nil {
		t.Fatal(err)
	}

	_, err = client.ReEncrypt(ctx, &kms.ReEncryptInput{CiphertextBlob: blob, DestinationKeyId: aws.String(other)})
	if err == nil {
		t.Fatal("source_disabled: expected an error")
	}

	outcomes["source_disabled"] = kmsErrorOf(t, err)

	golden.New(t).Assert(t.Name(), outcomes)
}

func TestKMS_DecryptErrors(t *testing.T) {
	client := newKMSClient(t)
	ctx := t.Context()

	source := createKMSTestKey(t, client, &kms.CreateKeyInput{Description: aws.String("Decrypt errors source")})
	other := createKMSTestKey(t, client, &kms.CreateKeyInput{Description: aws.String("Decrypt errors other")})
	hmacKey := createKMSTestKey(t, client, &kms.CreateKeyInput{
		Description: aws.String("Decrypt errors HMAC"),
		KeyUsage:    types.KeyUsageTypeGenerateVerifyMac,
		KeySpec:     types.KeySpecHmac256,
	})
	rsaEncrypt := createKMSTestKey(t, client, &kms.CreateKeyInput{
		Description: aws.String("Decrypt errors RSA encryption"),
		KeyUsage:    types.KeyUsageTypeEncryptDecrypt,
		KeySpec:     types.KeySpecRsa2048,
	})

	encrypted, err := client.Encrypt(ctx, &kms.EncryptInput{KeyId: aws.String(source), Plaintext: []byte("data")})
	if err != nil {
		t.Fatal(err)
	}

	blob := encrypted.CiphertextBlob

	tampered := bytes.Clone(blob)
	tampered[len(tampered)-1] ^= 0xff

	cases := map[string]*kms.DecryptInput{
		"key_mismatch":       {CiphertextBlob: blob, KeyId: aws.String(other)},
		"key_not_found":      {CiphertextBlob: blob, KeyId: aws.String(kmsMissingKeyID)},
		"invalid_ciphertext": {CiphertextBlob: []byte("not a ciphertext")},
		// The 36-byte header names no key, so the ciphertext cannot be one of ours.
		"unknown_ciphertext_key":    {CiphertextBlob: []byte(kmsMissingKeyID + strings.Repeat("x", 40))},
		"ciphertext_asymmetric_key": {CiphertextBlob: []byte(rsaEncrypt + strings.Repeat("x", 40))},
		"ciphertext_hmac_key":       {CiphertextBlob: []byte(hmacKey + strings.Repeat("x", 40))},
		"ciphertext_tampered":       {CiphertextBlob: tampered},
	}
	outcomes := make(map[string]*kmsErrorOutcome, len(cases)+1)

	for name, input := range cases {
		_, err := client.Decrypt(ctx, input)
		if err == nil {
			t.Fatalf("%s: expected an error", name)
		}

		outcomes[name] = kmsErrorOf(t, err)
	}

	pending := createKMSTestKey(t, client, &kms.CreateKeyInput{Description: aws.String("Decrypt errors pending deletion")})

	pendingEncrypted, err := client.Encrypt(ctx, &kms.EncryptInput{KeyId: aws.String(pending), Plaintext: []byte("data")})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := client.ScheduleKeyDeletion(ctx, &kms.ScheduleKeyDeletionInput{KeyId: aws.String(pending), PendingWindowInDays: aws.Int32(7)}); err != nil {
		t.Fatal(err)
	}

	if _, err := client.DisableKey(ctx, &kms.DisableKeyInput{KeyId: aws.String(source)}); err != nil {
		t.Fatal(err)
	}

	for name, ciphertext := range map[string][]byte{"key_disabled": blob, "key_pending_deletion": pendingEncrypted.CiphertextBlob} {
		_, err = client.Decrypt(ctx, &kms.DecryptInput{CiphertextBlob: ciphertext})
		if err == nil {
			t.Fatalf("%s: expected an error", name)
		}

		outcomes[name] = kmsErrorOf(t, err)
	}

	golden.New(t).Assert(t.Name(), outcomes)
}

func TestKMS_MultiRegionKey(t *testing.T) {
	client := newKMSClient(t)
	ctx := t.Context()

	createOutput, err := client.CreateKey(ctx, &kms.CreateKeyInput{
		Description: aws.String("Test multi-Region key"),
		MultiRegion: aws.Bool(true),
	})
	if err != nil {
		t.Fatal(err)
	}

	keyID := aws.ToString(createOutput.KeyMetadata.KeyId)

	t.Cleanup(func() {
		_, _ = client.ScheduleKeyDeletion(context.Background(), &kms.ScheduleKeyDeletionInput{
			KeyId:               aws.String(keyID),
			PendingWindowInDays: aws.Int32(7),
		})
	})

	if !strings.HasPrefix(keyID, "mrk-") {
		t.Errorf("KeyId = %q, want the mrk- prefix of a multi-Region key", keyID)
	}

	cfg := createOutput.KeyMetadata.MultiRegionConfiguration
	if cfg == nil || cfg.PrimaryKey == nil {
		t.Fatalf("MultiRegionConfiguration = %+v, want a primary key", cfg)
	}

	if got, want := aws.ToString(cfg.PrimaryKey.Arn), aws.ToString(createOutput.KeyMetadata.Arn); got != want {
		t.Errorf("PrimaryKey.Arn = %q, want the key ARN %q", got, want)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata", "KeyId", "Arn", "CreationDate", "CurrentKeyMaterialId")).Assert(t.Name()+"_create", createOutput)

	describeOutput, err := client.DescribeKey(ctx, &kms.DescribeKeyInput{
		KeyId: aws.String(keyID),
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata", "KeyId", "Arn", "CreationDate", "CurrentKeyMaterialId")).Assert(t.Name()+"_describe", describeOutput)

	encrypted, err := client.Encrypt(ctx, &kms.EncryptInput{KeyId: aws.String(keyID), Plaintext: []byte("multi-Region")})
	if err != nil {
		t.Fatal(err)
	}

	decrypted, err := client.Decrypt(ctx, &kms.DecryptInput{CiphertextBlob: encrypted.CiphertextBlob})
	if err != nil {
		t.Fatal(err)
	}

	if string(decrypted.Plaintext) != "multi-Region" {
		t.Errorf("Plaintext = %q, want %q", decrypted.Plaintext, "multi-Region")
	}
}

func TestKMS_EncryptionContext(t *testing.T) {
	client := newKMSClient(t)
	ctx := t.Context()

	keyID := createKMSTestKey(t, client, &kms.CreateKeyInput{Description: aws.String("Encryption context")})
	plaintext := []byte("bound to a context")
	bound := map[string]string{"purpose": "test", "tenant": "a"}

	encrypted, err := client.Encrypt(ctx, &kms.EncryptInput{KeyId: aws.String(keyID), Plaintext: plaintext, EncryptionContext: bound})
	if err != nil {
		t.Fatal(err)
	}

	// The same context decrypts, regardless of map order.
	decrypted, err := client.Decrypt(ctx, &kms.DecryptInput{
		CiphertextBlob:    encrypted.CiphertextBlob,
		EncryptionContext: map[string]string{"tenant": "a", "purpose": "test"},
	})
	if err != nil {
		t.Fatal(err)
	}

	if !bytes.Equal(decrypted.Plaintext, plaintext) {
		t.Errorf("plaintext = %q, want %q", decrypted.Plaintext, plaintext)
	}

	cases := map[string]map[string]string{
		"different_value": {"purpose": "test", "tenant": "b"},
		"different_key":   {"purpose": "test", "owner": "a"},
		"missing":         nil,
		"subset":          {"purpose": "test"},
		"extra_key":       {"purpose": "test", "tenant": "a", "extra": "x"},
		"case_differs":    {"Purpose": "test", "tenant": "a"},
	}
	outcomes := make(map[string]*kmsErrorOutcome, len(cases)+1)

	for name, encryptionContext := range cases {
		_, err := client.Decrypt(ctx, &kms.DecryptInput{CiphertextBlob: encrypted.CiphertextBlob, EncryptionContext: encryptionContext})
		if err == nil {
			t.Fatalf("%s: expected an error", name)
		}

		outcomes[name] = kmsErrorOf(t, err)
	}

	// A ciphertext made without a context rejects one at decrypt time.
	plain, err := client.Encrypt(ctx, &kms.EncryptInput{KeyId: aws.String(keyID), Plaintext: plaintext})
	if err != nil {
		t.Fatal(err)
	}

	_, err = client.Decrypt(ctx, &kms.DecryptInput{CiphertextBlob: plain.CiphertextBlob, EncryptionContext: bound})
	if err == nil {
		t.Fatal("unexpected_context: expected an error")
	}

	outcomes["unexpected_context"] = kmsErrorOf(t, err)

	golden.New(t).Assert(t.Name(), outcomes)

	// An empty context is the same as none.
	if _, err := client.Decrypt(ctx, &kms.DecryptInput{CiphertextBlob: plain.CiphertextBlob, EncryptionContext: map[string]string{}}); err != nil {
		t.Errorf("empty context: %v", err)
	}
}

func TestKMS_EncryptionContextInvalid(t *testing.T) {
	client := newKMSClient(t)
	ctx := t.Context()

	keyID := createKMSTestKey(t, client, &kms.CreateKeyInput{Description: aws.String("Invalid encryption context")})

	encrypted, err := client.Encrypt(ctx, &kms.EncryptInput{KeyId: aws.String(keyID), Plaintext: []byte("data")})
	if err != nil {
		t.Fatal(err)
	}

	outcomes := make(map[string]*kmsErrorOutcome, 3)

	_, err = client.Encrypt(ctx, &kms.EncryptInput{KeyId: aws.String(keyID), Plaintext: []byte("data"), EncryptionContext: map[string]string{"k": ""}})
	if err == nil {
		t.Fatal("encrypt_empty_value: expected an error")
	}

	outcomes["encrypt_empty_value"] = kmsErrorOf(t, err)

	_, err = client.Encrypt(ctx, &kms.EncryptInput{KeyId: aws.String(keyID), Plaintext: []byte("data"), EncryptionContext: map[string]string{"": "v"}})
	if err == nil {
		t.Fatal("encrypt_empty_key: expected an error")
	}

	outcomes["encrypt_empty_key"] = kmsErrorOf(t, err)

	_, err = client.Decrypt(ctx, &kms.DecryptInput{CiphertextBlob: encrypted.CiphertextBlob, EncryptionContext: map[string]string{"k": ""}})
	if err == nil {
		t.Fatal("decrypt_empty_value: expected an error")
	}

	outcomes["decrypt_empty_value"] = kmsErrorOf(t, err)

	golden.New(t).Assert(t.Name(), outcomes)
}

func TestKMS_ReEncryptEncryptionContext(t *testing.T) {
	client := newKMSClient(t)
	ctx := t.Context()

	source := createKMSTestKey(t, client, &kms.CreateKeyInput{Description: aws.String("ReEncrypt context source")})
	destination := createKMSTestKey(t, client, &kms.CreateKeyInput{Description: aws.String("ReEncrypt context destination")})
	plaintext := []byte("re-encrypt with contexts")
	sourceContext := map[string]string{"stage": "source"}
	destinationContext := map[string]string{"stage": "destination"}

	encrypted, err := client.Encrypt(ctx, &kms.EncryptInput{KeyId: aws.String(source), Plaintext: plaintext, EncryptionContext: sourceContext})
	if err != nil {
		t.Fatal(err)
	}

	outcomes := make(map[string]*kmsErrorOutcome, 4)

	// The source context must match the one used at encryption time.
	for name, encryptionContext := range map[string]map[string]string{
		"source_context_wrong":   destinationContext,
		"source_context_missing": nil,
	} {
		_, err := client.ReEncrypt(ctx, &kms.ReEncryptInput{
			CiphertextBlob:          encrypted.CiphertextBlob,
			SourceEncryptionContext: encryptionContext,
			DestinationKeyId:        aws.String(destination),
		})
		if err == nil {
			t.Fatalf("%s: expected an error", name)
		}

		outcomes[name] = kmsErrorOf(t, err)
	}

	reEncrypted, err := client.ReEncrypt(ctx, &kms.ReEncryptInput{
		CiphertextBlob:               encrypted.CiphertextBlob,
		SourceEncryptionContext:      sourceContext,
		DestinationKeyId:             aws.String(destination),
		DestinationEncryptionContext: destinationContext,
	})
	if err != nil {
		t.Fatal(err)
	}

	// The new ciphertext is bound to the destination context only.
	for name, encryptionContext := range map[string]map[string]string{
		"destination_decrypt_with_source_context": sourceContext,
		"destination_decrypt_without_context":     nil,
	} {
		_, err := client.Decrypt(ctx, &kms.DecryptInput{CiphertextBlob: reEncrypted.CiphertextBlob, EncryptionContext: encryptionContext})
		if err == nil {
			t.Fatalf("%s: expected an error", name)
		}

		outcomes[name] = kmsErrorOf(t, err)
	}

	golden.New(t).Assert(t.Name(), outcomes)

	decrypted, err := client.Decrypt(ctx, &kms.DecryptInput{CiphertextBlob: reEncrypted.CiphertextBlob, EncryptionContext: destinationContext})
	if err != nil {
		t.Fatal(err)
	}

	if !bytes.Equal(decrypted.Plaintext, plaintext) {
		t.Errorf("plaintext = %q, want %q", decrypted.Plaintext, plaintext)
	}

	// A context can be dropped by omitting the destination context.
	dropped, err := client.ReEncrypt(ctx, &kms.ReEncryptInput{
		CiphertextBlob:          encrypted.CiphertextBlob,
		SourceEncryptionContext: sourceContext,
		DestinationKeyId:        aws.String(destination),
	})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := client.Decrypt(ctx, &kms.DecryptInput{CiphertextBlob: dropped.CiphertextBlob}); err != nil {
		t.Errorf("decrypt without context: %v", err)
	}
}

func TestKMS_GenerateDataKeyEncryptionContext(t *testing.T) {
	client := newKMSClient(t)
	ctx := t.Context()

	keyID := createKMSTestKey(t, client, &kms.CreateKeyInput{Description: aws.String("Data key context")})
	bound := map[string]string{"purpose": "data-key"}
	wrong := map[string]string{"purpose": "other"}

	dataKey, err := client.GenerateDataKey(ctx, &kms.GenerateDataKeyInput{
		KeyId:             aws.String(keyID),
		KeySpec:           types.DataKeySpecAes256,
		EncryptionContext: bound,
	})
	if err != nil {
		t.Fatal(err)
	}

	withoutPlaintext, err := client.GenerateDataKeyWithoutPlaintext(ctx, &kms.GenerateDataKeyWithoutPlaintextInput{
		KeyId:             aws.String(keyID),
		KeySpec:           types.DataKeySpecAes256,
		EncryptionContext: bound,
	})
	if err != nil {
		t.Fatal(err)
	}

	decrypted, err := client.Decrypt(ctx, &kms.DecryptInput{CiphertextBlob: dataKey.CiphertextBlob, EncryptionContext: bound})
	if err != nil {
		t.Fatal(err)
	}

	if !bytes.Equal(decrypted.Plaintext, dataKey.Plaintext) {
		t.Error("decrypted data key differs from the generated plaintext")
	}

	if _, err := client.Decrypt(ctx, &kms.DecryptInput{CiphertextBlob: withoutPlaintext.CiphertextBlob, EncryptionContext: bound}); err != nil {
		t.Errorf("decrypt data key without plaintext: %v", err)
	}

	cases := map[string]*kms.DecryptInput{
		"data_key_wrong_context":                     {CiphertextBlob: dataKey.CiphertextBlob, EncryptionContext: wrong},
		"data_key_missing_context":                   {CiphertextBlob: dataKey.CiphertextBlob},
		"data_key_without_plaintext_wrong_context":   {CiphertextBlob: withoutPlaintext.CiphertextBlob, EncryptionContext: wrong},
		"data_key_without_plaintext_missing_context": {CiphertextBlob: withoutPlaintext.CiphertextBlob},
	}
	outcomes := make(map[string]*kmsErrorOutcome, len(cases))

	for name, input := range cases {
		_, err := client.Decrypt(ctx, input)
		if err == nil {
			t.Fatalf("%s: expected an error", name)
		}

		outcomes[name] = kmsErrorOf(t, err)
	}

	golden.New(t).Assert(t.Name(), outcomes)
}

func TestKMS_EncryptionContextUnsupportedAlgorithm(t *testing.T) {
	client := newKMSClient(t)
	ctx := t.Context()

	rsaKey := createKMSTestKey(t, client, &kms.CreateKeyInput{
		Description: aws.String("Context on asymmetric key"),
		KeyUsage:    types.KeyUsageTypeEncryptDecrypt,
		KeySpec:     types.KeySpecRsa2048,
	})
	symmetric := createKMSTestKey(t, client, &kms.CreateKeyInput{Description: aws.String("Context destination")})
	encryptionContext := map[string]string{"k": "v"}

	encrypted, err := client.Encrypt(ctx, &kms.EncryptInput{KeyId: aws.String(symmetric), Plaintext: []byte("data")})
	if err != nil {
		t.Fatal(err)
	}

	outcomes := make(map[string]*kmsErrorOutcome, 4)

	record := func(name string, err error) {
		t.Helper()

		if err == nil {
			t.Fatalf("%s: expected an error", name)
		}

		outcomes[name] = kmsErrorOf(t, err)
	}

	_, err = client.Encrypt(ctx, &kms.EncryptInput{
		KeyId:               aws.String(rsaKey),
		Plaintext:           []byte("data"),
		EncryptionAlgorithm: types.EncryptionAlgorithmSpecRsaesOaepSha256,
		EncryptionContext:   encryptionContext,
	})
	record("encrypt", err)

	_, err = client.Decrypt(ctx, &kms.DecryptInput{
		CiphertextBlob:      encrypted.CiphertextBlob,
		KeyId:               aws.String(rsaKey),
		EncryptionAlgorithm: types.EncryptionAlgorithmSpecRsaesOaepSha256,
		EncryptionContext:   encryptionContext,
	})
	record("decrypt", err)

	_, err = client.ReEncrypt(ctx, &kms.ReEncryptInput{
		CiphertextBlob:            encrypted.CiphertextBlob,
		DestinationKeyId:          aws.String(symmetric),
		SourceEncryptionAlgorithm: types.EncryptionAlgorithmSpecRsaesOaepSha256,
		SourceEncryptionContext:   encryptionContext,
	})
	record("reencrypt_source", err)

	_, err = client.ReEncrypt(ctx, &kms.ReEncryptInput{
		CiphertextBlob:                 encrypted.CiphertextBlob,
		DestinationKeyId:               aws.String(rsaKey),
		DestinationEncryptionAlgorithm: types.EncryptionAlgorithmSpecRsaesOaepSha256,
		DestinationEncryptionContext:   encryptionContext,
	})
	record("reencrypt_destination", err)

	golden.New(t).Assert(t.Name(), outcomes)
}

// createPagingKey creates a key with the tags and schedules its deletion when
// the test ends.
func createPagingKey(t *testing.T, client *kms.Client, tags ...types.Tag) string {
	t.Helper()

	out, err := client.CreateKey(t.Context(), &kms.CreateKeyInput{Tags: tags})
	if err != nil {
		t.Fatal(err)
	}

	keyID := aws.ToString(out.KeyMetadata.KeyId)

	t.Cleanup(func() {
		_, _ = client.ScheduleKeyDeletion(context.Background(), &kms.ScheduleKeyDeletionInput{
			KeyId: aws.String(keyID),
		})
	})

	return keyID
}

// readAllKeys follows the markers of ListKeys in pages of limit keys.
func readAllKeys(t *testing.T, client *kms.Client, limit int32) []string {
	t.Helper()

	var (
		keyIDs []string
		marker *string
	)

	for range 2000 {
		out, err := client.ListKeys(t.Context(), &kms.ListKeysInput{Limit: aws.Int32(limit), Marker: marker})
		if err != nil {
			t.Fatal(err)
		}

		for _, key := range out.Keys {
			keyIDs = append(keyIDs, aws.ToString(key.KeyId))
		}

		if !out.Truncated {
			return keyIDs
		}

		marker = out.NextMarker
	}

	t.Fatal("ListKeys did not finish paging")

	return nil
}

func TestKMS_ListKeysPaging(t *testing.T) {
	client := newKMSClient(t)
	ctx := t.Context()
	own := []string{createPagingKey(t, client), createPagingKey(t, client), createPagingKey(t, client)}

	// Other tests leave keys behind, so the boundary is where the list ends now.
	all := readAllKeys(t, client, 1000)
	total := int32(len(all))

	full, err := client.ListKeys(ctx, &kms.ListKeysInput{Limit: aws.Int32(total)})
	if err != nil {
		t.Fatal(err)
	}

	short, err := client.ListKeys(ctx, &kms.ListKeysInput{Limit: aws.Int32(total - 1)})
	if err != nil {
		t.Fatal(err)
	}

	rest, err := client.ListKeys(ctx, &kms.ListKeysInput{Limit: aws.Int32(total - 1), Marker: short.NextMarker})
	if err != nil {
		t.Fatal(err)
	}

	for _, keyID := range own {
		if !slices.Contains(all, keyID) {
			t.Errorf("key %s is not listed", keyID)
		}
	}

	if !slices.Equal(all, readAllKeys(t, client, 1)) {
		t.Error("pages of one key do not list the keys in the order of one page")
	}

	golden.New(t).Assert(t.Name(), map[string]any{
		"fullTruncated":  full.Truncated,
		"fullNextMarker": full.NextMarker != nil,
		"shortTruncated": short.Truncated,
		"restItems":      len(rest.Keys),
		"restTruncated":  rest.Truncated,
	})

	for _, input := range []*kms.ListKeysInput{{Limit: aws.Int32(0)}, {Limit: aws.Int32(1001)}} {
		_, err := client.ListKeys(ctx, input)
		assertAPIErrorCode(t, err, "ValidationException")
	}

	_, err = client.ListKeys(ctx, &kms.ListKeysInput{Marker: aws.String("not-a-marker")})
	assertAPIErrorCode(t, err, "InvalidMarkerException")
}

func TestKMS_ListAliasesPaging(t *testing.T) {
	client := newKMSClient(t)
	ctx := t.Context()
	keyID := createPagingKey(t, client)

	// One alias more than the default page holds.
	for i := range 51 {
		name := fmt.Sprintf("alias/paging-%02d", i)

		if _, err := client.CreateAlias(ctx, &kms.CreateAliasInput{
			AliasName: aws.String(name), TargetKeyId: aws.String(keyID),
		}); err != nil {
			t.Fatal(err)
		}

		t.Cleanup(func() {
			_, _ = client.DeleteAlias(context.Background(), &kms.DeleteAliasInput{AliasName: aws.String(name)})
		})
	}

	list := func(t *testing.T, limit int32, marker *string) ([]string, *string, bool) {
		t.Helper()

		input := &kms.ListAliasesInput{KeyId: aws.String(keyID), Marker: marker}
		if limit > 0 {
			input.Limit = aws.Int32(limit)
		}

		out, err := client.ListAliases(t.Context(), input)
		if err != nil {
			t.Fatal(err)
		}

		names := make([]string, 0, len(out.Aliases))
		for _, alias := range out.Aliases {
			names = append(names, aws.ToString(alias.AliasName))
		}

		return names, out.NextMarker, out.Truncated
	}

	defaultPage, defaultNext, defaultMore := list(t, 0, nil)

	golden.New(t).Assert(t.Name(), map[string]any{
		"boundary":         pageAroundEnd(t, list, 51),
		"defaultItems":     len(defaultPage),
		"defaultTruncated": defaultMore && defaultNext != nil,
	})

	_, err := client.ListAliases(ctx, &kms.ListAliasesInput{Limit: aws.Int32(101)})
	assertAPIErrorCode(t, err, "ValidationException")
}

func TestKMS_ListResourceTagsPaging(t *testing.T) {
	client := newKMSClient(t)
	keyID := createPagingKey(t, client,
		types.Tag{TagKey: aws.String("c"), TagValue: aws.String("3")},
		types.Tag{TagKey: aws.String("a"), TagValue: aws.String("1")},
		types.Tag{TagKey: aws.String("b"), TagValue: aws.String("2")},
	)

	list := func(t *testing.T, limit int32, marker *string) ([]string, *string, bool) {
		t.Helper()

		out, err := client.ListResourceTags(t.Context(), &kms.ListResourceTagsInput{
			KeyId: aws.String(keyID), Limit: aws.Int32(limit), Marker: marker,
		})
		if err != nil {
			t.Fatal(err)
		}

		keys := make([]string, 0, len(out.Tags))
		for _, tag := range out.Tags {
			keys = append(keys, aws.ToString(tag.TagKey))
		}

		return keys, out.NextMarker, out.Truncated
	}

	golden.New(t).Assert(t.Name(), pageAroundEnd(t, list, 3))
}

func TestKMS_ListMarkersOfAKey(t *testing.T) {
	// A tag key may hold 128 characters, here of four bytes each.
	longKeys := []string{strings.Repeat("\U00020000", 128), strings.Repeat("\U00020001", 128)}

	client := newKMSClient(t)
	ctx := t.Context()
	tags := []types.Tag{
		{TagKey: aws.String(longKeys[0]), TagValue: aws.String("1")},
		{TagKey: aws.String(longKeys[1]), TagValue: aws.String("2")},
	}
	keyID := createPagingKey(t, client, tags...)
	otherKeyID := createPagingKey(t, client, tags...)

	for _, name := range []string{"alias/marker-a", "alias/marker-b"} {
		if _, err := client.CreateAlias(ctx, &kms.CreateAliasInput{
			AliasName: aws.String(name), TargetKeyId: aws.String(keyID),
		}); err != nil {
			t.Fatal(err)
		}

		t.Cleanup(func() {
			_, _ = client.DeleteAlias(context.Background(), &kms.DeleteAliasInput{AliasName: aws.String(name)})
		})
	}

	input := &kms.ListResourceTagsInput{KeyId: aws.String(keyID), Limit: aws.Int32(1)}

	first, err := client.ListResourceTags(ctx, input)
	if err != nil {
		t.Fatal(err)
	}

	input.Marker = first.NextMarker

	second, err := client.ListResourceTags(ctx, input)
	if err != nil {
		t.Fatal(err)
	}

	if len(second.Tags) != 1 || aws.ToString(second.Tags[0].TagKey) != longKeys[1] {
		t.Errorf("second page of tags = %v, want the second long key", second.Tags)
	}

	input.KeyId = aws.String(otherKeyID)

	_, err = client.ListResourceTags(ctx, input)
	assertAPIErrorCode(t, err, "InvalidMarkerException")

	aliases, err := client.ListAliases(ctx, &kms.ListAliasesInput{KeyId: aws.String(keyID), Limit: aws.Int32(1)})
	if err != nil {
		t.Fatal(err)
	}

	for _, other := range []*string{aws.String(otherKeyID), nil} {
		_, err = client.ListAliases(ctx, &kms.ListAliasesInput{KeyId: other, Marker: aliases.NextMarker})
		assertAPIErrorCode(t, err, "InvalidMarkerException")
	}
}
