package iam

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/sivchari/kumo/internal/service"
	"github.com/sivchari/kumo/internal/storage"
)

const (
	msgDetachPoliciesFirst = "Cannot delete entity, must detach all policies first."
	msgDeletePoliciesFirst = "Cannot delete entity, must delete policies first."

	defaultPath     = "/"
	defaultMaxItems = 100
	accessKeyActive = "Active"
)

// Error codes.
const (
	errEntityAlreadyExists = "EntityAlreadyExists"
	errNoSuchEntity        = "NoSuchEntity"
	errDeleteConflict      = "DeleteConflict"
	errLimitExceeded       = "LimitExceeded"
	errValidation          = "ValidationError"
	errInvalidInput        = "InvalidInput"
	errMalformedPolicy     = "MalformedPolicyDocument"
)

// Storage defines the IAM storage interface.
type Storage interface {
	CreateUser(ctx context.Context, req *CreateUserRequest) (*User, error)
	DeleteUser(ctx context.Context, userName string) error
	GetUser(ctx context.Context, userName string) (*User, error)
	ListUsers(ctx context.Context, pathPrefix string, maxItems int) ([]User, error)
	UpdateUser(ctx context.Context, userName string, newPath, newUserName *string) error
	SetUserPermissionsBoundary(ctx context.Context, userName, policyArn string) error
	SetRolePermissionsBoundary(ctx context.Context, roleName, policyArn string) error
	TagUser(ctx context.Context, userName string, tags []Tag) error
	UntagUser(ctx context.Context, userName string, tagKeys []string) error
	ListUserTags(ctx context.Context, userName string, page PageRequest) ([]Tag, PageInfo, error)

	PutUserPolicy(ctx context.Context, userName, policyName, policyDocument string) error
	GetUserPolicy(ctx context.Context, userName, policyName string) (*UserPolicy, error)
	DeleteUserPolicy(ctx context.Context, userName, policyName string) error
	ListUserPolicies(ctx context.Context, userName string, page PageRequest) ([]string, PageInfo, error)
	ListAttachedUserPolicies(ctx context.Context, userName, pathPrefix string, page PageRequest) ([]AttachedPolicy, PageInfo, error)

	CreateLoginProfile(ctx context.Context, userName string, passwordResetRequired bool, maxSigninSessionDuration *int) (*LoginProfile, error)
	GetLoginProfile(ctx context.Context, userName string) (*LoginProfile, error)
	UpdateLoginProfile(ctx context.Context, userName string, update LoginProfileUpdate) error
	DeleteLoginProfile(ctx context.Context, userName string) error

	CreateRole(ctx context.Context, req *CreateRoleRequest) (*Role, error)
	DeleteRole(ctx context.Context, roleName string) error
	GetRole(ctx context.Context, roleName string) (*Role, error)
	ListRoles(ctx context.Context, pathPrefix string, maxItems int) ([]Role, error)
	UpdateRole(ctx context.Context, roleName string, description *string, maxSessionDuration *int) error
	UpdateAssumeRolePolicy(ctx context.Context, roleName, policyDocument string) error
	TagRole(ctx context.Context, roleName string, tags []Tag) error
	UntagRole(ctx context.Context, roleName string, tagKeys []string) error
	ListRoleTags(ctx context.Context, roleName string, page PageRequest) ([]Tag, PageInfo, error)

	CreatePolicy(ctx context.Context, req *CreatePolicyRequest) (*Policy, error)
	DeletePolicy(ctx context.Context, policyArn string) error
	GetPolicy(ctx context.Context, policyArn string) (*Policy, error)
	ListPolicies(ctx context.Context, pathPrefix string, maxItems int, onlyAttached bool) ([]Policy, error)

	CreatePolicyVersion(ctx context.Context, policyArn, document string, setAsDefault bool) (*PolicyVersion, error)
	GetPolicyVersion(ctx context.Context, policyArn, versionID string) (*PolicyVersion, error)
	DeletePolicyVersion(ctx context.Context, policyArn, versionID string) error
	ListPolicyVersions(ctx context.Context, policyArn string, page PageRequest) ([]PolicyVersion, PageInfo, error)
	SetDefaultPolicyVersion(ctx context.Context, policyArn, versionID string) error

	CreateGroup(ctx context.Context, groupName, path string) (*Group, error)
	DeleteGroup(ctx context.Context, groupName string) error
	GetGroup(ctx context.Context, groupName string, page PageRequest) (*GroupMembership, error)
	ListGroups(ctx context.Context, pathPrefix string, page PageRequest) ([]Group, PageInfo, error)
	AddUserToGroup(ctx context.Context, groupName, userName string) error
	RemoveUserFromGroup(ctx context.Context, groupName, userName string) error
	ListGroupsForUser(ctx context.Context, userName string, page PageRequest) ([]Group, PageInfo, error)
	UpdateGroup(ctx context.Context, groupName string, newPath, newGroupName *string) error
	ListEntitiesForPolicy(ctx context.Context, arn string, filter PolicyEntityFilter, page PageRequest) ([]PolicyEntity, PageInfo, error)

	AttachGroupPolicy(ctx context.Context, groupName, policyArn string) error
	DetachGroupPolicy(ctx context.Context, groupName, policyArn string) error
	ListAttachedGroupPolicies(ctx context.Context, groupName, pathPrefix string, page PageRequest) ([]AttachedPolicy, PageInfo, error)
	PutGroupPolicy(ctx context.Context, groupName, policyName, policyDocument string) error
	GetGroupPolicy(ctx context.Context, groupName, policyName string) (*GroupPolicy, error)
	DeleteGroupPolicy(ctx context.Context, groupName, policyName string) error
	ListGroupPolicies(ctx context.Context, groupName string, page PageRequest) ([]string, PageInfo, error)

	AttachUserPolicy(ctx context.Context, userName, policyArn string) error
	DetachUserPolicy(ctx context.Context, userName, policyArn string) error
	AttachRolePolicy(ctx context.Context, roleName, policyArn string) error
	DetachRolePolicy(ctx context.Context, roleName, policyArn string) error
	ListAttachedRolePolicies(ctx context.Context, roleName string) ([]AttachedPolicy, error)

	PutRolePolicy(ctx context.Context, roleName, policyName, policyDocument string) error
	GetRolePolicy(ctx context.Context, roleName, policyName string) (string, error)
	DeleteRolePolicy(ctx context.Context, roleName, policyName string) error
	ListRolePolicies(ctx context.Context, roleName string) ([]string, error)

	CreateOIDCProvider(ctx context.Context, url string, clientIDs, thumbprints []string, tags ...Tag) (*OIDCProvider, error)
	GetOIDCProvider(ctx context.Context, arn string) (*OIDCProvider, error)
	DeleteOIDCProvider(ctx context.Context, arn string) error
	ListOIDCProviders(ctx context.Context) ([]string, error)
	UpdateOIDCProviderThumbprint(ctx context.Context, arn string, thumbprints []string) error
	AddOIDCClientID(ctx context.Context, arn, clientID string) error
	RemoveOIDCClientID(ctx context.Context, arn, clientID string) error

	CreateAccessKey(ctx context.Context, userName string) (*AccessKey, error)
	DeleteAccessKey(ctx context.Context, userName, accessKeyID string) error
	ListAccessKeys(ctx context.Context, userName string, maxItems int) ([]AccessKeyMetadata, error)
	UpdateAccessKey(ctx context.Context, userName, accessKeyID, status string) error
	GetAccessKeyLastUsed(ctx context.Context, accessKeyID string) (userName string, lastUsed AccessKeyLastUsed, err error)

	CreateInstanceProfile(ctx context.Context, name, path string, tags ...Tag) (*InstanceProfile, error)
	TagResource(ctx context.Context, kind TaggedResource, id string, tags []Tag) error
	UntagResource(ctx context.Context, kind TaggedResource, id string, tagKeys []string) error
	ListResourceTags(ctx context.Context, kind TaggedResource, id string, page PageRequest) ([]Tag, PageInfo, error)
	DeleteInstanceProfile(ctx context.Context, name string) error
	GetInstanceProfile(ctx context.Context, name string) (*InstanceProfile, error)
	ListInstanceProfiles(ctx context.Context, pathPrefix string, maxItems int) ([]InstanceProfile, error)
	ListInstanceProfilesForRoleReal(ctx context.Context, roleName string) ([]InstanceProfile, error)
	AddRoleToInstanceProfile(ctx context.Context, profileName, roleName string) error
	RemoveRoleFromInstanceProfile(ctx context.Context, profileName, roleName string) error

	UploadSSHPublicKey(ctx context.Context, userName, body, fingerprint string) (*SSHPublicKey, error)
	GetSSHPublicKey(ctx context.Context, userName, id string) (*SSHPublicKey, error)
	ListSSHPublicKeys(ctx context.Context, userName string, page PageRequest) ([]SSHPublicKeyMetadata, PageInfo, error)
	UpdateSSHPublicKey(ctx context.Context, userName, id, status string) error
	DeleteSSHPublicKey(ctx context.Context, userName, id string) error

	UploadSigningCertificate(ctx context.Context, userName, body string) (*SigningCertificate, error)
	ListSigningCertificates(ctx context.Context, userName string, page PageRequest) ([]SigningCertificate, PageInfo, error)
	UpdateSigningCertificate(ctx context.Context, userName, id, status string) error
	DeleteSigningCertificate(ctx context.Context, userName, id string) error

	CreateServiceSpecificCredential(ctx context.Context, userName, serviceName string) (*ServiceSpecificCredential, error)
	ResetServiceSpecificCredential(ctx context.Context, userName, id string) (*ServiceSpecificCredential, error)
	ListServiceSpecificCredentials(ctx context.Context, userName, serviceName string, page PageRequest) ([]ServiceSpecificCredential, PageInfo, error)
	UpdateServiceSpecificCredential(ctx context.Context, userName, id, status string) error
	DeleteServiceSpecificCredential(ctx context.Context, userName, id string) error

	CreateVirtualMFADevice(ctx context.Context, path, name string, tags []Tag) (*MFADevice, error)
	DeleteVirtualMFADevice(ctx context.Context, serial string) error
	EnableMFADevice(ctx context.Context, userName, serial string) error
	DeactivateMFADevice(ctx context.Context, userName, serial string) error
	ListMFADevices(ctx context.Context, userName string, page PageRequest) ([]AssignedMFADevice, PageInfo, error)
	ListVirtualMFADevices(ctx context.Context, status string, page PageRequest) ([]VirtualMFADevice, PageInfo, error)

	CreateAccountAlias(ctx context.Context, alias string) error
	DeleteAccountAlias(ctx context.Context, alias string) error
	ListAccountAliases(ctx context.Context) ([]string, error)
	AccountSummary(ctx context.Context) (map[string]int, error)

	CreateServiceLinkedRole(ctx context.Context, serviceName, roleName, description string) (*Role, error)
	DeleteServiceLinkedRole(ctx context.Context, roleName string) (string, error)
	ServiceLinkedRoleDeletionStatus(ctx context.Context, taskID string) (string, error)

	CreateSAMLProvider(ctx context.Context, name, document string, validUntil *time.Time, tags []Tag) (*SAMLProvider, error)
	GetSAMLProvider(ctx context.Context, arn string) (*SAMLProvider, error)
	UpdateSAMLProvider(ctx context.Context, arn, document string, validUntil *time.Time) error
	DeleteSAMLProvider(ctx context.Context, arn string) error
	ListSAMLProviders(ctx context.Context) ([]SAMLProviderListEntry, error)
}

// Option is a configuration option for MemoryStorage.
type Option func(*MemoryStorage)

// WithDataDir enables persistent storage in the specified directory.
func WithDataDir(dir string) Option {
	return func(s *MemoryStorage) {
		s.dataDir = dir
	}
}

// Compile-time interface checks.
var (
	_ json.Marshaler   = (*MemoryStorage)(nil)
	_ json.Unmarshaler = (*MemoryStorage)(nil)
)

// MemoryStorage implements Storage with in-memory data.
type MemoryStorage struct {
	mu               sync.RWMutex                     `json:"-"`
	Users            map[string]*User                 `json:"users"`
	Roles            map[string]*Role                 `json:"roles"`
	Policies         map[string]*Policy               `json:"policies"`         // key is ARN
	AccessKeys       map[string]map[string]*AccessKey `json:"accessKeys"`       // userName -> accessKeyID -> AccessKey
	OIDCProviders    map[string]*OIDCProvider         `json:"oidcProviders"`    // key is ARN
	InstanceProfiles map[string]*InstanceProfile      `json:"instanceProfiles"` // key is name
	Groups           map[string]*Group                `json:"groups"`           // key is the lower-cased name
	MFADevices       map[string]*MFADevice            `json:"mfaDevices"`       // key is the serial number
	SAMLProviders    map[string]*SAMLProvider         `json:"samlProviders"`    // key is ARN
	AccountAlias     string                           `json:"accountAlias,omitempty"`
	// DeletionTasks are the deletions of service-linked roles.
	DeletionTasks []string `json:"deletionTasks,omitempty"`
	accountID     string
	dataDir       string
}

// NewMemoryStorage creates a new MemoryStorage.
func NewMemoryStorage(opts ...Option) *MemoryStorage {
	s := &MemoryStorage{
		Users:            make(map[string]*User),
		Roles:            make(map[string]*Role),
		Policies:         make(map[string]*Policy),
		AccessKeys:       make(map[string]map[string]*AccessKey),
		OIDCProviders:    make(map[string]*OIDCProvider),
		InstanceProfiles: make(map[string]*InstanceProfile),
		Groups:           make(map[string]*Group),
		MFADevices:       make(map[string]*MFADevice),
		SAMLProviders:    make(map[string]*SAMLProvider),
		accountID:        service.AccountID(),
	}
	for _, o := range opts {
		o(s)
	}

	if s.dataDir != "" {
		_ = storage.Load(s.dataDir, "iam", s)
	}

	return s
}

// MarshalJSON serializes the storage state to JSON.
func (s *MemoryStorage) MarshalJSON() ([]byte, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	type Alias MemoryStorage

	data, err := json.Marshal(&struct{ *Alias }{Alias: (*Alias)(s)})
	if err != nil {
		return nil, fmt.Errorf("failed to marshal: %w", err)
	}

	return data, nil
}

// UnmarshalJSON restores the storage state from JSON.
func (s *MemoryStorage) UnmarshalJSON(data []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	type Alias MemoryStorage

	aux := &struct{ *Alias }{Alias: (*Alias)(s)}

	if err := json.Unmarshal(data, aux); err != nil {
		return fmt.Errorf("failed to unmarshal: %w", err)
	}

	s.Users, s.Roles = orEmpty(s.Users), orEmpty(s.Roles)
	s.Policies, s.Groups = orEmpty(s.Policies), orEmpty(s.Groups)
	s.AccessKeys, s.InstanceProfiles = orEmpty(s.AccessKeys), orEmpty(s.InstanceProfiles)
	s.OIDCProviders, s.SAMLProviders = orEmpty(s.OIDCProviders), orEmpty(s.SAMLProviders)
	s.MFADevices = orEmpty(s.MFADevices)

	for _, policy := range s.Policies {
		migrateLegacyPolicy(policy)
	}

	for userName := range s.Users {
		if s.AccessKeys[userName] == nil {
			s.AccessKeys[userName] = make(map[string]*AccessKey)
		}
	}

	// Snapshots written when DeleteRole ignored instance profiles may name
	// roles that no longer exist.
	for _, profile := range s.InstanceProfiles {
		profile.Roles = slices.DeleteFunc(profile.Roles, func(r Role) bool {
			_, ok := s.Roles[r.RoleName]

			return !ok
		})
	}

	return nil
}

// orEmpty returns m, or an empty map for one a snapshot left out or held as
// null.
func orEmpty[K comparable, V any](m map[K]V) map[K]V {
	if m == nil {
		return make(map[K]V)
	}

	return m
}

// saveLocked persists the current state to disk while the caller holds the lock.
func (s *MemoryStorage) saveLocked() {
	if s.dataDir == "" {
		return
	}

	storage.ScheduleSave(s.dataDir, "iam", s.MarshalJSON)
}

// Close saves the storage state to disk if persistence is enabled.
func (s *MemoryStorage) Close() error {
	if s.dataDir == "" {
		return nil
	}

	if err := storage.Save(s.dataDir, "iam", s); err != nil {
		return fmt.Errorf("failed to save: %w", err)
	}

	return nil
}

// CreateUser creates a new IAM user.
func (s *MemoryStorage) CreateUser(_ context.Context, req *CreateUserRequest) (*User, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, _, exists := findName(s.Users, req.UserName); exists {
		return nil, &Error{
			Code:    errEntityAlreadyExists,
			Message: fmt.Sprintf("User with name %s already exists.", req.UserName),
		}
	}

	path := req.Path
	if path == "" {
		path = defaultPath
	}

	if err := s.checkBoundaryLocked(req.PermissionsBoundary); err != nil {
		return nil, err
	}

	user := &User{
		UserName:            req.UserName,
		UserID:              generateID("AIDA"),
		Arn:                 fmt.Sprintf("arn:aws:iam::%s:user%s%s", s.accountID, path, req.UserName),
		Path:                path,
		CreateDate:          time.Now().UTC(),
		Tags:                req.Tags,
		AttachedPolicies:    []AttachedPolicy{},
		PermissionsBoundary: newBoundary(req.PermissionsBoundary),
	}

	s.Users[req.UserName] = user
	s.AccessKeys[req.UserName] = make(map[string]*AccessKey)

	s.saveLocked()

	return copyUser(user), nil
}

// DeleteUser deletes an IAM user.
func (s *MemoryStorage) DeleteUser(_ context.Context, userName string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	key, user, err := s.userLocked(userName)
	if err != nil {
		return err
	}

	if len(user.InlinePolicies) > 0 {
		return &Error{
			Code:    errDeleteConflict,
			Message: msgDeletePoliciesFirst,
		}
	}

	if len(user.AttachedPolicies) > 0 {
		return &Error{
			Code:    errDeleteConflict,
			Message: msgDetachPoliciesFirst,
		}
	}

	if len(s.AccessKeys[key]) > 0 {
		return &Error{
			Code:    errDeleteConflict,
			Message: "Cannot delete entity, must delete access keys first.",
		}
	}

	if user.LoginProfile != nil {
		return &Error{
			Code:    errDeleteConflict,
			Message: "Cannot delete entity, must delete login profile first.",
		}
	}

	if len(s.groupsOfUserLocked(key)) > 0 {
		return &Error{
			Code:    errDeleteConflict,
			Message: "Cannot delete entity, must remove users from group first.",
		}
	}

	if err := s.credentialsLeftLocked(key, user); err != nil {
		return err
	}

	delete(s.Users, key)
	delete(s.AccessKeys, key)

	s.saveLocked()

	return nil
}

// GetUser gets an IAM user.
func (s *MemoryStorage) GetUser(_ context.Context, userName string) (*User, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	_, user, err := s.userLocked(userName)
	if err != nil {
		return nil, err
	}

	return copyUser(user), nil
}

// ListUsers returns every IAM user under pathPrefix in name order. The caller
// pages the result, so the item limit is not applied here.
func (s *MemoryStorage) ListUsers(_ context.Context, pathPrefix string, _ int) ([]User, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if pathPrefix == "" {
		pathPrefix = defaultPath
	}

	users := make([]User, 0)

	for _, name := range slices.Sorted(maps.Keys(s.Users)) {
		if user := s.Users[name]; strings.HasPrefix(user.Path, pathPrefix) {
			users = append(users, *copyUser(user))
		}
	}

	return users, nil
}

// CreateRole creates a new IAM role.
func (s *MemoryStorage) CreateRole(_ context.Context, req *CreateRoleRequest) (*Role, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, _, exists := findName(s.Roles, req.RoleName); exists {
		return nil, &Error{
			Code:    errEntityAlreadyExists,
			Message: fmt.Sprintf("Role with name %s already exists.", req.RoleName),
		}
	}

	path := req.Path
	if path == "" {
		path = defaultPath
	}

	maxSessionDuration := req.MaxSessionDuration
	if maxSessionDuration == 0 {
		maxSessionDuration = 3600 // 1 hour default
	}

	if err := s.checkBoundaryLocked(req.PermissionsBoundary); err != nil {
		return nil, err
	}

	role := &Role{
		PermissionsBoundary:      newBoundary(req.PermissionsBoundary),
		RoleName:                 req.RoleName,
		RoleID:                   generateID("AROA"),
		Arn:                      fmt.Sprintf("arn:aws:iam::%s:role%s%s", s.accountID, path, req.RoleName),
		Path:                     path,
		CreateDate:               time.Now().UTC(),
		AssumeRolePolicyDocument: req.AssumeRolePolicyDocument,
		Description:              req.Description,
		MaxSessionDuration:       maxSessionDuration,
		Tags:                     req.Tags,
		AttachedPolicies:         []AttachedPolicy{},
	}

	s.Roles[req.RoleName] = role

	s.saveLocked()

	return copyRole(role), nil
}

// DeleteRole deletes an IAM role that has no policies and is in no instance
// profile.
func (s *MemoryStorage) DeleteRole(_ context.Context, roleName string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	key, role, err := s.modifiableRoleLocked(roleName)
	if err != nil {
		return err
	}

	switch {
	case len(role.AttachedPolicies) > 0:
		return &Error{Code: errDeleteConflict, Message: msgDetachPoliciesFirst}
	case len(role.InlinePolicies) > 0:
		return &Error{Code: errDeleteConflict, Message: msgDeletePoliciesFirst}
	case s.roleInProfileLocked(key):
		return &Error{Code: errDeleteConflict, Message: "Cannot delete entity, must remove roles from instance profile first."}
	}

	delete(s.Roles, key)

	s.saveLocked()

	return nil
}

// roleInProfileLocked reports whether an instance profile holds the role; the
// caller must hold s.mu.
func (s *MemoryStorage) roleInProfileLocked(key string) bool {
	for _, profile := range s.InstanceProfiles {
		if slices.ContainsFunc(profile.Roles, func(r Role) bool { return r.RoleName == key }) {
			return true
		}
	}

	return false
}

// GetRole gets an IAM role.
func (s *MemoryStorage) GetRole(_ context.Context, roleName string) (*Role, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	_, role, err := s.roleLocked(roleName)
	if err != nil {
		return nil, err
	}

	return copyRole(role), nil
}

// UpdateRole updates the Description / MaxSessionDuration of an
// existing role. Both arguments are optional pointers — nil means
// "leave unchanged" (matches the AWS UpdateRole behaviour where
// omitted parameters preserve current state).
func (s *MemoryStorage) UpdateRole(_ context.Context, roleName string, description *string, maxSessionDuration *int) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	_, role, err := s.roleLocked(roleName)
	if err != nil {
		return err
	}

	if description != nil {
		role.Description = *description
	}

	if maxSessionDuration != nil {
		role.MaxSessionDuration = *maxSessionDuration
	}

	s.saveLocked()

	return nil
}

// TagRole upserts the given tags on a role. AWS-style "merge by key"
// semantics: existing tags whose key matches (case-insensitively) are
// overwritten, others are appended unchanged.
func (s *MemoryStorage) TagRole(_ context.Context, roleName string, tags []Tag) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	_, role, err := s.roleLocked(roleName)
	if err != nil {
		return err
	}

	merged, err := mergeTags(role.Tags, tags, roleTagsQuota)
	if err != nil {
		return err
	}

	role.Tags = merged

	s.saveLocked()

	return nil
}

// UpdateAssumeRolePolicy replaces the trust policy on an existing
// role. AWS treats the policy document as opaque JSON for storage
// purposes; we just persist the bytes.
func (s *MemoryStorage) UpdateAssumeRolePolicy(_ context.Context, roleName, policyDocument string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	_, role, err := s.modifiableRoleLocked(roleName)
	if err != nil {
		return err
	}

	role.AssumeRolePolicyDocument = policyDocument

	s.saveLocked()

	return nil
}

// ListRoles returns every IAM role under pathPrefix in name order. The caller
// pages the result, so the item limit is not applied here.
func (s *MemoryStorage) ListRoles(_ context.Context, pathPrefix string, _ int) ([]Role, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if pathPrefix == "" {
		pathPrefix = defaultPath
	}

	roles := make([]Role, 0)

	for _, name := range slices.Sorted(maps.Keys(s.Roles)) {
		if role := s.Roles[name]; strings.HasPrefix(role.Path, pathPrefix) {
			roles = append(roles, *copyRole(role))
		}
	}

	return roles, nil
}

// CreatePolicy creates a new IAM policy.
func (s *MemoryStorage) CreatePolicy(_ context.Context, req *CreatePolicyRequest) (*Policy, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	path := req.Path
	if path == "" {
		path = defaultPath
	}

	arn := fmt.Sprintf("arn:aws:iam::%s:policy%s%s", s.accountID, path, req.PolicyName)

	// Policy names are unique in an account whatever their path.
	if _, exists := s.Policies[arn]; exists || s.policyNamedLocked(req.PolicyName) {
		return nil, &Error{
			Code:    errEntityAlreadyExists,
			Message: fmt.Sprintf("A policy called %s already exists. Duplicate names are not allowed.", req.PolicyName),
		}
	}

	now := time.Now().UTC()

	policy := &Policy{
		PolicyName:       req.PolicyName,
		PolicyID:         generateID("ANPA"),
		Arn:              arn,
		Path:             path,
		DefaultVersionID: "v1",
		AttachmentCount:  0,
		IsAttachable:     true,
		CreateDate:       now,
		UpdateDate:       now,
		Description:      req.Description,
		Tags:             req.Tags,
		Versions: []PolicyVersion{
			{Document: req.PolicyDocument, VersionID: "v1", CreateDate: now},
		},
		LastVersion: 1,
	}

	s.Policies[arn] = policy

	s.saveLocked()

	return copyPolicy(policy), nil
}

// DeletePolicy deletes an IAM policy.
func (s *MemoryStorage) DeletePolicy(_ context.Context, policyArn string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	policy, exists := s.Policies[policyArn]
	if !exists {
		return &Error{
			Code:    errNoSuchEntity,
			Message: fmt.Sprintf("Policy %s does not exist.", policyArn),
		}
	}

	if len(policy.Versions) > 1 {
		return &Error{
			Code: errDeleteConflict,
			Message: "This policy has more than one version. Before you delete a policy, you must delete the policy's versions. " +
				"The default version is deleted with the policy.",
		}
	}

	if policy.AttachmentCount > 0 {
		return &Error{
			Code:    errDeleteConflict,
			Message: "Cannot delete a policy attached to entities.",
		}
	}

	if s.boundsLocked(policyArn) {
		return &Error{Code: errDeleteConflict, Message: "Cannot delete a policy used as a permissions boundary."}
	}

	delete(s.Policies, policyArn)

	s.saveLocked()

	return nil
}

// GetPolicy gets an IAM policy.
func (s *MemoryStorage) GetPolicy(_ context.Context, policyArn string) (*Policy, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	policy, exists := s.Policies[policyArn]
	if !exists {
		return nil, &Error{
			Code:    errNoSuchEntity,
			Message: fmt.Sprintf("Policy %s does not exist.", policyArn),
		}
	}

	return copyPolicy(policy), nil
}

// ListPolicies returns every IAM policy under pathPrefix in ARN order. The
// caller pages the result, so the item limit is not applied here.
func (s *MemoryStorage) ListPolicies(_ context.Context, pathPrefix string, _ int, onlyAttached bool) ([]Policy, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if pathPrefix == "" {
		pathPrefix = defaultPath
	}

	policies := make([]Policy, 0)

	for _, policy := range s.Policies {
		if !strings.HasPrefix(policy.Path, pathPrefix) {
			continue
		}

		if onlyAttached && policy.AttachmentCount == 0 {
			continue
		}

		policies = append(policies, *copyPolicy(policy))
	}

	slices.SortFunc(policies, func(a, b Policy) int { return strings.Compare(a.Arn, b.Arn) })

	return policies, nil
}

// AttachUserPolicy attaches a policy to a user.
func (s *MemoryStorage) AttachUserPolicy(_ context.Context, userName, policyArn string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	_, user, err := s.userLocked(userName)
	if err != nil {
		return err
	}

	return s.attachLocked(&user.AttachedPolicies, policyArn, "PoliciesPerUser", maxManagedPoliciesPerUser, noSuchPolicy(policyArn))
}

// DetachUserPolicy detaches a policy from a user.
func (s *MemoryStorage) DetachUserPolicy(_ context.Context, userName, policyArn string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	_, user, err := s.userLocked(userName)
	if err != nil {
		return err
	}

	return s.detachLocked(&user.AttachedPolicies, policyArn, noSuchPolicy(policyArn), &Error{
		Code:    errNoSuchEntity,
		Message: fmt.Sprintf("Policy %s is not attached to user %s.", policyArn, userName),
	})
}

// AttachRolePolicy attaches a policy to a role.
func (s *MemoryStorage) AttachRolePolicy(_ context.Context, roleName, policyArn string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	_, role, err := s.modifiableRoleLocked(roleName)
	if err != nil {
		return err
	}

	return s.attachLocked(&role.AttachedPolicies, policyArn, "PoliciesPerRole", maxManagedPoliciesPerRole, noSuchPolicy(policyArn))
}

// DetachRolePolicy detaches a policy from a role.
func (s *MemoryStorage) DetachRolePolicy(_ context.Context, roleName, policyArn string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	_, role, err := s.modifiableRoleLocked(roleName)
	if err != nil {
		return err
	}

	return s.detachLocked(&role.AttachedPolicies, policyArn, noSuchPolicy(policyArn), &Error{
		Code:    errNoSuchEntity,
		Message: fmt.Sprintf("Policy %s is not attached to role %s.", policyArn, roleName),
	})
}

// CreateAccessKey creates a new access key for a user.
func (s *MemoryStorage) CreateAccessKey(_ context.Context, userName string) (*AccessKey, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	key, _, err := s.userLocked(userName)
	if err != nil {
		return nil, err
	}

	if len(s.AccessKeys[key]) >= 2 {
		return nil, &Error{
			Code:    errLimitExceeded,
			Message: "Cannot exceed quota for AccessKeysPerUser: 2",
		}
	}

	accessKey := &AccessKey{
		AccessKeyID:     generateAccessKeyID(),
		SecretAccessKey: generateSecretAccessKey(),
		Status:          accessKeyActive,
		UserName:        key,
		CreateDate:      time.Now().UTC(),
	}

	s.AccessKeys[key][accessKey.AccessKeyID] = accessKey

	s.saveLocked()

	out := *accessKey

	return &out, nil
}

// DeleteAccessKey deletes an access key.
func (s *MemoryStorage) DeleteAccessKey(_ context.Context, userName, accessKeyID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	key, _, err := s.userLocked(userName)
	if err != nil {
		return err
	}

	if _, exists := s.AccessKeys[key][accessKeyID]; !exists {
		return noSuchAccessKey(accessKeyID)
	}

	delete(s.AccessKeys[key], accessKeyID)

	s.saveLocked()

	return nil
}

// ListAccessKeys returns every access key of a user in access key ID order. The
// caller pages the result, so the item limit is not applied here.
func (s *MemoryStorage) ListAccessKeys(_ context.Context, userName string, _ int) ([]AccessKeyMetadata, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	owner, _, err := s.userLocked(userName)
	if err != nil {
		return nil, err
	}

	keys := make([]AccessKeyMetadata, 0)

	for _, key := range s.AccessKeys[owner] {
		keys = append(keys, AccessKeyMetadata{
			AccessKeyID: key.AccessKeyID,
			Status:      key.Status,
			UserName:    key.UserName,
			CreateDate:  key.CreateDate,
		})
	}

	slices.SortFunc(keys, func(a, b AccessKeyMetadata) int { return strings.Compare(a.AccessKeyID, b.AccessKeyID) })

	return keys, nil
}

// generateID generates a unique ID with a prefix.
func generateID(prefix string) string {
	return prefix + strings.ToUpper(strings.ReplaceAll(uuid.New().String(), "-", "")[:17])
}

// generateAccessKeyID generates an AWS-style access key ID.
func generateAccessKeyID() string {
	b := make([]byte, 10)
	_, _ = rand.Read(b)

	return "AKIA" + strings.ToUpper(hex.EncodeToString(b))[:16]
}

// generateSecretAccessKey generates an AWS-style secret access key.
func generateSecretAccessKey() string {
	b := make([]byte, 30)
	_, _ = rand.Read(b)

	return hex.EncodeToString(b)[:40]
}

// PutRolePolicy upserts an inline policy on a role.
func (s *MemoryStorage) PutRolePolicy(_ context.Context, roleName, policyName, policyDocument string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	_, role, err := s.modifiableRoleLocked(roleName)
	if err != nil {
		return err
	}

	if err := checkInlinePolicyQuota(inlinePolicyRole, roleName, maxRoleInlinePolicySize, role.InlinePolicies, policyName, policyDocument); err != nil {
		return err
	}

	if role.InlinePolicies == nil {
		role.InlinePolicies = make(map[string]string)
	}

	role.InlinePolicies[policyName] = policyDocument

	s.saveLocked()

	return nil
}

// GetRolePolicy returns the document for an inline policy on a role.
func (s *MemoryStorage) GetRolePolicy(_ context.Context, roleName, policyName string) (string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	_, role, err := s.roleLocked(roleName)
	if err != nil {
		return "", err
	}

	doc, ok := role.InlinePolicies[policyName]
	if !ok {
		return "", &Error{
			Code:    errNoSuchEntity,
			Message: fmt.Sprintf("The role policy with name %s cannot be found.", policyName),
		}
	}

	return doc, nil
}

// DeleteRolePolicy removes an inline policy from a role.
func (s *MemoryStorage) DeleteRolePolicy(_ context.Context, roleName, policyName string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	_, role, err := s.modifiableRoleLocked(roleName)
	if err != nil {
		return err
	}

	if _, ok := role.InlinePolicies[policyName]; !ok {
		return &Error{
			Code:    errNoSuchEntity,
			Message: fmt.Sprintf("The role policy with name %s cannot be found.", policyName),
		}
	}

	delete(role.InlinePolicies, policyName)

	s.saveLocked()

	return nil
}

// ListRolePolicies returns the names of inline policies attached to a role.
func (s *MemoryStorage) ListRolePolicies(_ context.Context, roleName string) ([]string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	_, role, err := s.roleLocked(roleName)
	if err != nil {
		return nil, err
	}

	names := make([]string, 0, len(role.InlinePolicies))
	for name := range role.InlinePolicies {
		names = append(names, name)
	}

	sort.Strings(names)

	return names, nil
}

// ListAttachedRolePolicies returns managed policies attached to a role in ARN
// order.
func (s *MemoryStorage) ListAttachedRolePolicies(_ context.Context, roleName string) ([]AttachedPolicy, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	_, role, err := s.roleLocked(roleName)
	if err != nil {
		return nil, err
	}

	out := make([]AttachedPolicy, len(role.AttachedPolicies))
	copy(out, role.AttachedPolicies)
	slices.SortFunc(out, func(a, b AttachedPolicy) int { return strings.Compare(a.PolicyArn, b.PolicyArn) })

	return out, nil
}

// CreateOIDCProvider stores a new OpenID Connect provider.
// The provider ARN is derived from the URL by stripping the scheme, matching
// the AWS IAM convention: arn:aws:iam::<account>:oidc-provider/<host>/<path>.
func (s *MemoryStorage) CreateOIDCProvider(_ context.Context, url string, clientIDs, thumbprints []string, tags ...Tag) (*OIDCProvider, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	host := stripScheme(url)
	arn := fmt.Sprintf("arn:aws:iam::%s:oidc-provider/%s", s.accountID, host)

	if _, exists := s.OIDCProviders[arn]; exists {
		return nil, &Error{
			Code:    errEntityAlreadyExists,
			Message: fmt.Sprintf("OpenID Connect provider %s already exists.", arn),
		}
	}

	provider := &OIDCProvider{
		Arn:            arn,
		URL:            url,
		ClientIDList:   append([]string(nil), clientIDs...),
		ThumbprintList: append([]string(nil), thumbprints...),
		CreateDate:     time.Now().UTC(),
		Tags:           slices.Clone(tags),
	}
	s.OIDCProviders[arn] = provider

	s.saveLocked()

	return copyOIDCProvider(provider), nil
}

// GetOIDCProvider returns the provider with the given ARN.
func (s *MemoryStorage) GetOIDCProvider(_ context.Context, arn string) (*OIDCProvider, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	provider, ok := s.OIDCProviders[arn]
	if !ok {
		return nil, noSuchProvider(arn)
	}

	return copyOIDCProvider(provider), nil
}

// DeleteOIDCProvider removes a provider by ARN.
func (s *MemoryStorage) DeleteOIDCProvider(_ context.Context, arn string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, ok := s.OIDCProviders[arn]; !ok {
		return noSuchProvider(arn)
	}

	delete(s.OIDCProviders, arn)

	s.saveLocked()

	return nil
}

// ListOIDCProviders returns all provider ARNs.
func (s *MemoryStorage) ListOIDCProviders(_ context.Context) ([]string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	arns := make([]string, 0, len(s.OIDCProviders))
	for arn := range s.OIDCProviders {
		arns = append(arns, arn)
	}

	sort.Strings(arns)

	return arns, nil
}

// UpdateOIDCProviderThumbprint replaces the thumbprint list of a provider.
func (s *MemoryStorage) UpdateOIDCProviderThumbprint(_ context.Context, arn string, thumbprints []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	provider, ok := s.OIDCProviders[arn]
	if !ok {
		return noSuchProvider(arn)
	}

	provider.ThumbprintList = append([]string(nil), thumbprints...)

	s.saveLocked()

	return nil
}

func noSuchProvider(arn string) *Error {
	return &Error{Code: errNoSuchEntity, Message: fmt.Sprintf("OpenID Connect provider %s does not exist.", arn)}
}

func stripScheme(url string) string {
	for _, prefix := range []string{"https://", "http://"} {
		if rest, ok := strings.CutPrefix(url, prefix); ok {
			return rest
		}
	}

	return url
}

// CreateInstanceProfile creates a new instance profile.
func (s *MemoryStorage) CreateInstanceProfile(_ context.Context, name, path string, tags ...Tag) (*InstanceProfile, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, _, exists := findName(s.InstanceProfiles, name); exists {
		return nil, &Error{
			Code:    errEntityAlreadyExists,
			Message: fmt.Sprintf("Instance profile with name %s already exists.", name),
		}
	}

	if path == "" {
		path = defaultPath
	}

	profile := &InstanceProfile{
		InstanceProfileName: name,
		InstanceProfileID:   generateID("AIPA"),
		Arn:                 fmt.Sprintf("arn:aws:iam::%s:instance-profile%s%s", s.accountID, path, name),
		Path:                path,
		CreateDate:          time.Now().UTC(),
		Tags:                slices.Clone(tags),
	}
	s.InstanceProfiles[name] = profile

	s.saveLocked()

	return s.profileViewLocked(profile), nil
}

// DeleteInstanceProfile removes an instance profile by name.
func (s *MemoryStorage) DeleteInstanceProfile(_ context.Context, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	key, profile, err := s.profileLocked(name)
	if err != nil {
		return err
	}

	if len(profile.Roles) > 0 {
		return &Error{Code: errDeleteConflict, Message: fmt.Sprintf("Cannot delete instance profile %s; remove roles first.", name)}
	}

	delete(s.InstanceProfiles, key)

	s.saveLocked()

	return nil
}

// GetInstanceProfile returns the instance profile by name.
func (s *MemoryStorage) GetInstanceProfile(_ context.Context, name string) (*InstanceProfile, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	_, profile, err := s.profileLocked(name)
	if err != nil {
		return nil, err
	}

	return s.profileViewLocked(profile), nil
}

// ListInstanceProfiles returns all instance profiles in name order, optionally
// filtered by path prefix.
func (s *MemoryStorage) ListInstanceProfiles(_ context.Context, pathPrefix string, _ int) ([]InstanceProfile, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	out := make([]InstanceProfile, 0, len(s.InstanceProfiles))

	for _, name := range slices.Sorted(maps.Keys(s.InstanceProfiles)) {
		p := s.InstanceProfiles[name]
		if pathPrefix != "" && !strings.HasPrefix(p.Path, pathPrefix) {
			continue
		}

		out = append(out, *s.profileViewLocked(p))
	}

	return out, nil
}

// ListInstanceProfilesForRoleReal returns all profiles that contain the role.
// (Suffix Real to avoid collision with the existing stub method that returns
// an empty list — the stub is kept for backward-compat with the original PR.)
func (s *MemoryStorage) ListInstanceProfilesForRoleReal(_ context.Context, roleName string) ([]InstanceProfile, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	key, _, err := s.roleLocked(roleName)
	if err != nil {
		return nil, err
	}

	out := make([]InstanceProfile, 0)

	for _, name := range slices.Sorted(maps.Keys(s.InstanceProfiles)) {
		p := s.InstanceProfiles[name]

		if slices.ContainsFunc(p.Roles, func(r Role) bool { return r.RoleName == key }) {
			out = append(out, *s.profileViewLocked(p))
		}
	}

	return out, nil
}

// AddRoleToInstanceProfile attaches a role to a profile.
func (s *MemoryStorage) AddRoleToInstanceProfile(_ context.Context, profileName, roleName string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	_, profile, err := s.profileLocked(profileName)
	if err != nil {
		return err
	}

	if len(profile.Roles) > 0 {
		return &Error{Code: errLimitExceeded, Message: fmt.Sprintf("Instance profile %s already has a role attached.", profileName)}
	}

	key, _, err := s.roleLocked(roleName)
	if err != nil {
		return err
	}

	// Only the name is kept: the role is read when the profile is.
	profile.Roles = append(profile.Roles, Role{RoleName: key})

	s.saveLocked()

	return nil
}

// RemoveRoleFromInstanceProfile detaches a role from a profile.
func (s *MemoryStorage) RemoveRoleFromInstanceProfile(_ context.Context, profileName, roleName string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	_, profile, err := s.profileLocked(profileName)
	if err != nil {
		return err
	}

	for i := range profile.Roles {
		if strings.EqualFold(profile.Roles[i].RoleName, roleName) {
			profile.Roles = append(profile.Roles[:i], profile.Roles[i+1:]...)

			s.saveLocked()

			return nil
		}
	}

	return &Error{Code: errNoSuchEntity, Message: fmt.Sprintf("Role %s is not attached to instance profile %s.", roleName, profileName)}
}
