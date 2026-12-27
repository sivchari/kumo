package lambda

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
)

// maxVersionsPerPage is the most versions one ListVersionsByFunction response
// holds, whatever MaxItems asks for.
const maxVersionsPerPage = 50

// PublishVersion handles the PublishVersion API.
func (s *Service) PublishVersion(w http.ResponseWriter, r *http.Request) {
	name := extractFunctionNameForListChild(r.URL.Path, "versions")
	if name == "" {
		writeFunctionError(w, ErrInvalidParameterValue, "FunctionName is required", http.StatusBadRequest)

		return
	}

	var req PublishVersionRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
		writeFunctionError(w, ErrInvalidParameterValue, "Invalid request body", http.StatusBadRequest)

		return
	}

	version, err := s.storage.PublishVersion(r.Context(), name, &req)
	if err != nil {
		handleFunctionError(w, err)

		return
	}

	writeJSONResponse(w, http.StatusCreated, functionToConfiguration(version))
}

// ListVersionsByFunction handles the ListVersionsByFunction API: $LATEST
// first, then the published versions from the oldest.
func (s *Service) ListVersionsByFunction(w http.ResponseWriter, r *http.Request) {
	name := extractFunctionNameForListChild(r.URL.Path, "versions")
	if name == "" {
		writeFunctionError(w, ErrInvalidParameterValue, "FunctionName is required", http.StatusBadRequest)

		return
	}

	maxItems, ok := parseListMaxItems(w, r, maxVersionsPerPage)
	if !ok {
		return
	}

	versions, err := s.storage.ListVersionsByFunction(r.Context(), name)
	if err != nil {
		handleFunctionError(w, err)

		return
	}

	page, nextMarker := pageAfter(versions, versionOrder, r.URL.Query().Get("Marker"), maxItems, maxVersionsPerPage)
	resp := listVersionsByFunctionResponse{
		Versions:   make([]*FunctionConfiguration, 0, len(page)),
		NextMarker: nextMarker,
	}

	for _, version := range page {
		resp.Versions = append(resp.Versions, functionToConfiguration(version))
	}

	writeJSONResponse(w, http.StatusOK, resp)
}

// versionOrder is the sort key of a version: $LATEST sorts before the numbers,
// and the numbers by value.
func versionOrder(fn *Function) string {
	number := fn.Version
	if number == latestVersion {
		number = "0"
	}

	return fmt.Sprintf("%020s", number)
}
