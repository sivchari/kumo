package lambda

import (
	"encoding/json"
	"net/http"
	"strings"
)

// maxAliasesPerPage is the most aliases one ListAliases response holds,
// whatever MaxItems asks for.
const maxAliasesPerPage = 50

const pathSegmentAliases = "aliases"

// CreateAlias handles the CreateAlias API.
func (s *Service) CreateAlias(w http.ResponseWriter, r *http.Request) {
	name := extractFunctionNameForListChild(r.URL.Path, pathSegmentAliases)
	if name == "" {
		writeFunctionError(w, ErrInvalidParameterValue, "FunctionName is required", http.StatusBadRequest)

		return
	}

	var req CreateAliasRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeFunctionError(w, ErrInvalidParameterValue, "Invalid request body", http.StatusBadRequest)

		return
	}

	alias, err := s.storage.CreateAlias(r.Context(), name, &req)
	if err != nil {
		handleFunctionError(w, err)

		return
	}

	writeJSONResponse(w, http.StatusCreated, alias)
}

// GetAlias handles the GetAlias API.
func (s *Service) GetAlias(w http.ResponseWriter, r *http.Request) {
	name, aliasName, ok := aliasTarget(w, r)
	if !ok {
		return
	}

	alias, err := s.storage.GetAlias(r.Context(), name, aliasName)
	if err != nil {
		handleFunctionError(w, err)

		return
	}

	writeJSONResponse(w, http.StatusOK, alias)
}

// UpdateAlias handles the UpdateAlias API.
func (s *Service) UpdateAlias(w http.ResponseWriter, r *http.Request) {
	name, aliasName, ok := aliasTarget(w, r)
	if !ok {
		return
	}

	var req UpdateAliasRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeFunctionError(w, ErrInvalidParameterValue, "Invalid request body", http.StatusBadRequest)

		return
	}

	alias, err := s.storage.UpdateAlias(r.Context(), name, aliasName, &req)
	if err != nil {
		handleFunctionError(w, err)

		return
	}

	writeJSONResponse(w, http.StatusOK, alias)
}

// DeleteAlias handles the DeleteAlias API.
func (s *Service) DeleteAlias(w http.ResponseWriter, r *http.Request) {
	name, aliasName, ok := aliasTarget(w, r)
	if !ok {
		return
	}

	if err := s.storage.DeleteAlias(r.Context(), name, aliasName); err != nil {
		handleFunctionError(w, err)

		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// ListAliases handles the ListAliases API, in name order.
func (s *Service) ListAliases(w http.ResponseWriter, r *http.Request) {
	name := extractFunctionNameForListChild(r.URL.Path, pathSegmentAliases)
	if name == "" {
		writeFunctionError(w, ErrInvalidParameterValue, "FunctionName is required", http.StatusBadRequest)

		return
	}

	maxItems, ok := parseListMaxItems(w, r, maxAliasesPerPage)
	if !ok {
		return
	}

	query := r.URL.Query()

	aliases, err := s.storage.ListAliases(r.Context(), name, query.Get("FunctionVersion"))
	if err != nil {
		handleFunctionError(w, err)

		return
	}

	page, nextMarker := pageAfter(aliases, func(a *AliasConfiguration) string { return a.Name },
		query.Get("Marker"), maxItems, maxAliasesPerPage)

	writeJSONResponse(w, http.StatusOK, listAliasesResponse{Aliases: page, NextMarker: nextMarker})
}

// aliasTarget returns the FunctionName and alias name of a
// /functions/{name}/aliases/{alias} path. It writes the error response and
// returns false when either is missing.
func aliasTarget(w http.ResponseWriter, r *http.Request) (string, string, bool) {
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	for i, p := range parts {
		if p == pathSegmentFunctions && i+3 < len(parts) && parts[i+2] == pathSegmentAliases {
			return parts[i+1], parts[i+3], true
		}
	}

	writeFunctionError(w, ErrInvalidParameterValue, "FunctionName and Name are required", http.StatusBadRequest)

	return "", "", false
}
