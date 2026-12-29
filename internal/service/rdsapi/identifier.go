package rdsapi

import (
	"cmp"
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

// The longest identifiers AWS accepts.
const (
	// maxIdentifierLength is that of a DB instance or cluster.
	maxIdentifierLength = 63
	// maxSnapshotIdentifierLength is that of a DB or DB cluster snapshot.
	maxSnapshotIdentifierLength = 255
)

// identifierPattern matches a letter followed by letters and digits, with
// single hyphens between them.
var identifierPattern = regexp.MustCompile(`^[A-Za-z](-?[A-Za-z0-9])*$`)

// CheckNewIdentifier returns an InvalidParameterValue error if AWS does not
// accept id, which the parameter param gives a DB instance or cluster that is
// created or renamed. An empty id gives none.
func CheckNewIdentifier(param, id string) error {
	return checkIdentifier(param, id, maxIdentifierLength)
}

// CheckSnapshotIdentifier returns an InvalidParameterValue error if AWS does not
// accept id, which the parameter param names a snapshot. An empty id names none.
func CheckSnapshotIdentifier(param, id string) error {
	return checkIdentifier(param, id, maxSnapshotIdentifierLength)
}

func checkIdentifier(param, id string, maxLength int) error {
	if id == "" || (len(id) <= maxLength && identifierPattern.MatchString(id)) {
		return nil
	}

	message := fmt.Sprintf("Invalid value %q for %s. It must be 1 to %d letters, numbers or hyphens, start with a letter, "+
		"and neither end with a hyphen nor contain two in a row.", id, param, maxLength)

	return codedError(codeInvalidParameterValue, message)
}

// StoredIdentifier returns the key under which resources holds what the
// identifier id names, or, if it holds nothing by that name, id as AWS would
// store it.
//
// AWS matches the identifiers of DB instances, clusters and snapshots without
// regard to case and stores them in lowercase. Data saved by earlier versions
// keeps the case it was given, so an exact match wins over one that differs in
// case only.
func StoredIdentifier[V any](resources map[string]V, id string) string {
	lower := strings.ToLower(id)

	for _, key := range []string{id, lower} {
		if _, ok := resources[key]; ok {
			return key
		}
	}

	var match string

	for key := range resources {
		if strings.EqualFold(key, id) && (match == "" || key < match) {
			match = key
		}
	}

	return cmp.Or(match, lower)
}

// MatchesIdentifier reports whether identifier passes the request parameter
// want, which selects every identifier if it is empty.
func MatchesIdentifier(want, identifier string) bool {
	return want == "" || strings.EqualFold(want, identifier)
}

// RenamedIdentifier returns the key that a rename to the identifier id gives
// what resources holds under current, and whether something else has it. An
// empty id or current itself renames nothing, and one that differs from current
// in case only changes the spelling an earlier version saved.
func RenamedIdentifier[V any](resources map[string]V, current, id string) (string, bool) {
	if id == "" || id == current {
		return current, false
	}

	if stored := StoredIdentifier(resources, id); stored != current {
		_, taken := resources[stored]

		return stored, taken
	}

	// id spells current, but something else may have the lowercase name.
	lower := strings.ToLower(id)
	if _, taken := resources[lower]; taken && lower != current {
		return current, false
	}

	return lower, false
}

// HeldAsSpelled reports whether a resource params name is held under the
// identifier exactly as they spell it. stored returns the identifier under
// which the DB instance, cluster or cluster snapshot id names is held, given
// its ARN resource type, or "" if it is not held.
func HeldAsSpelled(params url.Values, stored func(resourceType, id string) string) bool {
	holds := func(resourceType, id string) bool {
		return id != "" && stored(resourceType, id) == id
	}

	if arn := params.Get("ResourceName"); arn != "" {
		parts := strings.SplitN(arn, ":", arnParts)

		return len(parts) == arnParts && holds(parts[arnParts-2], parts[arnParts-1])
	}

	if id := params.Get(ParamClusterSnapshot); id != "" {
		return holds(ARNTypeClusterSnapshot, id)
	}

	return holds(ARNTypeInstance, params.Get("DBInstanceIdentifier")) ||
		holds(ARNTypeCluster, params.Get("DBClusterIdentifier"))
}

// RenameHost returns host, a name starting with the identifier oldID, with
// newID in its place. A host naming something else, such as a local database
// kumo was told to point at, is returned as it is.
func RenameHost(host, oldID, newID string) string {
	rest, found := strings.CutPrefix(host, oldID)
	if !found || (!strings.HasPrefix(rest, ".") && !strings.HasPrefix(rest, "-ro.")) {
		return host
	}

	return newID + rest
}
