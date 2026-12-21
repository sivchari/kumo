package kms

import (
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// Request limits from the ImportKeyMaterial API reference.
const (
	maxKeyMaterialDescriptionLength = 256
	keyMaterialIDLength             = 64
)

var (
	// keyMaterialDescriptionPattern is the character set of a key material description.
	keyMaterialDescriptionPattern = regexp.MustCompile(`^[a-zA-Z0-9:/_\s.-]+$`)
	// keyMaterialIDPattern is the format of a key material ID.
	keyMaterialIDPattern = regexp.MustCompile(`^[a-f0-9]+$`)

	// wrappingAlgorithms is the WrappingAlgorithm enum, including values AWS KMS
	// accepts but does not support.
	wrappingAlgorithms = []string{
		wrappingAlgorithmPKCS1, wrappingAlgorithmOAEPSHA1, wrappingAlgorithmOAEPSHA256,
		wrappingAlgorithmRSAAESWrapSHA1, wrappingAlgorithmRSAAESWrapSHA2, wrappingAlgorithmSM2PKE,
	}
	// wrappingKeySpecs is the WrappingKeySpec enum.
	wrappingKeySpecs = []string{wrappingKeySpecRSA2048, wrappingKeySpecRSA3072, wrappingKeySpecRSA4096, wrappingKeySpecSM2}
	// expirationModels is the ExpirationModel enum.
	expirationModels = []string{expirationModelExpires, expirationModelDoesNotExpire}
	// importTypes is the ImportType enum.
	importTypes = []string{importTypeNewKeyMaterial, importTypeExistingMaterial}
)

// GetParametersForImport handles the GetParametersForImport API.
func (s *Service) GetParametersForImport(w http.ResponseWriter, r *http.Request) {
	var req GetParametersForImportRequest
	if !decodeKMSRequest(w, r, &req) {
		return
	}

	if !requireKMSKeyID(w, nil, req.KeyID) ||
		!requireEnum(w, "wrappingAlgorithm", req.WrappingAlgorithm, wrappingAlgorithms) ||
		!requireEnum(w, "wrappingKeySpec", req.WrappingKeySpec, wrappingKeySpecs) {
		return
	}

	params, err := s.storage.GetParametersForImport(r.Context(), req.KeyID, req.WrappingAlgorithm, req.WrappingKeySpec)
	if err != nil {
		handleKMSError(w, err)

		return
	}

	writeKMSResponse(w, &GetParametersForImportResponse{
		KeyID:             params.KeyArn,
		ImportToken:       params.ImportToken,
		PublicKey:         params.PublicKey,
		ParametersValidTo: epochSeconds(params.ValidTo),
	})
}

// ImportKeyMaterial handles the ImportKeyMaterial API.
func (s *Service) ImportKeyMaterial(w http.ResponseWriter, r *http.Request) {
	var req ImportKeyMaterialRequest
	if !decodeKMSRequest(w, r, &req) {
		return
	}

	if !validateImportKeyMaterial(w, &req) {
		return
	}

	if req.ExpirationModel == "" {
		req.ExpirationModel = expirationModelExpires
	}

	imported, err := s.storage.ImportKeyMaterial(r.Context(), &req)
	if err != nil {
		handleKMSError(w, err)

		return
	}

	writeKMSResponse(w, &ImportKeyMaterialResponse{KeyID: imported.KeyArn, KeyMaterialID: imported.KeyMaterialID})
}

// validateImportKeyMaterial checks the members of an ImportKeyMaterial request
// against their documented constraints, writing the error and returning false
// on the first violation.
func validateImportKeyMaterial(w http.ResponseWriter, req *ImportKeyMaterialRequest) bool {
	if !requireKMSKeyID(w, nil, req.KeyID) {
		return false
	}

	if len(req.ImportToken) == 0 {
		writeConstraintError(w, "importToken", "", "Member must not be null")

		return false
	}

	if len(req.EncryptedKeyMaterial) == 0 {
		writeConstraintError(w, "encryptedKeyMaterial", "", "Member must not be null")

		return false
	}

	if req.ExpirationModel != "" && !requireEnum(w, "expirationModel", req.ExpirationModel, expirationModels) {
		return false
	}

	if req.ImportType != "" && !requireEnum(w, "importType", req.ImportType, importTypes) {
		return false
	}

	if description := req.KeyMaterialDescription; description != nil {
		if utf8.RuneCountInString(*description) > maxKeyMaterialDescriptionLength {
			writeConstraintError(w, "keyMaterialDescription", *description, fmt.Sprintf("Member must have length less than or equal to %d", maxKeyMaterialDescriptionLength))

			return false
		}

		if *description != "" && !keyMaterialDescriptionPattern.MatchString(*description) {
			writeConstraintError(w, "keyMaterialDescription", *description, "Member must satisfy regular expression pattern: "+keyMaterialDescriptionPattern.String())

			return false
		}
	}

	return requireKeyMaterialID(w, req.KeyMaterialID)
}

// requireKeyMaterialID writes a ValidationException unless id is empty or a
// well-formed key material ID.
func requireKeyMaterialID(w http.ResponseWriter, id string) bool {
	if id == "" {
		return true
	}

	if len(id) != keyMaterialIDLength {
		writeConstraintError(w, "keyMaterialId", id, fmt.Sprintf("Member must have length equal to %d", keyMaterialIDLength))

		return false
	}

	if !keyMaterialIDPattern.MatchString(id) {
		writeConstraintError(w, "keyMaterialId", id, "Member must satisfy regular expression pattern: "+keyMaterialIDPattern.String())

		return false
	}

	return true
}

// DeleteImportedKeyMaterial handles the DeleteImportedKeyMaterial API.
func (s *Service) DeleteImportedKeyMaterial(w http.ResponseWriter, r *http.Request) {
	var req DeleteImportedKeyMaterialRequest
	if !decodeKMSRequest(w, r, &req) {
		return
	}

	if !requireKMSKeyID(w, nil, req.KeyID) || !requireKeyMaterialID(w, req.KeyMaterialID) {
		return
	}

	deleted, err := s.storage.DeleteImportedKeyMaterial(r.Context(), req.KeyID, req.KeyMaterialID)
	if err != nil {
		handleKMSError(w, err)

		return
	}

	writeKMSResponse(w, &DeleteImportedKeyMaterialResponse{KeyID: deleted.KeyArn, KeyMaterialID: deleted.KeyMaterialID})
}

// epochSeconds converts t to the whole epoch seconds AWS JSON timestamps carry.
func epochSeconds(t time.Time) float64 {
	return float64(t.Unix())
}

// requireEnum writes a ValidationException unless value is one of allowed.
func requireEnum(w http.ResponseWriter, field, value string, allowed []string) bool {
	if slices.Contains(allowed, value) {
		return true
	}

	writeConstraintError(w, field, value, "Member must satisfy enum value set: ["+strings.Join(allowed, ", ")+"]")

	return false
}
