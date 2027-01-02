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

	// The token carries the stored name, under which a user created again is
	// someone else.
	user, ok := s.Users[claims.userPoolID()][claims.Username]
	if !ok || user.Sub != claims.Sub {
		return nil, &ServiceError{Code: errUserNotFound, Message: msgUserNotFound}
	}

	return user, nil
}
