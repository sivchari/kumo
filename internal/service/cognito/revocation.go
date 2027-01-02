package cognito

import (
	"context"
	"net/http"
)

const msgRevokedAccessToken = "Access Token has been revoked"

// GlobalSignOut handles the GlobalSignOut API, with which users end all their
// sessions.
func (s *Service) GlobalSignOut(w http.ResponseWriter, r *http.Request) {
	var req GlobalSignOutRequest
	if !decodeCognitoRequest(w, r, &req) {
		return
	}

	writeEmpty(w, s.storage.GlobalSignOut(r.Context(), req.AccessToken))
}

// AdminUserGlobalSignOut handles the AdminUserGlobalSignOut API.
func (s *Service) AdminUserGlobalSignOut(w http.ResponseWriter, r *http.Request) {
	var req AdminUserRequest
	if !decodeCognitoRequest(w, r, &req) {
		return
	}

	writeEmpty(w, s.storage.AdminUserGlobalSignOut(r.Context(), req.UserPoolID, req.Username))
}

// GlobalSignOut revokes every token of the user of accessToken.
func (s *MemoryStorage) GlobalSignOut(_ context.Context, accessToken string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	user, err := s.tokenUserLocked(accessToken)
	if err != nil {
		return err
	}

	s.revokeUserLocked(user)
	s.saveLocked()

	return nil
}

// AdminUserGlobalSignOut is GlobalSignOut for an administrator, who names the
// user.
func (s *MemoryStorage) AdminUserGlobalSignOut(_ context.Context, userPoolID, username string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	user := s.userLocked(userPoolID, username)
	if user == nil {
		return &ServiceError{Code: errUserNotFound, Message: msgUserNotFound}
	}

	s.revokeUserLocked(user)
	s.saveLocked()

	return nil
}

// revokeUserLocked revokes the refresh tokens of a user, and with them the
// access tokens of the same sign-ins. The caller must hold s.mu and save.
func (s *MemoryStorage) revokeUserLocked(user *User) {
	for token := range s.RefreshTokens {
		grant := s.RefreshTokens[token]
		if grant.UserPoolID == user.UserPoolID && grant.Sub == user.Sub {
			grant.Revoked = true
			s.RefreshTokens[token] = grant
		}
	}
}

// revokedLocked reports whether the sign-in that tokens name by eventID has
// been revoked. Tokens of earlier versions name none. The caller must hold s.mu.
func (s *MemoryStorage) revokedLocked(eventID string) bool {
	if eventID == "" {
		return false
	}

	for token := range s.RefreshTokens {
		if grant := s.RefreshTokens[token]; grant.EventID == eventID {
			return grant.Revoked
		}
	}

	return false
}
