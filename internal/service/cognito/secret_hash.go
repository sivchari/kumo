package cognito

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"net/http"
	"slices"
)

// paramClientHash carries the proof that a request knows the secret of the
// client.
const paramClientHash = "SECRET_HASH"

// checkSecretHash refuses a request for a client that has a secret unless hash
// is the Base64 of the HMAC-SHA256, keyed by the secret, of one of the usernames
// followed by the client ID.
func (c *UserPoolClient) checkSecretHash(hash string, usernames ...string) error {
	if c.ClientSecret == "" {
		return nil
	}

	if hash == "" {
		return &ServiceError{
			Code:    errNotAuthorized,
			Message: fmt.Sprintf("Client %s is configured with secret but SECRET_HASH was not received", c.ClientID),
		}
	}

	knows := slices.ContainsFunc(usernames, func(username string) bool {
		mac := hmac.New(sha256.New, []byte(c.ClientSecret))
		mac.Write([]byte(username + c.ClientID))

		return hmac.Equal([]byte(hash), []byte(base64.StdEncoding.EncodeToString(mac.Sum(nil))))
	})
	if !knows {
		return &ServiceError{Code: errNotAuthorized, Message: "Unable to verify secret hash for client " + c.ClientID}
	}

	return nil
}

// checkClient returns the client of a request about username, which must show
// that it knows the secret of the client, if it has one.
func (s *Service) checkClient(ctx context.Context, clientID, hash, username string) (*UserPoolClient, error) {
	client, err := s.storage.GetUserPoolClientByID(ctx, clientID)
	if err != nil {
		return nil, fmt.Errorf("get client: %w", err)
	}

	if err := client.checkSecretHash(hash, username); err != nil {
		return nil, err
	}

	return client, nil
}

// checkSignUp refuses a sign-up that the client or its pool does not allow.
func (s *Service) checkSignUp(r *http.Request, req *SignUpRequest) error {
	client, err := s.checkClient(r.Context(), req.ClientID, req.SecretHash, req.Username)
	if err != nil {
		return err
	}

	pool, err := s.storage.GetUserPool(r.Context(), client.UserPoolID)
	if err != nil {
		return fmt.Errorf("get user pool: %w", err)
	}

	if pool.AdminCreateUserConfig != nil && pool.AdminCreateUserConfig.AllowAdminCreateUserOnly {
		return &ServiceError{Code: errNotAuthorized, Message: "SignUp is not permitted for this user pool"}
	}

	return nil
}
