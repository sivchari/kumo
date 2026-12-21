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

	key, err := s.getKeyLocked(keyID)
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

	key, err := s.getKeyLocked(keyID)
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
// A key keeps the identity of the first material imported into it, so after
// DeleteImportedKeyMaterial or expiry only that same material is accepted.
// Importing a second, different material into a symmetric key is the
// on-demand rotation flow, which is not supported.
func (s *MemoryStorage) ImportKeyMaterial(_ context.Context, req *ImportKeyMaterialRequest) (*ImportedKeyMaterial, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	key, err := s.getKeyLocked(req.KeyID)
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
	if err := checkImportType(key, req, materialID); err != nil {
		return nil, err
	}

	key.KeyMaterial = symmetric
	key.AsymmetricKey = asymmetric
	key.ImportedKeyMaterialID = materialID
	key.ExpirationModel = req.ExpirationModel
	key.ValidTo = nil

	if !validTo.IsZero() {
		key.ValidTo = &validTo
	}

	if req.KeyMaterialDescription != nil {
		key.KeyMaterialDescription = *req.KeyMaterialDescription
	}

	if key.KeyState == KeyStatePendingImport {
		key.KeyState = KeyStateEnabled
		key.Enabled = true
	}

	s.armExpiryLocked(key)
	s.saveLocked()

	return &ImportedKeyMaterial{KeyArn: key.Arn, KeyMaterialID: materialID}, nil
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

// checkImportType applies the ImportType and KeyMaterialId rules of
// ImportKeyMaterial given the identifier of the material being imported.
func checkImportType(key *Key, req *ImportKeyMaterialRequest, materialID string) error {
	hasHistory := key.ImportedKeyMaterialID != ""

	importType := req.ImportType
	if importType == "" {
		importType = importTypeExistingMaterial
		if !hasHistory {
			importType = importTypeNewKeyMaterial
		}
	}

	if importType == importTypeNewKeyMaterial && req.KeyMaterialID != "" {
		return &ServiceError{Code: errValidation, Message: "KeyMaterialId cannot be specified with ImportType " + importTypeNewKeyMaterial + "."}
	}

	switch {
	case importType == importTypeNewKeyMaterial && !hasHistory:
		return nil
	case importType == importTypeNewKeyMaterial && materialID == key.ImportedKeyMaterialID:
		return &ServiceError{Code: errIncorrectKeyMaterial, Message: "Expected new key material, but the key material is already associated with the KMS key."}
	case importType == importTypeNewKeyMaterial:
		return &ServiceError{Code: errUnsupported, Message: "Importing additional key material for on-demand rotation is not supported."}
	case !hasHistory:
		return &ServiceError{Code: errIncorrectKeyMaterial, Message: "No key material has been imported into the KMS key, so there is none to reimport."}
	case materialID != key.ImportedKeyMaterialID:
		return &ServiceError{Code: errIncorrectKeyMaterial, Message: "The key material is not the same key material that was previously imported into the KMS key."}
	case req.KeyMaterialID != "" && req.KeyMaterialID != materialID:
		return &ServiceError{Code: errIncorrectKeyMaterial, Message: "The KeyMaterialId does not match the key material being imported."}
	}

	return nil
}

// DeleteImportedKeyMaterial removes the key material of an EXTERNAL key, which
// returns to PendingImport. A key pending deletion keeps that state.
func (s *MemoryStorage) DeleteImportedKeyMaterial(_ context.Context, keyID, keyMaterialID string) (*ImportedKeyMaterial, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	key, err := s.getKeyLocked(keyID)
	if err != nil {
		return nil, err
	}

	if key.Origin != originExternal {
		return nil, &ServiceError{Code: errUnsupported, Message: key.Arn + " origin is " + key.Origin + " which is not valid for this operation."}
	}

	if keyMaterialID != "" && keyMaterialID != key.ImportedKeyMaterialID {
		return nil, &ServiceError{Code: errNotFound, Message: "Key material " + keyMaterialID + " is not found."}
	}

	s.discardMaterialLocked(key)
	s.saveLocked()

	return &ImportedKeyMaterial{KeyArn: key.Arn, KeyMaterialID: key.ImportedKeyMaterialID}, nil
}

// discardMaterialLocked removes the key material and its expiry from key and
// moves the key to PendingImport unless it is pending deletion.
func (s *MemoryStorage) discardMaterialLocked(key *Key) {
	s.stopExpiryLocked(key.KeyID)

	key.KeyMaterial = nil
	key.AsymmetricKey = nil
	key.ExpirationModel = ""
	key.ValidTo = nil

	if key.KeyState != KeyStatePendingDeletion {
		key.KeyState = KeyStatePendingImport
		key.Enabled = false
	}
}

// armExpiryLocked schedules the end of key's imported material at its ValidTo.
func (s *MemoryStorage) armExpiryLocked(key *Key) {
	s.stopExpiryLocked(key.KeyID)

	if key.ValidTo == nil {
		return
	}

	keyID, validTo := key.KeyID, *key.ValidTo

	s.expiry[keyID] = time.AfterFunc(max(time.Until(validTo), 0), func() {
		s.expireMaterial(keyID, validTo)
	})
}

// expireMaterial discards the material of keyID if it still expires at
// validTo, i.e. it was not reimported with another expiry in the meantime.
func (s *MemoryStorage) expireMaterial(keyID string, validTo time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()

	key, ok := s.Keys[keyID]
	if !ok || key.ValidTo == nil || !key.ValidTo.Equal(validTo) {
		return
	}

	s.discardMaterialLocked(key)
	s.saveLocked()
}

// stopExpiryLocked cancels the pending expiry of keyID.
func (s *MemoryStorage) stopExpiryLocked(keyID string) {
	if timer, ok := s.expiry[keyID]; ok {
		timer.Stop()
		delete(s.expiry, keyID)
	}
}

// stopExpiries cancels every pending expiry.
func (s *MemoryStorage) stopExpiries() {
	s.mu.Lock()
	defer s.mu.Unlock()

	for keyID := range s.expiry {
		s.stopExpiryLocked(keyID)
	}
}

// armLoadedExpiries schedules the expiry of material restored from disk, so
// material that expired while kumo was stopped is discarded right away.
func (s *MemoryStorage) armLoadedExpiries() {
	s.mu.Lock()
	defer s.mu.Unlock()

	for _, key := range s.Keys {
		if key.ValidTo != nil {
			s.armExpiryLocked(key)
		}
	}
}
