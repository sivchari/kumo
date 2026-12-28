package route53

import (
	"net/http"
	"net/url"
	"regexp"
	"strconv"
)

// maxHostedZones is the largest page of the hosted zone listings, and their
// page size without maxitems.
const maxHostedZones = 100

// hostedZoneIDPattern matches the IDs a hosted zone can have: the upper case
// letters and digits that the 32 character limit of the API reference leaves,
// and the UUIDs that older data directories hold.
var hostedZoneIDPattern = regexp.MustCompile(`^([A-Z0-9]{1,32}|[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12})$`)

const (
	// privateHostedZone is the only hostedzonetype of ListHostedZones.
	privateHostedZone = "PrivateHostedZone"
	// maxDelegationSetIDLength is the documented limit of a delegationsetid.
	maxDelegationSetIDLength = 32
)

// refuseDelegationSet answers a request that names a reusable delegation set.
//
// kumo has none, so every ID names a set that does not exist.
func refuseDelegationSet(w http.ResponseWriter, id string) {
	if len(id) > maxDelegationSetIDLength {
		writeErrorResponse(w, http.StatusBadRequest, "InvalidInput", "The delegation set ID is longer than 32 characters.")

		return
	}

	writeErrorResponse(w, http.StatusBadRequest, "NoSuchDelegationSet",
		"A reusable delegation set with the specified ID does not exist.")
}

// requestedZones returns which zones the delegationsetid and hostedzonetype of
// a ListHostedZones query ask for. A query it refuses is reported as false.
func requestedZones(w http.ResponseWriter, query url.Values) (func(*HostedZone) bool, bool) {
	if id := query.Get("delegationsetid"); id != "" {
		refuseDelegationSet(w, id)

		return nil, false
	}

	switch query.Get("hostedzonetype") {
	case "":
		return func(*HostedZone) bool { return true }, true
	case privateHostedZone:
		return (*HostedZone).isPrivate, true
	default:
		writeErrorResponse(w, http.StatusBadRequest, "InvalidInput", "The hosted zone type must be PrivateHostedZone.")

		return nil, false
	}
}

// requestedMaxItems returns the maxitems of a listing, which is fallback when
// the request names none. A value that is not a positive integer is refused and
// reported as false.
//
// The API reference gives no lower bound; a page of no items cannot say where
// the next one starts.
func requestedMaxItems(w http.ResponseWriter, raw string, fallback int) (int, bool) {
	if raw == "" {
		return fallback, true
	}

	n, err := strconv.Atoi(raw)
	if err != nil || n < 1 {
		writeErrorResponse(w, http.StatusBadRequest, "InvalidInput", "Max items must be a positive integer.")

		return 0, false
	}

	return n, true
}
