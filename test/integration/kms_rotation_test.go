//go:build integration

package integration

import (
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/kms"
	"github.com/aws/aws-sdk-go-v2/service/kms/types"
	"github.com/sivchari/golden"
)

// kmsRotationDynamicFields are the fields of rotation responses that differ between runs.
var kmsRotationDynamicFields = []string{
	"ResultMetadata", "KeyId", "Arn", "CreationDate", "ValidTo", "ParametersValidTo",
	"ImportToken", "PublicKey", "KeyMaterialId", "CurrentKeyMaterialId", "RotationDate", "NextMarker",
}

// listRotations calls ListKeyRotations.
func (c *kmsImportClient) listRotations(keyID string, include types.IncludeKeyMaterial) *kms.ListKeyRotationsOutput {
	c.t.Helper()

	out, err := c.client.ListKeyRotations(c.ctx, &kms.ListKeyRotationsInput{KeyId: aws.String(keyID), IncludeKeyMaterial: include})
	if err != nil {
		c.t.Fatal(err)
	}

	return out
}

// rotate calls RotateKeyOnDemand.
func (c *kmsImportClient) rotate(keyID string) *kms.RotateKeyOnDemandOutput {
	c.t.Helper()

	out, err := c.client.RotateKeyOnDemand(c.ctx, &kms.RotateKeyOnDemandInput{KeyId: aws.String(keyID)})
	if err != nil {
		c.t.Fatal(err)
	}

	return out
}

// importWith imports material with the given ImportType, description, KeyMaterialId and
// expiry, and fails the test on error.
func (c *kmsImportClient) importWith(keyID string, material []byte, mutate func(*kms.ImportKeyMaterialInput)) *kms.ImportKeyMaterialOutput {
	c.t.Helper()

	input := c.importInput(keyID, types.AlgorithmSpecRsaesOaepSha256, types.WrappingKeySpecRsa2048, material)
	mutate(input)

	out, err := c.client.ImportKeyMaterial(c.ctx, input)
	if err != nil {
		c.t.Fatal(err)
	}

	return out
}

// importNewMaterial imports material as new key material, which waits pending
// rotation once the key has material.
func (c *kmsImportClient) importNewMaterial(keyID string, material []byte, description string) *kms.ImportKeyMaterialOutput {
	c.t.Helper()

	return c.importWith(keyID, material, func(in *kms.ImportKeyMaterialInput) {
		in.ImportType = types.ImportTypeNewKeyMaterial
		in.KeyMaterialDescription = aws.String(description)
	})
}

// importExistingMaterial reimports material that is already associated with the key.
func (c *kmsImportClient) importExistingMaterial(keyID, materialID string, material []byte) *kms.ImportKeyMaterialOutput {
	c.t.Helper()

	return c.importWith(keyID, material, func(in *kms.ImportKeyMaterialInput) {
		in.ImportType = types.ImportTypeExistingKeyMaterial
		in.KeyMaterialId = aws.String(materialID)
	})
}

func (c *kmsImportClient) encrypt(keyID, plaintext string) []byte {
	c.t.Helper()

	out, err := c.client.Encrypt(c.ctx, &kms.EncryptInput{KeyId: aws.String(keyID), Plaintext: []byte(plaintext)})
	if err != nil {
		c.t.Fatal(err)
	}

	return out.CiphertextBlob
}

// requireDecrypts fails the test unless blob decrypts to want.
func (c *kmsImportClient) requireDecrypts(blob []byte, want string) {
	c.t.Helper()

	out, err := c.client.Decrypt(c.ctx, &kms.DecryptInput{CiphertextBlob: blob})
	if err != nil {
		c.t.Fatalf("Decrypt: %v", err)
	}

	if string(out.Plaintext) != want {
		c.t.Errorf("Decrypt = %q, want %q", out.Plaintext, want)
	}
}

// decryptError returns the error Decrypt of blob fails with.
func (c *kmsImportClient) decryptError(blob []byte) *kmsErrorOutcome {
	c.t.Helper()

	_, err := c.client.Decrypt(c.ctx, &kms.DecryptInput{CiphertextBlob: blob})
	if err == nil {
		c.t.Fatal("Decrypt must fail")
	}

	return kmsErrorOf(c.t, err)
}

func TestKMS_RotateKeyOnDemand(t *testing.T) {
	c := newKMSImportClient(t)
	dynamic := golden.WithIgnoreFields(kmsRotationDynamicFields...)

	keyID := createKMSTestKey(t, c.client, &kms.CreateKeyInput{Description: aws.String("Rotate on demand")})
	first := aws.ToString(c.describe(keyID).KeyMetadata.CurrentKeyMaterialId)

	if len(first) != 64 {
		t.Fatalf("CurrentKeyMaterialId = %q, want 64 hex characters", first)
	}

	golden.New(t, dynamic).Assert(t.Name()+"_list_before", c.listRotations(keyID, ""))
	golden.New(t, dynamic).Assert(t.Name()+"_list_all_before", c.listRotations(keyID, types.IncludeKeyMaterialAllKeyMaterial))

	before := c.encrypt(keyID, "before")

	rotated := c.rotate(keyID)
	golden.New(t, dynamic).Assert(t.Name()+"_rotate", rotated)

	second := aws.ToString(c.describe(keyID).KeyMetadata.CurrentKeyMaterialId)
	if second == first {
		t.Fatal("CurrentKeyMaterialId did not change after rotation")
	}

	// Ciphertexts under the earlier material keep opening, and new ones use the new material.
	c.requireDecrypts(before, "before")
	c.requireDecrypts(c.encrypt(keyID, "after"), "after")

	listed := c.listRotations(keyID, "")
	golden.New(t, dynamic).Assert(t.Name()+"_list_after", listed)

	if len(listed.Rotations) != 1 || aws.ToString(listed.Rotations[0].KeyMaterialId) != second {
		t.Errorf("rotations = %v, want one entry for %s", listed.Rotations, second)
	}

	all := c.listRotations(keyID, types.IncludeKeyMaterialAllKeyMaterial)
	golden.New(t, dynamic).Assert(t.Name()+"_list_all_after", all)

	if len(all.Rotations) != 2 || aws.ToString(all.Rotations[0].KeyMaterialId) != first {
		t.Errorf("all key material = %v, want the first material followed by %s", all.Rotations, second)
	}

	// Rotating does not disturb automatic rotation.
	if _, err := c.client.EnableKeyRotation(c.ctx, &kms.EnableKeyRotationInput{KeyId: aws.String(keyID), RotationPeriodInDays: aws.Int32(180)}); err != nil {
		t.Fatal(err)
	}

	c.rotate(keyID)

	status, err := c.client.GetKeyRotationStatus(c.ctx, &kms.GetKeyRotationStatusInput{KeyId: aws.String(keyID)})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata", "KeyId", "NextRotationDate")).Assert(t.Name()+"_rotation_status", status)
}

func TestKMS_RotateImportedKeyMaterial(t *testing.T) {
	c := newKMSImportClient(t)
	dynamic := golden.WithIgnoreFields(kmsRotationDynamicFields...)

	keyID := c.createExternalKey(&kms.CreateKeyInput{Description: aws.String("Rotate imported material")})
	firstMaterial, secondMaterial, thirdMaterial := kmsRandomBytes(t, 32), kmsRandomBytes(t, 32), kmsRandomBytes(t, 32)

	// Nothing is listed before the first import.
	golden.New(t, dynamic).Assert(t.Name()+"_list_empty", c.listRotations(keyID, types.IncludeKeyMaterialAllKeyMaterial))

	// The key expires with whichever of its materials expires first, which is
	// the second one once that is permanently associated.
	firstValidTo := time.Now().Add(96 * time.Hour).Truncate(time.Second)

	first := aws.ToString(c.importWith(keyID, firstMaterial, func(in *kms.ImportKeyMaterialInput) {
		in.KeyMaterialDescription = aws.String("first material")
		in.ExpirationModel = types.ExpirationModelTypeKeyMaterialExpires
		in.ValidTo = aws.Time(firstValidTo)
	}).KeyMaterialId)

	golden.New(t, dynamic).Assert(t.Name()+"_list_first", c.listRotations(keyID, types.IncludeKeyMaterialAllKeyMaterial))

	blobFirst := c.encrypt(keyID, "first")

	// New material waits pending rotation; the key keeps using the current material.
	validTo := time.Now().Add(72 * time.Hour).Truncate(time.Second)

	staged := c.importWith(keyID, secondMaterial, func(in *kms.ImportKeyMaterialInput) {
		in.ImportType = types.ImportTypeNewKeyMaterial
		in.KeyMaterialDescription = aws.String("second material")
		in.ExpirationModel = types.ExpirationModelTypeKeyMaterialExpires
		in.ValidTo = aws.Time(validTo)
	})
	second := aws.ToString(staged.KeyMaterialId)
	golden.New(t, dynamic).Assert(t.Name()+"_import_new", staged)

	if second == first {
		t.Fatal("new key material got the ID of the first")
	}

	described := c.describe(keyID)
	golden.New(t, dynamic).Assert(t.Name()+"_describe_pending_rotation", described)

	if got := aws.ToString(described.KeyMetadata.CurrentKeyMaterialId); got != first {
		t.Errorf("CurrentKeyMaterialId = %s before rotation, want %s", got, first)
	}

	if got := aws.ToTime(described.KeyMetadata.ValidTo); !got.Equal(firstValidTo) {
		t.Errorf("ValidTo = %s, want %s: material pending rotation is not permanently associated", got, firstValidTo)
	}

	golden.New(t, dynamic).Assert(t.Name()+"_list_pending_rotation", c.listRotations(keyID, types.IncludeKeyMaterialAllKeyMaterial))
	golden.New(t, dynamic).Assert(t.Name()+"_list_rotations_only_pending", c.listRotations(keyID, ""))

	c.requireDecrypts(blobFirst, "first")

	// Rotation promotes the pending material.
	rotated := c.rotate(keyID)
	golden.New(t, dynamic).Assert(t.Name()+"_rotate", rotated)

	described = c.describe(keyID)
	golden.New(t, dynamic).Assert(t.Name()+"_describe_rotated", described)

	if got := aws.ToString(rotated.KeyId); got != aws.ToString(described.KeyMetadata.Arn) {
		t.Errorf("RotateKeyOnDemand KeyId = %q, want the key ARN", got)
	}

	if got := aws.ToString(described.KeyMetadata.CurrentKeyMaterialId); got != second {
		t.Errorf("CurrentKeyMaterialId = %s after rotation, want %s", got, second)
	}

	if got := aws.ToTime(described.KeyMetadata.ValidTo); !got.Equal(validTo) {
		t.Errorf("ValidTo = %s, want %s", got, validTo)
	}

	golden.New(t, dynamic).Assert(t.Name()+"_list_rotated", c.listRotations(keyID, types.IncludeKeyMaterialAllKeyMaterial))
	onlyRotated := c.listRotations(keyID, "")
	golden.New(t, dynamic).Assert(t.Name()+"_list_rotations_only_rotated", onlyRotated)

	for _, entry := range onlyRotated.Rotations {
		if !strings.HasSuffix(aws.ToString(entry.KeyId), keyID) || !aws.ToTime(entry.ValidTo).Equal(validTo) {
			t.Errorf("rotation entry KeyId = %q, ValidTo = %v; want %s expiring at %s", aws.ToString(entry.KeyId), entry.ValidTo, keyID, validTo)
		}

		if age := time.Since(aws.ToTime(entry.RotationDate)); age < -time.Minute || age > time.Minute {
			t.Errorf("RotationDate = %v, want now", entry.RotationDate)
		}
	}

	blobSecond := c.encrypt(keyID, "second")

	c.requireDecrypts(blobFirst, "first")
	c.requireDecrypts(blobSecond, "second")

	// Reimporting existing material refreshes it without rotating.
	reimported := c.importExistingMaterial(keyID, first, firstMaterial)
	if aws.ToString(reimported.KeyMaterialId) != first {
		t.Errorf("reimported KeyMaterialId = %s, want %s", aws.ToString(reimported.KeyMaterialId), first)
	}

	// Deleting a non-current material blocks the whole key and every ciphertext.
	deleted, err := c.client.DeleteImportedKeyMaterial(c.ctx, &kms.DeleteImportedKeyMaterialInput{KeyId: aws.String(keyID), KeyMaterialId: aws.String(first)})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, dynamic).Assert(t.Name()+"_delete_non_current", deleted)

	if aws.ToString(deleted.KeyMaterialId) != first {
		t.Errorf("deleted KeyMaterialId = %s, want %s", aws.ToString(deleted.KeyMaterialId), first)
	}

	golden.New(t, dynamic).Assert(t.Name()+"_describe_non_current_deleted", c.describe(keyID))
	golden.New(t, dynamic).Assert(t.Name()+"_list_non_current_deleted", c.listRotations(keyID, types.IncludeKeyMaterialAllKeyMaterial))

	outcomes := map[string]*kmsErrorOutcome{
		"decrypt_under_deleted_material": c.decryptError(blobFirst),
		"decrypt_under_current_material": c.decryptError(blobSecond),
	}

	_, err = c.client.Encrypt(c.ctx, &kms.EncryptInput{KeyId: aws.String(keyID), Plaintext: []byte("x")})
	if err == nil {
		t.Fatal("Encrypt must fail while a material is deleted")
	}

	outcomes["encrypt"] = kmsErrorOf(t, err)

	_, err = c.client.RotateKeyOnDemand(c.ctx, &kms.RotateKeyOnDemandInput{KeyId: aws.String(keyID)})
	if err == nil {
		t.Fatal("RotateKeyOnDemand must fail while a material is deleted")
	}

	outcomes["rotate"] = kmsErrorOf(t, err)

	golden.New(t).Assert(t.Name()+"_errors_while_deleted", outcomes)

	// Reimporting the deleted material restores the key and its ciphertexts.
	c.importExistingMaterial(keyID, first, firstMaterial)

	if state := c.describe(keyID).KeyMetadata.KeyState; state != types.KeyStateEnabled {
		t.Fatalf("KeyState = %s after reimport, want %s", state, types.KeyStateEnabled)
	}

	c.requireDecrypts(blobFirst, "first")
	c.requireDecrypts(blobSecond, "second")

	// Without a KeyMaterialId the current material is deleted.
	deleted, err = c.client.DeleteImportedKeyMaterial(c.ctx, &kms.DeleteImportedKeyMaterialInput{KeyId: aws.String(keyID)})
	if err != nil {
		t.Fatal(err)
	}

	if aws.ToString(deleted.KeyMaterialId) != second {
		t.Errorf("deleted KeyMaterialId = %s, want the current material %s", aws.ToString(deleted.KeyMaterialId), second)
	}

	golden.New(t, dynamic).Assert(t.Name()+"_list_current_deleted", c.listRotations(keyID, types.IncludeKeyMaterialAllKeyMaterial))

	c.importExistingMaterial(keyID, second, secondMaterial)

	// Material pending rotation is not permanently associated: deleting it leaves the key usable.
	third := aws.ToString(c.importNewMaterial(keyID, thirdMaterial, "third material").KeyMaterialId)

	if _, err := c.client.DeleteImportedKeyMaterial(c.ctx, &kms.DeleteImportedKeyMaterialInput{KeyId: aws.String(keyID), KeyMaterialId: aws.String(third)}); err != nil {
		t.Fatal(err)
	}

	if state := c.describe(keyID).KeyMetadata.KeyState; state != types.KeyStateEnabled {
		t.Errorf("KeyState = %s after deleting pending material, want %s", state, types.KeyStateEnabled)
	}

	golden.New(t, dynamic).Assert(t.Name()+"_list_pending_deleted", c.listRotations(keyID, types.IncludeKeyMaterialAllKeyMaterial))

	// A different material can take its place.
	c.importNewMaterial(keyID, kmsRandomBytes(t, 32), "replacement")
	c.rotate(keyID)

	golden.New(t, dynamic).Assert(t.Name()+"_list_replaced", c.listRotations(keyID, types.IncludeKeyMaterialAllKeyMaterial))

	c.requireDecrypts(blobFirst, "first")
	c.requireDecrypts(blobSecond, "second")
}

func TestKMS_RotateImportedKeyMaterialErrors(t *testing.T) {
	c := newKMSImportClient(t)
	ctx := c.ctx

	native := createKMSTestKey(t, c.client, &kms.CreateKeyInput{Description: aws.String("Rotation errors native")})
	pending := c.createExternalKey(&kms.CreateKeyInput{Description: aws.String("Rotation errors pending import")})
	disabled := createKMSTestKey(t, c.client, &kms.CreateKeyInput{Description: aws.String("Rotation errors disabled")})
	scheduled := createKMSTestKey(t, c.client, &kms.CreateKeyInput{Description: aws.String("Rotation errors scheduled")})
	asymmetric := createKMSTestKey(t, c.client, &kms.CreateKeyInput{
		Description: aws.String("Rotation errors asymmetric"),
		KeySpec:     types.KeySpecRsa2048,
		KeyUsage:    types.KeyUsageTypeSignVerify,
	})
	hmac := createKMSTestKey(t, c.client, &kms.CreateKeyInput{
		Description: aws.String("Rotation errors hmac"),
		KeySpec:     types.KeySpecHmac256,
		KeyUsage:    types.KeyUsageTypeGenerateVerifyMac,
	})

	imported := c.createExternalKey(&kms.CreateKeyInput{Description: aws.String("Rotation errors imported")})
	material := kmsRandomBytes(t, 32)
	first := aws.ToString(c.importMaterial(imported, material).KeyMaterialId)

	staged := c.createExternalKey(&kms.CreateKeyInput{Description: aws.String("Rotation errors staged")})
	stagedFirst, stagedSecond := kmsRandomBytes(t, 32), kmsRandomBytes(t, 32)
	c.importMaterial(staged, stagedFirst)
	c.importNewMaterial(staged, stagedSecond, "staged")

	if _, err := c.client.DisableKey(ctx, &kms.DisableKeyInput{KeyId: aws.String(disabled)}); err != nil {
		t.Fatal(err)
	}

	if _, err := c.client.ScheduleKeyDeletion(ctx, &kms.ScheduleKeyDeletionInput{KeyId: aws.String(scheduled), PendingWindowInDays: aws.Int32(7)}); err != nil {
		t.Fatal(err)
	}

	limit := func(n int32) *int32 { return &n }
	rotate := func(keyID string) func() error {
		return func() error {
			_, err := c.client.RotateKeyOnDemand(ctx, &kms.RotateKeyOnDemandInput{KeyId: aws.String(keyID)})

			return err
		}
	}
	list := func(input *kms.ListKeyRotationsInput) func() error {
		return func() error {
			_, err := c.client.ListKeyRotations(ctx, input)

			return err
		}
	}
	importAs := func(keyID string, material []byte, mutate func(*kms.ImportKeyMaterialInput)) func() error {
		return func() error {
			input := c.importInput(keyID, types.AlgorithmSpecRsaesOaepSha256, types.WrappingKeySpecRsa2048, material)
			mutate(input)

			_, err := c.client.ImportKeyMaterial(ctx, input)

			return err
		}
	}

	cases := map[string]func() error{
		"rotate_not_found":                rotate(kmsMissingKeyID),
		"rotate_asymmetric":               rotate(asymmetric),
		"rotate_hmac":                     rotate(hmac),
		"rotate_disabled":                 rotate(disabled),
		"rotate_pending_deletion":         rotate(scheduled),
		"rotate_pending_import":           rotate(pending),
		"rotate_imported_without_pending": rotate(imported),
		"list_not_found":                  list(&kms.ListKeyRotationsInput{KeyId: aws.String(kmsMissingKeyID)}),
		"list_asymmetric":                 list(&kms.ListKeyRotationsInput{KeyId: aws.String(asymmetric)}),
		"list_hmac":                       list(&kms.ListKeyRotationsInput{KeyId: aws.String(hmac)}),
		"list_pending_deletion":           list(&kms.ListKeyRotationsInput{KeyId: aws.String(scheduled)}),
		"list_limit_zero":                 list(&kms.ListKeyRotationsInput{KeyId: aws.String(native), Limit: limit(0)}),
		"list_limit_too_large":            list(&kms.ListKeyRotationsInput{KeyId: aws.String(native), Limit: limit(1001)}),
		"list_invalid_marker":             list(&kms.ListKeyRotationsInput{KeyId: aws.String(native), Marker: aws.String("not-a-marker")}),
		"list_unknown_include":            list(&kms.ListKeyRotationsInput{KeyId: aws.String(native), IncludeKeyMaterial: types.IncludeKeyMaterial("SOME")}),
		"import_new_same_material":        importAs(imported, material, func(in *kms.ImportKeyMaterialInput) { in.ImportType = types.ImportTypeNewKeyMaterial }),
		"import_new_with_key_material_id": importAs(imported, kmsRandomBytes(t, 32), func(in *kms.ImportKeyMaterialInput) {
			in.ImportType = types.ImportTypeNewKeyMaterial
			in.KeyMaterialId = aws.String(first)
		}),
		"import_new_while_pending":         importAs(staged, kmsRandomBytes(t, 32), func(in *kms.ImportKeyMaterialInput) { in.ImportType = types.ImportTypeNewKeyMaterial }),
		"import_new_pending_same_material": importAs(staged, stagedSecond, func(in *kms.ImportKeyMaterialInput) { in.ImportType = types.ImportTypeNewKeyMaterial }),
		"import_existing_unknown_material": importAs(imported, kmsRandomBytes(t, 32), func(in *kms.ImportKeyMaterialInput) { in.ImportType = types.ImportTypeExistingKeyMaterial }),
		"import_existing_wrong_id":         importAs(imported, material, func(in *kms.ImportKeyMaterialInput) { in.KeyMaterialId = aws.String(kmsMissingGrantID) }),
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

	// None of the rejected calls changed the keys.
	for _, id := range []string{imported, staged} {
		if state := c.describe(id).KeyMetadata.KeyState; state != types.KeyStateEnabled {
			t.Errorf("%s: KeyState = %s after rejected calls, want %s", id, state, types.KeyStateEnabled)
		}
	}

	if got := len(c.listRotations(staged, types.IncludeKeyMaterialAllKeyMaterial).Rotations); got != 2 {
		t.Errorf("staged key lists %d materials after rejected calls, want 2", got)
	}
}

func TestKMS_RotateKeyOnDemandQuota(t *testing.T) {
	c := newKMSImportClient(t)
	keyID := createKMSTestKey(t, c.client, &kms.CreateKeyInput{Description: aws.String("Rotation quota")})

	for range 25 {
		c.rotate(keyID)
	}

	_, err := c.client.RotateKeyOnDemand(c.ctx, &kms.RotateKeyOnDemandInput{KeyId: aws.String(keyID)})
	if err == nil {
		t.Fatal("the 26th on-demand rotation must fail")
	}

	golden.New(t).Assert(t.Name(), kmsErrorOf(t, err))

	if got := len(c.listRotations(keyID, "").Rotations); got != 25 {
		t.Errorf("rotations = %d, want 25", got)
	}
}

func TestKMS_ListKeyRotationsPaging(t *testing.T) {
	c := newKMSImportClient(t)
	keyID := createKMSTestKey(t, c.client, &kms.CreateKeyInput{Description: aws.String("Rotation paging")})

	for range 4 {
		c.rotate(keyID)
	}

	type page struct {
		Size      int
		Truncated bool
		HasMarker bool
	}

	var (
		pages  []page
		listed []string
		marker *string
	)

	for {
		out, err := c.client.ListKeyRotations(c.ctx, &kms.ListKeyRotationsInput{
			KeyId:              aws.String(keyID),
			IncludeKeyMaterial: types.IncludeKeyMaterialAllKeyMaterial,
			Limit:              aws.Int32(2),
			Marker:             marker,
		})
		if err != nil {
			t.Fatal(err)
		}

		pages = append(pages, page{Size: len(out.Rotations), Truncated: out.Truncated, HasMarker: out.NextMarker != nil})

		for _, r := range out.Rotations {
			listed = append(listed, aws.ToString(r.KeyMaterialId))
		}

		if !out.Truncated {
			break
		}

		marker = out.NextMarker
	}

	golden.New(t).Assert(t.Name(), pages)

	seen := make(map[string]bool, len(listed))
	for _, id := range listed {
		if seen[id] {
			t.Errorf("key material %s listed twice", id)
		}

		seen[id] = true
	}

	if len(listed) != 5 {
		t.Errorf("listed %d key materials, want 5 (the first and four rotations)", len(listed))
	}
}
