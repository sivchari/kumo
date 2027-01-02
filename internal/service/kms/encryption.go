package kms

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
)

// Length limits of the data members from the AWS KMS API reference.
const (
	maxPlaintextBytes  = 4096
	maxCiphertextBytes = 6144
)

// validateData writes a ValidationException and returns false unless the data
// member field holds 1 to maxBytes bytes. The value is not echoed, as it is
// what the caller wants kept secret.
func validateData(w http.ResponseWriter, field string, data []byte, maxBytes int) bool {
	var constraint string

	switch {
	case len(data) == 0:
		constraint = "Member must have length greater than or equal to 1"
	case len(data) > maxBytes:
		constraint = fmt.Sprintf("Member must have length less than or equal to %d", maxBytes)
	default:
		return true
	}

	writeKMSError(w, errValidation, "1 validation error detected: Value at '"+field+"' failed to satisfy constraint: "+constraint, http.StatusBadRequest)

	return false
}

// validateEncryptionAlgorithm writes a ValidationException and returns false
// for an algorithm KMS does not define. An empty one selects the default.
func validateEncryptionAlgorithm(w http.ResponseWriter, field, algorithm string) bool {
	known := []string{
		string(EncryptionAlgorithmSymmetricDefault),
		string(EncryptionAlgorithmRSAESOAEPSha1),
		string(EncryptionAlgorithmRSAESOAEPSha256),
		string(EncryptionAlgorithmSM2PKE),
	}
	if algorithm == "" || slices.Contains(known, algorithm) {
		return true
	}

	writeConstraintError(w, field, algorithm, "Member must satisfy enum value set: ["+strings.Join(known, ", ")+"]")

	return false
}

// checkEncryptionAlgorithm rejects an algorithm that a key for encryption
// cannot use, and every use of a key pair, which kumo cannot encrypt with.
func checkEncryptionAlgorithm(key *Key, algorithm string) error {
	if key.KeyUsage != KeyUsageEncryptDecrypt {
		return nil
	}

	if algorithm == "" {
		algorithm = string(EncryptionAlgorithmSymmetricDefault)
	}

	supported := encryptionAlgorithmsForSpec(key.KeySpec)
	if key.KeySpec == KeySpecSymmetricDefault {
		supported = []string{string(EncryptionAlgorithmSymmetricDefault)}
	}

	if !slices.Contains(supported, algorithm) {
		return &ServiceError{Code: errInvalidKeyUsage, Message: "Algorithm " + algorithm + " is incompatible with key spec " + string(key.KeySpec) + "."}
	}

	if key.KeySpec != KeySpecSymmetricDefault {
		return &ServiceError{Code: errUnsupported, Message: "kumo does not support encryption with asymmetric KMS keys."}
	}

	return nil
}
