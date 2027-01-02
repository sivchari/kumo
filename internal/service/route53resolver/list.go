package route53resolver

import (
	"encoding/base64"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

const (
	errInvalidNextToken = "InvalidNextTokenException"

	// maxListResults is both the largest MaxResults and the one a request
	// without MaxResults gets.
	maxListResults = 100

	// nextTokenPrefix marks the tokens kumo gave out.
	nextTokenPrefix = "after:"
)

// filterFields maps the filter names of a list operation, lower-cased and
// without underscores, to the values an item has for them. The API reference
// still allows the old names such as CREATOR_REQUEST_ID.
type filterFields[T any] map[string]func(T) []string

// The filter names that more than one list operation takes.
const (
	filterCreatorRequestID = "creatorrequestid"
	filterName             = "name"
	filterStatus           = "status"
)

var endpointFilters = filterFields[*ResolverEndpoint]{
	filterCreatorRequestID: func(e *ResolverEndpoint) []string { return []string{e.CreatorRequestID} },
	"direction":            func(e *ResolverEndpoint) []string { return []string{e.Direction} },
	"hostvpcid":            func(e *ResolverEndpoint) []string { return []string{e.HostVPCID} },
	"ipaddresscount":       func(e *ResolverEndpoint) []string { return []string{strconv.Itoa(e.IPAddressCount)} },
	filterName:             func(e *ResolverEndpoint) []string { return []string{e.Name} },
	"securitygroupids":     func(e *ResolverEndpoint) []string { return e.SecurityGroupIDs },
	filterStatus:           func(e *ResolverEndpoint) []string { return []string{e.Status} },
}

var ruleFilters = filterFields[*ResolverRule]{
	filterCreatorRequestID: func(r *ResolverRule) []string { return []string{r.CreatorRequestID} },
	"domainname": func(r *ResolverRule) []string {
		// A DELEGATE rule can have none, which must not read as the root domain.
		if r.DomainName == "" {
			return nil
		}

		name := strings.TrimSuffix(r.DomainName, ".")

		return []string{name, name + "."}
	},
	filterName:           func(r *ResolverRule) []string { return []string{r.Name} },
	"resolverendpointid": func(r *ResolverRule) []string { return []string{r.ResolverEndpointID} },
	filterStatus:         func(r *ResolverRule) []string { return []string{r.Status} },
	"type":               func(r *ResolverRule) []string { return []string{r.RuleType} },
}

var associationFilters = filterFields[*ResolverRuleAssociation]{
	filterName:       func(a *ResolverRuleAssociation) []string { return []string{a.Name} },
	"resolverruleid": func(a *ResolverRuleAssociation) []string { return []string{a.ResolverRuleID} },
	filterStatus:     func(a *ResolverRuleAssociation) []string { return []string{a.Status} },
	"vpcid":          func(a *ResolverRuleAssociation) []string { return []string{a.VPCID} },
}

// filterItems keeps the items that have, for every filter, one of its values.
func filterItems[T any](items []T, fields filterFields[T], filters []Filter) ([]T, error) {
	for _, filter := range filters {
		valuesOf, ok := fields[strings.ToLower(strings.ReplaceAll(filter.Name, "_", ""))]
		if !ok {
			return nil, &ResolverError{Code: errInvalidParameter, Message: fmt.Sprintf("Filter name '%s' is not valid", filter.Name)}
		}

		items = slices.DeleteFunc(items, func(item T) bool {
			return !slices.ContainsFunc(valuesOf(item), func(v string) bool { return slices.Contains(filter.Values, v) })
		})
	}

	return items, nil
}

// pageItems returns, in the order of their IDs, at most maxResults of the items
// that come after the ones token was given for, and the token for the rest. The
// token names the last ID, so deletions between two pages skip nothing.
func pageItems[T any](items []T, id func(T) string, maxResults int, token string) ([]T, string, error) {
	if maxResults <= 0 {
		maxResults = maxListResults
	}

	slices.SortFunc(items, func(a, b T) int { return strings.Compare(id(a), id(b)) })

	if token != "" {
		decoded, err := base64.StdEncoding.DecodeString(token)

		last, ok := strings.CutPrefix(string(decoded), nextTokenPrefix)
		if err != nil || !ok {
			return nil, "", &ResolverError{Code: errInvalidNextToken, Message: "The NextToken is not valid"}
		}

		start, found := slices.BinarySearchFunc(items, last, func(item T, last string) int { return strings.Compare(id(item), last) })
		if found {
			start++
		}

		items = items[start:]
	}

	if len(items) <= maxResults {
		return items, "", nil
	}

	next := base64.StdEncoding.EncodeToString([]byte(nextTokenPrefix + id(items[maxResults-1])))

	return items[:maxResults], next, nil
}

// listPage filters items and returns the page a list request asks for.
func listPage[T any](
	items []T, fields filterFields[T], filters []Filter, id func(T) string, maxResults int, token string,
) ([]T, string, error) {
	items, err := filterItems(items, fields, filters)
	if err != nil {
		return nil, "", err
	}

	return pageItems(items, id, maxResults, token)
}

// listLimit returns the MaxResults of a list request, or 0 when it has none.
func listLimit(maxResults *int) (int, error) {
	if maxResults == nil {
		return 0, nil
	}

	if *maxResults < 1 || *maxResults > maxListResults {
		return 0, &ResolverError{
			Code:    errInvalidParameter,
			Message: fmt.Sprintf("MaxResults must be between 1 and %d", maxListResults),
		}
	}

	return *maxResults, nil
}
