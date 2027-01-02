//go:build integration

package integration

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/kms"
	"github.com/aws/aws-sdk-go-v2/service/kms/types"
	"github.com/sivchari/golden"
)

const (
	kmsGranteeARN = "arn:aws:iam::123456789012:role/kumo-grantee"
	// kmsMissingGrantID is a well-formed grant ID that no test creates.
	kmsMissingGrantID = "0000000000000000000000000000000000000000000000000000000000000000"
)

var (
	kmsGrantIDPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)
	// kmsAccountARNPattern matches the account root ARN grant errors name, whose
	// account ID depends on the server configuration.
	kmsAccountARNPattern = regexp.MustCompile(`arn:aws:iam::\d+:root`)
	// kmsGrantDynamicFields are the grant fields that differ between runs.
	kmsGrantDynamicFields = []string{"ResultMetadata", "KeyId", "GrantId", "GrantToken", "CreationDate", "IssuingAccount"}
)

// createKMSTestGrant creates a grant and revokes it when the test ends.
func createKMSTestGrant(t *testing.T, client *kms.Client, input *kms.CreateGrantInput) *kms.CreateGrantOutput {
	t.Helper()

	out, err := client.CreateGrant(t.Context(), input)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.RevokeGrant(context.Background(), &kms.RevokeGrantInput{KeyId: input.KeyId, GrantId: out.GrantId})
	})

	return out
}

// listKMSGrants lists every grant on a key.
func listKMSGrants(t *testing.T, client *kms.Client, input *kms.ListGrantsInput) *kms.ListGrantsOutput {
	t.Helper()

	out, err := client.ListGrants(t.Context(), input)
	if err != nil {
		t.Fatal(err)
	}

	return out
}

func TestKMS_GrantLifecycle(t *testing.T) {
	client := newKMSClient(t)
	ctx := t.Context()

	keyID := createKMSTestKey(t, client, &kms.CreateKeyInput{Description: aws.String("Grant lifecycle")})
	retiring := "arn:aws:iam::123456789012:user/kumo-retiring"

	input := &kms.CreateGrantInput{
		KeyId:             aws.String(keyID),
		GranteePrincipal:  aws.String(kmsGranteeARN),
		RetiringPrincipal: aws.String(retiring),
		Name:              aws.String("kumo-grant-lifecycle"),
		Operations: []types.GrantOperation{
			types.GrantOperationGenerateDataKey,
			types.GrantOperationEncrypt,
			types.GrantOperationDecrypt,
			types.GrantOperationEncrypt,
		},
		Constraints: &types.GrantConstraints{EncryptionContextSubset: map[string]string{"purpose": "lifecycle"}},
	}

	created := createKMSTestGrant(t, client, input)
	golden.New(t, golden.WithIgnoreFields(kmsGrantDynamicFields...)).Assert(t.Name()+"_create", created)

	if !kmsGrantIDPattern.MatchString(aws.ToString(created.GrantId)) {
		t.Errorf("GrantId = %q, want 64 lowercase hex characters", aws.ToString(created.GrantId))
	}

	if aws.ToString(created.GrantToken) == "" {
		t.Error("GrantToken is empty")
	}

	// A retry with identical parameters answers the same grant with a fresh token.
	retry, err := client.CreateGrant(ctx, input)
	if err != nil {
		t.Fatal(err)
	}

	if aws.ToString(retry.GrantId) != aws.ToString(created.GrantId) {
		t.Errorf("retry GrantId = %s, want %s", aws.ToString(retry.GrantId), aws.ToString(created.GrantId))
	}

	if aws.ToString(retry.GrantToken) == aws.ToString(created.GrantToken) {
		t.Error("retry returned the same GrantToken, want a unique one per request")
	}

	listed := listKMSGrants(t, client, &kms.ListGrantsInput{KeyId: aws.String(keyID)})
	golden.New(t, golden.WithIgnoreFields(kmsGrantDynamicFields...)).Assert(t.Name()+"_list", listed)

	if len(listed.Grants) != 1 {
		t.Fatalf("grants = %d, want 1 after an idempotent retry", len(listed.Grants))
	}

	if !regexp.MustCompile(`:key/` + keyID + `$`).MatchString(aws.ToString(listed.Grants[0].KeyId)) {
		t.Errorf("grant KeyId = %s, want the ARN of key %s", aws.ToString(listed.Grants[0].KeyId), keyID)
	}

	if aws.ToString(listed.Grants[0].RetiringPrincipal) != retiring {
		t.Errorf("RetiringPrincipal = %s, want %s", aws.ToString(listed.Grants[0].RetiringPrincipal), retiring)
	}

	if got := aws.ToString(listed.Grants[0].IssuingAccount); !kmsAccountARNPattern.MatchString(got) {
		t.Errorf("IssuingAccount = %q, want the account root ARN", got)
	}

	if age := time.Since(aws.ToTime(listed.Grants[0].CreationDate)); age < -time.Minute || age > time.Minute {
		t.Errorf("CreationDate = %v, want now", listed.Grants[0].CreationDate)
	}

	// The grant token is accepted by cryptographic operations.
	if _, err := client.Encrypt(ctx, &kms.EncryptInput{
		KeyId:             aws.String(keyID),
		Plaintext:         []byte("granted"),
		EncryptionContext: map[string]string{"purpose": "lifecycle"},
		GrantTokens:       []string{aws.ToString(created.GrantToken)},
	}); err != nil {
		t.Errorf("Encrypt with a grant token: %v", err)
	}

	// ListGrants filters.
	byID := listKMSGrants(t, client, &kms.ListGrantsInput{KeyId: aws.String(keyID), GrantId: created.GrantId})
	byGrantee := listKMSGrants(t, client, &kms.ListGrantsInput{KeyId: aws.String(keyID), GranteePrincipal: aws.String(kmsGranteeARN)})
	byOtherGrantee := listKMSGrants(t, client, &kms.ListGrantsInput{KeyId: aws.String(keyID), GranteePrincipal: aws.String("arn:aws:iam::123456789012:role/other")})
	byOtherID := listKMSGrants(t, client, &kms.ListGrantsInput{KeyId: aws.String(keyID), GrantId: aws.String(kmsMissingGrantID)})

	golden.New(t).Assert(t.Name()+"_filters", map[string]int{
		"by_grant_id":      len(byID.Grants),
		"by_grantee":       len(byGrantee.Grants),
		"by_other_grantee": len(byOtherGrantee.Grants),
		"by_missing_id":    len(byOtherID.Grants),
	})

	if _, err := client.RevokeGrant(ctx, &kms.RevokeGrantInput{KeyId: aws.String(keyID), GrantId: created.GrantId}); err != nil {
		t.Fatal(err)
	}

	revoked := listKMSGrants(t, client, &kms.ListGrantsInput{KeyId: aws.String(keyID)})
	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_after_revoke", revoked)

	// A named grant keeps the ID it had after being revoked and created again.
	recreated := createKMSTestGrant(t, client, input)
	if aws.ToString(recreated.GrantId) != aws.ToString(created.GrantId) {
		t.Errorf("recreated GrantId = %s, want %s", aws.ToString(recreated.GrantId), aws.ToString(created.GrantId))
	}

	// The same name with any other parameter is another grant.
	for name, change := range map[string]func(*kms.CreateGrantInput){
		"operations": func(in *kms.CreateGrantInput) { in.Operations = []types.GrantOperation{types.GrantOperationDecrypt} },
		"grantee": func(in *kms.CreateGrantInput) {
			in.GranteePrincipal = aws.String("arn:aws:iam::123456789012:role/other")
		},
		"constraints": func(in *kms.CreateGrantInput) {
			in.Constraints = &types.GrantConstraints{EncryptionContextSubset: map[string]string{"purpose": "other"}}
		},
	} {
		changed := *input
		change(&changed)

		if got := createKMSTestGrant(t, client, &changed); aws.ToString(got.GrantId) == aws.ToString(created.GrantId) {
			t.Errorf("a grant with other %s reused the grant ID", name)
		}
	}
}

// GenerateMac is an operation only an HMAC key can grant, and DescribeKey one
// that a key of any type can.
func TestKMS_GrantOnHMACKey(t *testing.T) {
	client := newKMSClient(t)

	keyID := createKMSTestKey(t, client, &kms.CreateKeyInput{
		Description: aws.String("Grant on HMAC key"),
		KeyUsage:    types.KeyUsageTypeGenerateVerifyMac,
		KeySpec:     types.KeySpecHmac256,
	})

	createKMSTestGrant(t, client, &kms.CreateGrantInput{
		KeyId:            aws.String(keyID),
		GranteePrincipal: aws.String(kmsGranteeARN),
		Operations:       []types.GrantOperation{types.GrantOperationGenerateMac, types.GrantOperationDescribeKey},
	})
}

func TestKMS_RetireGrant(t *testing.T) {
	client := newKMSClient(t)
	ctx := t.Context()

	keyID := createKMSTestKey(t, client, &kms.CreateKeyInput{Description: aws.String("Retire grant")})
	retiring := "arn:aws:iam::123456789012:user/kumo-retirer-" + keyID

	described, err := client.DescribeKey(ctx, &kms.DescribeKeyInput{KeyId: aws.String(keyID)})
	if err != nil {
		t.Fatal(err)
	}

	keyARN := aws.ToString(described.KeyMetadata.Arn)
	newGrant := func(operation types.GrantOperation) *kms.CreateGrantOutput {
		return createKMSTestGrant(t, client, &kms.CreateGrantInput{
			KeyId:             aws.String(keyID),
			GranteePrincipal:  aws.String(kmsGranteeARN),
			RetiringPrincipal: aws.String(retiring),
			Operations:        []types.GrantOperation{operation, types.GrantOperationRetireGrant},
		})
	}

	byToken, byID, dryRun := newGrant(types.GrantOperationEncrypt), newGrant(types.GrantOperationDecrypt), newGrant(types.GrantOperationDescribeKey)

	retirable, err := client.ListRetirableGrants(ctx, &kms.ListRetirableGrantsInput{RetiringPrincipal: aws.String(retiring)})
	if err != nil {
		t.Fatal(err)
	}

	if len(retirable.Grants) != 3 {
		t.Fatalf("retirable grants = %d, want 3", len(retirable.Grants))
	}

	// Grants come back in grant ID order, which is random, so the golden records
	// the operations of each grant in a stable order instead.
	operations := make([]string, 0, len(retirable.Grants))
	for _, grant := range retirable.Grants {
		operations = append(operations, fmt.Sprint(grant.Operations))
	}

	slices.Sort(operations)
	golden.New(t).Assert(t.Name()+"_retirable_operations", operations)

	if _, err := client.RetireGrant(ctx, &kms.RetireGrantInput{GrantToken: byToken.GrantToken}); err != nil {
		t.Fatalf("RetireGrant by token: %v", err)
	}

	if _, err := client.RetireGrant(ctx, &kms.RetireGrantInput{KeyId: aws.String(keyARN), GrantId: byID.GrantId}); err != nil {
		t.Fatalf("RetireGrant by key ARN and grant ID: %v", err)
	}

	_, err = client.RetireGrant(ctx, &kms.RetireGrantInput{GrantToken: dryRun.GrantToken, DryRun: aws.Bool(true)})
	if got := kmsErrorOf(t, err).Code; got != "DryRunOperationException" {
		t.Errorf("RetireGrant DryRun error = %q, want DryRunOperationException", got)
	}

	remaining, err := client.ListRetirableGrants(ctx, &kms.ListRetirableGrantsInput{RetiringPrincipal: aws.String(retiring)})
	if err != nil {
		t.Fatal(err)
	}

	if len(remaining.Grants) != 1 || aws.ToString(remaining.Grants[0].GrantId) != aws.ToString(dryRun.GrantId) {
		t.Errorf("remaining retirable grants = %+v, want only the dry-run grant", remaining.Grants)
	}

	other, err := client.ListRetirableGrants(ctx, &kms.ListRetirableGrantsInput{RetiringPrincipal: aws.String("arn:aws:iam::123456789012:user/nobody-" + keyID)})
	if err != nil {
		t.Fatal(err)
	}

	if len(other.Grants) != 0 {
		t.Errorf("grants for another retiring principal = %d, want 0", len(other.Grants))
	}
}

func TestKMS_ListGrantsPagination(t *testing.T) {
	client := newKMSClient(t)
	ctx := t.Context()

	keyID := createKMSTestKey(t, client, &kms.CreateKeyInput{Description: aws.String("Grant pagination")})
	created := make(map[string]bool)

	for range 3 {
		out := createKMSTestGrant(t, client, &kms.CreateGrantInput{
			KeyId:            aws.String(keyID),
			GranteePrincipal: aws.String(kmsGranteeARN),
			Operations:       []types.GrantOperation{types.GrantOperationEncrypt},
		})
		created[aws.ToString(out.GrantId)] = true
	}

	first, err := client.ListGrants(ctx, &kms.ListGrantsInput{KeyId: aws.String(keyID), Limit: aws.Int32(2)})
	if err != nil {
		t.Fatal(err)
	}

	if len(first.Grants) != 2 || !first.Truncated || aws.ToString(first.NextMarker) == "" {
		t.Fatalf("first page: %d grants, truncated=%v, marker=%q; want 2 grants, truncated, with a marker", len(first.Grants), first.Truncated, aws.ToString(first.NextMarker))
	}

	// Revoking the last grant listed does not lose the place of the marker.
	if _, err := client.RevokeGrant(ctx, &kms.RevokeGrantInput{KeyId: aws.String(keyID), GrantId: first.Grants[1].GrantId}); err != nil {
		t.Fatal(err)
	}

	second, err := client.ListGrants(ctx, &kms.ListGrantsInput{KeyId: aws.String(keyID), Limit: aws.Int32(2), Marker: first.NextMarker})
	if err != nil {
		t.Fatal(err)
	}

	if len(second.Grants) != 1 || second.Truncated || second.NextMarker != nil {
		t.Fatalf("second page: %d grants, truncated=%v, marker=%v; want the last grant, not truncated, no marker", len(second.Grants), second.Truncated, second.NextMarker)
	}

	for _, grant := range append(first.Grants, second.Grants...) {
		id := aws.ToString(grant.GrantId)
		if !created[id] {
			t.Errorf("grant %s listed twice or not created by this test", id)
		}

		delete(created, id)
	}

	if len(created) != 0 {
		t.Errorf("grants missing from the pages: %v", created)
	}
}

func TestKMS_GrantErrors(t *testing.T) {
	client := newKMSClient(t)
	ctx := t.Context()

	symmetric := createKMSTestKey(t, client, &kms.CreateKeyInput{Description: aws.String("Grant errors symmetric")})
	signing := createKMSTestKey(t, client, &kms.CreateKeyInput{
		Description: aws.String("Grant errors signing"),
		KeyUsage:    types.KeyUsageTypeSignVerify,
		KeySpec:     types.KeySpecEccNistP256,
	})
	disabled := createKMSTestKey(t, client, &kms.CreateKeyInput{Description: aws.String("Grant errors disabled")})
	pending := createKMSTestKey(t, client, &kms.CreateKeyInput{Description: aws.String("Grant errors pending deletion")})

	pendingGrant := createKMSTestGrant(t, client, &kms.CreateGrantInput{
		KeyId:            aws.String(pending),
		GranteePrincipal: aws.String(kmsGranteeARN),
		Operations:       []types.GrantOperation{types.GrantOperationEncrypt},
	})
	held := createKMSTestGrant(t, client, &kms.CreateGrantInput{
		KeyId:            aws.String(symmetric),
		GranteePrincipal: aws.String(kmsGranteeARN),
		Operations:       []types.GrantOperation{types.GrantOperationEncrypt},
	})
	other := createKMSTestGrant(t, client, &kms.CreateGrantInput{
		KeyId:            aws.String(symmetric),
		GranteePrincipal: aws.String(kmsGranteeARN),
		Operations:       []types.GrantOperation{types.GrantOperationDecrypt},
	})
	rsaEncrypt := createKMSTestKey(t, client, &kms.CreateKeyInput{
		Description: aws.String("Grant errors RSA encryption"),
		KeyUsage:    types.KeyUsageTypeEncryptDecrypt,
		KeySpec:     types.KeySpecRsa2048,
	})

	if _, err := client.DisableKey(ctx, &kms.DisableKeyInput{KeyId: aws.String(disabled)}); err != nil {
		t.Fatal(err)
	}

	if _, err := client.ScheduleKeyDeletion(ctx, &kms.ScheduleKeyDeletionInput{KeyId: aws.String(pending), PendingWindowInDays: aws.Int32(7)}); err != nil {
		t.Fatal(err)
	}

	describe, err := client.DescribeKey(ctx, &kms.DescribeKeyInput{KeyId: aws.String(pending)})
	if err != nil {
		t.Fatal(err)
	}

	pendingARN := aws.ToString(describe.KeyMetadata.Arn)
	create := func(keyID string, mutate func(*kms.CreateGrantInput)) func() error {
		return func() error {
			input := &kms.CreateGrantInput{
				KeyId:            aws.String(keyID),
				GranteePrincipal: aws.String(kmsGranteeARN),
				Operations:       []types.GrantOperation{types.GrantOperationEncrypt},
			}
			if mutate != nil {
				mutate(input)
			}

			_, err := client.CreateGrant(ctx, input)

			return wrapKMSGrantError("CreateGrant", err)
		}
	}
	list := func(input *kms.ListGrantsInput) func() error {
		return func() error {
			_, err := client.ListGrants(ctx, input)

			return wrapKMSGrantError("ListGrants", err)
		}
	}
	revoke := func(keyID, grantID string) func() error {
		return func() error {
			_, err := client.RevokeGrant(ctx, &kms.RevokeGrantInput{KeyId: aws.String(keyID), GrantId: aws.String(grantID)})

			return wrapKMSGrantError("RevokeGrant", err)
		}
	}
	retire := func(input *kms.RetireGrantInput) func() error {
		return func() error {
			_, err := client.RetireGrant(ctx, input)

			return wrapKMSGrantError("RetireGrant", err)
		}
	}
	retirable := func(input *kms.ListRetirableGrantsInput) func() error {
		return func() error {
			_, err := client.ListRetirableGrants(ctx, input)

			return wrapKMSGrantError("ListRetirableGrants", err)
		}
	}

	cases := map[string]func() error{
		"create_key_not_found":      create(kmsMissingKeyID, nil),
		"create_alias":              create("alias/kumo-grant-errors", nil),
		"create_malformed_arn":      create("arn:aws:s3:::bucket", nil),
		"create_disabled_key":       create(disabled, nil),
		"create_pending_deletion":   create(pending, nil),
		"create_sign_on_symmetric":  create(symmetric, func(i *kms.CreateGrantInput) { i.Operations = []types.GrantOperation{types.GrantOperationSign} }),
		"create_encrypt_on_signing": create(signing, func(i *kms.CreateGrantInput) { i.Operations = []types.GrantOperation{types.GrantOperationEncrypt} }),
		"create_data_key_on_signing": create(signing, func(i *kms.CreateGrantInput) {
			i.Operations = []types.GrantOperation{types.GrantOperationGenerateDataKey}
		}),
		"create_unknown_operation": create(symmetric, func(i *kms.CreateGrantInput) {
			i.Operations = []types.GrantOperation{types.GrantOperation("Teleport")}
		}),
		"create_grantee_not_arn": create(symmetric, func(i *kms.CreateGrantInput) { i.GranteePrincipal = aws.String("someone") }),
		"create_retiring_not_arn": create(symmetric, func(i *kms.CreateGrantInput) {
			i.RetiringPrincipal = aws.String("arn:aws:iam::123456789012:group/admins")
		}),
		"create_invalid_name": create(symmetric, func(i *kms.CreateGrantInput) { i.Name = aws.String("not valid!") }),
		"create_dry_run":      create(symmetric, func(i *kms.CreateGrantInput) { i.DryRun = aws.Bool(true) }),
		"create_name_too_long": create(symmetric, func(i *kms.CreateGrantInput) {
			i.Name = aws.String(strings.Repeat("n", 257))
		}),
		"create_grantee_with_space": create(symmetric, func(i *kms.CreateGrantInput) {
			i.GranteePrincipal = aws.String("arn:aws:iam::123456789012:role/has space")
		}),
		"create_too_many_grant_tokens": create(symmetric, func(i *kms.CreateGrantInput) { i.GrantTokens = slices.Repeat([]string{"token"}, 11) }),
		"create_data_key_on_rsa": create(rsaEncrypt, func(i *kms.CreateGrantInput) {
			i.Operations = []types.GrantOperation{types.GrantOperationGenerateDataKey}
		}),
		"create_public_key_on_symmetric": create(symmetric, func(i *kms.CreateGrantInput) {
			i.Operations = []types.GrantOperation{types.GrantOperationGetPublicKey}
		}),

		"list_key_not_found":      list(&kms.ListGrantsInput{KeyId: aws.String(kmsMissingKeyID)}),
		"list_alias":              list(&kms.ListGrantsInput{KeyId: aws.String("alias/kumo-grant-errors")}),
		"list_invalid_grant_id":   list(&kms.ListGrantsInput{KeyId: aws.String(symmetric), GrantId: aws.String("not-a-grant-id")}),
		"list_invalid_marker":     list(&kms.ListGrantsInput{KeyId: aws.String(symmetric), Marker: aws.String("not-a-marker")}),
		"list_limit_zero":         list(&kms.ListGrantsInput{KeyId: aws.String(symmetric), Limit: aws.Int32(0)}),
		"list_limit_above_max":    list(&kms.ListGrantsInput{KeyId: aws.String(symmetric), Limit: aws.Int32(1001)}),
		"list_empty_grantee":      list(&kms.ListGrantsInput{KeyId: aws.String(symmetric), GranteePrincipal: aws.String("")}),
		"revoke_key_not_found":    revoke(kmsMissingKeyID, kmsMissingGrantID),
		"revoke_invalid_grant_id": revoke(symmetric, "not-a-grant-id"),
		"revoke_missing_grant":    revoke(symmetric, kmsMissingGrantID),
		"revoke_pending_deletion": revoke(pending, aws.ToString(pendingGrant.GrantId)),
		"revoke_dry_run":          dryRunRevoke(client, symmetric, aws.ToString(held.GrantId)),

		"retire_nothing_identified": retire(&kms.RetireGrantInput{}),
		"retire_invalid_token":      retire(&kms.RetireGrantInput{GrantToken: aws.String("not-a-grant-token")}),
		"retire_key_id_not_arn":     retire(&kms.RetireGrantInput{KeyId: aws.String(symmetric), GrantId: held.GrantId}),
		"retire_grant_not_held":     retire(&kms.RetireGrantInput{KeyId: aws.String(pendingARN), GrantId: aws.String(kmsMissingGrantID)}),
		"retire_invalid_grant_id":   retire(&kms.RetireGrantInput{KeyId: aws.String(pendingARN), GrantId: aws.String("not-a-grant-id")}),
		"retire_pending_deletion":   retire(&kms.RetireGrantInput{GrantToken: pendingGrant.GrantToken}),
		"retire_dry_run":            retire(&kms.RetireGrantInput{GrantToken: held.GrantToken, DryRun: aws.Bool(true)}),
		"retire_token_of_another_grant": retire(&kms.RetireGrantInput{
			GrantToken: held.GrantToken,
			KeyId:      describeKMSKey(t, client, symmetric).Arn,
			GrantId:    other.GrantId,
		}),

		"retirable_not_arn": retirable(&kms.ListRetirableGrantsInput{RetiringPrincipal: aws.String("someone")}),
		"retirable_invalid_marker": retirable(&kms.ListRetirableGrantsInput{
			RetiringPrincipal: aws.String("arn:aws:iam::123456789012:user/nobody"),
			Marker:            aws.String("not-a-marker"),
		}),
	}
	outcomes := make(map[string]*kmsErrorOutcome, len(cases))

	for name, call := range cases {
		err := call()
		if err == nil {
			t.Fatalf("%s: expected an error", name)
		}

		outcome := kmsErrorOf(t, err)
		outcome.Message = kmsAccountARNPattern.ReplaceAllString(outcome.Message, "<ACCOUNT_ARN>")
		outcome.Message = strings.ReplaceAll(outcome.Message, symmetric, "<KEY_ID>")
		outcomes[name] = outcome
	}

	golden.New(t).Assert(t.Name(), outcomes)

	// Rejected and dry-run requests must leave the grants untouched.
	for keyID, want := range map[string]int{symmetric: 2, signing: 0, disabled: 0, pending: 1} {
		if got := len(listKMSGrants(t, client, &kms.ListGrantsInput{KeyId: aws.String(keyID)}).Grants); got != want {
			t.Errorf("grants on %s = %d, want %d", keyID, got, want)
		}
	}
}

// dryRunRevoke returns a call that dry-runs RevokeGrant.
func dryRunRevoke(client *kms.Client, keyID, grantID string) func() error {
	return func() error {
		_, err := client.RevokeGrant(context.Background(), &kms.RevokeGrantInput{
			KeyId:   aws.String(keyID),
			GrantId: aws.String(grantID),
			DryRun:  aws.Bool(true),
		})

		return wrapKMSGrantError("RevokeGrant", err)
	}
}

// wrapKMSGrantError names the operation in a failure so that a surprising
// error is attributable, while keeping the API error unwrappable.
func wrapKMSGrantError(operation string, err error) error {
	if err == nil {
		return nil
	}

	return fmt.Errorf("%s: %w", operation, err)
}
