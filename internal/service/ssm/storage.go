package ssm

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/sivchari/kumo/internal/service"
	"github.com/sivchari/kumo/internal/storage"
)

// Default values.
const (
	defaultRegion = "us-east-1"
	dataTypeText  = "text"
)

// Storage defines the SSM Parameter Store storage interface.
type Storage interface {
	PutParameter(ctx context.Context, req *PutParameterRequest) (*Parameter, error)
	GetParameter(ctx context.Context, name string) (*Parameter, error)
	GetParameters(ctx context.Context, names []string) ([]*Parameter, []string, error)
	GetParametersByPath(ctx context.Context, path string, recursive bool, maxResults int, nextToken string, filters ...ParameterFilter) ([]*Parameter, string, error)
	DeleteParameter(ctx context.Context, name string) error
	DeleteParameters(ctx context.Context, names []string) ([]string, []string, error)
	DescribeParameters(ctx context.Context, filters []ParameterFilter, maxResults int, nextToken string) ([]*Parameter, string, error)
	GetParameterHistory(ctx context.Context, name string, maxResults int, nextToken string) ([]*Parameter, string, error)
	LabelParameterVersion(ctx context.Context, name string, version *int64, labels []string) ([]string, int64, error)
	UnlabelParameterVersion(ctx context.Context, name string, version int64, labels []string) ([]string, []string, error)
	ListTagsForResource(ctx context.Context, resourceType, resourceID string) ([]Tag, error)
	AddTagsToResource(ctx context.Context, resourceType, resourceID string, tags []Tag) error
	RemoveTagsFromResource(ctx context.Context, resourceType, resourceID string, tagKeys []string) error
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
	mu         sync.RWMutex          `json:"-"`
	Parameters map[string]*Parameter `json:"parameters"`
	// History holds the versions of a parameter before the latest, oldest
	// first.
	History   map[string][]*Parameter `json:"history,omitempty"`
	Tags      map[string][]Tag        `json:"tags"`
	region    string
	accountID string
	dataDir   string
	// public is set by SetPublicParameters.
	public PublicParameterSource
}

// NewMemoryStorage creates a new in-memory storage.
func NewMemoryStorage(opts ...Option) *MemoryStorage {
	region := os.Getenv("AWS_DEFAULT_REGION")
	if region == "" {
		region = defaultRegion
	}

	s := &MemoryStorage{
		Parameters: make(map[string]*Parameter),
		History:    make(map[string][]*Parameter),
		Tags:       make(map[string][]Tag),
		region:     region,
		accountID:  service.AccountID(),
	}
	for _, o := range opts {
		o(s)
	}

	if s.dataDir != "" {
		_ = storage.Load(s.dataDir, "ssm", s)
	}

	return s
}

// MarshalJSON serializes the storage state to JSON.
func (s *MemoryStorage) MarshalJSON() ([]byte, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	type Alias MemoryStorage

	data, err := json.Marshal(&struct{ *Alias }{Alias: (*Alias)(s)})
	if err != nil {
		return nil, fmt.Errorf("failed to marshal: %w", err)
	}

	return data, nil
}

// UnmarshalJSON restores the storage state from JSON.
func (s *MemoryStorage) UnmarshalJSON(data []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	type Alias MemoryStorage

	aux := &struct{ *Alias }{Alias: (*Alias)(s)}

	if err := json.Unmarshal(data, aux); err != nil {
		return fmt.Errorf("failed to unmarshal: %w", err)
	}

	if s.Parameters == nil {
		s.Parameters = make(map[string]*Parameter)
	}

	if s.History == nil {
		s.History = make(map[string][]*Parameter)
	}

	if s.Tags == nil {
		s.Tags = make(map[string][]Tag)
	}

	return nil
}

// saveLocked persists the current state to disk while the caller holds the lock.
func (s *MemoryStorage) saveLocked() {
	if s.dataDir == "" {
		return
	}

	storage.ScheduleSave(s.dataDir, "ssm", s.MarshalJSON)
}

// Close saves the storage state to disk if persistence is enabled.
func (s *MemoryStorage) Close() error {
	if s.dataDir == "" {
		return nil
	}

	if err := storage.Save(s.dataDir, "ssm", s); err != nil {
		return fmt.Errorf("failed to save: %w", err)
	}

	return nil
}

// setNewTagsLocked gives a new parameter only the tags it was created with,
// even where an older data directory kept those of a deleted one. The caller
// must hold the lock.
func (s *MemoryStorage) setNewTagsLocked(name string, tags []Tag) {
	key := tagKey(resourceTypeParameter, name)
	delete(s.Tags, key)

	if len(tags) > 0 {
		s.Tags[key] = slices.Clone(tags)
	}
}

// PutParameter creates or updates a parameter.
func (s *MemoryStorage) PutParameter(_ context.Context, req *PutParameterRequest) (*Parameter, error) {
	if err := validatePut(req); err != nil {
		return nil, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	existing, exists := s.Parameters[req.Name]
	if !exists {
		// AWS removes the spaces around a name.
		req.Name = strings.TrimSpace(req.Name)
		existing, exists = s.Parameters[req.Name]
	}

	if err := refusePut(req, exists); err != nil {
		return nil, err
	}

	if !exists {
		if err := validateNewName(req.Name); err != nil {
			return nil, err
		}
	} else if err := s.checkRoomForVersionLocked(req.Name); err != nil {
		return nil, err
	}

	param, err := s.nextVersion(req, existing)
	if err != nil {
		return nil, err
	}

	s.Parameters[req.Name] = param

	if exists {
		s.keepVersionLocked(existing)
	} else {
		delete(s.History, req.Name)
		s.setNewTagsLocked(req.Name, req.Tags)
	}

	s.saveLocked()

	return param, nil
}

// GetParameter retrieves a parameter by name or ARN, optionally followed by a
// version.
func (s *MemoryStorage) GetParameter(_ context.Context, name string) (*Parameter, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	return s.resolveLocked(name)
}

// GetParameters retrieves multiple parameters, each named as GetParameter
// takes it.
func (s *MemoryStorage) GetParameters(_ context.Context, names []string) ([]*Parameter, []string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	var params []*Parameter

	var invalidParams []string

	for _, name := range names {
		// Resolving fails only for a parameter or a version that is not there.
		if param, err := s.resolveLocked(name); err == nil {
			params = append(params, param)
		} else {
			invalidParams = append(invalidParams, name)
		}
	}

	return params, invalidParams, nil
}

// GetParametersByPath retrieves the parameters under a path that match every
// filter.
func (s *MemoryStorage) GetParametersByPath(_ context.Context, path string, recursive bool, maxResults int, nextToken string, filters ...ParameterFilter) ([]*Parameter, string, error) {
	if err := validateFilters(filters, true); err != nil {
		return nil, "", err
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	if maxResults == 0 {
		maxResults = maxParametersByPathResults
	}

	path = hierarchy(path)

	var matches []*Parameter

	for name, latest := range s.Parameters {
		if !matchesPath(name, path, recursive) {
			continue
		}

		candidates := s.candidatesLocked(latest, filters)
		i := slices.IndexFunc(candidates, func(p *Parameter) bool { return s.matchFiltersLocked(p, filters) })

		if i >= 0 {
			matches = append(matches, candidates[i])
		}
	}

	sort.Slice(matches, func(i, j int) bool {
		return matches[i].Name < matches[j].Name
	})

	// An empty list of filters is the same listing as none.
	listing, err := listingID("GetParametersByPath", path, recursive, append([]ParameterFilter(nil), filters...))
	if err != nil {
		return nil, "", err
	}

	return pageOfParameters(matches, listing, nextToken, maxResults)
}

// candidatesLocked returns the versions of a parameter a listing by path
// chooses from: every one when it asks for a label, else the latest. The caller
// must hold the lock.
func (s *MemoryStorage) candidatesLocked(latest *Parameter, filters []ParameterFilter) []*Parameter {
	byLabel := slices.ContainsFunc(filters, func(f ParameterFilter) bool {
		return f.Key == filterLabel && len(f.Values) > 0
	})
	if byLabel {
		return s.versionsLocked(latest)
	}

	return []*Parameter{latest}
}

// matchesPath checks if a parameter name matches the given path.
func matchesPath(name, path string, recursive bool) bool {
	// Normalize parameter name to have a leading slash for consistent matching.
	// AWS SSM treats parameters without a leading "/" as root-level parameters.
	if !strings.HasPrefix(name, "/") {
		name = "/" + name
	}

	if !strings.HasPrefix(name, path) {
		return false
	}

	if recursive {
		return true
	}

	// For non-recursive, check that there are no more slashes after the path prefix
	remainder := strings.TrimPrefix(name, path)

	return !strings.Contains(remainder, "/")
}

// DeleteParameter deletes a parameter by name.
func (s *MemoryStorage) DeleteParameter(_ context.Context, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, exists := s.Parameters[name]; !exists {
		return &ParameterError{
			Type:    ErrParameterNotFound,
			Message: fmt.Sprintf("Parameter %s not found.", name),
		}
	}

	s.removeLocked(name)
	s.saveLocked()

	return nil
}

// removeLocked drops a parameter with its versions and tags. The caller must
// hold the lock.
func (s *MemoryStorage) removeLocked(name string) {
	delete(s.Parameters, name)
	delete(s.History, name)
	delete(s.Tags, tagKey(resourceTypeParameter, name))
}

// DeleteParameters deletes multiple parameters.
func (s *MemoryStorage) DeleteParameters(_ context.Context, names []string) ([]string, []string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	var deleted []string

	var invalid []string

	for _, name := range names {
		if _, exists := s.Parameters[name]; exists {
			s.removeLocked(name)

			deleted = append(deleted, name)
		} else {
			invalid = append(invalid, name)
		}
	}

	s.saveLocked()

	return deleted, invalid, nil
}

// DescribeParameters lists the parameters that match every filter.
func (s *MemoryStorage) DescribeParameters(_ context.Context, filters []ParameterFilter, maxResults int, nextToken string) ([]*Parameter, string, error) {
	if err := validateFilters(filters, false); err != nil {
		return nil, "", err
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	if maxResults == 0 {
		maxResults = maxDescribeParametersResults
	}

	params := make([]*Parameter, 0, len(s.Parameters))

	for _, p := range s.Parameters {
		if s.matchFiltersLocked(p, filters) {
			params = append(params, p)
		}
	}

	sort.Slice(params, func(i, j int) bool {
		return params[i].Name < params[j].Name
	})

	// An empty list of filters is the same listing as none.
	listing, err := listingID("DescribeParameters", append([]ParameterFilter(nil), filters...))
	if err != nil {
		return nil, "", err
	}

	return pageOfParameters(params, listing, nextToken, maxResults)
}

// tagKey builds the map key for the Tags store.
func tagKey(resourceType, resourceID string) string {
	return resourceType + ":" + resourceID
}

// ListTagsForResource returns the tags for a resource.
func (s *MemoryStorage) ListTagsForResource(_ context.Context, resourceType, resourceID string) ([]Tag, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if err := s.checkTaggableLocked(resourceType, resourceID); err != nil {
		return nil, err
	}

	tags := s.Tags[tagKey(resourceType, resourceID)]
	if tags == nil {
		return []Tag{}, nil
	}

	out := make([]Tag, len(tags))
	copy(out, tags)

	return out, nil
}

// AddTagsToResource adds or overwrites tags on a resource.
func (s *MemoryStorage) AddTagsToResource(_ context.Context, resourceType, resourceID string, tags []Tag) error {
	if err := validateTagKeys(tags); err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.checkTaggableLocked(resourceType, resourceID); err != nil {
		return err
	}

	key := tagKey(resourceType, resourceID)
	existing := s.Tags[key]

	tagMap := make(map[string]string, len(existing)+len(tags))

	for _, t := range existing {
		tagMap[t.Key] = t.Value
	}

	for _, t := range tags {
		tagMap[t.Key] = t.Value
	}

	merged := make([]Tag, 0, len(tagMap))

	for k, v := range tagMap {
		merged = append(merged, Tag{Key: k, Value: v})
	}

	sort.Slice(merged, func(i, j int) bool {
		return merged[i].Key < merged[j].Key
	})

	s.Tags[key] = merged

	s.saveLocked()

	return nil
}

// RemoveTagsFromResource removes tags by key from a resource.
func (s *MemoryStorage) RemoveTagsFromResource(_ context.Context, resourceType, resourceID string, tagKeys []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.checkTaggableLocked(resourceType, resourceID); err != nil {
		return err
	}

	key := tagKey(resourceType, resourceID)
	existing := s.Tags[key]

	keySet := make(map[string]struct{}, len(tagKeys))

	for _, k := range tagKeys {
		keySet[k] = struct{}{}
	}

	filtered := make([]Tag, 0, len(existing))

	for _, t := range existing {
		if _, remove := keySet[t.Key]; !remove {
			filtered = append(filtered, t)
		}
	}

	s.Tags[key] = filtered

	s.saveLocked()

	return nil
}
