package iam

import (
	"encoding/xml"
	"time"
)

// User represents an IAM user.
type User struct {
	UserName         string           `xml:"UserName"`
	UserID           string           `xml:"UserId"`
	Arn              string           `xml:"Arn"`
	Path             string           `xml:"Path"`
	CreateDate       time.Time        `xml:"CreateDate"`
	PasswordLastUsed *time.Time       `xml:"PasswordLastUsed,omitempty"`
	Tags             []Tag            `xml:"Tags>member,omitempty"`
	AttachedPolicies []AttachedPolicy `xml:"-"`
	// InlinePolicies maps a policy name to its plain JSON document.
	InlinePolicies map[string]string `xml:"-"`
	// LoginProfile is the console password of the user, nil when it has none.
	// The password itself is never stored.
	LoginProfile *LoginProfile `xml:"-"`
}

// LoginProfile is the console sign-in configuration of a user.
type LoginProfile struct {
	UserName                 string    `xml:"UserName"`
	CreateDate               time.Time `xml:"CreateDate"`
	PasswordResetRequired    bool      `xml:"PasswordResetRequired"`
	MaxSigninSessionDuration *int      `xml:"MaxSigninSessionDuration,omitempty"`
}

// LoginProfileUpdate holds the members an UpdateLoginProfile call changes; nil
// members and a false ResetMaxSigninSessionDuration leave the profile as it is.
type LoginProfileUpdate struct {
	PasswordResetRequired         *bool
	MaxSigninSessionDuration      *int
	ResetMaxSigninSessionDuration bool
}

// UserPolicy is an inline policy embedded in a user.
type UserPolicy struct {
	UserName       string
	PolicyName     string
	PolicyDocument string
}

// AccessKeyLastUsed reports when and where an access key was last used.
// Kumo does not track key usage, so it always carries the "N/A" values IAM
// reports for a key that has never been used.
type AccessKeyLastUsed struct {
	LastUsedDate *time.Time `xml:"LastUsedDate,omitempty"`
	ServiceName  string     `xml:"ServiceName"`
	Region       string     `xml:"Region"`
}

// Role represents an IAM role.
type Role struct {
	RoleName                 string            `xml:"RoleName"`
	RoleID                   string            `xml:"RoleId"`
	Arn                      string            `xml:"Arn"`
	Path                     string            `xml:"Path"`
	CreateDate               time.Time         `xml:"CreateDate"`
	AssumeRolePolicyDocument string            `xml:"AssumeRolePolicyDocument"`
	Description              string            `xml:"Description,omitempty"`
	MaxSessionDuration       int               `xml:"MaxSessionDuration,omitempty"`
	Tags                     []Tag             `xml:"Tags>member,omitempty"`
	AttachedPolicies         []AttachedPolicy  `xml:"-"`
	InlinePolicies           map[string]string `xml:"-"`
}

// OIDCProvider represents an IAM OpenID Connect provider.
type OIDCProvider struct {
	Arn            string    `xml:"Arn"`
	URL            string    `xml:"Url"`
	ClientIDList   []string  `xml:"ClientIDList>member,omitempty"`
	ThumbprintList []string  `xml:"ThumbprintList>member,omitempty"`
	CreateDate     time.Time `xml:"CreateDate"`
}

// InstanceProfile represents an IAM instance profile.
type InstanceProfile struct {
	InstanceProfileName string    `xml:"InstanceProfileName"`
	InstanceProfileID   string    `xml:"InstanceProfileId"`
	Arn                 string    `xml:"Arn"`
	Path                string    `xml:"Path"`
	CreateDate          time.Time `xml:"CreateDate"`
	Roles               []Role    `xml:"Roles>member,omitempty"`
	Tags                []Tag     `xml:"Tags>member,omitempty"`
}

// CreateInstanceProfileResponse is the response for CreateInstanceProfile.
type CreateInstanceProfileResponse struct {
	CreateInstanceProfileResult CreateInstanceProfileResult `xml:"CreateInstanceProfileResult"`
	ResponseMetadata            ResponseMetadata            `xml:"ResponseMetadata"`
}

// CreateInstanceProfileResult contains the new InstanceProfile.
type CreateInstanceProfileResult struct {
	InstanceProfile InstanceProfile `xml:"InstanceProfile"`
}

// GetInstanceProfileResponse is the response for GetInstanceProfile.
type GetInstanceProfileResponse struct {
	GetInstanceProfileResult GetInstanceProfileResult `xml:"GetInstanceProfileResult"`
	ResponseMetadata         ResponseMetadata         `xml:"ResponseMetadata"`
}

// GetInstanceProfileResult contains the looked-up InstanceProfile.
type GetInstanceProfileResult struct {
	InstanceProfile InstanceProfile `xml:"InstanceProfile"`
}

// DeleteInstanceProfileResponse is the response for DeleteInstanceProfile.
type DeleteInstanceProfileResponse struct {
	ResponseMetadata ResponseMetadata `xml:"ResponseMetadata"`
}

// ListInstanceProfilesResponse is the response for ListInstanceProfiles.
type ListInstanceProfilesResponse struct {
	ListInstanceProfilesResult ListInstanceProfilesResult `xml:"ListInstanceProfilesResult"`
	ResponseMetadata           ResponseMetadata           `xml:"ResponseMetadata"`
}

// ListInstanceProfilesResult contains the list of InstanceProfiles.
type ListInstanceProfilesResult struct {
	InstanceProfiles []InstanceProfile `xml:"InstanceProfiles>member"`
	IsTruncated      bool              `xml:"IsTruncated"`
	Marker           string            `xml:"Marker,omitempty"`
}

// ListInstanceProfilesForRoleResultV2 is the real response for
// ListInstanceProfilesForRole replacing the empty stub.
type ListInstanceProfilesForRoleResultV2 struct {
	InstanceProfiles []InstanceProfile `xml:"InstanceProfiles>member"`
	IsTruncated      bool              `xml:"IsTruncated"`
	Marker           string            `xml:"Marker,omitempty"`
}

// ListInstanceProfilesForRoleResponseV2 wraps the real response.
type ListInstanceProfilesForRoleResponseV2 struct {
	ListInstanceProfilesForRoleResult ListInstanceProfilesForRoleResultV2 `xml:"ListInstanceProfilesForRoleResult"`
	ResponseMetadata                  ResponseMetadata                    `xml:"ResponseMetadata"`
}

// AddRoleToInstanceProfileResponse is the response for AddRoleToInstanceProfile.
type AddRoleToInstanceProfileResponse struct {
	ResponseMetadata ResponseMetadata `xml:"ResponseMetadata"`
}

// RemoveRoleFromInstanceProfileResponse is the response for
// RemoveRoleFromInstanceProfile.
type RemoveRoleFromInstanceProfileResponse struct {
	ResponseMetadata ResponseMetadata `xml:"ResponseMetadata"`
}

// Policy represents an IAM policy.
type Policy struct {
	PolicyName       string    `xml:"PolicyName"`
	PolicyID         string    `xml:"PolicyId"`
	Arn              string    `xml:"Arn"`
	Path             string    `xml:"Path"`
	DefaultVersionID string    `xml:"DefaultVersionId"`
	AttachmentCount  int       `xml:"AttachmentCount"`
	IsAttachable     bool      `xml:"IsAttachable"`
	CreateDate       time.Time `xml:"CreateDate"`
	UpdateDate       time.Time `xml:"UpdateDate"`
	Description      string    `xml:"Description,omitempty"`
	Tags             []Tag     `xml:"Tags>member,omitempty"`

	// Versions holds every stored version, oldest first. The version named by
	// DefaultVersionID is the operative one; no stored version carries its own
	// default flag, so the two cannot disagree.
	Versions []PolicyVersion `xml:"-"`
	// LastVersion is the number of the newest version ever issued. It only grows,
	// so a version ID is never reused after its version is deleted.
	LastVersion int `xml:"-"`
	// PolicyDocument receives the single document that snapshots written before
	// policies had versions persisted, and is folded into Versions on load.
	PolicyDocument string `xml:"-"`
}

// PolicyVersion represents one version of a managed policy.
//
// Document holds the plain JSON text; handlers URL-encode it when reporting.
// IsDefaultVersion is only meaningful on values returned by storage, where it
// is derived from the owning policy's DefaultVersionID.
type PolicyVersion struct {
	Document         string    `xml:"Document,omitempty"`
	VersionID        string    `xml:"VersionId"`
	IsDefaultVersion bool      `xml:"IsDefaultVersion"`
	CreateDate       time.Time `xml:"CreateDate"`
}

// Group represents an IAM group. Members, AttachedPolicies and InlinePolicies
// are stored with the group and never appear in the Group XML element.
type Group struct {
	Path             string            `xml:"Path"`
	GroupName        string            `xml:"GroupName"`
	GroupID          string            `xml:"GroupId"`
	Arn              string            `xml:"Arn"`
	CreateDate       time.Time         `xml:"CreateDate"`
	Members          []string          `xml:"-"`
	AttachedPolicies []AttachedPolicy  `xml:"-"`
	InlinePolicies   map[string]string `xml:"-"`
}

// GroupPolicy is an inline policy embedded in a group.
type GroupPolicy struct {
	GroupName      string
	PolicyName     string
	PolicyDocument string
}

// GroupMembership is a group with one page of its member users.
type GroupMembership struct {
	Group Group
	Users []User
	PageInfo
}

// PageRequest carries the Marker and MaxItems inputs of a paginated call.
// A zero MaxItems selects the IAM default of 100.
type PageRequest struct {
	Marker   string
	MaxItems int
}

// PageInfo reports whether a page was cut short and where the next one starts.
type PageInfo struct {
	IsTruncated bool
	Marker      string
}

// Members wraps a list in the <member> elements IAM uses for every list
// shape. Unlike a "Name>member" tag it keeps the container element when the
// list is empty, which is what IAM returns for a required list.
type Members[T any] struct {
	Items []T `xml:"member"`
}

// AttachedPolicy represents a policy attached to a user or role.
type AttachedPolicy struct {
	PolicyName string `xml:"PolicyName"`
	PolicyArn  string `xml:"PolicyArn"`
}

// AccessKey represents an IAM access key.
type AccessKey struct {
	AccessKeyID     string    `xml:"AccessKeyId"`
	SecretAccessKey string    `xml:"SecretAccessKey,omitempty"`
	Status          string    `xml:"Status"`
	UserName        string    `xml:"UserName"`
	CreateDate      time.Time `xml:"CreateDate"`
}

// AccessKeyMetadata represents metadata for an access key (without secret).
type AccessKeyMetadata struct {
	AccessKeyID string    `xml:"AccessKeyId"`
	Status      string    `xml:"Status"`
	UserName    string    `xml:"UserName"`
	CreateDate  time.Time `xml:"CreateDate"`
}

// Tag represents a tag.
type Tag struct {
	Key   string `xml:"Key"`
	Value string `xml:"Value"`
}

// Request types.

// CreateUserRequest represents a CreateUser request.
type CreateUserRequest struct {
	UserName string `xml:"UserName"`
	Path     string `xml:"Path"`
	Tags     []Tag  `xml:"Tags>member"`
}

// DeleteUserRequest represents a DeleteUser request.
type DeleteUserRequest struct {
	UserName string `xml:"UserName"`
}

// GetUserRequest represents a GetUser request.
type GetUserRequest struct {
	UserName string `xml:"UserName"`
}

// ListUsersRequest represents a ListUsers request.
type ListUsersRequest struct {
	PathPrefix string `xml:"PathPrefix"`
	Marker     string `xml:"Marker"`
	MaxItems   int    `xml:"MaxItems"`
}

// CreateRoleRequest represents a CreateRole request.
type CreateRoleRequest struct {
	RoleName                 string `xml:"RoleName"`
	AssumeRolePolicyDocument string `xml:"AssumeRolePolicyDocument"`
	Path                     string `xml:"Path"`
	Description              string `xml:"Description"`
	MaxSessionDuration       int    `xml:"MaxSessionDuration"`
	Tags                     []Tag  `xml:"Tags>member"`
}

// DeleteRoleRequest represents a DeleteRole request.
type DeleteRoleRequest struct {
	RoleName string `xml:"RoleName"`
}

// GetRoleRequest represents a GetRole request.
type GetRoleRequest struct {
	RoleName string `xml:"RoleName"`
}

// ListRolesRequest represents a ListRoles request.
type ListRolesRequest struct {
	PathPrefix string `xml:"PathPrefix"`
	Marker     string `xml:"Marker"`
	MaxItems   int    `xml:"MaxItems"`
}

// CreatePolicyRequest represents a CreatePolicy request.
type CreatePolicyRequest struct {
	PolicyName     string `xml:"PolicyName"`
	PolicyDocument string `xml:"PolicyDocument"`
	Path           string `xml:"Path"`
	Description    string `xml:"Description"`
	Tags           []Tag  `xml:"Tags>member"`
}

// DeletePolicyRequest represents a DeletePolicy request.
type DeletePolicyRequest struct {
	PolicyArn string `xml:"PolicyArn"`
}

// GetPolicyRequest represents a GetPolicy request.
type GetPolicyRequest struct {
	PolicyArn string `xml:"PolicyArn"`
}

// ListPoliciesRequest represents a ListPolicies request.
type ListPoliciesRequest struct {
	Scope             string `xml:"Scope"`
	OnlyAttached      bool   `xml:"OnlyAttached"`
	PathPrefix        string `xml:"PathPrefix"`
	PolicyUsageFilter string `xml:"PolicyUsageFilter"`
	Marker            string `xml:"Marker"`
	MaxItems          int    `xml:"MaxItems"`
}

// AttachUserPolicyRequest represents an AttachUserPolicy request.
type AttachUserPolicyRequest struct {
	UserName  string `xml:"UserName"`
	PolicyArn string `xml:"PolicyArn"`
}

// DetachUserPolicyRequest represents a DetachUserPolicy request.
type DetachUserPolicyRequest struct {
	UserName  string `xml:"UserName"`
	PolicyArn string `xml:"PolicyArn"`
}

// AttachRolePolicyRequest represents an AttachRolePolicy request.
type AttachRolePolicyRequest struct {
	RoleName  string `xml:"RoleName"`
	PolicyArn string `xml:"PolicyArn"`
}

// DetachRolePolicyRequest represents a DetachRolePolicy request.
type DetachRolePolicyRequest struct {
	RoleName  string `xml:"RoleName"`
	PolicyArn string `xml:"PolicyArn"`
}

// CreateAccessKeyRequest represents a CreateAccessKey request.
type CreateAccessKeyRequest struct {
	UserName string `xml:"UserName"`
}

// DeleteAccessKeyRequest represents a DeleteAccessKey request.
type DeleteAccessKeyRequest struct {
	UserName    string `xml:"UserName"`
	AccessKeyID string `xml:"AccessKeyId"`
}

// ListAccessKeysRequest represents a ListAccessKeys request.
type ListAccessKeysRequest struct {
	UserName string `xml:"UserName"`
	Marker   string `xml:"Marker"`
	MaxItems int    `xml:"MaxItems"`
}

// Response types.

// CreateUserResponse represents a CreateUser response.
type CreateUserResponse struct {
	CreateUserResult CreateUserResult `xml:"CreateUserResult"`
	ResponseMetadata ResponseMetadata `xml:"ResponseMetadata"`
}

// CreateUserResult contains the result of CreateUser.
type CreateUserResult struct {
	User User `xml:"User"`
}

// DeleteUserResponse represents a DeleteUser response.
type DeleteUserResponse struct {
	ResponseMetadata ResponseMetadata `xml:"ResponseMetadata"`
}

// GetUserResponse represents a GetUser response.
type GetUserResponse struct {
	GetUserResult    GetUserResult    `xml:"GetUserResult"`
	ResponseMetadata ResponseMetadata `xml:"ResponseMetadata"`
}

// GetUserResult contains the result of GetUser.
type GetUserResult struct {
	User User `xml:"User"`
}

// ListUsersResponse represents a ListUsers response.
type ListUsersResponse struct {
	ListUsersResult  ListUsersResult  `xml:"ListUsersResult"`
	ResponseMetadata ResponseMetadata `xml:"ResponseMetadata"`
}

// ListUsersResult contains the result of ListUsers.
type ListUsersResult struct {
	Users       []User `xml:"Users>member"`
	IsTruncated bool   `xml:"IsTruncated"`
	Marker      string `xml:"Marker,omitempty"`
}

// CreateRoleResponse represents a CreateRole response.
type CreateRoleResponse struct {
	CreateRoleResult CreateRoleResult `xml:"CreateRoleResult"`
	ResponseMetadata ResponseMetadata `xml:"ResponseMetadata"`
}

// CreateRoleResult contains the result of CreateRole.
type CreateRoleResult struct {
	Role Role `xml:"Role"`
}

// DeleteRoleResponse represents a DeleteRole response.
type DeleteRoleResponse struct {
	ResponseMetadata ResponseMetadata `xml:"ResponseMetadata"`
}

// UpdateRoleResponse represents an UpdateRole response. AWS wraps the
// (empty) result in an UpdateRoleResult element — aws-sdk-go-v2's
// deserializer requires it to be present even though it has no fields.
type UpdateRoleResponse struct {
	XMLName          xml.Name         `xml:"UpdateRoleResponse"`
	UpdateRoleResult struct{}         `xml:"UpdateRoleResult"`
	ResponseMetadata ResponseMetadata `xml:"ResponseMetadata"`
}

// UpdateAssumeRolePolicyResponse mirrors UpdateRoleResponse — empty
// result body, only the request metadata.
type UpdateAssumeRolePolicyResponse struct {
	XMLName          xml.Name         `xml:"UpdateAssumeRolePolicyResponse"`
	ResponseMetadata ResponseMetadata `xml:"ResponseMetadata"`
}

// TagRoleResponse is also empty — only ResponseMetadata.
type TagRoleResponse struct {
	XMLName          xml.Name         `xml:"TagRoleResponse"`
	ResponseMetadata ResponseMetadata `xml:"ResponseMetadata"`
}

// GetRoleResponse represents a GetRole response.
type GetRoleResponse struct {
	GetRoleResult    GetRoleResult    `xml:"GetRoleResult"`
	ResponseMetadata ResponseMetadata `xml:"ResponseMetadata"`
}

// GetRoleResult contains the result of GetRole.
type GetRoleResult struct {
	Role Role `xml:"Role"`
}

// ListRolesResponse represents a ListRoles response.
type ListRolesResponse struct {
	ListRolesResult  ListRolesResult  `xml:"ListRolesResult"`
	ResponseMetadata ResponseMetadata `xml:"ResponseMetadata"`
}

// ListRolesResult contains the result of ListRoles.
type ListRolesResult struct {
	Roles       []Role `xml:"Roles>member"`
	IsTruncated bool   `xml:"IsTruncated"`
	Marker      string `xml:"Marker,omitempty"`
}

// CreatePolicyResponse represents a CreatePolicy response.
type CreatePolicyResponse struct {
	CreatePolicyResult CreatePolicyResult `xml:"CreatePolicyResult"`
	ResponseMetadata   ResponseMetadata   `xml:"ResponseMetadata"`
}

// CreatePolicyResult contains the result of CreatePolicy.
type CreatePolicyResult struct {
	Policy Policy `xml:"Policy"`
}

// DeletePolicyResponse represents a DeletePolicy response.
type DeletePolicyResponse struct {
	ResponseMetadata ResponseMetadata `xml:"ResponseMetadata"`
}

// GetPolicyResponse represents a GetPolicy response.
type GetPolicyResponse struct {
	GetPolicyResult  GetPolicyResult  `xml:"GetPolicyResult"`
	ResponseMetadata ResponseMetadata `xml:"ResponseMetadata"`
}

// GetPolicyResult contains the result of GetPolicy.
type GetPolicyResult struct {
	Policy Policy `xml:"Policy"`
}

// ListPoliciesResponse represents a ListPolicies response.
type ListPoliciesResponse struct {
	ListPoliciesResult ListPoliciesResult `xml:"ListPoliciesResult"`
	ResponseMetadata   ResponseMetadata   `xml:"ResponseMetadata"`
}

// ListPoliciesResult contains the result of ListPolicies.
type ListPoliciesResult struct {
	Policies    []Policy `xml:"Policies>member"`
	IsTruncated bool     `xml:"IsTruncated"`
	Marker      string   `xml:"Marker,omitempty"`
}

// AttachUserPolicyResponse represents an AttachUserPolicy response.
type AttachUserPolicyResponse struct {
	ResponseMetadata ResponseMetadata `xml:"ResponseMetadata"`
}

// DetachUserPolicyResponse represents a DetachUserPolicy response.
type DetachUserPolicyResponse struct {
	ResponseMetadata ResponseMetadata `xml:"ResponseMetadata"`
}

// AttachRolePolicyResponse represents an AttachRolePolicy response.
type AttachRolePolicyResponse struct {
	ResponseMetadata ResponseMetadata `xml:"ResponseMetadata"`
}

// DetachRolePolicyResponse represents a DetachRolePolicy response.
type DetachRolePolicyResponse struct {
	ResponseMetadata ResponseMetadata `xml:"ResponseMetadata"`
}

// CreateAccessKeyResponse represents a CreateAccessKey response.
type CreateAccessKeyResponse struct {
	CreateAccessKeyResult CreateAccessKeyResult `xml:"CreateAccessKeyResult"`
	ResponseMetadata      ResponseMetadata      `xml:"ResponseMetadata"`
}

// CreateAccessKeyResult contains the result of CreateAccessKey.
type CreateAccessKeyResult struct {
	AccessKey AccessKey `xml:"AccessKey"`
}

// DeleteAccessKeyResponse represents a DeleteAccessKey response.
type DeleteAccessKeyResponse struct {
	ResponseMetadata ResponseMetadata `xml:"ResponseMetadata"`
}

// ListAccessKeysResponse represents a ListAccessKeys response.
type ListAccessKeysResponse struct {
	ListAccessKeysResult ListAccessKeysResult `xml:"ListAccessKeysResult"`
	ResponseMetadata     ResponseMetadata     `xml:"ResponseMetadata"`
}

// ListAccessKeysResult contains the result of ListAccessKeys.
type ListAccessKeysResult struct {
	AccessKeyMetadata []AccessKeyMetadata `xml:"AccessKeyMetadata>member"`
	IsTruncated       bool                `xml:"IsTruncated"`
	Marker            string              `xml:"Marker,omitempty"`
}

// PutRolePolicyRequest represents a PutRolePolicy request.
type PutRolePolicyRequest struct {
	RoleName       string `xml:"RoleName"`
	PolicyName     string `xml:"PolicyName"`
	PolicyDocument string `xml:"PolicyDocument"`
}

// PutRolePolicyResponse represents a PutRolePolicy response.
type PutRolePolicyResponse struct {
	ResponseMetadata ResponseMetadata `xml:"ResponseMetadata"`
}

// GetRolePolicyResponse represents a GetRolePolicy response.
type GetRolePolicyResponse struct {
	GetRolePolicyResult GetRolePolicyResult `xml:"GetRolePolicyResult"`
	ResponseMetadata    ResponseMetadata    `xml:"ResponseMetadata"`
}

// GetRolePolicyResult contains the result of GetRolePolicy.
type GetRolePolicyResult struct {
	RoleName       string `xml:"RoleName"`
	PolicyName     string `xml:"PolicyName"`
	PolicyDocument string `xml:"PolicyDocument"`
}

// DeleteRolePolicyResponse represents a DeleteRolePolicy response.
type DeleteRolePolicyResponse struct {
	ResponseMetadata ResponseMetadata `xml:"ResponseMetadata"`
}

// ListRolePoliciesResponse represents a ListRolePolicies response.
type ListRolePoliciesResponse struct {
	ListRolePoliciesResult ListRolePoliciesResult `xml:"ListRolePoliciesResult"`
	ResponseMetadata       ResponseMetadata       `xml:"ResponseMetadata"`
}

// ListRolePoliciesResult contains the result of ListRolePolicies.
type ListRolePoliciesResult struct {
	PolicyNames []string `xml:"PolicyNames>member"`
	IsTruncated bool     `xml:"IsTruncated"`
	Marker      string   `xml:"Marker,omitempty"`
}

// ListAttachedRolePoliciesResponse represents a ListAttachedRolePolicies response.
type ListAttachedRolePoliciesResponse struct {
	ListAttachedRolePoliciesResult ListAttachedRolePoliciesResult `xml:"ListAttachedRolePoliciesResult"`
	ResponseMetadata               ResponseMetadata               `xml:"ResponseMetadata"`
}

// ListAttachedRolePoliciesResult contains the result of ListAttachedRolePolicies.
type ListAttachedRolePoliciesResult struct {
	AttachedPolicies []AttachedPolicy `xml:"AttachedPolicies>member"`
	IsTruncated      bool             `xml:"IsTruncated"`
	Marker           string           `xml:"Marker,omitempty"`
}

// CreateOpenIDConnectProviderResponse is the response for CreateOpenIDConnectProvider.
type CreateOpenIDConnectProviderResponse struct {
	CreateOpenIDConnectProviderResult CreateOpenIDConnectProviderResult `xml:"CreateOpenIDConnectProviderResult"`
	ResponseMetadata                  ResponseMetadata                  `xml:"ResponseMetadata"`
}

// CreateOpenIDConnectProviderResult contains the OIDC provider ARN.
type CreateOpenIDConnectProviderResult struct {
	OpenIDConnectProviderArn string `xml:"OpenIDConnectProviderArn"`
}

// GetOpenIDConnectProviderResponse is the response for GetOpenIDConnectProvider.
type GetOpenIDConnectProviderResponse struct {
	GetOpenIDConnectProviderResult GetOpenIDConnectProviderResult `xml:"GetOpenIDConnectProviderResult"`
	ResponseMetadata               ResponseMetadata               `xml:"ResponseMetadata"`
}

// GetOpenIDConnectProviderResult contains the OIDC provider details.
type GetOpenIDConnectProviderResult struct {
	URL            string    `xml:"Url"`
	ClientIDList   []string  `xml:"ClientIDList>member,omitempty"`
	ThumbprintList []string  `xml:"ThumbprintList>member,omitempty"`
	CreateDate     time.Time `xml:"CreateDate"`
}

// DeleteOpenIDConnectProviderResponse is the response for DeleteOpenIDConnectProvider.
type DeleteOpenIDConnectProviderResponse struct {
	ResponseMetadata ResponseMetadata `xml:"ResponseMetadata"`
}

// ListOpenIDConnectProvidersResponse is the response for ListOpenIDConnectProviders.
type ListOpenIDConnectProvidersResponse struct {
	ListOpenIDConnectProvidersResult ListOpenIDConnectProvidersResult `xml:"ListOpenIDConnectProvidersResult"`
	ResponseMetadata                 ResponseMetadata                 `xml:"ResponseMetadata"`
}

// ListOpenIDConnectProvidersResult contains the list of OIDC provider ARNs.
type ListOpenIDConnectProvidersResult struct {
	OpenIDConnectProviderList []OIDCProviderEntry `xml:"OpenIDConnectProviderList>member"`
}

// OIDCProviderEntry is a single entry in the OIDC provider list.
type OIDCProviderEntry struct {
	Arn string `xml:"Arn"`
}

// UpdateOpenIDConnectProviderThumbprintResponse is the response for
// UpdateOpenIDConnectProviderThumbprint.
type UpdateOpenIDConnectProviderThumbprintResponse struct {
	ResponseMetadata ResponseMetadata `xml:"ResponseMetadata"`
}

// CreateGroupResponse represents a CreateGroup response.
type CreateGroupResponse struct {
	CreateGroupResult CreateGroupResult `xml:"CreateGroupResult"`
	ResponseMetadata  ResponseMetadata  `xml:"ResponseMetadata"`
}

// CreateGroupResult contains the result of CreateGroup.
type CreateGroupResult struct {
	Group Group `xml:"Group"`
}

// DeleteGroupResponse represents a DeleteGroup response.
type DeleteGroupResponse struct {
	ResponseMetadata ResponseMetadata `xml:"ResponseMetadata"`
}

// GetGroupResponse represents a GetGroup response.
type GetGroupResponse struct {
	GetGroupResult   GetGroupResult   `xml:"GetGroupResult"`
	ResponseMetadata ResponseMetadata `xml:"ResponseMetadata"`
}

// GetGroupResult contains the result of GetGroup.
type GetGroupResult struct {
	Group       Group         `xml:"Group"`
	Users       Members[User] `xml:"Users"`
	IsTruncated bool          `xml:"IsTruncated"`
	Marker      string        `xml:"Marker,omitempty"`
}

// ListGroupsResponse represents a ListGroups response.
type ListGroupsResponse struct {
	ListGroupsResult ListGroupsResult `xml:"ListGroupsResult"`
	ResponseMetadata ResponseMetadata `xml:"ResponseMetadata"`
}

// ListGroupsResult contains the result of ListGroups.
type ListGroupsResult struct {
	Groups      Members[Group] `xml:"Groups"`
	IsTruncated bool           `xml:"IsTruncated"`
	Marker      string         `xml:"Marker,omitempty"`
}

// AddUserToGroupResponse represents an AddUserToGroup response.
type AddUserToGroupResponse struct {
	ResponseMetadata ResponseMetadata `xml:"ResponseMetadata"`
}

// RemoveUserFromGroupResponse represents a RemoveUserFromGroup response.
type RemoveUserFromGroupResponse struct {
	ResponseMetadata ResponseMetadata `xml:"ResponseMetadata"`
}

// ListGroupsForUserResponse represents a ListGroupsForUser response.
type ListGroupsForUserResponse struct {
	ListGroupsForUserResult ListGroupsForUserResult `xml:"ListGroupsForUserResult"`
	ResponseMetadata        ResponseMetadata        `xml:"ResponseMetadata"`
}

// ListGroupsForUserResult contains the result of ListGroupsForUser.
type ListGroupsForUserResult struct {
	Groups      Members[Group] `xml:"Groups"`
	IsTruncated bool           `xml:"IsTruncated"`
	Marker      string         `xml:"Marker,omitempty"`
}

// AttachGroupPolicyResponse represents an AttachGroupPolicy response.
type AttachGroupPolicyResponse struct {
	ResponseMetadata ResponseMetadata `xml:"ResponseMetadata"`
}

// DetachGroupPolicyResponse represents a DetachGroupPolicy response.
type DetachGroupPolicyResponse struct {
	ResponseMetadata ResponseMetadata `xml:"ResponseMetadata"`
}

// ListAttachedGroupPoliciesResponse represents a ListAttachedGroupPolicies response.
type ListAttachedGroupPoliciesResponse struct {
	ListAttachedGroupPoliciesResult ListAttachedGroupPoliciesResult `xml:"ListAttachedGroupPoliciesResult"`
	ResponseMetadata                ResponseMetadata                `xml:"ResponseMetadata"`
}

// ListAttachedGroupPoliciesResult contains the result of ListAttachedGroupPolicies.
type ListAttachedGroupPoliciesResult struct {
	AttachedPolicies Members[AttachedPolicy] `xml:"AttachedPolicies"`
	IsTruncated      bool                    `xml:"IsTruncated"`
	Marker           string                  `xml:"Marker,omitempty"`
}

// PutGroupPolicyResponse represents a PutGroupPolicy response.
type PutGroupPolicyResponse struct {
	ResponseMetadata ResponseMetadata `xml:"ResponseMetadata"`
}

// GetGroupPolicyResponse represents a GetGroupPolicy response.
type GetGroupPolicyResponse struct {
	GetGroupPolicyResult GetGroupPolicyResult `xml:"GetGroupPolicyResult"`
	ResponseMetadata     ResponseMetadata     `xml:"ResponseMetadata"`
}

// GetGroupPolicyResult contains the result of GetGroupPolicy. PolicyDocument
// is URL-encoded, as IAM reports it.
type GetGroupPolicyResult struct {
	GroupName      string `xml:"GroupName"`
	PolicyName     string `xml:"PolicyName"`
	PolicyDocument string `xml:"PolicyDocument"`
}

// DeleteGroupPolicyResponse represents a DeleteGroupPolicy response.
type DeleteGroupPolicyResponse struct {
	ResponseMetadata ResponseMetadata `xml:"ResponseMetadata"`
}

// ListGroupPoliciesResponse represents a ListGroupPolicies response.
type ListGroupPoliciesResponse struct {
	ListGroupPoliciesResult ListGroupPoliciesResult `xml:"ListGroupPoliciesResult"`
	ResponseMetadata        ResponseMetadata        `xml:"ResponseMetadata"`
}

// ListGroupPoliciesResult contains the result of ListGroupPolicies.
type ListGroupPoliciesResult struct {
	PolicyNames Members[string] `xml:"PolicyNames"`
	IsTruncated bool            `xml:"IsTruncated"`
	Marker      string          `xml:"Marker,omitempty"`
}

// CreatePolicyVersionResponse represents a CreatePolicyVersion response.
type CreatePolicyVersionResponse struct {
	CreatePolicyVersionResult CreatePolicyVersionResult `xml:"CreatePolicyVersionResult"`
	ResponseMetadata          ResponseMetadata          `xml:"ResponseMetadata"`
}

// CreatePolicyVersionResult contains the result of CreatePolicyVersion.
type CreatePolicyVersionResult struct {
	PolicyVersion PolicyVersion `xml:"PolicyVersion"`
}

// GetPolicyVersionResponse represents a GetPolicyVersion response.
type GetPolicyVersionResponse struct {
	GetPolicyVersionResult GetPolicyVersionResult `xml:"GetPolicyVersionResult"`
	ResponseMetadata       ResponseMetadata       `xml:"ResponseMetadata"`
}

// GetPolicyVersionResult contains the result of GetPolicyVersion. The
// version's Document is URL-encoded, as IAM reports it.
type GetPolicyVersionResult struct {
	PolicyVersion PolicyVersion `xml:"PolicyVersion"`
}

// DeletePolicyVersionResponse represents a DeletePolicyVersion response.
type DeletePolicyVersionResponse struct {
	ResponseMetadata ResponseMetadata `xml:"ResponseMetadata"`
}

// ListPolicyVersionsResponse represents a ListPolicyVersions response.
type ListPolicyVersionsResponse struct {
	ListPolicyVersionsResult ListPolicyVersionsResult `xml:"ListPolicyVersionsResult"`
	ResponseMetadata         ResponseMetadata         `xml:"ResponseMetadata"`
}

// ListPolicyVersionsResult contains the result of ListPolicyVersions.
type ListPolicyVersionsResult struct {
	Versions    Members[PolicyVersion] `xml:"Versions"`
	IsTruncated bool                   `xml:"IsTruncated"`
	Marker      string                 `xml:"Marker,omitempty"`
}

// SetDefaultPolicyVersionResponse represents a SetDefaultPolicyVersion response.
type SetDefaultPolicyVersionResponse struct {
	ResponseMetadata ResponseMetadata `xml:"ResponseMetadata"`
}

// PutUserPolicyResponse represents a PutUserPolicy response.
type PutUserPolicyResponse struct {
	ResponseMetadata ResponseMetadata `xml:"ResponseMetadata"`
}

// GetUserPolicyResponse represents a GetUserPolicy response.
type GetUserPolicyResponse struct {
	GetUserPolicyResult GetUserPolicyResult `xml:"GetUserPolicyResult"`
	ResponseMetadata    ResponseMetadata    `xml:"ResponseMetadata"`
}

// GetUserPolicyResult contains the result of GetUserPolicy. PolicyDocument is
// URL-encoded, as IAM reports it.
type GetUserPolicyResult struct {
	UserName       string `xml:"UserName"`
	PolicyName     string `xml:"PolicyName"`
	PolicyDocument string `xml:"PolicyDocument"`
}

// DeleteUserPolicyResponse represents a DeleteUserPolicy response.
type DeleteUserPolicyResponse struct {
	ResponseMetadata ResponseMetadata `xml:"ResponseMetadata"`
}

// ListUserPoliciesResponse represents a ListUserPolicies response.
type ListUserPoliciesResponse struct {
	ListUserPoliciesResult ListUserPoliciesResult `xml:"ListUserPoliciesResult"`
	ResponseMetadata       ResponseMetadata       `xml:"ResponseMetadata"`
}

// ListUserPoliciesResult contains the result of ListUserPolicies.
type ListUserPoliciesResult struct {
	PolicyNames Members[string] `xml:"PolicyNames"`
	IsTruncated bool            `xml:"IsTruncated"`
	Marker      string          `xml:"Marker,omitempty"`
}

// ListAttachedUserPoliciesResponse represents a ListAttachedUserPolicies response.
type ListAttachedUserPoliciesResponse struct {
	ListAttachedUserPoliciesResult ListAttachedUserPoliciesResult `xml:"ListAttachedUserPoliciesResult"`
	ResponseMetadata               ResponseMetadata               `xml:"ResponseMetadata"`
}

// ListAttachedUserPoliciesResult contains the result of ListAttachedUserPolicies.
type ListAttachedUserPoliciesResult struct {
	AttachedPolicies Members[AttachedPolicy] `xml:"AttachedPolicies"`
	IsTruncated      bool                    `xml:"IsTruncated"`
	Marker           string                  `xml:"Marker,omitempty"`
}

// UpdateUserResponse represents an UpdateUser response.
type UpdateUserResponse struct {
	ResponseMetadata ResponseMetadata `xml:"ResponseMetadata"`
}

// TagUserResponse represents a TagUser response.
type TagUserResponse struct {
	ResponseMetadata ResponseMetadata `xml:"ResponseMetadata"`
}

// UntagUserResponse represents an UntagUser response.
type UntagUserResponse struct {
	ResponseMetadata ResponseMetadata `xml:"ResponseMetadata"`
}

// ListUserTagsResponse represents a ListUserTags response.
type ListUserTagsResponse struct {
	ListUserTagsResult ListUserTagsResult `xml:"ListUserTagsResult"`
	ResponseMetadata   ResponseMetadata   `xml:"ResponseMetadata"`
}

// ListUserTagsResult contains the result of ListUserTags.
type ListUserTagsResult struct {
	Tags        Members[Tag] `xml:"Tags"`
	IsTruncated bool         `xml:"IsTruncated"`
	Marker      string       `xml:"Marker,omitempty"`
}

// UntagRoleResponse represents an UntagRole response.
type UntagRoleResponse struct {
	ResponseMetadata ResponseMetadata `xml:"ResponseMetadata"`
}

// ListRoleTagsResponse represents a ListRoleTags response.
type ListRoleTagsResponse struct {
	ListRoleTagsResult ListRoleTagsResult `xml:"ListRoleTagsResult"`
	ResponseMetadata   ResponseMetadata   `xml:"ResponseMetadata"`
}

// ListRoleTagsResult contains the result of ListRoleTags.
type ListRoleTagsResult struct {
	Tags        Members[Tag] `xml:"Tags"`
	IsTruncated bool         `xml:"IsTruncated"`
	Marker      string       `xml:"Marker,omitempty"`
}

// CreateLoginProfileResponse represents a CreateLoginProfile response.
type CreateLoginProfileResponse struct {
	CreateLoginProfileResult CreateLoginProfileResult `xml:"CreateLoginProfileResult"`
	ResponseMetadata         ResponseMetadata         `xml:"ResponseMetadata"`
}

// CreateLoginProfileResult contains the result of CreateLoginProfile.
type CreateLoginProfileResult struct {
	LoginProfile LoginProfile `xml:"LoginProfile"`
}

// GetLoginProfileResponse represents a GetLoginProfile response.
type GetLoginProfileResponse struct {
	GetLoginProfileResult GetLoginProfileResult `xml:"GetLoginProfileResult"`
	ResponseMetadata      ResponseMetadata      `xml:"ResponseMetadata"`
}

// GetLoginProfileResult contains the result of GetLoginProfile.
type GetLoginProfileResult struct {
	LoginProfile LoginProfile `xml:"LoginProfile"`
}

// UpdateLoginProfileResponse represents an UpdateLoginProfile response.
type UpdateLoginProfileResponse struct {
	ResponseMetadata ResponseMetadata `xml:"ResponseMetadata"`
}

// DeleteLoginProfileResponse represents a DeleteLoginProfile response.
type DeleteLoginProfileResponse struct {
	ResponseMetadata ResponseMetadata `xml:"ResponseMetadata"`
}

// UpdateAccessKeyResponse represents an UpdateAccessKey response.
type UpdateAccessKeyResponse struct {
	ResponseMetadata ResponseMetadata `xml:"ResponseMetadata"`
}

// GetAccessKeyLastUsedResponse represents a GetAccessKeyLastUsed response.
type GetAccessKeyLastUsedResponse struct {
	GetAccessKeyLastUsedResult GetAccessKeyLastUsedResult `xml:"GetAccessKeyLastUsedResult"`
	ResponseMetadata           ResponseMetadata           `xml:"ResponseMetadata"`
}

// GetAccessKeyLastUsedResult contains the result of GetAccessKeyLastUsed.
type GetAccessKeyLastUsedResult struct {
	UserName          string            `xml:"UserName"`
	AccessKeyLastUsed AccessKeyLastUsed `xml:"AccessKeyLastUsed"`
}

// ResponseMetadata contains the request ID.
type ResponseMetadata struct {
	RequestID string `xml:"RequestId"`
}

// ErrorResponse represents an IAM error response.
type ErrorResponse struct {
	Error            ErrorDetail      `xml:"Error"`
	ResponseMetadata ResponseMetadata `xml:"ResponseMetadata"`
}

// ErrorDetail contains the error details.
type ErrorDetail struct {
	Type    string `xml:"Type"`
	Code    string `xml:"Code"`
	Message string `xml:"Message"`
}

// Error represents an IAM error.
type Error struct {
	Code    string
	Message string
}

// Error implements the error interface.
func (e *Error) Error() string {
	return e.Code + ": " + e.Message
}
