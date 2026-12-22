package budgets

import (
	"strconv"
	"time"
)

const (
	// defaultEndYear, defaultEndMonth and defaultEndDay form the end date
	// AWS assigns to a budget created without one (06/15/87 00:00 UTC, where
	// the 87 is the year 2087).
	defaultEndYear  = 2087
	defaultEndMonth = time.June
	defaultEndDay   = 15

	monthsPerQuarter = 3
	daysPerWeek      = 7
)

// now is the clock used for all timestamps; tests replace it.
var now = time.Now

// defaultEndTime returns the end date of a budget that has none.
func defaultEndTime() time.Time {
	return time.Date(defaultEndYear, defaultEndMonth, defaultEndDay, 0, 0, 0, 0, time.UTC)
}

// epochSeconds converts t to the epoch-seconds number the JSON protocol uses
// for timestamps.
func epochSeconds(t time.Time) float64 {
	return float64(t.Unix())
}

func fromEpochSeconds(v float64) time.Time {
	return time.Unix(int64(v), 0).UTC()
}

// parseEpochKey parses a PlannedBudgetLimits key (epoch seconds).
func parseEpochKey(key string) (time.Time, bool) {
	v, err := strconv.ParseInt(key, 10, 64)
	if err != nil || v < 0 {
		return time.Time{}, false
	}

	return time.Unix(v, 0).UTC(), true
}

// periodStart returns the start of the budget period of unit that contains t.
// A CUSTOM budget has no recurring period, so its default start is the day.
func periodStart(unit string, t time.Time) time.Time {
	t = t.UTC()
	y, m, d := t.Date()

	switch unit {
	case timeUnitDaily, timeUnitCustom:
		return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	case timeUnitWeekly:
		day := time.Date(y, m, d, 0, 0, 0, 0, time.UTC)

		return day.AddDate(0, 0, -int(day.Weekday()))
	case timeUnitQuarterly:
		first := time.Month((int(m)-1)/monthsPerQuarter*monthsPerQuarter + 1)

		return time.Date(y, first, 1, 0, 0, 0, 0, time.UTC)
	case timeUnitAnnually:
		return time.Date(y, time.January, 1, 0, 0, 0, 0, time.UTC)
	default:
		return time.Date(y, m, 1, 0, 0, 0, 0, time.UTC)
	}
}

// nextPeriodStart returns the start of the period that follows the one
// starting at start.
func nextPeriodStart(unit string, start time.Time) time.Time {
	switch unit {
	case timeUnitDaily:
		return start.AddDate(0, 0, 1)
	case timeUnitWeekly:
		return start.AddDate(0, 0, daysPerWeek)
	case timeUnitQuarterly:
		return start.AddDate(0, monthsPerQuarter, 0)
	case timeUnitAnnually:
		return start.AddDate(1, 0, 0)
	default:
		return start.AddDate(0, 1, 0)
	}
}

// currentPeriod returns the budget period that contains t. A CUSTOM budget
// is a single period spanning its whole time period.
func currentPeriod(b *Budget, t time.Time) TimePeriod {
	if b.TimeUnit == timeUnitCustom && b.TimePeriod != nil {
		return *b.TimePeriod
	}

	start := periodStart(b.TimeUnit, t)
	end := epochSeconds(nextPeriodStart(b.TimeUnit, start))
	startSeconds := epochSeconds(start)

	return TimePeriod{Start: &startSeconds, End: &end}
}

// applyDefaultTimePeriod fills the start and end date AWS assigns to a budget
// that does not specify them.
func applyDefaultTimePeriod(b *Budget, t time.Time) {
	if b.TimePeriod == nil {
		b.TimePeriod = &TimePeriod{}
	}

	if b.TimePeriod.Start == nil {
		start := epochSeconds(periodStart(b.TimeUnit, t))
		b.TimePeriod.Start = &start
	}

	if b.TimePeriod.End == nil {
		end := epochSeconds(defaultEndTime())
		b.TimePeriod.End = &end
	}
}
