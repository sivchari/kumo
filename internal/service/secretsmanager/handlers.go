package secretsmanager

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/sivchari/kumo/internal/service"
)

// Error codes for Secrets Manager.
const (
	errResourceNotFound     = "ResourceNotFoundException"
	errResourceExists       = "ResourceExistsException"
	errInvalidParameter     = "InvalidParameterException"
	errInternalServiceError = "InternalServiceError"
	errInvalidAction        = "InvalidAction"
	errInvalidRequest       = "InvalidRequestException"
	errLimitExceeded        = "LimitExceededException"

	msgSecretScheduledForDeletion = "You can't perform this operation on a secret that's scheduled for deletion."
	// msgSecretMarkedForDeletion is the AWS wording that clients such as
	// terraform-provider-aws match to treat a secret's sub-resources as gone.
	msgSecretMarkedForDeletion = "You can't perform this operation on the secret because it was marked for deletion."
	msgSecretIDRequired        = "You must provide a value for the SecretId parameter."
	msgParseFailed             = "Failed to parse request body"
)

const (
	// minToken and maxToken bound ClientRequestToken, which becomes a VersionId.
	minToken = 32
	maxToken = 64
	// maxSecretIDLength bounds SecretId, a name or an ARN.
	maxSecretIDLength = 2048

	millisPerSecond = 1000
)

// decodeRequest reads the JSON body into req, answering with
// InvalidParameterException when it is malformed.
func decodeRequest(w http.ResponseWriter, r *http.Request, req any) bool {
	if err := service.ReadJSONRequest(r, req); err != nil {
		writeSecretsManagerError(w, errInvalidParameter, msgParseFailed, http.StatusBadRequest)

		return false
	}

	return true
}

// requireSecretID answers with InvalidParameterException unless id is a
// plausible SecretId.
func requireSecretID(w http.ResponseWriter, id string) bool {
	if id == "" {
		writeSecretsManagerError(w, errInvalidParameter, msgSecretIDRequired, http.StatusBadRequest)

		return false
	}

	if longerThan(id, maxSecretIDLength) {
		writeSecretsManagerError(w, errInvalidParameter, "SecretId must be at most 2048 characters.", http.StatusBadRequest)

		return false
	}

	return true
}

// validToken answers with InvalidParameterException when a non-empty
// ClientRequestToken is outside the 32-64 character range.
func validToken(w http.ResponseWriter, token string) bool {
	if token != "" && (len(token) < minToken || len(token) > maxToken) {
		writeSecretsManagerError(w, errInvalidParameter,
			"ClientRequestToken must be between 32 and 64 characters.", http.StatusBadRequest)

		return false
	}

	return true
}

// writeStorageError translates a storage error into the AWS error response.
// Secrets Manager reports every service exception with HTTP 400.
func writeStorageError(w http.ResponseWriter, err error) {
	var sErr *SecretError
	if errors.As(err, &sErr) {
		writeSecretsManagerError(w, sErr.Code, sErr.Message, http.StatusBadRequest)

		return
	}

	writeSecretsManagerError(w, errInternalServiceError, "Internal server error", http.StatusInternalServerError)
}

// epoch converts a time to the fractional epoch seconds AWS JSON uses.
func epoch(t time.Time) float64 {
	return float64(t.UnixMilli()) / millisPerSecond
}

// optEpoch converts an optional time to epoch seconds.
func optEpoch(t *time.Time) *float64 {
	if t == nil {
		return nil
	}

	v := epoch(*t)

	return &v
}

// CreateSecret handles the CreateSecret action.
func (s *Service) CreateSecret(w http.ResponseWriter, r *http.Request) {
	var req CreateSecretRequest
	if !decodeRequest(w, r, &req) {
		return
	}

	if err := validateName(req.Name); err != nil {
		writeStorageError(w, err)

		return
	}

	if req.SecretString != "" && len(req.SecretBinary) > 0 {
		writeSecretsManagerError(w, errInvalidParameter, "You can't specify both SecretString and SecretBinary.", http.StatusBadRequest)

		return
	}

	if err := validateSettings(req.Description, req.KmsKeyID, req.SecretString, req.SecretBinary); err != nil {
		writeStorageError(w, err)

		return
	}

	if !validToken(w, req.ClientRequestToken) {
		return
	}

	secret, err := s.storage.CreateSecret(r.Context(), &req)
	if err != nil {
		writeStorageError(w, err)

		return
	}

	// A retried call reports the version it created, even if AWSCURRENT has
	// moved on since.
	versionID := req.ClientRequestToken
	if secret.VersionIDs[versionID] == nil {
		versionID = secret.currentVersionID()
	}

	writeJSONResponse(w, CreateSecretResponse{
		ARN:               secret.ARN,
		Name:              secret.Name,
		VersionID:         versionID,
		ReplicationStatus: secret.ReplicationStatus,
	})
}

// GetSecretValue handles the GetSecretValue action.
func (s *Service) GetSecretValue(w http.ResponseWriter, r *http.Request) {
	var req GetSecretValueRequest
	if !decodeRequest(w, r, &req) || !requireSecretID(w, req.SecretID) {
		return
	}

	secret, version, err := s.storage.GetSecretValue(r.Context(), req.SecretID, req.VersionID, req.VersionStage)
	if err != nil {
		writeStorageError(w, err)

		return
	}

	writeJSONResponse(w, GetSecretValueResponse{
		ARN:           secret.ARN,
		Name:          secret.Name,
		VersionID:     version.VersionID,
		SecretBinary:  version.SecretBinary,
		SecretString:  version.SecretString,
		VersionStages: version.VersionStages,
		CreatedDate:   epoch(version.CreatedDate),
	})
}

// PutSecretValue handles the PutSecretValue action.
func (s *Service) PutSecretValue(w http.ResponseWriter, r *http.Request) {
	var req PutSecretValueRequest
	if !decodeRequest(w, r, &req) || !requireSecretID(w, req.SecretID) || !validToken(w, req.ClientRequestToken) {
		return
	}

	if req.SecretString != "" && len(req.SecretBinary) > 0 {
		writeSecretsManagerError(w, errInvalidParameter, "You can't specify both SecretString and SecretBinary.", http.StatusBadRequest)

		return
	}

	if req.SecretString == "" && len(req.SecretBinary) == 0 {
		writeSecretsManagerError(w, errInvalidParameter, "You must provide either SecretString or SecretBinary.", http.StatusBadRequest)

		return
	}

	if err := validateSecretValue(req.SecretString, req.SecretBinary); err != nil {
		writeStorageError(w, err)

		return
	}

	if len(req.VersionStages) > maxStageLabels {
		writeSecretsManagerError(w, errInvalidParameter, "VersionStages can have at most 20 labels.", http.StatusBadRequest)

		return
	}

	secret, version, err := s.storage.PutSecretValue(r.Context(), req.SecretID, req.ClientRequestToken, req.SecretString, req.SecretBinary, req.VersionStages)
	if err != nil {
		writeStorageError(w, err)

		return
	}

	writeJSONResponse(w, PutSecretValueResponse{
		ARN:           secret.ARN,
		Name:          secret.Name,
		VersionID:     version.VersionID,
		VersionStages: version.VersionStages,
	})
}

// DeleteSecret handles the DeleteSecret action.
func (s *Service) DeleteSecret(w http.ResponseWriter, r *http.Request) {
	var req DeleteSecretRequest
	if !decodeRequest(w, r, &req) || !requireSecretID(w, req.SecretID) {
		return
	}

	var window int64

	if req.RecoveryWindowInDays != nil {
		window = *req.RecoveryWindowInDays

		if req.ForceDeleteWithoutRecovery {
			writeSecretsManagerError(w, errInvalidParameter,
				"You can't use ForceDeleteWithoutRecovery in conjunction with RecoveryWindowInDays.", http.StatusBadRequest)

			return
		}

		if window < minRecoveryWindow || window > maxRecoveryWindow {
			writeSecretsManagerError(w, errInvalidParameter,
				"RecoveryWindowInDays value must be between 7 and 30 days (inclusive).", http.StatusBadRequest)

			return
		}
	}

	secret, err := s.storage.DeleteSecret(r.Context(), req.SecretID, window, req.ForceDeleteWithoutRecovery)
	if err != nil {
		writeStorageError(w, err)

		return
	}

	deletion := secret.DeletedDate
	if secret.ScheduledDeletionDate != nil {
		deletion = secret.ScheduledDeletionDate
	}

	var deletionDate float64
	if deletion != nil {
		deletionDate = epoch(*deletion)
	}

	writeJSONResponse(w, DeleteSecretResponse{
		ARN:          secret.ARN,
		Name:         secret.Name,
		DeletionDate: deletionDate,
	})
}

// RestoreSecret handles the RestoreSecret action.
func (s *Service) RestoreSecret(w http.ResponseWriter, r *http.Request) {
	var req RestoreSecretRequest
	if !decodeRequest(w, r, &req) || !requireSecretID(w, req.SecretID) {
		return
	}

	secret, err := s.storage.RestoreSecret(r.Context(), req.SecretID)
	if err != nil {
		writeStorageError(w, err)

		return
	}

	writeJSONResponse(w, RestoreSecretResponse{ARN: secret.ARN, Name: secret.Name})
}

// convertSecretsToListEntries converts secrets to list entries.
func convertSecretsToListEntries(secrets []*Secret) []SecretListEntry {
	secretList := make([]SecretListEntry, 0, len(secrets))

	for _, secret := range secrets {
		secretList = append(secretList, SecretListEntry{
			ARN:                            secret.ARN,
			Name:                           secret.Name,
			Description:                    secret.Description,
			KmsKeyID:                       secret.KmsKeyID,
			RotationEnabled:                secret.RotationEnabled,
			RotationLambdaARN:              secret.RotationLambdaARN,
			RotationRules:                  secret.RotationRules,
			LastRotatedDate:                optEpoch(secret.LastRotationDate),
			LastChangedDate:                optEpoch(&secret.LastChangedDate),
			LastAccessedDate:               optEpoch(secret.LastAccessedDate),
			DeletedDate:                    optEpoch(secret.DeletedDate),
			NextRotationDate:               optEpoch(secret.NextRotationDate),
			Tags:                           secret.Tags,
			SecretVersionsToStages:         secret.versionStages(),
			OwningService:                  secret.OwningService,
			CreatedDate:                    epoch(secret.CreatedDate),
			PrimaryRegion:                  secret.PrimaryRegion,
			Type:                           secret.Type,
			ExternalSecretRotationMetadata: secret.ExternalSecretRotationMetadata,
			ExternalSecretRotationRoleArn:  secret.ExternalSecretRotationRoleArn,
		})
	}

	return secretList
}

// DescribeSecret handles the DescribeSecret action.
func (s *Service) DescribeSecret(w http.ResponseWriter, r *http.Request) {
	var req DescribeSecretRequest
	if !decodeRequest(w, r, &req) || !requireSecretID(w, req.SecretID) {
		return
	}

	secret, err := s.storage.DescribeSecret(r.Context(), req.SecretID)
	if err != nil {
		writeStorageError(w, err)

		return
	}

	writeJSONResponse(w, buildDescribeSecretResponse(secret))
}

// buildDescribeSecretResponse builds the DescribeSecret response.
func buildDescribeSecretResponse(secret *Secret) DescribeSecretResponse {
	return DescribeSecretResponse{
		ARN:                secret.ARN,
		Name:               secret.Name,
		Description:        secret.Description,
		KmsKeyID:           secret.KmsKeyID,
		RotationEnabled:    secret.RotationEnabled,
		RotationLambdaARN:  secret.RotationLambdaARN,
		RotationRules:      secret.RotationRules,
		LastRotatedDate:    optEpoch(secret.LastRotationDate),
		LastChangedDate:    optEpoch(&secret.LastChangedDate),
		LastAccessedDate:   optEpoch(secret.LastAccessedDate),
		DeletedDate:        optEpoch(secret.DeletedDate),
		NextRotationDate:   optEpoch(secret.NextRotationDate),
		Tags:               secret.Tags,
		VersionIDsToStages: secret.versionStages(),
		OwningService:      secret.OwningService,
		CreatedDate:        epoch(secret.CreatedDate),
		PrimaryRegion:      secret.PrimaryRegion,
		ReplicationStatus:  secret.ReplicationStatus,
	}
}

// UpdateSecret handles the UpdateSecret action.
func (s *Service) UpdateSecret(w http.ResponseWriter, r *http.Request) {
	var req UpdateSecretRequest
	if !decodeRequest(w, r, &req) || !requireSecretID(w, req.SecretID) || !validToken(w, req.ClientRequestToken) {
		return
	}

	if req.SecretString != "" && len(req.SecretBinary) > 0 {
		writeSecretsManagerError(w, errInvalidParameter, "You can't specify both SecretString and SecretBinary.", http.StatusBadRequest)

		return
	}

	// The limits apply to what is given; nothing given is within them.
	description, kmsKeyID := "", ""
	if req.Description != nil {
		description = *req.Description
	}

	if req.KmsKeyID != nil {
		kmsKeyID = *req.KmsKeyID
	}

	if err := validateSettings(description, kmsKeyID, req.SecretString, req.SecretBinary); err != nil {
		writeStorageError(w, err)

		return
	}

	secret, version, err := s.storage.UpdateSecret(r.Context(), &req)
	if err != nil {
		writeStorageError(w, err)

		return
	}

	resp := UpdateSecretResponse{
		ARN:  secret.ARN,
		Name: secret.Name,
	}

	if version != nil {
		resp.VersionID = version.VersionID
	}

	writeJSONResponse(w, resp)
}

// GetResourcePolicy returns the resource policy for an existing secret.
func (s *Service) GetResourcePolicy(w http.ResponseWriter, r *http.Request) {
	var req GetResourcePolicyRequest
	if !decodeRequest(w, r, &req) || !requireSecretID(w, req.SecretID) {
		return
	}

	secret, policy, err := s.storage.GetResourcePolicy(r.Context(), req.SecretID)
	if err != nil {
		writeStorageError(w, err)

		return
	}

	writeJSONResponse(w, GetResourcePolicyResponse{
		ARN:            secret.ARN,
		Name:           secret.Name,
		ResourcePolicy: policy,
	})
}

// PutResourcePolicy attaches a resource policy to a secret.
func (s *Service) PutResourcePolicy(w http.ResponseWriter, r *http.Request) {
	var req PutResourcePolicyRequest
	if !decodeRequest(w, r, &req) || !requireSecretID(w, req.SecretID) || !validPolicyLength(w, req.ResourcePolicy) {
		return
	}

	if msg := checkPolicySyntax(req.ResourcePolicy); msg != "" {
		writeSecretsManagerError(w, errMalformedPolicy, msg, http.StatusBadRequest)

		return
	}

	if req.BlockPublicPolicy && grantsBroadAccess(req.ResourcePolicy) {
		writeSecretsManagerError(w, errPublicPolicy,
			"The resource policy grants broad access to the secret, which BlockPublicPolicy prevents.", http.StatusBadRequest)

		return
	}

	secret, err := s.storage.PutResourcePolicy(r.Context(), req.SecretID, req.ResourcePolicy)
	if err != nil {
		writeStorageError(w, err)

		return
	}

	writeJSONResponse(w, PutResourcePolicyResponse{
		ARN:  secret.ARN,
		Name: secret.Name,
	})
}

// DeleteResourcePolicy removes the resource policy from a secret.
func (s *Service) DeleteResourcePolicy(w http.ResponseWriter, r *http.Request) {
	var req DeleteResourcePolicyRequest
	if !decodeRequest(w, r, &req) || !requireSecretID(w, req.SecretID) {
		return
	}

	secret, err := s.storage.DeleteResourcePolicy(r.Context(), req.SecretID)
	if err != nil {
		writeStorageError(w, err)

		return
	}

	writeJSONResponse(w, DeleteResourcePolicyResponse{
		ARN:  secret.ARN,
		Name: secret.Name,
	})
}

// writeJSONResponse writes a JSON response with HTTP 200 OK.
func writeJSONResponse(w http.ResponseWriter, v any) {
	service.WriteJSONResponse(w, service.ContentTypeAmzJSON11, v)
}

// writeSecretsManagerError writes a Secrets Manager error response in JSON format.
func writeSecretsManagerError(w http.ResponseWriter, code, message string, status int) {
	w.Header().Set("Content-Type", "application/x-amz-json-1.1")
	w.Header().Set("x-amzn-RequestId", uuid.New().String())
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(ErrorResponse{
		Type:    code,
		Message: message,
	})
}

// DispatchAction routes the request to the appropriate handler based on X-Amz-Target header.
// This method implements the JSONProtocolService interface.
func (s *Service) DispatchAction(w http.ResponseWriter, r *http.Request) {
	target := r.Header.Get("X-Amz-Target")
	action := strings.TrimPrefix(target, "secretsmanager.")

	handler, ok := s.actions()[action]
	if !ok {
		writeSecretsManagerError(w, errInvalidAction, "The action "+action+" is not valid", http.StatusBadRequest)

		return
	}

	handler(w, r)
}

// actions maps each supported API action to its handler.
func (s *Service) actions() map[string]http.HandlerFunc {
	return map[string]http.HandlerFunc{
		"CreateSecret":                 s.CreateSecret,
		"GetSecretValue":               s.GetSecretValue,
		"RotateSecret":                 s.RotateSecret,
		"CancelRotateSecret":           s.CancelRotateSecret,
		"BatchGetSecretValue":          s.BatchGetSecretValue,
		"ValidateResourcePolicy":       s.ValidateResourcePolicy,
		"PutSecretValue":               s.PutSecretValue,
		"DeleteSecret":                 s.DeleteSecret,
		"RestoreSecret":                s.RestoreSecret,
		"TagResource":                  s.TagResource,
		"UntagResource":                s.UntagResource,
		"ReplicateSecretToRegions":     s.ReplicateSecretToRegions,
		"RemoveRegionsFromReplication": s.RemoveRegionsFromReplication,
		"ListSecrets":                  s.ListSecrets,
		"ListSecretVersionIds":         s.ListSecretVersionIDs,
		"UpdateSecretVersionStage":     s.UpdateSecretVersionStage,
		"DescribeSecret":               s.DescribeSecret,
		"UpdateSecret":                 s.UpdateSecret,
		"GetRandomPassword":            s.GetRandomPassword,
		"GetResourcePolicy":            s.GetResourcePolicy,
		"PutResourcePolicy":            s.PutResourcePolicy,
		"DeleteResourcePolicy":         s.DeleteResourcePolicy,
	}
}
