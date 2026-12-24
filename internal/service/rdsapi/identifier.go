package rdsapi

import (
	"fmt"
	"regexp"
	"strings"
)

// maxIdentifierLength is how long the identifier of a DB instance or cluster
// can be.
const maxIdentifierLength = 63

// identifierPattern matches a letter followed by letters and digits, with
// single hyphens between them.
var identifierPattern = regexp.MustCompile(`^[A-Za-z](-?[A-Za-z0-9])*$`)

// CheckNewIdentifier returns an InvalidParameterValue error if AWS does not
// accept id, which the parameter param renames a DB instance or cluster to. An
// empty id renames nothing.
func CheckNewIdentifier(param, id string) error {
	if id == "" || (len(id) <= maxIdentifierLength && identifierPattern.MatchString(id)) {
		return nil
	}

	message := fmt.Sprintf("Invalid value %q for %s. It must be 1 to %d letters, numbers or hyphens, start with a letter, "+
		"and neither end with a hyphen nor contain two in a row.", id, param, maxIdentifierLength)

	return codedError(codeInvalidParameterValue, message)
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
