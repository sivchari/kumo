package secretsmanager

import (
	"context"
	"encoding/base64"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
)

const (
	defaultListSecrets = 100
	maxListSecrets     = 100
	maxFilters         = 10
	maxFilterValues    = 10
	maxFilterValueLen  = 512
	maxNextTokenLength = 4096

	pageOffsetPrefix = "kumo-offset:"

	errInvalidNextToken = "InvalidNextTokenException"

	filterDescription   = "description"
	filterName          = "name"
	filterTagKey        = "tag-key"
	filterTagValue      = "tag-value"
	filterPrimaryRegion = "primary-region"
	filterOwningService = "owning-service"
	filterAll           = "all"

	sortByCreatedDate      = "created-date"
	sortByLastAccessedDate = "last-accessed-date"
	sortByLastChangedDate  = "last-changed-date"
	sortByName             = "name"
	sortAsc                = "asc"
	sortDesc               = "desc"
)

// filterValuePattern is the documented pattern of a Filter value.
var filterValuePattern = regexp.MustCompile(`^!?[a-zA-Z0-9 :_@/+=.\-!]*$`)

// SecretQuery selects and orders the secrets ListSecrets and
// BatchGetSecretValue return.
type SecretQuery struct {
	Filters                []Filter
	MaxResults             int
	NextToken              string
	SortBy                 string
	SortOrder              string
	IncludePlannedDeletion bool
}

// encodePageToken returns the opaque token that resumes a listing at offset.
func encodePageToken(offset int) string {
	return base64.RawURLEncoding.EncodeToString([]byte(pageOffsetPrefix + strconv.Itoa(offset)))
}

// decodePageToken returns the offset a token resumes at.
func decodePageToken(token string, total int) (int, error) {
	if token == "" {
		return 0, nil
	}

	raw, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil {
		return 0, newError(errInvalidNextToken, "The NextToken value is invalid.")
	}

	offset, err := strconv.Atoi(strings.TrimPrefix(string(raw), pageOffsetPrefix))
	if err != nil || !strings.HasPrefix(string(raw), pageOffsetPrefix) || offset < 0 || offset > total {
		return 0, newError(errInvalidNextToken, "The NextToken value is invalid.")
	}

	return offset, nil
}

// paginate returns the half-open range of items for one page and the token for
// the next page, which is empty on the last page.
func paginate(total, maxResults int, token string) (start, end int, next string, err error) {
	start, err = decodePageToken(token, total)
	if err != nil {
		return 0, 0, "", err
	}

	end = min(start+maxResults, total)

	if end < total {
		next = encodePageToken(end)
	}

	return start, end, next, nil
}

// validateQuery checks the filter and sort parameters of a listing.
func validateQuery(q *SecretQuery) error {
	if !slices.Contains([]string{"", sortByCreatedDate, sortByLastAccessedDate, sortByLastChangedDate, sortByName}, q.SortBy) {
		return newError(errInvalidParameter, "SortBy must be one of created-date, last-accessed-date, last-changed-date, name.")
	}

	if !slices.Contains([]string{"", sortAsc, sortDesc}, q.SortOrder) {
		return newError(errInvalidParameter, "SortOrder must be asc or desc.")
	}

	return validateFilters(q.Filters)
}

// validateFilters checks filter keys and values against the documented limits.
func validateFilters(filters []Filter) error {
	if len(filters) > maxFilters {
		return newError(errInvalidParameter, "Filters can have at most %d items.", maxFilters)
	}

	validKeys := []string{filterDescription, filterName, filterTagKey, filterTagValue, filterPrimaryRegion, filterOwningService, filterAll}

	for _, f := range filters {
		if !slices.Contains(validKeys, f.Key) {
			return newError(errInvalidParameter, "Filter key %q is not valid.", f.Key)
		}

		if len(f.Values) == 0 || len(f.Values) > maxFilterValues {
			return newError(errInvalidParameter, "A filter must have between 1 and %d values.", maxFilterValues)
		}

		for _, v := range f.Values {
			if len(v) > maxFilterValueLen || !filterValuePattern.MatchString(v) {
				return newError(errInvalidParameter, "Filter value %q is not valid.", v)
			}
		}
	}

	return nil
}

// matchesFilters reports whether a secret satisfies every filter.
func matchesFilters(secret *Secret, filters []Filter) bool {
	for _, f := range filters {
		if !matchesFilter(secret, f) {
			return false
		}
	}

	return true
}

// matchesFilter applies one filter. Plain values are alternatives (any one
// matches); values prefixed with ! each exclude the secrets they match.
func matchesFilter(secret *Secret, f Filter) bool {
	var included, anyIncluded bool

	for _, raw := range f.Values {
		negate := strings.HasPrefix(raw, "!")
		value := strings.TrimPrefix(raw, "!")
		matched := secretMatches(secret, f.Key, value)

		switch {
		case negate && matched:
			return false
		case !negate:
			anyIncluded = true
			included = included || matched
		}
	}

	return !anyIncluded || included
}

// secretMatches reports whether one filter value matches the attribute the key
// names. Matching is by prefix; description and all ignore case.
func secretMatches(secret *Secret, key, value string) bool {
	switch key {
	case filterDescription:
		return hasPrefixFold(secret.Description, value)
	case filterName:
		return strings.HasPrefix(secret.Name, value)
	case filterTagKey:
		return slices.ContainsFunc(secret.Tags, func(t Tag) bool { return strings.HasPrefix(t.Key, value) })
	case filterTagValue:
		return slices.ContainsFunc(secret.Tags, func(t Tag) bool { return strings.HasPrefix(t.Value, value) })
	case filterPrimaryRegion:
		return strings.HasPrefix(secret.PrimaryRegion, value)
	case filterOwningService:
		return strings.HasPrefix(secret.OwningService, value)
	case filterAll:
		return matchesAllWords(secret, value)
	default:
		return false
	}
}

// matchesAllWords reports whether every word of value is a case-insensitive
// prefix of some word in a searchable attribute of the secret.
func matchesAllWords(secret *Secret, value string) bool {
	attrs := make([]string, 0, 4+2*len(secret.Tags))
	attrs = append(attrs, secret.Name, secret.Description, secret.PrimaryRegion, secret.OwningService)

	for _, t := range secret.Tags {
		attrs = append(attrs, t.Key, t.Value)
	}

	words := make([]string, 0, len(attrs))

	for _, a := range attrs {
		words = append(words, strings.FieldsFunc(a, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })...)
	}

	for _, word := range strings.Fields(value) {
		if !slices.ContainsFunc(words, func(w string) bool { return hasPrefixFold(w, word) }) {
			return false
		}
	}

	return true
}

// hasPrefixFold is strings.HasPrefix ignoring case.
func hasPrefixFold(s, prefix string) bool {
	return len(s) >= len(prefix) && strings.EqualFold(s[:len(prefix)], prefix)
}

// sortSecrets orders secrets by the requested attribute, ties broken by name.
func sortSecrets(secrets []*Secret, sortBy, sortOrder string) {
	if sortBy == "" {
		sortBy = sortByCreatedDate
	}

	key := func(s *Secret) time.Time {
		switch sortBy {
		case sortByLastAccessedDate:
			if s.LastAccessedDate != nil {
				return *s.LastAccessedDate
			}

			return time.Time{}
		case sortByLastChangedDate:
			return s.LastChangedDate
		default:
			return s.CreatedDate
		}
	}

	slices.SortFunc(secrets, func(a, b *Secret) int {
		var c int
		if sortBy == sortByName {
			c = strings.Compare(a.Name, b.Name)
		} else {
			c = key(a).Compare(key(b))
		}

		if c == 0 {
			c = strings.Compare(a.Name, b.Name)
		}

		if sortOrder == sortDesc {
			return -c
		}

		return c
	})
}

// SearchSecrets returns one page of the secrets matching the query.
func (m *MemoryStorage) SearchSecrets(_ context.Context, q *SecretQuery) ([]*Secret, string, error) {
	if err := validateQuery(q); err != nil {
		return nil, "", err
	}

	m.mu.RLock()
	defer m.mu.RUnlock()

	matched := m.matchingLocked(q.Filters, q.IncludePlannedDeletion)

	sortSecrets(matched, q.SortBy, q.SortOrder)

	maxResults := q.MaxResults
	if maxResults <= 0 {
		maxResults = defaultListSecrets
	}

	start, end, next, err := paginate(len(matched), maxResults, q.NextToken)
	if err != nil {
		return nil, "", err
	}

	page := make([]*Secret, 0, end-start)
	for _, secret := range matched[start:end] {
		page = append(page, secret.clone())
	}

	return page, next, nil
}

// matchingLocked returns the live secrets that satisfy the filters. The caller
// must hold the lock and must not retain the pointers past it.
func (m *MemoryStorage) matchingLocked(filters []Filter, includePlannedDeletion bool) []*Secret {
	matched := make([]*Secret, 0, len(m.Secrets))

	for _, secret := range m.Secrets {
		if m.expired(secret) || (secret.DeletedDate != nil && !includePlannedDeletion) {
			continue
		}

		if matchesFilters(secret, filters) {
			matched = append(matched, secret)
		}
	}

	return matched
}

// ListSecrets returns secrets in the default order.
func (m *MemoryStorage) ListSecrets(ctx context.Context, maxResults int, nextToken string, includePlannedDeletion bool) ([]*Secret, string, error) {
	return m.SearchSecrets(ctx, &SecretQuery{
		MaxResults:             maxResults,
		NextToken:              nextToken,
		IncludePlannedDeletion: includePlannedDeletion,
	})
}

// validPageSize answers with InvalidParameterException when MaxResults is
// outside 1..limit. A nil MaxResults selects the default.
func validPageSize(w http.ResponseWriter, maxResults *int, limit int) (int, bool) {
	if maxResults == nil {
		return 0, true
	}

	if *maxResults < 1 || *maxResults > limit {
		writeSecretsManagerError(w, errInvalidParameter,
			"MaxResults must be between 1 and "+strconv.Itoa(limit)+".", http.StatusBadRequest)

		return 0, false
	}

	return *maxResults, true
}

// validNextToken answers with InvalidParameterException when a non-empty
// NextToken is longer than the documented limit.
func validNextToken(w http.ResponseWriter, token string) bool {
	if len(token) > maxNextTokenLength {
		writeSecretsManagerError(w, errInvalidParameter, "NextToken must be at most 4096 characters.", http.StatusBadRequest)

		return false
	}

	return true
}

// ListSecrets handles the ListSecrets action.
func (s *Service) ListSecrets(w http.ResponseWriter, r *http.Request) {
	var req ListSecretsRequest
	if !decodeRequest(w, r, &req) || !validNextToken(w, req.NextToken) {
		return
	}

	maxResults, ok := validPageSize(w, req.MaxResults, maxListSecrets)
	if !ok {
		return
	}

	secrets, nextToken, err := s.storage.SearchSecrets(r.Context(), &SecretQuery{
		Filters:                req.Filters,
		MaxResults:             maxResults,
		NextToken:              req.NextToken,
		SortBy:                 req.SortBy,
		SortOrder:              req.SortOrder,
		IncludePlannedDeletion: req.IncludePlannedDeletion,
	})
	if err != nil {
		writeStorageError(w, err)

		return
	}

	writeJSONResponse(w, ListSecretsResponse{
		SecretList: convertSecretsToListEntries(secrets),
		NextToken:  nextToken,
	})
}
