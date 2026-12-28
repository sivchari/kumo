package secretsmanager

import (
	"context"
	"net/http"
	"regexp"
	"slices"
	"strings"
)

const (
	replicationInSync   = "InSync"
	defaultReplicaKMS   = "alias/aws/secretsmanager"
	maxRegionNameLength = 128
	arnRegionIndex      = 3
)

// regionPattern is the Region format documented for RemoveReplicaRegions.
var regionPattern = regexp.MustCompile(`^([a-z]+-)+\d+$`)

// validateRegionName checks the format of a replica Region name.
func validateRegionName(region string) error {
	if len(region) > maxRegionNameLength || !regionPattern.MatchString(region) {
		return newError(errInvalidParameter, "Invalid Region name %q.", region)
	}

	return nil
}

// validateReplicaRegions checks the Regions to replicate a secret to: each must
// be well formed, listed once, and different from the primary Region.
func validateReplicaRegions(replicas []ReplicaRegion, primaryRegion string) error {
	seen := make(map[string]struct{}, len(replicas))

	for _, replica := range replicas {
		if err := validateRegionName(replica.Region); err != nil {
			return err
		}

		if err := validateKmsKeyID(replica.KmsKeyID); err != nil {
			return err
		}

		if replica.Region == primaryRegion {
			return newError(errInvalidParameter, "You can't replicate a secret to its primary Region %s.", primaryRegion)
		}

		if _, dup := seen[replica.Region]; dup {
			return newError(errInvalidParameter, "Replica Regions must be unique; %s appears more than once.", replica.Region)
		}

		seen[replica.Region] = struct{}{}
	}

	return nil
}

// region returns the Region in the secret's ARN.
func (s *Secret) region() string {
	parts := strings.Split(s.ARN, ":")
	if len(parts) <= arnRegionIndex {
		return ""
	}

	return parts[arnRegionIndex]
}

// addReplicas records replicas of the secret. A Region that already has a
// replica keeps its place and takes the new KMS key.
//
// kumo serves a single Region, so a replica is only metadata on the primary
// secret and is in sync at once. No secret in another Region can be in the way,
// which leaves ForceOverwriteReplicaSecret without effect.
func (s *Secret) addReplicas(replicas []ReplicaRegion) {
	if len(replicas) == 0 {
		return
	}

	s.PrimaryRegion = s.region()

	for _, replica := range replicas {
		status := ReplicationStatus{
			Region:   replica.Region,
			KmsKeyID: replica.KmsKeyID,
			Status:   replicationInSync,
		}
		if status.KmsKeyID == "" {
			status.KmsKeyID = defaultReplicaKMS
		}

		i := slices.IndexFunc(s.ReplicationStatus, func(r ReplicationStatus) bool { return r.Region == replica.Region })
		if i >= 0 {
			s.ReplicationStatus[i] = status

			continue
		}

		s.ReplicationStatus = append(s.ReplicationStatus, status)
	}
}

// ReplicateSecretToRegions adds replicas of a secret in other Regions.
func (m *MemoryStorage) ReplicateSecretToRegions(_ context.Context, secretID string, replicas []ReplicaRegion) (*Secret, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	secret := m.findSecret(secretID)
	if secret == nil {
		return nil, secretNotFoundError(secretID)
	}

	if secret.DeletedDate != nil {
		return nil, errScheduledForDeletion()
	}

	if err := validateReplicaRegions(replicas, secret.region()); err != nil {
		return nil, err
	}

	secret.addReplicas(replicas)

	m.saveLocked()

	return secret.clone(), nil
}

// RemoveRegionsFromReplication removes the replicas of a secret in the given
// Regions. Regions without a replica are ignored.
func (m *MemoryStorage) RemoveRegionsFromReplication(_ context.Context, secretID string, regions []string) (*Secret, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	secret := m.findSecret(secretID)
	if secret == nil {
		return nil, secretNotFoundError(secretID)
	}

	if secret.DeletedDate != nil {
		return nil, errScheduledForDeletion()
	}

	secret.ReplicationStatus = slices.DeleteFunc(secret.ReplicationStatus, func(r ReplicationStatus) bool {
		return slices.Contains(regions, r.Region)
	})

	m.saveLocked()

	return secret.clone(), nil
}

// ReplicateSecretToRegions handles the ReplicateSecretToRegions action.
func (s *Service) ReplicateSecretToRegions(w http.ResponseWriter, r *http.Request) {
	var req ReplicateSecretToRegionsRequest
	if !decodeRequest(w, r, &req) || !requireSecretID(w, req.SecretID) {
		return
	}

	if len(req.AddReplicaRegions) == 0 {
		writeSecretsManagerError(w, errInvalidParameter,
			"You must provide at least one Region in the AddReplicaRegions parameter.", http.StatusBadRequest)

		return
	}

	secret, err := s.storage.ReplicateSecretToRegions(r.Context(), req.SecretID, req.AddReplicaRegions)
	if err != nil {
		writeStorageError(w, err)

		return
	}

	writeJSONResponse(w, ReplicateSecretToRegionsResponse{
		ARN:               secret.ARN,
		ReplicationStatus: secret.ReplicationStatus,
	})
}

// RemoveRegionsFromReplication handles the RemoveRegionsFromReplication action.
func (s *Service) RemoveRegionsFromReplication(w http.ResponseWriter, r *http.Request) {
	var req RemoveRegionsFromReplicationRequest
	if !decodeRequest(w, r, &req) || !requireSecretID(w, req.SecretID) {
		return
	}

	if len(req.RemoveReplicaRegions) == 0 {
		writeSecretsManagerError(w, errInvalidParameter,
			"You must provide at least one Region in the RemoveReplicaRegions parameter.", http.StatusBadRequest)

		return
	}

	for _, region := range req.RemoveReplicaRegions {
		if err := validateRegionName(region); err != nil {
			writeStorageError(w, err)

			return
		}
	}

	secret, err := s.storage.RemoveRegionsFromReplication(r.Context(), req.SecretID, req.RemoveReplicaRegions)
	if err != nil {
		writeStorageError(w, err)

		return
	}

	writeJSONResponse(w, RemoveRegionsFromReplicationResponse{
		ARN: secret.ARN,
		// A secret that was never replicated answers with an empty list, not null.
		ReplicationStatus: append([]ReplicationStatus{}, secret.ReplicationStatus...),
	})
}
