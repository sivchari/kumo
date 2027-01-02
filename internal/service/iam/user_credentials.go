package iam

import (
	"net/http"
	"slices"
	"strings"

	"github.com/google/uuid"
)

// formTrue is how a true boolean member arrives.
const formTrue = "true"

// generateLongID returns an ID of 32 uppercase hexadecimal characters.
func generateLongID() string {
	return strings.ToUpper(strings.ReplaceAll(uuid.New().String(), "-", ""))
}

// validateRequired checks that a member is present.
func validateRequired(param, value string) *Error {
	if value == "" {
		return missingParam(param)
	}

	return nil
}

// validateStatus checks the Status of a credential.
func validateStatus(status string) *Error {
	switch status {
	case "":
		return missingParam("Status")
	case accessKeyActive, accessKeyStatusInactive, accessKeyStatusExpired:
		return nil
	}

	return validationFailure("Status", status, "Member must satisfy enum value set: [Active, Inactive, Expired]")
}

// userListParams reads a request listing what a user holds, and answers the
// request itself when it is not usable.
func (s *Service) userListParams(w http.ResponseWriter, r *http.Request) (string, PageRequest, bool) {
	page, pageErr := pageRequestFrom(r)
	if !checkParams(w, validateOptionalNameMax("UserName", getFormValue(r, "UserName"), maxNameLength), pageErr) {
		return "", PageRequest{}, false
	}

	userName, userErr := s.requestUserName(r)
	if !checkParams(w, userErr) {
		return "", PageRequest{}, false
	}

	return userName, page, true
}

// credentialsLeftLocked reports what still has to be removed from a user,
// beyond its policies, access keys, login profile and groups, before it can be
// deleted; the caller must hold s.mu.
func (s *MemoryStorage) credentialsLeftLocked(userName string, user *User) *Error {
	var left string

	switch {
	case len(user.SSHPublicKeys) > 0:
		left = "SSH public keys"
	case len(user.SigningCertificates) > 0:
		left = "signing certificates"
	case len(user.ServiceCredentials) > 0:
		left = "service specific credentials"
	case slices.ContainsFunc(s.mfaDevicesLocked(), func(d *MFADevice) bool { return d.UserName == userName }):
		left = "MFA device"
	default:
		return nil
	}

	return &Error{Code: errDeleteConflict, Message: "Cannot delete entity, must delete " + left + " first."}
}
