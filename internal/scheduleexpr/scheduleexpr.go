// Package scheduleexpr checks the schedule expressions that EventBridge rules
// and EventBridge Scheduler accept. It does not compute when they are due.
package scheduleexpr

import (
	"slices"
	"strconv"
	"strings"
	"time"
)

// Rate reports whether expr is a rate expression such as rate(5 minutes).
//
// With agreeing set the unit has to be singular for 1 and plural above it, as
// rules require.
func Rate(expr string, agreeing bool) bool {
	inner, ok := arguments(expr, "rate")
	if !ok {
		return false
	}

	fields := strings.Fields(inner)
	if len(fields) != 2 {
		return false
	}

	value, ok := number(fields[0])
	if !ok || value == 0 {
		return false
	}

	unit, plural := strings.CutSuffix(fields[1], "s")
	if agreeing && plural != (value > 1) {
		return false
	}

	return unit == "minute" || unit == "hour" || unit == "day"
}

// At reports whether expr is a one-time expression such as
// at(2030-01-02T03:04:05).
func At(expr string) bool {
	const layout = "2006-01-02T15:04:05"

	inner, ok := arguments(expr, "at")
	// time.Parse accepts a fraction of a second that the layout lacks.
	if !ok || len(inner) != len(layout) {
		return false
	}

	_, err := time.Parse(layout, inner)

	return err == nil
}

// Cron reports whether expr is a cron expression of the fields minutes, hours,
// day of month, month, day of week and year, where exactly one of the two day
// fields is "?".
func Cron(expr string) bool {
	inner, ok := arguments(expr, "cron")
	if !ok {
		return false
	}

	values := strings.Fields(inner)
	fields := cronFields()

	if len(values) != len(fields) {
		return false
	}

	for i, f := range fields {
		if !f.valid(values[i]) {
			return false
		}
	}

	return (values[dayOfMonth] == "?") != (values[dayOfWeek] == "?")
}

// arguments returns what stands between the parentheses of name(...).
func arguments(expr, name string) (string, bool) {
	rest, ok := strings.CutPrefix(expr, name+"(")
	if !ok {
		return "", false
	}

	return strings.CutSuffix(rest, ")")
}

// number parses an unsigned decimal number.
func number(text string) (int, bool) {
	value, err := strconv.ParseUint(text, 10, 31)

	return int(value), err == nil
}

// The positions of the day fields of a cron expression.
const (
	dayOfMonth = 2
	dayOfWeek  = 4
)

// field is what one field of a cron expression accepts.
type field struct {
	lowest, highest int
	// names stand for the values from lowest on.
	names []string
	// special reports whether an item is one that only this field has.
	special func(f field, item string) bool
}

func cronFields() []field {
	months := []string{"JAN", "FEB", "MAR", "APR", "MAY", "JUN", "JUL", "AUG", "SEP", "OCT", "NOV", "DEC"}
	weekdays := []string{"SUN", "MON", "TUE", "WED", "THU", "FRI", "SAT"}

	return []field{
		{lowest: 0, highest: 59},
		{lowest: 0, highest: 23},
		{lowest: 1, highest: 31, special: monthDay},
		{lowest: 1, highest: 12, names: months},
		{lowest: 1, highest: 7, names: weekdays, special: weekDay},
		{lowest: 1970, highest: 2199},
	}
}

// valid reports whether text is a list of items of the field.
func (f field) valid(text string) bool {
	// "#" names one weekday of a month, so no list may hold it.
	if strings.Contains(text, "#") && strings.Contains(text, ",") {
		return false
	}

	for item := range strings.SplitSeq(text, ",") {
		if !f.item(item) {
			return false
		}
	}

	return true
}

// item reports whether item is "*", a value, a range, one of those with a step,
// or a special form of the field.
func (f field) item(item string) bool {
	if f.special != nil && f.special(f, item) {
		return true
	}

	span, step, stepped := strings.Cut(item, "/")
	if n, ok := number(step); stepped && (!ok || n == 0) {
		return false
	}

	if span == "*" {
		return true
	}

	from, to, ranged := strings.Cut(span, "-")
	if ranged && !f.value(to) {
		return false
	}

	return f.value(from)
}

// value reports whether text is a number or a name of the field.
func (f field) value(text string) bool {
	if slices.Contains(f.names, strings.ToUpper(text)) {
		return true
	}

	n, ok := number(text)

	return ok && n >= f.lowest && n <= f.highest
}

// monthDay reports whether item is "?", the last day ("L", "L-3", "LW") or the
// weekday closest to a day ("3W").
func monthDay(f field, item string) bool {
	if item == "?" || item == "L" || item == "LW" {
		return true
	}

	if offset, ok := strings.CutPrefix(item, "L-"); ok {
		return f.value(offset)
	}

	day, ok := strings.CutSuffix(item, "W")

	return ok && f.value(day)
}

// weekDay reports whether item is "?", "L", the last such weekday of a month
// ("6L") or the one of its weeks ("3#2").
func weekDay(f field, item string) bool {
	const lastWeek = 5

	if item == "?" || item == "L" {
		return true
	}

	if day, week, ok := strings.Cut(item, "#"); ok {
		n, isNumber := number(week)

		return f.value(day) && isNumber && n >= 1 && n <= lastWeek
	}

	day, ok := strings.CutSuffix(item, "L")

	return ok && f.value(day)
}
