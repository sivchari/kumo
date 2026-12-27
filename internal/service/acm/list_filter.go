package acm

import (
	"fmt"
	"slices"
)

// Values of SortBy and SortOrder.
const (
	sortByCreatedAt = "CREATED_AT"
	sortAscending   = "ASCENDING"
	sortDescending  = "DESCENDING"
)

// listQuery is what a ListCertificates call asks for beyond its statuses and
// its page.
type listQuery struct {
	keyTypes    []string
	oldestFirst bool
}

// ListOption narrows or orders what ListCertificates returns.
type ListOption func(*listQuery)

// WithKeyTypes lists the certificates of these key algorithms. An empty list
// keeps the default, RSA_1024 and RSA_2048.
func WithKeyTypes(keyTypes []string) ListOption {
	return func(q *listQuery) {
		if len(keyTypes) > 0 {
			q.keyTypes = keyTypes
		}
	}
}

// WithOldestFirst lists the oldest certificate first instead of the newest.
func WithOldestFirst() ListOption {
	return func(q *listQuery) { q.oldestFirst = true }
}

// newListQuery returns the query opts describe. It lists the key types of
// https://docs.aws.amazon.com/acm/latest/APIReference/API_Filters.html
// unless an option names others.
func newListQuery(opts []ListOption) *listQuery {
	query := &listQuery{keyTypes: []string{keyAlgorithmRSA1024, keyAlgorithmRSA2048}}
	for _, opt := range opts {
		opt(query)
	}

	return query
}

// matches reports whether the certificate has one of the key types.
func (q *listQuery) matches(cert *Certificate) bool {
	return slices.Contains(q.keyTypes, cert.KeyAlgorithm)
}

// certificateKey orders the certificates by CreatedAt. It stays the same for as
// long as the certificate exists, since a re-import keeps CreatedAt.
func (q *listQuery) certificateKey(cert *Certificate) string {
	created := uint64(cert.CreatedAt.UnixNano())
	if !q.oldestFirst {
		created = ^created
	}

	return fmt.Sprintf("%020d/%s", created, cert.CertificateArn)
}

// tokenPrefix starts the tokens of the list that the statuses and the query
// describe, whatever order their values are named in.
func (q *listQuery) tokenPrefix(statuses []string) string {
	set := func(values []string) []string { return slices.Compact(slices.Sorted(slices.Values(values))) }

	return fmt.Sprintf("certificates %q %q %t\n", set(statuses), set(q.keyTypes), q.oldestFirst)
}

// listOptions returns the options a request names. It fails a value the API
// does not have, and a SortBy or SortOrder without the other.
func listOptions(req *ListCertificatesInput) ([]ListOption, error) {
	if err := checkSort(req.SortBy, req.SortOrder); err != nil {
		return nil, err
	}

	var opts []ListOption

	if req.SortOrder == sortAscending {
		opts = append(opts, WithOldestFirst())
	}

	if req.Includes == nil {
		return opts, nil
	}

	for _, keyType := range req.Includes.KeyTypes {
		if _, ok := keySpecs[keyType]; !ok {
			return nil, &Error{Code: errInvalidParameter, Message: fmt.Sprintf("Unknown key type %q", keyType)}
		}
	}

	return append(opts, WithKeyTypes(req.Includes.KeyTypes)), nil
}

func checkSort(sortBy, sortOrder string) error {
	switch {
	case sortBy != "" && sortBy != sortByCreatedAt:
		return &Error{Code: errInvalidParameter, Message: fmt.Sprintf("Unknown SortBy %q", sortBy)}
	case sortOrder != "" && sortOrder != sortAscending && sortOrder != sortDescending:
		return &Error{Code: errInvalidParameter, Message: fmt.Sprintf("Unknown SortOrder %q", sortOrder)}
	case (sortBy == "") != (sortOrder == ""):
		return &Error{Code: errInvalidArgs, Message: "SortBy and SortOrder must be specified together"}
	default:
		return nil
	}
}
