package eventbridge

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"
)

// Authorization types of a connection.
const (
	authorizationAPIKey = "API_KEY"
	authorizationBasic  = "BASIC"
	authorizationOAuth  = "OAUTH_CLIENT_CREDENTIALS"
)

// States of a connection.
const (
	connectionAuthorized    = "AUTHORIZED"
	connectionDeauthorizing = "DEAUTHORIZING"
	connectionDeauthorized  = "DEAUTHORIZED"
)

// authorization returns the connection that authorizes a delivery, nil when
// there is none, with the token of an OAuth one. A deauthorized connection
// refuses the delivery.
func (s *MemoryStorage) authorization(connectionARN string) (*Connection, string, error) {
	conn := s.connection(connectionARN)
	if conn != nil && conn.ConnectionState == connectionDeauthorized {
		return nil, "", &DeliveryError{Code: errorCodeNoPermissions, Message: "connection is not authorized: " + connectionARN}
	}

	token, err := s.oauthToken(s.deliveryCtx, conn)
	if err != nil {
		return nil, "", err
	}

	return conn, token, nil
}

// withoutSecrets returns the parameters of a connection as the API shows them,
// without the values it never gives back.
func withoutSecrets(params AuthParameters) AuthParameters {
	shown := AuthParameters{InvocationHTTPParameters: withoutSecretValues(params.InvocationHTTPParameters)}

	if apiKey := params.APIKeyAuthParameters; apiKey != nil {
		shown.APIKeyAuthParameters = &APIKeyAuthParameters{APIKeyName: apiKey.APIKeyName}
	}

	if basic := params.BasicAuthParameters; basic != nil {
		shown.BasicAuthParameters = &BasicAuthParameters{Username: basic.Username}
	}

	if oauth := params.OAuthParameters; oauth != nil {
		copied := *oauth
		copied.OAuthHTTPParameters = withoutSecretValues(oauth.OAuthHTTPParameters)

		if client := oauth.ClientParameters; client != nil {
			copied.ClientParameters = &OAuthClientParameters{ClientID: client.ClientID}
		}

		shown.OAuthParameters = &copied
	}

	return shown
}

// withoutSecretValues returns a copy of params in which the secret parameters
// have no value.
func withoutSecretValues(params *InvocationHTTPParameters) *InvocationHTTPParameters {
	if params == nil {
		return nil
	}

	hide := func(list []ConnectionHTTPParameter) []ConnectionHTTPParameter {
		shown := slices.Clone(list)
		for i := range shown {
			if shown[i].IsSecret {
				shown[i].Value = ""
			}
		}

		return shown
	}

	return &InvocationHTTPParameters{
		HeaderParameters:      hide(params.HeaderParameters),
		QueryStringParameters: hide(params.QueryStringParameters),
		BodyParameters:        hide(params.BodyParameters),
	}
}

// connection returns the connection named by connectionARN, or nil when there
// is none.
func (s *MemoryStorage) connection(connectionARN string) *Connection {
	s.mu.RLock()
	defer s.mu.RUnlock()

	return s.Connections[connectionName(connectionARN)]
}

// connectionName returns the name in a connection ARN, or an empty string for
// anything else.
func connectionName(connectionARN string) string {
	_, name, ok := strings.Cut(connectionARN, ":connection/")
	if !ok {
		return ""
	}

	// AWS ends a connection ARN with an identifier after the name.
	name, _, _ = strings.Cut(name, "/")

	return name
}

// authorize adds to req what conn sends with every invocation: its header and
// query parameters, and its credentials, which win over a parameter of the same
// name. token is the one of an OAuth connection. The credentials must not be
// logged.
func authorize(req *http.Request, conn *Connection, token string) {
	if conn == nil {
		return
	}

	params := conn.AuthParameters
	applyConnectionParameters(req, params.InvocationHTTPParameters)

	switch {
	case conn.AuthorizationType == authorizationAPIKey && params.APIKeyAuthParameters != nil:
		req.Header.Set(params.APIKeyAuthParameters.APIKeyName, params.APIKeyAuthParameters.APIKeyValue)
	case conn.AuthorizationType == authorizationBasic && params.BasicAuthParameters != nil:
		req.SetBasicAuth(params.BasicAuthParameters.Username, params.BasicAuthParameters.Password)
	case token != "":
		req.Header.Set("Authorization", "Bearer "+token)
	}
}

// applyConnectionParameters sets the header and query parameters of a
// connection on req.
func applyConnectionParameters(req *http.Request, params *InvocationHTTPParameters) {
	if params == nil {
		return
	}

	for _, p := range params.HeaderParameters {
		req.Header.Set(p.Key, p.Value)
	}

	if len(params.QueryStringParameters) > 0 {
		query := req.URL.Query()
		for _, p := range params.QueryStringParameters {
			query.Set(p.Key, p.Value)
		}

		req.URL.RawQuery = query.Encode()
	}
}

// withBodyParameters adds the body parameters of conn to a body that is a JSON
// object, and returns any other body as it is.
func withBodyParameters(body []byte, conn *Connection) []byte {
	if conn == nil || conn.AuthParameters.InvocationHTTPParameters == nil {
		return body
	}

	params := conn.AuthParameters.InvocationHTTPParameters.BodyParameters
	if len(params) == 0 {
		return body
	}

	// The values stay as they are written, so that no number loses precision.
	var object map[string]json.RawMessage
	if err := json.Unmarshal(body, &object); err != nil || object == nil {
		return body
	}

	for _, p := range params {
		object[p.Key] = encodeJSON(p.Value)
	}

	return encodeJSON(object)
}

// withoutURL drops the URL from the error of an HTTP client, as its query may
// hold the secrets of a connection and the error is logged and dead-lettered.
func withoutURL(err error) error {
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		return urlErr.Err
	}

	return err
}
