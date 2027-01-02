package kms

import (
	"fmt"
	"net/http"
	"slices"
	"unicode/utf8"
)

// originValues are the Origin values of the AWS KMS API. The last two name
// custom key stores.
var originValues = []string{originAWSKMS, originExternal, "AWS_CLOUDHSM", "EXTERNAL_KEY_STORE"}

// keySpecUsages lists what each key spec kumo can create may be used for.
var keySpecUsages = map[KeySpec][]KeyUsage{
	KeySpecSymmetricDefault: {KeyUsageEncryptDecrypt},
	KeySpecRSA2048:          {KeyUsageEncryptDecrypt, KeyUsageSignVerify},
	KeySpecRSA3072:          {KeyUsageEncryptDecrypt, KeyUsageSignVerify},
	KeySpecRSA4096:          {KeyUsageEncryptDecrypt, KeyUsageSignVerify},
	KeySpecECCNistP256:      {KeyUsageSignVerify, keyUsageKeyAgreement},
	KeySpecECCNistP384:      {KeyUsageSignVerify, keyUsageKeyAgreement},
	KeySpecECCNistP521:      {KeyUsageSignVerify, keyUsageKeyAgreement},
	KeySpecHMAC224:          {KeyUsageGenerateVerify},
	KeySpecHMAC256:          {KeyUsageGenerateVerify},
	KeySpecHMAC384:          {KeyUsageGenerateVerify},
	KeySpecHMAC512:          {KeyUsageGenerateVerify},
}

// unsupportedKeySpecs are the key specs of the API that kumo cannot create.
var unsupportedKeySpecs = []string{
	string(KeySpecECCSecgP256K1), "SM2", "ML_DSA_44", "ML_DSA_65", "ML_DSA_87",
	"ECC_NIST_EDWARDS25519", "ML_KEM_512", "ML_KEM_768", "ML_KEM_1024",
}

// normalizeCreateKey validates a CreateKey request and fills in the KeySpec and
// KeyUsage it leaves out. It writes the refusal and returns false for a request
// KMS would refuse or kumo cannot fulfil.
func normalizeCreateKey(w http.ResponseWriter, req *CreateKeyRequest) bool {
	if length := utf8.RuneCountInString(req.Description); length > maxDescriptionLength {
		writeConstraintError(w, "description", req.Description, fmt.Sprintf("Member must have length less than or equal to %d", maxDescriptionLength))

		return false
	}

	if req.Origin != "" && !validateEnum(w, "origin", req.Origin, originValues) {
		return false
	}

	if req.CustomKeyStoreID != "" || req.XksKeyID != "" || (req.Origin != "" && req.Origin != originAWSKMS && req.Origin != originExternal) {
		writeKMSError(w, errUnsupported, "kumo does not support custom key stores.", http.StatusBadRequest)

		return false
	}

	return normalizeKeySpec(w, req) && normalizeKeyUsage(w, req)
}

// normalizeKeySpec settles KeySpec from it and its deprecated name,
// CustomerMasterKeySpec.
func normalizeKeySpec(w http.ResponseWriter, req *CreateKeyRequest) bool {
	if req.CustomerMasterKeySpec != "" {
		if req.KeySpec != "" && req.KeySpec != req.CustomerMasterKeySpec {
			writeKMSError(w, errValidation, "You cannot specify KeySpec and CustomerMasterKeySpec with different values.", http.StatusBadRequest)

			return false
		}

		req.KeySpec = req.CustomerMasterKeySpec
	}

	if req.KeySpec == "" {
		req.KeySpec = string(KeySpecSymmetricDefault)
	}

	if slices.Contains(unsupportedKeySpecs, req.KeySpec) {
		writeKMSError(w, errUnsupported, "KeySpec "+req.KeySpec+" is not supported.", http.StatusBadRequest)

		return false
	}

	if _, ok := keySpecUsages[KeySpec(req.KeySpec)]; !ok {
		writeConstraintError(w, "keySpec", req.KeySpec, "Member must satisfy the KeySpec enum value set")

		return false
	}

	return true
}

// normalizeKeyUsage checks KeyUsage against the settled KeySpec. Only a
// symmetric encryption key has a default.
func normalizeKeyUsage(w http.ResponseWriter, req *CreateKeyRequest) bool {
	if req.KeyUsage == "" {
		if KeySpec(req.KeySpec) != KeySpecSymmetricDefault {
			writeKMSError(w, errValidation, "You must specify a KeyUsage value for all KMS keys except for symmetric encryption keys.", http.StatusBadRequest)

			return false
		}

		req.KeyUsage = string(KeyUsageEncryptDecrypt)
	}

	if !slices.Contains(keySpecUsages[KeySpec(req.KeySpec)], KeyUsage(req.KeyUsage)) {
		writeKMSError(w, errValidation, "KeyUsage "+req.KeyUsage+" is not compatible with KeySpec "+req.KeySpec+".", http.StatusBadRequest)

		return false
	}

	return true
}

// requireNoRecipient writes the refusal and returns false for a request asking
// for its answer to be encrypted for a Nitro enclave. Answering in plaintext
// would give the caller what it asked to keep out of its own memory.
func requireNoRecipient(w http.ResponseWriter, recipient *RecipientInfo) bool {
	if recipient == nil {
		return true
	}

	writeKMSError(w, errUnsupported, "kumo does not support Nitro enclave recipients.", http.StatusBadRequest)

	return false
}
