package kms

import (
	"fmt"
	"net/http"
	"strings"
)

// dryRunModifierIgnoreCiphertext makes a dry run of Decrypt or ReEncrypt check
// the keys of the request without a ciphertext.
const dryRunModifierIgnoreCiphertext = "IGNORE_CIPHERTEXT"

// dryRunKey is a key a dry run without a ciphertext has to check.
type dryRunKey struct {
	member    string
	keyID     string
	algorithm string
}

// validateDryRunModifiers writes a ValidationException and returns false for a
// modifier KMS does not define.
func validateDryRunModifiers(w http.ResponseWriter, modifiers []string) bool {
	for _, modifier := range modifiers {
		if !validateEnum(w, "dryRunModifiers", modifier, []string{dryRunModifierIgnoreCiphertext}) {
			return false
		}
	}

	return true
}

// dryRunWithoutCiphertext answers a dry run of operation that ignores the
// ciphertext, so the keys the request names are all there is to check.
func (s *Service) dryRunWithoutCiphertext(w http.ResponseWriter, r *http.Request, operation string, named ...dryRunKey) {
	for _, n := range named {
		if n.keyID == "" {
			writeKMSError(w, errValidation, n.member+" is required when DryRunModifiers includes "+dryRunModifierIgnoreCiphertext+".", http.StatusBadRequest)

			return
		}

		key, err := s.storage.GetKey(r.Context(), n.keyID)
		if err == nil {
			err = requireUsable(key, KeyUsageEncryptDecrypt, operation)
		}

		if err == nil {
			err = checkEncryptionAlgorithm(key, n.algorithm)
		}

		if err != nil {
			handleKMSError(w, err)

			return
		}
	}

	handleKMSError(w, dryRunError())
}

// validateGrantTokens writes the refusal and returns false unless there are at
// most maxGrantTokens tokens and each names a grant that exists.
func (s *Service) validateGrantTokens(w http.ResponseWriter, r *http.Request, tokens []string) bool {
	if len(tokens) > maxGrantTokens {
		writeConstraintError(w, "grantTokens", "["+strings.Join(tokens, ", ")+"]", fmt.Sprintf("Member must have length less than or equal to %d", maxGrantTokens))

		return false
	}

	if err := s.storage.CheckGrantTokens(r.Context(), tokens); err != nil {
		handleKMSError(w, err)

		return false
	}

	return true
}
