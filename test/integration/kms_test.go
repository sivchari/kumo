//go:build integration

package integration

import (
	"bytes"
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/rsa"
	"crypto/x509"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/kms"
	"github.com/aws/aws-sdk-go-v2/service/kms/types"
	"github.com/aws/smithy-go"
	smithyhttp "github.com/aws/smithy-go/transport/http"
	"github.com/sivchari/golden"
)

func newKMSClient(t *testing.T) *kms.Client {
	t.Helper()

	return kms.NewFromConfig(awsConfig(t), func(o *kms.Options) {
		o.BaseEndpoint = aws.String(testEndpoint())
	})
}

// kmsKeyDynamicFields are the fields of key responses that differ between runs.
var kmsKeyDynamicFields = []string{"ResultMetadata", "KeyId", "Arn", "CreationDate", "DeletionDate", "CurrentKeyMaterialId"}

// describeKMSKey returns the metadata of the key keyID names.
func describeKMSKey(t *testing.T, client *kms.Client, keyID string) *types.KeyMetadata {
	t.Helper()

	out, err := client.DescribeKey(t.Context(), &kms.DescribeKeyInput{KeyId: aws.String(keyID)})
	if err != nil {
		t.Fatal(err)
	}

	return out.KeyMetadata
}

func TestKMS_CreateAndDescribeKey(t *testing.T) {
	client := newKMSClient(t)
	ctx := t.Context()

	created, err := client.CreateKey(ctx, &kms.CreateKeyInput{
		Description: aws.String("Test key"),
		KeyUsage:    types.KeyUsageTypeEncryptDecrypt,
	})
	if err != nil {
		t.Fatal(err)
	}

	keyID := aws.ToString(created.KeyMetadata.KeyId)

	described := describeKMSKey(t, client, keyID)
	golden.New(t, golden.WithIgnoreFields(kmsKeyDynamicFields...)).Assert(t.Name(), described)

	wantARN := regexp.MustCompile(`^arn:aws:kms:us-east-1:` + aws.ToString(described.AWSAccountId) + `:key/` + keyID + `$`)
	if !wantARN.MatchString(aws.ToString(described.Arn)) || aws.ToString(described.Arn) != aws.ToString(created.KeyMetadata.Arn) {
		t.Errorf("Arn = %q (created as %q), want %s", aws.ToString(described.Arn), aws.ToString(created.KeyMetadata.Arn), wantARN)
	}

	if age := time.Since(aws.ToTime(described.CreationDate)); age < -time.Minute || age > time.Minute {
		t.Errorf("CreationDate = %v, want now", described.CreationDate)
	}
}

func TestKMS_EnableDisableKey(t *testing.T) {
	client := newKMSClient(t)
	ctx := t.Context()

	keyID := createKMSTestKey(t, client, &kms.CreateKeyInput{Description: aws.String("Test enable/disable key")})

	if _, err := client.DisableKey(ctx, &kms.DisableKeyInput{KeyId: aws.String(keyID)}); err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields(kmsKeyDynamicFields...)).Assert(t.Name()+"_disabled", describeKMSKey(t, client, keyID))

	if _, err := client.EnableKey(ctx, &kms.EnableKeyInput{KeyId: aws.String(keyID)}); err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields(kmsKeyDynamicFields...)).Assert(t.Name()+"_enabled", describeKMSKey(t, client, keyID))
}

// requireDaysAway fails the test unless date is days days from now, give or
// take a daylight saving change.
func requireDaysAway(t *testing.T, date *time.Time, days int) {
	t.Helper()

	want := time.Duration(days) * 24 * time.Hour
	if off := time.Until(aws.ToTime(date)) - want; off < -2*time.Hour || off > 2*time.Hour {
		t.Errorf("date = %v, want %d days from now", date, days)
	}
}

func TestKMS_ScheduleKeyDeletion(t *testing.T) {
	client := newKMSClient(t)
	ctx := t.Context()

	cases := []struct {
		name   string
		window *int32
		days   int
	}{
		{"seven_days", aws.Int32(7), 7},
		{"default_window", nil, 30},
	}

	for _, tc := range cases {
		keyID := createKMSTestKey(t, client, &kms.CreateKeyInput{Description: aws.String("Test deletion key")})

		scheduled, err := client.ScheduleKeyDeletion(ctx, &kms.ScheduleKeyDeletionInput{
			KeyId:               aws.String(keyID),
			PendingWindowInDays: tc.window,
		})
		if err != nil {
			t.Fatal(err)
		}

		golden.New(t, golden.WithIgnoreFields(kmsKeyDynamicFields...)).Assert(t.Name()+"_"+tc.name, scheduled)

		if got := aws.ToString(scheduled.KeyId); !strings.HasSuffix(got, keyID) {
			t.Errorf("%s: KeyId = %q, want %s", tc.name, got, keyID)
		}

		requireDaysAway(t, scheduled.DeletionDate, tc.days)

		described := describeKMSKey(t, client, keyID)
		golden.New(t, golden.WithIgnoreFields(kmsKeyDynamicFields...)).Assert(t.Name()+"_"+tc.name+"_describe", described)
		requireDaysAway(t, described.DeletionDate, tc.days)
	}
}

func TestKMS_EncryptDecrypt(t *testing.T) {
	client := newKMSClient(t)
	ctx := t.Context()

	keyID := createKMSTestKey(t, client, &kms.CreateKeyInput{Description: aws.String("Test encrypt/decrypt key")})
	keyARN := aws.ToString(describeKMSKey(t, client, keyID).Arn)
	aliasName := "alias/" + uniqueName("encrypt")

	if _, err := client.CreateAlias(ctx, &kms.CreateAliasInput{AliasName: aws.String(aliasName), TargetKeyId: aws.String(keyID)}); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteAlias(context.Background(), &kms.DeleteAliasInput{AliasName: aws.String(aliasName)})
	})

	plaintext := []byte("Hello, KMS!")
	input := &kms.EncryptInput{KeyId: aws.String(aliasName), Plaintext: plaintext}

	encrypted, err := client.Encrypt(ctx, input)
	if err != nil {
		t.Fatal(err)
	}

	again, err := client.Encrypt(ctx, input)
	if err != nil {
		t.Fatal(err)
	}

	if bytes.Equal(encrypted.CiphertextBlob, again.CiphertextBlob) || bytes.Contains(encrypted.CiphertextBlob, plaintext) {
		t.Error("ciphertexts of the same plaintext must differ from it and from each other")
	}

	decrypted, err := client.Decrypt(ctx, &kms.DecryptInput{CiphertextBlob: encrypted.CiphertextBlob, KeyId: aws.String(aliasName)})
	if err != nil {
		t.Fatal(err)
	}

	if !bytes.Equal(decrypted.Plaintext, plaintext) {
		t.Errorf("plaintext = %q, want %q", decrypted.Plaintext, plaintext)
	}

	if got := aws.ToString(encrypted.KeyId); got != keyARN {
		t.Errorf("Encrypt KeyId = %q, want the key ARN %q", got, keyARN)
	}

	if got := aws.ToString(decrypted.KeyId); got != keyARN {
		t.Errorf("Decrypt KeyId = %q, want the key ARN %q", got, keyARN)
	}

	for operation, got := range map[string]types.EncryptionAlgorithmSpec{"Encrypt": encrypted.EncryptionAlgorithm, "Decrypt": decrypted.EncryptionAlgorithm} {
		if got != types.EncryptionAlgorithmSpecSymmetricDefault {
			t.Errorf("%s EncryptionAlgorithm = %q, want %s", operation, got, types.EncryptionAlgorithmSpecSymmetricDefault)
		}
	}
}

func TestKMS_GenerateDataKey(t *testing.T) {
	client := newKMSClient(t)
	ctx := t.Context()

	keyID := createKMSTestKey(t, client, &kms.CreateKeyInput{Description: aws.String("Test generate data key")})
	keyARN := aws.ToString(describeKMSKey(t, client, keyID).Arn)

	cases := []struct {
		name  string
		spec  types.DataKeySpec
		bytes *int32
		size  int
	}{
		{"aes256", types.DataKeySpecAes256, nil, 32},
		{"aes128", types.DataKeySpecAes128, nil, 16},
		{"number_of_bytes", "", aws.Int32(64), 64},
	}

	seen := make(map[string]bool)

	// requireDataKey checks that blob holds a key of size bytes, under keyID.
	requireDataKey := func(name string, id *string, blob []byte, size int) []byte {
		t.Helper()

		decrypted, err := client.Decrypt(ctx, &kms.DecryptInput{CiphertextBlob: blob})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}

		if len(decrypted.Plaintext) != size || aws.ToString(id) != keyARN {
			t.Errorf("%s: %d byte data key under %q, want %d bytes under %q", name, len(decrypted.Plaintext), aws.ToString(id), size, keyARN)
		}

		if seen[string(decrypted.Plaintext)] {
			t.Errorf("%s: data key repeats an earlier one", name)
		}

		seen[string(decrypted.Plaintext)] = true

		return decrypted.Plaintext
	}

	for _, tc := range cases {
		dataKey, err := client.GenerateDataKey(ctx, &kms.GenerateDataKeyInput{KeyId: aws.String(keyID), KeySpec: tc.spec, NumberOfBytes: tc.bytes})
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}

		if got := requireDataKey(tc.name, dataKey.KeyId, dataKey.CiphertextBlob, tc.size); !bytes.Equal(got, dataKey.Plaintext) {
			t.Errorf("%s: decrypted data key differs from the returned plaintext", tc.name)
		}

		sealed, err := client.GenerateDataKeyWithoutPlaintext(ctx, &kms.GenerateDataKeyWithoutPlaintextInput{KeyId: aws.String(keyID), KeySpec: tc.spec, NumberOfBytes: tc.bytes})
		if err != nil {
			t.Fatalf("%s without plaintext: %v", tc.name, err)
		}

		requireDataKey(tc.name+" without plaintext", sealed.KeyId, sealed.CiphertextBlob, tc.size)
	}
}

func TestKMS_AliasLifecycle(t *testing.T) {
	client := newKMSClient(t)
	ctx := t.Context()

	keyID := createKMSTestKey(t, client, &kms.CreateKeyInput{Description: aws.String("Test alias key")})
	keyARN := aws.ToString(describeKMSKey(t, client, keyID).Arn)
	aliasName := "alias/" + uniqueName("lifecycle")

	// The target may be named by its ARN; the alias records the key ID.
	create := &kms.CreateAliasInput{AliasName: aws.String(aliasName), TargetKeyId: aws.String(keyARN)}
	if _, err := client.CreateAlias(ctx, create); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteAlias(context.Background(), &kms.DeleteAliasInput{AliasName: aws.String(aliasName)})
	})

	listed, err := client.ListAliases(ctx, &kms.ListAliasesInput{KeyId: aws.String(keyARN)})
	if err != nil {
		t.Fatal(err)
	}

	if len(listed.Aliases) != 1 {
		t.Fatalf("aliases of the key = %+v, want one", listed.Aliases)
	}

	entry := listed.Aliases[0]
	wantARN := strings.Replace(keyARN, "key/"+keyID, aliasName, 1)

	if aws.ToString(entry.AliasName) != aliasName || aws.ToString(entry.AliasArn) != wantARN || aws.ToString(entry.TargetKeyId) != keyID {
		t.Errorf("alias = {%q %q %q}, want {%q %q %q}", aws.ToString(entry.AliasName), aws.ToString(entry.AliasArn), aws.ToString(entry.TargetKeyId), aliasName, wantARN, keyID)
	}

	if age := time.Since(aws.ToTime(entry.CreationDate)); age < -time.Minute || age > time.Minute {
		t.Errorf("CreationDate = %v, want now", entry.CreationDate)
	}

	outcomes := make(map[string]*kmsErrorOutcome)

	_, err = client.CreateAlias(ctx, create)
	outcomes["create_again"] = kmsErrorOf(t, err)

	_, err = client.CreateAlias(ctx, &kms.CreateAliasInput{AliasName: aws.String(aliasName + "-missing"), TargetKeyId: aws.String(kmsMissingKeyID)})
	outcomes["create_for_missing_key"] = kmsErrorOf(t, err)

	_, err = client.CreateAlias(ctx, &kms.CreateAliasInput{AliasName: aws.String("not-an-alias"), TargetKeyId: aws.String(keyID)})
	outcomes["create_without_prefix"] = kmsErrorOf(t, err)

	if _, err := client.DeleteAlias(ctx, &kms.DeleteAliasInput{AliasName: aws.String(aliasName)}); err != nil {
		t.Fatal(err)
	}

	_, err = client.DeleteAlias(ctx, &kms.DeleteAliasInput{AliasName: aws.String(aliasName)})
	outcomes["delete_again"] = kmsErrorOf(t, err)

	_, err = client.DescribeKey(ctx, &kms.DescribeKeyInput{KeyId: aws.String(aliasName)})
	outcomes["describe_deleted"] = kmsErrorOf(t, err)

	for _, outcome := range outcomes {
		outcome.Message = strings.ReplaceAll(outcome.Message, strings.TrimPrefix(aliasName, "alias/"), "<NAME>")
	}

	golden.New(t).Assert(t.Name(), outcomes)

	listed, err = client.ListAliases(ctx, &kms.ListAliasesInput{KeyId: aws.String(keyID)})
	if err != nil {
		t.Fatal(err)
	}

	if len(listed.Aliases) != 0 {
		t.Errorf("aliases after delete = %+v, want none", listed.Aliases)
	}
}

// A handler that drops the storage error reports success for a key that does
// not exist.
func TestKMS_MissingKey(t *testing.T) {
	client := newKMSClient(t)
	ctx := t.Context()
	missing := aws.String(kmsMissingKeyID)

	outcomes := make(map[string]*kmsErrorOutcome)

	_, err := client.DescribeKey(ctx, &kms.DescribeKeyInput{KeyId: missing})
	outcomes["describe"] = kmsErrorOf(t, err)

	_, err = client.PutKeyPolicy(ctx, &kms.PutKeyPolicyInput{KeyId: missing, Policy: aws.String("{}")})
	outcomes["put_policy"] = kmsErrorOf(t, err)

	_, err = client.ListKeyPolicies(ctx, &kms.ListKeyPoliciesInput{KeyId: missing})
	outcomes["list_policies"] = kmsErrorOf(t, err)

	_, err = client.TagResource(ctx, &kms.TagResourceInput{KeyId: missing, Tags: []types.Tag{{TagKey: aws.String("k"), TagValue: aws.String("v")}}})
	outcomes["tag"] = kmsErrorOf(t, err)

	_, err = client.UntagResource(ctx, &kms.UntagResourceInput{KeyId: missing, TagKeys: []string{"k"}})
	outcomes["untag"] = kmsErrorOf(t, err)

	golden.New(t).Assert(t.Name(), outcomes)
}

// requireStatus400 fails the test unless err came with HTTP status 400, which
// the SDK does not retry.
func requireStatus400(t *testing.T, err error) {
	t.Helper()

	var response *smithyhttp.ResponseError
	if !errors.As(err, &response) || response.HTTPStatusCode() != http.StatusBadRequest {
		t.Errorf("error = %v, want HTTP status %d", err, http.StatusBadRequest)
	}
}

func TestKMS_KeyStateErrors(t *testing.T) {
	client := newKMSClient(t)
	ctx := t.Context()

	disabled := createKMSTestKey(t, client, &kms.CreateKeyInput{Description: aws.String("State errors disabled")})
	signing := createKMSTestKey(t, client, &kms.CreateKeyInput{
		Description: aws.String("State errors disabled signing"),
		KeyUsage:    types.KeyUsageTypeSignVerify,
		KeySpec:     types.KeySpecEccNistP256,
	})
	pending := createKMSTestKey(t, client, &kms.CreateKeyInput{Description: aws.String("State errors pending deletion")})

	for _, keyID := range []string{disabled, signing} {
		if _, err := client.DisableKey(ctx, &kms.DisableKeyInput{KeyId: aws.String(keyID)}); err != nil {
			t.Fatal(err)
		}
	}

	if _, err := client.ScheduleKeyDeletion(ctx, &kms.ScheduleKeyDeletionInput{KeyId: aws.String(pending), PendingWindowInDays: aws.Int32(7)}); err != nil {
		t.Fatal(err)
	}

	outcomes := make(map[string]*kmsErrorOutcome)

	_, err := client.Encrypt(ctx, &kms.EncryptInput{KeyId: aws.String(disabled), Plaintext: []byte("data")})
	requireStatus400(t, err)
	outcomes["encrypt_disabled"] = kmsErrorOf(t, err)

	_, err = client.GenerateDataKey(ctx, &kms.GenerateDataKeyInput{KeyId: aws.String(disabled), KeySpec: types.DataKeySpecAes256})
	outcomes["generate_data_key_disabled"] = kmsErrorOf(t, err)

	_, err = client.Sign(ctx, &kms.SignInput{KeyId: aws.String(signing), Message: []byte("m"), SigningAlgorithm: types.SigningAlgorithmSpecEcdsaSha256})
	outcomes["sign_disabled"] = kmsErrorOf(t, err)

	_, err = client.Verify(ctx, &kms.VerifyInput{KeyId: aws.String(signing), Message: []byte("m"), Signature: []byte("s"), SigningAlgorithm: types.SigningAlgorithmSpecEcdsaSha256})
	outcomes["verify_disabled"] = kmsErrorOf(t, err)

	_, err = client.EnableKey(ctx, &kms.EnableKeyInput{KeyId: aws.String(pending)})
	outcomes["enable_pending_deletion"] = kmsErrorOf(t, err)

	_, err = client.DisableKey(ctx, &kms.DisableKeyInput{KeyId: aws.String(pending)})
	outcomes["disable_pending_deletion"] = kmsErrorOf(t, err)

	_, err = client.ScheduleKeyDeletion(ctx, &kms.ScheduleKeyDeletionInput{KeyId: aws.String(pending)})
	outcomes["schedule_pending_deletion"] = kmsErrorOf(t, err)

	for _, outcome := range outcomes {
		for _, keyID := range []string{disabled, signing, pending} {
			outcome.Message = strings.ReplaceAll(outcome.Message, keyID, "<KEY_ID>")
		}
	}

	golden.New(t).Assert(t.Name(), outcomes)

	if state := describeKMSKey(t, client, pending).KeyState; state != types.KeyStatePendingDeletion {
		t.Errorf("KeyState = %s after the refused calls, want %s", state, types.KeyStatePendingDeletion)
	}
}

func TestKMS_KeyUsageErrors(t *testing.T) {
	client := newKMSClient(t)
	ctx := t.Context()

	symmetric := createKMSTestKey(t, client, &kms.CreateKeyInput{Description: aws.String("Usage errors symmetric")})
	rsaSign := createKMSTestKey(t, client, &kms.CreateKeyInput{
		Description: aws.String("Usage errors RSA signing"),
		KeyUsage:    types.KeyUsageTypeSignVerify,
		KeySpec:     types.KeySpecRsa2048,
	})
	eccSign := createKMSTestKey(t, client, &kms.CreateKeyInput{
		Description: aws.String("Usage errors ECC signing"),
		KeyUsage:    types.KeyUsageTypeSignVerify,
		KeySpec:     types.KeySpecEccNistP256,
	})
	rsaEncrypt := createKMSTestKey(t, client, &kms.CreateKeyInput{
		Description: aws.String("Usage errors RSA encryption"),
		KeyUsage:    types.KeyUsageTypeEncryptDecrypt,
		KeySpec:     types.KeySpecRsa2048,
	})

	golden.New(t, golden.WithIgnoreFields(kmsKeyDynamicFields...)).Assert(t.Name()+"_rsa_encryption_key", describeKMSKey(t, client, rsaEncrypt))

	publicKey, err := client.GetPublicKey(ctx, &kms.GetPublicKeyInput{KeyId: aws.String(rsaEncrypt)})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata", "KeyId", "PublicKey")).Assert(t.Name()+"_rsa_encryption_public_key", publicKey)

	sign := func(keyID string, algorithm types.SigningAlgorithmSpec) error {
		_, err := client.Sign(ctx, &kms.SignInput{KeyId: aws.String(keyID), Message: []byte("m"), SigningAlgorithm: algorithm})

		return fmt.Errorf("Sign: %w", err)
	}

	outcomes := map[string]*kmsErrorOutcome{
		"sign_with_encryption_key": kmsErrorOf(t, sign(rsaEncrypt, types.SigningAlgorithmSpecRsassaPkcs1V15Sha256)),
		"sign_rsa_with_ecdsa":      kmsErrorOf(t, sign(rsaSign, types.SigningAlgorithmSpecEcdsaSha256)),
		"sign_ecc_with_rsa":        kmsErrorOf(t, sign(eccSign, types.SigningAlgorithmSpecRsassaPssSha256)),
	}

	_, err = client.Verify(ctx, &kms.VerifyInput{KeyId: aws.String(rsaEncrypt), Message: []byte("m"), Signature: []byte("s"), SigningAlgorithm: types.SigningAlgorithmSpecRsassaPkcs1V15Sha256})
	outcomes["verify_with_encryption_key"] = kmsErrorOf(t, err)

	// A refusal, not SignatureValid=false, tells a caller that the algorithm
	// is the wrong one.
	_, err = client.Verify(ctx, &kms.VerifyInput{KeyId: aws.String(rsaSign), Message: []byte("m"), Signature: []byte("s"), SigningAlgorithm: types.SigningAlgorithmSpecEcdsaSha256})
	outcomes["verify_rsa_with_ecdsa"] = kmsErrorOf(t, err)

	_, err = client.Encrypt(ctx, &kms.EncryptInput{KeyId: aws.String(rsaSign), Plaintext: []byte("data")})
	outcomes["encrypt_with_signing_key"] = kmsErrorOf(t, err)

	_, err = client.GenerateDataKey(ctx, &kms.GenerateDataKeyInput{KeyId: aws.String(rsaSign), KeySpec: types.DataKeySpecAes256})
	outcomes["generate_data_key_with_signing_key"] = kmsErrorOf(t, err)

	for _, outcome := range outcomes {
		for _, keyID := range []string{symmetric, rsaSign, eccSign, rsaEncrypt} {
			outcome.Message = strings.ReplaceAll(outcome.Message, keyID, "<KEY_ID>")
		}
	}

	golden.New(t).Assert(t.Name(), outcomes)

	// AWS names this UnsupportedOperationException, so only the failure is
	// checked.
	if _, err := client.GetPublicKey(ctx, &kms.GetPublicKeyInput{KeyId: aws.String(symmetric)}); err == nil {
		t.Error("GetPublicKey of a symmetric key must fail")
	}

	// An algorithm KMS does not define signs nothing, whatever its code.
	requireStatus400(t, sign(eccSign, "ECDSA_SHA_1"))
}

func TestKMS_KeyPolicy(t *testing.T) {
	client := newKMSClient(t)
	ctx := t.Context()

	customPolicy := `{"Version":"2012-10-17","Statement":[{"Sid":"Custom","Effect":"Allow","Principal":{"AWS":"*"},"Action":"kms:*","Resource":"*"}]}`

	keyID := createKMSTestKey(t, client, &kms.CreateKeyInput{Description: aws.String("test-key-policy"), Policy: aws.String(customPolicy)})
	defaulted := createKMSTestKey(t, client, &kms.CreateKeyInput{Description: aws.String("test-default-key-policy")})

	policyOf := func(id string) *kms.GetKeyPolicyOutput {
		t.Helper()

		out, err := client.GetKeyPolicy(ctx, &kms.GetKeyPolicyInput{KeyId: aws.String(id)})
		if err != nil {
			t.Fatal(err)
		}

		return out
	}
	ignore := golden.WithIgnoreFields("ResultMetadata")

	golden.New(t, ignore).Assert(t.Name()+"_default", policyOf(defaulted))
	golden.New(t, ignore).Assert(t.Name()+"_get", policyOf(keyID))

	newPolicy := `{"Version":"2012-10-17","Statement":[{"Sid":"Updated","Effect":"Allow","Principal":{"AWS":"*"},"Action":"kms:Encrypt","Resource":"*"}]}`
	if _, err := client.PutKeyPolicy(ctx, &kms.PutKeyPolicyInput{KeyId: aws.String(keyID), Policy: aws.String(newPolicy)}); err != nil {
		t.Fatal(err)
	}

	golden.New(t, ignore).Assert(t.Name()+"_updated", policyOf(keyID))

	listed, err := client.ListKeyPolicies(ctx, &kms.ListKeyPoliciesInput{KeyId: aws.String(keyID)})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_list", listed)
}

// kmsVerifyOffline verifies signature over digest with the standard library and
// the DER public key, and returns the size of that key in bits.
func kmsVerifyOffline(t *testing.T, publicDER []byte, hash crypto.Hash, digest, signature []byte, pss bool) int {
	t.Helper()

	parsed, err := x509.ParsePKIXPublicKey(publicDER)
	if err != nil {
		t.Fatalf("public key: %v", err)
	}

	switch key := parsed.(type) {
	case *rsa.PublicKey:
		if pss {
			err = rsa.VerifyPSS(key, hash, digest, signature, &rsa.PSSOptions{SaltLength: rsa.PSSSaltLengthEqualsHash})
		} else {
			err = rsa.VerifyPKCS1v15(key, hash, digest, signature)
		}

		if err != nil {
			t.Errorf("signature does not verify: %v", err)
		}

		return key.N.BitLen()
	case *ecdsa.PublicKey:
		if !ecdsa.VerifyASN1(key, digest, signature) {
			t.Error("signature does not verify")
		}

		return key.Curve.Params().BitSize
	default:
		t.Fatalf("public key is %T", parsed)

		return 0
	}
}

func TestKMS_SignVerify(t *testing.T) {
	client := newKMSClient(t)
	ctx := t.Context()

	cases := []struct {
		name      string
		spec      types.KeySpec
		algorithm types.SigningAlgorithmSpec
		hash      crypto.Hash
		bits      int
		pss       bool
	}{
		{"rsa2048_pkcs1_sha256", types.KeySpecRsa2048, types.SigningAlgorithmSpecRsassaPkcs1V15Sha256, crypto.SHA256, 2048, false},
		{"rsa2048_pkcs1_sha512", types.KeySpecRsa2048, types.SigningAlgorithmSpecRsassaPkcs1V15Sha512, crypto.SHA512, 2048, false},
		{"rsa3072_pss_sha384", types.KeySpecRsa3072, types.SigningAlgorithmSpecRsassaPssSha384, crypto.SHA384, 3072, true},
		{"rsa4096_pss_sha256", types.KeySpecRsa4096, types.SigningAlgorithmSpecRsassaPssSha256, crypto.SHA256, 4096, true},
		{"ecc_p256", types.KeySpecEccNistP256, types.SigningAlgorithmSpecEcdsaSha256, crypto.SHA256, 256, false},
		{"ecc_p384", types.KeySpecEccNistP384, types.SigningAlgorithmSpecEcdsaSha384, crypto.SHA384, 384, false},
		{"ecc_p521", types.KeySpecEccNistP521, types.SigningAlgorithmSpecEcdsaSha512, crypto.SHA512, 521, false},
	}

	keys := make(map[types.KeySpec]string)

	for _, tc := range cases {
		keyID, ok := keys[tc.spec]
		if !ok {
			keyID = createKMSTestKey(t, client, &kms.CreateKeyInput{KeyUsage: types.KeyUsageTypeSignVerify, KeySpec: tc.spec})
			keys[tc.spec] = keyID
		}

		metadata := describeKMSKey(t, client, keyID)

		publicKey, err := client.GetPublicKey(ctx, &kms.GetPublicKeyInput{KeyId: aws.String(keyID)})
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}

		golden.New(t, golden.WithIgnoreFields("ResultMetadata", "KeyId", "PublicKey")).Assert(t.Name()+"_"+tc.name+"_public_key", publicKey)

		message := []byte("signed by " + tc.name)
		hasher := tc.hash.New()
		hasher.Write(message)
		digest := hasher.Sum(nil)

		// A RAW message is hashed by KMS; a DIGEST is signed as it is.
		for messageType, input := range map[types.MessageType][]byte{types.MessageTypeRaw: message, types.MessageTypeDigest: digest} {
			signed, err := client.Sign(ctx, &kms.SignInput{KeyId: aws.String(keyID), Message: input, MessageType: messageType, SigningAlgorithm: tc.algorithm})
			if err != nil {
				t.Fatalf("%s %s: %v", tc.name, messageType, err)
			}

			if bits := kmsVerifyOffline(t, publicKey.PublicKey, tc.hash, digest, signed.Signature, tc.pss); bits != tc.bits {
				t.Errorf("%s: key has %d bits, want %d", tc.name, bits, tc.bits)
			}

			verified, err := client.Verify(ctx, &kms.VerifyInput{KeyId: aws.String(keyID), Message: input, MessageType: messageType, Signature: signed.Signature, SigningAlgorithm: tc.algorithm})
			if err != nil {
				t.Fatalf("%s %s: %v", tc.name, messageType, err)
			}

			for operation, got := range map[string]string{"Sign": aws.ToString(signed.KeyId), "Verify": aws.ToString(verified.KeyId)} {
				if got != aws.ToString(metadata.Arn) {
					t.Errorf("%s: %s KeyId = %q, want the key ARN", tc.name, operation, got)
				}
			}

			if !verified.SignatureValid || signed.SigningAlgorithm != tc.algorithm || verified.SigningAlgorithm != tc.algorithm {
				t.Errorf("%s %s: valid=%v, algorithms %q and %q, want a valid %s signature", tc.name, messageType, verified.SignatureValid, signed.SigningAlgorithm, verified.SigningAlgorithm, tc.algorithm)
			}

			_, err = client.Verify(ctx, &kms.VerifyInput{KeyId: aws.String(keyID), Message: []byte("another message"), Signature: signed.Signature, SigningAlgorithm: tc.algorithm})

			var invalid *types.KMSInvalidSignatureException
			if !errors.As(err, &invalid) {
				t.Errorf("%s: Verify of another message = %v, want KMSInvalidSignatureException", tc.name, err)
			}
		}
	}
}

func TestKMS_TagOperations(t *testing.T) {
	client := newKMSClient(t)
	ctx := t.Context()

	keyID := createKMSTestKey(t, client, &kms.CreateKeyInput{
		Description: aws.String("test-tag-operations"),
		Tags:        []types.Tag{{TagKey: aws.String("Env"), TagValue: aws.String("test")}},
	})

	listTags := func() *kms.ListResourceTagsOutput {
		t.Helper()

		out, err := client.ListResourceTags(ctx, &kms.ListResourceTagsInput{KeyId: aws.String(keyID)})
		if err != nil {
			t.Fatal(err)
		}

		return out
	}
	ignore := golden.WithIgnoreFields("ResultMetadata")

	golden.New(t, ignore).Assert(t.Name()+"_initial", listTags())

	// TagResource adds tags and overwrites the value of one that exists.
	if _, err := client.TagResource(ctx, &kms.TagResourceInput{
		KeyId: aws.String(keyID),
		Tags: []types.Tag{
			{TagKey: aws.String("Team"), TagValue: aws.String("platform")},
			{TagKey: aws.String("Env"), TagValue: aws.String("prod")},
		},
	}); err != nil {
		t.Fatal(err)
	}

	golden.New(t, ignore).Assert(t.Name()+"_after_tag", listTags())

	if _, err := client.UntagResource(ctx, &kms.UntagResourceInput{KeyId: aws.String(keyID), TagKeys: []string{"Team"}}); err != nil {
		t.Fatal(err)
	}

	golden.New(t, ignore).Assert(t.Name()+"_after_untag", listTags())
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
	requireDaysAway(t, status.NextRotationDate, 90)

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

	updateOut, err := client.UpdateKeyDescription(ctx, &kms.UpdateKeyDescriptionInput{
		KeyId:       aws.String(keyID),
		Description: aws.String("After update"),
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_update", updateOut)

	golden.New(t, golden.WithIgnoreFields(kmsKeyDynamicFields...)).Assert(t.Name()+"_described", describeKMSKey(t, client, keyID))

	// An empty description is valid and clears the description.
	if _, err := client.UpdateKeyDescription(ctx, &kms.UpdateKeyDescriptionInput{
		KeyId:       aws.String(keyID),
		Description: aws.String(""),
	}); err != nil {
		t.Fatal(err)
	}

	if got := aws.ToString(describeKMSKey(t, client, keyID).Description); got != "" {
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
	if got := aws.ToString(describeKMSKey(t, client, aliasName).KeyId); got != second {
		t.Errorf("alias resolves to %q, want %q", got, second)
	}

	for keyID, want := range map[string]int{first: 0, second: 1} {
		listed, err := client.ListAliases(ctx, &kms.ListAliasesInput{KeyId: aws.String(keyID)})
		if err != nil {
			t.Fatal(err)
		}

		if len(listed.Aliases) != want {
			t.Errorf("aliases of %s = %+v, want %d", keyID, listed.Aliases, want)
		}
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
	if got := aws.ToString(describeKMSKey(t, client, aliasName).KeyId); got != keyID {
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
		if got := aws.ToString(describeKMSKey(t, client, aliasName).KeyId); got != wantKey {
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

	keyID := createKMSTestKey(t, client, &kms.CreateKeyInput{Description: aws.String("Test multi-Region key"), MultiRegion: aws.Bool(true)})

	if !strings.HasPrefix(keyID, "mrk-") {
		t.Errorf("KeyId = %q, want the mrk- prefix of a multi-Region key", keyID)
	}

	described := describeKMSKey(t, client, keyID)

	cfg := described.MultiRegionConfiguration
	if cfg == nil || cfg.PrimaryKey == nil || aws.ToString(cfg.PrimaryKey.Arn) != aws.ToString(described.Arn) {
		t.Fatalf("MultiRegionConfiguration = %+v, want the key %s as primary", cfg, aws.ToString(described.Arn))
	}

	golden.New(t, golden.WithIgnoreFields(kmsKeyDynamicFields...)).Assert(t.Name(), described)

	// The mrk- ID has its own form, and a ciphertext has to carry it.
	encrypted, err := client.Encrypt(t.Context(), &kms.EncryptInput{KeyId: aws.String(keyID), Plaintext: []byte("multi-Region")})
	if err != nil {
		t.Fatal(err)
	}

	decrypted, err := client.Decrypt(t.Context(), &kms.DecryptInput{CiphertextBlob: encrypted.CiphertextBlob})
	if err != nil {
		t.Fatal(err)
	}

	if string(decrypted.Plaintext) != "multi-Region" {
		t.Errorf("Decrypt = %q, want the plaintext that was encrypted", decrypted.Plaintext)
	}
}

func TestKMS_EncryptionContext(t *testing.T) {
	client := newKMSClient(t)
	ctx := t.Context()

	keyID := createKMSTestKey(t, client, &kms.CreateKeyInput{Description: aws.String("Encryption context")})
	plaintext := []byte("bound to a context")
	bound := map[string]string{"purpose": "test", "tenant": "a"}

	// SDKs may name the default algorithm; a context is valid with it.
	encrypted, err := client.Encrypt(ctx, &kms.EncryptInput{
		KeyId: aws.String(keyID), Plaintext: plaintext, EncryptionContext: bound,
		EncryptionAlgorithm: types.EncryptionAlgorithmSpecSymmetricDefault,
	})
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

// readAllKeys follows the markers of ListKeys in pages of limit keys, and fails
// the test unless each entry holds the ARN of its key.
func readAllKeys(t *testing.T, client *kms.Client, limit int32) []string {
	t.Helper()

	var (
		keyIDs []string
		marker *string
	)

	// Stops a marker that does not move on.
	seen := make(map[string]bool)

	for {
		out, err := client.ListKeys(t.Context(), &kms.ListKeysInput{Limit: aws.Int32(limit), Marker: marker})
		if err != nil {
			t.Fatal(err)
		}

		for _, key := range out.Keys {
			keyID := aws.ToString(key.KeyId)
			if seen[keyID] {
				t.Fatalf("ListKeys listed %s twice", keyID)
			}

			seen[keyID] = true

			if !strings.HasSuffix(aws.ToString(key.KeyArn), ":key/"+keyID) {
				t.Errorf("KeyArn of %s = %q", keyID, aws.ToString(key.KeyArn))
			}

			keyIDs = append(keyIDs, keyID)
		}

		if !out.Truncated {
			return keyIDs
		}

		marker = out.NextMarker
	}
}

func TestKMS_ListKeysPaging(t *testing.T) {
	client := newKMSClient(t)
	ctx := t.Context()

	// One key more than the default page holds.
	own := make([]string, 101)
	for i := range own {
		own[i] = createPagingKey(t, client)
	}

	// Other tests leave keys behind, so nothing here depends on how many there are.
	defaultPage, err := client.ListKeys(ctx, &kms.ListKeysInput{})
	if err != nil {
		t.Fatal(err)
	}

	if len(defaultPage.Keys) != 100 || !defaultPage.Truncated || defaultPage.NextMarker == nil {
		t.Errorf("default page = %d keys, truncated=%v; want 100 keys and a marker", len(defaultPage.Keys), defaultPage.Truncated)
	}

	all := readAllKeys(t, client, 1000)
	for _, keyID := range own {
		if !slices.Contains(all, keyID) {
			t.Errorf("key %s is not listed", keyID)
		}
	}

	if !slices.Equal(all, readAllKeys(t, client, 7)) {
		t.Error("pages of seven keys do not list the keys in the order of larger pages")
	}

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

	// ListResourceTags takes a larger limit than it ever fills.
	if keys, _, _ := list(t, 1000, nil); len(keys) != 3 {
		t.Errorf("tags with Limit 1000 = %v, want all three", keys)
	}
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

	for range 2 {
		if _, err := client.RotateKeyOnDemand(ctx, &kms.RotateKeyOnDemandInput{KeyId: aws.String(keyID)}); err != nil {
			t.Fatal(err)
		}
	}

	rotations, err := client.ListKeyRotations(ctx, &kms.ListKeyRotationsInput{KeyId: aws.String(keyID), Limit: aws.Int32(1)})
	if err != nil {
		t.Fatal(err)
	}

	_, err = client.ListKeyRotations(ctx, &kms.ListKeyRotationsInput{KeyId: aws.String(otherKeyID), Marker: rotations.NextMarker})
	assertAPIErrorCode(t, err, "InvalidMarkerException")
}
