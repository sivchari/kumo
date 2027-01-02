package kms

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/sha512"
	"hash"
	"net/http"
)

// MAC algorithms from the AWS KMS GenerateMac API reference.
const (
	macAlgorithmSHA224 = "HMAC_SHA_224"
	macAlgorithmSHA256 = "HMAC_SHA_256"
	macAlgorithmSHA384 = "HMAC_SHA_384"
	macAlgorithmSHA512 = "HMAC_SHA_512"
)

// errInvalidMac is the error code of a MAC that VerifyMac does not accept.
const errInvalidMac = "KMSInvalidMacException"

// macFunction is the one MAC algorithm an HMAC key spec supports.
type macFunction struct {
	algorithm string
	hash      func() hash.Hash
}

// macFunctions holds the MAC function of each HMAC key spec.
var macFunctions = map[KeySpec]macFunction{
	KeySpecHMAC224: {macAlgorithmSHA224, sha256.New224},
	KeySpecHMAC256: {macAlgorithmSHA256, sha256.New},
	KeySpecHMAC384: {macAlgorithmSHA384, sha512.New384},
	KeySpecHMAC512: {macAlgorithmSHA512, sha512.New},
}

// macLocked returns the MAC of message under the HMAC key that keyID names, and
// that key. The caller must hold s.mu.
func (s *MemoryStorage) macLocked(keyID, algorithm string, message []byte, operation string) ([]byte, *Key, error) {
	key, err := s.getKeyLocked(keyID)
	if err != nil {
		return nil, nil, err
	}

	if err := requireUsable(key, KeyUsageGenerateVerify, operation); err != nil {
		return nil, nil, err
	}

	function := macFunctions[key.KeySpec]
	if function.algorithm != algorithm {
		return nil, nil, &ServiceError{Code: errInvalidKeyUsage, Message: "Algorithm " + algorithm + " is incompatible with key spec " + string(key.KeySpec) + "."}
	}

	mac := hmac.New(function.hash, key.KeyMaterial)
	mac.Write(message)

	return mac.Sum(nil), key, nil
}

// GenerateMac returns the MAC of message under an HMAC key.
func (s *MemoryStorage) GenerateMac(_ context.Context, keyID, algorithm string, message []byte) ([]byte, *Key, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	mac, key, err := s.macLocked(keyID, algorithm, message, opGenerateMac)
	if err != nil {
		return nil, nil, err
	}

	return mac, key.snapshot(), nil
}

// VerifyMac fails with KMSInvalidMacException unless mac is the MAC of message
// under an HMAC key.
func (s *MemoryStorage) VerifyMac(_ context.Context, keyID, algorithm string, message, mac []byte) (*Key, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	expected, key, err := s.macLocked(keyID, algorithm, message, opVerifyMac)
	if err != nil {
		return nil, err
	}

	if !hmac.Equal(mac, expected) {
		return nil, &ServiceError{Code: errInvalidMac, Message: "The MAC was not generated for the specified message, MAC algorithm, and key."}
	}

	return key.snapshot(), nil
}

// validateMacMembers writes the refusal and returns false for a member that
// GenerateMac and VerifyMac share and KMS would not take.
func (s *Service) validateMacMembers(w http.ResponseWriter, r *http.Request, algorithm string, message []byte, grantTokens []string) bool {
	return validateData(w, "message", message, maxMessageBytes) &&
		validateEnum(w, "macAlgorithm", algorithm, []string{macAlgorithmSHA224, macAlgorithmSHA256, macAlgorithmSHA384, macAlgorithmSHA512}) &&
		s.validateGrantTokens(w, r, grantTokens)
}

// GenerateMac handles the GenerateMac API.
func (s *Service) GenerateMac(w http.ResponseWriter, r *http.Request) {
	var req GenerateMacRequest
	if !decodeKMSRequest(w, r, &req) || !s.validateMacMembers(w, r, req.MacAlgorithm, req.Message, req.GrantTokens) {
		return
	}

	mac, key, err := s.storage.GenerateMac(r.Context(), req.KeyID, req.MacAlgorithm, req.Message)
	if err != nil {
		handleKMSError(w, err)

		return
	}

	if req.DryRun {
		handleKMSError(w, dryRunError())

		return
	}

	writeKMSResponse(w, &GenerateMacResponse{KeyID: key.Arn, Mac: mac, MacAlgorithm: req.MacAlgorithm})
}

// VerifyMac handles the VerifyMac API.
func (s *Service) VerifyMac(w http.ResponseWriter, r *http.Request) {
	var req VerifyMacRequest
	if !decodeKMSRequest(w, r, &req) || !s.validateMacMembers(w, r, req.MacAlgorithm, req.Message, req.GrantTokens) ||
		!validateData(w, "mac", req.Mac, maxSignatureBytes) {
		return
	}

	key, err := s.storage.VerifyMac(r.Context(), req.KeyID, req.MacAlgorithm, req.Message, req.Mac)
	if err != nil {
		handleKMSError(w, err)

		return
	}

	if req.DryRun {
		handleKMSError(w, dryRunError())

		return
	}

	writeKMSResponse(w, &VerifyMacResponse{KeyID: key.Arn, MacValid: true, MacAlgorithm: req.MacAlgorithm})
}
