package kms

import (
	"context"
	"fmt"
	"net/http"
)

// dataKeyPairSpecs are the KeyPairSpec values of the AWS KMS
// GenerateDataKeyPair API reference.
var dataKeyPairSpecs = []string{
	string(KeySpecRSA2048), string(KeySpecRSA3072), string(KeySpecRSA4096),
	string(KeySpecECCNistP256), string(KeySpecECCNistP384), string(KeySpecECCNistP521),
	string(KeySpecECCSecgP256K1), "SM2", "ECC_NIST_EDWARDS25519",
}

// DataKeyPair is a key pair for use outside KMS, its private key PKCS#8 DER
// both in the clear and sealed under a KMS key.
type DataKeyPair struct {
	PublicKey        []byte
	PrivateKey       []byte
	SealedPrivateKey []byte
}

// GenerateDataKeyPair returns a new key pair of an asymmetric spec, its private
// key sealed under the symmetric encryption key that keyID names and bound to
// encryptionContext, and that key.
func (s *MemoryStorage) GenerateDataKeyPair(_ context.Context, keyID string, spec KeySpec, encryptionContext map[string]string, operation string) (*DataKeyPair, *Key, error) {
	// Generating an RSA key takes long enough to be done without the lock.
	private, err := generateAsymmetricKey(spec)
	if err != nil {
		return nil, nil, &ServiceError{Code: errDependencyTimeout, Message: "Failed to generate data key pair"}
	}

	public, err := publicKeyDER(private)
	if err != nil {
		return nil, nil, &ServiceError{Code: errDependencyTimeout, Message: "Failed to generate data key pair"}
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	key, err := s.getKeyLocked(keyID)
	if err != nil {
		return nil, nil, err
	}

	if err := requireUsable(key, KeyUsageEncryptDecrypt, operation); err != nil {
		return nil, nil, err
	}

	if err := requireDataKeyWrapper(key); err != nil {
		return nil, nil, err
	}

	sealed, err := sealWithKey(key, private, encryptionContext)
	if err != nil {
		return nil, nil, err
	}

	return &DataKeyPair{PublicKey: public, PrivateKey: private, SealedPrivateKey: sealed}, key.snapshot(), nil
}

// dataKeyPair returns the response to a request for a data key pair, or writes
// the refusal and returns false.
func (s *Service) dataKeyPair(w http.ResponseWriter, r *http.Request, operation string) (*GenerateDataKeyPairResponse, bool) {
	var req GenerateDataKeyPairRequest
	if !decodeKMSRequest(w, r, &req) || !requireKMSKeyID(w, nil, req.KeyID) ||
		!validateEnum(w, "keyPairSpec", req.KeyPairSpec, dataKeyPairSpecs) ||
		!s.validateGrantTokens(w, r, req.GrantTokens) || !requireNoRecipient(w, req.Recipient) {
		return nil, false
	}

	spec := KeySpec(req.KeyPairSpec)
	if !isAsymmetricSpec(spec) {
		writeKMSError(w, errUnsupported, fmt.Sprintf("KeyPairSpec %s is not supported.", spec), http.StatusBadRequest)

		return nil, false
	}

	pair, key, err := s.storage.GenerateDataKeyPair(r.Context(), req.KeyID, spec, req.EncryptionContext, operation)
	if err != nil {
		handleKMSError(w, err)

		return nil, false
	}

	if req.DryRun {
		handleKMSError(w, dryRunError())

		return nil, false
	}

	return &GenerateDataKeyPairResponse{
		KeyID:                    key.Arn,
		KeyMaterialID:            key.currentMaterialID(),
		KeyPairSpec:              req.KeyPairSpec,
		PublicKey:                pair.PublicKey,
		PrivateKeyPlaintext:      pair.PrivateKey,
		PrivateKeyCiphertextBlob: pair.SealedPrivateKey,
	}, true
}

// GenerateDataKeyPair handles the GenerateDataKeyPair API.
func (s *Service) GenerateDataKeyPair(w http.ResponseWriter, r *http.Request) {
	if resp, ok := s.dataKeyPair(w, r, opGenerateDataKeyPair); ok {
		writeKMSResponse(w, resp)
	}
}

// GenerateDataKeyPairWithoutPlaintext handles the
// GenerateDataKeyPairWithoutPlaintext API.
func (s *Service) GenerateDataKeyPairWithoutPlaintext(w http.ResponseWriter, r *http.Request) {
	if resp, ok := s.dataKeyPair(w, r, opGenerateDataKeyPairWithoutPlaintext); ok {
		resp.PrivateKeyPlaintext = nil
		writeKMSResponse(w, resp)
	}
}
