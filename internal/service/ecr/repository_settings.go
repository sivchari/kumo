package ecr

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
)

// The encryption types of a repository, of which AES256 is the default.
const (
	encryptionAES256  = "AES256"
	encryptionKMS     = "KMS"
	encryptionKMSDSSE = "KMS_DSSE"
)

// checkEncryption refuses an encryption type that ECR does not have.
func checkEncryption(config *EncryptionConfiguration) error {
	types := []string{encryptionAES256, encryptionKMS, encryptionKMSDSSE}
	if config != nil && config.EncryptionType != "" && !slices.Contains(types, config.EncryptionType) {
		return invalidParameter("encryptionConfiguration.encryptionType", fmt.Sprintf("must be one of %v", types))
	}

	return nil
}

// PutImageScanningConfiguration replaces the scanning setting of a repository.
// kumo scans no image, so the setting is only reported.
func (s *MemoryStorage) PutImageScanningConfiguration(_ context.Context, repositoryName string, config ImageScanningConfiguration) (*Repository, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	rd, err := s.repositoryLocked(repositoryName)
	if err != nil {
		return nil, err
	}

	// Readers hold the repository outside the lock, so it is replaced rather
	// than changed.
	updated := *rd.Repository
	updated.ImageScanningConfiguration = &config
	rd.Repository = &updated

	s.saveLocked()

	return rd.Repository, nil
}

// PutImageScanningConfiguration handles the PutImageScanningConfiguration API.
func (s *Service) PutImageScanningConfiguration(w http.ResponseWriter, r *http.Request) {
	var req PutImageScanningConfigurationRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, "ValidationException", "Invalid request body", http.StatusBadRequest)

		return
	}

	if req.ImageScanningConfiguration == nil {
		handleError(w, invalidParameter("imageScanningConfiguration", "must not be null"))

		return
	}

	repo, err := s.storage.PutImageScanningConfiguration(r.Context(), req.RepositoryName, *req.ImageScanningConfiguration)
	if err != nil {
		handleError(w, err)

		return
	}

	writeResponse(w, &PutImageScanningConfigurationResponse{
		RegistryID:                 repo.RegistryID,
		RepositoryName:             repo.RepositoryName,
		ImageScanningConfiguration: repo.ImageScanningConfiguration,
	})
}

// fillDefaults sets the settings that ECR reports of every repository and the
// request, or an earlier version of kumo, left out.
func (r *Repository) fillDefaults() {
	if r.ImageTagMutability == "" {
		r.ImageTagMutability = mutabilityMutable
	}

	if r.ImageScanningConfiguration == nil {
		r.ImageScanningConfiguration = &ImageScanningConfiguration{}
	}

	switch {
	case r.EncryptionConfiguration == nil:
		r.EncryptionConfiguration = &EncryptionConfiguration{EncryptionType: encryptionAES256}
	case r.EncryptionConfiguration.EncryptionType == "":
		config := *r.EncryptionConfiguration
		config.EncryptionType = encryptionAES256
		r.EncryptionConfiguration = &config
	}
}
