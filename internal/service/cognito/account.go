package cognito

import (
	"context"
	"net/http"
	"time"
)

// GetUser handles the GetUser API, with which users read their own record.
func (s *Service) GetUser(w http.ResponseWriter, r *http.Request) {
	var req GetUserRequest
	if !decodeCognitoRequest(w, r, &req) {
		return
	}

	user, err := s.storage.TokenUser(r.Context(), req.AccessToken)
	if err != nil {
		handleError(w, err)

		return
	}

	writeResponse(w, &GetUserResponse{Username: user.Username, UserAttributes: userAttributesOutput(user)})
}

// ChangePassword handles the ChangePassword API.
func (s *Service) ChangePassword(w http.ResponseWriter, r *http.Request) {
	var req ChangePasswordRequest
	if !decodeCognitoRequest(w, r, &req) {
		return
	}

	err := s.storage.ChangePassword(r.Context(), req.AccessToken, req.PreviousPassword, req.ProposedPassword)
	writeEmpty(w, err)
}

// DeleteUser handles the DeleteUser API, with which users delete themselves.
func (s *Service) DeleteUser(w http.ResponseWriter, r *http.Request) {
	var req DeleteUserRequest
	if !decodeCognitoRequest(w, r, &req) {
		return
	}

	writeEmpty(w, s.storage.DeleteTokenUser(r.Context(), req.AccessToken))
}

// DeleteTokenUser deletes the user whom accessToken stands for.
func (s *MemoryStorage) DeleteTokenUser(_ context.Context, accessToken string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	user, err := s.tokenUserLocked(accessToken)
	if err != nil {
		return err
	}

	delete(s.Users[user.UserPoolID], user.Username)

	s.saveLocked()

	return nil
}

// ChangePassword gives the user of accessToken the proposed password, for which
// they must also know the one they have.
func (s *MemoryStorage) ChangePassword(_ context.Context, accessToken, previous, proposed string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	user, err := s.tokenUserLocked(accessToken)
	if err != nil {
		return err
	}

	// Earlier versions saved users without a password, which none gives.
	if previous == "" || user.Password != previous {
		return &ServiceError{Code: errNotAuthorized, Message: msgWrongPassword}
	}

	if err := s.UserPools[user.UserPoolID].checkPassword(proposed); err != nil {
		return err
	}

	user = s.editUserLocked(user)
	user.Password = proposed
	user.UserLastModified = time.Now()

	s.saveLocked()

	return nil
}

// TokenUser returns the user whom accessToken stands for.
func (s *MemoryStorage) TokenUser(_ context.Context, accessToken string) (*User, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	return s.tokenUserLocked(accessToken)
}

// tokenUserLocked is TokenUser for a caller that holds s.mu.
func (s *MemoryStorage) tokenUserLocked(accessToken string) (*User, error) {
	claims, ok := verifyAccessToken(accessToken, s.UserPools, time.Now())
	if !ok {
		return nil, &ServiceError{Code: errNotAuthorized, Message: "Invalid Access Token"}
	}

	if s.revokedLocked(claims.EventID) {
		return nil, &ServiceError{Code: errNotAuthorized, Message: msgRevokedAccessToken}
	}

	// The token carries the stored name, under which a user created again is
	// someone else.
	user, ok := s.Users[claims.userPoolID()][claims.Username]
	if !ok || user.Sub != claims.Sub {
		return nil, &ServiceError{Code: errUserNotFound, Message: msgUserNotFound}
	}

	return user, nil
}
