package iam

import (
	"net/http"

	"github.com/google/uuid"
)

// newMetadata returns the ResponseMetadata of a fresh request.
func newMetadata() ResponseMetadata {
	return ResponseMetadata{RequestID: uuid.New().String()}
}

// checkParams writes the first request validation failure in errs and reports
// whether the request may proceed.
func checkParams(w http.ResponseWriter, errs ...*Error) bool {
	for _, err := range errs {
		if err != nil {
			handleIAMError(w, err)

			return false
		}
	}

	return true
}

// pageRequestFrom reads the Marker and MaxItems members of r.
func pageRequestFrom(r *http.Request) (PageRequest, *Error) {
	return parsePageRequest(getFormValue(r, "Marker"), getFormValue(r, "MaxItems"))
}

// checkPageRequest reports whether the Marker and MaxItems of r can be read,
// writing the error response when they cannot. A handler that looks up a parent
// calls it first, so that a bad request is reported as one whether or not the
// parent exists.
func checkPageRequest(w http.ResponseWriter, r *http.Request) bool {
	_, pageErr := pageRequestFrom(r)

	return checkParams(w, pageErr)
}

// pageList returns the page of items that the Marker and MaxItems of r select,
// and whether it could. It writes the error response when it could not.
func pageList[T any](w http.ResponseWriter, r *http.Request, items []T, key func(T) string, scope string) ([]T, PageInfo, bool) {
	req, pageErr := pageRequestFrom(r)
	if !checkParams(w, pageErr) {
		return nil, PageInfo{}, false
	}

	page, info, err := paginate(items, key, scope, req, false)
	if err != nil {
		handleIAMError(w, err)

		return nil, PageInfo{}, false
	}

	return page, info, true
}

// CreateGroup handles the CreateGroup action.
func (s *Service) CreateGroup(w http.ResponseWriter, r *http.Request) {
	name, path := getFormValue(r, "GroupName"), getFormValue(r, "Path")
	if !checkParams(w, validateName("GroupName", name), validatePath("Path", path)) {
		return
	}

	group, err := s.storage.CreateGroup(r.Context(), name, path)
	if err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, CreateGroupResponse{
		CreateGroupResult: CreateGroupResult{Group: *group},
		ResponseMetadata:  newMetadata(),
	})
}

// UpdateGroup handles the UpdateGroup action.
func (s *Service) UpdateGroup(w http.ResponseWriter, r *http.Request) {
	name, newPath, newName := getFormValue(r, "GroupName"), getFormValue(r, "NewPath"), getFormValue(r, "NewGroupName")

	if !checkParams(w,
		validateName("GroupName", name),
		validatePath("NewPath", newPath),
		validateOptionalNameMax("NewGroupName", newName, maxNameLength),
	) {
		return
	}

	if err := s.storage.UpdateGroup(r.Context(), name, optionalString(newPath), optionalString(newName)); err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, UpdateGroupResponse{ResponseMetadata: newMetadata()})
}

// DeleteGroup handles the DeleteGroup action.
func (s *Service) DeleteGroup(w http.ResponseWriter, r *http.Request) {
	name := getFormValue(r, "GroupName")
	if !checkParams(w, validateName("GroupName", name)) {
		return
	}

	if err := s.storage.DeleteGroup(r.Context(), name); err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, DeleteGroupResponse{ResponseMetadata: newMetadata()})
}

// GetGroup handles the GetGroup action.
func (s *Service) GetGroup(w http.ResponseWriter, r *http.Request) {
	name := getFormValue(r, "GroupName")
	page, pageErr := pageRequestFrom(r)

	if !checkParams(w, validateName("GroupName", name), pageErr) {
		return
	}

	membership, err := s.storage.GetGroup(r.Context(), name, page)
	if err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, GetGroupResponse{
		GetGroupResult: GetGroupResult{
			Group:       membership.Group,
			Users:       Members[User]{Items: membership.Users},
			IsTruncated: membership.IsTruncated,
			Marker:      membership.Marker,
		},
		ResponseMetadata: newMetadata(),
	})
}

// ListGroups handles the ListGroups action.
func (s *Service) ListGroups(w http.ResponseWriter, r *http.Request) {
	pathPrefix := getFormValue(r, "PathPrefix")
	page, pageErr := pageRequestFrom(r)

	if !checkParams(w, validatePathPrefix(pathPrefix), pageErr) {
		return
	}

	groups, info, err := s.storage.ListGroups(r.Context(), pathPrefix, page)
	if err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, ListGroupsResponse{
		ListGroupsResult: ListGroupsResult{Groups: Members[Group]{Items: groups}, IsTruncated: info.IsTruncated, Marker: info.Marker},
		ResponseMetadata: newMetadata(),
	})
}

// AddUserToGroup handles the AddUserToGroup action.
func (s *Service) AddUserToGroup(w http.ResponseWriter, r *http.Request) {
	groupName, userName := getFormValue(r, "GroupName"), getFormValue(r, "UserName")
	if !checkParams(w, validateName("GroupName", groupName), validateName("UserName", userName)) {
		return
	}

	if err := s.storage.AddUserToGroup(r.Context(), groupName, userName); err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, AddUserToGroupResponse{ResponseMetadata: newMetadata()})
}

// RemoveUserFromGroup handles the RemoveUserFromGroup action.
func (s *Service) RemoveUserFromGroup(w http.ResponseWriter, r *http.Request) {
	groupName, userName := getFormValue(r, "GroupName"), getFormValue(r, "UserName")
	if !checkParams(w, validateName("GroupName", groupName), validateName("UserName", userName)) {
		return
	}

	if err := s.storage.RemoveUserFromGroup(r.Context(), groupName, userName); err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, RemoveUserFromGroupResponse{ResponseMetadata: newMetadata()})
}

// ListGroupsForUser handles the ListGroupsForUser action.
func (s *Service) ListGroupsForUser(w http.ResponseWriter, r *http.Request) {
	userName := getFormValue(r, "UserName")
	page, pageErr := pageRequestFrom(r)

	if !checkParams(w, validateName("UserName", userName), pageErr) {
		return
	}

	groups, info, err := s.storage.ListGroupsForUser(r.Context(), userName, page)
	if err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, ListGroupsForUserResponse{
		ListGroupsForUserResult: ListGroupsForUserResult{Groups: Members[Group]{Items: groups}, IsTruncated: info.IsTruncated, Marker: info.Marker},
		ResponseMetadata:        newMetadata(),
	})
}

// AttachGroupPolicy handles the AttachGroupPolicy action.
func (s *Service) AttachGroupPolicy(w http.ResponseWriter, r *http.Request) {
	groupName, policyArn := getFormValue(r, "GroupName"), getFormValue(r, "PolicyArn")
	if !checkParams(w, validateName("GroupName", groupName), validatePolicyArn(policyArn)) {
		return
	}

	if err := s.storage.AttachGroupPolicy(r.Context(), groupName, policyArn); err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, AttachGroupPolicyResponse{ResponseMetadata: newMetadata()})
}

// DetachGroupPolicy handles the DetachGroupPolicy action.
func (s *Service) DetachGroupPolicy(w http.ResponseWriter, r *http.Request) {
	groupName, policyArn := getFormValue(r, "GroupName"), getFormValue(r, "PolicyArn")
	if !checkParams(w, validateName("GroupName", groupName), validatePolicyArn(policyArn)) {
		return
	}

	if err := s.storage.DetachGroupPolicy(r.Context(), groupName, policyArn); err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, DetachGroupPolicyResponse{ResponseMetadata: newMetadata()})
}

// ListAttachedGroupPolicies handles the ListAttachedGroupPolicies action.
func (s *Service) ListAttachedGroupPolicies(w http.ResponseWriter, r *http.Request) {
	groupName, pathPrefix := getFormValue(r, "GroupName"), getFormValue(r, "PathPrefix")
	page, pageErr := pageRequestFrom(r)

	if !checkParams(w, validateName("GroupName", groupName), validatePathPrefix(pathPrefix), pageErr) {
		return
	}

	attached, info, err := s.storage.ListAttachedGroupPolicies(r.Context(), groupName, pathPrefix, page)
	if err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, ListAttachedGroupPoliciesResponse{
		ListAttachedGroupPoliciesResult: ListAttachedGroupPoliciesResult{
			AttachedPolicies: Members[AttachedPolicy]{Items: attached},
			IsTruncated:      info.IsTruncated,
			Marker:           info.Marker,
		},
		ResponseMetadata: newMetadata(),
	})
}

// PutGroupPolicy handles the PutGroupPolicy action.
func (s *Service) PutGroupPolicy(w http.ResponseWriter, r *http.Request) {
	groupName, policyName := getFormValue(r, "GroupName"), getFormValue(r, "PolicyName")
	document := getFormValue(r, "PolicyDocument")

	if !checkParams(w,
		validateName("GroupName", groupName),
		validateName("PolicyName", policyName),
		validatePolicyDocument(document),
	) {
		return
	}

	if err := s.storage.PutGroupPolicy(r.Context(), groupName, policyName, document); err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, PutGroupPolicyResponse{ResponseMetadata: newMetadata()})
}

// GetGroupPolicy handles the GetGroupPolicy action.
func (s *Service) GetGroupPolicy(w http.ResponseWriter, r *http.Request) {
	groupName, policyName := getFormValue(r, "GroupName"), getFormValue(r, "PolicyName")
	if !checkParams(w, validateName("GroupName", groupName), validateName("PolicyName", policyName)) {
		return
	}

	policy, err := s.storage.GetGroupPolicy(r.Context(), groupName, policyName)
	if err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, GetGroupPolicyResponse{
		GetGroupPolicyResult: GetGroupPolicyResult{
			GroupName:      policy.GroupName,
			PolicyName:     policy.PolicyName,
			PolicyDocument: encodePolicyDocument(policy.PolicyDocument),
		},
		ResponseMetadata: newMetadata(),
	})
}

// DeleteGroupPolicy handles the DeleteGroupPolicy action.
func (s *Service) DeleteGroupPolicy(w http.ResponseWriter, r *http.Request) {
	groupName, policyName := getFormValue(r, "GroupName"), getFormValue(r, "PolicyName")
	if !checkParams(w, validateName("GroupName", groupName), validateName("PolicyName", policyName)) {
		return
	}

	if err := s.storage.DeleteGroupPolicy(r.Context(), groupName, policyName); err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, DeleteGroupPolicyResponse{ResponseMetadata: newMetadata()})
}

// ListGroupPolicies handles the ListGroupPolicies action.
func (s *Service) ListGroupPolicies(w http.ResponseWriter, r *http.Request) {
	groupName := getFormValue(r, "GroupName")
	page, pageErr := pageRequestFrom(r)

	if !checkParams(w, validateName("GroupName", groupName), pageErr) {
		return
	}

	names, info, err := s.storage.ListGroupPolicies(r.Context(), groupName, page)
	if err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, ListGroupPoliciesResponse{
		ListGroupPoliciesResult: ListGroupPoliciesResult{PolicyNames: Members[string]{Items: names}, IsTruncated: info.IsTruncated, Marker: info.Marker},
		ResponseMetadata:        newMetadata(),
	})
}

// CreatePolicyVersion handles the CreatePolicyVersion action.
func (s *Service) CreatePolicyVersion(w http.ResponseWriter, r *http.Request) {
	policyArn, document := getFormValue(r, "PolicyArn"), getFormValue(r, "PolicyDocument")
	if !checkParams(w, validatePolicyArn(policyArn), validateManagedPolicy(document)) {
		return
	}

	version, err := s.storage.CreatePolicyVersion(r.Context(), policyArn, document, getFormValue(r, "SetAsDefault") == formTrue)
	if err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, CreatePolicyVersionResponse{
		CreatePolicyVersionResult: CreatePolicyVersionResult{PolicyVersion: *version},
		ResponseMetadata:          newMetadata(),
	})
}

// GetPolicyVersion handles the GetPolicyVersion action.
func (s *Service) GetPolicyVersion(w http.ResponseWriter, r *http.Request) {
	policyArn, versionID := getFormValue(r, "PolicyArn"), getFormValue(r, "VersionId")
	if !checkParams(w, validatePolicyArn(policyArn), validateVersionID(versionID)) {
		return
	}

	version, err := s.storage.GetPolicyVersion(r.Context(), policyArn, versionID)
	if err != nil {
		handleIAMError(w, err)

		return
	}

	version.Document = encodePolicyDocument(version.Document)

	writeIAMXMLResponse(w, GetPolicyVersionResponse{
		GetPolicyVersionResult: GetPolicyVersionResult{PolicyVersion: *version},
		ResponseMetadata:       newMetadata(),
	})
}

// DeletePolicyVersion handles the DeletePolicyVersion action.
func (s *Service) DeletePolicyVersion(w http.ResponseWriter, r *http.Request) {
	policyArn, versionID := getFormValue(r, "PolicyArn"), getFormValue(r, "VersionId")
	if !checkParams(w, validatePolicyArn(policyArn), validateVersionID(versionID)) {
		return
	}

	if err := s.storage.DeletePolicyVersion(r.Context(), policyArn, versionID); err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, DeletePolicyVersionResponse{ResponseMetadata: newMetadata()})
}

// ListPolicyVersions handles the ListPolicyVersions action.
func (s *Service) ListPolicyVersions(w http.ResponseWriter, r *http.Request) {
	policyArn := getFormValue(r, "PolicyArn")
	page, pageErr := pageRequestFrom(r)

	if !checkParams(w, validatePolicyArn(policyArn), pageErr) {
		return
	}

	versions, info, err := s.storage.ListPolicyVersions(r.Context(), policyArn, page)
	if err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, ListPolicyVersionsResponse{
		ListPolicyVersionsResult: ListPolicyVersionsResult{
			Versions:    Members[PolicyVersion]{Items: versions},
			IsTruncated: info.IsTruncated,
			Marker:      info.Marker,
		},
		ResponseMetadata: newMetadata(),
	})
}

// SetDefaultPolicyVersion handles the SetDefaultPolicyVersion action.
func (s *Service) SetDefaultPolicyVersion(w http.ResponseWriter, r *http.Request) {
	policyArn, versionID := getFormValue(r, "PolicyArn"), getFormValue(r, "VersionId")
	if !checkParams(w, validatePolicyArn(policyArn), validateVersionID(versionID)) {
		return
	}

	if err := s.storage.SetDefaultPolicyVersion(r.Context(), policyArn, versionID); err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, SetDefaultPolicyVersionResponse{ResponseMetadata: newMetadata()})
}
