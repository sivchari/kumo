package ram

// Tag is a key and value attached to a resource share.
type Tag struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

// TagFilter selects resource shares that have the tag key with one of the
// values, or with any value when there are none.
type TagFilter struct {
	TagKey    string   `json:"tagKey"`
	TagValues []string `json:"tagValues,omitempty"`
}

// ResourceShareConfiguration is the optional behavior of a resource share.
type ResourceShareConfiguration struct {
	RetainSharingOnAccountLeaveOrganization *bool `json:"retainSharingOnAccountLeaveOrganization,omitempty"`
}

// ResourceShare describes a resource share.
type ResourceShare struct {
	AllowExternalPrincipals    bool                        `json:"allowExternalPrincipals"`
	CreationTime               float64                     `json:"creationTime"`
	FeatureSet                 string                      `json:"featureSet"`
	LastUpdatedTime            float64                     `json:"lastUpdatedTime"`
	Name                       string                      `json:"name"`
	OwningAccountID            string                      `json:"owningAccountId"`
	ResourceShareARN           string                      `json:"resourceShareArn"`
	ResourceShareConfiguration *ResourceShareConfiguration `json:"resourceShareConfiguration,omitempty"`
	Status                     string                      `json:"status"`
	Tags                       []Tag                       `json:"tags,omitempty"`
}

// ResourceShareAssociation describes a principal, resource or source of a
// resource share.
type ResourceShareAssociation struct {
	AssociatedEntity  string  `json:"associatedEntity"`
	AssociationType   string  `json:"associationType"`
	CreationTime      float64 `json:"creationTime"`
	External          bool    `json:"external"`
	LastUpdatedTime   float64 `json:"lastUpdatedTime"`
	ResourceShareARN  string  `json:"resourceShareArn"`
	ResourceShareName string  `json:"resourceShareName"`
	Status            string  `json:"status"`
}

// Resource describes a resource shared through a resource share.
type Resource struct {
	ARN                 string  `json:"arn"`
	CreationTime        float64 `json:"creationTime"`
	LastUpdatedTime     float64 `json:"lastUpdatedTime"`
	ResourceRegionScope string  `json:"resourceRegionScope"`
	ResourceShareARN    string  `json:"resourceShareArn"`
	Status              string  `json:"status"`
	Type                string  `json:"type"`
}

// Principal describes a principal of a resource share.
type Principal struct {
	CreationTime     float64 `json:"creationTime"`
	External         bool    `json:"external"`
	ID               string  `json:"id"`
	LastUpdatedTime  float64 `json:"lastUpdatedTime"`
	ResourceShareARN string  `json:"resourceShareArn"`
}

// PermissionSummary describes a managed permission. GetPermission adds the
// policy document in Permission.
type PermissionSummary struct {
	ARN                   string  `json:"arn"`
	CreationTime          float64 `json:"creationTime,omitempty"`
	DefaultVersion        bool    `json:"defaultVersion"`
	FeatureSet            string  `json:"featureSet"`
	IsResourceTypeDefault bool    `json:"isResourceTypeDefault"`
	LastUpdatedTime       float64 `json:"lastUpdatedTime,omitempty"`
	Name                  string  `json:"name"`
	Permission            string  `json:"permission,omitempty"`
	PermissionType        string  `json:"permissionType"`
	ResourceType          string  `json:"resourceType"`
	Status                string  `json:"status"`
	Version               string  `json:"version"`
}

// CreateResourceShareRequest is the input of CreateResourceShare.
type CreateResourceShareRequest struct {
	AllowExternalPrincipals    *bool                       `json:"allowExternalPrincipals,omitempty"`
	ClientToken                string                      `json:"clientToken,omitempty"`
	Name                       string                      `json:"name"`
	PermissionARNs             []string                    `json:"permissionArns,omitempty"`
	Principals                 []string                    `json:"principals,omitempty"`
	ResourceARNs               []string                    `json:"resourceArns,omitempty"`
	ResourceShareConfiguration *ResourceShareConfiguration `json:"resourceShareConfiguration,omitempty"`
	Sources                    []string                    `json:"sources,omitempty"`
	Tags                       []Tag                       `json:"tags,omitempty"`
}

// ResourceShareResponse is the output of CreateResourceShare and
// UpdateResourceShare.
type ResourceShareResponse struct {
	ClientToken   string        `json:"clientToken"`
	ResourceShare ResourceShare `json:"resourceShare"`
}

// GetResourceSharesRequest is the input of GetResourceShares.
type GetResourceSharesRequest struct {
	MaxResults          *int        `json:"maxResults,omitempty"`
	Name                string      `json:"name,omitempty"`
	NextToken           string      `json:"nextToken,omitempty"`
	PermissionARN       string      `json:"permissionArn,omitempty"`
	PermissionVersion   *int        `json:"permissionVersion,omitempty"`
	ResourceOwner       string      `json:"resourceOwner"`
	ResourceShareARNs   []string    `json:"resourceShareArns,omitempty"`
	ResourceShareStatus string      `json:"resourceShareStatus,omitempty"`
	TagFilters          []TagFilter `json:"tagFilters,omitempty"`
}

// GetResourceSharesResponse is the output of GetResourceShares.
type GetResourceSharesResponse struct {
	NextToken      string          `json:"nextToken,omitempty"`
	ResourceShares []ResourceShare `json:"resourceShares"`
}

// UpdateResourceShareRequest is the input of UpdateResourceShare.
type UpdateResourceShareRequest struct {
	AllowExternalPrincipals *bool  `json:"allowExternalPrincipals,omitempty"`
	ClientToken             string `json:"clientToken,omitempty"`
	Name                    string `json:"name,omitempty"`
	ResourceShareARN        string `json:"resourceShareArn"`
}

// DeleteResourceShareRequest is the input of DeleteResourceShare, taken from
// the query string.
type DeleteResourceShareRequest struct {
	ClientToken      string `json:"clientToken,omitempty"`
	ResourceShareARN string `json:"resourceShareArn"`
}

// ReturnValueResponse is the output of the operations that only report success.
type ReturnValueResponse struct {
	ClientToken string `json:"clientToken"`
	ReturnValue bool   `json:"returnValue"`
}

// AssociationRequest is the input of AssociateResourceShare and
// DisassociateResourceShare.
type AssociationRequest struct {
	ClientToken      string   `json:"clientToken,omitempty"`
	Principals       []string `json:"principals,omitempty"`
	ResourceARNs     []string `json:"resourceArns,omitempty"`
	ResourceShareARN string   `json:"resourceShareArn"`
	Sources          []string `json:"sources,omitempty"`
}

// AssociationResponse is the output of AssociateResourceShare and
// DisassociateResourceShare.
type AssociationResponse struct {
	ClientToken               string                     `json:"clientToken"`
	ResourceShareAssociations []ResourceShareAssociation `json:"resourceShareAssociations"`
}

// GetResourceShareAssociationsRequest is the input of
// GetResourceShareAssociations.
type GetResourceShareAssociationsRequest struct {
	AssociationStatus string   `json:"associationStatus,omitempty"`
	AssociationType   string   `json:"associationType"`
	MaxResults        *int     `json:"maxResults,omitempty"`
	NextToken         string   `json:"nextToken,omitempty"`
	Principal         string   `json:"principal,omitempty"`
	ResourceARN       string   `json:"resourceArn,omitempty"`
	ResourceShareARNs []string `json:"resourceShareArns,omitempty"`
}

// GetResourceShareAssociationsResponse is the output of
// GetResourceShareAssociations.
type GetResourceShareAssociationsResponse struct {
	NextToken                 string                     `json:"nextToken,omitempty"`
	ResourceShareAssociations []ResourceShareAssociation `json:"resourceShareAssociations"`
}

// ListResourcesRequest is the input of ListResources.
type ListResourcesRequest struct {
	MaxResults          *int     `json:"maxResults,omitempty"`
	NextToken           string   `json:"nextToken,omitempty"`
	Principal           string   `json:"principal,omitempty"`
	ResourceARNs        []string `json:"resourceArns,omitempty"`
	ResourceOwner       string   `json:"resourceOwner"`
	ResourceRegionScope string   `json:"resourceRegionScope,omitempty"`
	ResourceShareARNs   []string `json:"resourceShareArns,omitempty"`
	ResourceType        string   `json:"resourceType,omitempty"`
}

// ListResourcesResponse is the output of ListResources.
type ListResourcesResponse struct {
	NextToken string     `json:"nextToken,omitempty"`
	Resources []Resource `json:"resources"`
}

// ListPrincipalsRequest is the input of ListPrincipals.
type ListPrincipalsRequest struct {
	MaxResults        *int     `json:"maxResults,omitempty"`
	NextToken         string   `json:"nextToken,omitempty"`
	Principals        []string `json:"principals,omitempty"`
	ResourceARN       string   `json:"resourceArn,omitempty"`
	ResourceOwner     string   `json:"resourceOwner"`
	ResourceShareARNs []string `json:"resourceShareArns,omitempty"`
	ResourceType      string   `json:"resourceType,omitempty"`
}

// ListPrincipalsResponse is the output of ListPrincipals.
type ListPrincipalsResponse struct {
	NextToken  string      `json:"nextToken,omitempty"`
	Principals []Principal `json:"principals"`
}

// TagResourceRequest is the input of TagResource.
type TagResourceRequest struct {
	ResourceARN      string `json:"resourceArn,omitempty"`
	ResourceShareARN string `json:"resourceShareArn,omitempty"`
	Tags             []Tag  `json:"tags"`
}

// UntagResourceRequest is the input of UntagResource.
type UntagResourceRequest struct {
	ResourceARN      string   `json:"resourceArn,omitempty"`
	ResourceShareARN string   `json:"resourceShareArn,omitempty"`
	TagKeys          []string `json:"tagKeys"`
}

// ListPermissionsRequest is the input of ListPermissions.
type ListPermissionsRequest struct {
	MaxResults     *int   `json:"maxResults,omitempty"`
	NextToken      string `json:"nextToken,omitempty"`
	PermissionType string `json:"permissionType,omitempty"`
	ResourceType   string `json:"resourceType,omitempty"`
}

// ListPermissionsResponse is the output of ListPermissions and
// ListResourceSharePermissions.
type ListPermissionsResponse struct {
	NextToken   string              `json:"nextToken,omitempty"`
	Permissions []PermissionSummary `json:"permissions"`
}

// GetPermissionRequest is the input of GetPermission.
type GetPermissionRequest struct {
	PermissionARN     string `json:"permissionArn"`
	PermissionVersion *int   `json:"permissionVersion,omitempty"`
}

// GetPermissionResponse is the output of GetPermission.
type GetPermissionResponse struct {
	Permission PermissionSummary `json:"permission"`
}

// SharePermissionRequest is the input of AssociateResourceSharePermission and
// DisassociateResourceSharePermission; only the former reads Replace and
// PermissionVersion.
type SharePermissionRequest struct {
	ClientToken       string `json:"clientToken,omitempty"`
	PermissionARN     string `json:"permissionArn"`
	PermissionVersion *int   `json:"permissionVersion,omitempty"`
	Replace           bool   `json:"replace,omitempty"`
	ResourceShareARN  string `json:"resourceShareArn"`
}

// ListResourceSharePermissionsRequest is the input of
// ListResourceSharePermissions.
type ListResourceSharePermissionsRequest struct {
	MaxResults       *int   `json:"maxResults,omitempty"`
	NextToken        string `json:"nextToken,omitempty"`
	ResourceShareARN string `json:"resourceShareArn"`
}
