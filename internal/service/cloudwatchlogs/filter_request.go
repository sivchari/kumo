package cloudwatchlogs

import (
	"cmp"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

// Limits of the members of a filter.
const (
	maxFilterNameLength  = 512
	maxMetricNameLength  = 255
	maxMetricValueLength = 100
	maxMetricDimensions  = 3
	maxDimensionLength   = 255
)

// defaultUnit is the unit of a metric whose transformation names none.
const defaultUnit = "None"

// The services a subscription filter can deliver to.
const (
	serviceLambda   = "lambda"
	serviceKinesis  = "kinesis"
	serviceFirehose = "firehose"
)

var (
	// filterNamePattern is what a filter name can hold.
	filterNamePattern = regexp.MustCompile(`^[^:*]*$`)
	// metricNamePattern is what a metric name or namespace can hold.
	metricNamePattern = regexp.MustCompile(`^[^:*$]*$`)
)

// standardUnits are the units of a CloudWatch metric.
var standardUnits = []string{
	"Seconds", "Microseconds", "Milliseconds",
	"Bytes", "Kilobytes", "Megabytes", "Gigabytes", "Terabytes",
	"Bits", "Kilobits", "Megabits", "Gigabits", "Terabits",
	"Percent", "Count",
	"Bytes/Second", "Kilobytes/Second", "Megabytes/Second", "Gigabytes/Second", "Terabytes/Second",
	"Bits/Second", "Kilobits/Second", "Megabits/Second", "Gigabits/Second", "Terabits/Second",
	"Count/Second", defaultUnit,
}

// destinationService returns the service of a destination ARN.
func destinationService(arn string) string {
	parts := strings.SplitN(arn, ":", 4)
	if len(parts) < 4 || parts[0] != "arn" {
		return ""
	}

	return parts[2]
}

// firstError returns the first of the errors that is not nil.
func firstError(errs ...error) error {
	for _, err := range errs {
		if err != nil {
			return err
		}
	}

	return nil
}

// validateMember reports a required member of a request that is empty, longer
// than limit characters, or not made of what pattern allows.
func validateMember(member, value string, limit int, pattern *regexp.Regexp) error {
	switch {
	case value == "":
		return invalidParameter("1 validation error detected: Value at '%s' failed to satisfy constraint: Member must not be null", member)
	case utf8.RuneCountInString(value) > limit:
		return invalidParameter("1 validation error detected: Value at '%s' failed to satisfy constraint: Member must have length less than or equal to %d", member, limit)
	case pattern != nil && !pattern.MatchString(value):
		return invalidParameter("1 validation error detected: Value at '%s' failed to satisfy constraint: Member must satisfy regular expression pattern: %s", member, strings.Trim(pattern.String(), "^$"))
	default:
		return nil
	}
}

// validateFilter checks what the two kinds of filter have in common.
func (m *MemoryStorage) validateFilter(logGroupName, filterName string, pattern *string) error {
	if err := firstError(
		validateMember("logGroupName", logGroupName, maxNameLength, nil),
		validateMember("filterName", filterName, maxFilterNameLength, filterNamePattern),
	); err != nil {
		return err
	}

	// The pattern can be empty, which selects every event, but not absent.
	if pattern == nil {
		return invalidParameter("1 validation error detected: Value at 'filterPattern' failed to satisfy constraint: Member must not be null")
	}

	_, err := m.filterMatcher(*pattern)

	return err
}

// validateMetricFilter reports why PutMetricFilter refuses a filter, and gives a
// transformation without a unit the default one.
func (m *MemoryStorage) validateMetricFilter(filter *MetricFilter) error {
	if err := m.validateFilter(filter.LogGroupName, filter.FilterName, filter.FilterPattern); err != nil {
		return err
	}

	if len(filter.MetricTransformations) != 1 {
		return invalidParameter("1 validation error detected: Value at 'metricTransformations' failed to satisfy constraint: Member must have length equal to 1")
	}

	t := &filter.MetricTransformations[0]
	t.Unit = cmp.Or(t.Unit, defaultUnit)

	return validateTransformation(t)
}

func validateTransformation(t *MetricTransformation) error {
	if err := firstError(
		validateMember("metricTransformations.1.member.metricName", t.MetricName, maxMetricNameLength, metricNamePattern),
		validateMember("metricTransformations.1.member.metricNamespace", t.MetricNamespace, maxMetricNameLength, metricNamePattern),
		validateMember("metricTransformations.1.member.metricValue", t.MetricValue, maxMetricValueLength, nil),
	); err != nil {
		return err
	}

	switch {
	case !slices.Contains(standardUnits, t.Unit):
		return invalidParameter("1 validation error detected: Value at 'metricTransformations.1.member.unit' failed to satisfy constraint: Member must satisfy enum value set: [%s]", strings.Join(standardUnits, ", "))
	case len(t.Dimensions) > maxMetricDimensions:
		return invalidParameter("A metric filter can have at most %d dimensions.", maxMetricDimensions)
	case len(t.Dimensions) > 0 && t.DefaultValue != nil:
		return invalidParameter("A metric filter with dimensions cannot have a default value.")
	}

	for name, value := range t.Dimensions {
		if name == "" || value == "" || utf8.RuneCountInString(name) > maxDimensionLength || utf8.RuneCountInString(value) > maxDimensionLength {
			return invalidParameter("A dimension of a metric filter needs a name and a value of at most %d characters.", maxDimensionLength)
		}
	}

	return nil
}

// validateSubscriptionFilter reports why PutSubscriptionFilter refuses a filter.
func (m *MemoryStorage) validateSubscriptionFilter(filter *SubscriptionFilter) error {
	if err := m.validateFilter(filter.LogGroupName, filter.FilterName, filter.FilterPattern); err != nil {
		return err
	}

	switch {
	case filter.DestinationARN == "":
		return invalidParameter("1 validation error detected: Value at 'destinationArn' failed to satisfy constraint: Member must not be null")
	case filter.Distribution != "" && filter.Distribution != distributionByLogStream && filter.Distribution != distributionRandom:
		return invalidParameter("1 validation error detected: Value at 'distribution' failed to satisfy constraint: Member must satisfy enum value set: [%s, %s]", distributionRandom, distributionByLogStream)
	default:
		return nil
	}
}
