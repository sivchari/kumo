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
	keyTypes          []string
	keyUsages         []string
	extendedKeyUsages []string
	oldestFirst       bool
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

// WithKeyUsages lists the certificates with any of these key usages, or all when
// the list is empty or names ANY.
func WithKeyUsages(usages []string) ListOption {
	return func(q *listQuery) { q.keyUsages = usages }
}

// WithExtendedKeyUsages lists the certificates with any of these extended key
// usages, NONE standing for a certificate without one, or all when the list is
// empty or names ANY.
func WithExtendedKeyUsages(usages []string) ListOption {
	return func(q *listQuery) { q.extendedKeyUsages = usages }
}

// WithOldestFirst lists the oldest certificate first instead of the newest.
func WithOldestFirst() ListOption {
	return func(q *listQuery) { q.oldestFirst = true }
}

// newListQuery returns the query opts describe. It lists the key types of
// https://docs.aws.amazon.com/acm/latest/APIReference/API_Filters.html
// unless an option names others.
func newListQuery(opts []ListOption) *listQuery {
	// The empty one is of a certificate imported before kumo refused its key
	// type: no filter value names it, so only a list without key types has it.
	query := &listQuery{keyTypes: []string{keyAlgorithmRSA1024, keyAlgorithmRSA2048, ""}}
	for _, opt := range opts {
		opt(query)
	}

	return query
}

// matches reports whether the certificate has one of the key types, and one of
// the usages of each usage filter.
func (q *listQuery) matches(cert *Certificate) bool {
	return slices.Contains(q.keyTypes, cert.KeyAlgorithm) && q.matchesKeyUsage(cert) && q.matchesExtendedKeyUsage(cert)
}

// unrestricted reports whether a usage filter lets every certificate through:
// it names no usage, or ANY.
//
// The API reference does not say what ANY selects. It is taken to lift the
// restriction, rather than to name certificates with a usage called ANY.
// https://docs.aws.amazon.com/acm/latest/APIReference/API_Filters.html
func unrestricted(usages []string) bool {
	return len(usages) == 0 || slices.Contains(usages, usageAny)
}

func (q *listQuery) matchesKeyUsage(cert *Certificate) bool {
	return unrestricted(q.keyUsages) || slices.ContainsFunc(cert.KeyUsages, func(usage KeyUsage) bool {
		return slices.Contains(q.keyUsages, usage.Name)
	})
}

func (q *listQuery) matchesExtendedKeyUsage(cert *Certificate) bool {
	switch {
	case unrestricted(q.extendedKeyUsages):
		return true
	case len(cert.ExtendedKeyUsages) == 0:
		return slices.Contains(q.extendedKeyUsages, usageNone)
	default:
		return slices.ContainsFunc(cert.ExtendedKeyUsages, func(usage ExtendedKeyUsage) bool {
			return slices.Contains(q.extendedKeyUsages, usage.Name)
		})
	}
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

	return fmt.Sprintf("certificates %q %q %q %q %t\n",
		set(statuses), set(q.keyTypes), set(q.keyUsages), set(q.extendedKeyUsages), q.oldestFirst)
}

// listOptions returns the options a request names. It fails a value the API
// does not have, and a SortBy or SortOrder without the other.
func listOptions(req *ListCertificatesInput) ([]ListOption, error) {
	if err := checkSort(req.SortBy, req.SortOrder); err != nil {
		return nil, err
	}

	if err := checkValues("certificate status", req.CertificateStatuses, isCertificateStatus); err != nil {
		return nil, err
	}

	var opts []ListOption

	if req.SortOrder == sortAscending {
		opts = append(opts, WithOldestFirst())
	}

	if req.Includes == nil {
		return opts, nil
	}

	filters := req.Includes
	isKeyType := func(value string) bool {
		_, ok := keySpecs[value]

		return ok
	}

	for _, err := range []error{
		checkValues("key type", filters.KeyTypes, isKeyType),
		checkValues("key usage", filters.KeyUsage, isKeyUsage),
		checkValues("extended key usage", filters.ExtendedKeyUsage, isExtendedKeyUsage),
	} {
		if err != nil {
			return nil, err
		}
	}

	return append(opts,
		WithKeyTypes(filters.KeyTypes),
		WithKeyUsages(filters.KeyUsage),
		WithExtendedKeyUsages(filters.ExtendedKeyUsage),
	), nil
}

// statusFailed is the status of a certificate request that was not issued.
const statusFailed = "FAILED"

// isCertificateStatus reports whether CertificateStatuses can name the value.
// https://docs.aws.amazon.com/acm/latest/APIReference/API_ListCertificates.html
func isCertificateStatus(value string) bool {
	return slices.Contains([]string{
		statusPendingValidation, statusIssued, "INACTIVE", "EXPIRED", "VALIDATION_TIMED_OUT", "REVOKED", statusFailed,
	}, value)
}

// checkValues fails when one of the values of a filter is not known.
func checkValues(filter string, values []string, known func(string) bool) error {
	for _, value := range values {
		if !known(value) {
			return &Error{Code: errInvalidParameter, Message: fmt.Sprintf("Unknown %s %q", filter, value)}
		}
	}

	return nil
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
