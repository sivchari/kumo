package ecr

import (
	"time"

	"github.com/sivchari/kumo/internal/service"
)

// Repository represents an ECR repository.
type Repository struct {
	RepositoryArn              string
	RegistryID                 string
	RepositoryName             string
	RepositoryURI              string
	CreatedAt                  time.Time
	ImageTagMutability         string
	ImageScanningConfiguration *ImageScanningConfiguration
	EncryptionConfiguration    *EncryptionConfiguration

	ImageTagMutabilityExclusionFilters []ImageTagMutabilityExclusionFilter `json:",omitempty"`
	// Tags are the resource tags by key.
	Tags map[string]string `json:",omitempty"`
}

// ImageTagMutabilityExclusionFilter names tags that the repository treats the
// other way round from its imageTagMutability. Filter may hold * wildcards.
type ImageTagMutabilityExclusionFilter struct {
	Filter     string `json:"filter"`
	FilterType string `json:"filterType"`
}

// ImageScanningConfiguration represents image scanning configuration.
type ImageScanningConfiguration struct {
	ScanOnPush bool `json:"scanOnPush"`
}

// EncryptionConfiguration represents encryption configuration.
type EncryptionConfiguration struct {
	EncryptionType string `json:"encryptionType,omitempty"`
	KmsKey         string `json:"kmsKey,omitempty"`
}

// Image represents an image in ECR.
type Image struct {
	RegistryID     string
	RepositoryName string
	// ImageID is how a response addresses the image. A stored image holds its
	// first tag here, where versions that kept one tag an image look for it.
	ImageID       *ImageIdentifier `json:",omitempty"`
	Tags          []string         `json:",omitempty"`
	ImageManifest string
	// ManifestMediaType is the media type given with the manifest, which counts
	// when the manifest names none.
	ManifestMediaType string `json:",omitempty"`
	ImageDigest       string
	PushedAt          time.Time
}

// ImageIdentifier identifies an image.
type ImageIdentifier struct {
	ImageDigest string `json:"imageDigest,omitempty"`
	ImageTag    string `json:"imageTag,omitempty"`
}

// ImageDetail represents detailed information about an image. It has no scan
// or pull fields, as kumo neither scans images nor records pulls.
type ImageDetail struct {
	RegistryID             string   `json:"registryId,omitempty"`
	RepositoryName         string   `json:"repositoryName,omitempty"`
	ImageDigest            string   `json:"imageDigest,omitempty"`
	ImageTags              []string `json:"imageTags,omitempty"`
	ImageSizeInBytes       int64    `json:"imageSizeInBytes,omitempty"`
	ImagePushedAt          float64  `json:"imagePushedAt,omitempty"`
	ImageManifestMediaType string   `json:"imageManifestMediaType,omitempty"`
	ArtifactMediaType      string   `json:"artifactMediaType,omitempty"`
	ImageStatus            string   `json:"imageStatus,omitempty"`
	SubjectManifestDigest  string   `json:"subjectManifestDigest,omitempty"`
}

// DescribeImagesRequest is the request for DescribeImages.
type DescribeImagesRequest struct {
	RepositoryName string                `json:"repositoryName"`
	RegistryID     string                `json:"registryId,omitempty"`
	ImageIDs       []ImageIdentifier     `json:"imageIds,omitempty"`
	Filter         *DescribeImagesFilter `json:"filter,omitempty"`
	NextToken      string                `json:"nextToken,omitempty"`
	MaxResults     *int32                `json:"maxResults,omitempty"`
}

// DescribeImagesFilter is the filter for DescribeImages.
type DescribeImagesFilter struct {
	TagStatus   string `json:"tagStatus,omitempty"`
	ImageStatus string `json:"imageStatus,omitempty"`
}

// DescribeImagesResponse is the response for DescribeImages.
type DescribeImagesResponse struct {
	ImageDetails []ImageDetail `json:"imageDetails"`
	NextToken    string        `json:"nextToken,omitempty"`
}

// PutLifecyclePolicyRequest is the request for PutLifecyclePolicy.
type PutLifecyclePolicyRequest struct {
	RegistryID          string `json:"registryId,omitempty"`
	RepositoryName      string `json:"repositoryName"`
	LifecyclePolicyText string `json:"lifecyclePolicyText"`
}

// PutLifecyclePolicyResponse is the response for PutLifecyclePolicy.
type PutLifecyclePolicyResponse struct {
	RegistryID          string `json:"registryId,omitempty"`
	RepositoryName      string `json:"repositoryName,omitempty"`
	LifecyclePolicyText string `json:"lifecyclePolicyText,omitempty"`
}

// GetLifecyclePolicyRequest is the request for GetLifecyclePolicy.
type GetLifecyclePolicyRequest struct {
	RegistryID     string `json:"registryId,omitempty"`
	RepositoryName string `json:"repositoryName"`
}

// GetLifecyclePolicyResponse is the response for GetLifecyclePolicy.
type GetLifecyclePolicyResponse struct {
	RegistryID          string  `json:"registryId,omitempty"`
	RepositoryName      string  `json:"repositoryName,omitempty"`
	LifecyclePolicyText string  `json:"lifecyclePolicyText,omitempty"`
	LastEvaluatedAt     float64 `json:"lastEvaluatedAt,omitempty"`
}

// DeleteLifecyclePolicyRequest is the request for DeleteLifecyclePolicy.
type DeleteLifecyclePolicyRequest struct {
	RegistryID     string `json:"registryId,omitempty"`
	RepositoryName string `json:"repositoryName"`
}

// DeleteLifecyclePolicyResponse is the response for DeleteLifecyclePolicy.
type DeleteLifecyclePolicyResponse struct {
	RegistryID          string  `json:"registryId,omitempty"`
	RepositoryName      string  `json:"repositoryName,omitempty"`
	LifecyclePolicyText string  `json:"lifecyclePolicyText,omitempty"`
	LastEvaluatedAt     float64 `json:"lastEvaluatedAt,omitempty"`
}

// CreateRepositoryRequest is the request for CreateRepository.
type CreateRepositoryRequest struct {
	RepositoryName             string                      `json:"repositoryName"`
	Tags                       []Tag                       `json:"tags,omitempty"`
	ImageTagMutability         string                      `json:"imageTagMutability,omitempty"`
	ImageScanningConfiguration *ImageScanningConfiguration `json:"imageScanningConfiguration,omitempty"`
	EncryptionConfiguration    *EncryptionConfiguration    `json:"encryptionConfiguration,omitempty"`

	ImageTagMutabilityExclusionFilters []ImageTagMutabilityExclusionFilter `json:"imageTagMutabilityExclusionFilters,omitempty"`
}

// PutImageTagMutabilityRequest is the request for PutImageTagMutability.
type PutImageTagMutabilityRequest struct {
	RegistryID                         string                              `json:"registryId,omitempty"`
	RepositoryName                     string                              `json:"repositoryName"`
	ImageTagMutability                 string                              `json:"imageTagMutability"`
	ImageTagMutabilityExclusionFilters []ImageTagMutabilityExclusionFilter `json:"imageTagMutabilityExclusionFilters,omitempty"`
}

// PutImageTagMutabilityResponse is the response for PutImageTagMutability.
type PutImageTagMutabilityResponse struct {
	RegistryID                         string                              `json:"registryId,omitempty"`
	RepositoryName                     string                              `json:"repositoryName,omitempty"`
	ImageTagMutability                 string                              `json:"imageTagMutability,omitempty"`
	ImageTagMutabilityExclusionFilters []ImageTagMutabilityExclusionFilter `json:"imageTagMutabilityExclusionFilters,omitempty"`
}

// Tag represents a tag.
type Tag struct {
	Key   string `json:"Key"`
	Value string `json:"Value"`
}

// ListTagsForResourceRequest is the request for ListTagsForResource.
type ListTagsForResourceRequest struct {
	ResourceArn string `json:"resourceArn"`
}

// ListTagsForResourceResponse is the response for ListTagsForResource.
type ListTagsForResourceResponse struct {
	Tags []Tag `json:"tags"`
}

// TagResourceRequest is the request for TagResource.
type TagResourceRequest struct {
	ResourceArn string `json:"resourceArn"`
	Tags        []Tag  `json:"tags"`
}

// UntagResourceRequest is the request for UntagResource.
type UntagResourceRequest struct {
	ResourceArn string   `json:"resourceArn"`
	TagKeys     []string `json:"tagKeys"`
}

// CreateRepositoryResponse is the response for CreateRepository.
type CreateRepositoryResponse struct {
	Repository *RepositoryOutput `json:"repository"`
}

// RepositoryOutput is the output representation of a repository.
type RepositoryOutput struct {
	RepositoryArn              string                      `json:"repositoryArn"`
	RegistryID                 string                      `json:"registryId"`
	RepositoryName             string                      `json:"repositoryName"`
	RepositoryURI              string                      `json:"repositoryUri"`
	CreatedAt                  float64                     `json:"createdAt"`
	ImageTagMutability         string                      `json:"imageTagMutability,omitempty"`
	ImageScanningConfiguration *ImageScanningConfiguration `json:"imageScanningConfiguration,omitempty"`
	EncryptionConfiguration    *EncryptionConfiguration    `json:"encryptionConfiguration,omitempty"`

	ImageTagMutabilityExclusionFilters []ImageTagMutabilityExclusionFilter `json:"imageTagMutabilityExclusionFilters,omitempty"`
}

// DeleteRepositoryRequest is the request for DeleteRepository.
type DeleteRepositoryRequest struct {
	RepositoryName string `json:"repositoryName"`
	RegistryID     string `json:"registryId,omitempty"`
	Force          bool   `json:"force,omitempty"`
}

// DeleteRepositoryResponse is the response for DeleteRepository.
type DeleteRepositoryResponse struct {
	Repository *RepositoryOutput `json:"repository"`
}

// DescribeRepositoriesRequest is the request for DescribeRepositories.
type DescribeRepositoriesRequest struct {
	RepositoryNames []string `json:"repositoryNames,omitempty"`
	RegistryID      string   `json:"registryId,omitempty"`
	NextToken       string   `json:"nextToken,omitempty"`
	MaxResults      *int32   `json:"maxResults,omitempty"`
}

// DescribeRepositoriesResponse is the response for DescribeRepositories.
type DescribeRepositoriesResponse struct {
	Repositories []RepositoryOutput `json:"repositories"`
	NextToken    string             `json:"nextToken,omitempty"`
}

// ListImagesRequest is the request for ListImages.
type ListImagesRequest struct {
	RepositoryName string            `json:"repositoryName"`
	RegistryID     string            `json:"registryId,omitempty"`
	NextToken      string            `json:"nextToken,omitempty"`
	MaxResults     *int32            `json:"maxResults,omitempty"`
	Filter         *ListImagesFilter `json:"filter,omitempty"`
}

// ListImagesFilter is the filter for ListImages.
type ListImagesFilter struct {
	TagStatus   string `json:"tagStatus,omitempty"`
	ImageStatus string `json:"imageStatus,omitempty"`
}

// ListImagesResponse is the response for ListImages.
type ListImagesResponse struct {
	ImageIDs  []ImageIdentifier `json:"imageIds"`
	NextToken string            `json:"nextToken,omitempty"`
}

// PutImageRequest is the request for PutImage.
type PutImageRequest struct {
	RepositoryName         string `json:"repositoryName"`
	ImageManifest          string `json:"imageManifest"`
	ImageManifestMediaType string `json:"imageManifestMediaType,omitempty"`
	ImageTag               string `json:"imageTag,omitempty"`
	RegistryID             string `json:"registryId,omitempty"`
	ImageDigest            string `json:"imageDigest,omitempty"`
}

// PutImageResponse is the response for PutImage.
type PutImageResponse struct {
	Image *ImageOutput `json:"image"`
}

// ImageOutput is the output representation of an image.
type ImageOutput struct {
	RegistryID             string           `json:"registryId"`
	RepositoryName         string           `json:"repositoryName"`
	ImageID                *ImageIdentifier `json:"imageId"`
	ImageManifest          string           `json:"imageManifest,omitempty"`
	ImageManifestMediaType string           `json:"imageManifestMediaType,omitempty"`
}

// BatchGetImageRequest is the request for BatchGetImage.
type BatchGetImageRequest struct {
	RepositoryName     string            `json:"repositoryName"`
	ImageIDs           []ImageIdentifier `json:"imageIds"`
	RegistryID         string            `json:"registryId,omitempty"`
	AcceptedMediaTypes []string          `json:"acceptedMediaTypes,omitempty"`
}

// BatchGetImageResponse is the response for BatchGetImage.
type BatchGetImageResponse struct {
	Images   []ImageOutput  `json:"images"`
	Failures []ImageFailure `json:"failures,omitempty"`
}

// ImageFailure represents a failure to retrieve an image.
type ImageFailure struct {
	ImageID       *ImageIdentifier `json:"imageId,omitempty"`
	FailureCode   string           `json:"failureCode,omitempty"`
	FailureReason string           `json:"failureReason,omitempty"`
}

// BatchDeleteImageRequest is the request for BatchDeleteImage.
type BatchDeleteImageRequest struct {
	RepositoryName string            `json:"repositoryName"`
	ImageIDs       []ImageIdentifier `json:"imageIds"`
	RegistryID     string            `json:"registryId,omitempty"`
}

// BatchDeleteImageResponse is the response for BatchDeleteImage.
type BatchDeleteImageResponse struct {
	ImageIDs []ImageIdentifier `json:"imageIds,omitempty"`
	Failures []ImageFailure    `json:"failures,omitempty"`
}

// GetAuthorizationTokenRequest is the request for GetAuthorizationToken.
type GetAuthorizationTokenRequest struct {
	RegistryIDs []string `json:"registryIds,omitempty"`
}

// GetAuthorizationTokenResponse is the response for GetAuthorizationToken.
type GetAuthorizationTokenResponse struct {
	AuthorizationData []AuthorizationData `json:"authorizationData"`
}

// AuthorizationData contains authorization data for ECR.
type AuthorizationData struct {
	AuthorizationToken string  `json:"authorizationToken"`
	ExpiresAt          float64 `json:"expiresAt"`
	ProxyEndpoint      string  `json:"proxyEndpoint"`
}

// PutImageScanningConfigurationRequest is the request for
// PutImageScanningConfiguration.
type PutImageScanningConfigurationRequest struct {
	RegistryID                 string                      `json:"registryId,omitempty"`
	RepositoryName             string                      `json:"repositoryName"`
	ImageScanningConfiguration *ImageScanningConfiguration `json:"imageScanningConfiguration"`
}

// PutImageScanningConfigurationResponse is the response for
// PutImageScanningConfiguration.
type PutImageScanningConfigurationResponse struct {
	RegistryID                 string                      `json:"registryId"`
	RepositoryName             string                      `json:"repositoryName"`
	ImageScanningConfiguration *ImageScanningConfiguration `json:"imageScanningConfiguration"`
}

// SetRepositoryPolicyRequest is the request for SetRepositoryPolicy. Force
// is not among its fields: kumo enforces no policy, so none locks a caller out.
type SetRepositoryPolicyRequest struct {
	RegistryID     string `json:"registryId,omitempty"`
	RepositoryName string `json:"repositoryName"`
	PolicyText     string `json:"policyText"`
}

// RepositoryPolicyRequest is the request for GetRepositoryPolicy and
// DeleteRepositoryPolicy.
type RepositoryPolicyRequest struct {
	RegistryID     string `json:"registryId,omitempty"`
	RepositoryName string `json:"repositoryName"`
}

// RepositoryPolicyResponse is the response of the repository policy operations.
type RepositoryPolicyResponse struct {
	RegistryID     string `json:"registryId"`
	RepositoryName string `json:"repositoryName"`
	PolicyText     string `json:"policyText"`
}

// PutRegistryPolicyRequest is the request for PutRegistryPolicy.
type PutRegistryPolicyRequest struct {
	PolicyText string `json:"policyText"`
}

// RegistryPolicyResponse is the response of the registry policy operations.
type RegistryPolicyResponse struct {
	RegistryID string `json:"registryId"`
	PolicyText string `json:"policyText"`
}

// DescribeRegistryResponse is the response for DescribeRegistry.
type DescribeRegistryResponse struct {
	RegistryID               string                   `json:"registryId"`
	ReplicationConfiguration ReplicationConfiguration `json:"replicationConfiguration"`
}

// ReplicationConfiguration is the replication of a registry. kumo replicates
// nothing, so it has no rules.
type ReplicationConfiguration struct {
	Rules []struct{} `json:"rules"`
}

// LifecyclePreview is the outcome of a lifecycle policy preview.
type LifecyclePreview struct {
	PolicyText string
	// Images are those that a rule acts on, newest first.
	Images []PreviewedImage
}

// PreviewedImage is an image that a rule of a previewed policy acts on, as it
// was when the preview started.
type PreviewedImage struct {
	Image        *Image
	RulePriority int
	Action       LifecyclePolicyRuleAction
}

// LifecyclePolicyRuleAction is what a rule does with an image.
type LifecyclePolicyRuleAction struct {
	Type               string `json:"type"`
	TargetStorageClass string `json:"targetStorageClass,omitempty"`
}

// StartLifecyclePolicyPreviewRequest is the request for
// StartLifecyclePolicyPreview.
type StartLifecyclePolicyPreviewRequest struct {
	RegistryID          string `json:"registryId,omitempty"`
	RepositoryName      string `json:"repositoryName"`
	LifecyclePolicyText string `json:"lifecyclePolicyText,omitempty"`
}

// StartLifecyclePolicyPreviewResponse is the response for
// StartLifecyclePolicyPreview.
type StartLifecyclePolicyPreviewResponse struct {
	RegistryID          string `json:"registryId"`
	RepositoryName      string `json:"repositoryName"`
	LifecyclePolicyText string `json:"lifecyclePolicyText"`
	Status              string `json:"status"`
}

// GetLifecyclePolicyPreviewRequest is the request for
// GetLifecyclePolicyPreview.
type GetLifecyclePolicyPreviewRequest struct {
	RegistryID     string                        `json:"registryId,omitempty"`
	RepositoryName string                        `json:"repositoryName"`
	ImageIDs       []ImageIdentifier             `json:"imageIds,omitempty"`
	Filter         *LifecyclePolicyPreviewFilter `json:"filter,omitempty"`
	NextToken      string                        `json:"nextToken,omitempty"`
	MaxResults     *int32                        `json:"maxResults,omitempty"`
}

// LifecyclePolicyPreviewFilter is the filter for GetLifecyclePolicyPreview.
type LifecyclePolicyPreviewFilter struct {
	TagStatus string `json:"tagStatus,omitempty"`
}

// GetLifecyclePolicyPreviewResponse is the response for
// GetLifecyclePolicyPreview.
type GetLifecyclePolicyPreviewResponse struct {
	RegistryID          string                         `json:"registryId"`
	RepositoryName      string                         `json:"repositoryName"`
	LifecyclePolicyText string                         `json:"lifecyclePolicyText"`
	Status              string                         `json:"status"`
	PreviewResults      []LifecyclePolicyPreviewResult `json:"previewResults"`
	Summary             LifecyclePolicyPreviewSummary  `json:"summary"`
	NextToken           string                         `json:"nextToken,omitempty"`
}

// LifecyclePolicyPreviewResult is an image of a preview.
type LifecyclePolicyPreviewResult struct {
	Action              LifecyclePolicyRuleAction `json:"action"`
	AppliedRulePriority int                       `json:"appliedRulePriority"`
	ImageDigest         string                    `json:"imageDigest"`
	ImagePushedAt       float64                   `json:"imagePushedAt"`
	ImageTags           []string                  `json:"imageTags,omitempty"`
	StorageClass        string                    `json:"storageClass"`
}

// LifecyclePolicyPreviewSummary counts the images of a preview.
type LifecyclePolicyPreviewSummary struct {
	ExpiringImageTotalCount       int                            `json:"expiringImageTotalCount"`
	TransitioningImageTotalCounts []TransitioningImageTotalCount `json:"transitioningImageTotalCounts,omitempty"`
}

// TransitioningImageTotalCount counts the images of a preview that move to a
// storage class.
type TransitioningImageTotalCount struct {
	ImageTotalCount    int    `json:"imageTotalCount"`
	TargetStorageClass string `json:"targetStorageClass"`
}

// ServiceError represents a service-level error.
type ServiceError = service.CodedError
