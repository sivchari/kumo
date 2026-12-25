package secretsmanager

import (
	"context"
	"errors"
	"net/http"
)

const (
	maxBatchSecrets = 20
	// batchPageSize is the page size of a filtered BatchGetSecretValue
	// without MaxResults; AWS caps a batch at 20 secrets.
	batchPageSize = maxBatchSecrets
)

// BatchSecret is one secret retrieved by BatchGetSecretValue, with the version
// holding its AWSCURRENT value.
type BatchSecret struct {
	Secret  *Secret
	Version *SecretVersion
}

// BatchGetSecretValueResult is the outcome of a BatchGetSecretValue call.
// Secrets that could not be read are reported in Errors instead of failing the
// whole call.
type BatchGetSecretValueResult struct {
	Secrets   []BatchSecret
	Errors    []APIErrorType
	NextToken string
}

// BatchGetSecretValue retrieves the AWSCURRENT value of the secrets named in
// req.SecretIDList, or of the secrets matching req.Filters.
func (m *MemoryStorage) BatchGetSecretValue(_ context.Context, req *BatchGetSecretValueRequest) (*BatchGetSecretValueResult, error) {
	if err := validateFilters(req.Filters); err != nil {
		return nil, err
	}

	// Reading stamps LastAccessedDate, so the write lock is required.
	m.mu.Lock()
	defer m.mu.Unlock()

	result := &BatchGetSecretValueResult{}

	if len(req.SecretIDList) > 0 {
		for _, id := range req.SecretIDList {
			m.readCurrentLocked(result, id, m.findSecret(id))
		}

		return result, nil
	}

	matched := m.matchingLocked(req.Filters, false)

	sortSecrets(matched, "", "")

	pageSize := batchPageSize
	if req.MaxResults != nil {
		pageSize = *req.MaxResults
	}

	start, end, next, err := paginate(len(matched), pageSize, req.NextToken)
	if err != nil {
		return nil, err
	}

	for _, secret := range matched[start:end] {
		m.readCurrentLocked(result, secret.Name, secret)
	}

	result.NextToken = next

	return result, nil
}

// readCurrentLocked appends the AWSCURRENT value of secret to result, or an
// error entry for id when it cannot be read.
func (m *MemoryStorage) readCurrentLocked(result *BatchGetSecretValueResult, id string, secret *Secret) {
	if secret == nil {
		result.Errors = append(result.Errors, batchError(id, secretNotFoundError(id)))

		return
	}

	if secret.DeletedDate != nil {
		result.Errors = append(result.Errors, batchError(id, errScheduledForDeletion()))

		return
	}

	version, err := secret.readVersion("", stageCurrent)
	if err != nil {
		result.Errors = append(result.Errors, batchError(id, err))

		return
	}

	now := m.now()
	secret.LastAccessedDate = &now
	version.LastAccessedDate = &now

	m.saveLocked()

	result.Secrets = append(result.Secrets, BatchSecret{Secret: secret.clone(), Version: version.clone()})
}

// batchError converts a read failure into the per-secret error entry.
func batchError(id string, err error) APIErrorType {
	entry := APIErrorType{SecretID: id, ErrorCode: errInternalServiceError, Message: err.Error()}

	var sErr *SecretError
	if errors.As(err, &sErr) {
		entry.ErrorCode = sErr.Code
	}

	return entry
}

// validateBatchRequest checks the selection parameters of BatchGetSecretValue:
// exactly one of Filters and SecretIdList, with MaxResults and NextToken only
// alongside Filters.
func validateBatchRequest(req *BatchGetSecretValueRequest) string {
	if (len(req.Filters) == 0) == (len(req.SecretIDList) == 0) {
		return "You must include Filters or SecretIdList, but not both."
	}

	if len(req.SecretIDList) > maxBatchSecrets {
		return "SecretIdList can have at most 20 items."
	}

	for _, id := range req.SecretIDList {
		if id == "" || longerThan(id, maxSecretIDLength) {
			return "Each SecretIdList item must be between 1 and 2048 characters."
		}
	}

	if len(req.SecretIDList) > 0 && (req.MaxResults != nil || req.NextToken != "") {
		return "MaxResults and NextToken can only be used with Filters."
	}

	return ""
}

// BatchGetSecretValue handles the BatchGetSecretValue action.
func (s *Service) BatchGetSecretValue(w http.ResponseWriter, r *http.Request) {
	var req BatchGetSecretValueRequest
	if !decodeRequest(w, r, &req) || !validNextToken(w, req.NextToken) {
		return
	}

	if msg := validateBatchRequest(&req); msg != "" {
		writeSecretsManagerError(w, errInvalidParameter, msg, http.StatusBadRequest)

		return
	}

	if _, ok := validPageSize(w, req.MaxResults, maxBatchSecrets); !ok {
		return
	}

	result, err := s.storage.BatchGetSecretValue(r.Context(), &req)
	if err != nil {
		writeStorageError(w, err)

		return
	}

	values := make([]SecretValueEntry, 0, len(result.Secrets))

	for _, item := range result.Secrets {
		values = append(values, SecretValueEntry{
			ARN:           item.Secret.ARN,
			CreatedDate:   epoch(item.Version.CreatedDate),
			Name:          item.Secret.Name,
			SecretBinary:  item.Version.SecretBinary,
			SecretString:  item.Version.SecretString,
			VersionID:     item.Version.VersionID,
			VersionStages: item.Version.VersionStages,
		})
	}

	writeJSONResponse(w, BatchGetSecretValueResponse{
		Errors:       result.Errors,
		NextToken:    result.NextToken,
		SecretValues: values,
	})
}
