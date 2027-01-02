package iam

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"unicode/utf8"
)

const (
	maxClientIDLength      = 255
	maxClientIDsPerOIDC    = 100
	clientIDsPerOIDCQuota  = "ClientIdsPerOpenIdConnectProvider"
	clientIDLengthExceeded = "Member must have length less than or equal to 255"
)

// AddClientIDToOpenIDConnectProviderResponse represents an
// AddClientIDToOpenIDConnectProvider response.
type AddClientIDToOpenIDConnectProviderResponse struct {
	ResponseMetadata ResponseMetadata `xml:"ResponseMetadata"`
}

// RemoveClientIDFromOpenIDConnectProviderResponse represents a
// RemoveClientIDFromOpenIDConnectProvider response.
type RemoveClientIDFromOpenIDConnectProviderResponse struct {
	ResponseMetadata ResponseMetadata `xml:"ResponseMetadata"`
}

// AddOIDCClientID adds an audience to a provider; adding one it already has
// changes nothing.
func (s *MemoryStorage) AddOIDCClientID(_ context.Context, arn, clientID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	provider, ok := s.OIDCProviders[arn]
	if !ok {
		return noSuchProvider(arn)
	}

	if slices.Contains(provider.ClientIDList, clientID) {
		return nil
	}

	if len(provider.ClientIDList) >= maxClientIDsPerOIDC {
		return &Error{
			Code:    errLimitExceeded,
			Message: fmt.Sprintf("Cannot exceed quota for %s: %d", clientIDsPerOIDCQuota, maxClientIDsPerOIDC),
		}
	}

	provider.ClientIDList = append(provider.ClientIDList, clientID)

	s.saveLocked()

	return nil
}

// RemoveOIDCClientID removes an audience from a provider; removing one it does
// not have changes nothing.
func (s *MemoryStorage) RemoveOIDCClientID(_ context.Context, arn, clientID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	provider, ok := s.OIDCProviders[arn]
	if !ok {
		return noSuchProvider(arn)
	}

	if i := slices.Index(provider.ClientIDList, clientID); i >= 0 {
		provider.ClientIDList = slices.Delete(provider.ClientIDList, i, i+1)

		s.saveLocked()
	}

	return nil
}

// AddClientIDToOpenIDConnectProvider handles the
// AddClientIDToOpenIDConnectProvider action.
func (s *Service) AddClientIDToOpenIDConnectProvider(w http.ResponseWriter, r *http.Request) {
	arn, clientID, ok := clientIDParams(w, r)
	if !ok {
		return
	}

	if err := s.storage.AddOIDCClientID(r.Context(), arn, clientID); err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, AddClientIDToOpenIDConnectProviderResponse{ResponseMetadata: newMetadata()})
}

// RemoveClientIDFromOpenIDConnectProvider handles the
// RemoveClientIDFromOpenIDConnectProvider action.
func (s *Service) RemoveClientIDFromOpenIDConnectProvider(w http.ResponseWriter, r *http.Request) {
	arn, clientID, ok := clientIDParams(w, r)
	if !ok {
		return
	}

	if err := s.storage.RemoveOIDCClientID(r.Context(), arn, clientID); err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, RemoveClientIDFromOpenIDConnectProviderResponse{ResponseMetadata: newMetadata()})
}

// clientIDParams reads the provider and audience a request names, and answers
// the request itself when either is not usable.
func clientIDParams(w http.ResponseWriter, r *http.Request) (arn, clientID string, ok bool) {
	arn, clientID = getFormValue(r, "OpenIDConnectProviderArn"), getFormValue(r, "ClientID")

	var arnErr, idErr *Error

	if arn == "" {
		arnErr = missingParam("OpenIDConnectProviderArn")
	}

	switch {
	case clientID == "":
		idErr = missingParam("ClientID")
	case utf8.RuneCountInString(clientID) > maxClientIDLength:
		idErr = validationFailure("ClientID", clientID, clientIDLengthExceeded)
	}

	return arn, clientID, checkParams(w, arnErr, idErr)
}
