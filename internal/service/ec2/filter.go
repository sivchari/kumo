package ec2

import (
	"encoding/base64"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
)

// Filter values and names that more than one operation spells.
const (
	valueTrue       = "true"
	valueFalse      = "false"
	filterNameState = "state"

	filterNameVPCID    = "vpc-id"
	filterNameSubnetID = "subnet-id"
	filterNameCIDR     = "cidr"

	filterNameAvailabilityZoneID = "availability-zone-id"
	filterNameOperatorManaged    = "operator.managed"
	filterNameOperatorPrincipal  = "operator.principal"
	filterNameGroupName          = "group-name"
	filterNameDescription        = "description"
	filterNameOwnerID            = "owner-id"
	filterNameOwnerAlias         = "owner-alias"
	filterNameStatus             = "status"

	filterNameAvailabilityZone = "availability-zone"
	filterNameHypervisor       = "hypervisor"

	filterNameArchitecture       = "architecture"
	filterNameBootMode           = "boot-mode"
	filterNameEnaSupport         = "ena-support"
	filterNameImageID            = "image-id"
	filterNamePrivateIPAddress   = "private-ip-address"
	filterNameRootDeviceName     = "root-device-name"
	filterNameRootDeviceType     = "root-device-type"
	filterNameVirtualizationType = "virtualization-type"

	filterNameDeviceName          = "block-device-mapping.device-name"
	filterNameDeleteOnTermination = "block-device-mapping.delete-on-termination"
)

// tagFilterPrefix starts the filter names that match a tag: "tag:<key>" holds
// the tag's value.
const tagFilterPrefix = "tag:"

// validateTaggedFilterNames is validateFilterNames for operations that also
// accept "tag:<key>" filters. A "tag:" with no key names no tag and is as
// invalid as any other misspelling.
func validateTaggedFilterNames(filters map[string][]string, valid ...string) error {
	rest := make(map[string][]string, len(filters))

	for name, values := range filters {
		if key, ok := strings.CutPrefix(name, tagFilterPrefix); ok && key != "" {
			continue
		}

		rest[name] = values
	}

	return validateFilterNames(rest, valid...)
}

// matchFilterValues reports whether every filter is satisfied: values within a
// filter are ORed, filters are ANDed. valuesFor returns every value the
// resource holds for a filter name; a name it holds nothing for matches
// nothing.
func matchFilterValues(filters map[string][]string, valuesFor func(name string) []string) bool {
	for name, wanted := range filters {
		held := valuesFor(name)

		matched := false

		for _, w := range wanted {
			for _, h := range held {
				if wildcardMatch(w, h) {
					matched = true

					break
				}
			}

			if matched {
				break
			}
		}

		if !matched {
			return false
		}
	}

	return true
}

// tagValues returns the values of the tags whose key is key.
func tagValues(tags []Tag, key string) []string {
	var out []string

	for _, t := range tags {
		if t.Key == key {
			out = append(out, t.Value)
		}
	}

	return out
}

// pageRequest is the MaxResults / NextToken pair of a paginated describe.
type pageRequest struct {
	// MaxResults is zero when the caller did not set a page size.
	MaxResults int
	NextToken  string
}

// maxPageResults is the largest MaxResults most paginated describes accept.
// The EC2 API reference bounds it at 1000 for them, and leaves DescribeImages
// otherwise unbounded.
const maxPageResults = 1000

// parsePageRequest reads MaxResults and NextToken from the form. MaxResults
// must be within [minResults, maxResults] when it is given.
func parsePageRequest(form url.Values, minResults, maxResults int) (pageRequest, error) {
	req := pageRequest{NextToken: form.Get("NextToken")}

	raw := form.Get("MaxResults")
	if raw == "" {
		return req, nil
	}

	n, err := strconv.Atoi(raw)
	if err != nil || n < minResults || n > maxResults {
		return pageRequest{}, &Error{
			Code: errInvalidParameter,
			Message: fmt.Sprintf(
				"Value (%s) for parameter maxResults is invalid. Expecting a value between %d and %d.",
				raw, minResults, maxResults),
		}
	}

	req.MaxResults = n

	return req, nil
}

// paginate returns the page of items that req selects and the token of the
// next page, which is empty on the last page. items must be sorted by key.
// The token names the key the next page starts at, so it stays valid when
// items are added or removed between calls.
func paginate[T any](items []T, key func(T) string, req pageRequest) ([]T, string, error) {
	start := 0

	if req.NextToken != "" {
		raw, err := base64.RawURLEncoding.DecodeString(req.NextToken)
		if err != nil {
			return nil, "", &Error{Code: errInvalidParameter, Message: "Invalid pagination token"}
		}

		after := string(raw)
		start = sort.Search(len(items), func(i int) bool { return key(items[i]) >= after })
	}

	rest := items[start:]
	if req.MaxResults == 0 || len(rest) <= req.MaxResults {
		return rest, "", nil
	}

	next := base64.RawURLEncoding.EncodeToString([]byte(key(rest[req.MaxResults])))

	return rest[:req.MaxResults], next, nil
}
