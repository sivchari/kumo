package firehose

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

// The expressions of a custom prefix, which are written !{namespace:value}.
const (
	expressionStart       = "!{"
	timestampNamespace    = "timestamp"
	firehoseNamespace     = "firehose"
	errorTypeValue        = "error-output-type"
	randomStringValue     = "random-string"
	errorTypeExpression   = "!{firehose:error-output-type}"
	timestampExpression   = "!{timestamp:"
	defaultTimeExpression = "!{timestamp:yyyy/MM/dd/HH/}"
	randomStringLength    = 11
)

// The values of !{firehose:error-output-type} that kumo writes.
const (
	errorTypeProcessing = "processing-failed"
)

// dataPrefix returns the key prefix of an object of delivered records.
func dataPrefix(prefix string, at time.Time) string {
	if !strings.Contains(prefix, timestampExpression) {
		prefix += defaultTimeExpression
	}

	return expandPrefix(prefix, at, "")
}

// errorPrefix returns the key prefix of an object of records that failed
// processing. A destination without an error output prefix puts the type of the
// failure between its prefix and the time, as does an error output prefix that
// has no expression.
func errorPrefix(location *s3Location, at time.Time) string {
	prefix := location.errorPrefix
	if prefix == "" {
		prefix = location.prefix
	}

	if !strings.Contains(prefix, expressionStart) {
		prefix += errorTypeExpression + "/" + defaultTimeExpression
	}

	return expandPrefix(prefix, at, errorTypeProcessing)
}

// expandPrefix evaluates the expressions of a prefix for an object of records
// that arrived at. What is not an expression kumo evaluates is kept as written.
func expandPrefix(prefix string, at time.Time, errorType string) string {
	var expanded strings.Builder

	for {
		start := strings.Index(prefix, expressionStart)
		if start < 0 {
			break
		}

		end := strings.IndexByte(prefix[start:], '}')
		if end < 0 {
			break
		}

		expression := prefix[start : start+end+1]
		expanded.WriteString(prefix[:start])

		prefix = prefix[start+end+1:]
		namespace, value, _ := strings.Cut(expression[len(expressionStart):len(expression)-1], ":")

		switch {
		case namespace == timestampNamespace:
			expanded.WriteString(formatPattern(value, at))
		case namespace == firehoseNamespace && value == randomStringValue:
			expanded.WriteString(strings.ReplaceAll(uuid.NewString(), "-", "")[:randomStringLength])
		case namespace == firehoseNamespace && value == errorTypeValue && errorType != "":
			expanded.WriteString(errorType)
		default:
			expanded.WriteString(expression)
		}
	}

	expanded.WriteString(prefix)

	return expanded.String()
}

// formatPattern formats at by a pattern of Java's DateTimeFormatter: letters
// are fields, text in single quotes and everything else is literal.
func formatPattern(pattern string, at time.Time) string {
	var formatted strings.Builder

	for i := 0; i < len(pattern); {
		letter := pattern[i]

		if letter == '\'' {
			end := strings.IndexByte(pattern[i+1:], '\'')

			switch {
			case end < 0:
				formatted.WriteString(pattern[i+1:])

				return formatted.String()
			case end == 0:
				formatted.WriteByte('\'')
			default:
				formatted.WriteString(pattern[i+1 : i+1+end])
			}

			i += end + 2

			continue
		}

		width := 1
		for i+width < len(pattern) && pattern[i+width] == letter {
			width++
		}

		formatted.WriteString(formatField(letter, width, at))

		i += width
	}

	return formatted.String()
}

// numericFields are the fields of a pattern that are written as numbers.
var numericFields = map[byte]func(time.Time) int{
	'y': time.Time.Year,
	'u': time.Time.Year,
	'M': func(at time.Time) int { return int(at.Month()) },
	'd': time.Time.Day,
	'D': time.Time.YearDay,
	'H': time.Time.Hour,
	'h': func(at time.Time) int { return (at.Hour()+11)%12 + 1 },
	'm': time.Time.Minute,
	's': time.Time.Second,
}

// formatField formats one field of a pattern, and returns letters that name no
// field as they are.
func formatField(letter byte, width int, at time.Time) string {
	switch {
	case letter == 'M' && width > 2:
		return formatName(at.Month().String(), width)
	case letter == 'E':
		return formatName(at.Weekday().String(), width)
	case letter == 'a':
		return at.Format("PM")
	}

	field, ok := numericFields[letter]
	if !ok {
		return strings.Repeat(string(rune(letter)), width)
	}

	value := field(at)
	// A year of two letters is written without its century.
	if width == 2 && (letter == 'y' || letter == 'u') {
		value %= 100
	}

	return fmt.Sprintf("%0*d", width, value)
}

// formatName returns the name of a month or a day, short for a field of three
// letters or less.
func formatName(name string, width int) string {
	if width < 4 {
		return name[:3]
	}

	return name
}

// prefixProblem says why Firehose refuses a pair of prefixes, and is empty for
// a pair that it takes.
func prefixProblem(prefix, errorOutputPrefix string) string {
	for _, checked := range []string{prefix, errorOutputPrefix} {
		if problem := expressionProblem(checked); problem != "" {
			return problem
		}
	}

	switch {
	case strings.Contains(prefix, errorTypeExpression):
		return errorTypeExpression + " can only be used in ErrorOutputPrefix"
	case errorOutputPrefix == "" && strings.Contains(prefix, expressionStart):
		return "ErrorOutputPrefix cannot be empty when Prefix has expressions"
	case strings.Contains(errorOutputPrefix, expressionStart) && !strings.Contains(errorOutputPrefix, errorTypeExpression):
		return "ErrorOutputPrefix with expressions must include " + errorTypeExpression
	default:
		return ""
	}
}

// expressionProblem says which expression of a prefix Firehose cannot evaluate.
func expressionProblem(prefix string) string {
	for rest := prefix; ; {
		start := strings.Index(rest, expressionStart)
		if start < 0 {
			return ""
		}

		body, after, closed := strings.Cut(rest[start+len(expressionStart):], "}")
		namespace, value, _ := strings.Cut(body, ":")

		known := namespace == timestampNamespace ||
			namespace == firehoseNamespace && (value == errorTypeValue || value == randomStringValue) ||
			namespace == "partitionKeyFromQuery" || namespace == "partitionKeyFromLambda"

		if !closed || value == "" || !known {
			return "Invalid prefix expression in " + strconv.Quote(prefix)
		}

		rest = after
	}
}
