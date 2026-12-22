package eventbridge

import (
	"net/http"
	"strings"
)

// Authorization types of a connection whose credentials kumo sends.
const (
	authorizationAPIKey = "API_KEY"
	authorizationBasic  = "BASIC"
)

// authorize adds the credentials of the API_KEY or BASIC connection named by
// connectionARN to req. The request is left as it is when the connection does
// not exist or authorizes another way. The credentials must not be logged.
func (s *MemoryStorage) authorize(req *http.Request, connectionARN string) {
	_, name, ok := strings.Cut(connectionARN, ":connection/")
	if !ok {
		return
	}

	// AWS ends a connection ARN with an identifier after the name.
	name, _, _ = strings.Cut(name, "/")

	s.mu.RLock()
	defer s.mu.RUnlock()

	conn, ok := s.Connections[name]
	if !ok {
		return
	}

	switch params := conn.AuthParameters; {
	case conn.AuthorizationType == authorizationAPIKey && params.APIKeyAuthParameters != nil:
		req.Header.Set(params.APIKeyAuthParameters.APIKeyName, params.APIKeyAuthParameters.APIKeyValue)
	case conn.AuthorizationType == authorizationBasic && params.BasicAuthParameters != nil:
		req.SetBasicAuth(params.BasicAuthParameters.Username, params.BasicAuthParameters.Password)
	}
}
