package cognito

import (
	"context"
	"fmt"
	"net/http"
	"time"
)

// The parameters of a sign-in that names its user.
const (
	paramUsername     = "USERNAME"
	paramPassword     = "PASSWORD"
	paramRefreshToken = "REFRESH_TOKEN"
)

// authRequest is a request to start signing in.
type authRequest struct {
	flow       AuthFlowType
	clientID   string
	parameters map[string]string
	// admin reports that the request is AdminInitiateAuth, which names the pool
	// of the client too.
	admin      bool
	userPoolID string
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
		flow: AuthFlowType(req.AuthFlow), clientID: req.ClientID, parameters: req.AuthParameters,
		admin: true, userPoolID: req.UserPoolID,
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

	if req.admin && client.UserPoolID != req.userPoolID {
		return nil, unknownClient(req.clientID)
	}

	if !req.supported() {
		return nil, invalidParameter(fmt.Sprintf("%s is not supported by this operation", req.flow))
	}

	if !client.allows(req.flow) {
		return nil, invalidParameter(fmt.Sprintf("%s flow not enabled for this client", req.flow))
	}

	// Before the secret hash, which is made over the username.
	if err := req.require(flowParameters(req.flow)...); err != nil {
		return nil, err
	}

	refresh := req.flow == AuthFlowRefreshTokenAuth || req.flow == AuthFlowRefreshToken
	hash := req.parameters[paramClientHash]

	if !refresh {
		if err := client.checkSecretHash(hash, req.parameters[paramUsername]); err != nil {
			return nil, err
		}
	}

	authCtx, err := s.runFlow(ctx, req)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", req.flow, err)
	}

	// A refresh need not name its user, so the hash is over the one of the token.
	if refresh {
		if err := client.checkSecretHash(hash, authCtx.User.Username, authCtx.User.Sub); err != nil {
			return nil, err
		}
	}

	return authCtx, nil
}

// runFlow passes the request on to what the storage does for its flow.
func (s *Service) runFlow(ctx context.Context, req authRequest) (authCtx *AuthContext, err error) {
	username := req.parameters[paramUsername]

	switch req.flow {
	case AuthFlowRefreshTokenAuth, AuthFlowRefreshToken:
		authCtx, err = s.storage.RefreshAuth(ctx, req.clientID, req.parameters[paramRefreshToken])
	case AuthFlowUserSRPAuth:
		authCtx, err = s.storage.StartSRP(ctx, req.clientID, username, req.parameters[paramSRPA])
	case AuthFlowUserPasswordAuth, AuthFlowAdminUserPasswordAuth, AuthFlowAdminNoSRPAuth:
		authCtx, err = s.storage.Authenticate(ctx, req.clientID, username, req.parameters[paramPassword])
	case AuthFlowCustomAuth:
		err = invalidParameter("kumo does not run custom authentication")
	}

	if err != nil {
		return nil, fmt.Errorf("sign in: %w", err)
	}

	return authCtx, nil
}

// writeAuth responds to a sign-in with the tokens for authCtx, or with err.
func writeAuth(w http.ResponseWriter, r *http.Request, authCtx *AuthContext, err error) {
	if err != nil {
		handleError(w, err)

		return
	}

	if challenge := authCtx.Challenge; challenge != nil {
		writeResponse(w, &InitiateAuthResponse{
			ChallengeName: string(challenge.Name), Session: challenge.Session, ChallengeParameters: challenge.Parameters,
		})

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
