package iam

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/google/uuid"
)

// Error codes.
const (
	errInvalidParameter = "InvalidParameterValue"
	errInternalError    = "InternalError"
	errInvalidAction    = "InvalidAction"
)

// iamNamespace is the XML namespace of every IAM response.
const iamNamespace = "https://iam.amazonaws.com/doc/2010-05-08/"

// CreateUser handles the CreateUser action.
func (s *Service) CreateUser(w http.ResponseWriter, r *http.Request) {
	userName := getFormValue(r, "UserName")
	if userName == "" {
		writeIAMError(w, errInvalidParameter, "UserName is required", http.StatusBadRequest)

		return
	}

	req := &CreateUserRequest{
		UserName:            userName,
		Path:                getFormValue(r, "Path"),
		Tags:                parseTags(r),
		PermissionsBoundary: getFormValue(r, "PermissionsBoundary"),
	}

	if !checkParams(w,
		validateNameMax("UserName", userName, maxUserNameLength),
		validatePath("Path", req.Path),
		validateOptionalTags(req.Tags),
		validateOptionalArn("PermissionsBoundary", req.PermissionsBoundary),
	) {
		return
	}

	user, err := s.storage.CreateUser(r.Context(), req)
	if err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, CreateUserResponse{
		CreateUserResult: CreateUserResult{User: *user},
		ResponseMetadata: ResponseMetadata{RequestID: uuid.New().String()},
	})
}

// DeleteUser handles the DeleteUser action.
func (s *Service) DeleteUser(w http.ResponseWriter, r *http.Request) {
	userName := getFormValue(r, "UserName")
	if userName == "" {
		writeIAMError(w, errInvalidParameter, "UserName is required", http.StatusBadRequest)

		return
	}

	if err := s.storage.DeleteUser(r.Context(), userName); err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, DeleteUserResponse{
		ResponseMetadata: ResponseMetadata{RequestID: uuid.New().String()},
	})
}

// GetUser handles the GetUser action.
func (s *Service) GetUser(w http.ResponseWriter, r *http.Request) {
	userName, nameErr := s.requestUserName(r)
	if !checkParams(w, nameErr) {
		return
	}

	user, err := s.storage.GetUser(r.Context(), userName)
	if err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, GetUserResponse{
		GetUserResult:    GetUserResult{User: *user},
		ResponseMetadata: ResponseMetadata{RequestID: uuid.New().String()},
	})
}

// ListUsers handles the ListUsers action.
func (s *Service) ListUsers(w http.ResponseWriter, r *http.Request) {
	pathPrefix := getFormValue(r, "PathPrefix")
	if !checkParams(w, validatePathPrefix(pathPrefix)) {
		return
	}

	users, err := s.storage.ListUsers(r.Context(), pathPrefix, 0)
	if err != nil {
		handleIAMError(w, err)

		return
	}

	users, info, ok := pageList(w, r, users, func(u User) string { return u.UserName }, usersScope)
	if !ok {
		return
	}

	// IAM listings leave tags and boundaries out; GetUser answers them.
	for i := range users {
		users[i].Tags, users[i].PermissionsBoundary = nil, nil
	}

	writeIAMXMLResponse(w, ListUsersResponse{
		ListUsersResult:  ListUsersResult{Users: users, IsTruncated: info.IsTruncated, Marker: info.Marker},
		ResponseMetadata: ResponseMetadata{RequestID: uuid.New().String()},
	})
}

// CreateRole handles the CreateRole action.
func (s *Service) CreateRole(w http.ResponseWriter, r *http.Request) {
	roleName := getFormValue(r, "RoleName")
	if roleName == "" {
		writeIAMError(w, errInvalidParameter, "RoleName is required", http.StatusBadRequest)

		return
	}

	assumeRolePolicy := getFormValue(r, "AssumeRolePolicyDocument")
	if assumeRolePolicy == "" {
		writeIAMError(w, errInvalidParameter, "AssumeRolePolicyDocument is required", http.StatusBadRequest)

		return
	}

	req := &CreateRoleRequest{
		RoleName:                 roleName,
		AssumeRolePolicyDocument: assumeRolePolicy,
		Path:                     getFormValue(r, "Path"),
		Description:              getFormValue(r, "Description"),
		Tags:                     parseTags(r),
		PermissionsBoundary:      getFormValue(r, "PermissionsBoundary"),
	}
	duration, durationErr := parseSessionDuration(r)

	if !checkParams(w,
		validateOptionalArn("PermissionsBoundary", req.PermissionsBoundary),
		validateNameMax("RoleName", roleName, maxRoleNameLength),
		validatePath("Path", req.Path),
		validateDescription(req.Description),
		durationErr,
		validateOptionalTags(req.Tags),
		validateTrustPolicy(assumeRolePolicy),
	) {
		return
	}

	if duration != nil {
		req.MaxSessionDuration = *duration
	}

	role, err := s.storage.CreateRole(r.Context(), req)
	if err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, CreateRoleResponse{
		CreateRoleResult: CreateRoleResult{Role: encodeRole(role)},
		ResponseMetadata: ResponseMetadata{RequestID: uuid.New().String()},
	})
}

// UpdateRoleDescription handles the UpdateRoleDescription action, which
// answers with the role. An empty Description clears it.
func (s *Service) UpdateRoleDescription(w http.ResponseWriter, r *http.Request) {
	roleName, description := getFormValue(r, "RoleName"), getFormValue(r, "Description")

	var presentErr *Error
	if !hasFormValue(r, "Description") {
		presentErr = missingParam("Description")
	}

	if !checkParams(w, validateNameMax("RoleName", roleName, maxRoleNameLength), presentErr, validateDescription(description)) {
		return
	}

	if err := s.storage.UpdateRole(r.Context(), roleName, &description, nil); err != nil {
		handleIAMError(w, err)

		return
	}

	role, err := s.storage.GetRole(r.Context(), roleName)
	if err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, UpdateRoleDescriptionResponse{
		UpdateRoleDescriptionResult: CreateRoleResult{Role: encodeRole(role)},
		ResponseMetadata:            newMetadata(),
	})
}

// UpdateRole handles the UpdateRole action. terraform aws_iam_role
// and alchemy's Role both call this on every apply after GetRole;
// without it those resources fail on second-and-later runs.
//
// AWS treats Description and MaxSessionDuration as optional — present
// fields update, missing fields preserve current state. We honour
// that with nil-pointer semantics on the storage layer.
func (s *Service) UpdateRole(w http.ResponseWriter, r *http.Request) {
	roleName := getFormValue(r, "RoleName")
	if roleName == "" {
		writeIAMError(w, errInvalidParameter, "RoleName is required", http.StatusBadRequest)

		return
	}

	var description *string

	if r.PostFormValue("Description") != "" || r.URL.Query().Get("Description") != "" {
		v := getFormValue(r, "Description")
		description = &v
	}

	maxSession, durationErr := parseSessionDuration(r)
	if !checkParams(w, durationErr, validateDescription(getFormValue(r, "Description"))) {
		return
	}

	if err := s.storage.UpdateRole(r.Context(), roleName, description, maxSession); err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, UpdateRoleResponse{
		ResponseMetadata: ResponseMetadata{RequestID: uuid.New().String()},
	})
}

// TagRole handles the TagRole action. terraform / pulumi /
// alchemy all use this to add `Name` / `alchemy_stage` /
// resource tracking tags after role creation.
func (s *Service) TagRole(w http.ResponseWriter, r *http.Request) {
	roleName, tags := getFormValue(r, "RoleName"), parseTags(r)
	if !checkParams(w, validateNameMax("RoleName", roleName, maxRoleNameLength), validateTags(tags)) {
		return
	}

	if err := s.storage.TagRole(r.Context(), roleName, tags); err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, TagRoleResponse{
		ResponseMetadata: ResponseMetadata{RequestID: uuid.New().String()},
	})
}

// UpdateAssumeRolePolicy handles the UpdateAssumeRolePolicy action.
// PolicyDocument is required and replaces the role's trust policy
// verbatim — same semantics PutRolePolicy has for inline policies.
func (s *Service) UpdateAssumeRolePolicy(w http.ResponseWriter, r *http.Request) {
	roleName := getFormValue(r, "RoleName")
	if roleName == "" {
		writeIAMError(w, errInvalidParameter, "RoleName is required", http.StatusBadRequest)

		return
	}

	policyDocument := getFormValue(r, "PolicyDocument")
	if policyDocument == "" {
		writeIAMError(w, errInvalidParameter, "PolicyDocument is required", http.StatusBadRequest)

		return
	}

	if !checkParams(w, validateTrustPolicy(policyDocument)) {
		return
	}

	if err := s.storage.UpdateAssumeRolePolicy(r.Context(), roleName, policyDocument); err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, UpdateAssumeRolePolicyResponse{
		ResponseMetadata: ResponseMetadata{RequestID: uuid.New().String()},
	})
}

// DeleteRole handles the DeleteRole action.
func (s *Service) DeleteRole(w http.ResponseWriter, r *http.Request) {
	roleName := getFormValue(r, "RoleName")
	if roleName == "" {
		writeIAMError(w, errInvalidParameter, "RoleName is required", http.StatusBadRequest)

		return
	}

	if err := s.storage.DeleteRole(r.Context(), roleName); err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, DeleteRoleResponse{
		ResponseMetadata: ResponseMetadata{RequestID: uuid.New().String()},
	})
}

// GetRole handles the GetRole action.
func (s *Service) GetRole(w http.ResponseWriter, r *http.Request) {
	roleName := getFormValue(r, "RoleName")
	if roleName == "" {
		writeIAMError(w, errInvalidParameter, "RoleName is required", http.StatusBadRequest)

		return
	}

	role, err := s.storage.GetRole(r.Context(), roleName)
	if err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, GetRoleResponse{
		GetRoleResult:    GetRoleResult{Role: encodeRole(role)},
		ResponseMetadata: ResponseMetadata{RequestID: uuid.New().String()},
	})
}

// ListRoles handles the ListRoles action.
func (s *Service) ListRoles(w http.ResponseWriter, r *http.Request) {
	pathPrefix := getFormValue(r, "PathPrefix")
	if !checkParams(w, validatePathPrefix(pathPrefix)) {
		return
	}

	roles, err := s.storage.ListRoles(r.Context(), pathPrefix, 0)
	if err != nil {
		handleIAMError(w, err)

		return
	}

	roles, info, ok := pageList(w, r, roles, func(role Role) string { return role.RoleName }, rolesScope)
	if !ok {
		return
	}

	for i := range roles {
		roles[i].Tags, roles[i].PermissionsBoundary = nil, nil
	}

	writeIAMXMLResponse(w, ListRolesResponse{
		ListRolesResult:  ListRolesResult{Roles: encodeRoles(roles), IsTruncated: info.IsTruncated, Marker: info.Marker},
		ResponseMetadata: ResponseMetadata{RequestID: uuid.New().String()},
	})
}

// CreatePolicy handles the CreatePolicy action.
func (s *Service) CreatePolicy(w http.ResponseWriter, r *http.Request) {
	policyName := getFormValue(r, "PolicyName")
	if policyName == "" {
		writeIAMError(w, errInvalidParameter, "PolicyName is required", http.StatusBadRequest)

		return
	}

	policyDocument := getFormValue(r, "PolicyDocument")
	if policyDocument == "" {
		writeIAMError(w, errInvalidParameter, "PolicyDocument is required", http.StatusBadRequest)

		return
	}

	req := &CreatePolicyRequest{
		PolicyName:     policyName,
		PolicyDocument: policyDocument,
		Path:           getFormValue(r, "Path"),
		Description:    getFormValue(r, "Description"),
		Tags:           parseTags(r),
	}

	if !checkParams(w,
		validateName("PolicyName", policyName),
		validatePath("Path", req.Path),
		validateDescription(req.Description),
		validateOptionalTags(req.Tags),
		validateManagedPolicy(policyDocument),
	) {
		return
	}

	policy, err := s.storage.CreatePolicy(r.Context(), req)
	if err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, CreatePolicyResponse{
		CreatePolicyResult: CreatePolicyResult{Policy: *policy},
		ResponseMetadata:   ResponseMetadata{RequestID: uuid.New().String()},
	})
}

// DeletePolicy handles the DeletePolicy action.
func (s *Service) DeletePolicy(w http.ResponseWriter, r *http.Request) {
	policyArn := getFormValue(r, "PolicyArn")
	if policyArn == "" {
		writeIAMError(w, errInvalidParameter, "PolicyArn is required", http.StatusBadRequest)

		return
	}

	if err := s.storage.DeletePolicy(r.Context(), policyArn); err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, DeletePolicyResponse{
		ResponseMetadata: ResponseMetadata{RequestID: uuid.New().String()},
	})
}

// GetPolicy handles the GetPolicy action.
func (s *Service) GetPolicy(w http.ResponseWriter, r *http.Request) {
	policyArn := getFormValue(r, "PolicyArn")
	if policyArn == "" {
		writeIAMError(w, errInvalidParameter, "PolicyArn is required", http.StatusBadRequest)

		return
	}

	policy, err := s.storage.GetPolicy(r.Context(), policyArn)
	if err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, GetPolicyResponse{
		GetPolicyResult:  GetPolicyResult{Policy: *policy},
		ResponseMetadata: ResponseMetadata{RequestID: uuid.New().String()},
	})
}

// ListPolicies handles the ListPolicies action.
func (s *Service) ListPolicies(w http.ResponseWriter, r *http.Request) {
	pathPrefix := getFormValue(r, "PathPrefix")
	onlyAttached := getFormValue(r, "OnlyAttached") == formTrue

	if !checkParams(w, validatePathPrefix(pathPrefix)) {
		return
	}

	policies, err := s.storage.ListPolicies(r.Context(), pathPrefix, 0, onlyAttached)
	if err != nil {
		handleIAMError(w, err)

		return
	}

	switch scope := getFormValue(r, "Scope"); scope {
	case "", "All", "Local":
	case "AWS":
		// kumo holds no AWS managed policies.
		policies = []Policy{}
	default:
		handleIAMError(w, validationFailure("Scope", scope, "Member must satisfy enum value set: [All, AWS, Local]"))

		return
	}

	policies, info, ok := pageList(w, r, policies, func(p Policy) string { return p.Arn }, policiesScope)
	if !ok {
		return
	}

	// GetPolicy alone answers the description and the tags of a policy.
	for i := range policies {
		policies[i].Description, policies[i].Tags = "", nil
	}

	writeIAMXMLResponse(w, ListPoliciesResponse{
		ListPoliciesResult: ListPoliciesResult{Policies: policies, IsTruncated: info.IsTruncated, Marker: info.Marker},
		ResponseMetadata:   ResponseMetadata{RequestID: uuid.New().String()},
	})
}

// AttachUserPolicy handles the AttachUserPolicy action.
func (s *Service) AttachUserPolicy(w http.ResponseWriter, r *http.Request) {
	userName := getFormValue(r, "UserName")
	if userName == "" {
		writeIAMError(w, errInvalidParameter, "UserName is required", http.StatusBadRequest)

		return
	}

	policyArn := getFormValue(r, "PolicyArn")
	if policyArn == "" {
		writeIAMError(w, errInvalidParameter, "PolicyArn is required", http.StatusBadRequest)

		return
	}

	if err := s.storage.AttachUserPolicy(r.Context(), userName, policyArn); err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, AttachUserPolicyResponse{
		ResponseMetadata: ResponseMetadata{RequestID: uuid.New().String()},
	})
}

// DetachUserPolicy handles the DetachUserPolicy action.
func (s *Service) DetachUserPolicy(w http.ResponseWriter, r *http.Request) {
	userName := getFormValue(r, "UserName")
	if userName == "" {
		writeIAMError(w, errInvalidParameter, "UserName is required", http.StatusBadRequest)

		return
	}

	policyArn := getFormValue(r, "PolicyArn")
	if policyArn == "" {
		writeIAMError(w, errInvalidParameter, "PolicyArn is required", http.StatusBadRequest)

		return
	}

	if err := s.storage.DetachUserPolicy(r.Context(), userName, policyArn); err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, DetachUserPolicyResponse{
		ResponseMetadata: ResponseMetadata{RequestID: uuid.New().String()},
	})
}

// AttachRolePolicy handles the AttachRolePolicy action.
func (s *Service) AttachRolePolicy(w http.ResponseWriter, r *http.Request) {
	roleName := getFormValue(r, "RoleName")
	if roleName == "" {
		writeIAMError(w, errInvalidParameter, "RoleName is required", http.StatusBadRequest)

		return
	}

	policyArn := getFormValue(r, "PolicyArn")
	if policyArn == "" {
		writeIAMError(w, errInvalidParameter, "PolicyArn is required", http.StatusBadRequest)

		return
	}

	if err := s.storage.AttachRolePolicy(r.Context(), roleName, policyArn); err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, AttachRolePolicyResponse{
		ResponseMetadata: ResponseMetadata{RequestID: uuid.New().String()},
	})
}

// DetachRolePolicy handles the DetachRolePolicy action.
func (s *Service) DetachRolePolicy(w http.ResponseWriter, r *http.Request) {
	roleName := getFormValue(r, "RoleName")
	if roleName == "" {
		writeIAMError(w, errInvalidParameter, "RoleName is required", http.StatusBadRequest)

		return
	}

	policyArn := getFormValue(r, "PolicyArn")
	if policyArn == "" {
		writeIAMError(w, errInvalidParameter, "PolicyArn is required", http.StatusBadRequest)

		return
	}

	if err := s.storage.DetachRolePolicy(r.Context(), roleName, policyArn); err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, DetachRolePolicyResponse{
		ResponseMetadata: ResponseMetadata{RequestID: uuid.New().String()},
	})
}

// CreateAccessKey handles the CreateAccessKey action.
func (s *Service) CreateAccessKey(w http.ResponseWriter, r *http.Request) {
	userName, nameErr := s.requestUserName(r)
	if !checkParams(w, nameErr) {
		return
	}

	accessKey, err := s.storage.CreateAccessKey(r.Context(), userName)
	if err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, CreateAccessKeyResponse{
		CreateAccessKeyResult: CreateAccessKeyResult{AccessKey: *accessKey},
		ResponseMetadata:      ResponseMetadata{RequestID: uuid.New().String()},
	})
}

// DeleteAccessKey handles the DeleteAccessKey action.
func (s *Service) DeleteAccessKey(w http.ResponseWriter, r *http.Request) {
	userName, nameErr := s.requestUserName(r)
	if !checkParams(w, nameErr) {
		return
	}

	accessKeyID := getFormValue(r, "AccessKeyId")
	if accessKeyID == "" {
		writeIAMError(w, errInvalidParameter, "AccessKeyId is required", http.StatusBadRequest)

		return
	}

	if err := s.storage.DeleteAccessKey(r.Context(), userName, accessKeyID); err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, DeleteAccessKeyResponse{
		ResponseMetadata: ResponseMetadata{RequestID: uuid.New().String()},
	})
}

// ListAccessKeys handles the ListAccessKeys action.
func (s *Service) ListAccessKeys(w http.ResponseWriter, r *http.Request) {
	userName, nameErr := s.requestUserName(r)
	if !checkParams(w, nameErr) || !checkPageRequest(w, r) {
		return
	}

	keys, err := s.storage.ListAccessKeys(r.Context(), userName, 0)
	if err != nil {
		handleIAMError(w, err)

		return
	}

	keys, info, ok := pageList(w, r, keys, func(k AccessKeyMetadata) string { return k.AccessKeyID }, accessKeysScope+strings.ToLower(userName))
	if !ok {
		return
	}

	writeIAMXMLResponse(w, ListAccessKeysResponse{
		ListAccessKeysResult: ListAccessKeysResult{AccessKeyMetadata: keys, IsTruncated: info.IsTruncated, Marker: info.Marker},
		ResponseMetadata:     ResponseMetadata{RequestID: uuid.New().String()},
	})
}

// ListInstanceProfilesForRole returns the profiles attached to a role.
func (s *Service) ListInstanceProfilesForRole(w http.ResponseWriter, r *http.Request) {
	roleName := getFormValue(r, "RoleName")
	if roleName == "" {
		writeIAMError(w, errInvalidParameter, "RoleName is required", http.StatusBadRequest)

		return
	}

	if !checkPageRequest(w, r) {
		return
	}

	profiles, err := s.storage.ListInstanceProfilesForRoleReal(r.Context(), roleName)
	if err != nil {
		handleIAMError(w, err)

		return
	}

	profiles, info, ok := pageInstanceProfiles(w, r, profiles, roleInstanceProfilesScope+strings.ToLower(roleName))
	if !ok {
		return
	}

	writeIAMXMLResponse(w, ListInstanceProfilesForRoleResponse{
		ListInstanceProfilesForRoleResult: ListInstanceProfilesForRoleResult{
			InstanceProfiles: encodeInstanceProfiles(profiles),
			IsTruncated:      info.IsTruncated,
			Marker:           info.Marker,
		},
		ResponseMetadata: ResponseMetadata{RequestID: uuid.New().String()},
	})
}

// CreateInstanceProfile handles the CreateInstanceProfile action.
func (s *Service) CreateInstanceProfile(w http.ResponseWriter, r *http.Request) {
	name := getFormValue(r, "InstanceProfileName")
	if name == "" {
		writeIAMError(w, errInvalidParameter, "InstanceProfileName is required", http.StatusBadRequest)

		return
	}

	path, tags := getFormValue(r, "Path"), parseTags(r)
	if !checkParams(w, validateName("InstanceProfileName", name), validatePath("Path", path), validateOptionalTags(tags)) {
		return
	}

	profile, err := s.storage.CreateInstanceProfile(r.Context(), name, path, tags...)
	if err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, CreateInstanceProfileResponse{
		CreateInstanceProfileResult: CreateInstanceProfileResult{InstanceProfile: encodeInstanceProfile(profile)},
		ResponseMetadata:            ResponseMetadata{RequestID: uuid.New().String()},
	})
}

// DeleteInstanceProfile handles the DeleteInstanceProfile action.
func (s *Service) DeleteInstanceProfile(w http.ResponseWriter, r *http.Request) {
	name := getFormValue(r, "InstanceProfileName")
	if name == "" {
		writeIAMError(w, errInvalidParameter, "InstanceProfileName is required", http.StatusBadRequest)

		return
	}

	if err := s.storage.DeleteInstanceProfile(r.Context(), name); err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, DeleteInstanceProfileResponse{
		ResponseMetadata: ResponseMetadata{RequestID: uuid.New().String()},
	})
}

// GetInstanceProfile handles the GetInstanceProfile action.
func (s *Service) GetInstanceProfile(w http.ResponseWriter, r *http.Request) {
	name := getFormValue(r, "InstanceProfileName")
	if name == "" {
		writeIAMError(w, errInvalidParameter, "InstanceProfileName is required", http.StatusBadRequest)

		return
	}

	profile, err := s.storage.GetInstanceProfile(r.Context(), name)
	if err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, GetInstanceProfileResponse{
		GetInstanceProfileResult: GetInstanceProfileResult{InstanceProfile: encodeInstanceProfile(profile)},
		ResponseMetadata:         ResponseMetadata{RequestID: uuid.New().String()},
	})
}

// ListInstanceProfiles handles the ListInstanceProfiles action.
func (s *Service) ListInstanceProfiles(w http.ResponseWriter, r *http.Request) {
	pathPrefix := getFormValue(r, "PathPrefix")
	if !checkParams(w, validatePathPrefix(pathPrefix)) {
		return
	}

	profiles, err := s.storage.ListInstanceProfiles(r.Context(), pathPrefix, 0)
	if err != nil {
		handleIAMError(w, err)

		return
	}

	profiles, info, ok := pageInstanceProfiles(w, r, profiles, instanceProfilesScope)
	if !ok {
		return
	}

	writeIAMXMLResponse(w, ListInstanceProfilesResponse{
		ListInstanceProfilesResult: ListInstanceProfilesResult{
			InstanceProfiles: encodeInstanceProfiles(profiles),
			IsTruncated:      info.IsTruncated,
			Marker:           info.Marker,
		},
		ResponseMetadata: ResponseMetadata{RequestID: uuid.New().String()},
	})
}

// pageInstanceProfiles pages profiles by name, as pageList does.
func pageInstanceProfiles(w http.ResponseWriter, r *http.Request, profiles []InstanceProfile, scope string) ([]InstanceProfile, PageInfo, bool) {
	return pageList(w, r, profiles, func(p InstanceProfile) string { return p.InstanceProfileName }, scope)
}

// AddRoleToInstanceProfile handles the AddRoleToInstanceProfile action.
func (s *Service) AddRoleToInstanceProfile(w http.ResponseWriter, r *http.Request) {
	profileName := getFormValue(r, "InstanceProfileName")
	roleName := getFormValue(r, "RoleName")

	if profileName == "" || roleName == "" {
		writeIAMError(w, errInvalidParameter, "InstanceProfileName and RoleName are required", http.StatusBadRequest)

		return
	}

	if err := s.storage.AddRoleToInstanceProfile(r.Context(), profileName, roleName); err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, AddRoleToInstanceProfileResponse{
		ResponseMetadata: ResponseMetadata{RequestID: uuid.New().String()},
	})
}

// RemoveRoleFromInstanceProfile handles the RemoveRoleFromInstanceProfile action.
func (s *Service) RemoveRoleFromInstanceProfile(w http.ResponseWriter, r *http.Request) {
	profileName := getFormValue(r, "InstanceProfileName")
	roleName := getFormValue(r, "RoleName")

	if profileName == "" || roleName == "" {
		writeIAMError(w, errInvalidParameter, "InstanceProfileName and RoleName are required", http.StatusBadRequest)

		return
	}

	if err := s.storage.RemoveRoleFromInstanceProfile(r.Context(), profileName, roleName); err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, RemoveRoleFromInstanceProfileResponse{
		ResponseMetadata: ResponseMetadata{RequestID: uuid.New().String()},
	})
}

// PutRolePolicy handles the PutRolePolicy action.
func (s *Service) PutRolePolicy(w http.ResponseWriter, r *http.Request) {
	roleName := getFormValue(r, "RoleName")
	policyName := getFormValue(r, "PolicyName")
	policyDoc := getFormValue(r, "PolicyDocument")

	switch {
	case roleName == "":
		writeIAMError(w, errInvalidParameter, "RoleName is required", http.StatusBadRequest)

		return
	case policyName == "":
		writeIAMError(w, errInvalidParameter, "PolicyName is required", http.StatusBadRequest)

		return
	case policyDoc == "":
		writeIAMError(w, errInvalidParameter, "PolicyDocument is required", http.StatusBadRequest)

		return
	}

	if !checkParams(w, validateName("PolicyName", policyName), validatePolicyDocument(policyDoc)) {
		return
	}

	if err := s.storage.PutRolePolicy(r.Context(), roleName, policyName, policyDoc); err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, PutRolePolicyResponse{
		ResponseMetadata: ResponseMetadata{RequestID: uuid.New().String()},
	})
}

// GetRolePolicy handles the GetRolePolicy action.
func (s *Service) GetRolePolicy(w http.ResponseWriter, r *http.Request) {
	roleName := getFormValue(r, "RoleName")
	policyName := getFormValue(r, "PolicyName")

	if roleName == "" || policyName == "" {
		writeIAMError(w, errInvalidParameter, "RoleName and PolicyName are required", http.StatusBadRequest)

		return
	}

	doc, err := s.storage.GetRolePolicy(r.Context(), roleName, policyName)
	if err != nil {
		handleIAMError(w, err)

		return
	}

	// IAM answers with the stored spelling of the role name.
	role, err := s.storage.GetRole(r.Context(), roleName)
	if err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, GetRolePolicyResponse{
		GetRolePolicyResult: GetRolePolicyResult{
			RoleName:       role.RoleName,
			PolicyName:     policyName,
			PolicyDocument: encodePolicyDocument(doc),
		},
		ResponseMetadata: ResponseMetadata{RequestID: uuid.New().String()},
	})
}

// DeleteRolePolicy handles the DeleteRolePolicy action.
func (s *Service) DeleteRolePolicy(w http.ResponseWriter, r *http.Request) {
	roleName := getFormValue(r, "RoleName")
	policyName := getFormValue(r, "PolicyName")

	if roleName == "" || policyName == "" {
		writeIAMError(w, errInvalidParameter, "RoleName and PolicyName are required", http.StatusBadRequest)

		return
	}

	if err := s.storage.DeleteRolePolicy(r.Context(), roleName, policyName); err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, DeleteRolePolicyResponse{
		ResponseMetadata: ResponseMetadata{RequestID: uuid.New().String()},
	})
}

// ListRolePolicies handles the ListRolePolicies action.
func (s *Service) ListRolePolicies(w http.ResponseWriter, r *http.Request) {
	roleName := getFormValue(r, "RoleName")
	if roleName == "" {
		writeIAMError(w, errInvalidParameter, "RoleName is required", http.StatusBadRequest)

		return
	}

	if !checkPageRequest(w, r) {
		return
	}

	names, err := s.storage.ListRolePolicies(r.Context(), roleName)
	if err != nil {
		handleIAMError(w, err)

		return
	}

	names, info, ok := pageList(w, r, names, func(name string) string { return name }, rolePoliciesScope+strings.ToLower(roleName))
	if !ok {
		return
	}

	writeIAMXMLResponse(w, ListRolePoliciesResponse{
		ListRolePoliciesResult: ListRolePoliciesResult{PolicyNames: names, IsTruncated: info.IsTruncated, Marker: info.Marker},
		ResponseMetadata:       ResponseMetadata{RequestID: uuid.New().String()},
	})
}

// ListAttachedRolePolicies handles the ListAttachedRolePolicies action.
func (s *Service) ListAttachedRolePolicies(w http.ResponseWriter, r *http.Request) {
	roleName := getFormValue(r, "RoleName")
	if roleName == "" {
		writeIAMError(w, errInvalidParameter, "RoleName is required", http.StatusBadRequest)

		return
	}

	pathPrefix := getFormValue(r, "PathPrefix")
	if !checkPageRequest(w, r) || !checkParams(w, validatePathPrefix(pathPrefix)) {
		return
	}

	attached, err := s.storage.ListAttachedRolePolicies(r.Context(), roleName)
	if err != nil {
		handleIAMError(w, err)

		return
	}

	attached = slices.DeleteFunc(attached, func(p AttachedPolicy) bool { return !strings.HasPrefix(policyPath(p.PolicyArn), pathPrefix) })

	attached, info, ok := pageList(w, r, attached, func(p AttachedPolicy) string { return p.PolicyArn }, attachedRolePoliciesScope+strings.ToLower(roleName))
	if !ok {
		return
	}

	writeIAMXMLResponse(w, ListAttachedRolePoliciesResponse{
		ListAttachedRolePoliciesResult: ListAttachedRolePoliciesResult{
			AttachedPolicies: attached,
			IsTruncated:      info.IsTruncated,
			Marker:           info.Marker,
		},
		ResponseMetadata: ResponseMetadata{RequestID: uuid.New().String()},
	})
}

// CreateOpenIDConnectProvider handles the CreateOpenIDConnectProvider action.
func (s *Service) CreateOpenIDConnectProvider(w http.ResponseWriter, r *http.Request) {
	url := getFormValue(r, "Url")
	if url == "" {
		writeIAMError(w, errInvalidParameter, "Url is required", http.StatusBadRequest)

		return
	}

	clientIDs := parseStringList(r, "ClientIDList")
	thumbprints := parseStringList(r, "ThumbprintList")

	tags := parseTags(r)
	if !checkParams(w, validateProviderURL(url), validateThumbprints(thumbprints), validateOptionalTags(tags)) {
		return
	}

	provider, err := s.storage.CreateOIDCProvider(r.Context(), url, clientIDs, thumbprints, tags...)
	if err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, CreateOpenIDConnectProviderResponse{
		CreateOpenIDConnectProviderResult: CreateOpenIDConnectProviderResult{
			OpenIDConnectProviderArn: provider.Arn,
			Tags:                     provider.Tags,
		},
		ResponseMetadata: ResponseMetadata{RequestID: uuid.New().String()},
	})
}

// GetOpenIDConnectProvider handles the GetOpenIDConnectProvider action.
func (s *Service) GetOpenIDConnectProvider(w http.ResponseWriter, r *http.Request) {
	arn := getFormValue(r, "OpenIDConnectProviderArn")
	if arn == "" {
		writeIAMError(w, errInvalidParameter, "OpenIDConnectProviderArn is required", http.StatusBadRequest)

		return
	}

	provider, err := s.storage.GetOIDCProvider(r.Context(), arn)
	if err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, GetOpenIDConnectProviderResponse{
		GetOpenIDConnectProviderResult: GetOpenIDConnectProviderResult{
			// IAM answers with the URL without its scheme.
			URL:            strings.TrimPrefix(provider.URL, providerURLScheme),
			ClientIDList:   provider.ClientIDList,
			ThumbprintList: provider.ThumbprintList,
			CreateDate:     provider.CreateDate,
			Tags:           provider.Tags,
		},
		ResponseMetadata: ResponseMetadata{RequestID: uuid.New().String()},
	})
}

// DeleteOpenIDConnectProvider handles the DeleteOpenIDConnectProvider action.
func (s *Service) DeleteOpenIDConnectProvider(w http.ResponseWriter, r *http.Request) {
	arn := getFormValue(r, "OpenIDConnectProviderArn")
	if arn == "" {
		writeIAMError(w, errInvalidParameter, "OpenIDConnectProviderArn is required", http.StatusBadRequest)

		return
	}

	if err := s.storage.DeleteOIDCProvider(r.Context(), arn); err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, DeleteOpenIDConnectProviderResponse{
		ResponseMetadata: ResponseMetadata{RequestID: uuid.New().String()},
	})
}

// ListOpenIDConnectProviders handles the ListOpenIDConnectProviders action.
func (s *Service) ListOpenIDConnectProviders(w http.ResponseWriter, r *http.Request) {
	arns, err := s.storage.ListOIDCProviders(r.Context())
	if err != nil {
		handleIAMError(w, err)

		return
	}

	entries := make([]OIDCProviderEntry, 0, len(arns))
	for _, arn := range arns {
		entries = append(entries, OIDCProviderEntry{Arn: arn})
	}

	writeIAMXMLResponse(w, ListOpenIDConnectProvidersResponse{
		ListOpenIDConnectProvidersResult: ListOpenIDConnectProvidersResult{
			OpenIDConnectProviderList: entries,
		},
		ResponseMetadata: ResponseMetadata{RequestID: uuid.New().String()},
	})
}

// UpdateOpenIDConnectProviderThumbprint handles the
// UpdateOpenIDConnectProviderThumbprint action.
func (s *Service) UpdateOpenIDConnectProviderThumbprint(w http.ResponseWriter, r *http.Request) {
	arn := getFormValue(r, "OpenIDConnectProviderArn")
	if arn == "" {
		writeIAMError(w, errInvalidParameter, "OpenIDConnectProviderArn is required", http.StatusBadRequest)

		return
	}

	thumbprints := parseStringList(r, "ThumbprintList")
	if len(thumbprints) == 0 {
		writeIAMError(w, errInvalidParameter, "ThumbprintList is required", http.StatusBadRequest)

		return
	}

	if !checkParams(w, validateThumbprints(thumbprints)) {
		return
	}

	if err := s.storage.UpdateOIDCProviderThumbprint(r.Context(), arn, thumbprints); err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, UpdateOpenIDConnectProviderThumbprintResponse{
		ResponseMetadata: ResponseMetadata{RequestID: uuid.New().String()},
	})
}

// parseStringList reads "<name>.member.N" entries (the IAM convention) into a
// list, stopping at the first missing index. An empty entry is kept, for the
// validation of the list to report.
func parseStringList(r *http.Request, name string) []string {
	var out []string

	for i := 1; ; i++ {
		key := fmt.Sprintf("%s.member.%d", name, i)
		if !hasFormValue(r, key) {
			break
		}

		out = append(out, getFormValue(r, key))
	}

	return out
}

// hasFormValue reports whether the request carries the member key, even empty.
func hasFormValue(r *http.Request, key string) bool {
	if getFormValue(r, key) != "" {
		return true
	}

	_, ok := r.Form[key]

	return ok
}

// DispatchAction routes the request to the appropriate handler based on Action parameter.
func (s *Service) DispatchAction(w http.ResponseWriter, r *http.Request) {
	action := extractAction(r)

	handler, ok := s.actionHandlers[action]
	if !ok {
		writeIAMError(w, errInvalidAction, fmt.Sprintf("The action '%s' is not valid", action), http.StatusBadRequest)

		return
	}

	handler(w, r)
}

// getFormValue extracts a form value from the request.
// It tries JSON body first, then form values.
func getFormValue(r *http.Request, key string) string {
	contentType := r.Header.Get("Content-Type")
	if strings.Contains(contentType, "application/json") || strings.Contains(contentType, "application/x-amz-json") {
		return getJSONValue(r, key)
	}

	if r.Form == nil {
		_ = r.ParseForm()
	}

	return r.FormValue(key)
}

// getJSONValue extracts a value from JSON request body.
//
// IAM handlers call getFormValue many times per request to read individual
// fields (RoleName, AssumeRolePolicyDocument, Path, Description, ...). When
// the body is JSON the underlying io.Reader is single-shot, so we restore
// r.Body after each read so subsequent calls can re-parse the same payload.
func getJSONValue(r *http.Request, key string) string {
	body, err := io.ReadAll(r.Body)
	if err != nil || len(body) == 0 {
		return ""
	}

	r.Body = io.NopCloser(bytes.NewReader(body))

	// The Query dispatcher turns canonical integers into JSON numbers, so a
	// group named "12345678901234567890" must round-trip as text, not as a float64.
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()

	var data map[string]any
	if err := dec.Decode(&data); err != nil {
		return ""
	}

	if val, ok := data[key]; ok {
		switch v := val.(type) {
		case string:
			return v
		case json.Number:
			return v.String()
		case bool:
			return strconv.FormatBool(v)
		}
	}

	return ""
}

// parseSessionDuration reads the MaxSessionDuration of a role request.
func parseSessionDuration(r *http.Request) (*int, *Error) {
	return parseOptionalRange("MaxSessionDuration", getFormValue(r, "MaxSessionDuration"), minSessionDuration, maxSessionDuration)
}

// parseTags parses tags from the request. A tag with an empty key is kept, for
// the validation of the tags to report.
func parseTags(r *http.Request) []Tag {
	var tags []Tag

	for i := 1; ; i++ {
		keyParam := fmt.Sprintf("Tags.member.%d.Key", i)
		valueParam := fmt.Sprintf("Tags.member.%d.Value", i)

		if !hasFormValue(r, keyParam) && !hasFormValue(r, valueParam) {
			break
		}

		tags = append(tags, Tag{Key: getFormValue(r, keyParam), Value: getFormValue(r, valueParam)})
	}

	return tags
}

// extractAction extracts the action name from the request.
func extractAction(r *http.Request) string {
	// Try X-Amz-Target header first.
	target := r.Header.Get("X-Amz-Target")
	if target != "" {
		if idx := strings.LastIndex(target, "."); idx >= 0 {
			return target[idx+1:]
		}
	}

	// Try form value.
	if r.Form == nil {
		_ = r.ParseForm()
	}

	return r.FormValue("Action")
}

// writeIAMXMLResponse writes an XML response.
func writeIAMXMLResponse(w http.ResponseWriter, v any) {
	// Every response struct carries its request ID, which the header repeats.
	var requestID string

	if field := reflect.ValueOf(v).FieldByName("ResponseMetadata"); field.IsValid() {
		if metadata, ok := field.Interface().(ResponseMetadata); ok {
			requestID = metadata.RequestID
		}
	}

	writeIAMXML(w, http.StatusOK, requestID, v)
}

// writeIAMXML writes v, a struct named after the document it is, as an IAM
// response.
func writeIAMXML(w http.ResponseWriter, status int, requestID string, v any) {
	w.Header().Set("Content-Type", "text/xml; charset=utf-8")
	w.Header().Set("x-amzn-RequestId", requestID)
	w.WriteHeader(status)
	_, _ = w.Write([]byte(xml.Header))
	_ = xml.NewEncoder(w).EncodeElement(v, xml.StartElement{
		Name: xml.Name{Local: reflect.TypeOf(v).Name()},
		Attr: []xml.Attr{{Name: xml.Name{Local: "xmlns"}, Value: iamNamespace}},
	})
}

// writeIAMError writes an IAM error response.
func writeIAMError(w http.ResponseWriter, code, message string, status int) {
	requestID := uuid.New().String()

	writeIAMXML(w, status, requestID, ErrorResponse{
		Error: ErrorDetail{
			Type:    "Sender",
			Code:    code,
			Message: message,
		},
		ResponseMetadata: ResponseMetadata{RequestID: requestID},
	})
}

// handleIAMError handles IAM errors and writes the appropriate response.
func handleIAMError(w http.ResponseWriter, err error) {
	var iamErr *Error
	if errors.As(err, &iamErr) {
		status := http.StatusBadRequest

		switch iamErr.Code {
		case errNoSuchEntity, errNotSupportedService:
			status = http.StatusNotFound
		case errDeleteConflict, errEntityAlreadyExists, errLimitExceeded, errDuplicateCertificate:
			status = http.StatusConflict
		}

		writeIAMError(w, iamErr.Code, iamErr.Message, status)

		return
	}

	writeIAMError(w, errInternalError, "Internal server error", http.StatusInternalServerError)
}
