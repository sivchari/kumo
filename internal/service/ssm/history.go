package ssm

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	maxHistoryResults   = 50
	maxLabelsPerVersion = 10
	maxLabelLength      = 100
)

// GetParameterHistory returns a page of the versions of a parameter, oldest
// first. The parameter is named by name or ARN.
func (s *MemoryStorage) GetParameterHistory(_ context.Context, name string, maxResults int, nextToken string) ([]*Parameter, string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	latest, ok := s.Parameters[name]
	if !ok {
		if rest, isARN := s.trimParameterARN(name); isARN {
			latest, ok = s.Parameters[s.nameInARNLocked(rest)]
		}
	}

	if !ok {
		return nil, "", parameterNotFound(name)
	}

	listing, err := listingID("GetParameterHistory", latest.Name)
	if err != nil {
		return nil, "", err
	}

	return pageOfVersions(s.versionsLocked(latest), listing, nextToken, maxResults)
}

// pageOfVersions returns the page of versions that token names in the listing,
// and the token of the next page, which is empty when none follows.
func pageOfVersions(versions []*Parameter, listing, token string, size int) ([]*Parameter, string, error) {
	position, err := decodeNextToken(listing, token)
	if err != nil {
		return nil, "", err
	}

	var from int64

	if position != "" {
		if from, err = strconv.ParseInt(position, 10, 64); err != nil {
			return nil, "", &ParameterError{Type: ErrInvalidNextToken, Message: invalidNextTokenMessage}
		}
	}

	if size == 0 {
		size = maxHistoryResults
	}

	start := sort.Search(len(versions), func(i int) bool { return versions[i].Version >= from })
	end := min(start+size, len(versions))

	next := ""
	if end < len(versions) {
		next = encodeNextToken(listing, strconv.FormatInt(versions[end].Version, 10))
	}

	return versions[start:end], next, nil
}

// LabelParameterVersion attaches labels to a version of a parameter, the latest
// when version is nil, taking them from any other version. It returns the
// labels it does not take and the version it labelled.
func (s *MemoryStorage) LabelParameterVersion(_ context.Context, name string, version *int64, labels []string) ([]string, int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	latest, ok := s.Parameters[name]
	if !ok {
		return nil, 0, parameterNotFound(name)
	}

	if version == nil {
		version = &latest.Version
	}

	target, err := s.versionNumberedLocked(latest, *version)
	if err != nil {
		return nil, 0, err
	}

	valid, invalidLabels := splitLabels(labels)
	attached := append(slices.Clone(target.Labels), without(valid, target.Labels)...)

	if len(attached) > maxLabelsPerVersion {
		return nil, 0, &ParameterError{
			Type:    ErrParameterLabelLimit,
			Message: fmt.Sprintf("A parameter version can have a maximum of %d labels.", maxLabelsPerVersion),
		}
	}

	s.relabelLocked(latest, func(p *Parameter) []string {
		if p.Version == target.Version {
			return attached
		}

		return without(p.Labels, valid)
	})
	s.saveLocked()

	return invalidLabels, target.Version, nil
}

// UnlabelParameterVersion removes labels from a version of a parameter, and
// returns those it removed and those the version does not have.
func (s *MemoryStorage) UnlabelParameterVersion(_ context.Context, name string, version int64, labels []string) ([]string, []string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	latest, ok := s.Parameters[name]
	if !ok {
		return nil, nil, parameterNotFound(name)
	}

	target, err := s.versionNumberedLocked(latest, version)
	if err != nil {
		return nil, nil, err
	}

	unknown := without(labels, target.Labels)
	removed := without(labels, unknown)

	s.relabelLocked(latest, func(p *Parameter) []string {
		if p.Version == target.Version {
			return without(p.Labels, removed)
		}

		return p.Labels
	})
	s.saveLocked()

	return removed, unknown, nil
}

// versionsLocked returns every version of a parameter, oldest first. The caller
// must hold the lock, and may change the slice but not the versions.
func (s *MemoryStorage) versionsLocked(latest *Parameter) []*Parameter {
	return append(slices.Clone(s.History[latest.Name]), latest)
}

// versionNumberedLocked returns the version of the number. The caller must hold
// the lock.
func (s *MemoryStorage) versionNumberedLocked(latest *Parameter, number int64) (*Parameter, error) {
	for _, p := range s.versionsLocked(latest) {
		if p.Version == number {
			return p, nil
		}
	}

	return nil, versionNotFound(latest.Name, strconv.FormatInt(number, 10))
}

// relabelLocked gives every version of a parameter the labels that labelsOf
// returns for it. A changed version is a copy, since readers hold the stored
// ones without the lock. The caller must hold the lock.
func (s *MemoryStorage) relabelLocked(latest *Parameter, labelsOf func(*Parameter) []string) {
	versions := s.versionsLocked(latest)
	for i, p := range versions {
		relabelled := *p
		relabelled.Labels = labelsOf(p)
		versions[i] = &relabelled
	}

	last := len(versions) - 1
	s.History[latest.Name], s.Parameters[latest.Name] = versions[:last], versions[last]
}

// without returns the labels that are not among the dropped ones, each once.
func without(labels, dropped []string) []string {
	kept := []string{}

	for _, label := range labels {
		if !slices.Contains(dropped, label) && !slices.Contains(kept, label) {
			kept = append(kept, label)
		}
	}

	return kept
}

// splitLabels separates the labels a version can carry from those AWS reports
// as invalid, which starts with a number, "aws" or "ssm", or holds other
// characters than a name does.
func splitLabels(labels []string) (valid, invalidLabels []string) {
	valid, invalidLabels = []string{}, []string{}

	for _, label := range labels {
		lower := strings.ToLower(label)

		if strings.HasPrefix(lower, "aws") || strings.HasPrefix(lower, "ssm") || (label[0] >= '0' && label[0] <= '9') ||
			strings.Contains(label, "/") || !parameterNamePattern.MatchString(label) {
			invalidLabels = append(invalidLabels, label)

			continue
		}

		valid = append(valid, label)
	}

	return valid, invalidLabels
}

// validateLabels checks the labels of a request against their documented
// number and length.
func validateLabels(labels []string) error {
	if len(labels) == 0 || len(labels) > maxLabelsPerVersion || slices.ContainsFunc(labels, func(label string) bool {
		return label == "" || utf8.RuneCountInString(label) > maxLabelLength
	}) {
		return invalid("1 validation error detected: Value at 'labels' failed to satisfy constraint: "+
			"Member must have 1 to %d labels of 1 to %d characters", maxLabelsPerVersion, maxLabelLength)
	}

	return nil
}

// GetParameterHistory handles the GetParameterHistory API.
func (s *Service) GetParameterHistory(w http.ResponseWriter, r *http.Request) {
	var req GetParameterHistoryRequest
	if !decodeRequest(w, r, &req) {
		return
	}

	maxResults, ok := pageSize(w, req.MaxResults, maxHistoryResults)
	if !ok {
		return
	}

	versions, nextToken, err := s.storage.GetParameterHistory(r.Context(), req.Name, maxResults, req.NextToken)
	if err != nil {
		handleSSMError(w, err)

		return
	}

	resp := &GetParameterHistoryResponse{
		Parameters: make([]*ParameterHistory, 0, len(versions)),
		NextToken:  nextToken,
	}

	for _, p := range versions {
		resp.Parameters = append(resp.Parameters, parameterToHistory(p, req.WithDecryption))
	}

	writeJSONResponse(w, resp)
}

// LabelParameterVersion handles the LabelParameterVersion API.
func (s *Service) LabelParameterVersion(w http.ResponseWriter, r *http.Request) {
	var req LabelParameterVersionRequest
	if !decodeRequest(w, r, &req) {
		return
	}

	if err := validateLabels(req.Labels); err != nil {
		handleSSMError(w, err)

		return
	}

	invalidLabels, version, err := s.storage.LabelParameterVersion(r.Context(), req.Name, req.ParameterVersion, req.Labels)
	if err != nil {
		handleSSMError(w, err)

		return
	}

	writeJSONResponse(w, &LabelParameterVersionResponse{InvalidLabels: invalidLabels, ParameterVersion: version})
}

// UnlabelParameterVersion handles the UnlabelParameterVersion API.
func (s *Service) UnlabelParameterVersion(w http.ResponseWriter, r *http.Request) {
	var req UnlabelParameterVersionRequest
	if !decodeRequest(w, r, &req) {
		return
	}

	if req.ParameterVersion == nil {
		writeSSMError(w, ErrInvalidParameterValue, "ParameterVersion is required", http.StatusBadRequest)

		return
	}

	if err := validateLabels(req.Labels); err != nil {
		handleSSMError(w, err)

		return
	}

	removed, unknown, err := s.storage.UnlabelParameterVersion(r.Context(), req.Name, *req.ParameterVersion, req.Labels)
	if err != nil {
		handleSSMError(w, err)

		return
	}

	writeJSONResponse(w, &UnlabelParameterVersionResponse{RemovedLabels: removed, InvalidLabels: unknown})
}

// parameterToHistory converts a version to its entry in the history.
func parameterToHistory(p *Parameter, withDecryption bool) *ParameterHistory {
	value := parameterToValue(p, withDecryption)

	return &ParameterHistory{
		Name:             p.Name,
		Type:             p.Type,
		KeyID:            p.keyID(),
		Description:      p.Description,
		Value:            value.Value,
		Version:          p.Version,
		LastModifiedDate: value.LastModifiedDate,
		Labels:           p.Labels,
		Tier:             p.Tier,
		DataType:         p.DataType,
	}
}
