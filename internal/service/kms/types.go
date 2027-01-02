package kms

import (
	"time"

	"github.com/sivchari/kumo/internal/service"
)

// KeyState represents the state of a KMS key.
type KeyState string

// Key states.
const (
	KeyStateEnabled         KeyState = "Enabled"
	KeyStateDisabled        KeyState = "Disabled"
	KeyStatePendingDeletion KeyState = "PendingDeletion"
	KeyStatePendingImport   KeyState = "PendingImport"
	KeyStateUnavailable     KeyState = "Unavailable"
)

// KeyUsage represents the cryptographic operations for which you can use the key.
type KeyUsage string

// Key usages.
const (
	KeyUsageEncryptDecrypt KeyUsage = "ENCRYPT_DECRYPT"
	KeyUsageSignVerify     KeyUsage = "SIGN_VERIFY"
	KeyUsageGenerateVerify KeyUsage = "GENERATE_VERIFY_MAC"
)

// KeySpec represents the type of KMS key.
type KeySpec string

// Key specs.
const (
	KeySpecSymmetricDefault KeySpec = "SYMMETRIC_DEFAULT"
	KeySpecRSA2048          KeySpec = "RSA_2048"
	KeySpecRSA3072          KeySpec = "RSA_3072"
	KeySpecRSA4096          KeySpec = "RSA_4096"
	KeySpecECCNistP256      KeySpec = "ECC_NIST_P256"
	KeySpecECCNistP384      KeySpec = "ECC_NIST_P384"
	KeySpecECCNistP521      KeySpec = "ECC_NIST_P521"
	KeySpecECCSecgP256K1    KeySpec = "ECC_SECG_P256K1"
	KeySpecHMAC224          KeySpec = "HMAC_224"
	KeySpecHMAC256          KeySpec = "HMAC_256"
	KeySpecHMAC384          KeySpec = "HMAC_384"
	KeySpecHMAC512          KeySpec = "HMAC_512"
)

// SigningAlgorithm represents a signing algorithm spec.
type SigningAlgorithm string

// Signing algorithms.
const (
	SigningAlgorithmRSASSAPSSSha256      SigningAlgorithm = "RSASSA_PSS_SHA_256"
	SigningAlgorithmRSASSAPSSSha384      SigningAlgorithm = "RSASSA_PSS_SHA_384"
	SigningAlgorithmRSASSAPSSSha512      SigningAlgorithm = "RSASSA_PSS_SHA_512"
	SigningAlgorithmRSASSAPKCS1V15Sha256 SigningAlgorithm = "RSASSA_PKCS1_V1_5_SHA_256"
	SigningAlgorithmRSASSAPKCS1V15Sha384 SigningAlgorithm = "RSASSA_PKCS1_V1_5_SHA_384"
	SigningAlgorithmRSASSAPKCS1V15Sha512 SigningAlgorithm = "RSASSA_PKCS1_V1_5_SHA_512"
	SigningAlgorithmECDSASha256          SigningAlgorithm = "ECDSA_SHA_256"
	SigningAlgorithmECDSASha384          SigningAlgorithm = "ECDSA_SHA_384"
	SigningAlgorithmECDSASha512          SigningAlgorithm = "ECDSA_SHA_512"
)

// EncryptionAlgorithm represents an encryption algorithm spec.
type EncryptionAlgorithm string

// Encryption algorithms.
const (
	EncryptionAlgorithmSymmetricDefault EncryptionAlgorithm = "SYMMETRIC_DEFAULT"
	EncryptionAlgorithmRSAESOAEPSha1    EncryptionAlgorithm = "RSAES_OAEP_SHA_1"
	EncryptionAlgorithmRSAESOAEPSha256  EncryptionAlgorithm = "RSAES_OAEP_SHA_256"
	EncryptionAlgorithmSM2PKE           EncryptionAlgorithm = "SM2PKE"
)

// MessageType represents whether a Sign/Verify message is RAW or a DIGEST.
type MessageType string

// Message types.
const (
	MessageTypeRaw        MessageType = "RAW"
	MessageTypeDigest     MessageType = "DIGEST"
	MessageTypeExternalMu MessageType = "EXTERNAL_MU"
	MessageTypePreHash    MessageType = "PRE_HASH"
)

// KeyManager represents who manages the key material.
type KeyManager string

// Key managers.
const (
	KeyManagerAWS      KeyManager = "AWS"
	KeyManagerCustomer KeyManager = "CUSTOMER"
)

// Key represents a KMS key.
type Key struct {
	KeyID                 string
	Arn                   string
	Description           string
	KeyState              KeyState
	KeyUsage              KeyUsage
	KeySpec               KeySpec
	KeyManager            KeyManager
	CreationDate          time.Time
	Enabled               bool
	DeletionDate          *time.Time
	ValidTo               *time.Time
	Origin                string
	ExpirationModel       string
	MultiRegion           bool
	MultiRegionConfig     *MultiRegionConfig
	PendingDeletionWindow int32
	Tags                  map[string]string
	Policy                string // IAM key policy document
	// RotationEnabled reports whether automatic key rotation is on.
	RotationEnabled bool
	// RotationPeriodInDays is the rotation interval; zero while rotation is off.
	RotationPeriodInDays int32
	// NextRotationDate is when the next rotation is due; nil while rotation is off.
	NextRotationDate *time.Time
	// Grants are the grants issued on this key. They live and persist with the
	// key and outlive the key being disabled or scheduled for deletion.
	Grants []*Grant
	// Materials are the key materials of a symmetric encryption key in the
	// order they were added: the first material, each rotation and, last, any
	// material pending rotation. It is empty for other key specs.
	Materials []*KeyMaterialRecord
	// ImportedKeyMaterialID identifies the key material first imported into an
	// asymmetric or HMAC EXTERNAL key. It outlives DeleteImportedKeyMaterial and
	// material expiry because only the same material may be imported again.
	ImportedKeyMaterialID string
	// KeyMaterialDescription is read only to migrate state saved before
	// Materials existed; the description now lives in the KeyMaterialRecord.
	KeyMaterialDescription string
	// KeyMaterial is the HMAC key of an HMAC key. A symmetric encryption key
	// keeps its AES keys in Materials; state saved before that is migrated on load.
	KeyMaterial []byte
	// AsymmetricKey holds the PKCS#8 DER-encoded private key for asymmetric
	// (RSA/ECC) keys used by Sign/Verify/GetPublicKey. Nil for symmetric keys.
	AsymmetricKey []byte
}

// Key material states of the RotationsListEntry API reference.
const (
	keyMaterialStateCurrent         = "CURRENT"
	keyMaterialStateNonCurrent      = "NON_CURRENT"
	keyMaterialStatePendingRotation = "PENDING_ROTATION"
)

// Import states of the RotationsListEntry API reference.
const (
	importStateImported      = "IMPORTED"
	importStatePendingImport = "PENDING_IMPORT"
)

// Rotation types of the RotationsListEntry API reference.
const (
	rotationTypeOnDemand  = "ON_DEMAND"
	rotationTypeAutomatic = "AUTOMATIC"
)

// KeyMaterialRecord is one key material of a symmetric encryption key. The
// first material and every material added by a rotation stay on the key for
// good so that ciphertexts sealed under them can still be opened.
type KeyMaterialRecord struct {
	// ID is the key material ID, derived from the key ID and the material.
	ID string
	// Material is the AES-256 key. It is nil while an EXTERNAL key's material is
	// deleted or expired, which is when the record reports an ImportState of
	// PENDING_IMPORT.
	Material []byte
	// State is CURRENT, NON_CURRENT or PENDING_ROTATION.
	State string
	// Description is the KeyMaterialDescription given at import.
	Description string
	// ExpirationModel and ValidTo are those of the current import; both are
	// unset while the material is not imported.
	ExpirationModel string
	ValidTo         *time.Time
	// RotationDate and RotationType are unset for the first material and for
	// material pending rotation.
	RotationDate *time.Time
	RotationType string
}

// imported reports whether the record currently holds its material.
func (r *KeyMaterialRecord) imported() bool {
	return len(r.Material) > 0
}

// clone returns a copy that does not share mutable state with r.
func (r *KeyMaterialRecord) clone() *KeyMaterialRecord {
	c := *r

	if r.ValidTo != nil {
		validTo := *r.ValidTo
		c.ValidTo = &validTo
	}

	if r.RotationDate != nil {
		rotationDate := *r.RotationDate
		c.RotationDate = &rotationDate
	}

	return &c
}

// RotationStatus is the automatic rotation state of a key.
type RotationStatus struct {
	KeyID            string
	Enabled          bool
	PeriodInDays     int32
	NextRotationDate *time.Time
}

// MultiRegionConfig represents multi-region key configuration.
type MultiRegionConfig struct {
	MultiRegionKeyType string
	PrimaryKey         *MultiRegionKey
	ReplicaKeys        []MultiRegionKey
}

// MultiRegionKey represents a multi-region key.
type MultiRegionKey struct {
	Arn    string
	Region string
}

// Alias represents a KMS key alias.
type Alias struct {
	AliasName       string
	AliasArn        string
	TargetKeyID     string
	CreationDate    time.Time
	LastUpdatedDate time.Time
}

// CreateKeyRequest is the request for CreateKey.
type CreateKeyRequest struct {
	Description string `json:"Description,omitempty"`
	KeyUsage    string `json:"KeyUsage,omitempty"`
	KeySpec     string `json:"KeySpec,omitempty"`
	// CustomerMasterKeySpec is the deprecated name of KeySpec.
	CustomerMasterKeySpec string `json:"CustomerMasterKeySpec,omitempty"`
	Origin                string `json:"Origin,omitempty"`
	CustomKeyStoreID      string `json:"CustomKeyStoreId,omitempty"`
	BypassPolicyLockout   bool   `json:"BypassPolicyLockoutSafetyCheck,omitempty"`
	Policy                string `json:"Policy,omitempty"`
	Tags                  []Tag  `json:"Tags,omitempty"`
	MultiRegion           bool   `json:"MultiRegion,omitempty"`
	XksKeyID              string `json:"XksKeyId,omitempty"`
}

// Tag represents a tag.
type Tag struct {
	TagKey   string `json:"TagKey"`
	TagValue string `json:"TagValue"`
}

// CreateKeyResponse is the response for CreateKey.
type CreateKeyResponse struct {
	KeyMetadata *KeyMetadata `json:"KeyMetadata"`
}

// KeyMetadata represents key metadata in API responses.
type KeyMetadata struct {
	AWSAccountID      string   `json:"AWSAccountId,omitempty"`
	KeyID             string   `json:"KeyId"`
	Arn               string   `json:"Arn"`
	CreationDate      float64  `json:"CreationDate"`
	Enabled           bool     `json:"Enabled"`
	Description       string   `json:"Description,omitempty"`
	KeyUsage          string   `json:"KeyUsage,omitempty"`
	KeyState          string   `json:"KeyState"`
	DeletionDate      *float64 `json:"DeletionDate,omitempty"`
	ValidTo           *float64 `json:"ValidTo,omitempty"`
	Origin            string   `json:"Origin,omitempty"`
	CustomKeyStoreID  string   `json:"CustomKeyStoreId,omitempty"`
	CloudHsmClusterID string   `json:"CloudHsmClusterId,omitempty"`
	ExpirationModel   string   `json:"ExpirationModel,omitempty"`
	// CurrentKeyMaterialID is set once key material has been imported into a
	// symmetric encryption key.
	CurrentKeyMaterialID string `json:"CurrentKeyMaterialId,omitempty"`
	KeyManager           string `json:"KeyManager,omitempty"`
	KeySpec              string `json:"KeySpec,omitempty"`
	// CustomerMasterKeySpec is the deprecated alias of KeySpec. AWS still returns
	// it, and terraform-provider-aws v5 reads it into customer_master_key_spec.
	CustomerMasterKeySpec  string             `json:"CustomerMasterKeySpec,omitempty"`
	EncryptionAlgorithms   []string           `json:"EncryptionAlgorithms,omitempty"`
	SigningAlgorithms      []string           `json:"SigningAlgorithms,omitempty"`
	MultiRegion            bool               `json:"MultiRegion"`
	MultiRegionConfig      *MultiRegionOutput `json:"MultiRegionConfiguration,omitempty"`
	PendingDeletionWindow  *int32             `json:"PendingDeletionWindowInDays,omitempty"`
	MacAlgorithms          []string           `json:"MacAlgorithms,omitempty"`
	KeyAgreementAlgorithms []string           `json:"KeyAgreementAlgorithms,omitempty"`
	XksKeyConfig           *XksKeyConfigType  `json:"XksKeyConfiguration,omitempty"`
}

// MultiRegionOutput represents multi-region config in response.
type MultiRegionOutput struct {
	MultiRegionKeyType string               `json:"MultiRegionKeyType,omitempty"`
	PrimaryKey         *MultiRegionKeyInfo  `json:"PrimaryKey,omitempty"`
	ReplicaKeys        []MultiRegionKeyInfo `json:"ReplicaKeys"`
}

// MultiRegionKeyInfo represents multi-region key info.
type MultiRegionKeyInfo struct {
	Arn    string `json:"Arn,omitempty"`
	Region string `json:"Region,omitempty"`
}

// XksKeyConfigType represents XKS key configuration.
type XksKeyConfigType struct {
	ID string `json:"Id,omitempty"`
}

// DescribeKeyRequest is the request for DescribeKey.
type DescribeKeyRequest struct {
	KeyID       string   `json:"KeyId"`
	GrantTokens []string `json:"GrantTokens,omitempty"`
}

// DescribeKeyResponse is the response for DescribeKey.
type DescribeKeyResponse struct {
	KeyMetadata *KeyMetadata `json:"KeyMetadata"`
}

// ListKeysRequest is the request for ListKeys.
type ListKeysRequest struct {
	Limit  *int32  `json:"Limit,omitempty"`
	Marker *string `json:"Marker,omitempty"`
}

// ListKeysResponse is the response for ListKeys.
type ListKeysResponse struct {
	Keys       []KeyListEntry `json:"Keys"`
	NextMarker string         `json:"NextMarker,omitempty"`
	Truncated  bool           `json:"Truncated"`
}

// KeyListEntry represents a key in list response.
type KeyListEntry struct {
	KeyID  string `json:"KeyId"`
	KeyArn string `json:"KeyArn"`
}

// EnableKeyRequest is the request for EnableKey.
type EnableKeyRequest struct {
	KeyID string `json:"KeyId"`
}

// EnableKeyResponse is the response for EnableKey.
type EnableKeyResponse struct{}

// DisableKeyRequest is the request for DisableKey.
type DisableKeyRequest struct {
	KeyID string `json:"KeyId"`
}

// DisableKeyResponse is the response for DisableKey.
type DisableKeyResponse struct{}

// ScheduleKeyDeletionRequest is the request for ScheduleKeyDeletion.
// PendingWindowInDays is a pointer so an explicit 0 can be rejected.
type ScheduleKeyDeletionRequest struct {
	KeyID               string `json:"KeyId"`
	PendingWindowInDays *int32 `json:"PendingWindowInDays,omitempty"`
}

// ScheduleKeyDeletionResponse is the response for ScheduleKeyDeletion.
type ScheduleKeyDeletionResponse struct {
	KeyID               string  `json:"KeyId"`
	DeletionDate        float64 `json:"DeletionDate"`
	KeyState            string  `json:"KeyState"`
	PendingWindowInDays int32   `json:"PendingWindowInDays,omitempty"`
}

// CancelKeyDeletionRequest is the request for CancelKeyDeletion.
type CancelKeyDeletionRequest struct {
	KeyID string `json:"KeyId"`
}

// CancelKeyDeletionResponse is the response for CancelKeyDeletion.
type CancelKeyDeletionResponse struct {
	KeyID string `json:"KeyId"`
}

// EncryptRequest is the request for Encrypt.
type EncryptRequest struct {
	KeyID               string            `json:"KeyId"`
	Plaintext           []byte            `json:"Plaintext"`
	EncryptionContext   map[string]string `json:"EncryptionContext,omitempty"`
	GrantTokens         []string          `json:"GrantTokens,omitempty"`
	EncryptionAlgorithm string            `json:"EncryptionAlgorithm,omitempty"`
	DryRun              bool              `json:"DryRun,omitempty"`
}

// EncryptResponse is the response for Encrypt.
type EncryptResponse struct {
	CiphertextBlob      []byte `json:"CiphertextBlob"`
	KeyID               string `json:"KeyId"`
	EncryptionAlgorithm string `json:"EncryptionAlgorithm,omitempty"`
}

// DecryptRequest is the request for Decrypt.
type DecryptRequest struct {
	CiphertextBlob      []byte            `json:"CiphertextBlob"`
	EncryptionContext   map[string]string `json:"EncryptionContext,omitempty"`
	GrantTokens         []string          `json:"GrantTokens,omitempty"`
	KeyID               string            `json:"KeyId,omitempty"`
	EncryptionAlgorithm string            `json:"EncryptionAlgorithm,omitempty"`
	Recipient           *RecipientInfo    `json:"Recipient,omitempty"`
	DryRun              bool              `json:"DryRun,omitempty"`
	DryRunModifiers     []string          `json:"DryRunModifiers,omitempty"`
}

// RecipientInfo represents recipient info.
type RecipientInfo struct {
	KeyEncryptionAlgorithm string `json:"KeyEncryptionAlgorithm,omitempty"`
	AttestationDocument    []byte `json:"AttestationDocument,omitempty"`
}

// DecryptResponse is the response for Decrypt.
type DecryptResponse struct {
	KeyID                  string `json:"KeyId"`
	Plaintext              []byte `json:"Plaintext,omitempty"`
	EncryptionAlgorithm    string `json:"EncryptionAlgorithm,omitempty"`
	CiphertextForRecipient []byte `json:"CiphertextForRecipient,omitempty"`
}

// GenerateDataKeyRequest is the request for GenerateDataKey.
// NumberOfBytes is a pointer so an explicit 0 can be rejected.
type GenerateDataKeyRequest struct {
	KeyID             string            `json:"KeyId"`
	KeySpec           string            `json:"KeySpec,omitempty"`
	NumberOfBytes     *int32            `json:"NumberOfBytes,omitempty"`
	EncryptionContext map[string]string `json:"EncryptionContext,omitempty"`
	GrantTokens       []string          `json:"GrantTokens,omitempty"`
	Recipient         *RecipientInfo    `json:"Recipient,omitempty"`
	DryRun            bool              `json:"DryRun,omitempty"`
}

// GenerateDataKeyResponse is the response for GenerateDataKey.
type GenerateDataKeyResponse struct {
	CiphertextBlob         []byte `json:"CiphertextBlob"`
	Plaintext              []byte `json:"Plaintext,omitempty"`
	KeyID                  string `json:"KeyId"`
	CiphertextForRecipient []byte `json:"CiphertextForRecipient,omitempty"`
}

// CreateAliasRequest is the request for CreateAlias.
type CreateAliasRequest struct {
	AliasName   string `json:"AliasName"`
	TargetKeyID string `json:"TargetKeyId"`
}

// CreateAliasResponse is the response for CreateAlias.
type CreateAliasResponse struct{}

// DeleteAliasRequest is the request for DeleteAlias.
type DeleteAliasRequest struct {
	AliasName string `json:"AliasName"`
}

// DeleteAliasResponse is the response for DeleteAlias.
type DeleteAliasResponse struct{}

// ListAliasesRequest is the request for ListAliases.
type ListAliasesRequest struct {
	KeyID  string  `json:"KeyId,omitempty"`
	Limit  *int32  `json:"Limit,omitempty"`
	Marker *string `json:"Marker,omitempty"`
}

// ListAliasesResponse is the response for ListAliases.
type ListAliasesResponse struct {
	Aliases    []AliasListEntry `json:"Aliases"`
	NextMarker string           `json:"NextMarker,omitempty"`
	Truncated  bool             `json:"Truncated"`
}

// AliasListEntry represents an alias in list response.
type AliasListEntry struct {
	AliasName       string  `json:"AliasName"`
	AliasArn        string  `json:"AliasArn"`
	TargetKeyID     string  `json:"TargetKeyId,omitempty"`
	CreationDate    float64 `json:"CreationDate,omitempty"`
	LastUpdatedDate float64 `json:"LastUpdatedDate,omitempty"`
}

// ServiceError represents a KMS service error.
type ServiceError = service.CodedError

// GetKeyPolicyRequest is the request for GetKeyPolicy.
type GetKeyPolicyRequest struct {
	KeyID      string `json:"KeyId"`
	PolicyName string `json:"PolicyName,omitempty"`
}

// GetKeyPolicyResponse is the response for GetKeyPolicy.
type GetKeyPolicyResponse struct {
	Policy     string `json:"Policy"`
	PolicyName string `json:"PolicyName"`
}

// PutKeyPolicyRequest is the request for PutKeyPolicy.
type PutKeyPolicyRequest struct {
	KeyID                          string `json:"KeyId"`
	Policy                         string `json:"Policy"`
	PolicyName                     string `json:"PolicyName,omitempty"`
	BypassPolicyLockoutSafetyCheck bool   `json:"BypassPolicyLockoutSafetyCheck,omitempty"`
}

// PutKeyPolicyResponse is the response for PutKeyPolicy.
type PutKeyPolicyResponse struct{}

// ListKeyPoliciesRequest is the request for ListKeyPolicies.
type ListKeyPoliciesRequest struct {
	KeyID  string `json:"KeyId"`
	Limit  int32  `json:"Limit,omitempty"`
	Marker string `json:"Marker,omitempty"`
}

// ListKeyPoliciesResponse is the response for ListKeyPolicies.
type ListKeyPoliciesResponse struct {
	PolicyNames []string `json:"PolicyNames"`
	NextMarker  string   `json:"NextMarker,omitempty"`
	Truncated   bool     `json:"Truncated"`
}

// ListResourceTagsRequest is the request for ListResourceTags.
type ListResourceTagsRequest struct {
	KeyID  string  `json:"KeyId"`
	Limit  *int32  `json:"Limit,omitempty"`
	Marker *string `json:"Marker,omitempty"`
}

// ListResourceTagsResponse is the response for ListResourceTags.
// The Tags field must be present even when empty so terraform-provider-aws
// can parse it.
type ListResourceTagsResponse struct {
	Tags       []Tag  `json:"Tags"`
	NextMarker string `json:"NextMarker,omitempty"`
	Truncated  bool   `json:"Truncated"`
}

// TagResourceRequest is the request for TagResource.
type TagResourceRequest struct {
	KeyID string `json:"KeyId"`
	Tags  []Tag  `json:"Tags"`
}

// TagResourceResponse is the response for TagResource.
type TagResourceResponse struct{}

// UntagResourceRequest is the request for UntagResource.
type UntagResourceRequest struct {
	KeyID   string   `json:"KeyId"`
	TagKeys []string `json:"TagKeys"`
}

// UntagResourceResponse is the response for UntagResource.
type UntagResourceResponse struct{}

// GetKeyRotationStatusRequest is the request for GetKeyRotationStatus.
type GetKeyRotationStatusRequest struct {
	KeyID string `json:"KeyId"`
}

// GetKeyRotationStatusResponse is the response for GetKeyRotationStatus.
// RotationPeriodInDays and NextRotationDate are present only while rotation is on.
type GetKeyRotationStatusResponse struct {
	KeyID                string   `json:"KeyId"`
	KeyRotationEnabled   bool     `json:"KeyRotationEnabled"`
	RotationPeriodInDays *int32   `json:"RotationPeriodInDays,omitempty"`
	NextRotationDate     *float64 `json:"NextRotationDate,omitempty"`
}

// EnableKeyRotationRequest is the request for EnableKeyRotation.
type EnableKeyRotationRequest struct {
	KeyID                string `json:"KeyId"`
	RotationPeriodInDays *int32 `json:"RotationPeriodInDays,omitempty"`
}

// EnableKeyRotationResponse is the response for EnableKeyRotation.
type EnableKeyRotationResponse struct{}

// DisableKeyRotationRequest is the request for DisableKeyRotation.
type DisableKeyRotationRequest struct {
	KeyID string `json:"KeyId"`
}

// DisableKeyRotationResponse is the response for DisableKeyRotation.
type DisableKeyRotationResponse struct{}

// GenerateDataKeyWithoutPlaintextRequest is the request for GenerateDataKeyWithoutPlaintext.
// NumberOfBytes is a pointer so an explicit 0 can be rejected.
type GenerateDataKeyWithoutPlaintextRequest struct {
	KeyID             string            `json:"KeyId"`
	KeySpec           string            `json:"KeySpec,omitempty"`
	NumberOfBytes     *int32            `json:"NumberOfBytes,omitempty"`
	EncryptionContext map[string]string `json:"EncryptionContext,omitempty"`
	GrantTokens       []string          `json:"GrantTokens,omitempty"`
	DryRun            bool              `json:"DryRun,omitempty"`
}

// GenerateDataKeyWithoutPlaintextResponse is the response for GenerateDataKeyWithoutPlaintext.
type GenerateDataKeyWithoutPlaintextResponse struct {
	CiphertextBlob []byte `json:"CiphertextBlob"`
	KeyID          string `json:"KeyId"`
}

// GenerateRandomRequest is the request for GenerateRandom.
type GenerateRandomRequest struct {
	NumberOfBytes    *int32         `json:"NumberOfBytes,omitempty"`
	CustomKeyStoreID string         `json:"CustomKeyStoreId,omitempty"`
	Recipient        *RecipientInfo `json:"Recipient,omitempty"`
}

// GenerateRandomResponse is the response for GenerateRandom.
type GenerateRandomResponse struct {
	Plaintext []byte `json:"Plaintext"`
}

// UpdateKeyDescriptionRequest is the request for UpdateKeyDescription.
// Description is a pointer because an empty string is valid and clears it.
type UpdateKeyDescriptionRequest struct {
	KeyID       string  `json:"KeyId"`
	Description *string `json:"Description"`
}

// UpdateKeyDescriptionResponse is the response for UpdateKeyDescription.
type UpdateKeyDescriptionResponse struct{}

// UpdateAliasRequest is the request for UpdateAlias.
type UpdateAliasRequest struct {
	AliasName   string `json:"AliasName"`
	TargetKeyID string `json:"TargetKeyId"`
}

// UpdateAliasResponse is the response for UpdateAlias.
type UpdateAliasResponse struct{}

// ReEncryptRequest is the request for ReEncrypt.
type ReEncryptRequest struct {
	CiphertextBlob                 []byte            `json:"CiphertextBlob"`
	SourceEncryptionContext        map[string]string `json:"SourceEncryptionContext,omitempty"`
	SourceKeyID                    string            `json:"SourceKeyId,omitempty"`
	DestinationKeyID               string            `json:"DestinationKeyId"`
	DestinationEncryptionContext   map[string]string `json:"DestinationEncryptionContext,omitempty"`
	SourceEncryptionAlgorithm      string            `json:"SourceEncryptionAlgorithm,omitempty"`
	DestinationEncryptionAlgorithm string            `json:"DestinationEncryptionAlgorithm,omitempty"`
	GrantTokens                    []string          `json:"GrantTokens,omitempty"`
	DryRun                         bool              `json:"DryRun,omitempty"`
	DryRunModifiers                []string          `json:"DryRunModifiers,omitempty"`
}

// ReEncryptResponse is the response for ReEncrypt.
type ReEncryptResponse struct {
	CiphertextBlob                 []byte `json:"CiphertextBlob"`
	SourceKeyID                    string `json:"SourceKeyId"`
	KeyID                          string `json:"KeyId"`
	SourceEncryptionAlgorithm      string `json:"SourceEncryptionAlgorithm,omitempty"`
	DestinationEncryptionAlgorithm string `json:"DestinationEncryptionAlgorithm,omitempty"`
}

// SignRequest is the request for Sign.
type SignRequest struct {
	KeyID            string   `json:"KeyId"`
	Message          []byte   `json:"Message"`
	MessageType      string   `json:"MessageType,omitempty"`
	SigningAlgorithm string   `json:"SigningAlgorithm"`
	GrantTokens      []string `json:"GrantTokens,omitempty"`
	DryRun           bool     `json:"DryRun,omitempty"`
}

// SignResponse is the response for Sign.
type SignResponse struct {
	KeyID            string `json:"KeyId"`
	Signature        []byte `json:"Signature"`
	SigningAlgorithm string `json:"SigningAlgorithm"`
}

// VerifyRequest is the request for Verify.
type VerifyRequest struct {
	KeyID            string   `json:"KeyId"`
	Message          []byte   `json:"Message"`
	Signature        []byte   `json:"Signature"`
	MessageType      string   `json:"MessageType,omitempty"`
	SigningAlgorithm string   `json:"SigningAlgorithm"`
	GrantTokens      []string `json:"GrantTokens,omitempty"`
	DryRun           bool     `json:"DryRun,omitempty"`
}

// VerifyResponse is the response for Verify.
type VerifyResponse struct {
	KeyID            string `json:"KeyId"`
	SignatureValid   bool   `json:"SignatureValid"`
	SigningAlgorithm string `json:"SigningAlgorithm"`
}

// GenerateDataKeyPairRequest is the request for GenerateDataKeyPair and
// GenerateDataKeyPairWithoutPlaintext.
type GenerateDataKeyPairRequest struct {
	KeyID             string            `json:"KeyId"`
	KeyPairSpec       string            `json:"KeyPairSpec"`
	EncryptionContext map[string]string `json:"EncryptionContext,omitempty"`
	GrantTokens       []string          `json:"GrantTokens,omitempty"`
	Recipient         *RecipientInfo    `json:"Recipient,omitempty"`
	DryRun            bool              `json:"DryRun,omitempty"`
}

// GenerateDataKeyPairResponse is the response for GenerateDataKeyPair and, with
// no PrivateKeyPlaintext, for GenerateDataKeyPairWithoutPlaintext.
type GenerateDataKeyPairResponse struct {
	KeyID                    string `json:"KeyId"`
	KeyMaterialID            string `json:"KeyMaterialId"`
	KeyPairSpec              string `json:"KeyPairSpec"`
	PublicKey                []byte `json:"PublicKey"`
	PrivateKeyPlaintext      []byte `json:"PrivateKeyPlaintext,omitempty"`
	PrivateKeyCiphertextBlob []byte `json:"PrivateKeyCiphertextBlob"`
}

// GenerateMacRequest is the request for GenerateMac.
type GenerateMacRequest struct {
	KeyID        string   `json:"KeyId"`
	Message      []byte   `json:"Message"`
	MacAlgorithm string   `json:"MacAlgorithm"`
	GrantTokens  []string `json:"GrantTokens,omitempty"`
	DryRun       bool     `json:"DryRun,omitempty"`
}

// GenerateMacResponse is the response for GenerateMac.
type GenerateMacResponse struct {
	KeyID        string `json:"KeyId"`
	Mac          []byte `json:"Mac"`
	MacAlgorithm string `json:"MacAlgorithm"`
}

// VerifyMacRequest is the request for VerifyMac.
type VerifyMacRequest struct {
	KeyID        string   `json:"KeyId"`
	Message      []byte   `json:"Message"`
	Mac          []byte   `json:"Mac"`
	MacAlgorithm string   `json:"MacAlgorithm"`
	GrantTokens  []string `json:"GrantTokens,omitempty"`
	DryRun       bool     `json:"DryRun,omitempty"`
}

// VerifyMacResponse is the response for VerifyMac.
type VerifyMacResponse struct {
	KeyID        string `json:"KeyId"`
	MacValid     bool   `json:"MacValid"`
	MacAlgorithm string `json:"MacAlgorithm"`
}

// GetPublicKeyRequest is the request for GetPublicKey.
type GetPublicKeyRequest struct {
	KeyID       string   `json:"KeyId"`
	GrantTokens []string `json:"GrantTokens,omitempty"`
}

// GetPublicKeyResponse is the response for GetPublicKey.
type GetPublicKeyResponse struct {
	KeyID                  string   `json:"KeyId"`
	PublicKey              []byte   `json:"PublicKey"`
	CustomerMasterKeySpec  string   `json:"CustomerMasterKeySpec,omitempty"`
	KeySpec                string   `json:"KeySpec,omitempty"`
	KeyUsage               string   `json:"KeyUsage,omitempty"`
	EncryptionAlgorithms   []string `json:"EncryptionAlgorithms,omitempty"`
	SigningAlgorithms      []string `json:"SigningAlgorithms,omitempty"`
	KeyAgreementAlgorithms []string `json:"KeyAgreementAlgorithms,omitempty"`
}

// DeriveSharedSecretRequest is the request for DeriveSharedSecret.
type DeriveSharedSecretRequest struct {
	KeyID                 string         `json:"KeyId"`
	KeyAgreementAlgorithm string         `json:"KeyAgreementAlgorithm"`
	PublicKey             []byte         `json:"PublicKey"`
	GrantTokens           []string       `json:"GrantTokens,omitempty"`
	Recipient             *RecipientInfo `json:"Recipient,omitempty"`
	DryRun                bool           `json:"DryRun,omitempty"`
}

// DeriveSharedSecretResponse is the response for DeriveSharedSecret.
type DeriveSharedSecretResponse struct {
	KeyID                 string `json:"KeyId"`
	SharedSecret          []byte `json:"SharedSecret"`
	KeyAgreementAlgorithm string `json:"KeyAgreementAlgorithm"`
	KeyOrigin             string `json:"KeyOrigin"`
}

// Grant is a grant on a KMS key. It is persisted with the key it applies to.
type Grant struct {
	GrantID string
	// KeyID is the ID of the key the grant applies to, never an alias or ARN.
	KeyID string
	// KeyArn is what grant listings report as the entry's KeyId.
	KeyArn string
	// IssuingAccount is the ARN of the account that issued the grant.
	IssuingAccount string
	// Name is empty when the grant was created without one.
	Name         string
	CreationDate time.Time
	// GranteePrincipal and GranteeServicePrincipal are mutually exclusive, as
	// are RetiringPrincipal and RetiringServicePrincipal. Empty means unset.
	GranteePrincipal         string
	GranteeServicePrincipal  string
	RetiringPrincipal        string
	RetiringServicePrincipal string
	// Operations are the permitted operations, de-duplicated and in the order
	// the GrantOperation enum declares them.
	Operations  []string
	Constraints *GrantConstraints
}

// GrantConstraints restricts the permissions in a grant to requests that
// carry a matching encryption context or originate from a source ARN.
type GrantConstraints struct {
	EncryptionContextEquals map[string]string `json:"EncryptionContextEquals,omitempty"`
	EncryptionContextSubset map[string]string `json:"EncryptionContextSubset,omitempty"`
	SourceArn               string            `json:"SourceArn,omitempty"`
}

// CreateGrantRequest is the request for CreateGrant. The optional strings are
// pointers so an explicit empty value fails the length constraint instead of
// reading as omitted.
type CreateGrantRequest struct {
	KeyID                    string            `json:"KeyId"`
	GranteePrincipal         *string           `json:"GranteePrincipal,omitempty"`
	GranteeServicePrincipal  *string           `json:"GranteeServicePrincipal,omitempty"`
	RetiringPrincipal        *string           `json:"RetiringPrincipal,omitempty"`
	RetiringServicePrincipal *string           `json:"RetiringServicePrincipal,omitempty"`
	Operations               []string          `json:"Operations"`
	Constraints              *GrantConstraints `json:"Constraints,omitempty"`
	GrantTokens              []string          `json:"GrantTokens,omitempty"`
	Name                     *string           `json:"Name,omitempty"`
	DryRun                   *bool             `json:"DryRun,omitempty"`
}

// CreateGrantResponse is the response for CreateGrant.
type CreateGrantResponse struct {
	GrantToken string `json:"GrantToken"`
	GrantID    string `json:"GrantId"`
	KeyOrigin  string `json:"KeyOrigin,omitempty"`
}

// GrantListEntry is a grant in a ListGrants or ListRetirableGrants response.
// Name is always present: the empty string for a grant created without one.
type GrantListEntry struct {
	KeyID                    string            `json:"KeyId"`
	GrantID                  string            `json:"GrantId"`
	Name                     string            `json:"Name"`
	CreationDate             float64           `json:"CreationDate"`
	GranteePrincipal         string            `json:"GranteePrincipal,omitempty"`
	RetiringPrincipal        string            `json:"RetiringPrincipal,omitempty"`
	IssuingAccount           string            `json:"IssuingAccount"`
	Operations               []string          `json:"Operations"`
	Constraints              *GrantConstraints `json:"Constraints,omitempty"`
	GranteeServicePrincipal  string            `json:"GranteeServicePrincipal,omitempty"`
	RetiringServicePrincipal string            `json:"RetiringServicePrincipal,omitempty"`
}

// ListGrantsRequest is the request for ListGrants.
type ListGrantsRequest struct {
	KeyID                   string  `json:"KeyId"`
	Limit                   *int32  `json:"Limit,omitempty"`
	Marker                  *string `json:"Marker,omitempty"`
	GrantID                 *string `json:"GrantId,omitempty"`
	GranteePrincipal        *string `json:"GranteePrincipal,omitempty"`
	GranteeServicePrincipal *string `json:"GranteeServicePrincipal,omitempty"`
}

// ListRetirableGrantsRequest is the request for ListRetirableGrants.
type ListRetirableGrantsRequest struct {
	Limit                    *int32  `json:"Limit,omitempty"`
	Marker                   *string `json:"Marker,omitempty"`
	RetiringPrincipal        *string `json:"RetiringPrincipal,omitempty"`
	RetiringServicePrincipal *string `json:"RetiringServicePrincipal,omitempty"`
}

// ListGrantsResponse is the response for ListGrants and ListRetirableGrants.
// GrantCount is the number of grants in this page.
type ListGrantsResponse struct {
	Grants     []GrantListEntry `json:"Grants"`
	NextMarker string           `json:"NextMarker,omitempty"`
	Truncated  bool             `json:"Truncated"`
	GrantCount int              `json:"GrantCount"`
}

// RetireGrantRequest is the request for RetireGrant. It identifies the grant
// by GrantToken, or by KeyId together with GrantId.
type RetireGrantRequest struct {
	GrantToken *string `json:"GrantToken,omitempty"`
	KeyID      *string `json:"KeyId,omitempty"`
	GrantID    *string `json:"GrantId,omitempty"`
	DryRun     *bool   `json:"DryRun,omitempty"`
}

// RetireGrantResponse is the response for RetireGrant.
type RetireGrantResponse struct{}

// RevokeGrantRequest is the request for RevokeGrant.
type RevokeGrantRequest struct {
	KeyID   string `json:"KeyId"`
	GrantID string `json:"GrantId"`
	DryRun  *bool  `json:"DryRun,omitempty"`
}

// RevokeGrantResponse is the response for RevokeGrant.
type RevokeGrantResponse struct{}

// GetParametersForImportRequest is the request for GetParametersForImport.
type GetParametersForImportRequest struct {
	KeyID             string `json:"KeyId"`
	WrappingAlgorithm string `json:"WrappingAlgorithm"`
	WrappingKeySpec   string `json:"WrappingKeySpec"`
}

// GetParametersForImportResponse is the response for GetParametersForImport.
type GetParametersForImportResponse struct {
	KeyID             string  `json:"KeyId"`
	ImportToken       []byte  `json:"ImportToken"`
	PublicKey         []byte  `json:"PublicKey"`
	ParametersValidTo float64 `json:"ParametersValidTo"`
}

// ImportKeyMaterialRequest is the request for ImportKeyMaterial. ValidTo is an
// epoch timestamp in seconds.
type ImportKeyMaterialRequest struct {
	KeyID                  string   `json:"KeyId"`
	ImportToken            []byte   `json:"ImportToken"`
	EncryptedKeyMaterial   []byte   `json:"EncryptedKeyMaterial"`
	ExpirationModel        string   `json:"ExpirationModel,omitempty"`
	ValidTo                *float64 `json:"ValidTo,omitempty"`
	ImportType             string   `json:"ImportType,omitempty"`
	KeyMaterialDescription *string  `json:"KeyMaterialDescription,omitempty"`
	KeyMaterialID          string   `json:"KeyMaterialId,omitempty"`
}

// ImportKeyMaterialResponse is the response for ImportKeyMaterial.
type ImportKeyMaterialResponse struct {
	KeyID         string `json:"KeyId"`
	KeyMaterialID string `json:"KeyMaterialId"`
}

// DeleteImportedKeyMaterialRequest is the request for DeleteImportedKeyMaterial.
type DeleteImportedKeyMaterialRequest struct {
	KeyID         string `json:"KeyId"`
	KeyMaterialID string `json:"KeyMaterialId,omitempty"`
}

// DeleteImportedKeyMaterialResponse is the response for DeleteImportedKeyMaterial.
type DeleteImportedKeyMaterialResponse struct {
	KeyID         string `json:"KeyId"`
	KeyMaterialID string `json:"KeyMaterialId,omitempty"`
}

// RotateKeyOnDemandRequest is the request for RotateKeyOnDemand.
type RotateKeyOnDemandRequest struct {
	KeyID string `json:"KeyId"`
}

// RotateKeyOnDemandResponse is the response for RotateKeyOnDemand.
type RotateKeyOnDemandResponse struct {
	KeyID string `json:"KeyId"`
}

// ListKeyRotationsRequest is the request for ListKeyRotations.
type ListKeyRotationsRequest struct {
	KeyID              string  `json:"KeyId"`
	IncludeKeyMaterial string  `json:"IncludeKeyMaterial,omitempty"`
	Limit              *int32  `json:"Limit,omitempty"`
	Marker             *string `json:"Marker,omitempty"`
}

// ListKeyRotationsResponse is the response for ListKeyRotations.
type ListKeyRotationsResponse struct {
	Rotations  []RotationsListEntry `json:"Rotations"`
	NextMarker string               `json:"NextMarker,omitempty"`
	Truncated  bool                 `json:"Truncated"`
}

// RotationsListEntry is one key material in a ListKeyRotations response. The
// import members are present only for EXTERNAL keys.
type RotationsListEntry struct {
	KeyID                  string   `json:"KeyId"`
	KeyMaterialID          string   `json:"KeyMaterialId"`
	KeyMaterialState       string   `json:"KeyMaterialState"`
	ImportState            string   `json:"ImportState,omitempty"`
	ExpirationModel        string   `json:"ExpirationModel,omitempty"`
	ValidTo                *float64 `json:"ValidTo,omitempty"`
	KeyMaterialDescription string   `json:"KeyMaterialDescription,omitempty"`
	RotationDate           *float64 `json:"RotationDate,omitempty"`
	RotationType           string   `json:"RotationType,omitempty"`
}
