package autoscaling

import (
	"slices"
	"strconv"
	"strings"
)

// cronField is the range of one field of a recurrence, and the names that
// stand for its values from the lowest on.
type cronField struct {
	lowest, highest int
	names           []string
}

// recurrenceFields are the fields of a recurrence: minute, hour, day of month,
// month and day of week, where both 0 and 7 are Sunday.
func recurrenceFields() []cronField {
	return []cronField{
		{lowest: 0, highest: 59},
		{lowest: 0, highest: 23},
		{lowest: 1, highest: 31},
		{lowest: 1, highest: 12, names: []string{"JAN", "FEB", "MAR", "APR", "MAY", "JUN", "JUL", "AUG", "SEP", "OCT", "NOV", "DEC"}},
		{lowest: 0, highest: 7, names: []string{"SUN", "MON", "TUE", "WED", "THU", "FRI", "SAT"}},
	}
}

// validRecurrence reports whether expr is a Unix cron expression.
func validRecurrence(expr string) bool {
	values := strings.Fields(expr)
	fields := recurrenceFields()

	if len(values) != len(fields) {
		return false
	}

	for i, field := range fields {
		for item := range strings.SplitSeq(values[i], ",") {
			if !field.accepts(item) {
				return false
			}
		}
	}

	return true
}

// accepts reports whether item is "*", a value or a range of values, with an
// optional step.
func (f cronField) accepts(item string) bool {
	span, step, stepped := strings.Cut(item, "/")
	if stepped {
		if n, err := strconv.ParseUint(step, 10, 8); err != nil || n == 0 {
			return false
		}
	}

	if span == "*" {
		return true
	}

	from, to, ranged := strings.Cut(span, "-")

	first, ok := f.value(from)
	if !ok || !ranged {
		return ok
	}

	last, ok := f.value(to)

	return ok && first <= last
}

func (f cronField) value(text string) (int, bool) {
	if i := slices.Index(f.names, strings.ToUpper(text)); i >= 0 {
		return f.lowest + i, true
	}

	n, err := strconv.ParseUint(text, 10, 8)

	return int(n), err == nil && int(n) >= f.lowest && int(n) <= f.highest
}
