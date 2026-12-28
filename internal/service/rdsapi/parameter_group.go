package rdsapi

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// CodeParameterGroupNotFound is the error code for a DB instance that names a
// DB parameter group that does not exist.
const CodeParameterGroupNotFound = "DBParameterGroupNotFound"

// defaultGroupPrefix starts the name of the default parameter group of a family.
const defaultGroupPrefix = "default."

// defaultParameterGroupPattern matches the names of the default DB parameter
// groups, one for each family of an engine that has instances of its own
// settings. DocumentDB has none.
var defaultParameterGroupPattern = regexp.MustCompile(
	`^default\.((mysql|mariadb|aurora-mysql)\d+\.\d+|(postgres|aurora-postgresql)(9\.\d+|[1-9]\d+)|` +
		`oracle-(ee|se2)(-cdb)?-(1[12]\.\d+|1[3-9]|[2-9]\d)|db2-(se|ae|ce)-\d+\.\d+|` +
		`sqlserver-(ee|se|ex|web)-\d+\.\d+|neptune\d+(\.\d+)?)$`)

// parameterGroupFamily returns the parameter group family of engine at version,
// or "" when version does not tell it.
func parameterGroupFamily(engine, version string) string {
	major, rest, _ := strings.Cut(version, ".")
	minor, _, _ := strings.Cut(rest, ".")

	majorNumber, err := strconv.Atoi(major)
	if err != nil {
		return ""
	}

	minorNumber, err := strconv.Atoi(minor)
	hasMinor := err == nil

	switch {
	// PostgreSQL since 10 and Oracle since 13 have one family for a major version.
	case (engine == "aurora-postgresql" || engine == "postgres") && majorNumber >= 10:
		return engine + major
	case strings.HasPrefix(engine, "oracle-") && majorNumber > 12:
		return engine + "-" + major
	case !hasMinor:
		return ""
	case strings.HasPrefix(engine, "oracle-") || strings.HasPrefix(engine, "db2-"):
		return engine + "-" + major + "." + minor
	// SQL Server writes its minor version with two digits, and its family with one.
	case strings.HasPrefix(engine, "sqlserver-"):
		return fmt.Sprintf("%s-%d.%d", engine, majorNumber, minorNumber)
	// Neptune has one family for all the versions before 1.2.
	case engine == "neptune" && majorNumber == 1 && minorNumber < 2:
		return engine + major
	default:
		return engine + major + "." + minor
	}
}

// defaultGroupName returns the name of the default group of engine at version
// among those that pattern matches, or "" when there is none.
func defaultGroupName(pattern *regexp.Regexp, engine, version string) string {
	name := defaultGroupPrefix + parameterGroupFamily(engine, version)
	if !pattern.MatchString(name) {
		return ""
	}

	return name
}

// DefaultParameterGroupFamily returns the family of the default DB parameter
// group called name, and whether name is one.
func DefaultParameterGroupFamily(name string) (string, bool) {
	if !defaultParameterGroupPattern.MatchString(name) {
		return "", false
	}

	return strings.TrimPrefix(name, defaultGroupPrefix), true
}

// DefaultParameterGroup returns the name of the default DB parameter group of
// engine at version, or "" when they do not tell its family, as an unknown
// engine or an empty version does not.
func DefaultParameterGroup(engine, version string) string {
	return defaultGroupName(defaultParameterGroupPattern, engine, version)
}

// DefaultParameterGroup names in s the default DB parameter group of engine at
// version, which an instance naming none uses.
func (s *XMLInstanceSettings) DefaultParameterGroup(engine, version string) {
	if s.DBParameterGroups != nil {
		return
	}

	if name := DefaultParameterGroup(engine, version); name != "" {
		s.DBParameterGroups = &XMLDBParameterGroups{Items: []XMLDBParameterGroup{
			{Name: name, ParameterApplyStatus: StatusInSync},
		}}
	}
}

// ForgetDefaultParameterGroup drops a default DB parameter group, which belongs
// to the family of one engine version, so that the group of a new version is
// reported.
func (s *InstanceSettings) ForgetDefaultParameterGroup() {
	if s.DBParameterGroupName != nil && strings.HasPrefix(*s.DBParameterGroupName, defaultGroupPrefix) {
		s.DBParameterGroupName = nil
	}
}

// ParameterGroupNotFound returns the error for a DB instance naming the DB
// parameter group name, which does not exist.
func ParameterGroupNotFound(name string) error {
	return codedError(CodeParameterGroupNotFound, "DBParameterGroup not found: "+name)
}

// UseParameterGroup is UseClusterParameterGroup for the DB parameter group a DB
// instance names.
func (n *Namespace) UseParameterGroup(self NameHolder, name *string) (release func(), err error) {
	return n.useParameterGroup(self, ParameterGroup, name, defaultParameterGroupPattern, ParameterGroupNotFound)
}

// useParameterGroup checks that the group of kind called name, which may be nil
// or empty, is one of the default ones that defaults matches or one a member
// holds, and keeps it from being deleted until release is called.
func (n *Namespace) useParameterGroup(
	self NameHolder, kind GroupKind, name *string, defaults *regexp.Regexp, notFound func(string) error,
) (release func(), err error) {
	if name == nil || *name == "" {
		return func() {}, nil
	}

	group := strings.ToLower(*name)
	if defaults.MatchString(group) {
		return func() {}, nil
	}

	release, found := n.UseGroup(self, kind, group)
	if !found {
		release()

		return nil, notFound(group)
	}

	return release, nil
}
