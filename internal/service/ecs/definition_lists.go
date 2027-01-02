package ecs

import (
	"cmp"
	"context"
	"net/http"
	"slices"
	"strconv"
	"strings"
)

const (
	statusDeleteInProgress = "DELETE_IN_PROGRESS"
	statusAll              = "ALL"

	sortDescending = "DESC"

	// maxDeletedDefinitions is how many task definitions one request may delete.
	maxDeletedDefinitions = 10

	msgDefinitionActive = "The specified task definition is still in ACTIVE status. " +
		"Please deregister the target and try again."
)

// ListTaskDefinitionsRequest represents a ListTaskDefinitions request.
type ListTaskDefinitionsRequest struct {
	FamilyPrefix string `json:"familyPrefix,omitempty"`
	Status       string `json:"status,omitempty"`
	Sort         string `json:"sort,omitempty"`
	MaxResults   int    `json:"maxResults,omitempty"`
	NextToken    string `json:"nextToken,omitempty"`
}

// ListTaskDefinitionsResponse represents a ListTaskDefinitions response.
type ListTaskDefinitionsResponse struct {
	TaskDefinitionArns []string `json:"taskDefinitionArns"`
	NextToken          string   `json:"nextToken,omitempty"`
}

// ListTaskDefinitionFamiliesRequest represents a ListTaskDefinitionFamilies
// request.
type ListTaskDefinitionFamiliesRequest struct {
	FamilyPrefix string `json:"familyPrefix,omitempty"`
	Status       string `json:"status,omitempty"`
	MaxResults   int    `json:"maxResults,omitempty"`
	NextToken    string `json:"nextToken,omitempty"`
}

// ListTaskDefinitionFamiliesResponse represents a ListTaskDefinitionFamilies
// response.
type ListTaskDefinitionFamiliesResponse struct {
	Families  []string `json:"families"`
	NextToken string   `json:"nextToken,omitempty"`
}

// DeleteTaskDefinitionsRequest represents a DeleteTaskDefinitions request.
type DeleteTaskDefinitionsRequest struct {
	TaskDefinitions []string `json:"taskDefinitions"`
}

// DeleteTaskDefinitionsResponse represents a DeleteTaskDefinitions response.
type DeleteTaskDefinitionsResponse struct {
	TaskDefinitions []*TaskDefinition `json:"taskDefinitions"`
	Failures        []Failure         `json:"failures"`
}

// compareDefinitionArns orders ARNs of task definitions by family, then by the
// number of the revision.
func compareDefinitionArns(a, b string) int {
	split := func(arn string) (string, int) {
		family, revision, _ := strings.Cut(arn[strings.LastIndex(arn, "/")+1:], ":")
		number, _ := strconv.Atoi(revision)

		return family, number
	}
	familyA, revisionA := split(a)
	familyB, revisionB := split(b)

	return cmp.Or(cmp.Compare(familyA, familyB), cmp.Compare(revisionA, revisionB))
}

// ListTaskDefinitions handles the ListTaskDefinitions action.
func (s *Service) ListTaskDefinitions(w http.ResponseWriter, r *http.Request) {
	var req ListTaskDefinitionsRequest
	if !readRequest(w, r, &req) {
		return
	}

	arns := s.storage.ListTaskDefinitions(r.Context(), req.FamilyPrefix, cmp.Or(req.Status, statusActive))
	order := compareDefinitionArns

	if req.Sort == sortDescending {
		order = func(a, b string) int { return compareDefinitionArns(b, a) }
	}

	slices.SortFunc(arns, order)

	page, next, err := pageOf(arns, req.MaxResults, req.NextToken, maxListed, order)
	if err != nil {
		handleECSError(w, err)

		return
	}

	writeJSONResponse(w, ListTaskDefinitionsResponse{TaskDefinitionArns: page, NextToken: next})
}

// ListTaskDefinitionFamilies handles the ListTaskDefinitionFamilies action.
func (s *Service) ListTaskDefinitionFamilies(w http.ResponseWriter, r *http.Request) {
	var req ListTaskDefinitionFamiliesRequest
	if !readRequest(w, r, &req) {
		return
	}

	families := s.storage.ListTaskDefinitionFamilies(r.Context(), req.FamilyPrefix, cmp.Or(req.Status, statusAll))

	page, next, err := pageOfArns(families, req.MaxResults, req.NextToken, maxListed)
	if err != nil {
		handleECSError(w, err)

		return
	}

	writeJSONResponse(w, ListTaskDefinitionFamiliesResponse{Families: page, NextToken: next})
}

// DeleteTaskDefinitions handles the DeleteTaskDefinitions action.
func (s *Service) DeleteTaskDefinitions(w http.ResponseWriter, r *http.Request) {
	var req DeleteTaskDefinitionsRequest
	if !readRequest(w, r, &req) {
		return
	}

	if len(req.TaskDefinitions) == 0 || len(req.TaskDefinitions) > maxDeletedDefinitions {
		writeECSError(w, errInvalidParameter, "Specify between 1 and 10 task definitions", http.StatusBadRequest)

		return
	}

	for _, ref := range req.TaskDefinitions {
		if !strings.Contains(ref[strings.LastIndex(ref, "/")+1:], ":") {
			writeECSError(w, errInvalidParameter, "Specify the revision of each task definition", http.StatusBadRequest)

			return
		}
	}

	deleted, failures := s.storage.DeleteTaskDefinitions(r.Context(), req.TaskDefinitions)

	writeJSONResponse(w, DeleteTaskDefinitionsResponse{TaskDefinitions: deleted, Failures: failures})
}

// ListTaskDefinitions returns the ARNs of the task definitions of the status,
// of one family if it is given, in no order.
func (m *MemoryStorage) ListTaskDefinitions(_ context.Context, family, status string) []string {
	m.mu.RLock()
	defer m.mu.RUnlock()

	arns := []string{}

	for arn, definition := range m.TaskDefinitions {
		if definition.Status == status && (family == "" || definition.Family == family) {
			arns = append(arns, arn)
		}
	}

	return arns
}

// ListTaskDefinitionFamilies returns the families that begin with the prefix, in
// order. An ACTIVE family has an active revision and an INACTIVE one has none.
func (m *MemoryStorage) ListTaskDefinitionFamilies(_ context.Context, prefix, status string) []string {
	m.mu.RLock()
	defer m.mu.RUnlock()

	families := []string{}

	for family, revisions := range m.TaskDefFamilies {
		active := slices.ContainsFunc(revisions, func(arn string) bool {
			return m.TaskDefinitions[arn].Status == statusActive
		})

		if strings.HasPrefix(family, prefix) && (status == statusAll || active == (status == statusActive)) {
			families = append(families, family)
		}
	}

	slices.Sort(families)

	return families
}

// DeleteTaskDefinitions marks deregistered task definitions to be deleted. The
// revisions stay taken.
func (m *MemoryStorage) DeleteTaskDefinitions(_ context.Context, refs []string) ([]*TaskDefinition, []Failure) {
	m.mu.Lock()
	defer m.mu.Unlock()

	deleted := []*TaskDefinition{}
	failures := []Failure{}

	for _, ref := range refs {
		arn := m.resolveTaskDefinitionArn(ref)
		definition, ok := m.TaskDefinitions[arn]

		switch {
		case !ok:
			failures = append(failures, Failure{Arn: arn, Reason: failureMissing})
		case definition.Status == statusActive:
			failures = append(failures, Failure{Arn: arn, Reason: msgDefinitionActive})
		default:
			definition.Status = statusDeleteInProgress
			definition.DeleteRequestedAt = cmp.Or(definition.DeleteRequestedAt, newTimestamp())
			deleted = append(deleted, definition.reported())
		}
	}

	m.saveLocked()

	return deleted, failures
}
