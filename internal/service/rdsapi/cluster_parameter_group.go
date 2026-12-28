package rdsapi

import (
	"fmt"
	"regexp"
	"strings"
)

// CodeClusterParameterGroupNotFound is the error code for a DB cluster that
// names a DB cluster parameter group that does not exist.
const CodeClusterParameterGroupNotFound = "DBClusterParameterGroupNotFound"

// defaultClusterParameterGroupPattern matches the names of the default DB
// cluster parameter groups, one for each family of an engine that has clusters.
var defaultClusterParameterGroupPattern = regexp.MustCompile(
	`^default\.((aurora(-mysql)?|mysql|docdb)\d+\.\d+|(aurora-postgresql|postgres)(9\.\d+|[1-9]\d+)|neptune\d+(\.\d+)?)$`)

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
	return defaultGroupName(defaultClusterParameterGroupPattern, engine, version)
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

// ForgetDefaultParameterGroup drops a default DB cluster parameter group, which
// belongs to the family of one engine version, so that the group of a new version
// is reported.
func (s *ClusterSettings) ForgetDefaultParameterGroup() {
	if s.DBClusterParameterGroupName != nil && strings.HasPrefix(*s.DBClusterParameterGroupName, defaultGroupPrefix) {
		s.DBClusterParameterGroupName = nil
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
	return n.useParameterGroup(self, ClusterParameterGroup, name,
		defaultClusterParameterGroupPattern, ClusterParameterGroupNotFound)
}
