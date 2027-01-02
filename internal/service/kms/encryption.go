package kms

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"fmt"
	"net/http"
	"slices"
)

// opReEncrypt names ReEncrypt where an error message does; grants know it only
// as its two halves.
const opReEncrypt = "ReEncrypt"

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
	return algorithm == "" || validateEnum(w, field, algorithm, []string{
		string(EncryptionAlgorithmSymmetricDefault),
		string(EncryptionAlgorithmRSAESOAEPSha1),
		string(EncryptionAlgorithmRSAESOAEPSha256),
		string(EncryptionAlgorithmSM2PKE),
	})
}

// checkEncryptionAlgorithm rejects an algorithm that a key for encryption
// cannot use.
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

	return nil
}

// rsaKeyLocked returns the RSA key that keyID names and its private key, ready
// to run operation with an OAEP algorithm. The caller must hold s.mu.
func (s *MemoryStorage) rsaKeyLocked(keyID, algorithm, operation string) (*Key, *rsa.PrivateKey, error) {
	key, err := s.getKeyLocked(keyID)
	if err != nil {
		return nil, nil, err
	}

	if err := requireUsable(key, KeyUsageEncryptDecrypt, operation); err != nil {
		return nil, nil, err
	}

	if err := checkEncryptionAlgorithm(key, algorithm); err != nil {
		return nil, nil, err
	}

	parsed, err := x509.ParsePKCS8PrivateKey(key.AsymmetricKey)
	if err != nil {
		return nil, nil, &ServiceError{Code: errDependencyTimeout, Message: msgEncryptionFailed}
	}

	private, ok := parsed.(*rsa.PrivateKey)
	if !ok {
		return nil, nil, &ServiceError{Code: errDependencyTimeout, Message: msgEncryptionFailed}
	}

	return key, private, nil
}

// EncryptWithKeyPair encrypts plaintext with the public key of an RSA key. The
// ciphertext is the bare OAEP output, which names neither the key nor the
// algorithm, so that it can be produced and opened outside KMS.
func (s *MemoryStorage) EncryptWithKeyPair(_ context.Context, keyID string, plaintext []byte, algorithm string) ([]byte, *Key, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	key, private, err := s.rsaKeyLocked(keyID, algorithm, opEncrypt)
	if err != nil {
		return nil, nil, err
	}

	// OAEP leaves room for two hashes and two bytes less than the modulus.
	if limit := private.Size() - 2*oaepHash(algorithm).Size() - 2; len(plaintext) > limit {
		return nil, nil, &ServiceError{
			Code:    errValidation,
			Message: fmt.Sprintf("Algorithm %s with key spec %s encrypts at most %d bytes.", algorithm, key.KeySpec, limit),
		}
	}

	ciphertext, err := rsa.EncryptOAEP(oaepHash(algorithm), rand.Reader, &private.PublicKey, plaintext, nil)
	if err != nil {
		return nil, nil, &ServiceError{Code: errDependencyTimeout, Message: msgEncryptionFailed}
	}

	return ciphertext, key.snapshot(), nil
}

// DecryptWithKeyPair decrypts an OAEP ciphertext with the private key of the
// RSA key that keyID names.
func (s *MemoryStorage) DecryptWithKeyPair(_ context.Context, keyID string, ciphertext []byte, algorithm string) ([]byte, *Key, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	key, private, err := s.rsaKeyLocked(keyID, algorithm, opDecrypt)
	if err != nil {
		return nil, nil, err
	}

	plaintext, err := rsa.DecryptOAEP(oaepHash(algorithm), nil, private, ciphertext, nil)
	if err != nil {
		return nil, nil, &ServiceError{Code: errInvalidCiphertext, Message: msgInvalidCiphertext}
	}

	return plaintext, key.snapshot(), nil
}
