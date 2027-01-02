package cloudwatchlogs

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// maxNameLength bounds the name of a log group or stream, and with it
// logGroupNamePrefix and logGroupNamePattern.
const maxNameLength = 512

// reservedGroupPrefix starts the names AWS keeps for its own log groups.
const reservedGroupPrefix = "aws/"

// groupNamePattern is what a log group name or logGroupNamePattern can hold.
// The prefix of DescribeLogGroups is not held to it, so that it still finds the
// groups an older kumo let be created.
var groupNamePattern = regexp.MustCompile(`^[.\-_/#A-Za-z0-9]*$`)

// The classes of a log group.
const (
	classStandard         = "STANDARD"
	classInfrequentAccess = "INFREQUENT_ACCESS"
	classDelivery         = "DELIVERY"
	classEssentials       = "ESSENTIALS"
)

var logGroupClasses = []string{classStandard, classInfrequentAccess, classDelivery, classEssentials}

// retentionDays are the values retentionInDays can have.
var retentionDays = []int32{
	1, 3, 5, 7, 14, 30, 60, 90, 120, 150, 180, 365, 400, 545, 731,
	1096, 1827, 2192, 2557, 2922, 3288, 3653,
}

// validateLogGroupName reports a name that no log group can be created with.
func validateLogGroupName(name string) error {
	if strings.HasPrefix(name, reservedGroupPrefix) {
		return invalidParameter("Log groups starting with AWS/ are reserved for AWS.")
	}

	if len(name) > maxNameLength || !groupNamePattern.MatchString(name) {
		return invalidParameter("1 validation error detected: Value at 'logGroupName' failed to satisfy constraint: Member must have length less than or equal to %d and satisfy regular expression pattern: [\\.\\-_/#A-Za-z0-9]+", maxNameLength)
	}

	return nil
}

// validateLogStreamName reports a name that no log stream can be created with.
func validateLogStreamName(name string) error {
	if utf8.RuneCountInString(name) > maxNameLength || strings.ContainsAny(name, ":*") {
		return invalidParameter("1 validation error detected: Value at 'logStreamName' failed to satisfy constraint: Member must have length less than or equal to %d and satisfy regular expression pattern: [^:*]*", maxNameLength)
	}

	return nil
}

// validateLogGroupClass reports a logGroupClass that is not one. An empty one
// is an absent one.
func validateLogGroupClass(class string) error {
	if class == "" || slices.Contains(logGroupClasses, class) {
		return nil
	}

	return invalidParameter("1 validation error detected: Value at 'logGroupClass' failed to satisfy constraint: Member must satisfy enum value set: [%s]", strings.Join(logGroupClasses, ", "))
}

// selectsClass reports whether a logGroupClass filter selects a group of class.
// Either of INFREQUENT_ACCESS and ESSENTIALS selects the groups of both.
func selectsClass(filter, class string) bool {
	joined := []string{classInfrequentAccess, classEssentials}

	return filter == class || (slices.Contains(joined, filter) && slices.Contains(joined, class))
}

// validateRetention reports a retentionInDays AWS does not offer.
func validateRetention(days int32) error {
	if slices.Contains(retentionDays, days) {
		return nil
	}

	values := make([]string, len(retentionDays))
	for i, value := range retentionDays {
		values[i] = strconv.Itoa(int(value))
	}

	return invalidParameter("Invalid retention value. Valid values are: [%s]", strings.Join(values, ", "))
}

// validateGroupNameFilter reports the name filters of a DescribeLogGroups
// request that AWS refuses.
func validateGroupNameFilter(prefix, pattern string) error {
	if prefix != "" && pattern != "" {
		return invalidParameter("LogGroup name prefix and LogGroup name pattern are mutually exclusive parameters.")
	}

	if len(prefix) > maxNameLength {
		return invalidParameter("1 validation error detected: Value at 'logGroupNamePrefix' failed to satisfy constraint: Member must have length less than or equal to %d", maxNameLength)
	}

	if len(pattern) > maxNameLength || !groupNamePattern.MatchString(pattern) {
		return invalidParameter("1 validation error detected: Value at 'logGroupNamePattern' failed to satisfy constraint: Member must have length less than or equal to %d and satisfy regular expression pattern: [\\.\\-_/#A-Za-z0-9]*", maxNameLength)
	}

	return nil
}

// maxGroupIdentifiers is how many log groups DescribeLogGroups can be asked for.
const maxGroupIdentifiers = 50

// validateGroupIdentifiers reports a logGroupIdentifiers list that AWS refuses:
// one of a length out of range, or beside another filter. A nil list is an
// absent one.
func validateGroupIdentifiers(req *DescribeLogGroupsRequest) error {
	if req.LogGroupIdentifiers == nil {
		return nil
	}

	if req.LogGroupNamePrefix != "" || req.LogGroupNamePattern != "" || req.LogGroupClass != "" {
		return invalidParameter("logGroupIdentifiers cannot be specified with another filter than includeLinkedAccounts.")
	}

	if len(req.LogGroupIdentifiers) == 0 || len(req.LogGroupIdentifiers) > maxGroupIdentifiers {
		return invalidParameter("1 validation error detected: Value at 'logGroupIdentifiers' failed to satisfy constraint: Member must have length between 1 and %d", maxGroupIdentifiers)
	}

	return nil
}

// orderByLogStreamName is the default orderBy of DescribeLogStreams.
const orderByLogStreamName = "LogStreamName"

// validateStreamOrder reports an orderBy of DescribeLogStreams that AWS refuses.
func validateStreamOrder(orderBy, prefix string) error {
	switch orderBy {
	case "", orderByLogStreamName:
		return nil
	case orderByLastEventTime:
		if prefix != "" {
			return invalidParameter("Cannot order by LastEventTime with a logStreamNamePrefix.")
		}

		return nil
	default:
		return invalidParameter("1 validation error detected: Value at 'orderBy' failed to satisfy constraint: Member must satisfy enum value set: [%s, %s]", orderByLogStreamName, orderByLastEventTime)
	}
}

// validateTimeRange reports a startTime or endTime before the epoch.
func validateTimeRange(startTime, endTime *int64) error {
	if startTime != nil && *startTime < 0 {
		return invalidParameter("1 validation error detected: Value at 'startTime' failed to satisfy constraint: Member must have value greater than or equal to 0")
	}

	if endTime != nil && *endTime < 0 {
		return invalidParameter("1 validation error detected: Value at 'endTime' failed to satisfy constraint: Member must have value greater than or equal to 0")
	}

	return nil
}

// maxFilterStreams is how many streams FilterLogEvents can be given by name.
const maxFilterStreams = 100

// validateStreamSelection reports a FilterLogEvents request that names streams
// both ways, or by a list of a length AWS refuses. A nil list is an absent one.
func validateStreamSelection(names []string, prefix string) error {
	if names == nil {
		return nil
	}

	if prefix != "" {
		return invalidParameter("You cannot specify both logStreamNames and logStreamNamePrefix.")
	}

	if len(names) == 0 || len(names) > maxFilterStreams {
		return invalidParameter("1 validation error detected: Value at 'logStreamNames' failed to satisfy constraint: Member must have length between 1 and %d", maxFilterStreams)
	}

	return nil
}

// requestedLogGroup returns the name of the log group of a request, which gives
// it by name or by identifier but not both. An identifier is a name or an ARN.
func requestedLogGroup(name, identifier string) (string, error) {
	if (name == "") == (identifier == "") {
		return "", invalidParameter("You must include either logGroupName or logGroupIdentifier, but not both.")
	}

	if name != "" {
		return name, nil
	}

	return logGroupNameOf(identifier), nil
}

// logGroupNameOf returns the log group name of an identifier, with or without
// the trailing ":*" of an ARN.
func logGroupNameOf(identifier string) string {
	if !strings.HasPrefix(identifier, "arn:") {
		return identifier
	}

	_, name, found := strings.Cut(identifier, ":log-group:")
	if !found {
		return identifier
	}

	return strings.TrimSuffix(name, ":*")
}
