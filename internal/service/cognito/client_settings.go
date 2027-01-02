package cognito

import (
	"cmp"
	"context"
	"net/http"
	"time"
)

// defaultAuthSessionMinutes is the AuthSessionValidity of a client that gives
// none.
const defaultAuthSessionMinutes = 3

// UpdateUserPoolClient handles the UpdateUserPoolClient API.
func (s *Service) UpdateUserPoolClient(w http.ResponseWriter, r *http.Request) {
	var req UpdateUserPoolClientRequest
	if !decodeCognitoRequest(w, r, &req) {
		return
	}

	client, err := s.storage.UpdateUserPoolClient(r.Context(), &req)
	if err != nil {
		handleError(w, err)

		return
	}

	writeResponse(w, &UpdateUserPoolClientResponse{UserPoolClient: userPoolClientToOutput(client)})
}

// UpdateUserPoolClient replaces the settings of a client, which keeps its ID,
// its secret and, unless the request gives one, its name.
func (s *MemoryStorage) UpdateUserPoolClient(_ context.Context, req *UpdateUserPoolClientRequest) (*UserPoolClient, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	client, ok := s.UserPoolClients[req.ClientID]
	if !ok || client.UserPoolID != req.UserPoolID {
		return nil, unknownClient(req.ClientID)
	}

	updated := *client
	updated.ClientName = cmp.Or(req.ClientName, client.ClientName)
	updated.LastModifiedDate = time.Now()

	if err := updated.configure(&req.UserPoolClientSettings); err != nil {
		return nil, err
	}

	s.UserPoolClients[req.ClientID] = &updated

	s.saveLocked()

	return &updated, nil
}

// configure replaces the settings of the client with those of a request, and
// refuses token validity that Cognito does not take.
func (c *UserPoolClient) configure(settings *UserPoolClientSettings) error {
	c.RefreshTokenValidity = settings.RefreshTokenValidity
	c.AccessTokenValidity = settings.AccessTokenValidity
	c.IDTokenValidity = settings.IDTokenValidity
	c.TokenValidityUnits = cmp.Or(settings.TokenValidityUnits, &TokenValidityUnits{})
	c.ExplicitAuthFlows = settings.ExplicitAuthFlows
	c.SupportedIdentityProviders = settings.SupportedIdentityProviders
	c.CallbackURLs = settings.CallbackURLs
	c.LogoutURLs = settings.LogoutURLs
	c.AllowedOAuthFlows = settings.AllowedOAuthFlows
	c.AllowedOAuthScopes = settings.AllowedOAuthScopes
	c.AllowedOAuthFlowsUserPoolClient = settings.AllowedOAuthFlowsUserPoolClient
	c.DefaultRedirectURI = settings.DefaultRedirectURI
	c.PreventUserExistenceErrors = settings.PreventUserExistenceErrors
	c.EnableTokenRevocation = settings.EnableTokenRevocation
	c.AuthSessionValidity = settings.AuthSessionValidity
	c.ReadAttributes = settings.ReadAttributes
	c.WriteAttributes = settings.WriteAttributes

	if err := c.checkTokenValidity(); err != nil {
		return err
	}

	if c.RefreshTokenValidity == 0 {
		unit := timeUnit(c.units().RefreshToken, day)
		c.RefreshTokenValidity = int32(defaultRefreshLifetime.Seconds() / unit.Seconds())
	}

	return nil
}

// revokesTokens reports whether the tokens of the client can be revoked, which
// they can unless it says otherwise.
func (c *UserPoolClient) revokesTokens() bool {
	return c.EnableTokenRevocation == nil || *c.EnableTokenRevocation
}
