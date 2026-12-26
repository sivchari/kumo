package route53

import (
	"net/http"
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
