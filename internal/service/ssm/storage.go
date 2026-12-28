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
	"time"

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
	Tags       map[string][]Tag      `json:"tags"`
	region     string
	accountID  string
	dataDir    string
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

// keepKeyID gives a SecureString that names no KMS key the one of the version
// it overwrites, when that was a SecureString too.
func keepKeyID(param, previous *Parameter) {
	if previous != nil && param.KeyID == "" &&
		param.Type == ParameterTypeSecureString && previous.Type == ParameterTypeSecureString {
		param.KeyID = previous.KeyID
	}
}

// refusePut returns why PutParameter refuses the request, if it does. exists
// reports whether the parameter is already there.
func refusePut(req *PutParameterRequest, exists bool) error {
	switch {
	case req.Overwrite && len(req.Tags) > 0:
		return &ParameterError{
			Type: ErrInvalidParameterValue,
			Message: "Invalid request: tags and overwrite can't be used together. To create a parameter with tags, " +
				"please remove overwrite flag. To update tags for an existing parameter, please use " +
				"AddTagsToResource or RemoveTagsFromResource.",
		}
	case exists && !req.Overwrite:
		return &ParameterError{
			Type:    ErrParameterAlreadyExists,
			Message: "The parameter already exists. To overwrite this value, set the overwrite option in the request to true.",
		}
	default:
		return nil
	}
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
	s.mu.Lock()
	defer s.mu.Unlock()

	existing, exists := s.Parameters[req.Name]

	if err := refusePut(req, exists); err != nil {
		return nil, err
	}

	paramType := req.Type
	if paramType == "" {
		if exists {
			paramType = existing.Type
		} else {
			paramType = ParameterTypeString
		}
	}

	tier := req.Tier
	if tier == "" {
		tier = ParameterTierStandard
	}

	dataType := req.DataType
	if dataType == "" {
		dataType = dataTypeText
	}

	version := int64(1)
	if exists {
		version = existing.Version + 1
	}

	param := &Parameter{
		Name:             req.Name,
		Type:             paramType,
		Value:            req.Value,
		Version:          version,
		LastModifiedDate: time.Now().UTC(),
		ARN:              fmt.Sprintf("arn:aws:ssm:%s:%s:parameter/%s", s.region, s.accountID, strings.TrimPrefix(req.Name, "/")),
		DataType:         dataType,
		Tier:             tier,
		Description:      req.Description,
		KeyID:            req.KeyID,
	}
	keepKeyID(param, existing)

	s.Parameters[req.Name] = param

	if !exists {
		s.setNewTagsLocked(req.Name, req.Tags)
	}

	s.saveLocked()

	return param, nil
}

// GetParameter retrieves a parameter by name.
func (s *MemoryStorage) GetParameter(_ context.Context, name string) (*Parameter, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	param, exists := s.parameterLocked(name)
	if !exists {
		return nil, &ParameterError{
			Type:    ErrParameterNotFound,
			Message: fmt.Sprintf("Parameter %s not found.", name),
		}
	}

	return param, nil
}

// GetParameters retrieves multiple parameters by name.
func (s *MemoryStorage) GetParameters(_ context.Context, names []string) ([]*Parameter, []string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	var params []*Parameter

	var invalidParams []string

	for _, name := range names {
		param, exists := s.parameterLocked(name)
		if exists {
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

	for name, param := range s.Parameters {
		if matchesPath(name, path, recursive) && s.matchFiltersLocked(param, filters) {
			matches = append(matches, param)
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

	delete(s.Parameters, name)
	delete(s.Tags, tagKey(resourceTypeParameter, name))

	s.saveLocked()

	return nil
}

// DeleteParameters deletes multiple parameters.
func (s *MemoryStorage) DeleteParameters(_ context.Context, names []string) ([]string, []string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	var deleted []string

	var invalid []string

	for _, name := range names {
		if _, exists := s.Parameters[name]; exists {
			delete(s.Parameters, name)
			delete(s.Tags, tagKey(resourceTypeParameter, name))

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
	s.mu.Lock()
	defer s.mu.Unlock()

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
