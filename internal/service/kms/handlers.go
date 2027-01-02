// Package kms provides AWS KMS service emulation.
package kms

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/sivchari/kumo/internal/service"
)

// Default values.
const defaultKeyPolicyName = "default"

// Request limits from the AWS KMS API reference.
const (
	minRandomBytes       int32 = 1
	maxRandomBytes       int32 = 1024
	maxDescriptionLength       = 8192
)

// handlerFunc is a type alias for handler functions.
type handlerFunc func(http.ResponseWriter, *http.Request)

// actionHandlers returns the handler of each action.
func (s *Service) actionHandlers() map[string]handlerFunc {
	return map[string]handlerFunc{
		"CreateKey":           s.CreateKey,
		"DescribeKey":         s.DescribeKey,
		"ListKeys":            s.ListKeys,
		"EnableKey":           s.EnableKey,
		"DisableKey":          s.DisableKey,
		"ScheduleKeyDeletion": s.ScheduleKeyDeletion,
		"CancelKeyDeletion":   s.CancelKeyDeletion,
		"Encrypt":             s.Encrypt,
		"Decrypt":             s.Decrypt,
		"GenerateDataKey":     s.GenerateDataKey,
		"Sign":                s.Sign,
		"Verify":              s.Verify,
		"GetPublicKey":        s.GetPublicKey,
		"CreateAlias":         s.CreateAlias,
		"DeleteAlias":         s.DeleteAlias,
		"ListAliases":         s.ListAliases,
		// Key policy + tag operations.
		"GetKeyPolicy":         s.GetKeyPolicy,
		"PutKeyPolicy":         s.PutKeyPolicy,
		"ListKeyPolicies":      s.ListKeyPolicies,
		"ListResourceTags":     s.ListResourceTags,
		"TagResource":          s.TagResource,
		"UntagResource":        s.UntagResource,
		"GetKeyRotationStatus": s.GetKeyRotationStatus,
		// Rotation, data key and metadata operations.
		"EnableKeyRotation":               s.EnableKeyRotation,
		"DisableKeyRotation":              s.DisableKeyRotation,
		"RotateKeyOnDemand":               s.RotateKeyOnDemand,
		"ListKeyRotations":                s.ListKeyRotations,
		"GenerateDataKeyWithoutPlaintext": s.GenerateDataKeyWithoutPlaintext,
		"GenerateRandom":                  s.GenerateRandom,
		"UpdateKeyDescription":            s.UpdateKeyDescription,
		"UpdateAlias":                     s.UpdateAlias,
		"ReEncrypt":                       s.ReEncrypt,
		// HMAC operations.
		"GenerateMac":        s.GenerateMac,
		"VerifyMac":          s.VerifyMac,
		"DeriveSharedSecret": s.DeriveSharedSecret,
		// Data key pair operations.
		"GenerateDataKeyPair":                 s.GenerateDataKeyPair,
		"GenerateDataKeyPairWithoutPlaintext": s.GenerateDataKeyPairWithoutPlaintext,
		// Grant operations.
		"CreateGrant":         s.CreateGrant,
		"ListGrants":          s.ListGrants,
		"ListRetirableGrants": s.ListRetirableGrants,
		"RetireGrant":         s.RetireGrant,
		"RevokeGrant":         s.RevokeGrant,
		// Imported key material operations.
		"GetParametersForImport":    s.GetParametersForImport,
		"ImportKeyMaterial":         s.ImportKeyMaterial,
		"DeleteImportedKeyMaterial": s.DeleteImportedKeyMaterial,
	}
}

// DispatchAction dispatches the request to the appropriate handler.
func (s *Service) DispatchAction(w http.ResponseWriter, r *http.Request) {
	target := r.Header.Get("X-Amz-Target")
	action := strings.TrimPrefix(target, "TrentService.")

	if handler, ok := s.handlers[action]; ok {
		handler(w, r)

		return
	}

	writeKMSError(w, "InvalidAction", "The action "+action+" is not valid for this endpoint.", http.StatusBadRequest)
}

// CreateKey handles the CreateKey API.
func (s *Service) CreateKey(w http.ResponseWriter, r *http.Request) {
	var req CreateKeyRequest
	if !decodeKMSRequest(w, r, &req) || !normalizeCreateKey(w, &req) {
		return
	}

	key, err := s.storage.CreateKey(r.Context(), &req)
	if err != nil {
		handleKMSError(w, err)

		return
	}

	resp := &CreateKeyResponse{
		KeyMetadata: keyToMetadata(key),
	}

	writeKMSResponse(w, resp)
}

// DescribeKey handles the DescribeKey API.
func (s *Service) DescribeKey(w http.ResponseWriter, r *http.Request) {
	var req DescribeKeyRequest
	if !decodeKMSRequest(w, r, &req) || !s.validateGrantTokens(w, r, req.GrantTokens) {
		return
	}

	key, err := s.storage.GetKey(r.Context(), req.KeyID)
	if err != nil {
		handleKMSError(w, err)

		return
	}

	resp := &DescribeKeyResponse{
		KeyMetadata: keyToMetadata(key),
	}

	writeKMSResponse(w, resp)
}

// ListKeys handles the ListKeys API.
func (s *Service) ListKeys(w http.ResponseWriter, r *http.Request) {
	var req ListKeysRequest
	if !decodeKMSRequest(w, r, &req) || !validatePaging(w, req.Limit, req.Marker, maxKeysLimit) {
		return
	}

	keys, nextMarker, err := s.storage.ListKeys(r.Context(), deref(req.Limit), deref(req.Marker))
	if err != nil {
		handleKMSError(w, err)

		return
	}

	keyEntries := make([]KeyListEntry, 0, len(keys))
	for _, key := range keys {
		keyEntries = append(keyEntries, KeyListEntry{
			KeyID:  key.KeyID,
			KeyArn: key.Arn,
		})
	}

	resp := &ListKeysResponse{
		Keys:       keyEntries,
		NextMarker: nextMarker,
		Truncated:  nextMarker != "",
	}

	writeKMSResponse(w, resp)
}

// EnableKey handles the EnableKey API.
func (s *Service) EnableKey(w http.ResponseWriter, r *http.Request) {
	var req EnableKeyRequest
	if !decodeKMSRequest(w, r, &req) {
		return
	}

	if err := s.storage.EnableKey(r.Context(), req.KeyID); err != nil {
		handleKMSError(w, err)

		return
	}

	writeKMSResponse(w, &EnableKeyResponse{})
}

// DisableKey handles the DisableKey API.
func (s *Service) DisableKey(w http.ResponseWriter, r *http.Request) {
	var req DisableKeyRequest
	if !decodeKMSRequest(w, r, &req) {
		return
	}

	if err := s.storage.DisableKey(r.Context(), req.KeyID); err != nil {
		handleKMSError(w, err)

		return
	}

	writeKMSResponse(w, &DisableKeyResponse{})
}

// ScheduleKeyDeletion handles the ScheduleKeyDeletion API.
func (s *Service) ScheduleKeyDeletion(w http.ResponseWriter, r *http.Request) {
	var req ScheduleKeyDeletionRequest
	if !decodeKMSRequest(w, r, &req) {
		return
	}

	window := maxPendingWindowDays
	if req.PendingWindowInDays != nil {
		window = *req.PendingWindowInDays
	}

	if window < minPendingWindowDays || window > maxPendingWindowDays {
		writeKMSError(w, errValidation, fmt.Sprintf("PendingWindowInDays must be between %d and %d.", minPendingWindowDays, maxPendingWindowDays), http.StatusBadRequest)

		return
	}

	key, err := s.storage.ScheduleKeyDeletion(r.Context(), req.KeyID, window)
	if err != nil {
		handleKMSError(w, err)

		return
	}

	resp := &ScheduleKeyDeletionResponse{
		KeyID:               key.Arn,
		DeletionDate:        float64(key.DeletionDate.Unix()),
		KeyState:            string(key.KeyState),
		PendingWindowInDays: key.PendingDeletionWindow,
	}

	writeKMSResponse(w, resp)
}

// CancelKeyDeletion handles the CancelKeyDeletion API.
func (s *Service) CancelKeyDeletion(w http.ResponseWriter, r *http.Request) {
	var req CancelKeyDeletionRequest
	if !decodeKMSRequest(w, r, &req) || !requireKMSKeyID(w, nil, req.KeyID) {
		return
	}

	key, err := s.storage.CancelKeyDeletion(r.Context(), req.KeyID)
	if err != nil {
		handleKMSError(w, err)

		return
	}

	writeKMSResponse(w, &CancelKeyDeletionResponse{KeyID: key.Arn})
}

// Encrypt handles the Encrypt API.
func (s *Service) Encrypt(w http.ResponseWriter, r *http.Request) {
	var req EncryptRequest
	if !decodeKMSRequest(w, r, &req) {
		return
	}

	if !validateData(w, "plaintext", req.Plaintext, maxPlaintextBytes) ||
		!validateEncryptionAlgorithm(w, "encryptionAlgorithm", req.EncryptionAlgorithm) ||
		!s.validateGrantTokens(w, r, req.GrantTokens) {
		return
	}

	ciphertext, key, err := s.encrypt(r.Context(), req.KeyID, req.EncryptionAlgorithm, req.Plaintext, req.EncryptionContext)
	if err != nil {
		handleKMSError(w, err)

		return
	}

	if req.DryRun {
		handleKMSError(w, dryRunError())

		return
	}

	resp := &EncryptResponse{
		CiphertextBlob:      ciphertext,
		KeyID:               key.Arn,
		EncryptionAlgorithm: algorithmName(req.EncryptionAlgorithm),
	}

	writeKMSResponse(w, resp)
}

// algorithmName returns the encryption algorithm a request that names
// algorithm, or none, ran with.
func algorithmName(algorithm string) string {
	return cmp.Or(algorithm, string(EncryptionAlgorithmSymmetricDefault))
}

// encrypt seals plaintext under the key that keyID names, by its material or by
// its public key as the algorithm says.
func (s *Service) encrypt(ctx context.Context, keyID, algorithm string, plaintext []byte, encryptionContext map[string]string) ([]byte, *Key, error) {
	key, err := s.storage.GetKey(ctx, keyID)
	if err != nil {
		return nil, nil, fmt.Errorf("encrypt failed: %w", err)
	}

	if err := rejectContextForAlgorithm(algorithm, encryptionContext); err != nil {
		return nil, nil, err
	}

	if err := checkEncryptionAlgorithm(key, algorithm); err != nil {
		return nil, nil, err
	}

	var ciphertext []byte

	if isOAEPAlgorithm(algorithm) {
		ciphertext, key, err = s.storage.EncryptWithKeyPair(ctx, keyID, plaintext, algorithm)
	} else {
		ciphertext, err = s.storage.Encrypt(ctx, keyID, plaintext, encryptionContext)
	}

	if err != nil {
		return nil, nil, fmt.Errorf("encrypt failed: %w", err)
	}

	return ciphertext, key, nil
}

// Decrypt handles the Decrypt API.
func (s *Service) Decrypt(w http.ResponseWriter, r *http.Request) {
	var req DecryptRequest
	if !decodeKMSRequest(w, r, &req) {
		return
	}

	if !validateEncryptionAlgorithm(w, "encryptionAlgorithm", req.EncryptionAlgorithm) ||
		!validateDryRunModifiers(w, req.DryRunModifiers) ||
		!s.validateGrantTokens(w, r, req.GrantTokens) {
		return
	}

	// The only modifier ignores the ciphertext, so its presence is enough.
	if req.DryRun && len(req.DryRunModifiers) > 0 {
		s.dryRunWithoutCiphertext(w, r, opDecrypt, dryRunKey{"KeyId", req.KeyID, req.EncryptionAlgorithm})

		return
	}

	if !validateData(w, "ciphertextBlob", req.CiphertextBlob, maxCiphertextBytes) || !requireNoRecipient(w, req.Recipient) {
		return
	}

	plaintext, key, err := s.decrypt(r.Context(), req.KeyID, req.EncryptionAlgorithm, req.CiphertextBlob, req.EncryptionContext)
	if err != nil {
		handleKMSError(w, err)

		return
	}

	if req.DryRun {
		handleKMSError(w, dryRunError())

		return
	}

	resp := &DecryptResponse{
		KeyID:               key.Arn,
		Plaintext:           plaintext,
		EncryptionAlgorithm: algorithmName(req.EncryptionAlgorithm),
	}

	writeKMSResponse(w, resp)
}

// decrypt opens a ciphertext. keyID names the key that must have made it; the
// ciphertext of a symmetric key also says so itself, that of a key pair does
// not.
func (s *Service) decrypt(ctx context.Context, keyID, algorithm string, ciphertext []byte, encryptionContext map[string]string) ([]byte, *Key, error) {
	if err := rejectContextForAlgorithm(algorithm, encryptionContext); err != nil {
		return nil, nil, err
	}

	if isOAEPAlgorithm(algorithm) && keyID != "" {
		plaintext, key, err := s.storage.DecryptWithKeyPair(ctx, keyID, ciphertext, algorithm)
		if err != nil {
			return nil, nil, fmt.Errorf("decrypt failed: %w", err)
		}

		return plaintext, key, nil
	}

	// A key pair named by the request never matches a symmetric ciphertext.
	// Storage reports a KeyId that names no key.
	if named, err := s.storage.GetKey(ctx, keyID); err == nil && named.KeySpec != KeySpecSymmetricDefault {
		if err := checkEncryptionAlgorithm(named, algorithm); err != nil {
			return nil, nil, err
		}
	}

	plaintext, sealedBy, err := s.storage.Decrypt(ctx, ciphertext, encryptionContext, keyID)
	if err != nil {
		return nil, nil, fmt.Errorf("decrypt failed: %w", err)
	}

	key, err := s.storage.GetKey(ctx, sealedBy)
	if err != nil {
		return nil, nil, fmt.Errorf("decrypt failed: %w", err)
	}

	if err := checkEncryptionAlgorithm(key, algorithm); err != nil {
		return nil, nil, err
	}

	return plaintext, key, nil
}

// GenerateDataKey handles the GenerateDataKey API.
func (s *Service) GenerateDataKey(w http.ResponseWriter, r *http.Request) {
	var req GenerateDataKeyRequest
	if !decodeKMSRequest(w, r, &req) || !requireKMSKeyID(w, nil, req.KeyID) || !validateDataKeySize(w, req.KeySpec, req.NumberOfBytes) ||
		!s.validateGrantTokens(w, r, req.GrantTokens) || !requireNoRecipient(w, req.Recipient) {
		return
	}

	key, err := s.storage.GetKey(r.Context(), req.KeyID)
	if err != nil {
		handleKMSError(w, err)

		return
	}

	plaintext, ciphertext, err := s.storage.GenerateDataKey(r.Context(), req.KeyID, req.KeySpec, deref(req.NumberOfBytes), req.EncryptionContext)
	if err != nil {
		handleKMSError(w, err)

		return
	}

	if req.DryRun {
		handleKMSError(w, dryRunError())

		return
	}

	resp := &GenerateDataKeyResponse{
		CiphertextBlob: ciphertext,
		Plaintext:      plaintext,
		KeyID:          key.Arn,
	}

	writeKMSResponse(w, resp)
}

// Sign handles the Sign API.
func (s *Service) Sign(w http.ResponseWriter, r *http.Request) {
	var req SignRequest
	if !decodeKMSRequest(w, r, &req) {
		return
	}

	request, ok := newSignRequest(w, req.SigningAlgorithm, req.MessageType, req.Message)
	if !ok || !s.validateGrantTokens(w, r, req.GrantTokens) {
		return
	}

	signature, key, err := s.storage.Sign(r.Context(), req.KeyID, request.message, request.algorithm, request.messageType)
	if err != nil {
		handleKMSError(w, err)

		return
	}

	if req.DryRun {
		handleKMSError(w, dryRunError())

		return
	}

	writeKMSResponse(w, &SignResponse{
		KeyID:            key.Arn,
		Signature:        signature,
		SigningAlgorithm: req.SigningAlgorithm,
	})
}

// Verify handles the Verify API.
func (s *Service) Verify(w http.ResponseWriter, r *http.Request) {
	var req VerifyRequest
	if !decodeKMSRequest(w, r, &req) {
		return
	}

	request, ok := newSignRequest(w, req.SigningAlgorithm, req.MessageType, req.Message)
	if !ok || !validateData(w, "signature", req.Signature, maxSignatureBytes) || !s.validateGrantTokens(w, r, req.GrantTokens) {
		return
	}

	valid, key, err := s.storage.Verify(r.Context(), req.KeyID, request.message, req.Signature, request.algorithm, request.messageType)
	if err != nil {
		handleKMSError(w, err)

		return
	}

	// AWS returns KMSInvalidSignatureException when the signature does not match.
	if !valid {
		writeKMSError(w, errInvalidSignature, "The signature was not generated for the specified message, signing algorithm, and key.", http.StatusBadRequest)

		return
	}

	if req.DryRun {
		handleKMSError(w, dryRunError())

		return
	}

	writeKMSResponse(w, &VerifyResponse{
		KeyID:            key.Arn,
		SignatureValid:   valid,
		SigningAlgorithm: req.SigningAlgorithm,
	})
}

// GetPublicKey handles the GetPublicKey API.
func (s *Service) GetPublicKey(w http.ResponseWriter, r *http.Request) {
	var req GetPublicKeyRequest
	if !decodeKMSRequest(w, r, &req) || !s.validateGrantTokens(w, r, req.GrantTokens) {
		return
	}

	der, key, err := s.storage.GetPublicKey(r.Context(), req.KeyID)
	if err != nil {
		handleKMSError(w, err)

		return
	}

	resp := &GetPublicKeyResponse{
		KeyID:                 key.Arn,
		PublicKey:             der,
		CustomerMasterKeySpec: string(key.KeySpec),
		KeySpec:               string(key.KeySpec),
		KeyUsage:              string(key.KeyUsage),
	}

	// kumo creates no key pair for the usages that list no algorithm.
	switch key.KeyUsage {
	case KeyUsageSignVerify:
		resp.SigningAlgorithms = signingAlgorithmsForSpec(key.KeySpec)
	case keyUsageKeyAgreement:
		resp.KeyAgreementAlgorithms = []string{keyAgreementECDH}
	case KeyUsageEncryptDecrypt:
		resp.EncryptionAlgorithms = encryptionAlgorithmsForSpec(key.KeySpec)
	case KeyUsageGenerateVerify, keyUsageEncapsulateDecapsulate:
	}

	writeKMSResponse(w, resp)
}

// CreateAlias handles the CreateAlias API.
func (s *Service) CreateAlias(w http.ResponseWriter, r *http.Request) {
	var req CreateAliasRequest
	if !decodeKMSRequest(w, r, &req) {
		return
	}

	if err := s.storage.CreateAlias(r.Context(), req.AliasName, req.TargetKeyID); err != nil {
		handleKMSError(w, err)

		return
	}

	writeKMSResponse(w, &CreateAliasResponse{})
}

// DeleteAlias handles the DeleteAlias API.
func (s *Service) DeleteAlias(w http.ResponseWriter, r *http.Request) {
	var req DeleteAliasRequest
	if !decodeKMSRequest(w, r, &req) {
		return
	}

	if err := s.storage.DeleteAlias(r.Context(), req.AliasName); err != nil {
		handleKMSError(w, err)

		return
	}

	writeKMSResponse(w, &DeleteAliasResponse{})
}

// ListAliases handles the ListAliases API.
func (s *Service) ListAliases(w http.ResponseWriter, r *http.Request) {
	var req ListAliasesRequest
	if !decodeKMSRequest(w, r, &req) || !validatePaging(w, req.Limit, req.Marker, maxAliasesLimit) {
		return
	}

	aliases, nextMarker, err := s.storage.ListAliases(r.Context(), req.KeyID, deref(req.Limit), deref(req.Marker))
	if err != nil {
		handleKMSError(w, err)

		return
	}

	aliasEntries := make([]AliasListEntry, 0, len(aliases))
	for _, alias := range aliases {
		aliasEntries = append(aliasEntries, AliasListEntry{
			AliasName:       alias.AliasName,
			AliasArn:        alias.AliasArn,
			TargetKeyID:     alias.TargetKeyID,
			CreationDate:    float64(alias.CreationDate.Unix()),
			LastUpdatedDate: float64(alias.LastUpdatedDate.Unix()),
		})
	}

	resp := &ListAliasesResponse{
		Aliases:    aliasEntries,
		NextMarker: nextMarker,
		Truncated:  nextMarker != "",
	}

	writeKMSResponse(w, resp)
}

// keyToMetadata converts a Key to KeyMetadata.
func keyToMetadata(key *Key) *KeyMetadata {
	metadata := &KeyMetadata{
		AWSAccountID: service.AccountID(),
		KeyID:        key.KeyID,
		Arn:          key.Arn,
		CreationDate: float64(key.CreationDate.Unix()),
		Enabled:      key.Enabled,
		Description:  key.Description,
		KeyUsage:     string(key.KeyUsage),
		KeyState:     string(key.KeyState),
		Origin:       key.Origin,
		KeyManager:   string(key.KeyManager),
		KeySpec:      string(key.KeySpec),
		MultiRegion:  key.MultiRegion,

		CustomerMasterKeySpec: string(key.KeySpec),
	}

	switch {
	case key.KeyUsage == keyUsageKeyAgreement:
		metadata.KeyAgreementAlgorithms = []string{keyAgreementECDH}
	case isAsymmetricSpec(key.KeySpec) && key.KeyUsage == KeyUsageSignVerify:
		metadata.SigningAlgorithms = signingAlgorithmsForSpec(key.KeySpec)
	case isAsymmetricSpec(key.KeySpec):
		metadata.EncryptionAlgorithms = encryptionAlgorithmsForSpec(key.KeySpec)
	case key.KeyUsage == KeyUsageEncryptDecrypt:
		metadata.EncryptionAlgorithms = []string{string(EncryptionAlgorithmSymmetricDefault)}
	case key.KeyUsage == KeyUsageGenerateVerify:
		metadata.MacAlgorithms = []string{macFunctions[key.KeySpec].algorithm}
	}

	if key.DeletionDate != nil {
		deletionDate := float64(key.DeletionDate.Unix())
		metadata.DeletionDate = &deletionDate
		metadata.PendingDeletionWindow = &key.PendingDeletionWindow
	}

	if key.MultiRegion {
		metadata.MultiRegionConfig = multiRegionToOutput(key.MultiRegionConfig)
	}

	if key.ValidTo != nil {
		validTo := epochSeconds(*key.ValidTo)
		metadata.ValidTo = &validTo
	}

	metadata.ExpirationModel = key.ExpirationModel

	if key.usesMaterials() {
		metadata.CurrentKeyMaterialID = key.currentMaterialID()
	}

	return metadata
}

// multiRegionToOutput converts a MultiRegionConfig to its response form.
// ReplicaKeys is always a non-nil slice so it serializes as [] like AWS.
func multiRegionToOutput(cfg *MultiRegionConfig) *MultiRegionOutput {
	if cfg == nil {
		return nil
	}

	out := &MultiRegionOutput{
		MultiRegionKeyType: cfg.MultiRegionKeyType,
		ReplicaKeys:        make([]MultiRegionKeyInfo, 0, len(cfg.ReplicaKeys)),
	}

	if cfg.PrimaryKey != nil {
		out.PrimaryKey = &MultiRegionKeyInfo{Arn: cfg.PrimaryKey.Arn, Region: cfg.PrimaryKey.Region}
	}

	for _, r := range cfg.ReplicaKeys {
		out.ReplicaKeys = append(out.ReplicaKeys, MultiRegionKeyInfo(r))
	}

	return out
}

// writeKMSResponse writes a JSON response.
func writeKMSResponse(w http.ResponseWriter, resp any) {
	w.Header().Set("Content-Type", "application/x-amz-json-1.1")
	w.Header().Set("x-amzn-RequestId", uuid.New().String())
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(resp)
}

// writeKMSError writes an error response.
func writeKMSError(w http.ResponseWriter, code, message string, status int) {
	service.WriteJSONError(w, service.ContentTypeAmzJSON11, code, message, status)
}

// decodeKMSRequest decodes the JSON request body into req, writing the
// standard KMS decode-failure error and returning false on failure.
func decodeKMSRequest(w http.ResponseWriter, r *http.Request, req any) bool {
	if err := json.NewDecoder(r.Body).Decode(req); err != nil {
		writeKMSError(w, errValidation, "Invalid request body", http.StatusBadRequest)

		return false
	}

	return true
}

// requireKMSKeyID writes the standard KMS "KeyId is required" error and
// returns false if decodeErr is non-nil or keyID is empty.
func requireKMSKeyID(w http.ResponseWriter, decodeErr error, keyID string) bool {
	if decodeErr != nil || keyID == "" {
		writeKMSError(w, errValidation, "KeyId is required", http.StatusBadRequest)

		return false
	}

	return true
}

// handleKMSError handles KMS errors.
func handleKMSError(w http.ResponseWriter, err error) {
	var svcErr *ServiceError
	if errors.As(err, &svcErr) {
		status := getErrorStatus(svcErr.Code)
		writeKMSError(w, svcErr.Code, svcErr.Message, status)

		return
	}

	writeKMSError(w, errInternal, err.Error(), http.StatusInternalServerError)
}

// getErrorStatus returns the HTTP status the KMS API reference documents for an
// error code. SDKs retry a request answered with 500.
func getErrorStatus(code string) int {
	switch code {
	case errDependencyTimeout, errInternal:
		return http.StatusInternalServerError
	case errAccessDenied:
		return http.StatusForbidden
	default:
		return http.StatusBadRequest
	}
}

// GetKeyPolicy handles the GetKeyPolicy API.
func (s *Service) GetKeyPolicy(w http.ResponseWriter, r *http.Request) {
	var req GetKeyPolicyRequest
	err := json.NewDecoder(r.Body).Decode(&req)

	if !requireKMSKeyID(w, err, req.KeyID) {
		return
	}

	if req.PolicyName != "" && req.PolicyName != defaultKeyPolicyName {
		handleKMSError(w, &ServiceError{Code: errNotFound, Message: "No such policy exists: " + req.PolicyName + "."})

		return
	}

	policy, err := s.storage.GetKeyPolicy(r.Context(), req.KeyID)
	if err != nil {
		handleKMSError(w, err)

		return
	}

	writeKMSResponse(w, &GetKeyPolicyResponse{
		Policy:     policy,
		PolicyName: defaultKeyPolicyName,
	})
}

// PutKeyPolicy handles the PutKeyPolicy API.
func (s *Service) PutKeyPolicy(w http.ResponseWriter, r *http.Request) {
	var req PutKeyPolicyRequest
	err := json.NewDecoder(r.Body).Decode(&req)

	if !requireKMSKeyID(w, err, req.KeyID) {
		return
	}

	if req.PolicyName != "" && req.PolicyName != defaultKeyPolicyName {
		writeKMSError(w, errValidation, "The only valid value for PolicyName is "+defaultKeyPolicyName+".", http.StatusBadRequest)

		return
	}

	if err := s.storage.PutKeyPolicy(r.Context(), req.KeyID, req.Policy); err != nil {
		handleKMSError(w, err)

		return
	}

	writeKMSResponse(w, &PutKeyPolicyResponse{})
}

// ListKeyPolicies handles the ListKeyPolicies API.
// AWS always returns a single policy named "default".
func (s *Service) ListKeyPolicies(w http.ResponseWriter, r *http.Request) {
	var req ListKeyPoliciesRequest
	err := json.NewDecoder(r.Body).Decode(&req)

	if !requireKMSKeyID(w, err, req.KeyID) {
		return
	}

	// Reading the policy checks that KeyId names a key the way policy operations require.
	if _, err := s.storage.GetKeyPolicy(r.Context(), req.KeyID); err != nil {
		handleKMSError(w, err)

		return
	}

	writeKMSResponse(w, &ListKeyPoliciesResponse{
		PolicyNames: []string{defaultKeyPolicyName},
		Truncated:   false,
	})
}

// ListResourceTags handles the ListResourceTags API.
func (s *Service) ListResourceTags(w http.ResponseWriter, r *http.Request) {
	var req ListResourceTagsRequest
	err := json.NewDecoder(r.Body).Decode(&req)

	if !requireKMSKeyID(w, err, req.KeyID) || !validatePaging(w, req.Limit, req.Marker, maxTagsLimit) {
		return
	}

	tags, err := s.storage.ListResourceTags(r.Context(), req.KeyID)
	if err != nil {
		handleKMSError(w, err)

		return
	}

	key, err := s.storage.GetKey(r.Context(), req.KeyID)
	if err != nil {
		handleKMSError(w, err)

		return
	}

	limit := min(pageLimit(deref(req.Limit), tagsPageSize), tagsPageSize)

	page, nextMarker, err := pageByMarker(tags, func(t Tag) string { return t.TagKey }, listScope(tagMarkerPrefix, key.KeyID), limit, deref(req.Marker))
	if err != nil {
		handleKMSError(w, err)

		return
	}

	writeKMSResponse(w, &ListResourceTagsResponse{
		Tags:       page,
		NextMarker: nextMarker,
		Truncated:  nextMarker != "",
	})
}

// TagResource handles the TagResource API.
func (s *Service) TagResource(w http.ResponseWriter, r *http.Request) {
	var req TagResourceRequest
	err := json.NewDecoder(r.Body).Decode(&req)

	if !requireKMSKeyID(w, err, req.KeyID) {
		return
	}

	if err := s.storage.TagResource(r.Context(), req.KeyID, req.Tags); err != nil {
		handleKMSError(w, err)

		return
	}

	writeKMSResponse(w, &TagResourceResponse{})
}

// UntagResource handles the UntagResource API.
func (s *Service) UntagResource(w http.ResponseWriter, r *http.Request) {
	var req UntagResourceRequest
	err := json.NewDecoder(r.Body).Decode(&req)

	if !requireKMSKeyID(w, err, req.KeyID) {
		return
	}

	if err := s.storage.UntagResource(r.Context(), req.KeyID, req.TagKeys); err != nil {
		handleKMSError(w, err)

		return
	}

	writeKMSResponse(w, &UntagResourceResponse{})
}

// GetKeyRotationStatus handles the GetKeyRotationStatus API.
func (s *Service) GetKeyRotationStatus(w http.ResponseWriter, r *http.Request) {
	var req GetKeyRotationStatusRequest
	err := json.NewDecoder(r.Body).Decode(&req)

	if !requireKMSKeyID(w, err, req.KeyID) {
		return
	}

	status, err := s.storage.GetKeyRotationStatus(r.Context(), req.KeyID)
	if err != nil {
		handleKMSError(w, err)

		return
	}

	resp := &GetKeyRotationStatusResponse{
		KeyID:              status.KeyID,
		KeyRotationEnabled: status.Enabled,
	}

	if status.Enabled {
		resp.RotationPeriodInDays = &status.PeriodInDays

		if status.NextRotationDate != nil {
			next := float64(status.NextRotationDate.Unix())
			resp.NextRotationDate = &next
		}
	}

	writeKMSResponse(w, resp)
}

// EnableKeyRotation handles the EnableKeyRotation API.
func (s *Service) EnableKeyRotation(w http.ResponseWriter, r *http.Request) {
	var req EnableKeyRotationRequest
	if !decodeKMSRequest(w, r, &req) || !requireKMSKeyID(w, nil, req.KeyID) {
		return
	}

	if p := req.RotationPeriodInDays; p != nil {
		if *p < minRotationPeriodInDays {
			writeConstraintError(w, "rotationPeriodInDays", fmt.Sprint(*p), fmt.Sprintf("Member must have value greater than or equal to %d", minRotationPeriodInDays))

			return
		}

		if *p > maxRotationPeriodInDays {
			writeConstraintError(w, "rotationPeriodInDays", fmt.Sprint(*p), fmt.Sprintf("Member must have value less than or equal to %d", maxRotationPeriodInDays))

			return
		}
	}

	if err := s.storage.EnableKeyRotation(r.Context(), req.KeyID, req.RotationPeriodInDays); err != nil {
		handleKMSError(w, err)

		return
	}

	writeKMSResponse(w, &EnableKeyRotationResponse{})
}

// DisableKeyRotation handles the DisableKeyRotation API.
func (s *Service) DisableKeyRotation(w http.ResponseWriter, r *http.Request) {
	var req DisableKeyRotationRequest
	if !decodeKMSRequest(w, r, &req) || !requireKMSKeyID(w, nil, req.KeyID) {
		return
	}

	if err := s.storage.DisableKeyRotation(r.Context(), req.KeyID); err != nil {
		handleKMSError(w, err)

		return
	}

	writeKMSResponse(w, &DisableKeyRotationResponse{})
}

// GenerateDataKeyWithoutPlaintext handles the GenerateDataKeyWithoutPlaintext API.
func (s *Service) GenerateDataKeyWithoutPlaintext(w http.ResponseWriter, r *http.Request) {
	var req GenerateDataKeyWithoutPlaintextRequest
	if !decodeKMSRequest(w, r, &req) || !requireKMSKeyID(w, nil, req.KeyID) {
		return
	}

	if !validateDataKeySize(w, req.KeySpec, req.NumberOfBytes) || !s.validateGrantTokens(w, r, req.GrantTokens) {
		return
	}

	ciphertext, key, err := s.storage.GenerateDataKeyWithoutPlaintext(r.Context(), req.KeyID, req.KeySpec, deref(req.NumberOfBytes), req.EncryptionContext)
	if err != nil {
		handleKMSError(w, err)

		return
	}

	if req.DryRun {
		handleKMSError(w, dryRunError())

		return
	}

	writeKMSResponse(w, &GenerateDataKeyWithoutPlaintextResponse{
		CiphertextBlob: ciphertext,
		KeyID:          key.Arn,
	})
}

// validateDataKeySize writes a ValidationException and returns false unless
// exactly one of keySpec and numberOfBytes is set and in range.
func validateDataKeySize(w http.ResponseWriter, keySpec string, numberOfBytes *int32) bool {
	switch {
	case keySpec != "" && numberOfBytes != nil, keySpec == "" && numberOfBytes == nil:
		writeKMSError(w, errValidation, "You must specify either the KeySpec or the NumberOfBytes parameter (but not both).", http.StatusBadRequest)

		return false
	case keySpec != "" && keySpec != dataKeySpecAES256 && keySpec != dataKeySpecAES128:
		writeConstraintError(w, "keySpec", keySpec, fmt.Sprintf("Member must satisfy enum value set: [%s, %s]", dataKeySpecAES256, dataKeySpecAES128))

		return false
	case numberOfBytes != nil:
		return validateByteCount(w, numberOfBytes)
	default:
		return true
	}
}

// validateByteCount writes a ValidationException and returns false unless
// numberOfBytes is within [minRandomBytes, maxRandomBytes].
func validateByteCount(w http.ResponseWriter, numberOfBytes *int32) bool {
	if numberOfBytes == nil {
		writeConstraintError(w, "numberOfBytes", "", "Member must not be null")

		return false
	}

	if *numberOfBytes < minRandomBytes {
		writeConstraintError(w, "numberOfBytes", fmt.Sprint(*numberOfBytes), fmt.Sprintf("Member must have value greater than or equal to %d", minRandomBytes))

		return false
	}

	if *numberOfBytes > maxRandomBytes {
		writeConstraintError(w, "numberOfBytes", fmt.Sprint(*numberOfBytes), fmt.Sprintf("Member must have value less than or equal to %d", maxRandomBytes))

		return false
	}

	return true
}

// GenerateRandom handles the GenerateRandom API.
func (s *Service) GenerateRandom(w http.ResponseWriter, r *http.Request) {
	var req GenerateRandomRequest
	if !decodeKMSRequest(w, r, &req) || !validateByteCount(w, req.NumberOfBytes) || !requireNoRecipient(w, req.Recipient) {
		return
	}

	if req.CustomKeyStoreID != "" {
		writeKMSError(w, errUnsupported, "kumo does not support custom key stores.", http.StatusBadRequest)

		return
	}

	random := make([]byte, *req.NumberOfBytes)
	if _, err := io.ReadFull(rand.Reader, random); err != nil {
		handleKMSError(w, &ServiceError{Code: errDependencyTimeout, Message: "Failed to generate random bytes"})

		return
	}

	writeKMSResponse(w, &GenerateRandomResponse{Plaintext: random})
}

// UpdateKeyDescription handles the UpdateKeyDescription API.
func (s *Service) UpdateKeyDescription(w http.ResponseWriter, r *http.Request) {
	var req UpdateKeyDescriptionRequest
	if !decodeKMSRequest(w, r, &req) || !requireKMSKeyID(w, nil, req.KeyID) {
		return
	}

	if req.Description == nil {
		writeConstraintError(w, "description", "", "Member must not be null")

		return
	}

	if utf8.RuneCountInString(*req.Description) > maxDescriptionLength {
		writeConstraintError(w, "description", *req.Description, fmt.Sprintf("Member must have length less than or equal to %d", maxDescriptionLength))

		return
	}

	if err := s.storage.UpdateKeyDescription(r.Context(), req.KeyID, *req.Description); err != nil {
		handleKMSError(w, err)

		return
	}

	writeKMSResponse(w, &UpdateKeyDescriptionResponse{})
}

// UpdateAlias handles the UpdateAlias API.
func (s *Service) UpdateAlias(w http.ResponseWriter, r *http.Request) {
	var req UpdateAliasRequest
	if !decodeKMSRequest(w, r, &req) {
		return
	}

	if req.AliasName == "" {
		writeConstraintError(w, "aliasName", "", "Member must not be null")

		return
	}

	if req.TargetKeyID == "" {
		writeConstraintError(w, "targetKeyId", "", "Member must not be null")

		return
	}

	if err := s.storage.UpdateAlias(r.Context(), req.AliasName, req.TargetKeyID); err != nil {
		handleKMSError(w, err)

		return
	}

	writeKMSResponse(w, &UpdateAliasResponse{})
}

// rejectContextForAlgorithm fails with InvalidKeyUsageException when a
// non-empty encryption context accompanies an algorithm other than
// SYMMETRIC_DEFAULT, the only one that supports encryption contexts. AWS
// documents the restriction but not the error, so this follows aws-emulator.
func rejectContextForAlgorithm(algorithm string, encryptionContext map[string]string) error {
	if len(encryptionContext) == 0 || algorithm == "" || algorithm == string(EncryptionAlgorithmSymmetricDefault) {
		return nil
	}

	return &ServiceError{Code: errInvalidKeyUsage, Message: "Algorithm " + algorithm + " does not support an encryption context."}
}

// validateReEncryptMembers writes the refusal and returns false for a member of
// a ReEncrypt request that is invalid whatever the keys are.
func (s *Service) validateReEncryptMembers(w http.ResponseWriter, r *http.Request, req *ReEncryptRequest) bool {
	if !validateEncryptionAlgorithm(w, "sourceEncryptionAlgorithm", req.SourceEncryptionAlgorithm) ||
		!validateEncryptionAlgorithm(w, "destinationEncryptionAlgorithm", req.DestinationEncryptionAlgorithm) ||
		!validateDryRunModifiers(w, req.DryRunModifiers) ||
		!s.validateGrantTokens(w, r, req.GrantTokens) {
		return false
	}

	if req.DestinationKeyID == "" {
		writeConstraintError(w, "destinationKeyId", "", "Member must not be null")

		return false
	}

	return true
}

// ReEncrypt handles the ReEncrypt API.
func (s *Service) ReEncrypt(w http.ResponseWriter, r *http.Request) {
	var req ReEncryptRequest
	if !decodeKMSRequest(w, r, &req) || !s.validateReEncryptMembers(w, r, &req) {
		return
	}

	if req.DryRun && len(req.DryRunModifiers) > 0 {
		s.dryRunWithoutCiphertext(w, r, opReEncrypt,
			dryRunKey{"SourceKeyId", req.SourceKeyID, req.SourceEncryptionAlgorithm},
			dryRunKey{"DestinationKeyId", req.DestinationKeyID, req.DestinationEncryptionAlgorithm},
		)

		return
	}

	if !validateData(w, "ciphertextBlob", req.CiphertextBlob, maxCiphertextBytes) {
		return
	}

	ciphertext, source, destination, err := s.reEncrypt(r.Context(), &req)
	if err != nil {
		handleKMSError(w, err)

		return
	}

	if req.DryRun {
		handleKMSError(w, dryRunError())

		return
	}

	writeKMSResponse(w, &ReEncryptResponse{
		CiphertextBlob:                 ciphertext,
		SourceKeyID:                    source.Arn,
		KeyID:                          destination.Arn,
		SourceEncryptionAlgorithm:      algorithmName(req.SourceEncryptionAlgorithm),
		DestinationEncryptionAlgorithm: algorithmName(req.DestinationEncryptionAlgorithm),
	})
}

// reEncrypt moves the ciphertext of req under its destination key and returns
// it with both keys.
func (s *Service) reEncrypt(ctx context.Context, req *ReEncryptRequest) ([]byte, *Key, *Key, error) {
	if err := errors.Join(
		rejectContextForAlgorithm(req.SourceEncryptionAlgorithm, req.SourceEncryptionContext),
		rejectContextForAlgorithm(req.DestinationEncryptionAlgorithm, req.DestinationEncryptionContext),
	); err != nil {
		return nil, nil, nil, err
	}

	// A key pair takes part only when the request names one of its algorithms.
	if isOAEPAlgorithm(req.SourceEncryptionAlgorithm) || isOAEPAlgorithm(req.DestinationEncryptionAlgorithm) {
		plaintext, source, err := s.decrypt(ctx, req.SourceKeyID, req.SourceEncryptionAlgorithm, req.CiphertextBlob, req.SourceEncryptionContext)
		if err != nil {
			return nil, nil, nil, err
		}

		ciphertext, destination, err := s.encrypt(ctx, req.DestinationKeyID, req.DestinationEncryptionAlgorithm, plaintext, req.DestinationEncryptionContext)
		if err != nil {
			return nil, nil, nil, err
		}

		return ciphertext, source, destination, nil
	}

	ciphertext, source, destination, err := s.storage.ReEncrypt(ctx, req.CiphertextBlob, req.SourceKeyID, req.DestinationKeyID, req.SourceEncryptionContext, req.DestinationEncryptionContext)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("re-encrypt failed: %w", err)
	}

	// The new ciphertext is handed out only if both algorithms fit their keys.
	if err := errors.Join(
		checkEncryptionAlgorithm(source, req.SourceEncryptionAlgorithm),
		checkEncryptionAlgorithm(destination, req.DestinationEncryptionAlgorithm),
	); err != nil {
		return nil, nil, nil, err
	}

	return ciphertext, source, destination, nil
}

// writeConstraintError writes the single-field ValidationException AWS returns
// when a request member violates its constraint. An empty value renders as null.
func writeConstraintError(w http.ResponseWriter, field, value, constraint string) {
	rendered := "null"
	if value != "" {
		rendered = "'" + value + "'"
	}

	writeKMSError(w, errValidation, fmt.Sprintf("1 validation error detected: Value %s at '%s' failed to satisfy constraint: %s", rendered, field, constraint), http.StatusBadRequest)
}
