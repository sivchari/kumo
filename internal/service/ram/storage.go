package ram

import (
	"context"
	"encoding/json"
	"fmt"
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

// Statuses of resource shares and their associations.
const (
	statusActive        = "ACTIVE"
	statusDeleted       = "DELETED"
	statusAssociated    = "ASSOCIATED"
	statusDisassociated = "DISASSOCIATED"
)

const (
	defaultRegion = "us-east-1"
	// deletedRetention is how long a deleted share stays visible, as in AWS.
	deletedRetention = 2 * time.Hour
	// tokenRetention is how long a client token is remembered.
	tokenRetention = 24 * time.Hour
)

// Association is a principal, resource or source of a resource share.
type Association struct {
	Type      string    `json:"type"`
	Entity    string    `json:"entity"`
	Status    string    `json:"status"`
	External  bool      `json:"external"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// SharePermission is a managed permission attached to a resource share.
type SharePermission struct {
	ARN       string    `json:"arn"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// Share is a resource share with what belongs to it.
type Share struct {
	ARN                     string            `json:"arn"`
	Name                    string            `json:"name"`
	Owner                   string            `json:"owner"`
	AllowExternalPrincipals bool              `json:"allowExternalPrincipals"`
	RetainSharing           *bool             `json:"retainSharing,omitempty"`
	Status                  string            `json:"status"`
	CreatedAt               time.Time         `json:"createdAt"`
	UpdatedAt               time.Time         `json:"updatedAt"`
	Tags                    []Tag             `json:"tags"`
	Associations            []Association     `json:"associations"`
	Permissions             []SharePermission `json:"permissions"`
}

// ShareSpec is what a new resource share is made of. Its entities are parsed
// and its permissions are in the catalog.
type ShareSpec struct {
	Name                    string
	AllowExternalPrincipals bool
	RetainSharing           *bool
	Tags                    []Tag
	PermissionARNs          []string
	Entities                []entity
}

type tokenRecord struct {
	Fingerprint string          `json:"fingerprint"`
	Response    json.RawMessage `json:"response"`
	At          time.Time       `json:"at"`
}

// Storage is the AWS RAM storage. Its methods return copies and change either
// everything they were asked to or nothing.
type Storage interface {
	// Shares returns every resource share, oldest first.
	Shares(ctx context.Context) []Share
	Share(ctx context.Context, arn string) (Share, *Error)
	CreateResourceShare(ctx context.Context, spec *ShareSpec) (Share, *Error)
	UpdateResourceShare(ctx context.Context, arn, name string, allowExternal *bool) (Share, *Error)
	DeleteResourceShare(ctx context.Context, arn string) *Error
	AssociateResourceShare(ctx context.Context, arn string, entities []entity) (Share, *Error)
	DisassociateResourceShare(ctx context.Context, arn string, entities []entity) (Share, *Error)
	AssociateResourceSharePermission(ctx context.Context, arn string, permission *managedPermission, replace bool) *Error
	DisassociateResourceSharePermission(ctx context.Context, arn string, permission *managedPermission) *Error
	TagResourceShare(ctx context.Context, arn string, tags []Tag) *Error
	UntagResourceShare(ctx context.Context, arn string, keys []string) *Error

	// Replay returns the response remembered for key, or nil when there is
	// none. conflict says that key was used for a request with another
	// fingerprint.
	Replay(ctx context.Context, key, fingerprint string) (response json.RawMessage, conflict bool)
	Remember(ctx context.Context, key, fingerprint string, response json.RawMessage)
}

// Option is a configuration option for MemoryStorage.
type Option func(*MemoryStorage)

// WithDataDir enables persistent storage in the specified directory.
func WithDataDir(dir string) Option {
	return func(s *MemoryStorage) {
		s.dataDir = dir
	}
}

var (
	_ Storage          = (*MemoryStorage)(nil)
	_ json.Marshaler   = (*MemoryStorage)(nil)
	_ json.Unmarshaler = (*MemoryStorage)(nil)
)

// MemoryStorage implements Storage with in-memory data.
type MemoryStorage struct {
	mu             sync.RWMutex           `json:"-"`
	ResourceShares map[string]*Share      `json:"resourceShares"`
	ClientTokens   map[string]tokenRecord `json:"clientTokens"`
	region         string
	dataDir        string
	now            func() time.Time
}

// NewMemoryStorage creates a new MemoryStorage.
func NewMemoryStorage(opts ...Option) *MemoryStorage {
	region := os.Getenv("AWS_DEFAULT_REGION")
	if region == "" {
		region = defaultRegion
	}

	s := &MemoryStorage{
		ResourceShares: make(map[string]*Share),
		ClientTokens:   make(map[string]tokenRecord),
		region:         region,
		now:            time.Now,
	}

	for _, o := range opts {
		o(s)
	}

	if s.dataDir != "" {
		_ = storage.Load(s.dataDir, serviceName, s)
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

	if m.ResourceShares == nil {
		m.ResourceShares = make(map[string]*Share)
	}

	if m.ClientTokens == nil {
		m.ClientTokens = make(map[string]tokenRecord)
	}

	maps.DeleteFunc(m.ResourceShares, func(_ string, share *Share) bool { return share == nil })

	return nil
}

// Close saves the storage state to disk if persistence is enabled.
func (m *MemoryStorage) Close() error {
	if m.dataDir == "" {
		return nil
	}

	if err := storage.Save(m.dataDir, serviceName, m); err != nil {
		return fmt.Errorf("failed to save: %w", err)
	}

	return nil
}

// saveLocked schedules a snapshot while the caller holds the lock.
func (m *MemoryStorage) saveLocked() {
	if m.dataDir == "" {
		return
	}

	storage.ScheduleSave(m.dataDir, serviceName, m.MarshalJSON)
}

// expired reports whether a deleted share is no longer visible.
func (m *MemoryStorage) expired(share *Share) bool {
	return share.Status == statusDeleted && m.now().Sub(share.UpdatedAt) >= deletedRetention
}

func (m *MemoryStorage) lookupLocked(arn string) (*Share, *Error) {
	share, ok := m.ResourceShares[arn]
	if !ok || m.expired(share) {
		return nil, newError(errUnknownResource, "ResourceShare %s could not be found.", arn)
	}

	return share, nil
}

// change runs fn on the share arn and saves what it did. A share that is not
// active is refused with inactiveCode, which differs between operations. fn
// leaves the share as it was when it fails.
func (m *MemoryStorage) change(
	arn, inactiveCode string, fn func(share *Share, now time.Time) *Error,
) (Share, *Error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	share, err := m.lookupLocked(arn)
	if err != nil {
		return Share{}, err
	}

	if share.Status != statusActive {
		return Share{}, newError(inactiveCode, "ResourceShare %s is %s.", arn, share.Status)
	}

	now := m.now().UTC()
	if err := fn(share, now); err != nil {
		return Share{}, err
	}

	m.saveLocked()

	return share.clone(), nil
}

func (s *Share) clone() Share {
	out := *s
	out.Tags = slices.Clone(s.Tags)
	out.Associations = slices.Clone(s.Associations)
	out.Permissions = slices.Clone(s.Permissions)

	if s.RetainSharing != nil {
		retain := *s.RetainSharing
		out.RetainSharing = &retain
	}

	return out
}

// Shares returns every resource share, oldest first.
func (m *MemoryStorage) Shares(_ context.Context) []Share {
	m.mu.RLock()
	defer m.mu.RUnlock()

	shares := make([]Share, 0, len(m.ResourceShares))

	for _, share := range m.ResourceShares {
		if !m.expired(share) {
			shares = append(shares, share.clone())
		}
	}

	slices.SortFunc(shares, func(a, b Share) int {
		if c := a.CreatedAt.Compare(b.CreatedAt); c != 0 {
			return c
		}

		return strings.Compare(a.ARN, b.ARN)
	})

	return shares
}

// Share returns the resource share arn.
func (m *MemoryStorage) Share(_ context.Context, arn string) (Share, *Error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	share, err := m.lookupLocked(arn)
	if err != nil {
		return Share{}, err
	}

	return share.clone(), nil
}

// CreateResourceShare creates a resource share with its associations.
func (m *MemoryStorage) CreateResourceShare(_ context.Context, spec *ShareSpec) (Share, *Error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	now := m.now().UTC()
	accountID := service.AccountID()
	share := &Share{
		ARN:                     fmt.Sprintf("arn:aws:ram:%s:%s:resource-share/%s", m.region, accountID, uuid.NewString()),
		Name:                    spec.Name,
		Owner:                   accountID,
		AllowExternalPrincipals: spec.AllowExternalPrincipals,
		RetainSharing:           spec.RetainSharing,
		Status:                  statusActive,
		CreatedAt:               now,
		UpdatedAt:               now,
		Tags:                    spec.Tags,
	}

	for _, arn := range spec.PermissionARNs {
		share.Permissions = append(share.Permissions, SharePermission{ARN: arn, UpdatedAt: now})
	}

	if err := share.associate(spec.Entities, now); err != nil {
		return Share{}, err
	}

	maps.DeleteFunc(m.ResourceShares, func(_ string, s *Share) bool { return m.expired(s) })
	m.ResourceShares[share.ARN] = share
	m.saveLocked()

	return share.clone(), nil
}

// associate adds the entities to the share, and the default permission of each
// resource type that has none yet. It changes nothing when it fails.
func (s *Share) associate(entities []entity, now time.Time) *Error {
	for _, e := range entities {
		if e.External && !s.AllowExternalPrincipals {
			return newError(errOperationNotPermitted,
				"The resource share does not allow external principals: %s", e.ID)
		}
	}

	for _, e := range entities {
		s.put(e, now)

		if e.Type == associationResource {
			s.attachDefaultPermission(e.ID, now)
		}
	}

	return nil
}

func (s *Share) find(e entity) *Association {
	i := slices.IndexFunc(s.Associations, func(a Association) bool {
		return a.Type == e.Type && a.Entity == e.ID
	})
	if i < 0 {
		return nil
	}

	return &s.Associations[i]
}

// put associates the entity, leaving one that is already associated as it is.
func (s *Share) put(e entity, now time.Time) {
	current := s.find(e)

	switch {
	case current == nil:
		s.Associations = append(s.Associations, Association{
			Type: e.Type, Entity: e.ID, Status: statusAssociated,
			External: e.External, CreatedAt: now, UpdatedAt: now,
		})
	case current.Status != statusAssociated:
		current.Status, current.CreatedAt, current.UpdatedAt = statusAssociated, now, now
	}
}

// permissionFor returns the index of the permission of the resource type.
func (s *Share) permissionFor(resourceType string) int {
	return slices.IndexFunc(s.Permissions, func(p SharePermission) bool {
		permission, ok := findPermission(p.ARN)

		return ok && permission.resourceType == resourceType
	})
}

func (s *Share) attachDefaultPermission(resourceARN string, now time.Time) {
	resourceType, ok := resourceTypeOf(resourceARN)
	if !ok || s.permissionFor(resourceType) >= 0 {
		return
	}

	if permission, ok := defaultPermission(resourceType); ok {
		s.Permissions = append(s.Permissions, SharePermission{ARN: permission.arn(), UpdatedAt: now})
	}
}

// UpdateResourceShare renames the share when name is not empty and changes
// whether it allows external principals when allowExternal is not nil.
func (m *MemoryStorage) UpdateResourceShare(
	_ context.Context, arn, name string, allowExternal *bool,
) (Share, *Error) {
	return m.change(arn, errOperationNotPermitted, func(share *Share, now time.Time) *Error {
		if allowExternal != nil && !*allowExternal && share.hasExternalPrincipal() {
			return newError(errOperationNotPermitted,
				"The resource share has external principals; disassociate them first.")
		}

		if name != "" {
			share.Name = name
		}

		if allowExternal != nil {
			share.AllowExternalPrincipals = *allowExternal
		}

		share.UpdatedAt = now

		return nil
	})
}

func (s *Share) hasExternalPrincipal() bool {
	return slices.ContainsFunc(s.Associations, func(a Association) bool {
		return a.External && a.Status == statusAssociated
	})
}

// DeleteResourceShare marks the share deleted and ends its associations.
func (m *MemoryStorage) DeleteResourceShare(_ context.Context, arn string) *Error {
	_, err := m.change(arn, errInvalidStateTransition, func(share *Share, now time.Time) *Error {
		share.Status, share.UpdatedAt = statusDeleted, now

		for i := range share.Associations {
			share.Associations[i].Status = statusDisassociated
			share.Associations[i].UpdatedAt = now
		}

		return nil
	})

	return err
}

// AssociateResourceShare adds the entities to the share.
func (m *MemoryStorage) AssociateResourceShare(
	_ context.Context, arn string, entities []entity,
) (Share, *Error) {
	return m.change(arn, errInvalidStateTransition, func(share *Share, now time.Time) *Error {
		if err := share.associate(entities, now); err != nil {
			return err
		}

		share.UpdatedAt = now

		return nil
	})
}

// DisassociateResourceShare ends the associations of the entities, all of which
// the share must have had.
func (m *MemoryStorage) DisassociateResourceShare(
	_ context.Context, arn string, entities []entity,
) (Share, *Error) {
	return m.change(arn, errInvalidStateTransition, func(share *Share, now time.Time) *Error {
		for _, e := range entities {
			if share.find(e) == nil {
				return newError(errUnknownResource, "%s is not associated with the resource share.", e.ID)
			}
		}

		if share.leavesServiceWithoutSource(entities) {
			return newError(errOperationNotPermitted,
				"At least one source must remain while service principals are associated.")
		}

		for _, e := range entities {
			association := share.find(e)
			association.Status, association.UpdatedAt = statusDisassociated, now
		}

		share.UpdatedAt = now

		return nil
	})
}

// leavesServiceWithoutSource reports whether disassociating entities takes the
// last source from a share that keeps a service principal.
func (s *Share) leavesServiceWithoutSource(entities []entity) bool {
	var sourceRemoved, sourceLeft, serviceLeft bool

	for _, a := range s.Associations {
		if a.Status != statusAssociated {
			continue
		}

		removed := slices.ContainsFunc(entities, func(e entity) bool { return e.Type == a.Type && e.ID == a.Entity })

		switch {
		case a.Type == associationSource:
			sourceRemoved = sourceRemoved || removed
			sourceLeft = sourceLeft || !removed
		case a.Type == associationPrincipal && servicePrincipalPattern.MatchString(a.Entity):
			serviceLeft = serviceLeft || !removed
		}
	}

	return sourceRemoved && !sourceLeft && serviceLeft
}

// AssociateResourceSharePermission attaches the permission; replace allows it
// to take the place of another one of the same resource type.
func (m *MemoryStorage) AssociateResourceSharePermission(
	_ context.Context, arn string, permission *managedPermission, replace bool,
) *Error {
	_, err := m.change(arn, errOperationNotPermitted, func(share *Share, now time.Time) *Error {
		attached := SharePermission{ARN: permission.arn(), UpdatedAt: now}

		switch i := share.permissionFor(permission.resourceType); {
		case i < 0:
			share.Permissions = append(share.Permissions, attached)
		case share.Permissions[i].ARN == attached.ARN:
		case replace:
			share.Permissions[i] = attached
		default:
			return newError(errInvalidParameter,
				"The resource share already has a permission for %s; set replace to change it.", permission.resourceType)
		}

		share.UpdatedAt = now

		return nil
	})

	return err
}

// DisassociateResourceSharePermission removes the permission of a resource
// type that the share has no resources of.
func (m *MemoryStorage) DisassociateResourceSharePermission(
	_ context.Context, arn string, permission *managedPermission,
) *Error {
	_, err := m.change(arn, errInvalidStateTransition, func(share *Share, now time.Time) *Error {
		i := slices.IndexFunc(share.Permissions, func(p SharePermission) bool { return p.ARN == permission.arn() })
		if i < 0 {
			return newError(errUnknownResource, "The permission is not associated with the resource share.")
		}

		if share.hasResourceOfType(permission.resourceType) {
			return newError(errOperationNotPermitted,
				"The resource share has resources of type %s.", permission.resourceType)
		}

		share.Permissions = slices.Delete(share.Permissions, i, i+1)
		share.UpdatedAt = now

		return nil
	})

	return err
}

func (s *Share) hasResourceOfType(resourceType string) bool {
	return slices.ContainsFunc(s.Associations, func(a Association) bool {
		if a.Type != associationResource || a.Status != statusAssociated {
			return false
		}

		t, _ := resourceTypeOf(a.Entity)

		return t == resourceType
	})
}

// TagResourceShare adds the tags, replacing the values of keys already there.
func (m *MemoryStorage) TagResourceShare(_ context.Context, arn string, tags []Tag) *Error {
	_, err := m.change(arn, errUnknownResource, func(share *Share, now time.Time) *Error {
		merged := mergeTags(share.Tags, tags)
		if len(merged) > maxTags {
			return newError(errTagLimitExceeded, "A resource share can have at most %d tags", maxTags)
		}

		share.Tags, share.UpdatedAt = merged, now

		return nil
	})

	return err
}

// UntagResourceShare removes the tags with the keys.
func (m *MemoryStorage) UntagResourceShare(_ context.Context, arn string, keys []string) *Error {
	_, err := m.change(arn, errUnknownResource, func(share *Share, now time.Time) *Error {
		share.Tags = slices.DeleteFunc(share.Tags, func(t Tag) bool { return slices.Contains(keys, t.Key) })
		share.UpdatedAt = now

		return nil
	})

	return err
}

// Replay returns the response remembered for key, or nil when there is none.
func (m *MemoryStorage) Replay(_ context.Context, key, fingerprint string) (json.RawMessage, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	record, ok := m.ClientTokens[key]
	if !ok || m.now().Sub(record.At) >= tokenRetention {
		return nil, false
	}

	if record.Fingerprint != fingerprint {
		return nil, true
	}

	return record.Response, false
}

// Remember keeps the response of the request made with key.
func (m *MemoryStorage) Remember(_ context.Context, key, fingerprint string, response json.RawMessage) {
	m.mu.Lock()
	defer m.mu.Unlock()

	now := m.now().UTC()
	maps.DeleteFunc(m.ClientTokens, func(_ string, r tokenRecord) bool { return now.Sub(r.At) >= tokenRetention })

	m.ClientTokens[key] = tokenRecord{Fingerprint: fingerprint, Response: response, At: now}
	m.saveLocked()
}
