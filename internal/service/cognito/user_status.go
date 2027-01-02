package cognito

import (
	"context"
	"net/http"
	"time"
)

// checkEnabled refuses a disabled user anything that their password, or a code
// sent to them, would let them do.
func (u *User) checkEnabled() error {
	if !u.Enabled {
		return &ServiceError{Code: errNotAuthorized, Message: "User is disabled."}
	}

	return nil
}

// AdminConfirmSignUp handles the AdminConfirmSignUp API.
func (s *Service) AdminConfirmSignUp(w http.ResponseWriter, r *http.Request) {
	var req AdminUserRequest
	if !decodeCognitoRequest(w, r, &req) {
		return
	}

	writeEmpty(w, s.storage.AdminConfirmSignUp(r.Context(), req.UserPoolID, req.Username))
}

// AdminEnableUser handles the AdminEnableUser API.
func (s *Service) AdminEnableUser(w http.ResponseWriter, r *http.Request) {
	var req AdminUserRequest
	if !decodeCognitoRequest(w, r, &req) {
		return
	}

	writeEmpty(w, s.storage.AdminSetUserEnabled(r.Context(), req.UserPoolID, req.Username, true))
}

// AdminDisableUser handles the AdminDisableUser API.
func (s *Service) AdminDisableUser(w http.ResponseWriter, r *http.Request) {
	var req AdminUserRequest
	if !decodeCognitoRequest(w, r, &req) {
		return
	}

	writeEmpty(w, s.storage.AdminSetUserEnabled(r.Context(), req.UserPoolID, req.Username, false))
}

// AdminConfirmSignUp confirms a user who signed up, without their code. It
// says nothing about their address or number, which stay unverified.
func (s *MemoryStorage) AdminConfirmSignUp(_ context.Context, userPoolID, username string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	user := s.userLocked(userPoolID, username)
	if user == nil {
		return &ServiceError{Code: errUserNotFound, Message: msgUserNotFound}
	}

	if user.UserStatus != UserStatusUnconfirmed {
		return &ServiceError{
			Code:    errNotAuthorized,
			Message: "User cannot be confirmed. Current status is " + string(user.UserStatus),
		}
	}

	user = s.editUserLocked(user)
	user.UserStatus = UserStatusConfirmed
	user.UserLastModified = time.Now()

	s.saveLocked()

	return nil
}

// AdminSetUserEnabled lets a user sign in, or stops them and revokes their
// tokens.
func (s *MemoryStorage) AdminSetUserEnabled(_ context.Context, userPoolID, username string, enabled bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	user := s.userLocked(userPoolID, username)
	if user == nil {
		return &ServiceError{Code: errUserNotFound, Message: msgUserNotFound}
	}

	user = s.editUserLocked(user)
	user.Enabled = enabled
	user.UserLastModified = time.Now()

	if !enabled {
		s.revokeUserLocked(user)
	}

	s.saveLocked()

	return nil
}
