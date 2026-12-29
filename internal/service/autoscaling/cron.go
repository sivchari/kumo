package autoscaling

import (
	"slices"
	"strconv"
	"strings"
	"time"
)

// searchDays bounds the search for a matching day: February 29 can be eight
// years away.
const searchDays = 8 * 366

const (
	minutesPerHour = 60
	minutesPerDay  = 24 * minutesPerHour
	oneDay         = 24 * time.Hour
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

// recurrence is a parsed Unix cron expression. Each field has a bit set for
// every value it matches.
type recurrence struct {
	minutes, hours, days, months, weekdays uint64
	// anyDay and anyWeekday are set for a field starting with "*". A day has to
	// match both fields then, and either one otherwise.
	anyDay, anyWeekday bool
}

// parseRecurrence parses a Unix cron expression.
func parseRecurrence(expr string) (recurrence, bool) {
	values := strings.Fields(expr)
	fields := recurrenceFields()

	if len(values) != len(fields) {
		return recurrence{}, false
	}

	sets := make([]uint64, len(fields))

	for i, field := range fields {
		for item := range strings.SplitSeq(values[i], ",") {
			set, ok := field.parse(item)
			if !ok {
				return recurrence{}, false
			}

			sets[i] |= set
		}
	}

	c := recurrence{
		minutes: sets[0], hours: sets[1], days: sets[2], months: sets[3], weekdays: sets[4],
		anyDay: strings.HasPrefix(values[2], "*"), anyWeekday: strings.HasPrefix(values[4], "*"),
	}
	if has(c.weekdays, 7) {
		c.weekdays |= 1 << int(time.Sunday)
	}

	return c, true
}

// parse returns the values of item, which is "*", a value or a range of values,
// with an optional step. A value with a step runs to the highest one.
func (f cronField) parse(item string) (uint64, bool) {
	span, stepText, stepped := strings.Cut(item, "/")
	step := 1

	if stepped {
		n, err := strconv.ParseUint(stepText, 10, 8)
		if err != nil || n == 0 {
			return 0, false
		}

		step = int(n)
	}

	first, last := f.lowest, f.highest

	if span != "*" {
		from, to, ranged := strings.Cut(span, "-")

		var ok bool

		if first, ok = f.value(from); !ok {
			return 0, false
		}

		switch {
		case ranged:
			if last, ok = f.value(to); !ok || first > last {
				return 0, false
			}
		case !stepped:
			last = first
		}
	}

	set := uint64(0)
	for v := first; v <= last; v += step {
		set |= 1 << v
	}

	return set, true
}

func (f cronField) value(text string) (int, bool) {
	if i := slices.Index(f.names, strings.ToUpper(text)); i >= 0 {
		return f.lowest + i, true
	}

	n, err := strconv.ParseUint(text, 10, 8)

	return int(n), err == nil && int(n) >= f.lowest && int(n) <= f.highest
}

func has(set uint64, value int) bool {
	return set&(1<<value) != 0
}

func (c *recurrence) onDay(day time.Time) bool {
	if !has(c.months, int(day.Month())) {
		return false
	}

	inMonth, inWeek := has(c.days, day.Day()), has(c.weekdays, int(day.Weekday()))
	if c.anyDay || c.anyWeekday {
		return inMonth && inWeek
	}

	return inMonth || inWeek
}

// next returns the first matching time at or after from, in the zone of from.
func (c *recurrence) next(from time.Time) (time.Time, bool) {
	year, month, date := from.Date()

	for i := range searchDays {
		// Noon exists on every day, whatever the zone does at midnight.
		day := time.Date(year, month, date+i, 12, 0, 0, 0, from.Location())
		if !c.onDay(day) {
			continue
		}

		for minute := range minutesPerDay {
			if t, ok := c.at(day, minute); ok && !t.Before(from) {
				return t, true
			}
		}
	}

	return time.Time{}, false
}

// last returns the latest matching time between from and to, in the zone of to.
func (c *recurrence) last(from, to time.Time) (time.Time, bool) {
	year, month, date := to.Date()

	for i := range searchDays {
		day := time.Date(year, month, date-i, 12, 0, 0, 0, to.Location())
		if day.Before(from.Add(-oneDay)) {
			break
		}

		if !c.onDay(day) {
			continue
		}

		for minute := minutesPerDay - 1; minute >= 0; minute-- {
			if t, ok := c.at(day, minute); ok && !t.After(to) {
				return t, !t.Before(from)
			}
		}
	}

	return time.Time{}, false
}

// at returns the minute of the day as a time, if its hour and minute match.
func (c *recurrence) at(day time.Time, minute int) (time.Time, bool) {
	hour, minute := minute/minutesPerHour, minute%minutesPerHour
	if !has(c.hours, hour) || !has(c.minutes, minute) {
		return time.Time{}, false
	}

	return time.Date(day.Year(), day.Month(), day.Day(), hour, minute, 0, 0, day.Location()), true
}

// validRecurrence reports whether expr is a Unix cron expression.
func validRecurrence(expr string) bool {
	_, ok := parseRecurrence(expr)

	return ok
}
