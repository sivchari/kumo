package apigateway

import (
	"log/slog"
	"net/http"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/sivchari/kumo/internal/service/execapi"
)

// The values of the token_use claim Cognito puts in its tokens.
const (
	claimTokenUse  = "token_use"
	tokenUseID     = "id"
	tokenUseAccess = "access"
)

// authorizeCognito checks the token of a COGNITO_USER_POOLS method. It returns
// 0, having set resolved.authorizer, or the HTTP status to return instead.
//
// https://docs.aws.amazon.com/apigateway/latest/developerguide/apigateway-integrate-with-cognito.html
func (s *Service) authorizeCognito(r *http.Request, apiID string, resolved *resolvedTarget) int {
	authorizer, err := s.storage.GetAuthorizer(r.Context(), apiID, resolved.method.AuthorizerID)
	if err != nil || authorizer.Type != authorizerTypeCognito {
		slog.Error("execute-api: no COGNITO_USER_POOLS authorizer",
			"apiId", apiID, "authorizerId", resolved.method.AuthorizerID)

		return http.StatusInternalServerError
	}

	raw, status := identityToken(r, authorizer)
	if status != 0 {
		return status
	}

	token, ok := execapi.ParseJWT(strings.TrimPrefix(raw, "Bearer "))
	if !ok || !token.Current(time.Now()) || !ofUserPool(token, authorizer.ProviderARNs) ||
		!token.SignatureAccepted(r.Context(), token.Claim("iss")) ||
		!permits(authorizer, resolved.method.AuthorizationScopes, token) {
		return http.StatusUnauthorized
	}

	resolved.authorizer = &execapi.AuthorizerContext{REST: map[string]any{"claims": token.StringClaims()}}

	return 0
}

// ofUserPool reports whether the token's issuer is one of the user pools, whose
// ID ends both its ARN and its issuer. Without ARNs any issuer is taken.
func ofUserPool(token *execapi.JWT, providerARNs []string) bool {
	pool := path.Base(token.Claim("iss"))

	return len(providerARNs) == 0 ||
		slices.ContainsFunc(providerARNs, func(arn string) bool { return path.Base(arn) == pool })
}

// permits reports whether the token is of the kind the method takes: an ID
// token whose audience passes the authorizer's validation expression when it has
// no authorization scopes, otherwise an access token with one of them.
func permits(authorizer *Authorizer, scopes []string, token *execapi.JWT) bool {
	use := token.Claim(claimTokenUse)

	if len(scopes) == 0 {
		return use != tokenUseAccess && validIdentity(authorizer.IdentityValidationExpression, token.Claim("aud"))
	}

	return use != tokenUseID &&
		slices.ContainsFunc(token.Scopes(), func(scope string) bool { return slices.Contains(scopes, scope) })
}
