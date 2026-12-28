package rdsapi

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// CodeClusterParameterGroupNotFound is the error code for a DB cluster that
// names a DB cluster parameter group that does not exist.
const CodeClusterParameterGroupNotFound = "DBClusterParameterGroupNotFound"

// defaultGroupPrefix starts the name of the default DB cluster parameter group
// of a family.
const defaultGroupPrefix = "default."

// defaultClusterParameterGroupPattern matches the names of the default DB
// cluster parameter groups, one for each family of an engine that has clusters.
var defaultClusterParameterGroupPattern = regexp.MustCompile(
	`^default\.((aurora(-mysql)?|mysql|docdb)\d+\.\d+|(aurora-postgresql|postgres)\d+|neptune\d+(\.\d+)?)$`)

// DefaultClusterParameterGroupFamily returns the family of the default DB
// cluster parameter group called name, and whether name is one.
func DefaultClusterParameterGroupFamily(name string) (string, bool) {
	if !defaultClusterParameterGroupPattern.MatchString(name) {
		return "", false
	}

	return strings.TrimPrefix(name, defaultGroupPrefix), true
}

// DefaultClusterParameterGroup returns the name of the default DB cluster
// parameter group of engine at version, or "" when they do not tell its family,
// as an unknown engine or an empty version does not.
func DefaultClusterParameterGroup(engine, version string) string {
	major, rest, _ := strings.Cut(version, ".")
	minor, _, _ := strings.Cut(rest, ".")

	majorNumber, err := strconv.Atoi(major)
	if err != nil {
		return ""
	}

	minorNumber, err := strconv.Atoi(minor)
	hasMinor := err == nil

	switch {
	case engine == "aurora-postgresql" || engine == "postgres":
		return defaultGroupPrefix + engine + major
	case !hasMinor:
		return ""
	case engine == "aurora-mysql" || engine == "mysql" || engine == "docdb":
		return defaultGroupPrefix + engine + major + "." + minor
	case engine != "neptune":
		return ""
	// Neptune has one family for all the versions before 1.2.
	case majorNumber == 1 && minorNumber < 2:
		return defaultGroupPrefix + engine + major
	default:
		return defaultGroupPrefix + engine + major + "." + minor
	}
}

// DefaultParameterGroup names in s the default DB cluster parameter group of
// engine at version, which a cluster naming none uses.
func (s *XMLClusterSettings) DefaultParameterGroup(engine, version string) {
	if s.DBClusterParameterGroup != nil {
		return
	}

	if name := DefaultClusterParameterGroup(engine, version); name != "" {
		s.DBClusterParameterGroup = &name
	}
}

// ClusterParameterGroupNotFound returns the error for a DB cluster naming the
// DB cluster parameter group name, which does not exist.
func ClusterParameterGroupNotFound(name string) error {
	return codedError(CodeClusterParameterGroupNotFound, fmt.Sprintf("DBClusterParameterGroup not found: %s", name))
}

// UseClusterParameterGroup checks that the DB cluster parameter group name,
// which may be nil or empty when a request names none, is a default one or one a
// member holds, and keeps it from being deleted until release is called. The
// caller does so once its cluster is stored, and takes it before Reserve.
func (n *Namespace) UseClusterParameterGroup(self NameHolder, name *string) (release func(), err error) {
	if name == nil || *name == "" {
		return func() {}, nil
	}

	group := strings.ToLower(*name)
	if _, ok := DefaultClusterParameterGroupFamily(group); ok {
		return func() {}, nil
	}

	release, found := n.UseGroup(self, ClusterParameterGroup, group)
	if !found {
		release()

		return nil, ClusterParameterGroupNotFound(group)
	}

	return release, nil
}
