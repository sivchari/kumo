//go:build integration

package integration

import (
	"fmt"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/kms"
	"github.com/aws/aws-sdk-go-v2/service/kms/types"
	"github.com/sivchari/golden"
)

// createKMSTestAlias points a new alias at keyID, deletes it when the test ends
// and returns its name and ARN.
func createKMSTestAlias(t *testing.T, client *kms.Client, prefix, keyID string) (name, arn string) {
	t.Helper()

	name = uniqueName("alias/" + prefix)

	if _, err := client.CreateAlias(t.Context(), &kms.CreateAliasInput{AliasName: aws.String(name), TargetKeyId: aws.String(keyID)}); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteAlias(t.Context(), &kms.DeleteAliasInput{AliasName: aws.String(name)})
	})

	keyARN := aws.ToString(describeKMSKey(t, client, keyID).Arn)

	return name, keyARN[:strings.LastIndex(keyARN, "key/")] + name
}

// Programs configured with an alias ARN reach the key the alias points at.
func TestKMS_AliasARN(t *testing.T) {
	client := newKMSClient(t)
	ctx := t.Context()

	keyID := createKMSTestKey(t, client, &kms.CreateKeyInput{Description: aws.String("Alias ARN")})
	_, aliasARN := createKMSTestAlias(t, client, "alias-arn", keyID)

	if got := aws.ToString(describeKMSKey(t, client, aliasARN).KeyId); got != keyID {
		t.Errorf("DescribeKey(alias ARN) = key %s, want %s", got, keyID)
	}

	encrypted, err := client.Encrypt(ctx, &kms.EncryptInput{KeyId: aws.String(aliasARN), Plaintext: []byte("by alias ARN")})
	if err != nil {
		t.Fatal(err)
	}

	decrypted, err := client.Decrypt(ctx, &kms.DecryptInput{KeyId: aws.String(aliasARN), CiphertextBlob: encrypted.CiphertextBlob})
	if err != nil {
		t.Fatal(err)
	}

	if string(decrypted.Plaintext) != "by alias ARN" {
		t.Errorf("Plaintext = %q", decrypted.Plaintext)
	}
}

// The operations that manage a key take its ID or ARN only, so a program that
// names an alias there must not change the key behind it.
func TestKMS_AliasNotAccepted(t *testing.T) {
	client := newKMSClient(t)
	ctx := t.Context()

	keyID := createKMSTestKey(t, client, &kms.CreateKeyInput{Description: aws.String("Alias not accepted")})
	alias, aliasARN := createKMSTestAlias(t, client, "not-accepted", keyID)
	outcomes := make(map[string]*kmsErrorOutcome)

	_, err := client.DisableKey(ctx, &kms.DisableKeyInput{KeyId: aws.String(alias)})
	outcomes["disable"] = kmsErrorOf(t, err)

	_, err = client.EnableKey(ctx, &kms.EnableKeyInput{KeyId: aws.String(aliasARN)})
	outcomes["enable_by_alias_arn"] = kmsErrorOf(t, err)

	_, err = client.ScheduleKeyDeletion(ctx, &kms.ScheduleKeyDeletionInput{KeyId: aws.String(alias)})
	outcomes["schedule_deletion"] = kmsErrorOf(t, err)

	_, err = client.PutKeyPolicy(ctx, &kms.PutKeyPolicyInput{KeyId: aws.String(alias), Policy: aws.String("{}")})
	outcomes["put_policy"] = kmsErrorOf(t, err)

	_, err = client.GetKeyPolicy(ctx, &kms.GetKeyPolicyInput{KeyId: aws.String(alias)})
	outcomes["get_policy"] = kmsErrorOf(t, err)

	_, err = client.ListKeyPolicies(ctx, &kms.ListKeyPoliciesInput{KeyId: aws.String(alias)})
	outcomes["list_policies"] = kmsErrorOf(t, err)

	_, err = client.TagResource(ctx, &kms.TagResourceInput{KeyId: aws.String(alias), Tags: []types.Tag{{TagKey: aws.String("k"), TagValue: aws.String("v")}}})
	outcomes["tag"] = kmsErrorOf(t, err)

	_, err = client.ListResourceTags(ctx, &kms.ListResourceTagsInput{KeyId: aws.String(alias)})
	outcomes["list_tags"] = kmsErrorOf(t, err)

	_, err = client.EnableKeyRotation(ctx, &kms.EnableKeyRotationInput{KeyId: aws.String(alias)})
	outcomes["enable_rotation"] = kmsErrorOf(t, err)

	_, err = client.RotateKeyOnDemand(ctx, &kms.RotateKeyOnDemandInput{KeyId: aws.String(alias)})
	outcomes["rotate"] = kmsErrorOf(t, err)

	_, err = client.UpdateKeyDescription(ctx, &kms.UpdateKeyDescriptionInput{KeyId: aws.String(alias), Description: aws.String("changed")})
	outcomes["update_description"] = kmsErrorOf(t, err)

	_, err = client.ListAliases(ctx, &kms.ListAliasesInput{KeyId: aws.String(alias)})
	outcomes["list_aliases"] = kmsErrorOf(t, err)

	_, err = client.CreateAlias(ctx, &kms.CreateAliasInput{AliasName: aws.String(uniqueName("alias/of-an-alias")), TargetKeyId: aws.String(alias)})
	outcomes["create_alias_target"] = kmsErrorOf(t, err)

	golden.New(t).Assert(t.Name(), outcomes)

	key := describeKMSKey(t, client, keyID)
	if !key.Enabled || aws.ToString(key.Description) != "Alias not accepted" {
		t.Errorf("key after the refused calls: enabled %v, description %q", key.Enabled, aws.ToString(key.Description))
	}
}

// What KMS refuses to encrypt or decrypt must not work against kumo either: a
// program would only find out once it runs against AWS.
func TestKMS_EncryptionRequestErrors(t *testing.T) {
	client := newKMSClient(t)
	ctx := t.Context()

	keyID := createKMSTestKey(t, client, &kms.CreateKeyInput{Description: aws.String("Encryption request errors")})
	pair := createKMSTestKey(t, client, &kms.CreateKeyInput{
		Description: aws.String("Encryption request errors RSA"),
		KeySpec:     types.KeySpecRsa2048,
		KeyUsage:    types.KeyUsageTypeEncryptDecrypt,
	})

	// The largest plaintext KMS takes still works.
	sealed, err := client.Encrypt(ctx, &kms.EncryptInput{KeyId: aws.String(keyID), Plaintext: make([]byte, 4096)})
	if err != nil {
		t.Fatal(err)
	}

	encrypt := func(keyID string, size int, algorithm types.EncryptionAlgorithmSpec) *kmsErrorOutcome {
		_, err := client.Encrypt(ctx, &kms.EncryptInput{KeyId: aws.String(keyID), Plaintext: make([]byte, size), EncryptionAlgorithm: algorithm})

		return kmsErrorOf(t, err)
	}
	decrypt := func(input *kms.DecryptInput) *kmsErrorOutcome {
		_, err := client.Decrypt(ctx, input)

		return kmsErrorOf(t, err)
	}
	reEncrypt := func(source, destination types.EncryptionAlgorithmSpec) *kmsErrorOutcome {
		_, err := client.ReEncrypt(ctx, &kms.ReEncryptInput{
			CiphertextBlob:                 sealed.CiphertextBlob,
			DestinationKeyId:               aws.String(keyID),
			SourceEncryptionAlgorithm:      source,
			DestinationEncryptionAlgorithm: destination,
		})

		return kmsErrorOf(t, err)
	}

	golden.New(t).Assert(t.Name(), map[string]*kmsErrorOutcome{
		"encrypt_nothing":                 encrypt(keyID, 0, ""),
		"encrypt_too_much":                encrypt(keyID, 4097, ""),
		"encrypt_unknown_algorithm":       encrypt(keyID, 1, "AES_ECB"),
		"encrypt_rsa_algorithm_symmetric": encrypt(keyID, 1, types.EncryptionAlgorithmSpecRsaesOaepSha256),
		"encrypt_pair_default_algorithm":  encrypt(pair, 1, ""),
		"encrypt_pair_unsupported":        encrypt(pair, 1, types.EncryptionAlgorithmSpecRsaesOaepSha256),
		"decrypt_too_much":                decrypt(&kms.DecryptInput{CiphertextBlob: make([]byte, 6145)}),
		"decrypt_rsa_algorithm_symmetric": decrypt(&kms.DecryptInput{CiphertextBlob: sealed.CiphertextBlob, EncryptionAlgorithm: types.EncryptionAlgorithmSpecRsaesOaepSha1}),
		"decrypt_pair_unsupported":        decrypt(&kms.DecryptInput{CiphertextBlob: sealed.CiphertextBlob, KeyId: aws.String(pair), EncryptionAlgorithm: types.EncryptionAlgorithmSpecRsaesOaepSha256}),
		"re_encrypt_wrong_source":         reEncrypt(types.EncryptionAlgorithmSpecRsaesOaepSha256, ""),
		"re_encrypt_wrong_destination":    reEncrypt("", types.EncryptionAlgorithmSpecRsaesOaepSha256),
		"re_encrypt_unknown_destination":  reEncrypt("", "AES_ECB"),
	})
}

// A signature that kumo produces and KMS would refuse to produce leads a
// program to believe its signing works.
func TestKMS_SigningRequestErrors(t *testing.T) {
	client := newKMSClient(t)
	ctx := t.Context()

	ecc := createKMSTestKey(t, client, &kms.CreateKeyInput{
		Description: aws.String("Signing request errors ECC"),
		KeySpec:     types.KeySpecEccNistP256,
		KeyUsage:    types.KeyUsageTypeSignVerify,
	})
	rsaKey := createKMSTestKey(t, client, &kms.CreateKeyInput{
		Description: aws.String("Signing request errors RSA"),
		KeySpec:     types.KeySpecRsa2048,
		KeyUsage:    types.KeyUsageTypeSignVerify,
	})

	sign := func(keyID string, size int, messageType types.MessageType, algorithm types.SigningAlgorithmSpec) *kmsErrorOutcome {
		_, err := client.Sign(ctx, &kms.SignInput{KeyId: aws.String(keyID), Message: make([]byte, size), MessageType: messageType, SigningAlgorithm: algorithm})

		return kmsErrorOf(t, err)
	}

	_, err := client.Verify(ctx, &kms.VerifyInput{KeyId: aws.String(ecc), Message: []byte("m"), Signature: []byte("s"), SigningAlgorithm: types.SigningAlgorithmSpecEcdsaSha512})
	verifyOtherCurve := kmsErrorOf(t, err)

	_, err = client.Verify(ctx, &kms.VerifyInput{KeyId: aws.String(ecc), Message: []byte("m"), Signature: make([]byte, 6145), SigningAlgorithm: types.SigningAlgorithmSpecEcdsaSha256})
	verifyLongSignature := kmsErrorOf(t, err)

	golden.New(t).Assert(t.Name(), map[string]*kmsErrorOutcome{
		"message_empty":             sign(ecc, 0, "", types.SigningAlgorithmSpecEcdsaSha256),
		"message_too_long":          sign(ecc, 4097, "", types.SigningAlgorithmSpecEcdsaSha256),
		"algorithm_unknown":         sign(ecc, 1, "", "ECDSA_SHA_1"),
		"algorithm_of_other_curve":  sign(ecc, 1, "", types.SigningAlgorithmSpecEcdsaSha384),
		"algorithm_of_other_family": sign(rsaKey, 1, "", types.SigningAlgorithmSpecEcdsaSha256),
		"digest_of_other_length":    sign(ecc, 48, types.MessageTypeDigest, types.SigningAlgorithmSpecEcdsaSha256),
		"message_type_unknown":      sign(ecc, 32, "HASHED", types.SigningAlgorithmSpecEcdsaSha256),
		"message_type_external_mu":  sign(ecc, 32, types.MessageTypeExternalMu, types.SigningAlgorithmSpecEcdsaSha256),
		"verify_other_curve":        verifyOtherCurve,
		"verify_signature_too_long": verifyLongSignature,
	})
}

// A dry run asks whether a request would succeed. Doing the work and answering
// normally hands out data keys and signatures the caller did not ask for.
func TestKMS_DryRun(t *testing.T) {
	client := newKMSClient(t)
	ctx := t.Context()

	keyID := createKMSTestKey(t, client, &kms.CreateKeyInput{Description: aws.String("Dry run")})
	disabled := createKMSTestKey(t, client, &kms.CreateKeyInput{Description: aws.String("Dry run disabled")})
	signing := createKMSTestKey(t, client, &kms.CreateKeyInput{
		Description: aws.String("Dry run signing"),
		KeySpec:     types.KeySpecEccNistP256,
		KeyUsage:    types.KeyUsageTypeSignVerify,
	})

	if _, err := client.DisableKey(ctx, &kms.DisableKeyInput{KeyId: aws.String(disabled)}); err != nil {
		t.Fatal(err)
	}

	sealed, err := client.Encrypt(ctx, &kms.EncryptInput{KeyId: aws.String(keyID), Plaintext: []byte("data")})
	if err != nil {
		t.Fatal(err)
	}

	message := []byte("message")

	signed, err := client.Sign(ctx, &kms.SignInput{KeyId: aws.String(signing), Message: message, SigningAlgorithm: types.SigningAlgorithmSpecEcdsaSha256})
	if err != nil {
		t.Fatal(err)
	}

	outcomes := make(map[string]*kmsErrorOutcome)
	dry := aws.Bool(true)

	_, err = client.Encrypt(ctx, &kms.EncryptInput{KeyId: aws.String(keyID), Plaintext: []byte("data"), DryRun: dry})
	outcomes["encrypt"] = kmsErrorOf(t, err)

	_, err = client.Encrypt(ctx, &kms.EncryptInput{KeyId: aws.String(disabled), Plaintext: []byte("data"), DryRun: dry})
	outcomes["encrypt_disabled_key"] = kmsErrorOf(t, err)

	_, err = client.Decrypt(ctx, &kms.DecryptInput{CiphertextBlob: sealed.CiphertextBlob, DryRun: dry})
	outcomes["decrypt"] = kmsErrorOf(t, err)

	_, err = client.ReEncrypt(ctx, &kms.ReEncryptInput{CiphertextBlob: sealed.CiphertextBlob, DestinationKeyId: aws.String(keyID), DryRun: dry})
	outcomes["re_encrypt"] = kmsErrorOf(t, err)

	_, err = client.GenerateDataKey(ctx, &kms.GenerateDataKeyInput{KeyId: aws.String(keyID), KeySpec: types.DataKeySpecAes256, DryRun: dry})
	outcomes["generate_data_key"] = kmsErrorOf(t, err)

	_, err = client.GenerateDataKeyWithoutPlaintext(ctx, &kms.GenerateDataKeyWithoutPlaintextInput{KeyId: aws.String(keyID), KeySpec: types.DataKeySpecAes256, DryRun: dry})
	outcomes["generate_data_key_without_plaintext"] = kmsErrorOf(t, err)

	_, err = client.Sign(ctx, &kms.SignInput{KeyId: aws.String(signing), Message: message, SigningAlgorithm: types.SigningAlgorithmSpecEcdsaSha256, DryRun: dry})
	outcomes["sign"] = kmsErrorOf(t, err)

	verify := &kms.VerifyInput{KeyId: aws.String(signing), Message: message, Signature: signed.Signature, SigningAlgorithm: types.SigningAlgorithmSpecEcdsaSha256, DryRun: dry}
	_, err = client.Verify(ctx, verify)
	outcomes["verify"] = kmsErrorOf(t, err)

	verify.Message = []byte("another message")
	_, err = client.Verify(ctx, verify)
	outcomes["verify_wrong_signature"] = kmsErrorOf(t, err)

	golden.New(t).Assert(t.Name(), outcomes)
}

// A grant token kumo never issued is a token KMS would refuse.
func TestKMS_GrantTokens(t *testing.T) {
	client := newKMSClient(t)
	ctx := t.Context()

	keyID := createKMSTestKey(t, client, &kms.CreateKeyInput{Description: aws.String("Grant tokens")})
	grant := createKMSTestGrant(t, client, &kms.CreateGrantInput{
		KeyId:            aws.String(keyID),
		GranteePrincipal: aws.String(kmsGranteeARN),
		Operations:       []types.GrantOperation{types.GrantOperationEncrypt},
	})
	encrypt := func(tokens ...string) error {
		_, err := client.Encrypt(ctx, &kms.EncryptInput{KeyId: aws.String(keyID), Plaintext: []byte("data"), GrantTokens: tokens})

		return err
	}

	if err := encrypt(aws.ToString(grant.GrantToken)); err != nil {
		t.Fatalf("Encrypt with an issued grant token: %v", err)
	}

	invented := kmsErrorOf(t, encrypt("not-a-token"))

	if _, err := client.RevokeGrant(ctx, &kms.RevokeGrantInput{KeyId: aws.String(keyID), GrantId: grant.GrantId}); err != nil {
		t.Fatal(err)
	}

	_, err := client.DescribeKey(ctx, &kms.DescribeKeyInput{KeyId: aws.String(keyID), GrantTokens: []string{aws.ToString(grant.GrantToken)}})

	golden.New(t).Assert(t.Name(), map[string]*kmsErrorOutcome{
		"invented":      invented,
		"revoked_grant": kmsErrorOf(t, err),
	})
}

// A key pending deletion refuses what would use or change it, so that a program
// still depending on it finds out, and allows what KMS documents it allows.
func TestKMS_PendingDeletionKey(t *testing.T) {
	client := newKMSClient(t)
	ctx := t.Context()

	keyID := createKMSTestKey(t, client, &kms.CreateKeyInput{Description: aws.String("Pending deletion")})
	signing := createKMSTestKey(t, client, &kms.CreateKeyInput{
		Description: aws.String("Pending deletion signing"),
		KeyUsage:    types.KeyUsageTypeSignVerify,
		KeySpec:     types.KeySpecEccNistP256,
	})

	grant := createKMSTestGrant(t, client, &kms.CreateGrantInput{
		KeyId:            aws.String(keyID),
		GranteePrincipal: aws.String(kmsGranteeARN),
		Operations:       []types.GrantOperation{types.GrantOperationEncrypt},
	})
	revoked := createKMSTestGrant(t, client, &kms.CreateGrantInput{
		KeyId:            aws.String(keyID),
		GranteePrincipal: aws.String(kmsGranteeARN),
		Operations:       []types.GrantOperation{types.GrantOperationDecrypt},
	})

	if _, err := client.EnableKeyRotation(ctx, &kms.EnableKeyRotationInput{KeyId: aws.String(keyID)}); err != nil {
		t.Fatal(err)
	}

	for _, id := range []string{keyID, signing} {
		if _, err := client.ScheduleKeyDeletion(ctx, &kms.ScheduleKeyDeletionInput{KeyId: aws.String(id)}); err != nil {
			t.Fatal(err)
		}
	}

	outcomes := make(map[string]*kmsErrorOutcome)

	_, err := client.Encrypt(ctx, &kms.EncryptInput{KeyId: aws.String(keyID), Plaintext: []byte("data")})
	outcomes["encrypt"] = kmsErrorOf(t, err)

	_, err = client.GenerateDataKey(ctx, &kms.GenerateDataKeyInput{KeyId: aws.String(keyID), KeySpec: types.DataKeySpecAes256})
	outcomes["generate_data_key"] = kmsErrorOf(t, err)

	_, err = client.Sign(ctx, &kms.SignInput{KeyId: aws.String(signing), Message: []byte("m"), SigningAlgorithm: types.SigningAlgorithmSpecEcdsaSha256})
	outcomes["sign"] = kmsErrorOf(t, err)

	_, err = client.GetPublicKey(ctx, &kms.GetPublicKeyInput{KeyId: aws.String(signing)})
	outcomes["get_public_key"] = kmsErrorOf(t, err)

	_, err = client.CreateAlias(ctx, &kms.CreateAliasInput{AliasName: aws.String(uniqueName("alias/pending-deletion")), TargetKeyId: aws.String(keyID)})
	outcomes["create_alias"] = kmsErrorOf(t, err)

	_, err = client.TagResource(ctx, &kms.TagResourceInput{KeyId: aws.String(keyID), Tags: []types.Tag{{TagKey: aws.String("k"), TagValue: aws.String("v")}}})
	outcomes["tag"] = kmsErrorOf(t, err)

	_, err = client.UntagResource(ctx, &kms.UntagResourceInput{KeyId: aws.String(keyID), TagKeys: []string{"k"}})
	outcomes["untag"] = kmsErrorOf(t, err)

	golden.New(t).Assert(t.Name(), outcomes)

	status, err := client.GetKeyRotationStatus(ctx, &kms.GetKeyRotationStatusInput{KeyId: aws.String(keyID)})
	if err != nil {
		t.Fatal(err)
	}

	if status.KeyRotationEnabled {
		t.Error("KeyRotationEnabled = true for a key pending deletion")
	}

	if _, err := client.ListKeyRotations(ctx, &kms.ListKeyRotationsInput{KeyId: aws.String(keyID)}); err != nil {
		t.Errorf("ListKeyRotations: %v", err)
	}

	if _, err := client.RetireGrant(ctx, &kms.RetireGrantInput{GrantToken: grant.GrantToken}); err != nil {
		t.Errorf("RetireGrant: %v", err)
	}

	if _, err := client.RevokeGrant(ctx, &kms.RevokeGrantInput{KeyId: aws.String(keyID), GrantId: revoked.GrantId}); err != nil {
		t.Errorf("RevokeGrant: %v", err)
	}
}

// A policy, alias name or tag KMS would refuse must not be stored: a deployment
// that passes against kumo would fail against AWS.
func TestKMS_MetadataRequestErrors(t *testing.T) {
	client := newKMSClient(t)
	ctx := t.Context()

	keyID := createKMSTestKey(t, client, &kms.CreateKeyInput{Description: aws.String("Metadata request errors")})
	policy := func(document string) *kmsErrorOutcome {
		_, err := client.PutKeyPolicy(ctx, &kms.PutKeyPolicyInput{KeyId: aws.String(keyID), Policy: aws.String(document)})

		return kmsErrorOf(t, err)
	}
	alias := func(name string) *kmsErrorOutcome {
		_, err := client.CreateAlias(ctx, &kms.CreateAliasInput{AliasName: aws.String(name), TargetKeyId: aws.String(keyID)})

		return kmsErrorOf(t, err)
	}
	tag := func(tags ...types.Tag) *kmsErrorOutcome {
		_, err := client.TagResource(ctx, &kms.TagResourceInput{KeyId: aws.String(keyID), Tags: tags})

		return kmsErrorOf(t, err)
	}
	named := func(key, value string) types.Tag {
		return types.Tag{TagKey: aws.String(key), TagValue: aws.String(value)}
	}

	tooMany := make([]types.Tag, 51)
	for i := range tooMany {
		tooMany[i] = named(fmt.Sprintf("tag-%d", i), "v")
	}

	_, err := client.GetKeyPolicy(ctx, &kms.GetKeyPolicyInput{KeyId: aws.String(keyID), PolicyName: aws.String("other")})
	getOtherPolicy := kmsErrorOf(t, err)

	_, err = client.PutKeyPolicy(ctx, &kms.PutKeyPolicyInput{KeyId: aws.String(keyID), PolicyName: aws.String("other"), Policy: aws.String("{}")})
	putOtherPolicy := kmsErrorOf(t, err)

	_, err = client.CreateKey(ctx, &kms.CreateKeyInput{Policy: aws.String("not a policy")})
	createBadPolicy := kmsErrorOf(t, err)

	_, err = client.CreateKey(ctx, &kms.CreateKeyInput{Tags: []types.Tag{named("aws:team", "a")}})
	createReservedTag := kmsErrorOf(t, err)

	const statement = `{"Version":"2012-10-17","Statement":[%s]}`

	golden.New(t).Assert(t.Name(), map[string]*kmsErrorOutcome{
		"policy_not_json":          policy("not a policy"),
		"policy_without_statement": policy(`{"Version":"2012-10-17"}`),
		"policy_empty_statements":  policy(fmt.Sprintf(statement, "")),
		"policy_unknown_version":   policy(`{"Version":"2020-01-01","Statement":{"Effect":"Allow","Principal":"*"}}`),
		"policy_unknown_effect":    policy(fmt.Sprintf(statement, `{"Effect":"Permit","Principal":"*","Action":"kms:*","Resource":"*"}`)),
		"policy_without_principal": policy(fmt.Sprintf(statement, `{"Effect":"Allow","Action":"kms:*","Resource":"*"}`)),
		"policy_empty_principal":   policy(fmt.Sprintf(statement, `{"Effect":"Allow","Principal":{},"Action":"kms:*","Resource":"*"}`)),
		"get_other_policy_name":    getOtherPolicy,
		"put_other_policy_name":    putOtherPolicy,
		"create_key_bad_policy":    createBadPolicy,
		"alias_without_prefix":     alias("my-alias"),
		"alias_prefix_only":        alias("alias/"),
		"alias_with_space":         alias("alias/has space"),
		"alias_reserved_for_aws":   alias("alias/aws/mine"),
		"tag_empty_key":            tag(named("", "v")),
		"tag_long_value":           tag(named("k", strings.Repeat("v", 257))),
		"tag_reserved_prefix":      tag(named("AWS:team", "a")),
		"tag_duplicate_keys":       tag(named("k", "1"), named("k", "2")),
		"tag_too_many":             tag(tooMany...),
		"create_key_reserved_tag":  createReservedTag,
	})

	// None of the refused tags were stored.
	tags, err := client.ListResourceTags(ctx, &kms.ListResourceTagsInput{KeyId: aws.String(keyID)})
	if err != nil {
		t.Fatal(err)
	}

	if len(tags.Tags) != 0 {
		t.Errorf("tags after refused calls: %v", tags.Tags)
	}
}

// A key that KMS would not create, or a request kumo cannot fulfil, must fail
// here rather than only against AWS.
func TestKMS_CreateKeyRequestErrors(t *testing.T) {
	client := newKMSClient(t)
	ctx := t.Context()

	create := func(input *kms.CreateKeyInput) *kmsErrorOutcome {
		_, err := client.CreateKey(ctx, input)

		return kmsErrorOf(t, err)
	}
	keyID := createKMSTestKey(t, client, &kms.CreateKeyInput{Description: aws.String("Create key errors")})
	recipient := &types.RecipientInfo{AttestationDocument: []byte("document"), KeyEncryptionAlgorithm: types.KeyEncryptionMechanismRsaesOaepSha256}

	_, err := client.GenerateDataKey(ctx, &kms.GenerateDataKeyInput{KeyId: aws.String(keyID), KeySpec: types.DataKeySpecAes256, Recipient: recipient})
	dataKeyForRecipient := kmsErrorOf(t, err)

	_, err = client.GenerateRandom(ctx, &kms.GenerateRandomInput{NumberOfBytes: aws.Int32(32), Recipient: recipient})
	randomForRecipient := kmsErrorOf(t, err)

	golden.New(t).Assert(t.Name(), map[string]*kmsErrorOutcome{
		"rsa_without_usage":      create(&kms.CreateKeyInput{KeySpec: types.KeySpecRsa2048}),
		"ecc_for_encryption":     create(&kms.CreateKeyInput{KeySpec: types.KeySpecEccNistP256, KeyUsage: types.KeyUsageTypeEncryptDecrypt}),
		"symmetric_for_signing":  create(&kms.CreateKeyInput{KeyUsage: types.KeyUsageTypeSignVerify}),
		"unknown_key_spec":       create(&kms.CreateKeyInput{KeySpec: "RSA_1024", KeyUsage: types.KeyUsageTypeSignVerify}),
		"unsupported_key_spec":   create(&kms.CreateKeyInput{KeySpec: types.KeySpecEccSecgP256k1, KeyUsage: types.KeyUsageTypeSignVerify}),
		"two_key_specs":          create(&kms.CreateKeyInput{KeySpec: types.KeySpecRsa2048, CustomerMasterKeySpec: types.CustomerMasterKeySpecRsa4096, KeyUsage: types.KeyUsageTypeSignVerify}),
		"unknown_origin":         create(&kms.CreateKeyInput{Origin: "ELSEWHERE"}),
		"cloudhsm_origin":        create(&kms.CreateKeyInput{Origin: types.OriginTypeAwsCloudhsm}),
		"custom_key_store":       create(&kms.CreateKeyInput{CustomKeyStoreId: aws.String("cks-1234567890abcdef0")}),
		"data_key_for_recipient": dataKeyForRecipient,
		"random_for_recipient":   randomForRecipient,
	})

	// The message repeats the description, so only the code is compared.
	if got := create(&kms.CreateKeyInput{Description: aws.String(strings.Repeat("d", 8193))}).Code; got != "ValidationException" {
		t.Errorf("CreateKey with a description of 8193 characters = %s, want ValidationException", got)
	}

	// The deprecated name of KeySpec still picks the key.
	signing := createKMSTestKey(t, client, &kms.CreateKeyInput{CustomerMasterKeySpec: types.CustomerMasterKeySpecEccNistP384, KeyUsage: types.KeyUsageTypeSignVerify})
	if spec := describeKMSKey(t, client, signing).KeySpec; spec != types.KeySpecEccNistP384 {
		t.Errorf("KeySpec = %s for CustomerMasterKeySpec ECC_NIST_P384", spec)
	}
}

// CancelKeyDeletion is the only way back for a key scheduled for deletion by
// mistake.
func TestKMS_CancelKeyDeletion(t *testing.T) {
	client := newKMSClient(t)
	ctx := t.Context()

	keyID := createKMSTestKey(t, client, &kms.CreateKeyInput{Description: aws.String("Cancel deletion")})
	external := createKMSTestKey(t, client, &kms.CreateKeyInput{Description: aws.String("Cancel deletion external"), Origin: types.OriginTypeExternal})
	arn := aws.ToString(describeKMSKey(t, client, keyID).Arn)

	scheduled, err := client.ScheduleKeyDeletion(ctx, &kms.ScheduleKeyDeletionInput{KeyId: aws.String(keyID)})
	if err != nil {
		t.Fatal(err)
	}

	if got := aws.ToString(scheduled.KeyId); got != arn {
		t.Errorf("ScheduleKeyDeletion KeyId = %s, want the key ARN %s", got, arn)
	}

	requireDaysAway(t, scheduled.DeletionDate, 30)

	canceled, err := client.CancelKeyDeletion(ctx, &kms.CancelKeyDeletionInput{KeyId: aws.String(keyID)})
	if err != nil {
		t.Fatal(err)
	}

	if got := aws.ToString(canceled.KeyId); got != arn {
		t.Errorf("CancelKeyDeletion KeyId = %s, want the key ARN %s", got, arn)
	}

	if key := describeKMSKey(t, client, keyID); key.KeyState != types.KeyStateDisabled || key.DeletionDate != nil {
		t.Errorf("after CancelKeyDeletion: state %s, deletion date %v; want a disabled key without one", key.KeyState, key.DeletionDate)
	}

	// A key that never had material comes back waiting for it.
	if _, err := client.ScheduleKeyDeletion(ctx, &kms.ScheduleKeyDeletionInput{KeyId: aws.String(external)}); err != nil {
		t.Fatal(err)
	}

	if _, err := client.CancelKeyDeletion(ctx, &kms.CancelKeyDeletionInput{KeyId: aws.String(external)}); err != nil {
		t.Fatal(err)
	}

	if state := describeKMSKey(t, client, external).KeyState; state != types.KeyStatePendingImport {
		t.Errorf("external key state after CancelKeyDeletion = %s, want %s", state, types.KeyStatePendingImport)
	}

	outcomes := make(map[string]*kmsErrorOutcome)

	_, err = client.CancelKeyDeletion(ctx, &kms.CancelKeyDeletionInput{KeyId: aws.String(keyID)})
	outcomes["cancel_not_pending"] = kmsErrorOf(t, err)

	for name, days := range map[string]int32{"window_zero": 0, "window_too_short": 6, "window_too_long": 31} {
		_, err = client.ScheduleKeyDeletion(ctx, &kms.ScheduleKeyDeletionInput{KeyId: aws.String(keyID), PendingWindowInDays: aws.Int32(days)})
		outcomes[name] = kmsErrorOf(t, err)
	}

	golden.New(t).Assert(t.Name(), outcomes)
}

// A data key of a size AWS never hands out breaks the cipher it is used with.
func TestKMS_GenerateDataKeySize(t *testing.T) {
	client := newKMSClient(t)
	keyID := createKMSTestKey(t, client, &kms.CreateKeyInput{Description: aws.String("Data key size")})
	outcomes := make(map[string]*kmsErrorOutcome)

	for name, input := range map[string]*kms.GenerateDataKeyInput{
		"neither":          {},
		"both":             {KeySpec: types.DataKeySpecAes256, NumberOfBytes: aws.Int32(32)},
		"zero_bytes":       {NumberOfBytes: aws.Int32(0)},
		"negative_bytes":   {NumberOfBytes: aws.Int32(-1)},
		"too_many_bytes":   {NumberOfBytes: aws.Int32(1025)},
		"unknown_key_spec": {KeySpec: "AES_512"},
	} {
		input.KeyId = aws.String(keyID)
		_, err := client.GenerateDataKey(t.Context(), input)
		outcomes[name] = kmsErrorOf(t, err)
	}

	golden.New(t).Assert(t.Name(), outcomes)
}

// KMS answers refusals with status 400, which the SDKs and the tools built on
// them do not treat as a missing endpoint or retry.
func TestKMS_RefusalStatus(t *testing.T) {
	client := newKMSClient(t)
	ctx := t.Context()

	keyID := createKMSTestKey(t, client, &kms.CreateKeyInput{Description: aws.String("Refusal status")})
	alias, _ := createKMSTestAlias(t, client, "refusal-status", keyID)

	_, err := client.DescribeKey(ctx, &kms.DescribeKeyInput{KeyId: aws.String(kmsMissingKeyID)})
	requireStatus400(t, err)

	_, err = client.CreateAlias(ctx, &kms.CreateAliasInput{AliasName: aws.String(alias), TargetKeyId: aws.String(keyID)})
	requireStatus400(t, err)
}

// An empty list would tell a caller that the key exists and has no alias.
func TestKMS_ListAliasesUnknownKey(t *testing.T) {
	client := newKMSClient(t)

	_, err := client.ListAliases(t.Context(), &kms.ListAliasesInput{KeyId: aws.String(kmsMissingKeyID)})

	golden.New(t).Assert(t.Name(), kmsErrorOf(t, err))
}
