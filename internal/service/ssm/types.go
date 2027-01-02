// Package ssm provides SSM Parameter Store service emulation for kumo.
package ssm

import (
	"time"
)

// Parameter types.
const (
	ParameterTypeString       = "String"
	ParameterTypeStringList   = "StringList"
	ParameterTypeSecureString = "SecureString"
)

// Parameter tiers.
const (
	ParameterTierStandard        = "Standard"
	ParameterTierAdvanced        = "Advanced"
	ParameterTierIntelligentTier = "Intelligent-Tiering"
)

// Parameter represents an SSM parameter.
type Parameter struct {
	Name             string
	Type             string
	Value            string
	Version          int64
	LastModifiedDate time.Time
	ARN              string
	DataType         string
	Tier             string
	Description      string
	// KeyID is the KMS key the caller named for a SecureString.
	KeyID string
	// Labels are the labels attached to this version.
	Labels []string
	// Selector is set on a version read through a reference that selects it. It
	// is not stored.
	Selector string `json:"-"`
}

// ParameterMetadata represents parameter metadata for DescribeParameters.
type ParameterMetadata struct {
	Name             string  `json:"Name"`
	Type             string  `json:"Type"`
	KeyID            string  `json:"KeyId,omitempty"`
	Description      string  `json:"Description,omitempty"`
	Version          int64   `json:"Version"`
	LastModifiedDate float64 `json:"LastModifiedDate"`
	Tier             string  `json:"Tier,omitempty"`
	DataType         string  `json:"DataType,omitempty"`
	ARN              string  `json:"ARN,omitempty"`
}

// PutParameterRequest is the request for PutParameter.
type PutParameterRequest struct {
	Name  string `json:"Name"`
	Value string `json:"Value"`
	Type  string `json:"Type,omitempty"`
	// Description is nil where the request leaves it out, which keeps the one
	// of the version it overwrites; an empty one clears it.
	Description *string `json:"Description,omitempty"`
	KeyID       string  `json:"KeyId,omitempty"`
	Overwrite   bool    `json:"Overwrite,omitempty"`
	Tier        string  `json:"Tier,omitempty"`
	DataType    string  `json:"DataType,omitempty"`
	// Tags apply to a new parameter only; AddTagsToResource tags an existing one.
	Tags []Tag `json:"Tags,omitempty"`
}

// PutParameterResponse is the response for PutParameter.
type PutParameterResponse struct {
	Version int64  `json:"Version"`
	Tier    string `json:"Tier,omitempty"`
}

// GetParameterRequest is the request for GetParameter.
type GetParameterRequest struct {
	Name           string `json:"Name"`
	WithDecryption bool   `json:"WithDecryption,omitempty"`
}

// GetParameterResponse is the response for GetParameter.
type GetParameterResponse struct {
	Parameter *ParameterValue `json:"Parameter"`
}

// ParameterValue represents a parameter value in responses.
type ParameterValue struct {
	Name             string  `json:"Name"`
	Type             string  `json:"Type"`
	Value            string  `json:"Value"`
	Version          int64   `json:"Version"`
	LastModifiedDate float64 `json:"LastModifiedDate"`
	ARN              string  `json:"ARN"`
	DataType         string  `json:"DataType,omitempty"`
	Selector         string  `json:"Selector,omitempty"`
}

// GetParameterHistoryRequest is the request for GetParameterHistory.
type GetParameterHistoryRequest struct {
	Name           string `json:"Name"`
	WithDecryption bool   `json:"WithDecryption,omitempty"`
	MaxResults     *int   `json:"MaxResults,omitempty"`
	NextToken      string `json:"NextToken,omitempty"`
}

// ParameterHistory is a version of a parameter in its history.
type ParameterHistory struct {
	Name             string   `json:"Name"`
	Type             string   `json:"Type"`
	KeyID            string   `json:"KeyId,omitempty"`
	Description      string   `json:"Description,omitempty"`
	Value            string   `json:"Value"`
	Version          int64    `json:"Version"`
	LastModifiedDate float64  `json:"LastModifiedDate"`
	Labels           []string `json:"Labels,omitempty"`
	Tier             string   `json:"Tier,omitempty"`
	DataType         string   `json:"DataType,omitempty"`
}

// GetParameterHistoryResponse is the response for GetParameterHistory.
type GetParameterHistoryResponse struct {
	Parameters []*ParameterHistory `json:"Parameters"`
	NextToken  string              `json:"NextToken,omitempty"`
}

// LabelParameterVersionRequest is the request for LabelParameterVersion.
type LabelParameterVersionRequest struct {
	Name             string   `json:"Name"`
	ParameterVersion *int64   `json:"ParameterVersion,omitempty"`
	Labels           []string `json:"Labels"`
}

// LabelParameterVersionResponse is the response for LabelParameterVersion.
type LabelParameterVersionResponse struct {
	InvalidLabels    []string `json:"InvalidLabels"`
	ParameterVersion int64    `json:"ParameterVersion"`
}

// UnlabelParameterVersionRequest is the request for UnlabelParameterVersion.
type UnlabelParameterVersionRequest struct {
	Name             string   `json:"Name"`
	ParameterVersion *int64   `json:"ParameterVersion"`
	Labels           []string `json:"Labels"`
}

// UnlabelParameterVersionResponse is the response for UnlabelParameterVersion.
type UnlabelParameterVersionResponse struct {
	RemovedLabels []string `json:"RemovedLabels"`
	InvalidLabels []string `json:"InvalidLabels"`
}

// GetParametersRequest is the request for GetParameters.
type GetParametersRequest struct {
	Names          []string `json:"Names"`
	WithDecryption bool     `json:"WithDecryption,omitempty"`
}

// GetParametersResponse is the response for GetParameters.
type GetParametersResponse struct {
	Parameters        []*ParameterValue `json:"Parameters"`
	InvalidParameters []string          `json:"InvalidParameters,omitempty"`
}

// GetParametersByPathRequest is the request for GetParametersByPath.
type GetParametersByPathRequest struct {
	Path             string            `json:"Path"`
	Recursive        bool              `json:"Recursive,omitempty"`
	WithDecryption   bool              `json:"WithDecryption,omitempty"`
	ParameterFilters []ParameterFilter `json:"ParameterFilters,omitempty"`
	MaxResults       *int              `json:"MaxResults,omitempty"`
	NextToken        string            `json:"NextToken,omitempty"`
}

// GetParametersByPathResponse is the response for GetParametersByPath.
type GetParametersByPathResponse struct {
	Parameters []*ParameterValue `json:"Parameters"`
	NextToken  string            `json:"NextToken,omitempty"`
}

// DeleteParameterRequest is the request for DeleteParameter.
type DeleteParameterRequest struct {
	Name string `json:"Name"`
}

// DeleteParametersRequest is the request for DeleteParameters.
type DeleteParametersRequest struct {
	Names []string `json:"Names"`
}

// DeleteParametersResponse is the response for DeleteParameters.
type DeleteParametersResponse struct {
	DeletedParameters []string `json:"DeletedParameters,omitempty"`
	InvalidParameters []string `json:"InvalidParameters,omitempty"`
}

// ParameterFilter is a filter for DescribeParameters and GetParametersByPath.
type ParameterFilter struct {
	Key    string   `json:"Key"`
	Values []string `json:"Values,omitempty"`
	Option string   `json:"Option,omitempty"`
}

// ParametersFilter is a filter of the older Filters member of
// DescribeParameters.
type ParametersFilter struct {
	Key    string   `json:"Key"`
	Values []string `json:"Values"`
}

// DescribeParametersRequest is the request for DescribeParameters.
type DescribeParametersRequest struct {
	Filters          []ParametersFilter `json:"Filters,omitempty"`
	ParameterFilters []ParameterFilter  `json:"ParameterFilters,omitempty"`
	MaxResults       *int               `json:"MaxResults,omitempty"`
	NextToken        string             `json:"NextToken,omitempty"`
}

// DescribeParametersResponse is the response for DescribeParameters.
type DescribeParametersResponse struct {
	Parameters []*ParameterMetadata `json:"Parameters"`
	NextToken  string               `json:"NextToken,omitempty"`
}

// ParameterError represents an SSM error.
type ParameterError struct {
	Type    string `json:"__type"`
	Message string `json:"message"`
}

// Error implements the error interface.
func (e *ParameterError) Error() string {
	return e.Message
}

// Error codes for SSM.
const (
	ErrParameterNotFound      = "ParameterNotFound"
	ErrParameterAlreadyExists = "ParameterAlreadyExists"
	ErrInvalidParameterValue  = "ValidationException"
	ErrServiceException       = "InternalServerError"
	ErrInvalidNextToken       = "InvalidNextToken"
	ErrInvalidFilterKey       = "InvalidFilterKey"
	ErrInvalidFilterOption    = "InvalidFilterOption"
	ErrInvalidFilterValue     = "InvalidFilterValue"
	ErrHierarchyLevelLimit    = "HierarchyLevelLimitExceededException"
	ErrAccessDenied           = "AccessDeniedException"

	ErrParameterVersionNotFound = "ParameterVersionNotFound"
	ErrParameterLabelLimit      = "ParameterVersionLabelLimitExceeded"
	ErrParameterVersionLimit    = "ParameterMaxVersionLimitExceeded"
	ErrInvalidResourceType      = "InvalidResourceType"
	ErrInvalidResourceID        = "InvalidResourceId"
)

// Tag represents an SSM resource tag.
type Tag struct {
	Key   string `json:"Key"`
	Value string `json:"Value"`
}

// ListTagsForResourceRequest is the request for ListTagsForResource.
type ListTagsForResourceRequest struct {
	ResourceType string `json:"ResourceType"`
	ResourceID   string `json:"ResourceId"`
}

// ListTagsForResourceResponse is the response for ListTagsForResource.
type ListTagsForResourceResponse struct {
	TagList []Tag `json:"TagList"`
}

// AddTagsToResourceRequest is the request for AddTagsToResource.
type AddTagsToResourceRequest struct {
	ResourceType string `json:"ResourceType"`
	ResourceID   string `json:"ResourceId"`
	Tags         []Tag  `json:"Tags"`
}

// RemoveTagsFromResourceRequest is the request for RemoveTagsFromResource.
type RemoveTagsFromResourceRequest struct {
	ResourceType string   `json:"ResourceType"`
	ResourceID   string   `json:"ResourceId"`
	TagKeys      []string `json:"TagKeys"`
}
