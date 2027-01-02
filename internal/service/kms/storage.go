package kms

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/sivchari/kumo/internal/service"
	"github.com/sivchari/kumo/internal/storage"
)

const defaultRegion = "us-east-1"

// Prefixes that tell the forms of a KeyId apart.
const (
	aliasNamePrefix = "alias/"
	arnPrefix       = "arn:"
)

// defaultKeyPolicyFormat is the AWS-default key policy returned for any key
// when no explicit policy has been set, with the root ARN of the account as its
// only verb. terraform-provider-aws hashes this for drift detection so it must
// be a stable JSON document with the standard AccountRootEnable statement.
const defaultKeyPolicyFormat = `{"Version":"2012-10-17","Id":"key-default-1","Statement":[{"Sid":"Enable IAM User Permissions","Effect":"Allow","Principal":{"AWS":"%s"},"Action":"kms:*","Resource":"*"}]}`

// partitionOf returns the ARN partition the region belongs to.
func partitionOf(region string) string {
	switch {
	case strings.HasPrefix(region, "cn-"):
		return "aws-cn"
	case strings.HasPrefix(region, "us-gov-"):
		return "aws-us-gov"
	default:
		return "aws"
	}
}

// Multi-Region key constants from the AWS KMS multi-Region keys documentation.
const (
	// multiRegionKeyIDPrefix starts the key ID of every multi-Region key.
	multiRegionKeyIDPrefix = "mrk-"
	// multiRegionKeyTypePrimary is the MultiRegionKeyType of a primary key.
	multiRegionKeyTypePrimary = "PRIMARY"
)

// Error codes.
const (
	errNotFound          = "NotFoundException"
	errInvalidKeyState   = "KMSInvalidStateException"
	errAlreadyExists     = "AlreadyExistsException"
	errInvalidAlias      = "InvalidAliasNameException"
	errDependencyTimeout = "DependencyTimeoutException"
	errInternal          = "KMSInternalException"
	errMalformedPolicy   = "MalformedPolicyDocumentException"
	errTag               = "TagException"
	errInvalidCiphertext = "InvalidCiphertextException"
	errIncorrectKey      = "IncorrectKeyException"
	errDisabled          = "DisabledException"
	errInvalidKeyUsage   = "InvalidKeyUsageException"
	errInvalidSignature  = "KMSInvalidSignatureException"
	errUnsupported       = "UnsupportedOperationException"
	errValidation        = "ValidationException"
	errAccessDenied      = "AccessDeniedException"
	errInvalidArn        = "InvalidArnException"
	errInvalidGrantID    = "InvalidGrantIdException"
	errInvalidGrantToken = "InvalidGrantTokenException"
	errInvalidMarker     = "InvalidMarkerException"
	errLimitExceeded     = "LimitExceededException"
	errDryRunOperation   = "DryRunOperationException"

	msgEncryptionFailed  = "Encryption failed"
	msgInvalidCiphertext = "Invalid ciphertext"
)

// Data key specs accepted by GenerateDataKey and GenerateDataKeyWithoutPlaintext.
const (
	dataKeySpecAES256 = "AES_256"
	dataKeySpecAES128 = "AES_128"
)

// Rotation limits from the AWS KMS EnableKeyRotation API reference.
const (
	minRotationPeriodInDays     int32 = 90
	maxRotationPeriodInDays     int32 = 2560
	defaultRotationPeriodInDays int32 = 365
)

// keyIDLength is the length of the key ID UUID embedded at the head of every
// ciphertext blob.
const keyIDLength = 36

// Key origins from the AWS KMS CreateKey API reference.
const (
	// originAWSKMS is the Origin of a key whose material KMS generated.
	originAWSKMS = "AWS_KMS"
	// originExternal is the Origin of a key whose material is imported.
	originExternal = "EXTERNAL"
)

// determineKeySize returns the size of the data key a request asks for by
// exactly one of a key spec and a number of bytes.
func determineKeySize(keySpec string, numberOfBytes int32) int32 {
	switch keySpec {
	case dataKeySpecAES256:
		return 32
	case dataKeySpecAES128:
		return 16
	default:
		return numberOfBytes
	}
}

// Storage defines the KMS storage interface.
type Storage interface {
	// Key operations.
	CreateKey(ctx context.Context, req *CreateKeyRequest) (*Key, error)
	GetKey(ctx context.Context, keyID string) (*Key, error)
	ListKeys(ctx context.Context, limit int32, marker string) ([]*Key, string, error)
	EnableKey(ctx context.Context, keyID string) error
	DisableKey(ctx context.Context, keyID string) error
	ScheduleKeyDeletion(ctx context.Context, keyID string, pendingWindowInDays int32) (*Key, error)
	CancelKeyDeletion(ctx context.Context, keyID string) (*Key, error)

	// Cryptographic operations.
	Encrypt(ctx context.Context, keyID string, plaintext []byte, encryptionContext map[string]string) ([]byte, error)
	Decrypt(ctx context.Context, ciphertextBlob []byte, encryptionContext map[string]string, keyID string) ([]byte, string, error)
	GenerateDataKey(ctx context.Context, keyID string, keySpec string, numberOfBytes int32, encryptionContext map[string]string) ([]byte, []byte, error)
	GenerateDataKeyWithoutPlaintext(ctx context.Context, keyID string, keySpec string, numberOfBytes int32, encryptionContext map[string]string) ([]byte, *Key, error)
	ReEncrypt(ctx context.Context, ciphertextBlob []byte, sourceKeyID, destinationKeyID string, sourceContext, destinationContext map[string]string) ([]byte, *Key, *Key, error)
	// EncryptWithKeyPair and DecryptWithKeyPair are Encrypt and Decrypt for an
	// RSA key and one of its OAEP algorithms.
	EncryptWithKeyPair(ctx context.Context, keyID string, plaintext []byte, algorithm string) ([]byte, *Key, error)
	DecryptWithKeyPair(ctx context.Context, keyID string, ciphertext []byte, algorithm string) ([]byte, *Key, error)

	// GenerateDataKeyPair returns a key pair whose private key is also sealed
	// under the key keyID names.
	GenerateDataKeyPair(ctx context.Context, keyID string, spec KeySpec, encryptionContext map[string]string, operation string) (*DataKeyPair, *Key, error)

	// DeriveSharedSecret returns the secret that a key agreement key shares
	// with the holder of a public key.
	DeriveSharedSecret(ctx context.Context, keyID string, peerPublicKey []byte) ([]byte, *Key, error)

	// HMAC operations.
	GenerateMac(ctx context.Context, keyID, algorithm string, message []byte) ([]byte, *Key, error)
	VerifyMac(ctx context.Context, keyID, algorithm string, message, mac []byte) (*Key, error)

	// Imported key material operations.
	GetParametersForImport(ctx context.Context, keyID, wrappingAlgorithm, wrappingKeySpec string) (*ImportParameters, error)
	ImportKeyMaterial(ctx context.Context, req *ImportKeyMaterialRequest) (*ImportedKeyMaterial, error)
	DeleteImportedKeyMaterial(ctx context.Context, keyID, keyMaterialID string) (*ImportedKeyMaterial, error)

	// Asymmetric operations.
	Sign(ctx context.Context, keyID string, message []byte, algorithm SigningAlgorithm, messageType MessageType) ([]byte, *Key, error)
	Verify(ctx context.Context, keyID string, message, signature []byte, algorithm SigningAlgorithm, messageType MessageType) (bool, *Key, error)
	GetPublicKey(ctx context.Context, keyID string) ([]byte, *Key, error)

	// Policy operations.
	GetKeyPolicy(ctx context.Context, keyID string) (string, error)
	PutKeyPolicy(ctx context.Context, keyID, policy string) error

	// Tag operations.
	ListResourceTags(ctx context.Context, keyID string) ([]Tag, error)
	TagResource(ctx context.Context, keyID string, tags []Tag) error
	UntagResource(ctx context.Context, keyID string, tagKeys []string) error

	// Rotation operations.
	GetKeyRotationStatus(ctx context.Context, keyID string) (*RotationStatus, error)
	EnableKeyRotation(ctx context.Context, keyID string, rotationPeriodInDays *int32) error
	DisableKeyRotation(ctx context.Context, keyID string) error
	// RotateKeyOnDemand rotates the key material of a symmetric encryption key
	// and returns the key.
	RotateKeyOnDemand(ctx context.Context, keyID string) (*Key, error)
	// ListKeyRotations lists the key materials of a symmetric encryption key; see
	// MemoryStorage.ListKeyRotations for the paging contract.
	ListKeyRotations(ctx context.Context, keyID string, includeAll bool, limit int, marker string) ([]RotationEntry, string, error)

	// Metadata operations.
	UpdateKeyDescription(ctx context.Context, keyID, description string) error

	// Alias operations.
	CreateAlias(ctx context.Context, aliasName, targetKeyID string) error
	DeleteAlias(ctx context.Context, aliasName string) error
	UpdateAlias(ctx context.Context, aliasName, targetKeyID string) error
	ListAliases(ctx context.Context, keyID string, limit int32, marker string) ([]*Alias, string, error)

	// Grant operations.
	// CreateGrant returns the grant and the Origin of the key it was created on.
	CreateGrant(ctx context.Context, keyID string, params *CreateGrantParams) (*Grant, string, error)
	ListGrants(ctx context.Context, keyID string, filter *ListGrantsFilter, page GrantPage) ([]*Grant, string, error)
	ListRetirableGrants(ctx context.Context, retiringPrincipal, retiringServicePrincipal string, page GrantPage) ([]*Grant, string, error)
	RetireGrant(ctx context.Context, params *RetireGrantParams) error
	RevokeGrant(ctx context.Context, keyID, grantID string, dryRun bool) error
	CheckGrantTokens(ctx context.Context, tokens []string) error
}

// Option is a configuration option for MemoryStorage.
type Option func(*MemoryStorage)

// WithDataDir enables persistent storage in the specified directory.
func WithDataDir(dir string) Option {
	return func(s *MemoryStorage) {
		s.dataDir = dir
	}
}

// Compile-time interface checks.
var (
	_ json.Marshaler   = (*MemoryStorage)(nil)
	_ json.Unmarshaler = (*MemoryStorage)(nil)
)

// MemoryStorage implements Storage with in-memory data.
type MemoryStorage struct {
	mu      sync.RWMutex      `json:"-"`
	Keys    map[string]*Key   `json:"keys"`    // keyID -> Key
	Aliases map[string]*Alias `json:"aliases"` // aliasName -> Alias
	// ImportTokens are the import tokens GetParametersForImport issued, by
	// hex-encoded token.
	ImportTokens map[string]*ImportToken `json:"importTokens"`
	region       string
	dataDir      string
	// expiry holds the timer that ends each expiring imported key material.
	// Guarded by mu.
	expiry map[expiryKey]*time.Timer
	// deletions holds the timer that removes each key pending deletion, by key
	// ID. Guarded by mu.
	deletions map[string]*time.Timer
	// rotations holds the timer that rotates each key with automatic rotation,
	// by key ID. Guarded by mu.
	rotations map[string]*time.Timer
}

// NewMemoryStorage creates a new in-memory storage.
func NewMemoryStorage(opts ...Option) *MemoryStorage {
	region := os.Getenv("AWS_DEFAULT_REGION")
	if region == "" {
		region = defaultRegion
	}

	s := &MemoryStorage{
		Keys:         make(map[string]*Key),
		Aliases:      make(map[string]*Alias),
		ImportTokens: make(map[string]*ImportToken),
		region:       region,
		expiry:       make(map[expiryKey]*time.Timer),
		deletions:    make(map[string]*time.Timer),
		rotations:    make(map[string]*time.Timer),
	}
	for _, o := range opts {
		o(s)
	}

	if s.dataDir != "" {
		_ = storage.Load(s.dataDir, "kms", s)
	}

	s.armLoadedDeletions()
	s.armLoadedExpiries()
	s.armLoadedRotations()

	return s
}

// accountRootARN returns the ARN of the root principal of the account.
func (s *MemoryStorage) accountRootARN() string {
	return fmt.Sprintf("arn:%s:iam::%s:root", partitionOf(s.region), service.AccountID())
}

// kmsARN returns the ARN of a KMS resource such as key/<id> or alias/<name>.
func (s *MemoryStorage) kmsARN(resource string) string {
	return fmt.Sprintf("arn:%s:kms:%s:%s:%s", partitionOf(s.region), s.region, service.AccountID(), resource)
}

// defaultKeyPolicy returns the default key policy for the configured account.
func (s *MemoryStorage) defaultKeyPolicy() string {
	return fmt.Sprintf(defaultKeyPolicyFormat, s.accountRootARN())
}

// MarshalJSON serializes the storage state to JSON.
func (s *MemoryStorage) MarshalJSON() ([]byte, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	type MemStorageAlias MemoryStorage

	data, err := json.Marshal(&struct{ *MemStorageAlias }{MemStorageAlias: (*MemStorageAlias)(s)})
	if err != nil {
		return nil, fmt.Errorf("failed to marshal: %w", err)
	}

	return data, nil
}

// UnmarshalJSON restores the storage state from JSON.
func (s *MemoryStorage) UnmarshalJSON(data []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	type MemStorageAlias MemoryStorage

	aux := &struct{ *MemStorageAlias }{MemStorageAlias: (*MemStorageAlias)(s)}

	if err := json.Unmarshal(data, aux); err != nil {
		return fmt.Errorf("failed to unmarshal: %w", err)
	}

	if s.Keys == nil {
		s.Keys = make(map[string]*Key)
	}

	if s.Aliases == nil {
		s.Aliases = make(map[string]*Alias)
	}

	if s.ImportTokens == nil {
		s.ImportTokens = make(map[string]*ImportToken)
	}

	// State saved before MultiRegionConfig existed holds multi-Region keys
	// without it, which crashes terraform-provider-aws on read.
	for _, key := range s.Keys {
		if key.MultiRegion && key.MultiRegionConfig == nil {
			key.MultiRegionConfig = newPrimaryMultiRegionConfig(key.Arn, s.region)
		}

		key.migrateMaterials()
	}

	return nil
}

// newPrimaryMultiRegionConfig returns the configuration of a multi-Region
// primary key that has no replicas yet.
func newPrimaryMultiRegionConfig(arn, region string) *MultiRegionConfig {
	return &MultiRegionConfig{
		MultiRegionKeyType: multiRegionKeyTypePrimary,
		PrimaryKey:         &MultiRegionKey{Arn: arn, Region: region},
		ReplicaKeys:        []MultiRegionKey{},
	}
}

// saveLocked persists the current state to disk while the caller holds the lock.
// It uses a type alias to avoid calling MarshalJSON (which would deadlock).
func (s *MemoryStorage) saveLocked() {
	if s.dataDir == "" {
		return
	}

	storage.ScheduleSave(s.dataDir, "kms", s.MarshalJSON)
}

// Close saves the storage state to disk if persistence is enabled.
func (s *MemoryStorage) Close() error {
	s.stopTimers()

	if s.dataDir == "" {
		return nil
	}

	if err := storage.Save(s.dataDir, "kms", s); err != nil {
		return fmt.Errorf("failed to save: %w", err)
	}

	return nil
}

// generateKeyMaterial produces the key material for a new key. Asymmetric specs
// return a PKCS#8 DER private key; symmetric specs return a 256-bit AES key.
func generateKeyMaterial(keySpec KeySpec) (symmetric, asymmetric []byte, err error) {
	if isAsymmetricSpec(keySpec) {
		der, genErr := generateAsymmetricKey(keySpec)
		if genErr != nil {
			return nil, nil, &ServiceError{Code: errDependencyTimeout, Message: "Failed to generate key material"}
		}

		return nil, der, nil
	}

	material := make([]byte, 32)
	if _, readErr := io.ReadFull(rand.Reader, material); readErr != nil {
		return nil, nil, &ServiceError{Code: errDependencyTimeout, Message: "Failed to generate key material"}
	}

	return material, nil, nil
}

// newKeyIdentity allocates the ID and ARN of a new key. A multi-Region key gets
// the mrk- ID prefix and a PRIMARY configuration; other keys get a nil one.
func (s *MemoryStorage) newKeyIdentity(multiRegion bool) (keyID, arn string, cfg *MultiRegionConfig) {
	keyID = uuid.New().String()
	if multiRegion {
		keyID = multiRegionKeyIDPrefix + strings.ReplaceAll(keyID, "-", "")
	}

	arn = s.kmsARN("key/" + keyID)

	if multiRegion {
		cfg = newPrimaryMultiRegionConfig(arn, s.region)
	}

	return keyID, arn, cfg
}

// initialMetadata returns the tags and key policy a new key starts with.
func (s *MemoryStorage) initialMetadata(req *CreateKeyRequest) (map[string]string, string, error) {
	if err := checkTags(nil, req.Tags); err != nil {
		return nil, "", err
	}

	tags := make(map[string]string, len(req.Tags))
	for _, tag := range req.Tags {
		tags[tag.TagKey] = tag.TagValue
	}

	if req.Policy == "" {
		return tags, s.defaultKeyPolicy(), nil
	}

	if err := checkPolicyDocument(req.Policy); err != nil {
		return nil, "", err
	}

	return tags, req.Policy, nil
}

// initialKeyMaterial returns the material and state a new key starts with. An
// EXTERNAL key holds no material and waits in PendingImport until
// ImportKeyMaterial supplies it.
func initialKeyMaterial(origin string, keySpec KeySpec) (symmetric, asymmetric []byte, state KeyState, err error) {
	if origin == originExternal {
		return nil, nil, KeyStatePendingImport, nil
	}

	symmetric, asymmetric, err = generateKeyMaterial(keySpec)
	if err != nil {
		return nil, nil, "", err
	}

	return symmetric, asymmetric, KeyStateEnabled, nil
}

// CreateKey creates a new KMS key.
func (s *MemoryStorage) CreateKey(_ context.Context, req *CreateKeyRequest) (*Key, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	keyID, arn, multiRegionConfig := s.newKeyIdentity(req.MultiRegion)

	keyUsage := KeyUsageEncryptDecrypt
	if req.KeyUsage != "" {
		keyUsage = KeyUsage(req.KeyUsage)
	}

	keySpec := KeySpecSymmetricDefault
	if req.KeySpec != "" {
		keySpec = KeySpec(req.KeySpec)
	}

	origin := originAWSKMS
	if req.Origin != "" {
		origin = req.Origin
	}

	keyMaterial, asymmetricKey, keyState, err := initialKeyMaterial(origin, keySpec)
	if err != nil {
		return nil, err
	}

	tags, policy, err := s.initialMetadata(req)
	if err != nil {
		return nil, err
	}

	key := &Key{
		KeyID:             keyID,
		Arn:               arn,
		Description:       req.Description,
		KeyState:          keyState,
		KeyUsage:          keyUsage,
		KeySpec:           keySpec,
		KeyManager:        KeyManagerCustomer,
		CreationDate:      time.Now(),
		Enabled:           keyState == KeyStateEnabled,
		Origin:            origin,
		MultiRegion:       req.MultiRegion,
		MultiRegionConfig: multiRegionConfig,
		Tags:              tags,
		Policy:            policy,
		KeyMaterial:       keyMaterial,
		AsymmetricKey:     asymmetricKey,
	}

	key.adoptGeneratedMaterial()

	s.Keys[keyID] = key
	s.saveLocked()

	return key.snapshot(), nil
}

// snapshot returns a copy of the key that a caller can read after s.mu is
// released, while other requests change the key. The grants are left out; they
// are read through ListGrants.
func (k *Key) snapshot() *Key {
	c := *k
	c.Tags = maps.Clone(k.Tags)
	c.Grants = nil

	if k.MultiRegionConfig != nil {
		config := *k.MultiRegionConfig
		config.ReplicaKeys = slices.Clone(config.ReplicaKeys)
		c.MultiRegionConfig = &config
	}

	c.snapshotMaterials()

	return &c
}

// GetKey retrieves a key by ID, ARN, or alias.
func (s *MemoryStorage) GetKey(_ context.Context, keyID string) (*Key, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	key, err := s.getKeyLocked(keyID)
	if err != nil {
		return nil, err
	}

	return key.snapshot(), nil
}

// getKeyLocked returns the key that keyID names by key ID, key ARN, alias name
// or alias ARN. The caller must hold s.mu.
func (s *MemoryStorage) getKeyLocked(keyID string) (*Key, error) {
	id := keyID

	switch {
	case strings.HasPrefix(keyID, aliasNamePrefix):
		alias, ok := s.Aliases[keyID]
		if !ok {
			return nil, &ServiceError{Code: errNotFound, Message: "Alias " + keyID + " is not found."}
		}

		id = alias.TargetKeyID
	case strings.HasPrefix(keyID, arnPrefix):
		id = s.keyIDOfARNLocked(keyID)
	}

	key, ok := s.Keys[id]
	if !ok {
		return nil, &ServiceError{Code: errNotFound, Message: "Key " + keyID + " is not found."}
	}

	return key, nil
}

// keyIDOfARNLocked returns the ID of the key that a key ARN or alias ARN names,
// or empty when no key or alias has that ARN. The caller must hold s.mu.
func (s *MemoryStorage) keyIDOfARNLocked(arn string) string {
	for _, alias := range s.Aliases {
		if alias.AliasArn == arn {
			return alias.TargetKeyID
		}
	}

	for id, key := range s.Keys {
		if key.Arn == arn {
			return id
		}
	}

	return ""
}

// getKeyByIDLocked is getKeyLocked for the operations that take a key ID or key
// ARN but not an alias. The caller must hold s.mu.
func (s *MemoryStorage) getKeyByIDLocked(keyID string) (*Key, error) {
	if isAliasIdentifier(keyID) {
		return nil, &ServiceError{Code: errInvalidArn, Message: msgAliasesNotSupported}
	}

	if strings.HasPrefix(keyID, arnPrefix) && !isKeyARN(keyID) {
		return nil, &ServiceError{Code: errInvalidArn, Message: "The specified ARN is not valid: " + keyID + "."}
	}

	return s.getKeyLocked(keyID)
}

// ListKeys returns one page of the keys in key ID order, and the marker of the
// next page when more remain.
func (s *MemoryStorage) ListKeys(_ context.Context, limit int32, marker string) ([]*Key, string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	keyIDs := slices.Sorted(maps.Keys(s.Keys))

	page, nextMarker, err := pageByMarker(keyIDs, func(id string) string { return id }, keyMarkerPrefix, pageLimit(limit, defaultKeysPageSize), marker)
	if err != nil {
		return nil, "", err
	}

	keys := make([]*Key, 0, len(page))
	for _, keyID := range page {
		keys = append(keys, s.Keys[keyID].snapshot())
	}

	return keys, nextMarker, nil
}

// EnableKey enables a key.
func (s *MemoryStorage) EnableKey(_ context.Context, keyID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	key, err := s.getKeyByIDLocked(keyID)
	if err != nil {
		return err
	}

	if err := rejectPendingDeletion(key); err != nil {
		return err
	}

	if err := rejectPendingImport(key); err != nil {
		return err
	}

	key.KeyState = KeyStateEnabled
	key.Enabled = true

	s.rotateIfDueLocked(key)
	s.saveLocked()

	return nil
}

// DisableKey disables a key.
func (s *MemoryStorage) DisableKey(_ context.Context, keyID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	key, err := s.getKeyByIDLocked(keyID)
	if err != nil {
		return err
	}

	if err := rejectPendingDeletion(key); err != nil {
		return err
	}

	if err := rejectPendingImport(key); err != nil {
		return err
	}

	key.KeyState = KeyStateDisabled
	key.Enabled = false

	s.saveLocked()

	return nil
}

// Encrypt encrypts plaintext using a key, binding the ciphertext to encryptionContext.
func (s *MemoryStorage) Encrypt(_ context.Context, keyID string, plaintext []byte, encryptionContext map[string]string) ([]byte, error) {
	if _, err := encodeEncryptionContext(encryptionContext); err != nil {
		return nil, err
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	key, err := s.getKeyLocked(keyID)
	if err != nil {
		return nil, err
	}

	if err := requireUsable(key, KeyUsageEncryptDecrypt, "Encrypt"); err != nil {
		return nil, err
	}

	return sealWithKey(key, plaintext, encryptionContext)
}

// Decrypt decrypts ciphertext, failing with InvalidCiphertextException unless
// encryptionContext matches the one bound at encryption time.
func (s *MemoryStorage) Decrypt(_ context.Context, ciphertextBlob []byte, encryptionContext map[string]string, requestKeyID string) ([]byte, string, error) {
	if _, err := encodeEncryptionContext(encryptionContext); err != nil {
		return nil, "", err
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	key, err := s.sourceKeyFromCiphertextLocked(ciphertextBlob, "Decrypt")
	if err != nil {
		return nil, "", err
	}

	// If a key ID was specified, verify it matches.
	if requestKeyID != "" {
		requested, err := s.getKeyLocked(requestKeyID)
		if err != nil {
			return nil, "", err
		}

		if requested.KeyID != key.KeyID {
			return nil, "", &ServiceError{Code: errIncorrectKey, Message: "The key ID in the ciphertext does not match the specified key."}
		}
	}

	if err := requireEnabled(key); err != nil {
		return nil, "", err
	}

	plaintext, err := openWithKey(key, ciphertextBlob, encryptionContext)
	if err != nil {
		return nil, "", err
	}

	return plaintext, key.KeyID, nil
}

// sourceKeyFromCiphertextLocked resolves the symmetric key named by the
// ciphertext header, reporting a header that names no such key as
// InvalidCiphertextException and a key not meant for encryption as
// InvalidKeyUsageException. The caller must hold s.mu.
func (s *MemoryStorage) sourceKeyFromCiphertextLocked(ciphertextBlob []byte, operation string) (*Key, error) {
	parsed, ok := parseCiphertext(ciphertextBlob)
	if !ok {
		return nil, &ServiceError{Code: errInvalidCiphertext, Message: msgInvalidCiphertext}
	}

	// The header is untrusted input, so look it up as a plain key ID: resolving
	// it through getKeyLocked would also honor alias/ and ARN forms.
	key, ok := s.Keys[parsed.keyID]
	if !ok || (isAsymmetricSpec(key.KeySpec) && key.KeyState != KeyStatePendingImport) {
		return nil, &ServiceError{Code: errInvalidCiphertext, Message: msgInvalidCiphertext}
	}

	if err := requireKeyUsage(key, KeyUsageEncryptDecrypt, operation); err != nil {
		return nil, err
	}

	return key, nil
}

// GenerateDataKey generates a data key whose encrypted copy is bound to encryptionContext.
func (s *MemoryStorage) GenerateDataKey(_ context.Context, keyID, keySpec string, numberOfBytes int32, encryptionContext map[string]string) ([]byte, []byte, error) {
	plaintext, encryptedKey, _, err := s.dataKey(keyID, determineKeySize(keySpec, numberOfBytes), encryptionContext, opGenerateDataKey)

	return plaintext, encryptedKey, err
}

// dataKey returns a random data key of keySize bytes, its encryption bound to
// encryptionContext under the key keyID names, and that key.
func (s *MemoryStorage) dataKey(keyID string, keySize int32, encryptionContext map[string]string, operation string) (plaintext, encryptedKey []byte, key *Key, err error) {
	if _, err := encodeEncryptionContext(encryptionContext); err != nil {
		return nil, nil, nil, err
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	key, err = s.getKeyLocked(keyID)
	if err != nil {
		return nil, nil, nil, err
	}

	if err := requireUsable(key, KeyUsageEncryptDecrypt, operation); err != nil {
		return nil, nil, nil, err
	}

	plaintext, encryptedKey, err = generateDataKeyLocked(key, keySize, encryptionContext)
	if err != nil {
		return nil, nil, nil, err
	}

	return plaintext, encryptedKey, key.snapshot(), nil
}

// requireDataKeyWrapper rejects a key that cannot seal data keys.
func requireDataKeyWrapper(key *Key) error {
	if !key.usesMaterials() {
		return &ServiceError{
			Code:    errUnsupported,
			Message: key.Arn + " is an asymmetric KMS key; data keys can only be generated under symmetric encryption KMS keys.",
		}
	}

	return nil
}

// generateDataKeyLocked returns a random data key of keySize bytes together
// with its encryption under key, bound to encryptionContext.
func generateDataKeyLocked(key *Key, keySize int32, encryptionContext map[string]string) (plaintext, encryptedKey []byte, err error) {
	if err := requireDataKeyWrapper(key); err != nil {
		return nil, nil, err
	}

	plaintext = make([]byte, keySize)
	if _, err := io.ReadFull(rand.Reader, plaintext); err != nil {
		return nil, nil, &ServiceError{Code: errDependencyTimeout, Message: "Failed to generate data key"}
	}

	encryptedKey, err = sealWithKey(key, plaintext, encryptionContext)
	if err != nil {
		return nil, nil, err
	}

	return plaintext, encryptedKey, nil
}

// GenerateDataKeyWithoutPlaintext generates a data key and returns only its
// encrypted copy, bound to encryptionContext.
func (s *MemoryStorage) GenerateDataKeyWithoutPlaintext(_ context.Context, keyID, keySpec string, numberOfBytes int32, encryptionContext map[string]string) ([]byte, *Key, error) {
	_, encryptedKey, key, err := s.dataKey(keyID, determineKeySize(keySpec, numberOfBytes), encryptionContext, opGenerateDataKeyWithoutPlaintext)

	return encryptedKey, key, err
}

// ReEncrypt decrypts a ciphertext and encrypts the plaintext under another key
// without the plaintext leaving the service. The source ciphertext must match
// sourceContext and the new one is bound to destinationContext.
func (s *MemoryStorage) ReEncrypt(_ context.Context, ciphertextBlob []byte, sourceKeyID, destinationKeyID string, sourceContext, destinationContext map[string]string) ([]byte, *Key, *Key, error) {
	for _, encryptionContext := range []map[string]string{sourceContext, destinationContext} {
		if _, err := encodeEncryptionContext(encryptionContext); err != nil {
			return nil, nil, nil, err
		}
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	source, err := s.sourceKeyFromCiphertextLocked(ciphertextBlob, opReEncrypt)
	if err != nil {
		return nil, nil, nil, err
	}

	if sourceKeyID != "" {
		requested, err := s.getKeyLocked(sourceKeyID)
		if err != nil {
			return nil, nil, nil, err
		}

		if requested.KeyID != source.KeyID {
			return nil, nil, nil, &ServiceError{Code: errIncorrectKey, Message: "The key ID in the request does not identify a key that can decrypt the ciphertext."}
		}
	}

	destination, err := s.getKeyLocked(destinationKeyID)
	if err != nil {
		return nil, nil, nil, err
	}

	if err := requireEnabled(source); err != nil {
		return nil, nil, nil, err
	}

	if err := requireEnabled(destination); err != nil {
		return nil, nil, nil, err
	}

	if err := requireKeyUsage(destination, KeyUsageEncryptDecrypt, opReEncrypt); err != nil {
		return nil, nil, nil, err
	}

	// A destination that is a key pair needs one of its algorithms, and a
	// request naming one does not come here.
	if err := checkEncryptionAlgorithm(destination, ""); err != nil {
		return nil, nil, nil, err
	}

	plaintext, err := openWithKey(source, ciphertextBlob, sourceContext)
	if err != nil {
		return nil, nil, nil, err
	}

	reEncrypted, err := sealWithKey(destination, plaintext, destinationContext)
	if err != nil {
		return nil, nil, nil, err
	}

	return reEncrypted, source.snapshot(), destination.snapshot(), nil
}

// requireEnabled rejects keys that cannot be used for cryptographic operations,
// mirroring the AWS key state to error mapping.
func requireEnabled(key *Key) error {
	switch key.KeyState {
	case KeyStateEnabled:
		return nil
	case KeyStatePendingDeletion:
		return &ServiceError{Code: errInvalidKeyState, Message: key.Arn + " is pending deletion."}
	case KeyStatePendingImport:
		return &ServiceError{Code: errInvalidKeyState, Message: key.Arn + " is pending import."}
	case KeyStateDisabled, KeyStateUnavailable:
		return &ServiceError{Code: errDisabled, Message: key.Arn + " is disabled."}
	}

	return &ServiceError{Code: errDisabled, Message: key.Arn + " is disabled."}
}

// requireKeyUsage rejects a key whose KeyUsage does not allow operation.
func requireKeyUsage(key *Key, usage KeyUsage, operation string) error {
	if key.KeyUsage != usage {
		return &ServiceError{Code: errInvalidKeyUsage, Message: key.Arn + " key usage is " + string(key.KeyUsage) + " which is not valid for " + operation + "."}
	}

	return nil
}

// requireUsable rejects a key whose state or KeyUsage does not allow the
// cryptographic operation.
func requireUsable(key *Key, usage KeyUsage, operation string) error {
	if err := requireEnabled(key); err != nil {
		return err
	}

	return requireKeyUsage(key, usage, operation)
}

// rejectPendingDeletion fails with KMSInvalidStateException for keys scheduled
// for deletion, which the key state table refuses for most changes.
func rejectPendingDeletion(key *Key) error {
	if key.KeyState == KeyStatePendingDeletion {
		return &ServiceError{Code: errInvalidKeyState, Message: key.Arn + " is pending deletion."}
	}

	return nil
}

// requireSigningKey rejects a key that cannot perform operation, Sign or Verify.
func requireSigningKey(key *Key, operation string) error {
	if err := requireUsable(key, KeyUsageSignVerify, operation); err != nil {
		return err
	}

	if len(key.AsymmetricKey) == 0 {
		return &ServiceError{Code: errUnsupported, Message: "kumo does not support " + operation + " with key spec " + string(key.KeySpec) + "."}
	}

	return nil
}

// Sign signs a message with an asymmetric key.
func (s *MemoryStorage) Sign(_ context.Context, keyID string, message []byte, algorithm SigningAlgorithm, messageType MessageType) ([]byte, *Key, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	key, err := s.getKeyLocked(keyID)
	if err != nil {
		return nil, nil, err
	}

	if err := requireSigningKey(key, "Sign"); err != nil {
		return nil, nil, err
	}

	if err := checkSigning(key, signRequest{algorithm: algorithm, messageType: messageType, message: message}); err != nil {
		return nil, nil, err
	}

	signature, err := signDigest(key.AsymmetricKey, message, algorithm, messageType)
	if err != nil {
		return nil, nil, wrapSigningError(err)
	}

	return signature, key.snapshot(), nil
}

// Verify verifies a signature against a message with an asymmetric key.
func (s *MemoryStorage) Verify(_ context.Context, keyID string, message, signature []byte, algorithm SigningAlgorithm, messageType MessageType) (bool, *Key, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	key, err := s.getKeyLocked(keyID)
	if err != nil {
		return false, nil, err
	}

	if err := requireSigningKey(key, "Verify"); err != nil {
		return false, nil, err
	}

	if err := checkSigning(key, signRequest{algorithm: algorithm, messageType: messageType, message: message}); err != nil {
		return false, nil, err
	}

	valid, err := verifyDigest(key.AsymmetricKey, message, signature, algorithm, messageType)
	if err != nil {
		return false, nil, wrapSigningError(err)
	}

	return valid, key.snapshot(), nil
}

// GetPublicKey returns the DER-encoded public key of an asymmetric key.
func (s *MemoryStorage) GetPublicKey(_ context.Context, keyID string) ([]byte, *Key, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	key, err := s.getKeyLocked(keyID)
	if err != nil {
		return nil, nil, err
	}

	// A disabled key still hands out its public key.
	if err := rejectPendingDeletion(key); err != nil {
		return nil, nil, err
	}

	// A key with no material has no public key to return.
	if err := rejectPendingImport(key); err != nil {
		return nil, nil, err
	}

	if len(key.AsymmetricKey) == 0 {
		return nil, nil, &ServiceError{Code: errInvalidKeyUsage, Message: "Key " + keyID + " is not an asymmetric key."}
	}

	der, err := publicKeyDER(key.AsymmetricKey)
	if err != nil {
		return nil, nil, wrapSigningError(err)
	}

	return der, key.snapshot(), nil
}

// wrapSigningError returns the error as-is when it is already a ServiceError,
// otherwise wraps it in an InvalidKeyUsage ServiceError.
func wrapSigningError(err error) error {
	var svcErr *ServiceError
	if errors.As(err, &svcErr) {
		return svcErr
	}

	return &ServiceError{Code: errInvalidKeyUsage, Message: err.Error()}
}

// CreateAlias creates an alias for a key.
func (s *MemoryStorage) CreateAlias(_ context.Context, aliasName, targetKeyID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := checkAliasName(aliasName); err != nil {
		return err
	}

	if _, ok := s.Aliases[aliasName]; ok {
		return &ServiceError{Code: errAlreadyExists, Message: "Alias " + aliasName + " already exists."}
	}

	key, err := s.getKeyByIDLocked(targetKeyID)
	if err != nil {
		return err
	}

	if err := rejectPendingDeletion(key); err != nil {
		return err
	}

	now := time.Now()

	s.Aliases[aliasName] = &Alias{
		AliasName:       aliasName,
		AliasArn:        s.kmsARN(aliasName),
		TargetKeyID:     key.KeyID,
		CreationDate:    now,
		LastUpdatedDate: now,
	}
	s.saveLocked()

	return nil
}

// DeleteAlias deletes an alias.
func (s *MemoryStorage) DeleteAlias(_ context.Context, aliasName string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, ok := s.Aliases[aliasName]; !ok {
		return &ServiceError{Code: errNotFound, Message: "Alias " + aliasName + " is not found."}
	}

	delete(s.Aliases, aliasName)
	s.saveLocked()

	return nil
}

// UpdateAlias points an existing alias at a different key.
func (s *MemoryStorage) UpdateAlias(_ context.Context, aliasName, targetKeyID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	alias, ok := s.Aliases[aliasName]
	if !ok {
		return &ServiceError{Code: errNotFound, Message: "Alias " + s.kmsARN(aliasName) + " is not found."}
	}

	key, err := s.getKeyByIDLocked(targetKeyID)
	if err != nil {
		return err
	}

	if err := rejectPendingDeletion(key); err != nil {
		return err
	}

	if current, ok := s.Keys[alias.TargetKeyID]; ok {
		if err := requireSameKeyKind(current, key); err != nil {
			return err
		}
	}

	alias.TargetKeyID = key.KeyID
	alias.LastUpdatedDate = time.Now()

	s.saveLocked()

	return nil
}

// keyTypeFamily classifies a key spec as symmetric, asymmetric or HMAC.
// A spec this service does not model is its own family, so it only matches itself.
func keyTypeFamily(spec KeySpec) string {
	switch spec {
	case KeySpecSymmetricDefault:
		return "symmetric"
	case KeySpecRSA2048, KeySpecRSA3072, KeySpecRSA4096,
		KeySpecECCNistP256, KeySpecECCNistP384, KeySpecECCNistP521, KeySpecECCSecgP256K1:
		return "asymmetric"
	case KeySpecHMAC224, KeySpecHMAC256, KeySpecHMAC384, KeySpecHMAC512:
		return "HMAC"
	default:
		return string(spec)
	}
}

// requireSameKeyKind rejects moving an alias between keys of a different type
// (symmetric, asymmetric or HMAC) or key usage. The exact KeySpec may differ.
//
// The UpdateAlias reference states this rule but names no error code, so the
// 400 ValidationException follows aws/aws-emulator rather than a captured AWS response.
func requireSameKeyKind(current, target *Key) error {
	if keyTypeFamily(current.KeySpec) == keyTypeFamily(target.KeySpec) && current.KeyUsage == target.KeyUsage {
		return nil
	}

	return &ServiceError{
		Code: errValidation,
		Message: fmt.Sprintf(
			"The new target KMS key must be the same type and have the same key usage as the current target KMS key: %s is %s with key usage %s, and %s is %s with key usage %s.",
			current.Arn, current.KeySpec, current.KeyUsage, target.Arn, target.KeySpec, target.KeyUsage,
		),
	}
}

// ListAliases returns one page of the aliases, of one key when keyID is set, in
// name order, and the marker of the next page when more remain.
func (s *MemoryStorage) ListAliases(_ context.Context, keyID string, limit int32, marker string) ([]*Alias, string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	// The key may be named by its ARN, so the filter and the markers use its ID.
	targetID := ""

	if keyID != "" {
		key, err := s.getKeyByIDLocked(keyID)
		if err != nil {
			return nil, "", err
		}

		targetID = key.KeyID
	}

	aliases := make([]*Alias, 0)

	for _, name := range slices.Sorted(maps.Keys(s.Aliases)) {
		if alias := s.Aliases[name]; targetID == "" || alias.TargetKeyID == targetID {
			// UpdateAlias changes the alias in place.
			listed := *alias
			aliases = append(aliases, &listed)
		}
	}

	return pageByMarker(aliases, func(a *Alias) string { return a.AliasName }, listScope(aliasMarkerPrefix, targetID), pageLimit(limit, defaultAliasesPageSize), marker)
}

// GetKeyPolicy returns the policy for a key.
func (s *MemoryStorage) GetKeyPolicy(_ context.Context, keyID string) (string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	key, err := s.getKeyByIDLocked(keyID)
	if err != nil {
		return "", err
	}

	policy := key.Policy
	if policy == "" {
		policy = s.defaultKeyPolicy()
	}

	return policy, nil
}

// PutKeyPolicy sets the policy for a key.
func (s *MemoryStorage) PutKeyPolicy(_ context.Context, keyID, policy string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	key, err := s.getKeyByIDLocked(keyID)
	if err != nil {
		return err
	}

	if err := checkPolicyDocument(policy); err != nil {
		return err
	}

	key.Policy = policy

	s.saveLocked()

	return nil
}

// ListResourceTags returns the tags for a key.
func (s *MemoryStorage) ListResourceTags(_ context.Context, keyID string) ([]Tag, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	key, err := s.getKeyByIDLocked(keyID)
	if err != nil {
		return nil, err
	}

	tags := make([]Tag, 0, len(key.Tags))
	for _, k := range slices.Sorted(maps.Keys(key.Tags)) {
		tags = append(tags, Tag{TagKey: k, TagValue: key.Tags[k]})
	}

	return tags, nil
}

// TagResource adds tags to a key.
func (s *MemoryStorage) TagResource(_ context.Context, keyID string, tags []Tag) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	key, err := s.getKeyByIDLocked(keyID)
	if err != nil {
		return err
	}

	if err := rejectPendingDeletion(key); err != nil {
		return err
	}

	if err := checkTags(key.Tags, tags); err != nil {
		return err
	}

	if key.Tags == nil {
		key.Tags = make(map[string]string)
	}

	for _, tag := range tags {
		key.Tags[tag.TagKey] = tag.TagValue
	}

	s.saveLocked()

	return nil
}

// UntagResource removes tags from a key.
func (s *MemoryStorage) UntagResource(_ context.Context, keyID string, tagKeys []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	key, err := s.getKeyByIDLocked(keyID)
	if err != nil {
		return err
	}

	if err := rejectPendingDeletion(key); err != nil {
		return err
	}

	for _, tagKey := range tagKeys {
		delete(key.Tags, tagKey)
	}

	s.saveLocked()

	return nil
}

// requireRotatable rejects keys that do not support automatic key rotation.
// AWS supports it only for symmetric encryption keys whose material KMS created.
func requireRotatable(key *Key) error {
	if key.KeySpec != KeySpecSymmetricDefault || key.Origin == originExternal {
		return &ServiceError{
			Code:    errUnsupported,
			Message: key.Arn + " does not support automatic key rotation; only symmetric encryption KMS keys with KMS-generated key material do.",
		}
	}

	return nil
}

// GetKeyRotationStatus returns the rotation status for a key.
func (s *MemoryStorage) GetKeyRotationStatus(_ context.Context, keyID string) (*RotationStatus, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	key, err := s.getKeyByIDLocked(keyID)
	if err != nil {
		return nil, err
	}

	if err := requireRotatable(key); err != nil {
		return nil, err
	}

	// A key pending deletion is not rotated and reports so; CancelKeyDeletion
	// brings its setting back.
	status := &RotationStatus{KeyID: key.KeyID, Enabled: key.RotationEnabled && key.KeyState != KeyStatePendingDeletion}
	if status.Enabled {
		status.PeriodInDays = key.RotationPeriodInDays
		status.NextRotationDate = key.NextRotationDate
	}

	return status, nil
}

// EnableKeyRotation turns on automatic rotation for a key. A nil
// rotationPeriodInDays selects the AWS default of 365 days.
func (s *MemoryStorage) EnableKeyRotation(_ context.Context, keyID string, rotationPeriodInDays *int32) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	key, err := s.getKeyByIDLocked(keyID)
	if err != nil {
		return err
	}

	if err := s.requireRotationMutable(key); err != nil {
		return err
	}

	period := defaultRotationPeriodInDays
	if rotationPeriodInDays != nil {
		period = *rotationPeriodInDays
	}

	next := time.Now().AddDate(0, 0, int(period))
	key.RotationEnabled = true
	key.RotationPeriodInDays = period
	key.NextRotationDate = &next

	s.rotateIfDueLocked(key)
	s.saveLocked()

	return nil
}

// DisableKeyRotation turns off automatic rotation for a key.
func (s *MemoryStorage) DisableKeyRotation(_ context.Context, keyID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	key, err := s.getKeyByIDLocked(keyID)
	if err != nil {
		return err
	}

	if err := s.requireRotationMutable(key); err != nil {
		return err
	}

	key.RotationEnabled = false
	key.RotationPeriodInDays = 0
	key.NextRotationDate = nil

	s.saveLocked()

	return nil
}

// requireRotationMutable checks that the rotation setting of key may be changed.
func (*MemoryStorage) requireRotationMutable(key *Key) error {
	// A key pending import has EXTERNAL origin, so rotation is unsupported
	// rather than a state conflict.
	if key.KeyState == KeyStatePendingImport {
		return requireRotatable(key)
	}

	if err := requireEnabled(key); err != nil {
		return err
	}

	return requireRotatable(key)
}

// UpdateKeyDescription replaces the description of a key.
func (s *MemoryStorage) UpdateKeyDescription(_ context.Context, keyID, description string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	key, err := s.getKeyByIDLocked(keyID)
	if err != nil {
		return err
	}

	if err := rejectPendingDeletion(key); err != nil {
		return err
	}

	key.Description = description

	s.saveLocked()

	return nil
}
