// Package secretsmanager provides Secrets Manager service emulation for kumo.
package secretsmanager

import (
	"time"

	"github.com/sivchari/kumo/internal/service"
)

// Secret represents a secret in Secrets Manager.
//
// The secret value lives only in VersionIDs; the version holding the
// AWSCURRENT staging label is the current value.
type Secret struct {
	ARN                            string
	Name                           string
	Description                    string
	KmsKeyID                       string
	CreatedDate                    time.Time
	LastChangedDate                time.Time
	LastAccessedDate               *time.Time
	DeletedDate                    *time.Time
	Tags                           []Tag
	VersionIDs                     map[string]*SecretVersion
	RotationEnabled                bool
	RotationLambdaARN              string
	RotationRules                  *RotationRules
	PrimaryRegion                  string
	ReplicationStatus              []ReplicationStatus
	OwningService                  string
	NextRotationDate               *time.Time
	LastRotationDate               *time.Time
	LastFailedRotation             *time.Time // last failure of a scheduled rotation
	RecoveryWindowInDays           int64
	ScheduledDeletionDate          *time.Time
	Type                           string
	ExternalSecretRotationMetadata []ExternalSecretRotationMetadataItem
	ExternalSecretRotationRoleArn  string
}

// SecretVersion represents a version of a secret.
//
// A version without a value is the placeholder a rotation creates for the
// AWSPENDING label before the rotation function stores the new value.
type SecretVersion struct {
	VersionID        string
	SecretString     string
	SecretBinary     []byte
	VersionStages    []string
	CreatedDate      time.Time
	LastAccessedDate *time.Time
	KmsKeyID         string
}

// Tag represents a tag.
type Tag struct {
	Key   string `json:"Key"`
	Value string `json:"Value"`
}

// RotationRules represents rotation rules.
type RotationRules struct {
	AutomaticallyAfterDays int64  `json:"AutomaticallyAfterDays,omitempty"`
	Duration               string `json:"Duration,omitempty"`
	ScheduleExpression     string `json:"ScheduleExpression,omitempty"`
}

// ReplicationStatus represents replication status.
type ReplicationStatus struct {
	Region           string `json:"Region"`
	KmsKeyID         string `json:"KmsKeyId,omitempty"`
	Status           string `json:"Status"`
	StatusMessage    string `json:"StatusMessage,omitempty"`
	LastAccessedDate *int64 `json:"LastAccessedDate,omitempty"`
}

// CreateSecretRequest is the request for CreateSecret.
type CreateSecretRequest struct {
	Name                        string          `json:"Name"`
	ClientRequestToken          string          `json:"ClientRequestToken,omitempty"`
	Description                 string          `json:"Description,omitempty"`
	KmsKeyID                    string          `json:"KmsKeyId,omitempty"`
	SecretBinary                []byte          `json:"SecretBinary,omitempty"`
	SecretString                string          `json:"SecretString,omitempty"`
	Tags                        []Tag           `json:"Tags,omitempty"`
	AddReplicaRegions           []ReplicaRegion `json:"AddReplicaRegions,omitempty"`
	ForceOverwriteReplicaSecret bool            `json:"ForceOverwriteReplicaSecret,omitempty"`
}

// ReplicaRegion represents a replica region.
type ReplicaRegion struct {
	Region   string `json:"Region"`
	KmsKeyID string `json:"KmsKeyId,omitempty"`
}

// CreateSecretResponse is the response for CreateSecret.
type CreateSecretResponse struct {
	ARN               string              `json:"ARN"`
	Name              string              `json:"Name"`
	VersionID         string              `json:"VersionId,omitempty"`
	ReplicationStatus []ReplicationStatus `json:"ReplicationStatus,omitempty"`
}

// GetSecretValueRequest is the request for GetSecretValue.
type GetSecretValueRequest struct {
	SecretID     string `json:"SecretId"`
	VersionID    string `json:"VersionId,omitempty"`
	VersionStage string `json:"VersionStage,omitempty"`
}

// GetSecretValueResponse is the response for GetSecretValue.
type GetSecretValueResponse struct {
	ARN           string   `json:"ARN"`
	Name          string   `json:"Name"`
	VersionID     string   `json:"VersionId"`
	SecretBinary  []byte   `json:"SecretBinary,omitempty"`
	SecretString  string   `json:"SecretString,omitempty"`
	VersionStages []string `json:"VersionStages"`
	CreatedDate   float64  `json:"CreatedDate"`
}

// PutSecretValueRequest is the request for PutSecretValue.
type PutSecretValueRequest struct {
	SecretID           string   `json:"SecretId"`
	ClientRequestToken string   `json:"ClientRequestToken,omitempty"`
	RotationToken      string   `json:"RotationToken,omitempty"`
	SecretBinary       []byte   `json:"SecretBinary,omitempty"`
	SecretString       string   `json:"SecretString,omitempty"`
	VersionStages      []string `json:"VersionStages,omitempty"`
}

// PutSecretValueResponse is the response for PutSecretValue.
type PutSecretValueResponse struct {
	ARN           string   `json:"ARN"`
	Name          string   `json:"Name"`
	VersionID     string   `json:"VersionId"`
	VersionStages []string `json:"VersionStages"`
}

// DeleteSecretRequest is the request for DeleteSecret.
type DeleteSecretRequest struct {
	SecretID                   string `json:"SecretId"`
	RecoveryWindowInDays       *int64 `json:"RecoveryWindowInDays,omitempty"`
	ForceDeleteWithoutRecovery bool   `json:"ForceDeleteWithoutRecovery,omitempty"`
}

// DeleteSecretResponse is the response for DeleteSecret.
type DeleteSecretResponse struct {
	ARN          string  `json:"ARN"`
	Name         string  `json:"Name"`
	DeletionDate float64 `json:"DeletionDate"`
}

// ListSecretsRequest is the request for ListSecrets.
type ListSecretsRequest struct {
	Filters                []Filter `json:"Filters,omitempty"`
	MaxResults             *int     `json:"MaxResults,omitempty"`
	NextToken              string   `json:"NextToken,omitempty"`
	SortBy                 string   `json:"SortBy,omitempty"`
	SortOrder              string   `json:"SortOrder,omitempty"`
	IncludePlannedDeletion bool     `json:"IncludePlannedDeletion,omitempty"`
}

// Filter represents a filter.
type Filter struct {
	Key    string   `json:"Key"`
	Values []string `json:"Values"`
}

// ListSecretsResponse is the response for ListSecrets.
type ListSecretsResponse struct {
	SecretList []SecretListEntry `json:"SecretList"`
	NextToken  string            `json:"NextToken,omitempty"`
}

// SecretListEntry represents a secret in list response.
type SecretListEntry struct {
	ARN                            string                               `json:"ARN"`
	Name                           string                               `json:"Name"`
	Description                    string                               `json:"Description,omitempty"`
	KmsKeyID                       string                               `json:"KmsKeyId,omitempty"`
	RotationEnabled                bool                                 `json:"RotationEnabled"`
	RotationLambdaARN              string                               `json:"RotationLambdaARN,omitempty"`
	RotationRules                  *RotationRules                       `json:"RotationRules,omitempty"`
	LastRotatedDate                *float64                             `json:"LastRotatedDate,omitempty"`
	LastChangedDate                *float64                             `json:"LastChangedDate,omitempty"`
	LastAccessedDate               *float64                             `json:"LastAccessedDate,omitempty"`
	DeletedDate                    *float64                             `json:"DeletedDate,omitempty"`
	NextRotationDate               *float64                             `json:"NextRotationDate,omitempty"`
	Tags                           []Tag                                `json:"Tags,omitempty"`
	SecretVersionsToStages         map[string][]string                  `json:"SecretVersionsToStages,omitempty"`
	OwningService                  string                               `json:"OwningService,omitempty"`
	CreatedDate                    float64                              `json:"CreatedDate"`
	PrimaryRegion                  string                               `json:"PrimaryRegion,omitempty"`
	Type                           string                               `json:"Type,omitempty"`
	ExternalSecretRotationMetadata []ExternalSecretRotationMetadataItem `json:"ExternalSecretRotationMetadata,omitempty"`
	ExternalSecretRotationRoleArn  string                               `json:"ExternalSecretRotationRoleArn,omitempty"`
}

// DescribeSecretRequest is the request for DescribeSecret.
type DescribeSecretRequest struct {
	SecretID string `json:"SecretId"`
}

// DescribeSecretResponse is the response for DescribeSecret.
type DescribeSecretResponse struct {
	ARN                string              `json:"ARN"`
	Name               string              `json:"Name"`
	Description        string              `json:"Description,omitempty"`
	KmsKeyID           string              `json:"KmsKeyId,omitempty"`
	RotationEnabled    bool                `json:"RotationEnabled"`
	RotationLambdaARN  string              `json:"RotationLambdaARN,omitempty"`
	RotationRules      *RotationRules      `json:"RotationRules,omitempty"`
	LastRotatedDate    *float64            `json:"LastRotatedDate,omitempty"`
	LastChangedDate    *float64            `json:"LastChangedDate,omitempty"`
	LastAccessedDate   *float64            `json:"LastAccessedDate,omitempty"`
	DeletedDate        *float64            `json:"DeletedDate,omitempty"`
	NextRotationDate   *float64            `json:"NextRotationDate,omitempty"`
	Tags               []Tag               `json:"Tags,omitempty"`
	VersionIDsToStages map[string][]string `json:"VersionIdsToStages,omitempty"`
	OwningService      string              `json:"OwningService,omitempty"`
	CreatedDate        float64             `json:"CreatedDate"`
	PrimaryRegion      string              `json:"PrimaryRegion,omitempty"`
	ReplicationStatus  []ReplicationStatus `json:"ReplicationStatus,omitempty"`
}

// UpdateSecretRequest is the request for UpdateSecret.
type UpdateSecretRequest struct {
	SecretID           string `json:"SecretId"`
	ClientRequestToken string `json:"ClientRequestToken,omitempty"`
	// Description and KmsKeyID keep what is stored when left out, and an empty
	// one clears it. An empty key is aws/secretsmanager.
	Description  *string `json:"Description,omitempty"`
	KmsKeyID     *string `json:"KmsKeyId,omitempty"`
	SecretBinary []byte  `json:"SecretBinary,omitempty"`
	SecretString string  `json:"SecretString,omitempty"`
}

// UpdateSecretResponse is the response for UpdateSecret.
type UpdateSecretResponse struct {
	ARN       string `json:"ARN"`
	Name      string `json:"Name"`
	VersionID string `json:"VersionId,omitempty"`
}

// RestoreSecretRequest is the request for RestoreSecret.
type RestoreSecretRequest struct {
	SecretID string `json:"SecretId"`
}

// RestoreSecretResponse is the response for RestoreSecret.
type RestoreSecretResponse struct {
	ARN  string `json:"ARN"`
	Name string `json:"Name"`
}

// TagResourceRequest is the request for TagResource.
type TagResourceRequest struct {
	SecretID string `json:"SecretId"`
	Tags     []Tag  `json:"Tags"`
}

// UntagResourceRequest is the request for UntagResource.
type UntagResourceRequest struct {
	SecretID string   `json:"SecretId"`
	TagKeys  []string `json:"TagKeys"`
}

// ReplicateSecretToRegionsRequest is the request for ReplicateSecretToRegions.
type ReplicateSecretToRegionsRequest struct {
	SecretID                    string          `json:"SecretId"`
	AddReplicaRegions           []ReplicaRegion `json:"AddReplicaRegions"`
	ForceOverwriteReplicaSecret bool            `json:"ForceOverwriteReplicaSecret,omitempty"`
}

// ReplicateSecretToRegionsResponse is the response for ReplicateSecretToRegions.
type ReplicateSecretToRegionsResponse struct {
	ARN               string              `json:"ARN"`
	ReplicationStatus []ReplicationStatus `json:"ReplicationStatus"`
}

// RemoveRegionsFromReplicationRequest is the request for RemoveRegionsFromReplication.
type RemoveRegionsFromReplicationRequest struct {
	SecretID             string   `json:"SecretId"`
	RemoveReplicaRegions []string `json:"RemoveReplicaRegions"`
}

// RemoveRegionsFromReplicationResponse is the response for RemoveRegionsFromReplication.
type RemoveRegionsFromReplicationResponse struct {
	ARN               string              `json:"ARN"`
	ReplicationStatus []ReplicationStatus `json:"ReplicationStatus"`
}

// ListSecretVersionIDsRequest is the request for ListSecretVersionIds.
type ListSecretVersionIDsRequest struct {
	SecretID          string `json:"SecretId"`
	IncludeDeprecated bool   `json:"IncludeDeprecated,omitempty"`
	MaxResults        *int   `json:"MaxResults,omitempty"`
	NextToken         string `json:"NextToken,omitempty"`
}

// ListSecretVersionIDsResponse is the response for ListSecretVersionIds.
type ListSecretVersionIDsResponse struct {
	ARN       string                    `json:"ARN"`
	Name      string                    `json:"Name"`
	NextToken string                    `json:"NextToken,omitempty"`
	Versions  []SecretVersionsListEntry `json:"Versions"`
}

// SecretVersionsListEntry represents a version in the ListSecretVersionIds response.
type SecretVersionsListEntry struct {
	CreatedDate      float64  `json:"CreatedDate"`
	KmsKeyIDs        []string `json:"KmsKeyIds,omitempty"`
	LastAccessedDate *float64 `json:"LastAccessedDate,omitempty"`
	VersionID        string   `json:"VersionId"`
	VersionStages    []string `json:"VersionStages,omitempty"`
}

// UpdateSecretVersionStageRequest is the request for UpdateSecretVersionStage.
type UpdateSecretVersionStageRequest struct {
	SecretID            string `json:"SecretId"`
	VersionStage        string `json:"VersionStage"`
	MoveToVersionID     string `json:"MoveToVersionId,omitempty"`
	RemoveFromVersionID string `json:"RemoveFromVersionId,omitempty"`
}

// UpdateSecretVersionStageResponse is the response for UpdateSecretVersionStage.
type UpdateSecretVersionStageResponse struct {
	ARN  string `json:"ARN"`
	Name string `json:"Name"`
}

// BatchGetSecretValueRequest is the request for BatchGetSecretValue.
type BatchGetSecretValueRequest struct {
	Filters      []Filter `json:"Filters,omitempty"`
	MaxResults   *int     `json:"MaxResults,omitempty"`
	NextToken    string   `json:"NextToken,omitempty"`
	SecretIDList []string `json:"SecretIdList,omitempty"`
}

// BatchGetSecretValueResponse is the response for BatchGetSecretValue.
type BatchGetSecretValueResponse struct {
	Errors       []APIErrorType     `json:"Errors,omitempty"`
	NextToken    string             `json:"NextToken,omitempty"`
	SecretValues []SecretValueEntry `json:"SecretValues"`
}

// APIErrorType describes why one secret of a batch could not be retrieved.
type APIErrorType struct {
	ErrorCode string `json:"ErrorCode"`
	Message   string `json:"Message"`
	SecretID  string `json:"SecretId"`
}

// SecretValueEntry is one retrieved secret in a BatchGetSecretValue response.
type SecretValueEntry struct {
	ARN           string   `json:"ARN"`
	CreatedDate   float64  `json:"CreatedDate"`
	Name          string   `json:"Name"`
	SecretBinary  []byte   `json:"SecretBinary,omitempty"`
	SecretString  string   `json:"SecretString,omitempty"`
	VersionID     string   `json:"VersionId"`
	VersionStages []string `json:"VersionStages"`
}

// ValidateResourcePolicyRequest is the request for ValidateResourcePolicy.
type ValidateResourcePolicyRequest struct {
	ResourcePolicy string `json:"ResourcePolicy"`
	SecretID       string `json:"SecretId,omitempty"`
}

// ValidateResourcePolicyResponse is the response for ValidateResourcePolicy.
type ValidateResourcePolicyResponse struct {
	PolicyValidationPassed bool                    `json:"PolicyValidationPassed"`
	ValidationErrors       []ValidationErrorsEntry `json:"ValidationErrors"`
}

// ValidationErrorsEntry is one failed check of ValidateResourcePolicy.
type ValidationErrorsEntry struct {
	CheckName    string `json:"CheckName"`
	ErrorMessage string `json:"ErrorMessage"`
}

// RotateSecretRequest is the request for RotateSecret.
type RotateSecretRequest struct {
	SecretID                       string                               `json:"SecretId"`
	ClientRequestToken             string                               `json:"ClientRequestToken,omitempty"`
	RotateImmediately              *bool                                `json:"RotateImmediately,omitempty"`
	RotationLambdaARN              string                               `json:"RotationLambdaARN,omitempty"`
	RotationRules                  *RotationRules                       `json:"RotationRules,omitempty"`
	ExternalSecretRotationMetadata []ExternalSecretRotationMetadataItem `json:"ExternalSecretRotationMetadata,omitempty"`
	ExternalSecretRotationRoleArn  string                               `json:"ExternalSecretRotationRoleArn,omitempty"`
}

// RotateSecretResponse is the response for RotateSecret.
type RotateSecretResponse struct {
	ARN       string `json:"ARN"`
	Name      string `json:"Name"`
	VersionID string `json:"VersionId,omitempty"`
}

// CancelRotateSecretRequest is the request for CancelRotateSecret.
type CancelRotateSecretRequest struct {
	SecretID string `json:"SecretId"`
}

// CancelRotateSecretResponse is the response for CancelRotateSecret.
type CancelRotateSecretResponse struct {
	ARN       string `json:"ARN"`
	Name      string `json:"Name"`
	VersionID string `json:"VersionId,omitempty"`
}

// RotationEvent is the payload Secrets Manager sends to a rotation Lambda
// function for each step of a rotation.
//
// RotationToken is only sent when the function rotates the secret through an
// assumed role or across accounts, which kumo does not model.
type RotationEvent struct {
	Step               string `json:"Step"`
	SecretID           string `json:"SecretId"`
	ClientRequestToken string `json:"ClientRequestToken"`
	RotationToken      string `json:"RotationToken,omitempty"`
}

// GetRandomPasswordRequest is the request for GetRandomPassword.
type GetRandomPasswordRequest struct {
	ExcludeCharacters       string `json:"ExcludeCharacters,omitempty"`
	ExcludeLowercase        bool   `json:"ExcludeLowercase,omitempty"`
	ExcludeNumbers          bool   `json:"ExcludeNumbers,omitempty"`
	ExcludePunctuation      bool   `json:"ExcludePunctuation,omitempty"`
	ExcludeUppercase        bool   `json:"ExcludeUppercase,omitempty"`
	IncludeSpace            bool   `json:"IncludeSpace,omitempty"`
	PasswordLength          *int64 `json:"PasswordLength,omitempty"`
	RequireEachIncludedType *bool  `json:"RequireEachIncludedType,omitempty"`
}

// GetRandomPasswordResponse is the response for GetRandomPassword.
type GetRandomPasswordResponse struct {
	RandomPassword string `json:"RandomPassword"`
}

// ErrorResponse represents a Secrets Manager error response.
type ErrorResponse struct {
	Type    string `json:"__type"`
	Message string `json:"message"`
}

// SecretError represents a Secrets Manager error.
type SecretError = service.CodedError

// ExternalSecretRotationMetadataItem represents the metadata for external secret rotation.
type ExternalSecretRotationMetadataItem struct {
	Key   string `json:"Key,omitempty"`
	Value string `json:"Value,omitempty"`
}

// GetResourcePolicyRequest is the request for GetResourcePolicy.
type GetResourcePolicyRequest struct {
	SecretID string `json:"SecretId"`
}

// GetResourcePolicyResponse is the response for GetResourcePolicy.
//
// AWS responds with ARN + Name and omits the ResourcePolicy field when no
// policy is attached. terraform-provider-aws treats the missing field as
// "no policy attached".
type GetResourcePolicyResponse struct {
	ARN            string `json:"ARN"`
	Name           string `json:"Name"`
	ResourcePolicy string `json:"ResourcePolicy,omitempty"`
}

// PutResourcePolicyRequest is the request for PutResourcePolicy.
type PutResourcePolicyRequest struct {
	SecretID          string `json:"SecretId"`
	ResourcePolicy    string `json:"ResourcePolicy"`
	BlockPublicPolicy bool   `json:"BlockPublicPolicy,omitempty"`
}

// PutResourcePolicyResponse is the response for PutResourcePolicy.
type PutResourcePolicyResponse struct {
	ARN  string `json:"ARN"`
	Name string `json:"Name"`
}

// DeleteResourcePolicyRequest is the request for DeleteResourcePolicy.
type DeleteResourcePolicyRequest struct {
	SecretID string `json:"SecretId"`
}

// DeleteResourcePolicyResponse is the response for DeleteResourcePolicy.
type DeleteResourcePolicyResponse struct {
	ARN  string `json:"ARN"`
	Name string `json:"Name"`
}
