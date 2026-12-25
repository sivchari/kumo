package rdsapi

import (
	"fmt"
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
// accept id, which the parameter param renames a DB instance or cluster to. An
// empty id renames nothing.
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
