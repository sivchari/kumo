package secretsmanager

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/sivchari/kumo/internal/service"
	"github.com/sivchari/kumo/internal/storage"
)

const (
	defaultRegion         = "us-east-1"
	defaultRecoveryWindow = 30
	minRecoveryWindow     = 7
	maxRecoveryWindow     = 30
	stageCurrent          = "AWSCURRENT"
	stagePrevious         = "AWSPREVIOUS"
	stagePending          = "AWSPENDING"
	arnSecretMarker       = ":secret:"
)

// Storage defines the Secrets Manager storage interface.
//
// Every *Secret and *SecretVersion returned is a snapshot that the caller may
// read without holding any lock.
type Storage interface {
	CreateSecret(ctx context.Context, req *CreateSecretRequest) (*Secret, error)
	GetSecretValue(ctx context.Context, secretID, versionID, versionStage string) (*Secret, *SecretVersion, error)
	PutSecretValue(ctx context.Context, secretID, clientToken, secretString string, secretBinary []byte, versionStages []string) (*Secret, *SecretVersion, error)
	DeleteSecret(ctx context.Context, secretID string, recoveryWindow int64, forceDelete bool) (*Secret, error)
	RestoreSecret(ctx context.Context, secretID string) (*Secret, error)
	ListSecrets(ctx context.Context, maxResults int, nextToken string, includePlannedDeletion bool) ([]*Secret, string, error)
	SearchSecrets(ctx context.Context, query *SecretQuery) ([]*Secret, string, error)
	DescribeSecret(ctx context.Context, secretID string) (*Secret, error)
	UpdateSecret(ctx context.Context, req *UpdateSecretRequest) (*Secret, *SecretVersion, error)
	ListSecretVersionIDs(ctx context.Context, secretID string, includeDeprecated bool, maxResults int, nextToken string) (*Secret, []*SecretVersion, string, error)
	UpdateSecretVersionStage(ctx context.Context, req *UpdateSecretVersionStageRequest) (*Secret, error)
	BatchGetSecretValue(ctx context.Context, req *BatchGetSecretValueRequest) (*BatchGetSecretValueResult, error)
	RotateSecret(ctx context.Context, req *RotateSecretRequest) (*RotationRun, error)
	CancelRotateSecret(ctx context.Context, secretID string) (*Secret, string, error)
	CompleteRotation(ctx context.Context, secretID, token string) error
	DiscardRotationVersion(ctx context.Context, secretID, token string) error
	TagResource(ctx context.Context, secretID string, tags []Tag) error
	UntagResource(ctx context.Context, secretID string, tagKeys []string) error
	ReplicateSecretToRegions(ctx context.Context, secretID string, replicas []ReplicaRegion) (*Secret, error)
	RemoveRegionsFromReplication(ctx context.Context, secretID string, regions []string) (*Secret, error)
	GetResourcePolicy(ctx context.Context, secretID string) (*Secret, string, error)
	PutResourcePolicy(ctx context.Context, secretID, policy string) (*Secret, error)
	DeleteResourcePolicy(ctx context.Context, secretID string) (*Secret, error)
	Changes() <-chan struct{}
	NextRotationTime(busy map[string]bool) (time.Time, bool)
	BeginDueRotations(busy map[string]bool) []*RotationRun
	FailScheduledRotation(ctx context.Context, secretID string)
}

// Option is a configuration option for MemoryStorage.
type Option func(*MemoryStorage)

// WithDataDir enables persistent storage in the specified directory.
func WithDataDir(dir string) Option {
	return func(s *MemoryStorage) {
		s.dataDir = dir
	}
}

// WithClock overrides the time source, so recovery windows and rotation
// schedules can be tested without waiting.
func WithClock(now func() time.Time) Option {
	return func(s *MemoryStorage) {
		s.now = now
	}
}

// Compile-time interface checks.
var (
	_ json.Marshaler   = (*MemoryStorage)(nil)
	_ json.Unmarshaler = (*MemoryStorage)(nil)
)

// MemoryStorage implements Storage with in-memory data.
type MemoryStorage struct {
	mu       sync.RWMutex       `json:"-"`
	Secrets  map[string]*Secret `json:"secrets"`  // keyed by name
	Policies map[string]string  `json:"policies"` // keyed by secret name
	baseURL  string
	dataDir  string
	now      func() time.Time
	changed  chan struct{} // signalled after each change
}

// NewMemoryStorage creates a new in-memory Secrets Manager storage.
func NewMemoryStorage(baseURL string, opts ...Option) *MemoryStorage {
	s := &MemoryStorage{
		Secrets:  make(map[string]*Secret),
		Policies: make(map[string]string),
		baseURL:  baseURL,
		now:      time.Now,
		changed:  make(chan struct{}, 1),
	}
	for _, o := range opts {
		o(s)
	}

	if s.dataDir != "" {
		_ = storage.Load(s.dataDir, "secretsmanager", s)
	}

	return s
}

// MarshalJSON serializes the storage state to JSON.
func (m *MemoryStorage) MarshalJSON() ([]byte, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	type Alias MemoryStorage

	data, err := json.Marshal(&struct{ *Alias }{Alias: (*Alias)(m)})
	if err != nil {
		return nil, fmt.Errorf("failed to marshal: %w", err)
	}

	return data, nil
}

// UnmarshalJSON restores the storage state from JSON.
func (m *MemoryStorage) UnmarshalJSON(data []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	type Alias MemoryStorage

	aux := &struct{ *Alias }{Alias: (*Alias)(m)}

	if err := json.Unmarshal(data, aux); err != nil {
		return fmt.Errorf("failed to unmarshal: %w", err)
	}

	if m.Secrets == nil {
		m.Secrets = make(map[string]*Secret)
	}

	if m.Policies == nil {
		m.Policies = make(map[string]string)
	}

	for _, secret := range m.Secrets {
		if secret != nil && secret.VersionIDs == nil {
			secret.VersionIDs = make(map[string]*SecretVersion)
		}
	}

	return nil
}

// saveLocked records a state change while the caller holds the lock: it wakes
// the rotation scheduler and persists the state to disk.
func (m *MemoryStorage) saveLocked() {
	select {
	case m.changed <- struct{}{}:
	default:
	}

	if m.dataDir == "" {
		return
	}

	storage.ScheduleSave(m.dataDir, "secretsmanager", m.MarshalJSON)
}

// Close saves the storage state to disk if persistence is enabled.
func (m *MemoryStorage) Close() error {
	if m.dataDir == "" {
		return nil
	}

	if err := storage.Save(m.dataDir, "secretsmanager", m); err != nil {
		return fmt.Errorf("failed to save: %w", err)
	}

	return nil
}

// newError builds a SecretError with a formatted message.
func newError(code, format string, args ...any) *SecretError {
	return &SecretError{Code: code, Message: fmt.Sprintf(format, args...)}
}

// secretNotFoundError returns a ResourceNotFoundException for the given secret ID.
func secretNotFoundError(secretID string) *SecretError {
	return newError(errResourceNotFound, "Secrets Manager can't find the specified secret: %s", secretID)
}

// errScheduledForDeletion returns the error for operations on a secret in its recovery window.
func errScheduledForDeletion() *SecretError {
	return newError(errInvalidRequest, "%s", msgSecretScheduledForDeletion)
}

// errMarkedForDeletion returns the error of the policy and version operations
// on a secret in its recovery window.
func errMarkedForDeletion() *SecretError {
	return newError(errInvalidRequest, "%s", msgSecretMarkedForDeletion)
}

// errVersionImmutable returns the error for a ClientRequestToken that names a
// version holding a different value.
func errVersionImmutable(token string) *SecretError {
	return newError(errResourceExists,
		"You can't modify an existing secret version. The version %s already exists with a different secret value.", token)
}

// recreateSecret answers a CreateSecret for a name that is taken: only a retry
// naming a version that already holds the requested value succeeds.
func recreateSecret(existing *Secret, req *CreateSecretRequest) (*Secret, error) {
	if existing.DeletedDate != nil {
		return nil, newError(errInvalidRequest,
			"You can't create this secret because a secret with this name is already scheduled for deletion.")
	}

	version := existing.VersionIDs[req.ClientRequestToken]
	if version == nil || (req.SecretString == "" && len(req.SecretBinary) == 0) {
		return nil, newError(errResourceExists,
			"The operation failed because the secret %s already exists.", req.Name)
	}

	if !version.sameValue(req.SecretString, req.SecretBinary) {
		return nil, errVersionImmutable(req.ClientRequestToken)
	}

	return existing.clone(), nil
}

// CreateSecret creates a new secret.
//
// A repeated call whose ClientRequestToken already names a version of the
// secret with the same value succeeds without change, so retries are safe.
func (m *MemoryStorage) CreateSecret(_ context.Context, req *CreateSecretRequest) (*Secret, error) {
	if err := validateTags(req.Tags); err != nil {
		return nil, err
	}

	if err := validateReplicaRegions(req.AddReplicaRegions, primaryRegion()); err != nil {
		return nil, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if existing, exists := m.Secrets[req.Name]; exists {
		if !m.expired(existing) {
			return recreateSecret(existing, req)
		}

		delete(m.Policies, req.Name)
	}

	now := m.now()

	secret := &Secret{
		ARN:             m.buildARN(req.Name),
		Name:            req.Name,
		Description:     req.Description,
		KmsKeyID:        req.KmsKeyID,
		CreatedDate:     now,
		LastChangedDate: now,
		Tags:            slices.Clone(req.Tags),
		VersionIDs:      make(map[string]*SecretVersion),
	}

	if req.SecretString != "" || len(req.SecretBinary) > 0 {
		versionID := req.ClientRequestToken
		if versionID == "" {
			versionID = uuid.New().String()
		}

		secret.VersionIDs[versionID] = &SecretVersion{
			VersionID:     versionID,
			SecretString:  req.SecretString,
			SecretBinary:  req.SecretBinary,
			VersionStages: []string{stageCurrent},
			CreatedDate:   now,
			KmsKeyID:      req.KmsKeyID,
		}
	}

	secret.addReplicas(req.AddReplicaRegions)

	m.Secrets[req.Name] = secret

	m.saveLocked()

	return secret.clone(), nil
}

// GetSecretValue retrieves a secret value.
func (m *MemoryStorage) GetSecretValue(_ context.Context, secretID, versionID, versionStage string) (*Secret, *SecretVersion, error) {
	// The read stamps LastAccessedDate, so it needs the write lock.
	m.mu.Lock()
	defer m.mu.Unlock()

	secret := m.findSecret(secretID)
	if secret == nil {
		return nil, nil, secretNotFoundError(secretID)
	}

	if secret.DeletedDate != nil {
		return nil, nil, errMarkedForDeletion()
	}

	version, err := secret.readVersion(versionID, versionStage)
	if err != nil {
		return nil, nil, err
	}

	now := m.now()
	secret.LastAccessedDate = &now
	version.LastAccessedDate = &now

	m.saveLocked()

	return secret.clone(), version.clone(), nil
}

// PutSecretValue puts a new value into an existing secret.
func (m *MemoryStorage) PutSecretValue(_ context.Context, secretID, clientToken, secretString string, secretBinary []byte, versionStages []string) (*Secret, *SecretVersion, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	secret := m.findSecret(secretID)
	if secret == nil {
		return nil, nil, secretNotFoundError(secretID)
	}

	if secret.DeletedDate != nil {
		return nil, nil, errScheduledForDeletion()
	}

	version, err := m.putVersionLocked(secret, clientToken, secretString, secretBinary, versionStages)
	if err != nil {
		return nil, nil, err
	}

	m.saveLocked()

	return secret.clone(), version.clone(), nil
}

// putVersionLocked stores a value as a version of the secret and attaches the
// staging labels, defaulting to AWSCURRENT.
//
// A repeated token with the same value is a no-op; with a different value it
// fails because versions are immutable. A token naming a version that has no
// value yet (the placeholder a rotation creates) fills that version in.
func (m *MemoryStorage) putVersionLocked(secret *Secret, token, secretString string, secretBinary []byte, stages []string) (*SecretVersion, error) {
	if token == "" {
		token = uuid.New().String()
	}

	version, exists := secret.VersionIDs[token]
	if exists && version.hasValue() {
		if version.sameValue(secretString, secretBinary) {
			return version, nil
		}

		return nil, errVersionImmutable(token)
	}

	now := m.now()
	currentBefore := secret.currentVersionID()
	// Restored when a label is refused, so that no half-written version stays.
	before := secret.clone().VersionIDs

	if !exists {
		version = &SecretVersion{VersionID: token, CreatedDate: now}
		secret.VersionIDs[token] = version
	}

	version.SecretString = secretString
	version.SecretBinary = secretBinary
	version.KmsKeyID = secret.KmsKeyID

	// The first version of a secret becomes current whatever labels it asks for.
	if len(stages) == 0 || len(secret.VersionIDs) == 1 && !exists {
		stages = append([]string{stageCurrent}, stages...)
	}

	for _, stage := range stages {
		if err := secret.attachStage(token, stage); err != nil {
			secret.VersionIDs = before

			return nil, err
		}
	}

	secret.LastChangedDate = now

	m.afterCurrentChange(secret, currentBefore)
	secret.pruneVersions(now)

	return version, nil
}

// afterCurrentChange re-bases the automatic rotation schedule when the
// AWSCURRENT version changed, since AWS counts a manual update as a rotation
// when it calculates the next rotation date.
func (m *MemoryStorage) afterCurrentChange(secret *Secret, currentBefore string) {
	if !secret.RotationEnabled || secret.currentVersionID() == currentBefore {
		return
	}

	if next := nextRotation(secret.RotationRules, m.now()); next != nil {
		secret.NextRotationDate = next
	}
}

// DeleteSecret marks a secret for deletion, or removes it immediately when
// forceDelete is set. A secret that still has replicas can't be deleted either
// way.
//
// Like AWS, a forced delete of a secret that does not exist succeeds, and a
// repeated scheduled delete keeps the original deletion date.
func (m *MemoryStorage) DeleteSecret(_ context.Context, secretID string, recoveryWindow int64, forceDelete bool) (*Secret, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	now := m.now()
	secret := m.findSecret(secretID)

	if secret == nil {
		if !forceDelete {
			return nil, secretNotFoundError(secretID)
		}

		return m.absentSecret(secretID, now), nil
	}

	if len(secret.ReplicationStatus) > 0 {
		return nil, newError(errInvalidRequest,
			"You can't delete secret %s that still has replica Regions. Remove them with RemoveRegionsFromReplication first.", secret.Name)
	}

	if forceDelete {
		delete(m.Secrets, secret.Name)
		delete(m.Policies, secret.Name)

		deleted := secret.clone()
		deleted.DeletedDate = &now

		m.saveLocked()

		return deleted, nil
	}

	if secret.DeletedDate != nil {
		return secret.clone(), nil
	}

	if recoveryWindow == 0 {
		recoveryWindow = defaultRecoveryWindow
	}

	deletionDate := now.AddDate(0, 0, int(recoveryWindow))
	secret.DeletedDate = &now
	secret.ScheduledDeletionDate = &deletionDate
	secret.RecoveryWindowInDays = recoveryWindow

	m.saveLocked()

	return secret.clone(), nil
}

// absentSecret describes a secret that does not exist, for the response of a
// forced delete that had nothing to delete.
func (m *MemoryStorage) absentSecret(secretID string, now time.Time) *Secret {
	if !strings.HasPrefix(secretID, "arn:") {
		return &Secret{ARN: m.buildARN(secretID), Name: secretID, DeletedDate: &now}
	}

	_, name, _ := strings.Cut(secretID, arnSecretMarker)

	return &Secret{ARN: secretID, Name: name, DeletedDate: &now}
}

// RestoreSecret cancels the scheduled deletion of a secret. Restoring a secret
// that is not scheduled for deletion succeeds without change.
func (m *MemoryStorage) RestoreSecret(_ context.Context, secretID string) (*Secret, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	secret := m.findSecret(secretID)
	if secret == nil {
		return nil, secretNotFoundError(secretID)
	}

	if secret.DeletedDate != nil {
		secret.DeletedDate = nil
		secret.ScheduledDeletionDate = nil
		secret.RecoveryWindowInDays = 0
		secret.LastChangedDate = m.now()

		m.saveLocked()
	}

	return secret.clone(), nil
}

// DescribeSecret returns secret metadata.
func (m *MemoryStorage) DescribeSecret(_ context.Context, secretID string) (*Secret, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	secret := m.findSecret(secretID)
	if secret == nil {
		return nil, secretNotFoundError(secretID)
	}

	return secret.clone(), nil
}

// UpdateSecret updates a secret.
func (m *MemoryStorage) UpdateSecret(_ context.Context, req *UpdateSecretRequest) (*Secret, *SecretVersion, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	secret := m.findSecret(req.SecretID)
	if secret == nil {
		return nil, nil, secretNotFoundError(req.SecretID)
	}

	if secret.DeletedDate != nil {
		return nil, nil, errScheduledForDeletion()
	}

	hasValue := req.SecretString != "" || len(req.SecretBinary) > 0

	// Unlike PutSecretValue, UpdateSecret refuses any token already in use.
	if hasValue && secret.VersionIDs[req.ClientRequestToken] != nil {
		return nil, nil, newError(errResourceExists,
			"You can't modify an existing secret version. The version %s already exists.", req.ClientRequestToken)
	}

	// Restored when the new value is refused.
	description, kmsKeyID := secret.Description, secret.KmsKeyID

	if req.Description != nil {
		secret.Description = *req.Description
	}

	if req.KmsKeyID != nil {
		secret.KmsKeyID = *req.KmsKeyID
	}

	var version *SecretVersion

	if hasValue {
		created, err := m.putVersionLocked(secret, req.ClientRequestToken, req.SecretString, req.SecretBinary, nil)
		if err != nil {
			secret.Description, secret.KmsKeyID = description, kmsKeyID

			return nil, nil, err
		}

		version = created.clone()
	}

	if req.KmsKeyID != nil {
		secret.rekeyVersions()
	}

	secret.LastChangedDate = m.now()

	m.saveLocked()

	return secret.clone(), version, nil
}

// rekeyVersions encrypts under the secret's key the versions AWS encrypts again
// when the key changes: those labelled AWSCURRENT, AWSPENDING or AWSPREVIOUS.
func (s *Secret) rekeyVersions() {
	rekeyed := []string{stageCurrent, stagePending, stagePrevious}

	for _, v := range s.VersionIDs {
		if slices.ContainsFunc(v.VersionStages, func(stage string) bool { return slices.Contains(rekeyed, stage) }) {
			v.KmsKeyID = s.KmsKeyID
		}
	}
}

// expired reports whether the secret's recovery window has elapsed, at which
// point AWS deletes it permanently.
func (m *MemoryStorage) expired(secret *Secret) bool {
	return secret.ScheduledDeletionDate != nil && !m.now().Before(*secret.ScheduledDeletionDate)
}

// findSecret finds a live secret by name or ARN. The caller must hold the lock.
func (m *MemoryStorage) findSecret(secretID string) *Secret {
	if secret, exists := m.Secrets[secretID]; exists {
		return m.liveOrNil(secret)
	}

	for _, secret := range m.Secrets {
		if secret.ARN == secretID {
			return m.liveOrNil(secret)
		}
	}

	// Try by partial ARN (without random suffix).
	// AWS allows GetSecretValue with "arn:aws:secretsmanager:REGION:ACCOUNT:secret:NAME"
	// even though the full ARN is "arn:aws:secretsmanager:REGION:ACCOUNT:secret:NAME-SUFFIX".
	if prefix, name, ok := strings.Cut(secretID, arnSecretMarker); ok {
		// The region and account have to be the secret's own.
		if secret, exists := m.Secrets[name]; exists && strings.HasPrefix(secret.ARN, prefix+arnSecretMarker) {
			return m.liveOrNil(secret)
		}
	}

	return nil
}

// findAccessibleSecret finds a secret that is not scheduled for deletion. The
// caller must hold the lock.
func (m *MemoryStorage) findAccessibleSecret(secretID string) (*Secret, error) {
	secret := m.findSecret(secretID)
	if secret == nil {
		return nil, secretNotFoundError(secretID)
	}

	if secret.DeletedDate != nil {
		return nil, errMarkedForDeletion()
	}

	return secret, nil
}

// liveOrNil hides a secret whose recovery window has elapsed.
func (m *MemoryStorage) liveOrNil(secret *Secret) *Secret {
	if m.expired(secret) {
		return nil
	}

	return secret
}

// GetResourcePolicy returns the resource policy for a secret.
func (m *MemoryStorage) GetResourcePolicy(_ context.Context, secretID string) (*Secret, string, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	secret, err := m.findAccessibleSecret(secretID)
	if err != nil {
		return nil, "", err
	}

	return secret.clone(), m.Policies[secret.Name], nil
}

// PutResourcePolicy attaches a resource policy to a secret.
func (m *MemoryStorage) PutResourcePolicy(_ context.Context, secretID, policy string) (*Secret, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	secret, err := m.findAccessibleSecret(secretID)
	if err != nil {
		return nil, err
	}

	m.Policies[secret.Name] = policy

	m.saveLocked()

	return secret.clone(), nil
}

// DeleteResourcePolicy removes the resource policy from a secret.
func (m *MemoryStorage) DeleteResourcePolicy(_ context.Context, secretID string) (*Secret, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	secret, err := m.findAccessibleSecret(secretID)
	if err != nil {
		return nil, err
	}

	delete(m.Policies, secret.Name)

	m.saveLocked()

	return secret.clone(), nil
}

// primaryRegion returns the Region that new secrets are created in.
func primaryRegion() string {
	if region := os.Getenv("AWS_DEFAULT_REGION"); region != "" {
		return region
	}

	return defaultRegion
}

// buildARN builds an ARN for a secret.
func (m *MemoryStorage) buildARN(name string) string {
	suffix := uuid.New().String()[:6]

	return fmt.Sprintf("arn:aws:secretsmanager:%s:%s%s%s-%s",
		primaryRegion(), service.AccountID(), arnSecretMarker, name, suffix)
}
