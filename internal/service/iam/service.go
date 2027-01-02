// Package iam provides IAM service emulation for kumo.
package iam

import (
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"

	"github.com/sivchari/kumo/internal/service"
)

// Compile-time check that Service implements io.Closer.
var _ io.Closer = (*Service)(nil)

// serviceName is the IAM service identifier — also used as the X-Amz-Target
// prefix and the SDK User-Agent api/ token.
const serviceName = "iam"

func init() {
	var opts []Option
	if dir := os.Getenv("KUMO_DATA_DIR"); dir != "" {
		opts = append(opts, WithDataDir(dir))
	}

	service.Register(New(NewMemoryStorage(opts...)))
}

// Service implements the IAM service.
type Service struct {
	storage        Storage
	actionHandlers map[string]http.HandlerFunc
}

// New creates a new IAM service.
func New(storage Storage) *Service {
	s := &Service{
		storage: storage,
	}
	s.initActionHandlers()

	return s
}

// initActionHandlers initializes the action handlers map.
func (s *Service) initActionHandlers() {
	s.actionHandlers = map[string]http.HandlerFunc{
		// User management
		"CreateUser": s.CreateUser,
		"DeleteUser": s.DeleteUser,
		"GetUser":    s.GetUser,
		"ListUsers":  s.ListUsers,
		// Role management
		"CreateRole":             s.CreateRole,
		"DeleteRole":             s.DeleteRole,
		"GetRole":                s.GetRole,
		"ListRoles":              s.ListRoles,
		"UpdateRole":             s.UpdateRole,
		"UpdateAssumeRolePolicy": s.UpdateAssumeRolePolicy,
		"TagRole":                s.TagRole,
		// Policy management
		"CreatePolicy": s.CreatePolicy,
		"DeletePolicy": s.DeletePolicy,
		"GetPolicy":    s.GetPolicy,
		"ListPolicies": s.ListPolicies,
		// Policy attachments
		"AttachUserPolicy": s.AttachUserPolicy,
		"DetachUserPolicy": s.DetachUserPolicy,
		"AttachRolePolicy": s.AttachRolePolicy,
		"DetachRolePolicy": s.DetachRolePolicy,
		// Inline role policies
		"PutRolePolicy":               s.PutRolePolicy,
		"GetRolePolicy":               s.GetRolePolicy,
		"DeleteRolePolicy":            s.DeleteRolePolicy,
		"ListRolePolicies":            s.ListRolePolicies,
		"ListAttachedRolePolicies":    s.ListAttachedRolePolicies,
		"ListInstanceProfilesForRole": s.ListInstanceProfilesForRole,
		// OpenID Connect provider
		"CreateOpenIDConnectProvider":           s.CreateOpenIDConnectProvider,
		"GetOpenIDConnectProvider":              s.GetOpenIDConnectProvider,
		"DeleteOpenIDConnectProvider":           s.DeleteOpenIDConnectProvider,
		"ListOpenIDConnectProviders":            s.ListOpenIDConnectProviders,
		"UpdateOpenIDConnectProviderThumbprint": s.UpdateOpenIDConnectProviderThumbprint,
		// Policy versions
		"CreatePolicyVersion":     s.CreatePolicyVersion,
		"GetPolicyVersion":        s.GetPolicyVersion,
		"DeletePolicyVersion":     s.DeletePolicyVersion,
		"ListPolicyVersions":      s.ListPolicyVersions,
		"SetDefaultPolicyVersion": s.SetDefaultPolicyVersion,
		// Groups
		"CreateGroup":         s.CreateGroup,
		"DeleteGroup":         s.DeleteGroup,
		"GetGroup":            s.GetGroup,
		"ListGroups":          s.ListGroups,
		"AddUserToGroup":      s.AddUserToGroup,
		"RemoveUserFromGroup": s.RemoveUserFromGroup,
		"ListGroupsForUser":   s.ListGroupsForUser,
		// Group policies
		"AttachGroupPolicy":         s.AttachGroupPolicy,
		"DetachGroupPolicy":         s.DetachGroupPolicy,
		"ListAttachedGroupPolicies": s.ListAttachedGroupPolicies,
		"PutGroupPolicy":            s.PutGroupPolicy,
		"GetGroupPolicy":            s.GetGroupPolicy,
		"DeleteGroupPolicy":         s.DeleteGroupPolicy,
		"ListGroupPolicies":         s.ListGroupPolicies,
		// Instance profiles
		"CreateInstanceProfile":         s.CreateInstanceProfile,
		"DeleteInstanceProfile":         s.DeleteInstanceProfile,
		"GetInstanceProfile":            s.GetInstanceProfile,
		"ListInstanceProfiles":          s.ListInstanceProfiles,
		"AddRoleToInstanceProfile":      s.AddRoleToInstanceProfile,
		"RemoveRoleFromInstanceProfile": s.RemoveRoleFromInstanceProfile,
	}

	s.addActionHandlers(s.userAndTagActionHandlers(), s.userCredentialActionHandlers(), s.accountActionHandlers())
}

// addActionHandlers adds groups of actions to the action handlers map.
func (s *Service) addActionHandlers(groups ...map[string]http.HandlerFunc) {
	for _, group := range groups {
		maps.Copy(s.actionHandlers, group)
	}
}

// userCredentialActionHandlers returns the actions on the SSH public keys,
// signing certificates, service-specific credentials and MFA devices of users.
func (s *Service) userCredentialActionHandlers() map[string]http.HandlerFunc {
	return map[string]http.HandlerFunc{
		// SSH public keys
		"UploadSSHPublicKey": s.UploadSSHPublicKey,
		"GetSSHPublicKey":    s.GetSSHPublicKey,
		"ListSSHPublicKeys":  s.ListSSHPublicKeys,
		"UpdateSSHPublicKey": s.UpdateSSHPublicKey,
		"DeleteSSHPublicKey": s.DeleteSSHPublicKey,
		// Signing certificates
		"UploadSigningCertificate": s.UploadSigningCertificate,
		"ListSigningCertificates":  s.ListSigningCertificates,
		"UpdateSigningCertificate": s.UpdateSigningCertificate,
		"DeleteSigningCertificate": s.DeleteSigningCertificate,
		// Service-specific credentials
		"CreateServiceSpecificCredential": s.CreateServiceSpecificCredential,
		"ResetServiceSpecificCredential":  s.ResetServiceSpecificCredential,
		"ListServiceSpecificCredentials":  s.ListServiceSpecificCredentials,
		"UpdateServiceSpecificCredential": s.UpdateServiceSpecificCredential,
		"DeleteServiceSpecificCredential": s.DeleteServiceSpecificCredential,
		// MFA devices
		"CreateVirtualMFADevice": s.CreateVirtualMFADevice,
		"DeleteVirtualMFADevice": s.DeleteVirtualMFADevice,
		"EnableMFADevice":        s.EnableMFADevice,
		"DeactivateMFADevice":    s.DeactivateMFADevice,
		"ListMFADevices":         s.ListMFADevices,
		"ListVirtualMFADevices":  s.ListVirtualMFADevices,
		"TagMFADevice":           s.TagMFADevice,
		"UntagMFADevice":         s.UntagMFADevice,
		"ListMFADeviceTags":      s.ListMFADeviceTags,
	}
}

// accountActionHandlers returns the actions on the account itself, on
// service-linked roles and on SAML providers.
func (s *Service) accountActionHandlers() map[string]http.HandlerFunc {
	return map[string]http.HandlerFunc{
		"UpdateRoleDescription": s.UpdateRoleDescription,
		// Account
		"CreateAccountAlias": s.CreateAccountAlias,
		"DeleteAccountAlias": s.DeleteAccountAlias,
		"ListAccountAliases": s.ListAccountAliases,
		"GetAccountSummary":  s.GetAccountSummary,
		// Service-linked roles
		"CreateServiceLinkedRole":            s.CreateServiceLinkedRole,
		"DeleteServiceLinkedRole":            s.DeleteServiceLinkedRole,
		"GetServiceLinkedRoleDeletionStatus": s.GetServiceLinkedRoleDeletionStatus,
		// SAML providers
		"CreateSAMLProvider":   s.CreateSAMLProvider,
		"GetSAMLProvider":      s.GetSAMLProvider,
		"UpdateSAMLProvider":   s.UpdateSAMLProvider,
		"DeleteSAMLProvider":   s.DeleteSAMLProvider,
		"ListSAMLProviders":    s.ListSAMLProviders,
		"TagSAMLProvider":      s.TagSAMLProvider,
		"UntagSAMLProvider":    s.UntagSAMLProvider,
		"ListSAMLProviderTags": s.ListSAMLProviderTags,
	}
}

// userAndTagActionHandlers returns the actions on users, their policies, login
// profiles and access keys, the tagging actions, and the later additions to
// groups, policies and OpenID Connect providers.
func (s *Service) userAndTagActionHandlers() map[string]http.HandlerFunc {
	return map[string]http.HandlerFunc{
		// Users
		"UpdateUser": s.UpdateUser,
		// Groups, policies and OpenID Connect providers
		"UpdateGroup":                             s.UpdateGroup,
		"ListEntitiesForPolicy":                   s.ListEntitiesForPolicy,
		"AddClientIDToOpenIDConnectProvider":      s.AddClientIDToOpenIDConnectProvider,
		"RemoveClientIDFromOpenIDConnectProvider": s.RemoveClientIDFromOpenIDConnectProvider,
		// Permissions boundaries
		"PutUserPermissionsBoundary":    s.PutUserPermissionsBoundary,
		"DeleteUserPermissionsBoundary": s.DeleteUserPermissionsBoundary,
		"PutRolePermissionsBoundary":    s.PutRolePermissionsBoundary,
		"DeleteRolePermissionsBoundary": s.DeleteRolePermissionsBoundary,
		// Tags
		"TagPolicy":                     s.TagPolicy,
		"UntagPolicy":                   s.UntagPolicy,
		"ListPolicyTags":                s.ListPolicyTags,
		"TagInstanceProfile":            s.TagInstanceProfile,
		"UntagInstanceProfile":          s.UntagInstanceProfile,
		"ListInstanceProfileTags":       s.ListInstanceProfileTags,
		"TagOpenIDConnectProvider":      s.TagOpenIDConnectProvider,
		"UntagOpenIDConnectProvider":    s.UntagOpenIDConnectProvider,
		"ListOpenIDConnectProviderTags": s.ListOpenIDConnectProviderTags,

		"TagUser":      s.TagUser,
		"UntagUser":    s.UntagUser,
		"ListUserTags": s.ListUserTags,
		"UntagRole":    s.UntagRole,
		"ListRoleTags": s.ListRoleTags,
		// Inline and attached user policies
		"PutUserPolicy":            s.PutUserPolicy,
		"GetUserPolicy":            s.GetUserPolicy,
		"DeleteUserPolicy":         s.DeleteUserPolicy,
		"ListUserPolicies":         s.ListUserPolicies,
		"ListAttachedUserPolicies": s.ListAttachedUserPolicies,
		// Login profiles
		"CreateLoginProfile": s.CreateLoginProfile,
		"GetLoginProfile":    s.GetLoginProfile,
		"UpdateLoginProfile": s.UpdateLoginProfile,
		"DeleteLoginProfile": s.DeleteLoginProfile,
		// Access keys
		"CreateAccessKey":      s.CreateAccessKey,
		"DeleteAccessKey":      s.DeleteAccessKey,
		"ListAccessKeys":       s.ListAccessKeys,
		"UpdateAccessKey":      s.UpdateAccessKey,
		"GetAccessKeyLastUsed": s.GetAccessKeyLastUsed,
	}
}

// Name returns the service name.
func (s *Service) Name() string {
	return serviceName
}

// Storage exposes the underlying storage so other services that need to
// operate on the same IAM store (notably the cloudcontrol service, which
// proxies AWS::IAM::* through the existing IAM storage) can read and
// mutate it without going back through HTTP.
func (s *Service) Storage() Storage {
	return s.storage
}

// SigningName returns the SigV4 credential scope service name for IAM.
func (s *Service) SigningName() string {
	return serviceName
}

// RegisterRoutes registers the AWS-faithful IAM endpoint: a single
// Query endpoint at "/".
func (s *Service) RegisterRoutes(r service.Router) {
	r.HandleFunc("POST", "/{$}", s.DispatchAction)
	r.HandleFunc("GET", "/{$}", s.DispatchAction)
}

// TargetPrefix returns the IAM target prefix.
//
// IAM does not use X-Amz-Target, but the Query dispatcher requires a non-empty
// key to register the fallback handler under. Returning the service name keeps
// it unique and avoids collisions with other Query-protocol services.
func (s *Service) TargetPrefix() string {
	return serviceName
}

// ServiceIdentifier returns the SDK service identifier sent in the User-Agent
// header by aws-sdk-go-v2 (api/iam#x.y.z). The Query dispatcher uses this to
// route IAM actions to this service when the unified `/` endpoint is hit
// (which is what terraform-provider-aws and other single-endpoint clients do).
func (s *Service) ServiceIdentifier() string {
	return serviceName
}

// Actions returns the list of action names this service handles.
func (s *Service) Actions() []string {
	actions := make([]string, 0, len(s.actionHandlers))
	for action := range s.actionHandlers {
		actions = append(actions, action)
	}

	return actions
}

// QueryProtocol is a marker method that indicates IAM uses AWS Query protocol.
func (s *Service) QueryProtocol() {}

// Close saves the storage state if persistence is enabled.
func (s *Service) Close() error {
	if c, ok := s.storage.(io.Closer); ok {
		if err := c.Close(); err != nil {
			return fmt.Errorf("failed to close storage: %w", err)
		}
	}

	return nil
}

// Meta returns the service's documentation metadata.
func (s *Service) Meta() service.Meta {
	return service.Meta{
		Display:     "IAM",
		Category:    "Security & Identity",
		Description: "Identity and access management",
	}
}
