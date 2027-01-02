//go:build integration

package integration

import (
	"bytes"
	"context"
	"crypto"
	"crypto/aes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/binary"
	"fmt"
	"hash"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/kms"
	"github.com/aws/aws-sdk-go-v2/service/kms/types"
	"github.com/sivchari/golden"
)

// kmsImportDynamicFields are the fields of import responses that differ between runs.
var kmsImportDynamicFields = []string{
	"ResultMetadata", "KeyId", "Arn", "CreationDate", "ValidTo", "ParametersValidTo",
	"ImportToken", "PublicKey", "KeyMaterialId", "CurrentKeyMaterialId",
}

// kmsKWPIV is the fixed half of the RFC 5649 alternative initial value.
var kmsKWPIV = []byte{0xA6, 0x59, 0x59, 0xA6}

// kmsAESKeyWrapPad wraps plaintext under kek with AES Key Wrap with Padding
// (RFC 5649), as the RSA_AES_KEY_WRAP algorithms require.
func kmsAESKeyWrapPad(t *testing.T, kek, plaintext []byte) []byte {
	t.Helper()

	block, err := aes.NewCipher(kek)
	if err != nil {
		t.Fatal(err)
	}

	padded := (len(plaintext) + 7) / 8 * 8
	buf := make([]byte, 8+padded)
	copy(buf, kmsKWPIV)
	binary.BigEndian.PutUint32(buf[4:8], uint32(len(plaintext)&0xffffffff))
	copy(buf[8:], plaintext)

	if padded == 8 {
		block.Encrypt(buf, buf)

		return buf
	}

	n := padded / 8

	var b [16]byte

	for j := range 6 {
		for i := 1; i <= n; i++ {
			copy(b[:8], buf[:8])
			copy(b[8:], buf[8*i:8*i+8])
			block.Encrypt(b[:], b[:])

			t64 := uint64(n*j + i)
			binary.BigEndian.PutUint64(b[:8], binary.BigEndian.Uint64(b[:8])^t64)
			copy(buf[:8], b[:8])
			copy(buf[8*i:8*i+8], b[8:])
		}
	}

	return buf
}

// kmsWrapKeyMaterial wraps material for ImportKeyMaterial with the wrapping
// public key and algorithm of a GetParametersForImport response.
func kmsWrapKeyMaterial(t *testing.T, algorithm types.AlgorithmSpec, publicKeyDER, material []byte) []byte {
	t.Helper()

	parsed, err := x509.ParsePKIXPublicKey(publicKeyDER)
	if err != nil {
		t.Fatal(err)
	}

	pub, ok := parsed.(*rsa.PublicKey)
	if !ok {
		t.Fatalf("wrapping key is %T, want *rsa.PublicKey", parsed)
	}

	var h hash.Hash

	switch algorithm {
	case types.AlgorithmSpecRsaesOaepSha1, types.AlgorithmSpecRsaAesKeyWrapSha1:
		h = crypto.SHA1.New()
	default:
		h = sha256.New()
	}

	switch algorithm {
	case types.AlgorithmSpecRsaesOaepSha1, types.AlgorithmSpecRsaesOaepSha256:
		wrapped, err := rsa.EncryptOAEP(h, rand.Reader, pub, material, nil)
		if err != nil {
			t.Fatal(err)
		}

		return wrapped
	default:
		aesKey := make([]byte, 32)
		if _, err := rand.Read(aesKey); err != nil {
			t.Fatal(err)
		}

		wrappedAESKey, err := rsa.EncryptOAEP(h, rand.Reader, pub, aesKey, nil)
		if err != nil {
			t.Fatal(err)
		}

		return append(wrappedAESKey, kmsAESKeyWrapPad(t, aesKey, material)...)
	}
}

// kmsImportClient bundles the client and context of one import test.
type kmsImportClient struct {
	t      *testing.T
	client *kms.Client
	ctx    context.Context
}

func newKMSImportClient(t *testing.T) *kmsImportClient {
	t.Helper()

	return &kmsImportClient{t: t, client: newKMSClient(t), ctx: t.Context()}
}

// createExternalKey creates an EXTERNAL key and schedules its deletion when the
// test ends.
func (c *kmsImportClient) createExternalKey(input *kms.CreateKeyInput) string {
	c.t.Helper()

	input.Origin = types.OriginTypeExternal

	return createKMSTestKey(c.t, c.client, input)
}

// parameters calls GetParametersForImport.
func (c *kmsImportClient) parameters(keyID string, algorithm types.AlgorithmSpec, spec types.WrappingKeySpec) *kms.GetParametersForImportOutput {
	c.t.Helper()

	out, err := c.client.GetParametersForImport(c.ctx, &kms.GetParametersForImportInput{
		KeyId:             aws.String(keyID),
		WrappingAlgorithm: algorithm,
		WrappingKeySpec:   spec,
	})
	if err != nil {
		c.t.Fatal(err)
	}

	return out
}

// importInput builds an ImportKeyMaterial request that wraps material with a
// freshly issued wrapping key.
func (c *kmsImportClient) importInput(keyID string, algorithm types.AlgorithmSpec, spec types.WrappingKeySpec, material []byte) *kms.ImportKeyMaterialInput {
	c.t.Helper()

	params := c.parameters(keyID, algorithm, spec)

	return &kms.ImportKeyMaterialInput{
		KeyId:                aws.String(keyID),
		ImportToken:          params.ImportToken,
		EncryptedKeyMaterial: kmsWrapKeyMaterial(c.t, algorithm, params.PublicKey, material),
		ExpirationModel:      types.ExpirationModelTypeKeyMaterialDoesNotExpire,
	}
}

// importMaterial imports material without an expiry using RSAES_OAEP_SHA_256 and RSA_2048.
func (c *kmsImportClient) importMaterial(keyID string, material []byte) *kms.ImportKeyMaterialOutput {
	c.t.Helper()

	out, err := c.client.ImportKeyMaterial(c.ctx, c.importInput(keyID, types.AlgorithmSpecRsaesOaepSha256, types.WrappingKeySpecRsa2048, material))
	if err != nil {
		c.t.Fatal(err)
	}

	return out
}

func (c *kmsImportClient) describe(keyID string) *kms.DescribeKeyOutput {
	c.t.Helper()

	out, err := c.client.DescribeKey(c.ctx, &kms.DescribeKeyInput{KeyId: aws.String(keyID)})
	if err != nil {
		c.t.Fatal(err)
	}

	return out
}

func kmsRandomBytes(t *testing.T, n int) []byte {
	t.Helper()

	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}

	return b
}

func TestKMS_ImportKeyMaterial(t *testing.T) {
	c := newKMSImportClient(t)
	dynamic := golden.WithIgnoreFields(kmsImportDynamicFields...)

	created, err := c.client.CreateKey(c.ctx, &kms.CreateKeyInput{
		Description: aws.String("Imported key material"),
		Origin:      types.OriginTypeExternal,
	})
	if err != nil {
		t.Fatal(err)
	}

	keyID := aws.ToString(created.KeyMetadata.KeyId)
	keyARN := aws.ToString(created.KeyMetadata.Arn)

	t.Cleanup(func() {
		_, _ = c.client.ScheduleKeyDeletion(context.Background(), &kms.ScheduleKeyDeletionInput{KeyId: aws.String(keyID), PendingWindowInDays: aws.Int32(7)})
	})

	golden.New(t, dynamic).Assert(t.Name()+"_describe_pending", c.describe(keyID))

	_, err = c.client.Encrypt(c.ctx, &kms.EncryptInput{KeyId: aws.String(keyID), Plaintext: []byte("pending")})
	if err == nil {
		t.Fatal("Encrypt on a key pending import must fail")
	}

	golden.New(t).Assert(t.Name()+"_encrypt_pending", kmsErrorOf(t, err))

	params := c.parameters(keyID, types.AlgorithmSpecRsaesOaepSha256, types.WrappingKeySpecRsa2048)
	golden.New(t, dynamic).Assert(t.Name()+"_parameters", params)

	if remaining := time.Until(aws.ToTime(params.ParametersValidTo)); remaining < 23*time.Hour || remaining > 24*time.Hour+time.Minute {
		t.Errorf("ParametersValidTo is %s away, want about 24h", remaining)
	}

	if len(params.ImportToken) == 0 {
		t.Error("ImportToken is empty")
	}

	material := kmsRandomBytes(t, 32)
	validTo := time.Now().Add(48 * time.Hour).Truncate(time.Second)

	imported, err := c.client.ImportKeyMaterial(c.ctx, &kms.ImportKeyMaterialInput{
		KeyId:                aws.String(keyID),
		ImportToken:          params.ImportToken,
		EncryptedKeyMaterial: kmsWrapKeyMaterial(t, types.AlgorithmSpecRsaesOaepSha256, params.PublicKey, material),
		ExpirationModel:      types.ExpirationModelTypeKeyMaterialExpires,
		ValidTo:              aws.Time(validTo),
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, dynamic).Assert(t.Name()+"_import", imported)

	for operation, got := range map[string]string{"GetParametersForImport": aws.ToString(params.KeyId), "ImportKeyMaterial": aws.ToString(imported.KeyId)} {
		if got != keyARN {
			t.Errorf("%s KeyId = %q, want the key ARN %q", operation, got, keyARN)
		}
	}

	if len(aws.ToString(imported.KeyMaterialId)) != 64 {
		t.Errorf("KeyMaterialId = %q, want 64 hex characters", aws.ToString(imported.KeyMaterialId))
	}

	described := c.describe(keyID)
	golden.New(t, dynamic).Assert(t.Name()+"_describe_enabled", described)

	if got := aws.ToTime(described.KeyMetadata.ValidTo); !got.Equal(validTo) {
		t.Errorf("ValidTo = %s, want %s", got, validTo)
	}

	// The imported material is what encrypts: the same material in a second
	// key of the same flow must not decrypt the first key's ciphertext.
	encrypted, err := c.client.Encrypt(c.ctx, &kms.EncryptInput{KeyId: aws.String(keyID), Plaintext: []byte("imported")})
	if err != nil {
		t.Fatal(err)
	}

	decrypted, err := c.client.Decrypt(c.ctx, &kms.DecryptInput{CiphertextBlob: encrypted.CiphertextBlob})
	if err != nil {
		t.Fatal(err)
	}

	if string(decrypted.Plaintext) != "imported" {
		t.Errorf("Decrypt = %q, want %q", decrypted.Plaintext, "imported")
	}

	dataKey, err := c.client.GenerateDataKey(c.ctx, &kms.GenerateDataKeyInput{KeyId: aws.String(keyID), KeySpec: types.DataKeySpecAes256})
	if err != nil {
		t.Fatal(err)
	}

	if len(dataKey.Plaintext) != 32 {
		t.Errorf("data key is %d bytes, want 32", len(dataKey.Plaintext))
	}

	// Deleting the material returns the key to PendingImport and blocks Decrypt.
	deleted, err := c.client.DeleteImportedKeyMaterial(c.ctx, &kms.DeleteImportedKeyMaterialInput{KeyId: aws.String(keyID)})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, dynamic).Assert(t.Name()+"_delete", deleted)

	if aws.ToString(deleted.KeyMaterialId) != aws.ToString(imported.KeyMaterialId) {
		t.Errorf("deleted KeyMaterialId = %q, want %q", aws.ToString(deleted.KeyMaterialId), aws.ToString(imported.KeyMaterialId))
	}

	golden.New(t, dynamic).Assert(t.Name()+"_describe_deleted", c.describe(keyID))

	_, err = c.client.Decrypt(c.ctx, &kms.DecryptInput{CiphertextBlob: encrypted.CiphertextBlob})
	if err == nil {
		t.Fatal("Decrypt on a key pending import must fail")
	}

	golden.New(t).Assert(t.Name()+"_decrypt_deleted", kmsErrorOf(t, err))

	// Reimporting the same material restores the key and its old ciphertexts.
	reimported := c.importMaterial(keyID, material)
	if aws.ToString(reimported.KeyMaterialId) != aws.ToString(imported.KeyMaterialId) {
		t.Errorf("reimported KeyMaterialId = %q, want %q", aws.ToString(reimported.KeyMaterialId), aws.ToString(imported.KeyMaterialId))
	}

	restored, err := c.client.Decrypt(c.ctx, &kms.DecryptInput{CiphertextBlob: encrypted.CiphertextBlob})
	if err != nil {
		t.Fatal(err)
	}

	if string(restored.Plaintext) != "imported" {
		t.Errorf("Decrypt after reimport = %q, want %q", restored.Plaintext, "imported")
	}

	described = c.describe(keyID)
	golden.New(t, dynamic).Assert(t.Name()+"_describe_reimported", described)

	if described.KeyMetadata.ValidTo != nil {
		t.Errorf("ValidTo = %v after reimport without expiry, want none", described.KeyMetadata.ValidTo)
	}

	// Only the original material may be imported again.
	if _, err := c.client.DeleteImportedKeyMaterial(c.ctx, &kms.DeleteImportedKeyMaterialInput{KeyId: aws.String(keyID)}); err != nil {
		t.Fatal(err)
	}

	_, err = c.client.ImportKeyMaterial(c.ctx, c.importInput(keyID, types.AlgorithmSpecRsaesOaepSha256, types.WrappingKeySpecRsa2048, kmsRandomBytes(t, 32)))
	assertAPIErrorCode(t, err, "IncorrectKeyMaterialException")
}

func TestKMS_ImportKeyMaterialWrappingAlgorithms(t *testing.T) {
	c := newKMSImportClient(t)

	type outcome struct {
		Algorithm string
		KeySpec   string
		State     string
		Round     bool
	}

	cases := []struct {
		algorithm types.AlgorithmSpec
		spec      types.WrappingKeySpec
	}{
		{types.AlgorithmSpecRsaesOaepSha1, types.WrappingKeySpecRsa2048},
		{types.AlgorithmSpecRsaesOaepSha256, types.WrappingKeySpecRsa3072},
		{types.AlgorithmSpecRsaAesKeyWrapSha1, types.WrappingKeySpecRsa2048},
		{types.AlgorithmSpecRsaAesKeyWrapSha256, types.WrappingKeySpecRsa4096},
	}

	var outcomes []outcome

	for _, tc := range cases {
		keyID := c.createExternalKey(&kms.CreateKeyInput{Description: aws.String("Wrapping " + string(tc.algorithm))})

		params := c.parameters(keyID, tc.algorithm, tc.spec)

		wrappingKey, err := x509.ParsePKIXPublicKey(params.PublicKey)
		if err != nil {
			t.Fatal(err)
		}

		if public, ok := wrappingKey.(*rsa.PublicKey); !ok || fmt.Sprintf("RSA_%d", public.N.BitLen()) != string(tc.spec) {
			t.Errorf("%s: wrapping key does not have the size of its spec", tc.spec)
		}

		if _, err := c.client.ImportKeyMaterial(c.ctx, &kms.ImportKeyMaterialInput{
			KeyId:                aws.String(keyID),
			ImportToken:          params.ImportToken,
			EncryptedKeyMaterial: kmsWrapKeyMaterial(t, tc.algorithm, params.PublicKey, kmsRandomBytes(t, 32)),
			ExpirationModel:      types.ExpirationModelTypeKeyMaterialDoesNotExpire,
		}); err != nil {
			t.Fatalf("%s/%s: %v", tc.algorithm, tc.spec, err)
		}

		encrypted, err := c.client.Encrypt(c.ctx, &kms.EncryptInput{KeyId: aws.String(keyID), Plaintext: []byte("wrapped")})
		if err != nil {
			t.Fatal(err)
		}

		decrypted, err := c.client.Decrypt(c.ctx, &kms.DecryptInput{CiphertextBlob: encrypted.CiphertextBlob})
		if err != nil {
			t.Fatal(err)
		}

		outcomes = append(outcomes, outcome{
			Algorithm: string(tc.algorithm),
			KeySpec:   string(tc.spec),
			State:     string(c.describe(keyID).KeyMetadata.KeyState),
			Round:     string(decrypted.Plaintext) == "wrapped",
		})
	}

	golden.New(t).Assert(t.Name(), outcomes)
}

// kmsPKCS8 returns the key material AWS KMS takes for an asymmetric key.
func kmsPKCS8(t *testing.T, private any) []byte {
	t.Helper()

	der, err := x509.MarshalPKCS8PrivateKey(private)
	if err != nil {
		t.Fatal(err)
	}

	return der
}

func kmsRSAKey(t *testing.T, bits int) *rsa.PrivateKey {
	t.Helper()

	key, err := rsa.GenerateKey(rand.Reader, bits)
	if err != nil {
		t.Fatal(err)
	}

	return key
}

func kmsECDSAKey(t *testing.T, curve elliptic.Curve) *ecdsa.PrivateKey {
	t.Helper()

	key, err := ecdsa.GenerateKey(curve, rand.Reader)
	if err != nil {
		t.Fatal(err)
	}

	return key
}

// requireSingleMaterialLifecycle deletes and reimports the material of an
// asymmetric key, which only ever takes the key material it first had.
func (c *kmsImportClient) requireSingleMaterialLifecycle(keyID string, algorithm types.AlgorithmSpec, material, other []byte) {
	c.t.Helper()

	input := c.importInput(keyID, algorithm, types.WrappingKeySpecRsa3072, material)
	input.ExpirationModel = types.ExpirationModelTypeKeyMaterialExpires
	validTo := time.Now().Add(48 * time.Hour).Truncate(time.Second)
	input.ValidTo = aws.Time(validTo)

	if _, err := c.client.ImportKeyMaterial(c.ctx, input); err != nil {
		c.t.Fatal(err)
	}

	if got := c.describe(keyID).KeyMetadata; !aws.ToTime(got.ValidTo).Equal(validTo) || got.ExpirationModel != types.ExpirationModelTypeKeyMaterialExpires {
		c.t.Errorf("after reimport with expiry: ValidTo = %v, ExpirationModel = %s", got.ValidTo, got.ExpirationModel)
	}

	_, err := c.client.DeleteImportedKeyMaterial(c.ctx, &kms.DeleteImportedKeyMaterialInput{KeyId: aws.String(keyID), KeyMaterialId: aws.String(kmsMissingGrantID)})
	assertAPIErrorCode(c.t, err, "NotFoundException")

	if _, err := c.client.DeleteImportedKeyMaterial(c.ctx, &kms.DeleteImportedKeyMaterialInput{KeyId: aws.String(keyID)}); err != nil {
		c.t.Fatal(err)
	}

	if got := c.describe(keyID).KeyMetadata; got.KeyState != types.KeyStatePendingImport || got.ValidTo != nil {
		c.t.Errorf("after delete: state %s, ValidTo %v; want %s without expiry", got.KeyState, got.ValidTo, types.KeyStatePendingImport)
	}

	if _, err := c.client.GetPublicKey(c.ctx, &kms.GetPublicKeyInput{KeyId: aws.String(keyID)}); err == nil {
		c.t.Error("GetPublicKey after delete must fail")
	}

	_, err = c.client.ImportKeyMaterial(c.ctx, c.importInput(keyID, algorithm, types.WrappingKeySpecRsa3072, other))
	assertAPIErrorCode(c.t, err, "IncorrectKeyMaterialException")

	restore := func(want types.KeyState) {
		c.t.Helper()

		if _, err := c.client.ImportKeyMaterial(c.ctx, c.importInput(keyID, algorithm, types.WrappingKeySpecRsa3072, material)); err != nil {
			c.t.Fatal(err)
		}

		if got := c.describe(keyID).KeyMetadata.KeyState; got != want {
			c.t.Errorf("state after reimport = %s, want %s", got, want)
		}
	}

	restore(types.KeyStateEnabled)

	if _, err := c.client.DisableKey(c.ctx, &kms.DisableKeyInput{KeyId: aws.String(keyID)}); err != nil {
		c.t.Fatal(err)
	}

	restore(types.KeyStateDisabled)

	c.requireDeletePendingKeepsState(keyID)
}

// requireDeletePendingKeepsState deletes the material of a key pending deletion,
// which must stay in that state.
func (c *kmsImportClient) requireDeletePendingKeepsState(keyID string) {
	c.t.Helper()

	if _, err := c.client.ScheduleKeyDeletion(c.ctx, &kms.ScheduleKeyDeletionInput{KeyId: aws.String(keyID), PendingWindowInDays: aws.Int32(7)}); err != nil {
		c.t.Fatal(err)
	}

	if _, err := c.client.DeleteImportedKeyMaterial(c.ctx, &kms.DeleteImportedKeyMaterialInput{KeyId: aws.String(keyID)}); err != nil {
		c.t.Fatal(err)
	}

	if got := c.describe(keyID).KeyMetadata.KeyState; got != types.KeyStatePendingDeletion {
		c.t.Errorf("state = %s after deleting the material of a key pending deletion, want %s", got, types.KeyStatePendingDeletion)
	}
}

func TestKMS_ImportKeyMaterialHMAC(t *testing.T) {
	c := newKMSImportClient(t)
	keyID := c.createExternalKey(&kms.CreateKeyInput{
		Description: aws.String("Imported HMAC"),
		KeySpec:     types.KeySpecHmac256,
		KeyUsage:    types.KeyUsageTypeGenerateVerifyMac,
	})

	c.importMaterial(keyID, kmsRandomBytes(t, 32))

	if got := c.describe(keyID).KeyMetadata.KeyState; got != types.KeyStateEnabled {
		t.Errorf("state = %s, want %s", got, types.KeyStateEnabled)
	}
}

func TestKMS_ImportKeyMaterialAsymmetric(t *testing.T) {
	c := newKMSImportClient(t)

	rsaKey := kmsRSAKey(t, 2048)
	eccKey := kmsECDSAKey(t, elliptic.P256())

	cases := []struct {
		name      string
		spec      types.KeySpec
		signing   types.SigningAlgorithmSpec
		private   any
		other     any
		public    any
		algorithm types.AlgorithmSpec
	}{
		{"rsa", types.KeySpecRsa2048, types.SigningAlgorithmSpecRsassaPkcs1V15Sha256, rsaKey, kmsRSAKey(t, 2048), &rsaKey.PublicKey, types.AlgorithmSpecRsaAesKeyWrapSha256},
		{"ecc", types.KeySpecEccNistP256, types.SigningAlgorithmSpecEcdsaSha256, eccKey, kmsECDSAKey(t, elliptic.P256()), &eccKey.PublicKey, types.AlgorithmSpecRsaesOaepSha256},
	}

	outcomes := make(map[string]string, len(cases))

	for _, tc := range cases {
		keyID := c.createExternalKey(&kms.CreateKeyInput{
			Description: aws.String("Imported asymmetric " + tc.name),
			KeySpec:     tc.spec,
			KeyUsage:    types.KeyUsageTypeSignVerify,
		})

		_, err := c.client.GetPublicKey(c.ctx, &kms.GetPublicKeyInput{KeyId: aws.String(keyID)})
		if err == nil {
			t.Fatalf("%s: GetPublicKey before import must fail", tc.name)
		}

		outcomes[tc.name+"_public_key_pending"] = kmsErrorOf(t, err).Code

		der := kmsPKCS8(t, tc.private)

		if _, err := c.client.ImportKeyMaterial(c.ctx, c.importInput(keyID, tc.algorithm, types.WrappingKeySpecRsa3072, der)); err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}

		publicKey, err := c.client.GetPublicKey(c.ctx, &kms.GetPublicKeyInput{KeyId: aws.String(keyID)})
		if err != nil {
			t.Fatal(err)
		}

		wantPublic, err := x509.MarshalPKIXPublicKey(tc.public)
		if err != nil {
			t.Fatal(err)
		}

		outcomes[tc.name+"_public_key_matches"] = fmt.Sprint(bytes.Equal(publicKey.PublicKey, wantPublic))

		signed, err := c.client.Sign(c.ctx, &kms.SignInput{
			KeyId:            aws.String(keyID),
			Message:          []byte("message"),
			MessageType:      types.MessageTypeRaw,
			SigningAlgorithm: tc.signing,
		})
		if err != nil {
			t.Fatal(err)
		}

		verified, err := c.client.Verify(c.ctx, &kms.VerifyInput{
			KeyId:            aws.String(keyID),
			Message:          []byte("message"),
			MessageType:      types.MessageTypeRaw,
			Signature:        signed.Signature,
			SigningAlgorithm: tc.signing,
		})
		if err != nil {
			t.Fatal(err)
		}

		outcomes[tc.name+"_verified"] = fmt.Sprint(verified.SignatureValid)
		outcomes[tc.name+"_state"] = string(c.describe(keyID).KeyMetadata.KeyState)

		c.requireSingleMaterialLifecycle(keyID, tc.algorithm, der, kmsPKCS8(t, tc.other))
	}

	golden.New(t).Assert(t.Name(), outcomes)
}

func TestKMS_ImportKeyMaterialErrors(t *testing.T) {
	c := newKMSImportClient(t)

	external := c.createExternalKey(&kms.CreateKeyInput{Description: aws.String("Import errors external")})
	other := c.createExternalKey(&kms.CreateKeyInput{Description: aws.String("Import errors other external")})
	native := createKMSTestKey(t, c.client, &kms.CreateKeyInput{Description: aws.String("Import errors native")})
	asymmetric := c.createExternalKey(&kms.CreateKeyInput{
		Description: aws.String("Import errors asymmetric"),
		KeySpec:     types.KeySpecRsa2048,
		KeyUsage:    types.KeyUsageTypeSignVerify,
	})
	imported := c.createExternalKey(&kms.CreateKeyInput{Description: aws.String("Import errors imported")})
	p384 := c.createExternalKey(&kms.CreateKeyInput{
		Description: aws.String("Import errors P-384"),
		KeySpec:     types.KeySpecEccNistP384,
		KeyUsage:    types.KeyUsageTypeSignVerify,
	})
	p521 := c.createExternalKey(&kms.CreateKeyInput{
		Description: aws.String("Import errors P-521"),
		KeySpec:     types.KeySpecEccNistP521,
		KeyUsage:    types.KeyUsageTypeSignVerify,
	})
	hmacKey := c.createExternalKey(&kms.CreateKeyInput{
		Description: aws.String("Import errors HMAC"),
		KeySpec:     types.KeySpecHmac256,
		KeyUsage:    types.KeyUsageTypeGenerateVerifyMac,
	})

	material := kmsRandomBytes(t, 32)
	c.importMaterial(imported, material)

	// The token is issued while the key can still be imported into.
	pending := c.createExternalKey(&kms.CreateKeyInput{Description: aws.String("Import errors pending deletion")})
	pendingImport := c.importInput(pending, types.AlgorithmSpecRsaesOaepSha256, types.WrappingKeySpecRsa2048, material)

	if _, err := c.client.ScheduleKeyDeletion(c.ctx, &kms.ScheduleKeyDeletionInput{KeyId: aws.String(pending), PendingWindowInDays: aws.Int32(7)}); err != nil {
		t.Fatal(err)
	}

	ctx := c.ctx
	future := time.Now().Add(24 * time.Hour)

	getParams := func(keyID string, algorithm types.AlgorithmSpec, spec types.WrappingKeySpec) func() error {
		return func() error {
			_, err := c.client.GetParametersForImport(ctx, &kms.GetParametersForImportInput{
				KeyId:             aws.String(keyID),
				WrappingAlgorithm: algorithm,
				WrappingKeySpec:   spec,
			})

			return err
		}
	}
	importWith := func(keyID string, mutate func(*kms.ImportKeyMaterialInput), material []byte) func() error {
		return func() error {
			// An RSA private key can only be wrapped with an RSA_AES algorithm.
			algorithm := types.AlgorithmSpecRsaesOaepSha256
			if keyID == asymmetric {
				algorithm = types.AlgorithmSpecRsaAesKeyWrapSha256
			}

			input := c.importInput(keyID, algorithm, types.WrappingKeySpecRsa2048, material)
			mutate(input)

			_, err := c.client.ImportKeyMaterial(ctx, input)

			return err
		}
	}
	keep := func(*kms.ImportKeyMaterialInput) {}

	cases := map[string]func() error{
		"parameters_not_found":          getParams(kmsMissingKeyID, types.AlgorithmSpecRsaesOaepSha256, types.WrappingKeySpecRsa2048),
		"parameters_aws_kms_origin":     getParams(native, types.AlgorithmSpecRsaesOaepSha256, types.WrappingKeySpecRsa2048),
		"parameters_pkcs1_algorithm":    getParams(external, types.AlgorithmSpecRsaesPkcs1V15, types.WrappingKeySpecRsa2048),
		"parameters_unknown_algorithm":  getParams(external, types.AlgorithmSpec("AES_GCM"), types.WrappingKeySpecRsa2048),
		"parameters_unknown_spec":       getParams(external, types.AlgorithmSpecRsaesOaepSha256, types.WrappingKeySpec("RSA_1024")),
		"parameters_oaep_for_rsa_key":   getParams(asymmetric, types.AlgorithmSpecRsaesOaepSha256, types.WrappingKeySpecRsa2048),
		"import_not_found":              importWith(external, func(in *kms.ImportKeyMaterialInput) { in.KeyId = aws.String(kmsMissingKeyID) }, material),
		"import_aws_kms_origin":         importWith(external, func(in *kms.ImportKeyMaterialInput) { in.KeyId = aws.String(native) }, material),
		"import_garbage_token":          importWith(external, func(in *kms.ImportKeyMaterialInput) { in.ImportToken = []byte("not a token") }, material),
		"import_token_of_other_key":     importWith(external, func(in *kms.ImportKeyMaterialInput) { in.KeyId = aws.String(other) }, material),
		"import_undecryptable_material": importWith(external, func(in *kms.ImportKeyMaterialInput) { in.EncryptedKeyMaterial = kmsRandomBytes(t, 256) }, material),
		// The key wrap has its own integrity check, behind the RSA layer.
		"import_tampered_key_wrap": importWith(asymmetric, func(in *kms.ImportKeyMaterialInput) {
			in.EncryptedKeyMaterial[len(in.EncryptedKeyMaterial)-1] ^= 1
		}, material),
		"import_short_material": importWith(external, keep, kmsRandomBytes(t, 16)),
		"import_expires_without_valid_to": importWith(external, func(in *kms.ImportKeyMaterialInput) {
			in.ExpirationModel = types.ExpirationModelTypeKeyMaterialExpires
		}, material),
		"import_does_not_expire_with_valid_to": importWith(external, func(in *kms.ImportKeyMaterialInput) { in.ValidTo = aws.Time(future) }, material),
		"import_valid_to_in_past": importWith(external, func(in *kms.ImportKeyMaterialInput) {
			in.ExpirationModel = types.ExpirationModelTypeKeyMaterialExpires
			in.ValidTo = aws.Time(time.Now().Add(-time.Hour))
		}, material),
		"import_valid_to_beyond_365_days": importWith(external, func(in *kms.ImportKeyMaterialInput) {
			in.ExpirationModel = types.ExpirationModelTypeKeyMaterialExpires
			in.ValidTo = aws.Time(time.Now().Add(366 * 24 * time.Hour))
		}, material),
		"import_unknown_expiration_model": importWith(external, func(in *kms.ImportKeyMaterialInput) {
			in.ExpirationModel = types.ExpirationModelType("SOMETIMES")
		}, material),
		"import_existing_without_history": importWith(external, func(in *kms.ImportKeyMaterialInput) {
			in.ImportType = types.ImportTypeExistingKeyMaterial
		}, material),
		"import_new_material_again": importWith(imported, func(in *kms.ImportKeyMaterialInput) {
			in.ImportType = types.ImportTypeNewKeyMaterial
		}, material),
		"import_different_material": importWith(imported, keep, kmsRandomBytes(t, 32)),
		"import_import_type_on_asymmetric": importWith(asymmetric, func(in *kms.ImportKeyMaterialInput) {
			in.ImportType = types.ImportTypeNewKeyMaterial
		}, material),
		"import_wrong_key_type": importWith(asymmetric, keep, material),
		"import_wrong_rsa_size": importWith(asymmetric, keep, kmsPKCS8(t, kmsRSAKey(t, 1024))),
		"import_wrong_curve":    importWith(p384, keep, kmsPKCS8(t, kmsECDSAKey(t, elliptic.P256()))),
		"import_hmac_too_short": importWith(hmacKey, keep, kmsRandomBytes(t, 31)),
		"import_hmac_too_long":  importWith(hmacKey, keep, kmsRandomBytes(t, 129)),
		"parameters_sm2":        getParams(external, types.AlgorithmSpecSm2pke, types.WrappingKeySpecRsa2048),
		"parameters_p521_oaep":  getParams(p521, types.AlgorithmSpecRsaesOaepSha256, types.WrappingKeySpecRsa2048),
		"import_pending_deletion": func() error {
			_, err := c.client.ImportKeyMaterial(ctx, pendingImport)

			return err
		},
		// The default expiration model expires, so it needs a ValidTo.
		"import_expiration_model_omitted": importWith(external, func(in *kms.ImportKeyMaterialInput) { in.ExpirationModel = "" }, material),
		"import_unknown_import_type": importWith(external, func(in *kms.ImportKeyMaterialInput) {
			in.ImportType = types.ImportType("SOMETIMES")
		}, material),
		"import_description_too_long": importWith(external, func(in *kms.ImportKeyMaterialInput) {
			in.KeyMaterialDescription = aws.String(strings.Repeat("d", 257))
		}, material),
		"import_description_bad_character": importWith(external, func(in *kms.ImportKeyMaterialInput) {
			in.KeyMaterialDescription = aws.String("not allowed!")
		}, material),
		"import_material_id_too_short": importWith(external, func(in *kms.ImportKeyMaterialInput) {
			in.KeyMaterialId = aws.String("abc")
		}, material),
		"import_material_id_not_hex": importWith(external, func(in *kms.ImportKeyMaterialInput) {
			in.KeyMaterialId = aws.String(strings.Repeat("z", 64))
		}, material),
		"enable_pending_import": func() error {
			_, err := c.client.EnableKey(ctx, &kms.EnableKeyInput{KeyId: aws.String(external)})

			return err
		},
		"disable_pending_import": func() error {
			_, err := c.client.DisableKey(ctx, &kms.DisableKeyInput{KeyId: aws.String(external)})

			return err
		},
		"generate_data_key_pending_import": func() error {
			_, err := c.client.GenerateDataKey(ctx, &kms.GenerateDataKeyInput{KeyId: aws.String(external), KeySpec: types.DataKeySpecAes256})

			return err
		},
		"sign_pending_import": func() error {
			_, err := c.client.Sign(ctx, &kms.SignInput{
				KeyId:            aws.String(asymmetric),
				Message:          []byte("message"),
				SigningAlgorithm: types.SigningAlgorithmSpecRsassaPkcs1V15Sha256,
			})

			return err
		},
		"rotation_pending_import": func() error {
			_, err := c.client.EnableKeyRotation(ctx, &kms.EnableKeyRotationInput{KeyId: aws.String(external)})

			return err
		},
		"delete_material_aws_kms_origin": func() error {
			_, err := c.client.DeleteImportedKeyMaterial(ctx, &kms.DeleteImportedKeyMaterialInput{KeyId: aws.String(native)})

			return err
		},
		"delete_material_not_found": func() error {
			_, err := c.client.DeleteImportedKeyMaterial(ctx, &kms.DeleteImportedKeyMaterialInput{KeyId: aws.String(kmsMissingKeyID)})

			return err
		},
		"delete_material_unknown_id": func() error {
			_, err := c.client.DeleteImportedKeyMaterial(ctx, &kms.DeleteImportedKeyMaterialInput{
				KeyId:         aws.String(imported),
				KeyMaterialId: aws.String(kmsMissingGrantID),
			})

			return err
		},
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

	// Rejected calls must leave the imported key usable.
	if state := c.describe(imported).KeyMetadata.KeyState; state != types.KeyStateEnabled {
		t.Errorf("imported key state = %s after rejected calls, want %s", state, types.KeyStateEnabled)
	}
}

func TestKMS_ImportKeyMaterialKeepsKeyState(t *testing.T) {
	c := newKMSImportClient(t)
	keyID := c.createExternalKey(&kms.CreateKeyInput{Description: aws.String("Import into disabled key")})
	material := kmsRandomBytes(t, 32)

	c.importMaterial(keyID, material)

	if _, err := c.client.DisableKey(c.ctx, &kms.DisableKeyInput{KeyId: aws.String(keyID)}); err != nil {
		t.Fatal(err)
	}

	// Reimporting to change the expiry must not re-enable the key.
	c.importMaterial(keyID, material)

	golden.New(t, golden.WithIgnoreFields(kmsImportDynamicFields...)).Assert(t.Name(), c.describe(keyID))

	c.requireDeletePendingKeepsState(keyID)
}
