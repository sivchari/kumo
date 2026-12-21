package kms

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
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

// ciphertextVersion2 is the leading byte of a ciphertext that also names the key
// material it was sealed under, so that it can still be opened after the key is
// rotated.
const ciphertextVersion2 byte = 0x02

// keyMaterialIDBytes is the size of a key material ID in a ciphertext blob: the
// SHA-256 digest that the 64 hex characters of the ID encode.
const keyMaterialIDBytes = sha256.Size

// msgInvalidEncryptionContext is returned for an encryption context entry
// with an empty key or value.
const msgInvalidEncryptionContext = "Invalid EncryptionContext"

// Layout of a version 2 ciphertext blob:
//
//	version (1) | key ID (36) | key material ID (32) | nonce (12) | AES-GCM sealed data
//
// A version 1 blob has no key material ID; it was sealed under the first
// material of its key, which was the only one until rotation existed. A legacy
// blob is a version 1 blob without the leading version byte.

// parsedCiphertext is a ciphertext blob split into its parts.
type parsedCiphertext struct {
	// keyID is the untrusted key ID named by the header.
	keyID string
	// materialID is the hex key material ID named by the header, empty when the
	// blob predates rotation and so was sealed under the first material.
	materialID string
	// sealed is the nonce followed by the AES-GCM output.
	sealed []byte
	// legacy reports a blob created before encryption contexts were enforced.
	legacy bool
}

// parseCiphertext splits blob into its header and sealed data, reporting false
// when the blob is too short to carry the header its version requires.
func parseCiphertext(blob []byte) (parsedCiphertext, bool) {
	body, legacy, withMaterial := blob, true, false

	if len(blob) > 0 {
		switch blob[0] {
		case ciphertextVersion1:
			body, legacy = blob[1:], false
		case ciphertextVersion2:
			body, legacy, withMaterial = blob[1:], false, true
		}
	}

	if len(body) < keyIDLength {
		return parsedCiphertext{}, false
	}

	parsed := parsedCiphertext{keyID: string(body[:keyIDLength]), sealed: body[keyIDLength:], legacy: legacy}

	if withMaterial {
		if len(parsed.sealed) < keyMaterialIDBytes {
			return parsedCiphertext{}, false
		}

		parsed.materialID = hex.EncodeToString(parsed.sealed[:keyMaterialIDBytes])
		parsed.sealed = parsed.sealed[keyMaterialIDBytes:]
	}

	return parsed, true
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

// newGCM returns the AES-GCM AEAD for an AES key.
func newGCM(material []byte, failure string) (cipher.AEAD, error) {
	block, err := aes.NewCipher(material)
	if err != nil {
		return nil, &ServiceError{Code: errDependencyTimeout, Message: failure}
	}

	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, &ServiceError{Code: errDependencyTimeout, Message: failure}
	}

	return gcm, nil
}

// sealWithKey encrypts plaintext with the AES-GCM material that is current for
// the key, binding the encryption context as additional authenticated data.
// The version byte, key ID (36-byte UUID), key material ID and nonce are
// prepended so Decrypt can locate the key and material from the ciphertext alone.
func sealWithKey(key *Key, plaintext []byte, encryptionContext map[string]string) ([]byte, error) {
	aad, err := encodeEncryptionContext(encryptionContext)
	if err != nil {
		return nil, err
	}

	current := key.currentMaterial()
	if current == nil || !current.imported() {
		return nil, &ServiceError{Code: errInvalidKeyState, Message: key.Arn + " is pending import."}
	}

	materialID, err := hex.DecodeString(current.ID)
	if err != nil || len(materialID) != keyMaterialIDBytes {
		return nil, &ServiceError{Code: errDependencyTimeout, Message: msgEncryptionFailed}
	}

	gcm, err := newGCM(current.Material, msgEncryptionFailed)
	if err != nil {
		return nil, err
	}

	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, &ServiceError{Code: errDependencyTimeout, Message: msgEncryptionFailed}
	}

	result := make([]byte, 0, 1+len(key.KeyID)+len(materialID)+len(nonce)+len(plaintext)+gcm.Overhead())
	result = append(result, ciphertextVersion2)
	result = append(result, key.KeyID...)
	result = append(result, materialID...)
	result = append(result, nonce...)

	return gcm.Seal(result, nonce, plaintext, aad), nil
}

// openWithKey decrypts a blob produced by sealWithKey. A mismatched encryption
// context fails authentication and is reported as InvalidCiphertextException,
// as AWS does.
//
// A legacy blob was sealed while the context was ignored, and callers that
// supplied one then supply it again now, so its context is not checked.
//
// The material is the one the blob names. A blob that names none, or a material
// the key does not hold, cannot be opened.
func openWithKey(key *Key, ciphertextBlob []byte, encryptionContext map[string]string) ([]byte, error) {
	aad, err := encodeEncryptionContext(encryptionContext)
	if err != nil {
		return nil, err
	}

	parsed, ok := parseCiphertext(ciphertextBlob)
	if !ok {
		return nil, &ServiceError{Code: errInvalidCiphertext, Message: msgInvalidCiphertext}
	}

	sealedUnder := key.firstMaterial()
	if parsed.materialID != "" {
		sealedUnder = key.materialByID(parsed.materialID)
	}

	if sealedUnder == nil || !sealedUnder.imported() {
		return nil, &ServiceError{Code: errInvalidCiphertext, Message: msgInvalidCiphertext}
	}

	gcm, err := newGCM(sealedUnder.Material, "Decryption failed")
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
