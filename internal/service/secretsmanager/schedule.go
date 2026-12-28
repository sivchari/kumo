package secretsmanager

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	minRotationDays   = 1
	maxRotationDays   = 1000
	minRateHours      = 4
	maxRateDays       = 999
	cronFieldCount    = 6
	cronSearchHours   = 24 * 366 * 2
	daysPerWeek       = 7
	maxDayOfMonth     = 31
	hoursPerDay       = 24
	monthsPerYear     = 12
	dowNthSeparator   = "#"
	cronMinutesZero   = "0"
	cronYearAny       = "*"
	cronNotSpecified  = "?"
	cronLastMarker    = "L"
	cronWildcard      = "*"
	rateUnitHourToken = "hour"

	// The messages AWS answers RotateSecret with.
	rateInHoursMessage     = "Rate in hour should be least 4 and less than 24."
	invalidScheduleMessage = "Invalid schedule expression."
)

var (
	rateExpression  = regexp.MustCompile(`^rate\((\d+) (hour|hours|day|days)\)$`)
	cronExpression  = regexp.MustCompile(`^cron\(([^)]*)\)$`)
	durationPattern = regexp.MustCompile(`^\d+h$`)
	schedulePattern = regexp.MustCompile(`^[0-9A-Za-z()#?*\-/, ]+$`)

	monthNames = map[string]int{
		"JAN": 1, "FEB": 2, "MAR": 3, "APR": 4, "MAY": 5, "JUN": 6,
		"JUL": 7, "AUG": 8, "SEP": 9, "OCT": 10, "NOV": 11, "DEC": 12,
	}
	// dowNames use the Secrets Manager numbering, where Sunday is 1.
	dowNames = map[string]int{"SUN": 1, "MON": 2, "TUE": 3, "WED": 4, "THU": 5, "FRI": 6, "SAT": 7}
)

// rotationSchedule computes the start of the next rotation window.
type rotationSchedule interface {
	// next returns the first rotation window start after the given time.
	next(after time.Time) (time.Time, bool)
}

// rateSchedule is a rate() expression.
type rateSchedule struct {
	every time.Duration
	days  bool
}

func (r rateSchedule) next(after time.Time) (time.Time, bool) {
	after = after.UTC()

	if r.days {
		midnight := time.Date(after.Year(), after.Month(), after.Day(), 0, 0, 0, 0, time.UTC)

		return midnight.Add(r.every), true
	}

	return after.Add(r.every).Truncate(time.Hour), true
}

// cronSchedule is a cron() expression. The ? wildcard of dayOfMonth or
// dayOfWeek is a matcher that accepts every day.
type cronSchedule struct {
	hours      map[int]bool
	months     map[int]bool
	dayOfMonth func(time.Time) bool
	dayOfWeek  func(time.Time) bool
}

func (c cronSchedule) next(after time.Time) (time.Time, bool) {
	t := after.UTC().Truncate(time.Hour).Add(time.Hour)

	for range cronSearchHours {
		if c.hours[t.Hour()] && c.months[int(t.Month())] &&
			c.dayOfMonth(t) && c.dayOfWeek(t) {
			return t, true
		}

		t = t.Add(time.Hour)
	}

	return time.Time{}, false
}

// validateRotationRules checks RotationRules against the documented limits.
func validateRotationRules(rules *RotationRules) error {
	if rules == nil {
		return nil
	}

	if rules.AutomaticallyAfterDays != 0 && (rules.AutomaticallyAfterDays < minRotationDays || rules.AutomaticallyAfterDays > maxRotationDays) {
		return newError(errInvalidParameter, "AutomaticallyAfterDays must be between %d and %d.", minRotationDays, maxRotationDays)
	}

	if rules.AutomaticallyAfterDays != 0 && rules.ScheduleExpression != "" {
		return newError(errInvalidParameter, "You can specify AutomaticallyAfterDays or ScheduleExpression, but not both.")
	}

	if rules.Duration != "" && (len(rules.Duration) < 2 || len(rules.Duration) > 3 || !durationPattern.MatchString(rules.Duration)) {
		return newError(errInvalidParameter, "Duration must be a number of hours such as 3h.")
	}

	var sched rotationSchedule

	if rules.ScheduleExpression != "" {
		var err error
		if sched, err = parseSchedule(rules.ScheduleExpression); err != nil {
			return err
		}
	}

	if err := checkRotationFrequency(sched); err != nil {
		return err
	}

	return checkRotationWindow(sched, rules.Duration)
}

// checkRotationFrequency refuses a schedule that rotates more often, or in
// hours less often, than a new one may. It is not part of parsing, so that a
// schedule stored before keeps running.
func checkRotationFrequency(sched rotationSchedule) error {
	switch s := sched.(type) {
	case rateSchedule:
		if !s.days && s.every >= hoursPerDay*time.Hour {
			return newError(errInvalidParameter, rateInHoursMessage)
		}
	case cronSchedule:
		if s.closestStarts() < minRateHours {
			return newError(errInvalidParameter, invalidScheduleMessage)
		}
	}

	return nil
}

// checkRotationWindow refuses a window that reaches into the next one or the
// next UTC day. duration is empty or matches durationPattern.
func checkRotationWindow(sched rotationSchedule, duration string) error {
	if duration == "" {
		return nil
	}

	hours, err := strconv.Atoi(strings.TrimSuffix(duration, "h"))
	if err != nil || hours < 1 {
		return newError(errInvalidParameter, "The rotation window can be as small as one hour.")
	}

	// A rate in days, and AutomaticallyAfterDays, start at midnight.
	longest := hoursPerDay

	switch s := sched.(type) {
	case rateSchedule:
		if !s.days {
			longest = int(s.every / time.Hour)
		}
	case cronSchedule:
		longest = s.closestStarts()

		for start := range s.hours {
			longest = min(longest, hoursPerDay-start)
		}
	}

	if hours > longest {
		return newError(errInvalidParameter,
			"The rotation window must not extend into the next rotation window or the next UTC day.")
	}

	return nil
}

// closestStarts returns the fewest hours between two windows that start on the
// same day, or a whole day when only one does.
func (c cronSchedule) closestStarts() int {
	closest := hoursPerDay
	starts := slices.Sorted(maps.Keys(c.hours))

	for i := 1; i < len(starts); i++ {
		closest = min(closest, starts[i]-starts[i-1])
	}

	return closest
}

// nextRotation returns when the next automatic rotation starts, or nil when the
// rules define no schedule.
func nextRotation(rules *RotationRules, now time.Time) *time.Time {
	if rules == nil {
		return nil
	}

	if rules.AutomaticallyAfterDays > 0 {
		next := now.AddDate(0, 0, int(rules.AutomaticallyAfterDays))

		return &next
	}

	if rules.ScheduleExpression == "" {
		return nil
	}

	sched, err := parseSchedule(rules.ScheduleExpression)
	if err != nil {
		return nil
	}

	if next, ok := sched.next(now); ok {
		return &next
	}

	return nil
}

// parseSchedule parses a Secrets Manager rate() or cron() expression.
func parseSchedule(expr string) (rotationSchedule, error) {
	if len(expr) > maxScheduleLength || !schedulePattern.MatchString(expr) {
		return nil, newError(errInvalidParameter, "ScheduleExpression %q is not valid.", expr)
	}

	if m := rateExpression.FindStringSubmatch(expr); m != nil {
		return parseRate(m[1], m[2])
	}

	if m := cronExpression.FindStringSubmatch(expr); m != nil {
		sched, err := parseCron(m[1])
		if err != nil {
			return nil, newError(errInvalidParameter, invalidScheduleMessage)
		}

		return sched, nil
	}

	return nil, newError(errInvalidParameter, "ScheduleExpression must be a rate() or cron() expression.")
}

// maxScheduleLength is the longest ScheduleExpression.
const maxScheduleLength = 256

// parseRate builds a rate schedule. Secrets Manager rotates at most every four
// hours and at most every 999 days.
func parseRate(value, unit string) (rotationSchedule, error) {
	n, err := strconv.Atoi(value)
	if err != nil || n < 1 {
		return nil, newError(errInvalidParameter, "The rate value must be a positive integer.")
	}

	if strings.HasPrefix(unit, rateUnitHourToken) {
		if n < minRateHours {
			return nil, newError(errInvalidParameter, rateInHoursMessage)
		}

		return rateSchedule{every: time.Duration(n) * time.Hour}, nil
	}

	if n > maxRateDays {
		return nil, newError(errInvalidParameter, "A rate in days must be at most %d days.", maxRateDays)
	}

	return rateSchedule{every: time.Duration(n) * hoursPerDay * time.Hour, days: true}, nil
}

// parseCron parses the six fields inside cron(): minutes hours day-of-month
// month day-of-week year. Rotation windows start on the hour, so minutes must
// be 0 and the year must be *.
func parseCron(body string) (rotationSchedule, error) {
	fields := strings.Fields(body)
	if len(fields) != cronFieldCount {
		return nil, fmt.Errorf("a cron expression needs %d fields", cronFieldCount)
	}

	minutes, hours, dom, month, dow, year := fields[0], fields[1], fields[2], fields[3], fields[4], fields[5]

	if minutes != cronMinutesZero {
		return nil, fmt.Errorf("the minutes field must be 0")
	}

	if year != cronYearAny {
		return nil, fmt.Errorf("the year field must be *")
	}

	if (dom == cronNotSpecified) == (dow == cronNotSpecified) {
		return nil, fmt.Errorf("exactly one of day-of-month and day-of-week must be ?")
	}

	var (
		sched cronSchedule
		err   error
	)

	if sched.hours, err = parseCronList(hours, 0, hoursPerDay-1, nil); err != nil {
		return nil, fmt.Errorf("hours: %w", err)
	}

	if sched.months, err = parseCronList(month, 1, monthsPerYear, monthNames); err != nil {
		return nil, fmt.Errorf("month: %w", err)
	}

	if sched.dayOfMonth, err = parseDayOfMonth(dom); err != nil {
		return nil, fmt.Errorf("day-of-month: %w", err)
	}

	if sched.dayOfWeek, err = parseDayOfWeek(dow); err != nil {
		return nil, fmt.Errorf("day-of-week: %w", err)
	}

	return sched, nil
}

// anyDay is the matcher of the ? wildcard.
func anyDay(time.Time) bool { return true }

// parseDayOfMonth returns a matcher for the day-of-month field.
func parseDayOfMonth(field string) (func(time.Time) bool, error) {
	switch field {
	case cronNotSpecified:
		return anyDay, nil
	case cronLastMarker:
		return func(t time.Time) bool { return t.AddDate(0, 0, 1).Month() != t.Month() }, nil
	}

	days, err := parseCronList(field, 1, maxDayOfMonth, nil)
	if err != nil {
		return nil, err
	}

	return func(t time.Time) bool { return days[t.Day()] }, nil
}

// parseDayOfWeek returns a matcher for the day-of-week field. It
// understands lists, ranges, steps, names, DAY#n (the nth DAY of the month),
// DAYL (the last DAY of the month) and a lone L (the last day of the week).
func parseDayOfWeek(field string) (func(time.Time) bool, error) {
	if field == cronNotSpecified {
		return anyDay, nil
	}

	if day, nth, ok := strings.Cut(field, dowNthSeparator); ok {
		d, err := parseCronList(day, 1, daysPerWeek, dowNames)
		if err != nil || len(d) != 1 {
			return nil, fmt.Errorf("%q is not a single weekday", day)
		}

		n, err := strconv.Atoi(nth)
		if err != nil || n < 1 || n > 5 {
			return nil, fmt.Errorf("the occurrence in %q must be 1-5", field)
		}

		return func(t time.Time) bool { return d[awsWeekday(t)] && (t.Day()-1)/daysPerWeek+1 == n }, nil
	}

	if field == cronLastMarker {
		return func(t time.Time) bool { return t.Weekday() == time.Saturday }, nil
	}

	if strings.HasSuffix(field, cronLastMarker) {
		d, err := parseCronList(strings.TrimSuffix(field, cronLastMarker), 1, daysPerWeek, dowNames)
		if err != nil || len(d) != 1 {
			return nil, fmt.Errorf("%q is not a single weekday", field)
		}

		return func(t time.Time) bool { return d[awsWeekday(t)] && t.AddDate(0, 0, daysPerWeek).Month() != t.Month() }, nil
	}

	days, err := parseCronList(field, 1, daysPerWeek, dowNames)
	if err != nil {
		return nil, err
	}

	return func(t time.Time) bool { return days[awsWeekday(t)] }, nil
}

// awsWeekday numbers weekdays the Secrets Manager way, Sunday being 1.
func awsWeekday(t time.Time) int {
	return int(t.Weekday()) + 1
}

// parseCronList expands a comma-separated cron field of values, ranges
// (a-b), steps (a/n, a-b/n, */n) and the * wildcard into a set within lo..hi.
func parseCronList(field string, lo, hi int, names map[string]int) (map[int]bool, error) {
	set := make(map[int]bool)

	for part := range strings.SplitSeq(field, ",") {
		base, stepText, hasStep := strings.Cut(part, "/")

		step := 1

		if hasStep {
			n, err := strconv.Atoi(stepText)
			if err != nil || n < 1 {
				return nil, fmt.Errorf("%q has an invalid step", part)
			}

			step = n
		}

		from, to, err := parseCronRange(base, lo, hi, hasStep, names)
		if err != nil {
			return nil, err
		}

		for v := from; v <= to; v += step {
			set[v] = true
		}
	}

	return set, nil
}

// parseCronRange resolves the range part of a cron list item. A lone value
// with a step runs to the end of the field's range.
func parseCronRange(base string, lo, hi int, hasStep bool, names map[string]int) (from, to int, err error) {
	if base == cronWildcard || (base == "" && hasStep) {
		return lo, hi, nil
	}

	first, last, isRange := strings.Cut(base, "-")

	from, err = cronValue(first, lo, hi, names)
	if err != nil {
		return 0, 0, err
	}

	switch {
	case isRange:
		to, err = cronValue(last, lo, hi, names)
		if err != nil {
			return 0, 0, err
		}

		if to < from {
			return 0, 0, fmt.Errorf("%q is a descending range", base)
		}
	case hasStep:
		to = hi
	default:
		to = from
	}

	return from, to, nil
}

// cronValue parses one number or name within lo..hi.
func cronValue(text string, lo, hi int, names map[string]int) (int, error) {
	if v, ok := names[strings.ToUpper(text)]; ok {
		return v, nil
	}

	v, err := strconv.Atoi(text)
	if err != nil || v < lo || v > hi {
		return 0, fmt.Errorf("%q is not a value between %d and %d", text, lo, hi)
	}

	return v, nil
}
