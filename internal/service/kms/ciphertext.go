package kms

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/binary"
	"io"
	"slices"
)

// ciphertextVersion1 is the leading byte of a ciphertext whose encryption
// context is bound as AES-GCM additional authenticated data.
//
// Ciphertexts created before the context was enforced have no such byte: they
// begin directly with the 36-character key ID. A key ID is always an ASCII
// hex digit or the "mrk-" prefix, so its first byte is never below 0x20 and the
// two layouts cannot be confused.
const ciphertextVersion1 byte = 0x01

// msgInvalidEncryptionContext is returned for an encryption context entry
// with an empty key or value.
const msgInvalidEncryptionContext = "Invalid EncryptionContext"

// Layout of a version 1 ciphertext blob:
//
//	version (1) | key ID (36) | nonce (12) | AES-GCM sealed data
//
// A legacy blob is the same without the leading version byte.

// parsedCiphertext is a ciphertext blob split into its parts.
type parsedCiphertext struct {
	// keyID is the untrusted key ID named by the header.
	keyID string
	// sealed is the nonce followed by the AES-GCM output.
	sealed []byte
	// legacy reports a blob created before encryption contexts were enforced.
	legacy bool
}

// parseCiphertext splits blob into its header and sealed data, reporting false
// when the blob is too short to carry a key ID.
func parseCiphertext(blob []byte) (parsedCiphertext, bool) {
	body, legacy := blob, true

	if len(blob) > 0 && blob[0] == ciphertextVersion1 {
		body, legacy = blob[1:], false
	}

	if len(body) < keyIDLength {
		return parsedCiphertext{}, false
	}

	return parsedCiphertext{
		keyID:  string(body[:keyIDLength]),
		sealed: body[keyIDLength:],
		legacy: legacy,
	}, true
}

// encodeEncryptionContext returns the canonical additional authenticated data
// for an encryption context. A nil or empty context encodes to nil, so an
// absent context and an empty one are interchangeable.
//
// Entries are sorted by key and every key and value is length-prefixed, so
// distinct contexts never share an encoding and map order is irrelevant.
func encodeEncryptionContext(encryptionContext map[string]string) ([]byte, error) {
	if len(encryptionContext) == 0 {
		return nil, nil
	}

	keys := make([]string, 0, len(encryptionContext))

	for k, v := range encryptionContext {
		if k == "" || v == "" {
			return nil, &ServiceError{Code: errValidation, Message: msgInvalidEncryptionContext}
		}

		keys = append(keys, k)
	}

	slices.Sort(keys)

	var aad []byte

	for _, k := range keys {
		aad = appendLengthPrefixed(aad, k)
		aad = appendLengthPrefixed(aad, encryptionContext[k])
	}

	return aad, nil
}

// appendLengthPrefixed appends s preceded by its length as a uvarint.
func appendLengthPrefixed(dst []byte, s string) []byte {
	dst = binary.AppendUvarint(dst, uint64(len(s)))

	return append(dst, s...)
}

// newGCM returns the AES-GCM AEAD for the key's material.
func newGCM(key *Key, failure string) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key.KeyMaterial)
	if err != nil {
		return nil, &ServiceError{Code: errDependencyTimeout, Message: failure}
	}

	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, &ServiceError{Code: errDependencyTimeout, Message: failure}
	}

	return gcm, nil
}

// sealWithKey encrypts plaintext with the key's AES-GCM material, binding the
// encryption context as additional authenticated data. The version byte, key
// ID (36-byte UUID) and nonce are prepended so Decrypt can locate the key from
// the ciphertext alone.
func sealWithKey(key *Key, plaintext []byte, encryptionContext map[string]string) ([]byte, error) {
	aad, err := encodeEncryptionContext(encryptionContext)
	if err != nil {
		return nil, err
	}

	gcm, err := newGCM(key, msgEncryptionFailed)
	if err != nil {
		return nil, err
	}

	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, &ServiceError{Code: errDependencyTimeout, Message: msgEncryptionFailed}
	}

	result := make([]byte, 0, 1+len(key.KeyID)+len(nonce)+len(plaintext)+gcm.Overhead())
	result = append(result, ciphertextVersion1)
	result = append(result, key.KeyID...)
	result = append(result, nonce...)

	return gcm.Seal(result, nonce, plaintext, aad), nil
}

// openWithKey decrypts a blob produced by sealWithKey. A mismatched encryption
// context fails authentication and is reported as InvalidCiphertextException,
// as AWS does.
//
// A legacy blob was sealed while the context was ignored, and callers that
// supplied one then supply it again now, so its context is not checked.
func openWithKey(key *Key, ciphertextBlob []byte, encryptionContext map[string]string) ([]byte, error) {
	aad, err := encodeEncryptionContext(encryptionContext)
	if err != nil {
		return nil, err
	}

	parsed, ok := parseCiphertext(ciphertextBlob)
	if !ok {
		return nil, &ServiceError{Code: errInvalidCiphertext, Message: msgInvalidCiphertext}
	}

	gcm, err := newGCM(key, "Decryption failed")
	if err != nil {
		return nil, err
	}

	nonceSize := gcm.NonceSize()
	if len(parsed.sealed) < nonceSize {
		return nil, &ServiceError{Code: errInvalidCiphertext, Message: msgInvalidCiphertext}
	}

	if parsed.legacy {
		aad = nil
	}

	plaintext, err := gcm.Open(nil, parsed.sealed[:nonceSize], parsed.sealed[nonceSize:], aad)
	if err != nil {
		return nil, &ServiceError{Code: errInvalidCiphertext, Message: msgInvalidCiphertext}
	}

	return plaintext, nil
}
