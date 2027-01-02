package iam

import (
	"context"
	"net/http"
)

// boundaryType is the only kind of permissions boundary IAM knows.
const boundaryType = "PermissionsBoundaryPolicy"

// PermissionsBoundary names the managed policy that caps what a user or a role
// is allowed to do.
type PermissionsBoundary struct {
	PermissionsBoundaryType string `xml:"PermissionsBoundaryType"`
	PermissionsBoundaryArn  string `xml:"PermissionsBoundaryArn"`
}

// PutUserPermissionsBoundaryResponse represents a PutUserPermissionsBoundary
// response.
type PutUserPermissionsBoundaryResponse struct {
	ResponseMetadata ResponseMetadata `xml:"ResponseMetadata"`
}

// DeleteUserPermissionsBoundaryResponse represents a
// DeleteUserPermissionsBoundary response.
type DeleteUserPermissionsBoundaryResponse struct {
	ResponseMetadata ResponseMetadata `xml:"ResponseMetadata"`
}

// PutRolePermissionsBoundaryResponse represents a PutRolePermissionsBoundary
// response.
type PutRolePermissionsBoundaryResponse struct {
	ResponseMetadata ResponseMetadata `xml:"ResponseMetadata"`
}

// DeleteRolePermissionsBoundaryResponse represents a
// DeleteRolePermissionsBoundary response.
type DeleteRolePermissionsBoundaryResponse struct {
	ResponseMetadata ResponseMetadata `xml:"ResponseMetadata"`
}

// checkBoundaryLocked reports whether the policy at arn can be a permissions
// boundary; an empty arn stands for no boundary. The caller must hold s.mu.
func (s *MemoryStorage) checkBoundaryLocked(arn string) error {
	if arn == "" {
		return nil
	}

	if _, customer := s.Policies[arn]; !customer && !awsManagedPolicyPattern.MatchString(arn) {
		return noSuchPolicy(arn)
	}

	return nil
}

// newBoundary returns the boundary set by the policy at arn, nil for an empty
// arn.
func newBoundary(arn string) *PermissionsBoundary {
	if arn == "" {
		return nil
	}

	return &PermissionsBoundary{PermissionsBoundaryType: boundaryType, PermissionsBoundaryArn: arn}
}

// boundsLocked reports whether the policy at arn is the permissions boundary of
// a user or a role; the caller must hold s.mu.
func (s *MemoryStorage) boundsLocked(arn string) bool {
	bounds := func(b *PermissionsBoundary) bool { return b != nil && b.PermissionsBoundaryArn == arn }

	for _, user := range s.Users {
		if bounds(user.PermissionsBoundary) {
			return true
		}
	}

	for _, role := range s.Roles {
		if bounds(role.PermissionsBoundary) {
			return true
		}
	}

	return false
}

// SetUserPermissionsBoundary caps a user with the policy at policyArn; an empty
// policyArn removes the boundary.
func (s *MemoryStorage) SetUserPermissionsBoundary(_ context.Context, userName, policyArn string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	_, user, err := s.userLocked(userName)
	if err != nil {
		return err
	}

	if err := s.checkBoundaryLocked(policyArn); err != nil {
		return err
	}

	user.PermissionsBoundary = newBoundary(policyArn)

	s.saveLocked()

	return nil
}

// SetRolePermissionsBoundary caps a role with the policy at policyArn; an empty
// policyArn removes the boundary.
func (s *MemoryStorage) SetRolePermissionsBoundary(_ context.Context, roleName, policyArn string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	_, role, err := s.modifiableRoleLocked(roleName)
	if err != nil {
		return err
	}

	if err := s.checkBoundaryLocked(policyArn); err != nil {
		return err
	}

	role.PermissionsBoundary = newBoundary(policyArn)

	s.saveLocked()

	return nil
}

// PutUserPermissionsBoundary handles the PutUserPermissionsBoundary action.
func (s *Service) PutUserPermissionsBoundary(w http.ResponseWriter, r *http.Request) {
	userName, policyArn := getFormValue(r, "UserName"), getFormValue(r, "PermissionsBoundary")
	if !checkParams(w, validateName("UserName", userName), validateArn("PermissionsBoundary", policyArn)) {
		return
	}

	if err := s.storage.SetUserPermissionsBoundary(r.Context(), userName, policyArn); err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, PutUserPermissionsBoundaryResponse{ResponseMetadata: newMetadata()})
}

// DeleteUserPermissionsBoundary handles the DeleteUserPermissionsBoundary
// action.
func (s *Service) DeleteUserPermissionsBoundary(w http.ResponseWriter, r *http.Request) {
	userName := getFormValue(r, "UserName")
	if !checkParams(w, validateName("UserName", userName)) {
		return
	}

	if err := s.storage.SetUserPermissionsBoundary(r.Context(), userName, ""); err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, DeleteUserPermissionsBoundaryResponse{ResponseMetadata: newMetadata()})
}

// PutRolePermissionsBoundary handles the PutRolePermissionsBoundary action.
func (s *Service) PutRolePermissionsBoundary(w http.ResponseWriter, r *http.Request) {
	roleName, policyArn := getFormValue(r, "RoleName"), getFormValue(r, "PermissionsBoundary")
	if !checkParams(w, validateNameMax("RoleName", roleName, maxRoleNameLength), validateArn("PermissionsBoundary", policyArn)) {
		return
	}

	if err := s.storage.SetRolePermissionsBoundary(r.Context(), roleName, policyArn); err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, PutRolePermissionsBoundaryResponse{ResponseMetadata: newMetadata()})
}

// DeleteRolePermissionsBoundary handles the DeleteRolePermissionsBoundary
// action.
func (s *Service) DeleteRolePermissionsBoundary(w http.ResponseWriter, r *http.Request) {
	roleName := getFormValue(r, "RoleName")
	if !checkParams(w, validateNameMax("RoleName", roleName, maxRoleNameLength)) {
		return
	}

	if err := s.storage.SetRolePermissionsBoundary(r.Context(), roleName, ""); err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, DeleteRolePermissionsBoundaryResponse{ResponseMetadata: newMetadata()})
}
