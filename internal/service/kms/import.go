package kms

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"fmt"
	"hash"
	"io"
	"time"

	"github.com/sivchari/kumo/internal/panics"
)

// Wrapping algorithms of the GetParametersForImport API reference.
const (
	wrappingAlgorithmOAEPSHA1       = "RSAES_OAEP_SHA_1"
	wrappingAlgorithmOAEPSHA256     = "RSAES_OAEP_SHA_256"
	wrappingAlgorithmRSAAESWrapSHA1 = "RSA_AES_KEY_WRAP_SHA_1"
	wrappingAlgorithmRSAAESWrapSHA2 = "RSA_AES_KEY_WRAP_SHA_256"
	// wrappingAlgorithmPKCS1 and wrappingAlgorithmSM2PKE are valid API values
	// that AWS KMS does not support in this Region.
	wrappingAlgorithmPKCS1  = "RSAES_PKCS1_V1_5"
	wrappingAlgorithmSM2PKE = "SM2PKE"
)

// Wrapping key specs of the GetParametersForImport API reference.
const (
	wrappingKeySpecRSA2048 = "RSA_2048"
	wrappingKeySpecRSA3072 = "RSA_3072"
	wrappingKeySpecRSA4096 = "RSA_4096"
	// wrappingKeySpecSM2 is a valid API value that is only offered in the
	// China Regions.
	wrappingKeySpecSM2 = "SM2"
)

// Expiration models and import types of the ImportKeyMaterial API reference.
const (
	expirationModelExpires       = "KEY_MATERIAL_EXPIRES"
	expirationModelDoesNotExpire = "KEY_MATERIAL_DOES_NOT_EXPIRE"
	importTypeNewKeyMaterial     = "NEW_KEY_MATERIAL"
	importTypeExistingMaterial   = "EXISTING_KEY_MATERIAL"
)

// Import limits from the AWS KMS developer guide.
const (
	// importParametersValidity is how long an import token and wrapping key
	// stay valid.
	importParametersValidity = 24 * time.Hour
	// maxKeyMaterialValidity is the furthest ValidTo may lie from the request.
	maxKeyMaterialValidity = 365 * 24 * time.Hour
	// symmetricKeyMaterialBytes is the size of symmetric encryption key material.
	symmetricKeyMaterialBytes = 32
	// maxHMACKeyMaterialBytes is the largest HMAC key, 1024 bits.
	maxHMACKeyMaterialBytes = 128
	// importTokenBytes is the size of the opaque import token.
	importTokenBytes = 48
	// wrappingAESKeyMaxBytes bounds the AES key of an RSA_AES_KEY_WRAP blob.
	wrappingAESKeyMaxBytes = 32
)

const (
	errInvalidImportToken   = "InvalidImportTokenException"
	errExpiredImportToken   = "ExpiredImportTokenException"
	errIncorrectKeyMaterial = "IncorrectKeyMaterialException"
)

// ImportToken is an issued import token with the wrapping key it is bound to.
type ImportToken struct {
	KeyID             string
	WrappingAlgorithm string
	// WrappingKey is the PKCS#8 DER private wrapping key.
	WrappingKey []byte
	ValidTo     time.Time
}

// ImportParameters is the result of GetParametersForImport.
type ImportParameters struct {
	KeyArn      string
	ImportToken []byte
	// PublicKey is the PKIX DER wrapping public key.
	PublicKey []byte
	ValidTo   time.Time
}

// ImportedKeyMaterial identifies the key material an import operation touched.
type ImportedKeyMaterial struct {
	KeyArn        string
	KeyMaterialID string
}

// wrappingKeyBits returns the modulus size of a supported wrapping key spec.
func wrappingKeyBits(spec string) (int, bool) {
	switch spec {
	case wrappingKeySpecRSA2048:
		return 2048, true
	case wrappingKeySpecRSA3072:
		return 3072, true
	case wrappingKeySpecRSA4096:
		return 4096, true
	default:
		return 0, false
	}
}

// isOAEPAlgorithm reports whether algorithm wraps key material directly with
// RSAES-OAEP.
func isOAEPAlgorithm(algorithm string) bool {
	return algorithm == wrappingAlgorithmOAEPSHA1 || algorithm == wrappingAlgorithmOAEPSHA256
}

// oaepHash returns the OAEP hash of a supported wrapping algorithm. SHA-1 is
// requested through crypto.SHA1, which the crypto/x509 import registers, since
// the RSAES_OAEP_SHA_1 and RSA_AES_KEY_WRAP_SHA_1 algorithms dictate it.
func oaepHash(algorithm string) hash.Hash {
	if algorithm == wrappingAlgorithmOAEPSHA1 || algorithm == wrappingAlgorithmRSAAESWrapSHA1 {
		return crypto.SHA1.New()
	}

	return sha256.New()
}

// requireWrappingSupport rejects wrapping algorithms and key specs that are valid
// API values but unavailable.
func requireWrappingSupport(algorithm, keySpec string) error {
	if algorithm == wrappingAlgorithmPKCS1 {
		return &ServiceError{Code: errUnsupported, Message: "AWS KMS does not support the " + wrappingAlgorithmPKCS1 + " wrapping algorithm."}
	}

	if algorithm == wrappingAlgorithmSM2PKE || keySpec == wrappingKeySpecSM2 {
		return &ServiceError{Code: errUnsupported, Message: "The SM2 wrapping algorithm and key spec are only available in the China Regions."}
	}

	return nil
}

// requireImportable checks that key can receive imported key material wrapped
// with the given algorithm and wrapping key spec.
func requireImportable(key *Key, algorithm, wrappingKeySpec string) error {
	if key.Origin != originExternal {
		return &ServiceError{Code: errUnsupported, Message: key.Arn + " origin is " + key.Origin + " which is not valid for this operation."}
	}

	if key.KeyState == KeyStatePendingDeletion {
		return &ServiceError{Code: errInvalidKeyState, Message: key.Arn + " is pending deletion."}
	}

	if algorithm == "" {
		return nil
	}

	if isRSASpec(key.KeySpec) && isOAEPAlgorithm(algorithm) {
		return &ServiceError{Code: errUnsupported, Message: "RSA private key material can only be wrapped with an RSA_AES_KEY_WRAP algorithm."}
	}

	if key.KeySpec == KeySpecECCNistP521 && isOAEPAlgorithm(algorithm) && wrappingKeySpec == wrappingKeySpecRSA2048 {
		return &ServiceError{Code: errUnsupported, Message: "ECC_NIST_P521 key material cannot be wrapped with an RSA_2048 wrapping key and an RSAES_OAEP algorithm."}
	}

	return nil
}

// rejectPendingImport fails with KMSInvalidStateException for a key that holds
// no key material.
func rejectPendingImport(key *Key) error {
	if key.KeyState == KeyStatePendingImport {
		return &ServiceError{Code: errInvalidKeyState, Message: key.Arn + " is pending import."}
	}

	return nil
}

// GetParametersForImport issues a wrapping public key and import token for an
// EXTERNAL key. Every call yields a new RSA key pair; earlier tokens stay valid
// until they expire.
func (s *MemoryStorage) GetParametersForImport(_ context.Context, keyID, wrappingAlgorithm, wrappingKeySpec string) (*ImportParameters, error) {
	if err := requireWrappingSupport(wrappingAlgorithm, wrappingKeySpec); err != nil {
		return nil, err
	}

	bits, ok := wrappingKeyBits(wrappingKeySpec)
	if !ok {
		return nil, &ServiceError{Code: errValidation, Message: "Unsupported WrappingKeySpec " + wrappingKeySpec}
	}

	if err := s.checkImportable(keyID, wrappingAlgorithm, wrappingKeySpec); err != nil {
		return nil, err
	}

	// Generating the wrapping key is slow, so it happens outside the lock.
	wrappingKey, err := rsa.GenerateKey(rand.Reader, bits)
	if err != nil {
		return nil, &ServiceError{Code: errDependencyTimeout, Message: "Failed to generate the wrapping key"}
	}

	privateDER, err := x509.MarshalPKCS8PrivateKey(wrappingKey)
	if err != nil {
		return nil, &ServiceError{Code: errDependencyTimeout, Message: "Failed to encode the wrapping key"}
	}

	publicDER, err := x509.MarshalPKIXPublicKey(&wrappingKey.PublicKey)
	if err != nil {
		return nil, &ServiceError{Code: errDependencyTimeout, Message: "Failed to encode the wrapping key"}
	}

	token := make([]byte, importTokenBytes)
	if _, err := io.ReadFull(rand.Reader, token); err != nil {
		return nil, &ServiceError{Code: errDependencyTimeout, Message: "Failed to generate the import token"}
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	key, err := s.getKeyByIDLocked(keyID)
	if err != nil {
		return nil, err
	}

	if err := requireImportable(key, wrappingAlgorithm, wrappingKeySpec); err != nil {
		return nil, err
	}

	now := time.Now()
	s.pruneImportTokensLocked(now)

	validTo := now.Add(importParametersValidity)
	s.ImportTokens[hex.EncodeToString(token)] = &ImportToken{
		KeyID:             key.KeyID,
		WrappingAlgorithm: wrappingAlgorithm,
		WrappingKey:       privateDER,
		ValidTo:           validTo,
	}
	s.saveLocked()

	return &ImportParameters{KeyArn: key.Arn, ImportToken: token, PublicKey: publicDER, ValidTo: validTo}, nil
}

// checkImportable resolves keyID and checks it can be imported into.
func (s *MemoryStorage) checkImportable(keyID, wrappingAlgorithm, wrappingKeySpec string) error {
	s.mu.RLock()
	defer s.mu.RUnlock()

	key, err := s.getKeyByIDLocked(keyID)
	if err != nil {
		return err
	}

	return requireImportable(key, wrappingAlgorithm, wrappingKeySpec)
}

// pruneImportTokensLocked drops tokens that expired more than one validity
// period ago. Younger expired tokens stay so that using one reports
// ExpiredImportTokenException rather than InvalidImportTokenException.
func (s *MemoryStorage) pruneImportTokensLocked(now time.Time) {
	for id, token := range s.ImportTokens {
		if now.Sub(token.ValidTo) > importParametersValidity {
			delete(s.ImportTokens, id)
		}
	}
}

// ImportKeyMaterial unwraps the key material in req and associates it with an
// EXTERNAL key, which becomes Enabled unless it is disabled or pending deletion.
//
// A key keeps the identity of the materials imported into it, so after
// DeleteImportedKeyMaterial or expiry only those same materials are accepted.
// Only a symmetric encryption key takes further, different material: it waits
// pending rotation until RotateKeyOnDemand makes it current.
func (s *MemoryStorage) ImportKeyMaterial(_ context.Context, req *ImportKeyMaterialRequest) (*ImportedKeyMaterial, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	key, err := s.getKeyByIDLocked(req.KeyID)
	if err != nil {
		return nil, err
	}

	token, err := s.importTokenFor(key, req)
	if err != nil {
		return nil, err
	}

	validTo, err := resolveValidTo(req)
	if err != nil {
		return nil, err
	}

	material, err := unwrapKeyMaterial(token, req.EncryptedKeyMaterial)
	if err != nil {
		return nil, err
	}

	symmetric, asymmetric, err := validateKeyMaterial(key, material)
	if err != nil {
		return nil, err
	}

	materialID := keyMaterialID(key.KeyID, symmetric, asymmetric)

	if key.usesMaterials() {
		err = s.importSymmetricLocked(key, req, materialID, symmetric, validTo)
	} else {
		err = s.importSingleMaterialLocked(key, materialID, symmetric, asymmetric, validTo)
	}

	if err != nil {
		return nil, err
	}

	s.saveLocked()

	return &ImportedKeyMaterial{KeyArn: key.Arn, KeyMaterialID: materialID}, nil
}

// importSingleMaterialLocked stores the material of an asymmetric or HMAC key,
// which accepts only the material first imported into it.
func (s *MemoryStorage) importSingleMaterialLocked(key *Key, materialID string, symmetric, asymmetric []byte, validTo time.Time) error {
	if key.ImportedKeyMaterialID != "" && materialID != key.ImportedKeyMaterialID {
		return &ServiceError{Code: errIncorrectKeyMaterial, Message: "The key material is not the same key material that was previously imported into the KMS key."}
	}

	key.KeyMaterial = symmetric
	key.AsymmetricKey = asymmetric
	key.ImportedKeyMaterialID = materialID
	key.ExpirationModel = expirationModelDoesNotExpire
	key.ValidTo = nil

	if !validTo.IsZero() {
		key.ExpirationModel = expirationModelExpires
		key.ValidTo = &validTo
	}

	if key.KeyState == KeyStatePendingImport {
		key.KeyState = KeyStateEnabled
		key.Enabled = true
	}

	s.armExpiryLocked(key.KeyID, materialID, key.ValidTo)

	return nil
}

// importTokenFor validates the key and the import token of req and returns the
// token.
func (s *MemoryStorage) importTokenFor(key *Key, req *ImportKeyMaterialRequest) (*ImportToken, error) {
	if err := requireImportable(key, "", ""); err != nil {
		return nil, err
	}

	if key.KeySpec != KeySpecSymmetricDefault && (req.ImportType != "" || req.KeyMaterialDescription != nil || req.KeyMaterialID != "") {
		return nil, &ServiceError{Code: errUnsupported, Message: "ImportType, KeyMaterialDescription and KeyMaterialId are only supported for symmetric encryption KMS keys."}
	}

	token, ok := s.ImportTokens[hex.EncodeToString(req.ImportToken)]
	if !ok || token.KeyID != key.KeyID {
		return nil, &ServiceError{Code: errInvalidImportToken, Message: "The provided import token is invalid or is associated with a different KMS key."}
	}

	if !time.Now().Before(token.ValidTo) {
		return nil, &ServiceError{Code: errExpiredImportToken, Message: "The import token is expired. Use GetParametersForImport to get a new import token and public key."}
	}

	return token, nil
}

// resolveValidTo checks the ExpirationModel and ValidTo of req against each other
// and the 365 day limit, returning the expiry to record or the zero time for
// none.
func resolveValidTo(req *ImportKeyMaterialRequest) (time.Time, error) {
	if req.ExpirationModel == expirationModelDoesNotExpire {
		if req.ValidTo != nil {
			return time.Time{}, &ServiceError{Code: errValidation, Message: "ValidTo must be omitted when ExpirationModel is " + expirationModelDoesNotExpire + "."}
		}

		return time.Time{}, nil
	}

	if req.ValidTo == nil {
		return time.Time{}, &ServiceError{Code: errValidation, Message: "ValidTo is required when ExpirationModel is " + expirationModelExpires + "."}
	}

	sec := int64(*req.ValidTo)
	validTo := time.Unix(sec, int64((*req.ValidTo-float64(sec))*float64(time.Second)))
	now := time.Now()

	if !validTo.After(now) {
		return time.Time{}, &ServiceError{Code: errValidation, Message: "ValidTo must be a future date and time."}
	}

	if validTo.After(now.Add(maxKeyMaterialValidity)) {
		return time.Time{}, &ServiceError{Code: errValidation, Message: "ValidTo must be within 365 days of the request."}
	}

	return validTo, nil
}

// unwrapKeyMaterial recovers the key material wrapped under the token's
// wrapping key, failing with InvalidCiphertextException when it cannot.
func unwrapKeyMaterial(token *ImportToken, wrapped []byte) ([]byte, error) {
	invalid := &ServiceError{Code: errInvalidCiphertext, Message: "The encrypted key material could not be decrypted with the wrapping key."}

	parsed, err := x509.ParsePKCS8PrivateKey(token.WrappingKey)
	if err != nil {
		return nil, invalid
	}

	wrappingKey, ok := parsed.(*rsa.PrivateKey)
	if !ok {
		return nil, invalid
	}

	if isOAEPAlgorithm(token.WrappingAlgorithm) {
		material, err := rsa.DecryptOAEP(oaepHash(token.WrappingAlgorithm), nil, wrappingKey, wrapped, nil)
		if err != nil {
			return nil, invalid
		}

		return material, nil
	}

	// RSA_AES_KEY_WRAP: the RSA-wrapped AES key comes first, then the key
	// material wrapped with that AES key.
	modulusBytes := wrappingKey.Size()
	if len(wrapped) <= modulusBytes {
		return nil, invalid
	}

	aesKey, err := rsa.DecryptOAEP(oaepHash(token.WrappingAlgorithm), nil, wrappingKey, wrapped[:modulusBytes], nil)
	if err != nil || len(aesKey) > wrappingAESKeyMaxBytes {
		return nil, invalid
	}

	material, err := aesKeyUnwrapPad(aesKey, wrapped[modulusBytes:])
	if err != nil {
		return nil, invalid
	}

	return material, nil
}

// validateKeyMaterial checks that material is acceptable for key's spec and
// returns the symmetric or asymmetric form to store.
func validateKeyMaterial(key *Key, material []byte) (symmetric, asymmetric []byte, err error) {
	incorrect := func(reason string) error {
		return &ServiceError{Code: errIncorrectKeyMaterial, Message: "The key material does not meet the requirements of " + string(key.KeySpec) + ": " + reason}
	}

	switch {
	case key.KeySpec == KeySpecSymmetricDefault:
		if len(material) != symmetricKeyMaterialBytes {
			return nil, nil, incorrect("it must be 256 bits long.")
		}

		return material, nil, nil
	case isAsymmetricSpec(key.KeySpec):
		der, reason := canonicalPrivateKey(key.KeySpec, material)
		if reason != "" {
			return nil, nil, incorrect(reason)
		}

		return nil, der, nil
	}

	minBytes, ok := hmacKeyBytes(key.KeySpec)
	if !ok {
		return nil, nil, &ServiceError{Code: errUnsupported, Message: key.Arn + " key spec " + string(key.KeySpec) + " does not support imported key material."}
	}

	if len(material) < minBytes || len(material) > maxHMACKeyMaterialBytes {
		return nil, nil, incorrect(fmt.Sprintf("it must be between %d and %d bits long.", minBytes*8, maxHMACKeyMaterialBytes*8))
	}

	return material, nil, nil
}

// hmacKeyBytes returns the minimum HMAC key size in bytes for an HMAC key spec.
func hmacKeyBytes(spec KeySpec) (int, bool) {
	minBytes, ok := map[KeySpec]int{
		KeySpecHMAC224: 28,
		KeySpecHMAC256: 32,
		KeySpecHMAC384: 48,
		KeySpecHMAC512: 64,
	}[spec]

	return minBytes, ok
}

// canonicalPrivateKey parses a PKCS#8 private key, checks it matches spec and
// returns it re-encoded as DER. A non-empty reason explains why it was rejected.
func canonicalPrivateKey(spec KeySpec, material []byte) (der []byte, reason string) {
	parsed, err := x509.ParsePKCS8PrivateKey(material)
	if err != nil {
		return nil, "it is not a valid PKCS#8 private key."
	}

	switch priv := parsed.(type) {
	case *rsa.PrivateKey:
		if bits, ok := rsaBitsForSpec(spec); !ok || priv.N.BitLen() != bits {
			return nil, "the private key does not match the key spec."
		}
	case *ecdsa.PrivateKey:
		if curve, ok := curveForSpec(spec); !ok || priv.Curve != curve {
			return nil, "the private key does not match the key spec."
		}
	default:
		return nil, "the private key type is not supported."
	}

	der, err = x509.MarshalPKCS8PrivateKey(parsed)
	if err != nil {
		return nil, "it is not a valid PKCS#8 private key."
	}

	return der, ""
}

// rsaBitsForSpec returns the modulus size of an RSA key spec.
func rsaBitsForSpec(spec KeySpec) (int, bool) {
	bits, ok := map[KeySpec]int{
		KeySpecRSA2048: 2048,
		KeySpecRSA3072: 3072,
		KeySpecRSA4096: 4096,
	}[spec]

	return bits, ok
}

// curveForSpec returns the curve of an ECC key spec.
func curveForSpec(spec KeySpec) (elliptic.Curve, bool) {
	curve, ok := map[KeySpec]elliptic.Curve{
		KeySpecECCNistP256: elliptic.P256(),
		KeySpecECCNistP384: elliptic.P384(),
		KeySpecECCNistP521: elliptic.P521(),
	}[spec]

	return curve, ok
}

// keyMaterialID derives the identifier AWS assigns to key material from the
// key ID and the material itself.
func keyMaterialID(keyID string, symmetric, asymmetric []byte) string {
	h := sha256.New()
	h.Write([]byte(keyID))
	h.Write(symmetric)
	h.Write(asymmetric)

	return hex.EncodeToString(h.Sum(nil))
}

// DeleteImportedKeyMaterial removes the key material of an EXTERNAL key, which
// returns to PendingImport. A key pending deletion keeps that state.
//
// A symmetric encryption key may hold several materials: keyMaterialID selects
// one, and the current material is deleted when it is empty. The other key
// types hold a single material.
func (s *MemoryStorage) DeleteImportedKeyMaterial(_ context.Context, keyID, keyMaterialID string) (*ImportedKeyMaterial, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	key, err := s.getKeyByIDLocked(keyID)
	if err != nil {
		return nil, err
	}

	if key.Origin != originExternal {
		return nil, &ServiceError{Code: errUnsupported, Message: key.Arn + " origin is " + key.Origin + " which is not valid for this operation."}
	}

	deletedID := key.ImportedKeyMaterialID

	if key.usesMaterials() {
		deletedID, err = s.deleteSymmetricMaterialLocked(key, keyMaterialID)
		if err != nil {
			return nil, err
		}
	} else {
		if keyMaterialID != "" && keyMaterialID != key.ImportedKeyMaterialID {
			return nil, &ServiceError{Code: errNotFound, Message: "Key material " + keyMaterialID + " is not found."}
		}

		s.discardMaterialLocked(key)
	}

	s.saveLocked()

	return &ImportedKeyMaterial{KeyArn: key.Arn, KeyMaterialID: deletedID}, nil
}

// discardMaterialLocked removes the key material and its expiry from an
// asymmetric or HMAC key and moves it to PendingImport unless it is pending
// deletion.
func (s *MemoryStorage) discardMaterialLocked(key *Key) {
	s.stopExpiryLocked(key.KeyID, key.ImportedKeyMaterialID)

	key.KeyMaterial = nil
	key.AsymmetricKey = nil
	key.ExpirationModel = ""
	key.ValidTo = nil

	if key.KeyState != KeyStatePendingDeletion {
		key.KeyState = KeyStatePendingImport
		key.Enabled = false
	}
}

// expiryKey identifies the expiry timer of one key material.
type expiryKey struct {
	keyID      string
	materialID string
}

// armExpiryLocked schedules the end of a key material at validTo, replacing the
// earlier schedule of that material. A nil validTo means it does not expire.
func (s *MemoryStorage) armExpiryLocked(keyID, materialID string, validTo *time.Time) {
	s.stopExpiryLocked(keyID, materialID)

	if validTo == nil {
		return
	}

	at := *validTo

	s.expiry[expiryKey{keyID, materialID}] = time.AfterFunc(max(time.Until(at), 0), func() {
		defer panics.Recover("kms: expiring key material panicked", "keyId", keyID, "keyMaterialId", materialID)

		s.expireMaterial(keyID, materialID, at)
	})
}

// expireMaterial discards a key material if it still expires at validTo, i.e. it
// was not reimported with another expiry in the meantime. Material pending
// rotation is removed because it is not permanently associated with the key.
func (s *MemoryStorage) expireMaterial(keyID, materialID string, validTo time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()

	key, ok := s.Keys[keyID]
	if !ok {
		return
	}

	if key.usesMaterials() {
		record := key.materialByID(materialID)
		if record == nil || record.ValidTo == nil || !record.ValidTo.Equal(validTo) {
			return
		}

		if _, err := s.deleteSymmetricMaterialLocked(key, materialID); err != nil {
			return
		}
	} else {
		if key.ImportedKeyMaterialID != materialID || key.ValidTo == nil || !key.ValidTo.Equal(validTo) {
			return
		}

		s.discardMaterialLocked(key)
	}

	s.saveLocked()
}

// stopExpiryLocked cancels the pending expiry of a key material.
func (s *MemoryStorage) stopExpiryLocked(keyID, materialID string) {
	id := expiryKey{keyID, materialID}

	if timer, ok := s.expiry[id]; ok {
		timer.Stop()
		delete(s.expiry, id)
	}
}

// stopTimers cancels every pending expiry and deletion.
func (s *MemoryStorage) stopTimers() {
	s.mu.Lock()
	defer s.mu.Unlock()

	for id := range s.expiry {
		s.stopExpiryLocked(id.keyID, id.materialID)
	}

	for keyID := range s.deletions {
		s.stopDeletionLocked(keyID)
	}

	for keyID := range s.rotations {
		s.stopRotationLocked(keyID)
	}
}

// armLoadedExpiries schedules the expiry of material restored from disk, so
// material that expired while kumo was stopped is discarded right away.
func (s *MemoryStorage) armLoadedExpiries() {
	s.mu.Lock()
	defer s.mu.Unlock()

	for _, key := range s.Keys {
		if key.usesMaterials() {
			for _, record := range key.Materials {
				s.armExpiryLocked(key.KeyID, record.ID, record.ValidTo)
			}

			continue
		}

		if key.ValidTo != nil {
			s.armExpiryLocked(key.KeyID, key.ImportedKeyMaterialID, key.ValidTo)
		}
	}
}
