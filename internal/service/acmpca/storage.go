package acmpca

import (
	"context"
	"crypto"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/sivchari/kumo/internal/service"
	"github.com/sivchari/kumo/internal/storage"
)

// storageName is the name of the snapshot file under KUMO_DATA_DIR.
const storageName = "acmpca"

// defaultRegion is the region of CA ARNs when AWS_DEFAULT_REGION is not set.
const defaultRegion = "us-east-1"

// CA statuses.
const (
	statusPendingCertificate = "PENDING_CERTIFICATE"
	statusActive             = "ACTIVE"
	statusDisabled           = "DISABLED"
	statusExpired            = "EXPIRED"
	statusDeleted            = "DELETED"
)

// CA types.
const (
	caTypeRoot        = "ROOT"
	caTypeSubordinate = "SUBORDINATE"
)

// CA usage modes.
const (
	usageGeneralPurpose = "GENERAL_PURPOSE"
	usageShortLived     = "SHORT_LIVED_CERTIFICATE"
)

// Key storage security standards.
const (
	securityFIPS2 = "FIPS_140_2_LEVEL_2_OR_HIGHER"
	securityFIPS3 = "FIPS_140_2_LEVEL_3_OR_HIGHER"
	securityCCPC  = "CCPC_LEVEL_1_OR_HIGHER"
)

// Quotas and windows documented for AWS Private CA.
const (
	// maxCertificateAuthorities is the default quota of CAs per account and
	// Region. CAs in the DELETED state count until they are permanently deleted.
	maxCertificateAuthorities = 200
	// idempotencyWindow is how long an idempotency token is remembered.
	idempotencyWindow = 5 * time.Minute
	// maxIdempotencyTokenLength is the longest idempotency token.
	maxIdempotencyTokenLength = 36
	// defaultDeletionDays, minDeletionDays and maxDeletionDays bound the
	// period a deleted CA can be restored.
	defaultDeletionDays = 30
	minDeletionDays     = 7
	maxDeletionDays     = 30
	hoursPerDay         = 24
)

// caARNPattern is the shape the API accepts for any ARN argument.
var caARNPattern = regexp.MustCompile(`^arn:[\w+=/,.@-]+:[\w+=/,.@-]+:[\w+=/,.@-]*:[0-9]+:[\w+=,.@-]+(/[\w+=,.@-]+)*$`)

// minARNLength and maxARNLength bound the length of an ARN argument.
const (
	minARNLength = 5
	maxARNLength = 200
)

// Storage defines the AWS Private CA operations.
type Storage interface {
	CreateCertificateAuthority(ctx context.Context, in *CreateCertificateAuthorityInput) (*CreateCertificateAuthorityOutput, error)
	DescribeCertificateAuthority(ctx context.Context, in *DescribeCertificateAuthorityInput) (*DescribeCertificateAuthorityOutput, error)
	ListCertificateAuthorities(ctx context.Context, in *ListCertificateAuthoritiesInput) (*ListCertificateAuthoritiesOutput, error)
	UpdateCertificateAuthority(ctx context.Context, in *UpdateCertificateAuthorityInput) (*Empty, error)
	DeleteCertificateAuthority(ctx context.Context, in *DeleteCertificateAuthorityInput) (*Empty, error)
	RestoreCertificateAuthority(ctx context.Context, in *RestoreCertificateAuthorityInput) (*Empty, error)
	GetCertificateAuthorityCsr(ctx context.Context, in *GetCertificateAuthorityCsrInput) (*GetCertificateAuthorityCsrOutput, error)
	ImportCertificateAuthorityCertificate(ctx context.Context, in *ImportCertificateAuthorityCertificateInput) (*Empty, error)
	GetCertificateAuthorityCertificate(ctx context.Context, in *GetCertificateAuthorityCertificateInput) (*GetCertificateAuthorityCertificateOutput, error)
	IssueCertificate(ctx context.Context, in *IssueCertificateInput) (*IssueCertificateOutput, error)
	GetCertificate(ctx context.Context, in *GetCertificateInput) (*GetCertificateOutput, error)
	RevokeCertificate(ctx context.Context, in *RevokeCertificateInput) (*Empty, error)
	CreateCertificateAuthorityAuditReport(ctx context.Context, in *CreateCertificateAuthorityAuditReportInput) (*CreateCertificateAuthorityAuditReportOutput, error)
	DescribeCertificateAuthorityAuditReport(ctx context.Context, in *DescribeCertificateAuthorityAuditReportInput) (*DescribeCertificateAuthorityAuditReportOutput, error)
	CreatePermission(ctx context.Context, in *CreatePermissionInput) (*Empty, error)
	DeletePermission(ctx context.Context, in *DeletePermissionInput) (*Empty, error)
	ListPermissions(ctx context.Context, in *ListPermissionsInput) (*ListPermissionsOutput, error)
	PutPolicy(ctx context.Context, in *PutPolicyInput) (*Empty, error)
	GetPolicy(ctx context.Context, in *GetPolicyInput) (*GetPolicyOutput, error)
	DeletePolicy(ctx context.Context, in *DeletePolicyInput) (*Empty, error)
	TagCertificateAuthority(ctx context.Context, in *TagCertificateAuthorityInput) (*Empty, error)
	UntagCertificateAuthority(ctx context.Context, in *UntagCertificateAuthorityInput) (*Empty, error)
	ListTags(ctx context.Context, in *ListTagsInput) (*ListTagsOutput, error)
}

// Option configures a MemoryStorage.
type Option func(*MemoryStorage)

// WithDataDir enables persistent storage in the specified directory.
func WithDataDir(dir string) Option {
	return func(s *MemoryStorage) {
		s.dataDir = dir
	}
}

// tokenEntry remembers the resource an idempotency token created.
type tokenEntry struct {
	Arn string    `json:"arn"`
	At  time.Time `json:"at"`
}

// issuedCert is a certificate a CA issued, with its revocation state.
type issuedCert struct {
	Arn              string     `json:"arn"`
	Serial           string     `json:"serial"`
	Certificate      string     `json:"certificate"`
	Subject          string     `json:"subject"`
	TemplateArn      string     `json:"templateArn"`
	NotBefore        time.Time  `json:"notBefore"`
	NotAfter         time.Time  `json:"notAfter"`
	IssuedAt         time.Time  `json:"issuedAt"`
	RevokedAt        *time.Time `json:"revokedAt,omitempty"`
	RevocationReason string     `json:"revocationReason,omitempty"`
	SelfSigned       bool       `json:"selfSigned"`
}

// auditReport is a generated audit report.
type auditReport struct {
	ID        string    `json:"id"`
	Bucket    string    `json:"bucket"`
	Key       string    `json:"key"`
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"createdAt"`
}

// authority is a private CA with everything that belongs to it.
type authority struct {
	CA CertificateAuthority `json:"ca"`
	// Key is the CA private key, a PKCS #8 PEM block.
	Key string `json:"key"`
	// Subject is the DER distinguished name the CA signs as.
	Subject     []byte `json:"subject"`
	CSR         string `json:"csr"`
	Certificate string `json:"certificate,omitempty"`
	Chain       string `json:"chain,omitempty"`
	// PreviousStatus is the status a deleted CA returns to when restored.
	PreviousStatus string `json:"previousStatus,omitempty"`
	// DisabledBeforeExpiry keeps a CA disabled when it expired that way: a new
	// certificate returns it to DISABLED rather than ACTIVE.
	DisabledBeforeExpiry bool                    `json:"disabledBeforeExpiry,omitempty"`
	Tags                 []Tag                   `json:"tags,omitempty"`
	Permissions          []Permission            `json:"permissions,omitempty"`
	Policy               *string                 `json:"policy,omitempty"`
	Certs                map[string]*issuedCert  `json:"certs"`
	IssueTokens          map[string]tokenEntry   `json:"issueTokens"`
	Reports              map[string]*auditReport `json:"reports"`
}

// MemoryStorage implements Storage with in-memory data structures.
type MemoryStorage struct {
	mu sync.Mutex
	// crlMu serializes CRL publication.
	crlMu       sync.Mutex
	Authorities map[string]*authority `json:"authorities"`
	// CreateTokens maps a CreateCertificateAuthority idempotency token to the
	// CA it created.
	CreateTokens map[string]tokenEntry `json:"createTokens"`
	dataDir      string
	region       string
	now          func() time.Time
	objects      ObjectStore
	newKey       func(keyAlgorithm string) (crypto.Signer, error)
}

// Compile-time interface checks.
var (
	_ Storage          = (*MemoryStorage)(nil)
	_ json.Marshaler   = (*MemoryStorage)(nil)
	_ json.Unmarshaler = (*MemoryStorage)(nil)
)

// NewMemoryStorage creates a new in-memory storage. CA ARNs carry the region
// from AWS_DEFAULT_REGION, or defaultRegion when it is not set.
func NewMemoryStorage(opts ...Option) *MemoryStorage {
	region := os.Getenv("AWS_DEFAULT_REGION")
	if region == "" {
		region = defaultRegion
	}

	s := &MemoryStorage{
		Authorities:  make(map[string]*authority),
		CreateTokens: make(map[string]tokenEntry),
		region:       region,
		now:          time.Now,
		newKey:       generateKey,
	}
	for _, o := range opts {
		o(s)
	}

	if s.dataDir != "" {
		_ = storage.Load(s.dataDir, storageName, s)
	}

	return s
}

// SetObjectStore gives audit reports an object store to be written to.
func (s *MemoryStorage) SetObjectStore(objects ObjectStore) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.objects = objects
}

// MarshalJSON serializes the storage state to JSON.
func (s *MemoryStorage) MarshalJSON() ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	// A snapshot keeps no token past its window.
	s.pruneTokens(s.CreateTokens)

	for _, a := range s.Authorities {
		s.pruneTokens(a.IssueTokens)
	}

	type alias MemoryStorage

	data, err := json.Marshal((*alias)(s))
	if err != nil {
		return nil, fmt.Errorf("failed to marshal: %w", err)
	}

	return data, nil
}

// UnmarshalJSON restores the storage state from JSON.
func (s *MemoryStorage) UnmarshalJSON(data []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	type alias MemoryStorage

	if err := json.Unmarshal(data, (*alias)(s)); err != nil {
		return fmt.Errorf("failed to unmarshal: %w", err)
	}

	if s.Authorities == nil {
		s.Authorities = make(map[string]*authority)
	}

	if s.CreateTokens == nil {
		s.CreateTokens = make(map[string]tokenEntry)
	}

	for _, a := range s.Authorities {
		a.initMaps()
	}

	return nil
}

// initMaps makes the maps of an authority loaded from a snapshot usable.
func (a *authority) initMaps() {
	if a.Certs == nil {
		a.Certs = make(map[string]*issuedCert)
	}

	if a.IssueTokens == nil {
		a.IssueTokens = make(map[string]tokenEntry)
	}

	if a.Reports == nil {
		a.Reports = make(map[string]*auditReport)
	}
}

// saveLocked schedules a snapshot while the caller holds the lock.
func (s *MemoryStorage) saveLocked() {
	if s.dataDir == "" {
		return
	}

	storage.ScheduleSave(s.dataDir, storageName, s.MarshalJSON)
}

// Close saves the storage state to disk if persistence is enabled.
func (s *MemoryStorage) Close() error {
	if s.dataDir == "" {
		return nil
	}

	if err := storage.Save(s.dataDir, storageName, s); err != nil {
		return fmt.Errorf("failed to save: %w", err)
	}

	return nil
}

// caARN returns the ARN of the CA with the given ID.
func (s *MemoryStorage) caARN(id string) string {
	return fmt.Sprintf("arn:aws:acm-pca:%s:%s:certificate-authority/%s", s.region, service.AccountID(), id)
}

// checkARN validates the shape of an ARN argument naming a CA.
func checkARN(arn string) error {
	if len(arn) < minARNLength || len(arn) > maxARNLength || !caARNPattern.MatchString(arn) {
		return newError(errInvalidArn, "The ARN %q is not valid", arn)
	}

	parts := strings.SplitN(arn, ":", 6)
	if parts[2] != "acm-pca" || !strings.HasPrefix(parts[5], "certificate-authority/") {
		return newError(errInvalidArn, "The ARN %q does not name a certificate authority", arn)
	}

	return nil
}

// authorityLocked returns the CA with the given ARN, bringing its status up
// to date: a deleted CA past its restoration period is gone, and a CA whose
// certificate has expired is EXPIRED.
func (s *MemoryStorage) authorityLocked(arn string) (*authority, error) {
	if err := checkARN(arn); err != nil {
		return nil, err
	}

	a, ok := s.Authorities[arn]
	if !ok {
		return nil, caNotFound(arn)
	}

	if s.refreshLocked(a) {
		return nil, caNotFound(arn)
	}

	return a, nil
}

// refreshLocked applies the passage of time to a. It reports whether a was
// permanently deleted.
func (s *MemoryStorage) refreshLocked(a *authority) bool {
	now := s.now()

	switch a.CA.Status {
	case statusDeleted:
		if a.CA.RestorableUntil != nil && now.After(time.Time(*a.CA.RestorableUntil)) {
			delete(s.Authorities, a.CA.Arn)
			s.saveLocked()

			return true
		}
	case statusActive, statusDisabled:
		if a.CA.NotAfter != nil && now.After(time.Time(*a.CA.NotAfter)) {
			a.DisabledBeforeExpiry = a.CA.Status == statusDisabled
			a.setStatus(statusExpired, time.Time(*a.CA.NotAfter))
		}
	}

	return false
}

// setStatus moves a to status at the given time.
func (a *authority) setStatus(status string, at time.Time) {
	a.CA.Status = status
	a.CA.LastStateChangeAt = timestampOf(at)
}

// usableLocked returns the CA with the given ARN, or an InvalidState error if
// it is deleted.
func (s *MemoryStorage) usableLocked(arn string) (*authority, error) {
	a, err := s.authorityLocked(arn)
	if err != nil {
		return nil, err
	}

	if a.CA.Status == statusDeleted {
		return nil, newError(errInvalidState, "The certificate authority %s is in the DELETED state", arn)
	}

	return a, nil
}

// checkToken validates an idempotency token.
func checkToken(token string) error {
	if len(token) > maxIdempotencyTokenLength {
		return newError(errInvalidArgs, "IdempotencyToken must be at most %d characters", maxIdempotencyTokenLength)
	}

	return nil
}

// recentToken returns the resource a token created if it is still remembered.
func (s *MemoryStorage) recentToken(tokens map[string]tokenEntry, token string) (tokenEntry, bool) {
	entry, ok := tokens[token]
	if !ok || token == "" || s.expiredToken(entry) {
		return tokenEntry{}, false
	}

	return entry, true
}

// rememberToken records that token created arn, unless there is no token.
func (s *MemoryStorage) rememberToken(tokens map[string]tokenEntry, token, arn string) {
	s.pruneTokens(tokens)

	if token != "" {
		tokens[token] = tokenEntry{Arn: arn, At: s.now()}
	}
}

// pruneTokens forgets the tokens older than the idempotency window.
func (s *MemoryStorage) pruneTokens(tokens map[string]tokenEntry) {
	maps.DeleteFunc(tokens, func(_ string, entry tokenEntry) bool { return s.expiredToken(entry) })
}

// expiredToken reports whether the idempotency window of entry has passed.
func (s *MemoryStorage) expiredToken(entry tokenEntry) bool {
	return s.now().Sub(entry.At) > idempotencyWindow
}

// CreateCertificateAuthority creates a CA in the PENDING_CERTIFICATE state.
//
// AWS creates a CA asynchronously, through CREATING; kumo creates it
// immediately because the key and CSR are generated inline.
func (s *MemoryStorage) CreateCertificateAuthority(_ context.Context, in *CreateCertificateAuthorityInput) (*CreateCertificateAuthorityOutput, error) {
	plan, err := planCreate(in)
	if err != nil {
		return nil, err
	}

	if arn, ok := s.createdByToken(in.IdempotencyToken); ok {
		return &CreateCertificateAuthorityOutput{CertificateAuthorityArn: arn}, nil
	}

	a, err := s.newAuthority(in, plan)
	if err != nil {
		return nil, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if entry, ok := s.recentToken(s.CreateTokens, in.IdempotencyToken); ok {
		if _, exists := s.Authorities[entry.Arn]; exists {
			return &CreateCertificateAuthorityOutput{CertificateAuthorityArn: entry.Arn}, nil
		}
	}

	// Listing first drops the CAs whose restoration period has ended.
	if len(s.listLocked()) >= maxCertificateAuthorities {
		return nil, newError(errLimitExceeded, "The quota of %d certificate authorities has been reached", maxCertificateAuthorities)
	}

	s.Authorities[a.CA.Arn] = a

	s.rememberToken(s.CreateTokens, in.IdempotencyToken, a.CA.Arn)

	s.saveLocked()

	return &CreateCertificateAuthorityOutput{CertificateAuthorityArn: a.CA.Arn}, nil
}

// createdByToken returns the ARN of a CA a still-remembered token created.
func (s *MemoryStorage) createdByToken(token string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	entry, ok := s.recentToken(s.CreateTokens, token)
	if !ok {
		return "", false
	}

	if _, exists := s.Authorities[entry.Arn]; !exists {
		return "", false
	}

	return entry.Arn, true
}

// newAuthority generates the key and CSR of a new CA.
func (s *MemoryStorage) newAuthority(in *CreateCertificateAuthorityInput, plan *createPlan) (*authority, error) {
	key, err := s.newKey(in.CertificateAuthorityConfiguration.KeyAlgorithm)
	if err != nil {
		return nil, fmt.Errorf("create certificate authority failed: %w", err)
	}

	keyPEM, err := marshalKey(key)
	if err != nil {
		return nil, fmt.Errorf("create certificate authority failed: %w", err)
	}

	csrDER, err := buildCSR(key, plan.subject, plan.signing.algorithm, in.CertificateAuthorityConfiguration.CsrExtensions)
	if err != nil {
		return nil, err
	}

	now := s.now().UTC().Truncate(time.Second)
	arn := s.caARN(uuid.New().String())

	return &authority{
		CA: CertificateAuthority{
			Arn:                               arn,
			CertificateAuthorityConfiguration: in.CertificateAuthorityConfiguration,
			CreatedAt:                         timestampOf(now),
			KeyStorageSecurityStandard:        plan.security,
			LastStateChangeAt:                 timestampOf(now),
			OwnerAccount:                      service.AccountID(),
			RevocationConfiguration:           plan.revocation,
			Status:                            statusPendingCertificate,
			Type:                              in.CertificateAuthorityType,
			UsageMode:                         plan.usage,
		},
		Key:         keyPEM,
		Subject:     plan.subject,
		CSR:         encodePEM(pemCSR, csrDER),
		Tags:        plan.tags,
		Certs:       make(map[string]*issuedCert),
		IssueTokens: make(map[string]tokenEntry),
		Reports:     make(map[string]*auditReport),
	}, nil
}

// DescribeCertificateAuthority returns a CA.
func (s *MemoryStorage) DescribeCertificateAuthority(_ context.Context, in *DescribeCertificateAuthorityInput) (*DescribeCertificateAuthorityOutput, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	a, err := s.authorityLocked(in.CertificateAuthorityArn)
	if err != nil {
		return nil, err
	}

	ca := a.CA

	return &DescribeCertificateAuthorityOutput{CertificateAuthority: &ca}, nil
}

// ListCertificateAuthorities lists the CAs of the account, oldest first.
func (s *MemoryStorage) ListCertificateAuthorities(_ context.Context, in *ListCertificateAuthoritiesInput) (*ListCertificateAuthoritiesOutput, error) {
	if in.ResourceOwner != "" && in.ResourceOwner != resourceOwnerSelf && in.ResourceOwner != resourceOwnerOthers {
		return nil, newError(errInvalidArgs, "ResourceOwner must be %s or %s", resourceOwnerSelf, resourceOwnerOthers)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	var all []CertificateAuthority

	if in.ResourceOwner != resourceOwnerOthers {
		all = s.listLocked()
	}

	page, next, err := paginate(all, in.MaxResults, in.NextToken, maxListCertificateAuthorities)
	if err != nil {
		return nil, err
	}

	return &ListCertificateAuthoritiesOutput{CertificateAuthorities: page, NextToken: next}, nil
}

// listLocked returns every CA ordered by creation time.
func (s *MemoryStorage) listLocked() []CertificateAuthority {
	authorities := make([]*authority, 0, len(s.Authorities))
	for _, a := range s.Authorities {
		authorities = append(authorities, a)
	}

	live := authorities[:0]

	for _, a := range authorities {
		if !s.refreshLocked(a) {
			live = append(live, a)
		}
	}

	sort.Slice(live, func(i, j int) bool {
		ti, tj := time.Time(*live[i].CA.CreatedAt), time.Time(*live[j].CA.CreatedAt)
		if !ti.Equal(tj) {
			return ti.Before(tj)
		}

		return live[i].CA.Arn < live[j].CA.Arn
	})

	out := make([]CertificateAuthority, 0, len(live))
	for _, a := range live {
		out = append(out, a.CA)
	}

	return out
}

// UpdateCertificateAuthority changes the status or revocation configuration
// of an ACTIVE or DISABLED CA.
func (s *MemoryStorage) UpdateCertificateAuthority(ctx context.Context, in *UpdateCertificateAuthorityInput) (*Empty, error) {
	if err := s.update(in); err != nil {
		return nil, err
	}

	s.publishCRL(ctx, in.CertificateAuthorityArn)

	return &Empty{}, nil
}

// update applies an UpdateCertificateAuthority request.
func (s *MemoryStorage) update(in *UpdateCertificateAuthorityInput) error {
	if in.Status != "" && in.Status != statusActive && in.Status != statusDisabled {
		return newError(errInvalidArgs, "Status must be %s or %s", statusActive, statusDisabled)
	}

	var revocation *RevocationConfiguration

	if in.RevocationConfiguration != nil {
		normalized, err := normalizeRevocation(in.RevocationConfiguration)
		if err != nil {
			return err
		}

		revocation = normalized
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	a, err := s.authorityLocked(in.CertificateAuthorityArn)
	if err != nil {
		return err
	}

	if a.CA.Status != statusActive && a.CA.Status != statusDisabled {
		// The AWS provider ignores this exact message when it deletes a CA
		// that was never activated.
		return newError(errInvalidState, "The certificate authority must be in the %s or %s state to be updated, but is %s",
			statusActive, statusDisabled, a.CA.Status)
	}

	if revocation != nil {
		a.CA.RevocationConfiguration = revocation
	}

	if in.Status != "" && in.Status != a.CA.Status {
		a.setStatus(in.Status, s.now().UTC().Truncate(time.Second))
	}

	s.saveLocked()

	return nil
}

// DeleteCertificateAuthority marks a CA DELETED; it can be restored until the
// permanent deletion period has passed.
func (s *MemoryStorage) DeleteCertificateAuthority(_ context.Context, in *DeleteCertificateAuthorityInput) (*Empty, error) {
	days := int32(defaultDeletionDays)

	if in.PermanentDeletionTimeInDays != nil {
		days = *in.PermanentDeletionTimeInDays
	}

	if days < minDeletionDays || days > maxDeletionDays {
		return nil, newError(errInvalidArgs, "PermanentDeletionTimeInDays must be between %d and %d", minDeletionDays, maxDeletionDays)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	a, err := s.authorityLocked(in.CertificateAuthorityArn)
	if err != nil {
		return nil, err
	}

	switch a.CA.Status {
	case statusPendingCertificate, statusDisabled, statusExpired:
	default:
		return nil, newError(errInvalidState, "The certificate authority is %s and cannot be deleted; a CA must be disabled first", a.CA.Status)
	}

	now := s.now().UTC().Truncate(time.Second)
	a.PreviousStatus = a.CA.Status
	a.setStatus(statusDeleted, now)
	a.CA.RestorableUntil = timestampOf(now.Add(time.Duration(days) * hoursPerDay * time.Hour))

	s.saveLocked()

	return &Empty{}, nil
}

// RestoreCertificateAuthority returns a DELETED CA to the status it had
// before it was deleted.
func (s *MemoryStorage) RestoreCertificateAuthority(_ context.Context, in *RestoreCertificateAuthorityInput) (*Empty, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	a, err := s.authorityLocked(in.CertificateAuthorityArn)
	if err != nil {
		return nil, err
	}

	if a.CA.Status != statusDeleted {
		return nil, newError(errInvalidState, "Only a certificate authority in the DELETED state can be restored, but this one is %s", a.CA.Status)
	}

	a.setStatus(a.PreviousStatus, s.now().UTC().Truncate(time.Second))
	a.CA.RestorableUntil = nil
	a.PreviousStatus = ""

	s.refreshLocked(a)
	s.saveLocked()

	return &Empty{}, nil
}

// GetCertificateAuthorityCsr returns the CSR of a CA.
func (s *MemoryStorage) GetCertificateAuthorityCsr(_ context.Context, in *GetCertificateAuthorityCsrInput) (*GetCertificateAuthorityCsrOutput, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	a, err := s.usableLocked(in.CertificateAuthorityArn)
	if err != nil {
		return nil, err
	}

	return &GetCertificateAuthorityCsrOutput{Csr: a.CSR}, nil
}

// GetCertificateAuthorityCertificate returns the certificate and chain of a
// CA that has had one imported.
func (s *MemoryStorage) GetCertificateAuthorityCertificate(_ context.Context, in *GetCertificateAuthorityCertificateInput) (*GetCertificateAuthorityCertificateOutput, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	a, err := s.usableLocked(in.CertificateAuthorityArn)
	if err != nil {
		return nil, err
	}

	if a.Certificate == "" {
		return nil, newError(errInvalidState, "The certificate authority %s has no certificate yet", in.CertificateAuthorityArn)
	}

	return &GetCertificateAuthorityCertificateOutput{Certificate: a.Certificate, CertificateChain: a.Chain}, nil
}
