package kms

import (
	"net/http"
	"slices"
	"strings"
)

// Length limits of the Sign and Verify data members from the AWS KMS API
// reference.
const (
	maxMessageBytes   = 4096
	maxSignatureBytes = 6144
)

// signRequest is what Sign and Verify have in common.
type signRequest struct {
	algorithm   SigningAlgorithm
	messageType MessageType
	message     []byte
}

// newSignRequest validates the members that do not depend on the key and fills
// in the default message type. It writes a ValidationException and returns
// false for a member KMS would not accept.
func newSignRequest(w http.ResponseWriter, algorithm, messageType string, message []byte) (signRequest, bool) {
	if messageType == "" {
		messageType = string(MessageTypeRaw)
	}

	request := signRequest{algorithm: SigningAlgorithm(algorithm), messageType: MessageType(messageType), message: message}

	return request, validateData(w, "message", message, maxMessageBytes) &&
		validateEnum(w, "signingAlgorithm", algorithm, signingAlgorithmNames()) &&
		validateEnum(w, "messageType", messageType, []string{
			string(MessageTypeRaw), string(MessageTypeDigest), string(MessageTypeExternalMu), string(MessageTypePreHash),
		})
}

// signingAlgorithmNames returns every signing algorithm KMS defines, including
// those of key specs kumo cannot create.
func signingAlgorithmNames() []string {
	return append(signingAlgorithmsForSpec(KeySpecRSA2048),
		string(SigningAlgorithmECDSASha256), string(SigningAlgorithmECDSASha384), string(SigningAlgorithmECDSASha512),
		"SM2DSA", "ML_DSA_SHAKE_256", "ED25519_SHA_512", "ED25519_PH_SHA_512",
	)
}

// validateEnum writes a ValidationException and returns false unless value is
// one of allowed.
func validateEnum(w http.ResponseWriter, field, value string, allowed []string) bool {
	if slices.Contains(allowed, value) {
		return true
	}

	writeConstraintError(w, field, value, "Member must satisfy enum value set: ["+strings.Join(allowed, ", ")+"]")

	return false
}

// checkSigning rejects an algorithm, message type or digest that the key pair
// of key cannot sign or verify.
func checkSigning(key *Key, request signRequest) error {
	if !slices.Contains(signingAlgorithmsForSpec(key.KeySpec), string(request.algorithm)) {
		return &ServiceError{Code: errInvalidKeyUsage, Message: "Algorithm " + string(request.algorithm) + " is incompatible with key spec " + string(key.KeySpec) + "."}
	}

	switch request.messageType {
	case MessageTypeRaw:
		return nil
	case MessageTypeDigest:
		h, err := hashForAlgorithm(request.algorithm)
		if err != nil {
			return err
		}

		if len(request.message) != h.Size() {
			return &ServiceError{Code: errValidation, Message: "Digest is invalid length for algorithm " + string(request.algorithm) + "."}
		}

		return nil
	case MessageTypeExternalMu, MessageTypePreHash:
	}

	return &ServiceError{Code: errValidation, Message: "Message type " + string(request.messageType) + " is incompatible with algorithm " + string(request.algorithm) + "."}
}
