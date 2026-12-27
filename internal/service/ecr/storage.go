package ecr

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"sync"
	"time"

	"github.com/sivchari/kumo/internal/service"
	"github.com/sivchari/kumo/internal/storage"
)

// Default values.
const defaultRegion = "us-east-1"

// Error codes.
const (
	errRepositoryNotFound      = "RepositoryNotFoundException"
	errRepositoryAlreadyExists = "RepositoryAlreadyExistsException"
	errRepositoryNotEmpty      = "RepositoryNotEmptyException"
	errImageAlreadyExists      = "ImageAlreadyExistsException"
	errImageTagAlreadyExists   = "ImageTagAlreadyExistsException"
	errImageDigestDoesNotMatch = "ImageDigestDoesNotMatchException"
	errImageNotFound           = "ImageNotFoundException"
	errInvalidParameter        = "InvalidParameterException"

	msgRepositoryNotExist = "Repository does not exist"
)

// Storage defines the ECR storage interface.
type Storage interface {
	CreateRepository(ctx context.Context, req *CreateRepositoryRequest) (*Repository, error)
	DeleteRepository(ctx context.Context, repositoryName string, force bool) (*Repository, error)
	PutImageTagMutability(ctx context.Context, repositoryName, mutability string, filters []ImageTagMutabilityExclusionFilter) (*Repository, error)
	DescribeRepositories(ctx context.Context, names []string, maxResults int32, nextToken string) ([]*Repository, string, error)
	ListImages(ctx context.Context, repositoryName string, maxResults int32, nextToken string, filters ...ListImagesFilter) ([]*ImageIdentifier, string, error)
	PutImage(ctx context.Context, repositoryName, imageManifest, imageTag string, manifestMediaType ...string) (*Image, error)
	DescribeImages(ctx context.Context, req *DescribeImagesRequest, maxResults int32) ([]ImageDetail, string, error)
	BatchGetImage(ctx context.Context, repositoryName string, imageIDs []ImageIdentifier) ([]*Image, []ImageFailure, error)
	BatchDeleteImage(ctx context.Context, repositoryName string, imageIDs []ImageIdentifier) ([]ImageIdentifier, []ImageFailure, error)
	GetAuthorizationToken(ctx context.Context) ([]AuthorizationData, error)
	DispatchAction(action string) bool

	PutLifecyclePolicy(ctx context.Context, repositoryName, policyText string) (string, error)
	GetLifecyclePolicy(ctx context.Context, repositoryName string) (string, time.Time, error)
	DeleteLifecyclePolicy(ctx context.Context, repositoryName string) (string, time.Time, error)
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
	mu           sync.RWMutex               `json:"-"`
	Repositories map[string]*repositoryData `json:"repositories"`
	region       string
	accountID    string
	dataDir      string
}

// repositoryData holds repository information and its images.
type repositoryData struct {
	Repository          *Repository       `json:"repository"`
	Images              map[string]*Image `json:"images"`
	LifecyclePolicyText string            `json:"lifecyclePolicyText,omitempty"`
	LifecyclePolicyAt   time.Time         `json:"lifecyclePolicyAt,omitempty"`
}

// NewMemoryStorage creates a new in-memory storage.
func NewMemoryStorage(opts ...Option) *MemoryStorage {
	region := os.Getenv("AWS_DEFAULT_REGION")
	if region == "" {
		region = defaultRegion
	}

	s := &MemoryStorage{
		Repositories: make(map[string]*repositoryData),
		region:       region,
		accountID:    service.AccountID(),
	}
	for _, o := range opts {
		o(s)
	}

	if s.dataDir != "" {
		_ = storage.Load(s.dataDir, "ecr", s)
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

	if s.Repositories == nil {
		s.Repositories = make(map[string]*repositoryData)
	}

	for _, repository := range s.Repositories {
		if repository == nil {
			continue
		}

		if repository.Images == nil {
			repository.Images = make(map[string]*Image)
		}

		repository.adoptSingleTags()
	}

	return nil
}

// saveLocked persists the current state to disk while the caller holds the lock.
func (s *MemoryStorage) saveLocked() {
	if s.dataDir == "" {
		return
	}

	storage.ScheduleSave(s.dataDir, "ecr", s.MarshalJSON)
}

// Close saves the storage state to disk if persistence is enabled.
func (s *MemoryStorage) Close() error {
	if s.dataDir == "" {
		return nil
	}

	if err := storage.Save(s.dataDir, "ecr", s); err != nil {
		return fmt.Errorf("failed to save: %w", err)
	}

	return nil
}

// CreateRepository creates a new repository.
func (s *MemoryStorage) CreateRepository(_ context.Context, req *CreateRepositoryRequest) (*Repository, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, exists := s.Repositories[req.RepositoryName]; exists {
		return nil, &ServiceError{Code: errRepositoryAlreadyExists, Message: "Repository already exists"}
	}

	tagMutability := cmp.Or(req.ImageTagMutability, mutabilityMutable)
	if err := checkTagMutability(tagMutability, req.ImageTagMutabilityExclusionFilters); err != nil {
		return nil, err
	}

	now := time.Now()
	repo := &Repository{
		RepositoryArn:              fmt.Sprintf("arn:aws:ecr:%s:%s:repository/%s", s.region, s.accountID, req.RepositoryName),
		RegistryID:                 s.accountID,
		RepositoryName:             req.RepositoryName,
		RepositoryURI:              fmt.Sprintf("%s.dkr.ecr.%s.amazonaws.com/%s", s.accountID, s.region, req.RepositoryName),
		CreatedAt:                  now,
		ImageTagMutability:         tagMutability,
		ImageScanningConfiguration: req.ImageScanningConfiguration,
		EncryptionConfiguration:    req.EncryptionConfiguration,

		ImageTagMutabilityExclusionFilters: req.ImageTagMutabilityExclusionFilters,
	}

	s.Repositories[req.RepositoryName] = &repositoryData{
		Repository: repo,
		Images:     make(map[string]*Image),
	}

	s.saveLocked()

	return repo, nil
}

// DeleteRepository deletes a repository.
func (s *MemoryStorage) DeleteRepository(_ context.Context, repositoryName string, force bool) (*Repository, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	rd, exists := s.Repositories[repositoryName]
	if !exists {
		return nil, &ServiceError{Code: errRepositoryNotFound, Message: msgRepositoryNotExist}
	}

	if !force && len(rd.Images) > 0 {
		return nil, &ServiceError{Code: errRepositoryNotEmpty, Message: "Repository contains images"}
	}

	delete(s.Repositories, repositoryName)

	s.saveLocked()

	return rd.Repository, nil
}

// PutImageTagMutability replaces the tag mutability setting of a repository
// and its exclusion filters.
func (s *MemoryStorage) PutImageTagMutability(_ context.Context, repositoryName, mutability string, filters []ImageTagMutabilityExclusionFilter) (*Repository, error) {
	if err := checkTagMutability(mutability, filters); err != nil {
		return nil, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	rd, exists := s.Repositories[repositoryName]
	if !exists {
		return nil, &ServiceError{Code: errRepositoryNotFound, Message: msgRepositoryNotExist}
	}

	// Readers hold the repository outside the lock, so it is replaced rather
	// than changed.
	updated := *rd.Repository
	updated.ImageTagMutability = mutability
	updated.ImageTagMutabilityExclusionFilters = filters
	rd.Repository = &updated

	s.saveLocked()

	return rd.Repository, nil
}

// DescribeRepositories describes repositories.
func (s *MemoryStorage) DescribeRepositories(_ context.Context, names []string, maxResults int32, nextToken string) ([]*Repository, string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if maxResults <= 0 {
		maxResults = defaultPageSize
	}

	var repos []*Repository

	if len(names) > 0 {
		for _, name := range names {
			rd, exists := s.Repositories[name]
			if !exists {
				return nil, "", &ServiceError{Code: errRepositoryNotFound, Message: msgRepositoryNotExist}
			}

			repos = append(repos, rd.Repository)
		}
	} else {
		for _, rd := range s.Repositories {
			repos = append(repos, rd.Repository)
		}
	}

	sort.Slice(repos, func(i, j int) bool {
		return repos[i].RepositoryName < repos[j].RepositoryName
	})

	// Named repositories are all returned: they cannot be paged.
	if len(names) > 0 {
		return repos, "", nil
	}

	if nextToken != "" {
		last, err := decodeToken(nextToken, "DescribeRepositories")
		if err != nil {
			return nil, "", err
		}

		repos = repos[sort.Search(len(repos), func(i int) bool { return repos[i].RepositoryName > last }):]
	}

	if len(repos) <= int(maxResults) {
		return repos, "", nil
	}

	repos = repos[:maxResults]

	return repos, encodeToken(repos[len(repos)-1].RepositoryName, "DescribeRepositories"), nil
}

// ListImages lists images in a repository.
func (s *MemoryStorage) ListImages(_ context.Context, repositoryName string, maxResults int32, nextToken string, filters ...ListImagesFilter) ([]*ImageIdentifier, string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	rd, exists := s.Repositories[repositoryName]
	if !exists {
		return nil, "", &ServiceError{Code: errRepositoryNotFound, Message: msgRepositoryNotExist}
	}

	if maxResults <= 0 {
		maxResults = defaultPageSize
	}

	var requested string
	for _, filter := range filters {
		requested = cmp.Or(filter.ImageStatus, requested)
	}

	imageStatus, err := checkImageStatus(requested)
	if err != nil {
		return nil, "", err
	}

	listing := []string{"ListImages", repositoryName, imageStatus}

	var last string

	if nextToken != "" {
		last, err = decodeToken(nextToken, listing...)
		if err != nil {
			return nil, "", err
		}
	}

	status, after, err := listCursor(last, filters)
	if err != nil {
		return nil, "", err
	}

	var entries []imageEntry
	if matchesImageStatus(imageStatus) {
		entries = rd.entries(status)
	}

	var imageIDs []*ImageIdentifier

	var newNextToken string

	for i := imagesStartIndex(entries, after); i < len(entries); i++ {
		if len(imageIDs) >= int(maxResults) {
			newNextToken = encodeToken(status+"/"+imagesToken(entries[i-1]), listing...)

			break
		}

		imageIDs = append(imageIDs, &entries[i].id)
	}

	return imageIDs, newNextToken, nil
}

// PutImage stores a manifest under its digest and points imageTag at it,
// taking the tag from the image that had it. It refuses a push that changes
// nothing, and moving a tag in a repository with immutable tags.
// manifestMediaType holds at most the media type given with the manifest.
func (s *MemoryStorage) PutImage(_ context.Context, repositoryName, imageManifest, imageTag string, manifestMediaType ...string) (*Image, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	rd, exists := s.Repositories[repositoryName]
	if !exists {
		return nil, &ServiceError{Code: errRepositoryNotFound, Message: msgRepositoryNotExist}
	}

	digest := calculateDigest(imageManifest)
	img := rd.Images[digest]

	var tagged *Image
	if imageTag != "" {
		tagged = rd.imageByTag(imageTag)
	}

	switch {
	case img != nil && (imageTag == "" || tagged == img):
		return nil, &ServiceError{
			Code:    errImageAlreadyExists,
			Message: fmt.Sprintf("Image with digest '%s' and tag '%s' already exists in the repository", digest, imageTag),
		}
	case tagged != nil && rd.Repository.tagIsImmutable(imageTag):
		return nil, &ServiceError{
			Code:    errImageTagAlreadyExists,
			Message: fmt.Sprintf("The image tag '%s' already exists and cannot be overwritten because the tag is immutable", imageTag),
		}
	}

	// An image keeps the PushedAt of its first push: ListImages orders by it, so
	// a new date would move an image that a reader has yet to reach into a page
	// it has already read.
	if img == nil {
		img = &Image{
			RegistryID:     s.accountID,
			RepositoryName: repositoryName,
			ImageManifest:  imageManifest,
			ImageDigest:    digest,
			PushedAt:       time.Now(),
		}
		img.recordFirstTag()
		rd.Images[digest] = img
	}

	// The manifest is that of the image already, so a type given later counts
	// where none was.
	img.ManifestMediaType = cmp.Or(img.ManifestMediaType, cmp.Or(manifestMediaType...))

	if tagged != nil {
		tagged.removeTag(imageTag)
	}

	if imageTag != "" {
		img.addTag(imageTag)
	}

	s.saveLocked()

	return img.addressedBy(imageTag), nil
}

// BatchGetImage gets multiple images.
func (s *MemoryStorage) BatchGetImage(_ context.Context, repositoryName string, imageIDs []ImageIdentifier) ([]*Image, []ImageFailure, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	rd, exists := s.Repositories[repositoryName]
	if !exists {
		return nil, nil, &ServiceError{Code: errRepositoryNotFound, Message: msgRepositoryNotExist}
	}

	var images []*Image

	var failures []ImageFailure

	for _, id := range imageIDs {
		img, failure := rd.lookupImage(id)
		if failure != nil {
			failures = append(failures, *failure)

			continue
		}

		images = append(images, img.addressedBy(id.ImageTag))
	}

	return images, failures, nil
}

// BatchDeleteImage deletes images and tags. A tag alone removes the tag, and
// the image with its last one; a digest removes the image with all its tags.
func (s *MemoryStorage) BatchDeleteImage(_ context.Context, repositoryName string, imageIDs []ImageIdentifier) ([]ImageIdentifier, []ImageFailure, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	rd, exists := s.Repositories[repositoryName]
	if !exists {
		return nil, nil, &ServiceError{Code: errRepositoryNotFound, Message: msgRepositoryNotExist}
	}

	var deleted []ImageIdentifier

	var failures []ImageFailure

	for _, id := range imageIDs {
		img, failure := rd.lookupImage(id)
		if failure != nil {
			failures = append(failures, *failure)

			continue
		}

		if id.ImageDigest != "" {
			delete(rd.Images, img.ImageDigest)

			deleted = append(deleted, img.identifiers()...)

			continue
		}

		img.removeTag(id.ImageTag)

		if len(img.Tags) == 0 {
			delete(rd.Images, img.ImageDigest)
		}

		deleted = append(deleted, ImageIdentifier{ImageDigest: img.ImageDigest, ImageTag: id.ImageTag})
	}

	s.saveLocked()

	return deleted, failures, nil
}

// GetAuthorizationToken returns authorization tokens.
func (s *MemoryStorage) GetAuthorizationToken(_ context.Context) ([]AuthorizationData, error) {
	token := base64.StdEncoding.EncodeToString([]byte("AWS:password"))
	expiresAt := time.Now().Add(12 * time.Hour)

	return []AuthorizationData{
		{
			AuthorizationToken: token,
			ExpiresAt:          float64(expiresAt.Unix()),
			ProxyEndpoint:      fmt.Sprintf("https://%s.dkr.ecr.%s.amazonaws.com", s.accountID, s.region),
		},
	}, nil
}

// DispatchAction checks if the action is valid.
func (s *MemoryStorage) DispatchAction(_ string) bool {
	return true
}

// calculateDigest calculates SHA256 digest of the manifest.
func calculateDigest(manifest string) string {
	hash := sha256.Sum256([]byte(manifest))

	return fmt.Sprintf("sha256:%x", hash)
}

// PutLifecyclePolicy stores the lifecycle policy text on the named repository.
// AWS validates the policy JSON shape; kumo stores whatever the caller sent so
// tests can verify policy round-trips without modeling the lifecycle engine.
func (s *MemoryStorage) PutLifecyclePolicy(_ context.Context, repositoryName, policyText string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	repo, ok := s.Repositories[repositoryName]
	if !ok {
		return "", &ServiceError{
			Code:    errRepositoryNotFound,
			Message: fmt.Sprintf("The repository with name '%s' does not exist in the registry with id '%s'", repositoryName, s.accountID),
		}
	}

	repo.LifecyclePolicyText = policyText
	repo.LifecyclePolicyAt = time.Now().UTC()

	s.saveLocked()

	return policyText, nil
}

// GetLifecyclePolicy returns the stored policy text and the time it was set.
// AWS returns LifecyclePolicyNotFoundException when the repository has no
// policy; kumo mirrors that.
func (s *MemoryStorage) GetLifecyclePolicy(_ context.Context, repositoryName string) (string, time.Time, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	repo, ok := s.Repositories[repositoryName]
	if !ok {
		return "", time.Time{}, &ServiceError{
			Code:    errRepositoryNotFound,
			Message: fmt.Sprintf("The repository with name '%s' does not exist in the registry with id '%s'", repositoryName, s.accountID),
		}
	}

	if repo.LifecyclePolicyText == "" {
		return "", time.Time{}, &ServiceError{
			Code:    "LifecyclePolicyNotFoundException",
			Message: fmt.Sprintf("Lifecycle policy does not exist for the repository with name '%s' in the registry with id '%s'", repositoryName, s.accountID),
		}
	}

	return repo.LifecyclePolicyText, repo.LifecyclePolicyAt, nil
}

// DeleteLifecyclePolicy clears the policy text and returns what was removed.
func (s *MemoryStorage) DeleteLifecyclePolicy(_ context.Context, repositoryName string) (string, time.Time, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	repo, ok := s.Repositories[repositoryName]
	if !ok {
		return "", time.Time{}, &ServiceError{
			Code:    errRepositoryNotFound,
			Message: fmt.Sprintf("The repository with name '%s' does not exist in the registry with id '%s'", repositoryName, s.accountID),
		}
	}

	if repo.LifecyclePolicyText == "" {
		return "", time.Time{}, &ServiceError{
			Code:    "LifecyclePolicyNotFoundException",
			Message: fmt.Sprintf("Lifecycle policy does not exist for the repository with name '%s' in the registry with id '%s'", repositoryName, s.accountID),
		}
	}

	prev := repo.LifecyclePolicyText
	at := repo.LifecyclePolicyAt
	repo.LifecyclePolicyText = ""
	repo.LifecyclePolicyAt = time.Time{}

	s.saveLocked()

	return prev, at, nil
}
