package eventbridge

import (
	"cmp"
	"context"
	"net/http"
	"slices"
	"strings"
	"time"
)

// ListConnections handles the ListConnections API.
func (s *Service) ListConnections(w http.ResponseWriter, r *http.Request) {
	var req ListConnectionsRequest
	if !decodeEventBridgeRequest(w, r, &req) {
		return
	}

	limit, ok := pageLimit(w, req.Limit)
	if !ok {
		return
	}

	connections, nextToken, err := s.storage.ListConnections(r.Context(), req.NamePrefix, req.ConnectionState, limit, req.NextToken)
	if err != nil {
		handleError(w, err)

		return
	}

	summaries := make([]ConnectionSummary, len(connections))

	for i, conn := range connections {
		summaries[i] = ConnectionSummary{
			Name:               conn.Name,
			ConnectionArn:      conn.Arn,
			ConnectionState:    conn.ConnectionState,
			AuthorizationType:  conn.AuthorizationType,
			CreationTime:       float64(conn.CreationTime.Unix()),
			LastModifiedTime:   float64(conn.LastModifiedTime.Unix()),
			LastAuthorizedTime: float64(conn.LastAuthorizedTime.Unix()),
		}
	}

	writeResponse(w, &ListConnectionsResponse{Connections: summaries, NextToken: nextToken})
}

// UpdateConnection handles the UpdateConnection API.
func (s *Service) UpdateConnection(w http.ResponseWriter, r *http.Request) {
	var req UpdateConnectionRequest
	if !decodeEventBridgeRequest(w, r, &req) {
		return
	}

	conn, err := s.storage.UpdateConnection(r.Context(), &req)
	if err != nil {
		handleError(w, err)

		return
	}

	writeConnectionState(w, conn, conn.ConnectionState)
}

// DeauthorizeConnection handles the DeauthorizeConnection API.
func (s *Service) DeauthorizeConnection(w http.ResponseWriter, r *http.Request) {
	var req DeauthorizeConnectionRequest
	if !decodeEventBridgeRequest(w, r, &req) {
		return
	}

	conn, err := s.storage.DeauthorizeConnection(r.Context(), req.Name)
	if err != nil {
		handleError(w, err)

		return
	}

	// The service answers while it is still removing the authorization.
	writeConnectionState(w, conn, connectionDeauthorizing)
}

func writeConnectionState(w http.ResponseWriter, conn *Connection, state string) {
	writeResponse(w, &ConnectionStateResponse{
		ConnectionArn:      conn.Arn,
		ConnectionState:    state,
		CreationTime:       float64(conn.CreationTime.Unix()),
		LastModifiedTime:   float64(conn.LastModifiedTime.Unix()),
		LastAuthorizedTime: float64(conn.LastAuthorizedTime.Unix()),
	})
}

// ListAPIDestinations handles the ListApiDestinations API.
func (s *Service) ListAPIDestinations(w http.ResponseWriter, r *http.Request) {
	var req ListAPIDestinationsRequest
	if !decodeEventBridgeRequest(w, r, &req) {
		return
	}

	limit, ok := pageLimit(w, req.Limit)
	if !ok {
		return
	}

	destinations, nextToken, err := s.storage.ListAPIDestinations(r.Context(), req.NamePrefix, req.ConnectionArn, limit, req.NextToken)
	if err != nil {
		handleError(w, err)

		return
	}

	summaries := make([]APIDestinationSummary, len(destinations))

	for i, dest := range destinations {
		summaries[i] = APIDestinationSummary{
			Name:                         dest.Name,
			APIDestinationArn:            dest.Arn,
			APIDestinationState:          dest.APIDestinationState,
			ConnectionArn:                dest.ConnectionArn,
			InvocationEndpoint:           dest.InvocationEndpoint,
			HTTPMethod:                   dest.HTTPMethod,
			InvocationRateLimitPerSecond: dest.InvocationRateLimitPerSecond,
			CreationTime:                 float64(dest.CreationTime.Unix()),
			LastModifiedTime:             float64(dest.LastModifiedTime.Unix()),
		}
	}

	writeResponse(w, &ListAPIDestinationsResponse{APIDestinations: summaries, NextToken: nextToken})
}

// UpdateAPIDestination handles the UpdateApiDestination API.
func (s *Service) UpdateAPIDestination(w http.ResponseWriter, r *http.Request) {
	var req UpdateAPIDestinationRequest
	if !decodeEventBridgeRequest(w, r, &req) {
		return
	}

	dest, err := s.storage.UpdateAPIDestination(r.Context(), &req)
	if err != nil {
		handleError(w, err)

		return
	}

	writeResponse(w, &UpdateAPIDestinationResponse{
		APIDestinationArn:   dest.Arn,
		APIDestinationState: dest.APIDestinationState,
		CreationTime:        float64(dest.CreationTime.Unix()),
		LastModifiedTime:    float64(dest.LastModifiedTime.Unix()),
	})
}

// ListConnections lists connections in name order.
func (s *MemoryStorage) ListConnections(_ context.Context, namePrefix, state string, limit int32, nextToken string) ([]*Connection, string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	var connections []*Connection

	for _, conn := range s.Connections {
		if strings.HasPrefix(conn.Name, namePrefix) && (state == "" || conn.ConnectionState == state) {
			connections = append(connections, conn)
		}
	}

	return pageByName(connections, func(c *Connection) string { return c.Name }, limit, nextToken,
		"ListConnections", namePrefix, state)
}

// UpdateConnection changes what the request has of a connection. New
// credentials authorize it again.
func (s *MemoryStorage) UpdateConnection(_ context.Context, req *UpdateConnectionRequest) (*Connection, error) {
	known := []string{"", authorizationAPIKey, authorizationBasic, authorizationOAuth}
	if !slices.Contains(known, req.AuthorizationType) {
		return nil, &ServiceError{Code: errInvalidParameter, Message: "Parameter AuthorizationType is not valid."}
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	conn, exists := s.Connections[req.Name]
	if !exists {
		return nil, &ServiceError{Code: errEventBusNotFound, Message: msgConnectionNotFound}
	}

	// A copy: deliveries hold the stored connection without the lock, and the
	// token of an OAuth connection is kept by the pointer to it.
	updated := *conn
	updated.AuthorizationType = cmp.Or(req.AuthorizationType, conn.AuthorizationType)
	updated.LastModifiedTime = time.Now()

	if req.Description != nil {
		updated.Description = *req.Description
	}

	if err := updateAuthorization(&updated, conn, req.AuthParameters); err != nil {
		return nil, err
	}

	s.replaceConnection(conn, &updated)

	return &updated, nil
}

// updateAuthorization applies the AuthParameters of an update to updated, which
// was old. Another authorization type needs credentials of its own.
func updateAuthorization(updated, old *Connection, params *AuthParameters) error {
	changesType := updated.AuthorizationType != old.AuthorizationType
	if changesType {
		updated.AuthParameters = AuthParameters{InvocationHTTPParameters: old.AuthParameters.InvocationHTTPParameters}
	}

	if params != nil {
		updated.AuthParameters = mergeAuthParameters(updated.AuthParameters, params)
	}

	authorized := hasCredentials(updated.AuthorizationType, updated.AuthParameters)
	if changesType && !authorized {
		return &ServiceError{Code: errInvalidParameter, Message: "AuthParameters has no parameters for " + updated.AuthorizationType + "."}
	}

	if params != nil && authorized {
		updated.ConnectionState = connectionAuthorized
		updated.LastAuthorizedTime = updated.LastModifiedTime
	}

	return nil
}

// mergeAuthParameters returns stored with the members that update has.
func mergeAuthParameters(stored AuthParameters, update *AuthParameters) AuthParameters {
	return AuthParameters{
		APIKeyAuthParameters:     cmp.Or(update.APIKeyAuthParameters, stored.APIKeyAuthParameters),
		BasicAuthParameters:      cmp.Or(update.BasicAuthParameters, stored.BasicAuthParameters),
		OAuthParameters:          cmp.Or(update.OAuthParameters, stored.OAuthParameters),
		InvocationHTTPParameters: cmp.Or(update.InvocationHTTPParameters, stored.InvocationHTTPParameters),
	}
}

// hasCredentials reports whether params has the member of the authorization
// type.
func hasCredentials(authorizationType string, params AuthParameters) bool {
	switch authorizationType {
	case authorizationAPIKey:
		return params.APIKeyAuthParameters != nil
	case authorizationBasic:
		return params.BasicAuthParameters != nil
	case authorizationOAuth:
		return params.OAuthParameters != nil
	default:
		return false
	}
}

// replaceConnection stores updated in place of old and forgets the token of
// old. Must be called under lock.
func (s *MemoryStorage) replaceConnection(old, updated *Connection) {
	s.Connections[updated.Name] = updated
	s.tokens.Delete(old)
	s.saveLocked()
}

// DeauthorizeConnection removes the authorization parameters of a connection.
func (s *MemoryStorage) DeauthorizeConnection(_ context.Context, name string) (*Connection, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	conn, exists := s.Connections[name]
	if !exists {
		return nil, &ServiceError{Code: errEventBusNotFound, Message: msgConnectionNotFound}
	}

	updated := *conn
	updated.AuthParameters = AuthParameters{}
	updated.ConnectionState = connectionDeauthorized
	updated.LastModifiedTime = time.Now()

	s.replaceConnection(conn, &updated)

	return &updated, nil
}

// ListAPIDestinations lists API destinations in name order.
func (s *MemoryStorage) ListAPIDestinations(
	_ context.Context, namePrefix, connectionARN string, limit int32, nextToken string,
) ([]*APIDestination, string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	var destinations []*APIDestination

	for _, dest := range s.APIDestinations {
		usesConnection := connectionARN == "" || connectionName(dest.ConnectionArn) == connectionName(connectionARN)
		if strings.HasPrefix(dest.Name, namePrefix) && usesConnection {
			destinations = append(destinations, dest)
		}
	}

	return pageByName(destinations, func(d *APIDestination) string { return d.Name }, limit, nextToken,
		"ListApiDestinations", namePrefix, connectionARN)
}

// UpdateAPIDestination changes what the request has of an API destination.
func (s *MemoryStorage) UpdateAPIDestination(_ context.Context, req *UpdateAPIDestinationRequest) (*APIDestination, error) {
	if req.HTTPMethod != "" && !slices.Contains(apiDestinationMethods(), req.HTTPMethod) {
		return nil, &ServiceError{Code: errInvalidParameter, Message: "Parameter HttpMethod is not valid."}
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	dest, exists := s.APIDestinations[req.Name]
	if !exists {
		return nil, &ServiceError{Code: errEventBusNotFound, Message: msgAPIDestinationNotFound}
	}

	if req.ConnectionArn != "" {
		if _, exists := s.Connections[connectionName(req.ConnectionArn)]; !exists {
			return nil, &ServiceError{Code: errEventBusNotFound, Message: "Connection " + req.ConnectionArn + " does not exist."}
		}
	}

	// A copy: deliveries hold the stored destination without the lock.
	updated := *dest
	updated.ConnectionArn = cmp.Or(req.ConnectionArn, dest.ConnectionArn)
	updated.InvocationEndpoint = cmp.Or(req.InvocationEndpoint, dest.InvocationEndpoint)
	updated.HTTPMethod = cmp.Or(req.HTTPMethod, dest.HTTPMethod)
	updated.InvocationRateLimitPerSecond = cmp.Or(req.InvocationRateLimitPerSecond, dest.InvocationRateLimitPerSecond)
	updated.LastModifiedTime = time.Now()

	if req.Description != nil {
		updated.Description = *req.Description
	}

	s.APIDestinations[req.Name] = &updated

	s.saveLocked()

	return &updated, nil
}

// latestDestination returns the destination of the name of dest as it is now,
// so that a retry follows UpdateApiDestination, or dest once it is gone.
func (s *MemoryStorage) latestDestination(dest *APIDestination) *APIDestination {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if current, exists := s.APIDestinations[dest.Name]; exists {
		return current
	}

	return dest
}
