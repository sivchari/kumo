package kms

import (
	"context"
	"crypto/ecdsa"
	"crypto/x509"
	"net/http"
)

const (
	// keyAgreementECDH is the one KeyAgreementAlgorithm of the AWS KMS
	// DeriveSharedSecret API reference.
	keyAgreementECDH = "ECDH"
	// maxPublicKeyBytes is the longest PublicKey DeriveSharedSecret takes.
	maxPublicKeyBytes = 8192
	// msgInvalidPeerKey is returned for a peer public key that cannot take part
	// in a key agreement with the KMS key.
	msgInvalidPeerKey = "The public key must be a DER-encoded public key on the same elliptic curve as the KMS key."
)

// DeriveSharedSecret returns the ECDH shared secret of the private key of a key
// agreement key and a DER-encoded public key on the same curve.
func (s *MemoryStorage) DeriveSharedSecret(_ context.Context, keyID string, peerPublicKey []byte) ([]byte, *Key, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	key, err := s.getKeyLocked(keyID)
	if err != nil {
		return nil, nil, err
	}

	if err := requireUsable(key, keyUsageKeyAgreement, opDeriveSharedSecret); err != nil {
		return nil, nil, err
	}

	secret, err := ecdhSecret(key.AsymmetricKey, peerPublicKey)
	if err != nil {
		return nil, nil, err
	}

	return secret, key.snapshot(), nil
}

// ecdhSecret returns the shared secret of a PKCS#8 DER elliptic curve private
// key and a DER SubjectPublicKeyInfo public key.
func ecdhSecret(privateDER, publicDER []byte) ([]byte, error) {
	invalid := &ServiceError{Code: errValidation, Message: msgInvalidPeerKey}
	unusable := &ServiceError{Code: errDependencyTimeout, Message: "Failed to derive a shared secret"}

	parsedPrivate, err := x509.ParsePKCS8PrivateKey(privateDER)
	if err != nil {
		return nil, unusable
	}

	private, ok := parsedPrivate.(*ecdsa.PrivateKey)
	if !ok {
		return nil, unusable
	}

	parsedPublic, err := x509.ParsePKIXPublicKey(publicDER)
	if err != nil {
		return nil, invalid
	}

	public, ok := parsedPublic.(*ecdsa.PublicKey)
	if !ok {
		return nil, invalid
	}

	own, err := private.ECDH()
	if err != nil {
		return nil, unusable
	}

	peer, err := public.ECDH()
	if err != nil {
		return nil, invalid
	}

	// ECDH refuses a peer on another curve.
	secret, err := own.ECDH(peer)
	if err != nil {
		return nil, invalid
	}

	return secret, nil
}

// DeriveSharedSecret handles the DeriveSharedSecret API.
func (s *Service) DeriveSharedSecret(w http.ResponseWriter, r *http.Request) {
	var req DeriveSharedSecretRequest
	if !decodeKMSRequest(w, r, &req) || !requireKMSKeyID(w, nil, req.KeyID) ||
		!validateEnum(w, "keyAgreementAlgorithm", req.KeyAgreementAlgorithm, []string{keyAgreementECDH}) ||
		!validateData(w, "publicKey", req.PublicKey, maxPublicKeyBytes) ||
		!s.validateGrantTokens(w, r, req.GrantTokens) || !requireNoRecipient(w, req.Recipient) {
		return
	}

	secret, key, err := s.storage.DeriveSharedSecret(r.Context(), req.KeyID, req.PublicKey)
	if err != nil {
		handleKMSError(w, err)

		return
	}

	if req.DryRun {
		handleKMSError(w, dryRunError())

		return
	}

	writeKMSResponse(w, &DeriveSharedSecretResponse{
		KeyID:                 key.Arn,
		SharedSecret:          secret,
		KeyAgreementAlgorithm: req.KeyAgreementAlgorithm,
		KeyOrigin:             key.Origin,
	})
}
