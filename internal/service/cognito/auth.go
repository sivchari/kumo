package cognito

import (
	"context"
	"fmt"
	"net/http"
	"time"
)

// authRequest is a request to start signing in.
type authRequest struct {
	flow       AuthFlowType
	clientID   string
	parameters map[string]string
	// admin reports that the request is AdminInitiateAuth.
	admin bool
}

// InitiateAuth handles the InitiateAuth API. It returns RS256-signed JWTs for
// the ID and access tokens; the refresh token stays an opaque value.
func (s *Service) InitiateAuth(w http.ResponseWriter, r *http.Request) {
	var req InitiateAuthRequest
	if !decodeCognitoRequest(w, r, &req) {
		return
	}

	authCtx, err := s.startAuth(r.Context(), authRequest{
		flow: AuthFlowType(req.AuthFlow), clientID: req.ClientID, parameters: req.AuthParameters,
	})
	writeAuth(w, r, authCtx, err)
}

// AdminInitiateAuth handles the AdminInitiateAuth API, with which an
// administrator signs a user in.
func (s *Service) AdminInitiateAuth(w http.ResponseWriter, r *http.Request) {
	var req AdminInitiateAuthRequest
	if !decodeCognitoRequest(w, r, &req) {
		return
	}

	authCtx, err := s.startAuth(r.Context(), authRequest{
		flow: AuthFlowType(req.AuthFlow), clientID: req.ClientID, parameters: req.AuthParameters, admin: true,
	})
	writeAuth(w, r, authCtx, err)
}

// startAuth takes the first step of the flow of req, which the operation and the
// client must both take.
func (s *Service) startAuth(ctx context.Context, req authRequest) (*AuthContext, error) {
	client, err := s.storage.GetUserPoolClientByID(ctx, req.clientID)
	if err != nil {
		return nil, fmt.Errorf("get client: %w", err)
	}

	if !req.supported() {
		return nil, invalidParameter(fmt.Sprintf("%s is not supported by this operation", req.flow))
	}

	if !client.allows(req.flow) {
		return nil, invalidParameter(fmt.Sprintf("%s flow not enabled for this client", req.flow))
	}

	var authCtx *AuthContext

	if req.flow == AuthFlowRefreshTokenAuth || req.flow == AuthFlowRefreshToken {
		authCtx, err = s.storage.RefreshAuth(ctx, req.clientID, req.parameters["REFRESH_TOKEN"])
	} else {
		authCtx, err = s.storage.Authenticate(ctx, req.clientID, req.parameters["USERNAME"], req.parameters["PASSWORD"])
	}

	if err != nil {
		return nil, fmt.Errorf("%s: %w", req.flow, err)
	}

	return authCtx, nil
}

// writeAuth responds to a sign-in with the tokens for authCtx, or with err.
func writeAuth(w http.ResponseWriter, r *http.Request, authCtx *AuthContext, err error) {
	if err != nil {
		handleError(w, err)

		return
	}

	result, err := signTokens(r, authCtx)
	if err != nil {
		handleError(w, err)

		return
	}

	writeResponse(w, &InitiateAuthResponse{AuthenticationResult: result})
}

// signTokens issues the signed ID/access tokens for an authenticated user. The
// issuer is derived from the request host so it matches the host the Authorizer
// uses to fetch JWKS.
func signTokens(r *http.Request, authCtx *AuthContext) (*AuthenticationResult, error) {
	issuer := buildIssuer(r, authCtx.Pool.ID)

	idToken, accessToken, expiresIn, err := issueTokens(authCtx, issuer, time.Now())
	if err != nil {
		return nil, err
	}

	return &AuthenticationResult{
		AccessToken:  accessToken,
		ExpiresIn:    expiresIn,
		TokenType:    "Bearer",
		RefreshToken: authCtx.RefreshToken,
		IDToken:      idToken,
	}, nil
}
