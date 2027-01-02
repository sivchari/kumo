package secretsmanager

import (
	"context"
	"net/http"
	"slices"
)

const maxVersionsPerPage = 100

// versionNotFoundError returns the error for a version ID the secret lacks.
func versionNotFoundError(versionID string) *SecretError {
	return newError(errResourceNotFound, "Secrets Manager can't find the specified secret version: %s", versionID)
}

// ListSecretVersionIDs returns one page of a secret's versions that hold a
// value, oldest first. Versions with no staging label are deprecated and only
// listed when includeDeprecated is set.
//
// Versions without a value (the placeholder a rotation creates for AWSPENDING)
// are never listed, as the API reference documents; DescribeSecret reports them.
func (m *MemoryStorage) ListSecretVersionIDs(_ context.Context, secretID string, includeDeprecated bool, maxResults int, nextToken string) (*Secret, []*SecretVersion, string, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	secret := m.findSecret(secretID)
	if secret == nil {
		return nil, nil, "", secretNotFoundError(secretID)
	}

	versions := make([]*SecretVersion, 0, len(secret.VersionIDs))

	for _, v := range secret.VersionIDs {
		if v.hasValue() && (includeDeprecated || len(v.VersionStages) > 0) {
			versions = append(versions, v)
		}
	}

	if maxResults <= 0 {
		maxResults = maxVersionsPerPage
	}

	byCreation := pageOrder[*SecretVersion]{cursor: func(v *SecretVersion) pageCursor {
		return pageCursor{at: v.CreatedDate, name: v.VersionID}
	}}

	found, next, err := paginate(versions, byCreation, maxResults, nextToken)
	if err != nil {
		return nil, nil, "", err
	}

	page := make([]*SecretVersion, 0, len(found))
	for _, v := range found {
		page = append(page, v.clone())
	}

	return secret.clone(), page, next, nil
}

// UpdateSecretVersionStage moves a staging label between versions or removes it.
//
// A label sits on one version at a time. Moving a label that is attached to
// another version requires naming that version in RemoveFromVersionID. Moving
// AWSCURRENT gives AWSPREVIOUS to the version it leaves.
func (m *MemoryStorage) UpdateSecretVersionStage(_ context.Context, req *UpdateSecretVersionStageRequest) (*Secret, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	secret := m.findSecret(req.SecretID)
	if secret == nil {
		return nil, secretNotFoundError(req.SecretID)
	}

	if secret.DeletedDate != nil {
		return nil, errMarkedForDeletion()
	}

	if err := m.moveStageLocked(secret, req); err != nil {
		return nil, err
	}

	m.saveLocked()

	return secret.clone(), nil
}

// checkStageMove validates an UpdateSecretVersionStage request against the
// secret, where holder is the version that carries the label, or nil.
func checkStageMove(secret *Secret, req *UpdateSecretVersionStageRequest, holder *SecretVersion) error {
	if req.MoveToVersionID == "" && req.RemoveFromVersionID == "" {
		return newError(errInvalidParameter, "You must specify MoveToVersionId, RemoveFromVersionId, or both.")
	}

	for _, id := range []string{req.MoveToVersionID, req.RemoveFromVersionID} {
		if id != "" && secret.VersionIDs[id] == nil {
			return versionNotFoundError(id)
		}
	}

	if req.RemoveFromVersionID != "" && (holder == nil || holder.VersionID != req.RemoveFromVersionID) {
		return newError(errInvalidParameter,
			"The staging label %s is not attached to version %s.", req.VersionStage, req.RemoveFromVersionID)
	}

	// A secret always has a current version.
	if req.MoveToVersionID == "" && req.VersionStage == stageCurrent {
		return newError(errInvalidParameter,
			"You can only move the staging label %s to a different version; it can't be removed from the secret.", stageCurrent)
	}

	if holder != nil && req.MoveToVersionID != "" && holder.VersionID != req.MoveToVersionID && req.RemoveFromVersionID == "" {
		return newError(errInvalidParameter,
			"The staging label %s is attached to version %s. To move it, specify that version as RemoveFromVersionId.",
			req.VersionStage, holder.VersionID)
	}

	return nil
}

// moveStageLocked applies an UpdateSecretVersionStage request to the secret.
func (m *MemoryStorage) moveStageLocked(secret *Secret, req *UpdateSecretVersionStageRequest) error {
	holder := secret.versionWithStage(req.VersionStage)

	if err := checkStageMove(secret, req, holder); err != nil {
		return err
	}

	currentBefore := secret.currentVersionID()

	if req.MoveToVersionID == "" {
		holder.VersionStages = slices.DeleteFunc(holder.VersionStages, func(l string) bool { return l == req.VersionStage })
	} else if err := secret.attachStage(req.MoveToVersionID, req.VersionStage); err != nil {
		return err
	}

	secret.LastChangedDate = m.now()

	m.afterCurrentChange(secret, currentBefore)

	return nil
}

// ListSecretVersionIDs handles the ListSecretVersionIds action.
func (s *Service) ListSecretVersionIDs(w http.ResponseWriter, r *http.Request) {
	var req ListSecretVersionIDsRequest
	if !decodeRequest(w, r, &req) || !requireSecretID(w, req.SecretID) || !validNextToken(w, req.NextToken) {
		return
	}

	maxResults, ok := validPageSize(w, req.MaxResults, maxVersionsPerPage)
	if !ok {
		return
	}

	secret, versions, next, err := s.storage.ListSecretVersionIDs(r.Context(), req.SecretID, req.IncludeDeprecated, maxResults, req.NextToken)
	if err != nil {
		writeStorageError(w, err)

		return
	}

	entries := make([]SecretVersionsListEntry, 0, len(versions))

	for _, v := range versions {
		entry := SecretVersionsListEntry{
			CreatedDate:      epoch(v.CreatedDate),
			LastAccessedDate: optEpoch(v.LastAccessedDate),
			VersionID:        v.VersionID,
			VersionStages:    v.VersionStages,
		}

		if v.KmsKeyID != "" {
			entry.KmsKeyIDs = []string{v.KmsKeyID}
		}

		entries = append(entries, entry)
	}

	writeJSONResponse(w, ListSecretVersionIDsResponse{
		ARN:       secret.ARN,
		Name:      secret.Name,
		NextToken: next,
		Versions:  entries,
	})
}

// UpdateSecretVersionStage handles the UpdateSecretVersionStage action.
func (s *Service) UpdateSecretVersionStage(w http.ResponseWriter, r *http.Request) {
	var req UpdateSecretVersionStageRequest
	if !decodeRequest(w, r, &req) || !requireSecretID(w, req.SecretID) {
		return
	}

	if req.VersionStage == "" || longerThan(req.VersionStage, maxStageLength) {
		writeSecretsManagerError(w, errInvalidParameter, "VersionStage must be between 1 and 256 characters.", http.StatusBadRequest)

		return
	}

	for _, id := range []string{req.MoveToVersionID, req.RemoveFromVersionID} {
		if id != "" && (len(id) < minToken || len(id) > maxToken) {
			writeSecretsManagerError(w, errInvalidParameter, "Version IDs must be between 32 and 64 characters.", http.StatusBadRequest)

			return
		}
	}

	secret, err := s.storage.UpdateSecretVersionStage(r.Context(), &req)
	if err != nil {
		writeStorageError(w, err)

		return
	}

	writeJSONResponse(w, UpdateSecretVersionStageResponse{ARN: secret.ARN, Name: secret.Name})
}
