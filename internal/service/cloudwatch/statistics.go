package cloudwatch

import (
	"cmp"
	"regexp"
	"slices"
	"strconv"
	"time"
)

// Statistic names.
const (
	statSampleCount = "SampleCount"
	statAverage     = "Average"
	statSum         = "Sum"
	statMinimum     = "Minimum"
	statMaximum     = "Maximum"
)

var basicStatistics = []string{statSampleCount, statAverage, statSum, statMinimum, statMaximum}

// percentileName matches p0 to p100. The other extended statistics of AWS,
// such as trimmed means, are not computed.
var percentileName = regexp.MustCompile(`^p(100(\.0{1,10})?|\d{1,2}(\.\d{1,10})?)$`)

// extendedStatisticName matches every form of extended statistic AWS has,
// including those that an alarm keeps without being evaluated.
var extendedStatisticName = regexp.MustCompile(
	`^((p|tm|wm|tc|ts)(100(\.\d+)?|\d{1,2}(\.\d+)?)|IQM|(TM|WM|TC|TS|PR)\((\d+(\.\d+)?%?)?:(\d+(\.\d+)?%?)?\))$`)

// periodStatistics is the observations of one period.
type periodStatistics struct {
	start       time.Time
	unit        string
	sampleCount float64
	sum         float64
	minimum     float64
	maximum     float64
	values      []ValueCount
	partial     bool
}

func (p *periodStatistics) add(r *MetricRecord) {
	if p.sampleCount == 0 {
		p.minimum, p.maximum = r.Minimum, r.Maximum
	}

	p.sampleCount += r.SampleCount
	p.sum += r.Sum
	p.minimum = min(p.minimum, r.Minimum)
	p.maximum = max(p.maximum, r.Maximum)
	p.values = append(p.values, r.Values...)
	p.partial = p.partial || r.Partial
}

// statistic returns the statistic of that name, which must be one of
// basicStatistics or a percentile. It reports false when the observations
// cannot tell it.
func (p *periodStatistics) statistic(name string) (float64, bool) {
	switch name {
	case statSampleCount:
		return p.sampleCount, true
	case statAverage:
		return p.sum / p.sampleCount, true
	case statSum:
		return p.sum, true
	case statMinimum:
		return p.minimum, true
	case statMaximum:
		return p.maximum, true
	}

	match := percentileName.FindStringSubmatch(name)
	if match == nil {
		return 0, false
	}

	percent, err := strconv.ParseFloat(match[1], 64)
	if err != nil {
		return 0, false
	}

	return p.percentile(percent)
}

// percentile returns the nearest-rank percentile. As in AWS there is none for
// negative values, or when observations are known only in aggregate.
func (p *periodStatistics) percentile(percent float64) (float64, bool) {
	if p.partial || p.minimum < 0 {
		return 0, false
	}

	slices.SortFunc(p.values, func(a, b ValueCount) int { return cmp.Compare(a.Value, b.Value) })

	// The allowance absorbs the rounding of percent, as in 99.9 of 1000.
	rank := percent*p.sampleCount/100 - p.sampleCount*1e-12

	var seen float64

	for _, v := range p.values {
		seen += v.Count
		if seen >= rank {
			return v.Value, true
		}
	}

	return p.maximum, true
}

// validPeriod reports whether seconds is a period AWS accepts.
func validPeriod(seconds int32) bool {
	switch seconds {
	case 1, 5, 10, 20, 30:
		return true
	default:
		return seconds > 0 && seconds%60 == 0
	}
}

// roundStart returns where the periods of a query from start begin. AWS rounds
// the start time down by how old it is, or to the period when below a minute.
func roundStart(start time.Time, period time.Duration, now time.Time) time.Time {
	const day = 24 * time.Hour

	unit := time.Minute

	switch age := now.Sub(start); {
	case period < time.Minute:
		unit = period
	case age > 63*day:
		unit = time.Hour
	case age > 15*day:
		unit = 5 * time.Minute
	}

	return start.UTC().Truncate(unit)
}

// aggregatePeriods returns the periods counted from start that hold records
// before end, in order. Records of another unit than unit are left out unless
// it is empty, and byUnit keeps the units of a period apart.
func aggregatePeriods(records []MetricRecord, start, end time.Time, period time.Duration, unit string, byUnit bool) []*periodStatistics {
	type key struct {
		start int64
		unit  string
	}

	periods := make(map[key]*periodStatistics)
	ordered := []*periodStatistics{}

	first, _ := slices.BinarySearchFunc(records, start, func(a MetricRecord, b time.Time) int {
		return a.Timestamp.Compare(b)
	})

	for i := first; i < len(records) && records[i].Timestamp.Before(end); i++ {
		record := &records[i]
		if unit != "" && record.Unit != unit {
			continue
		}

		at := start.Add(record.Timestamp.Sub(start).Truncate(period))

		k := key{start: at.Unix()}
		if byUnit {
			k.unit = record.Unit
		}

		p := periods[k]
		if p == nil {
			p = &periodStatistics{start: at, unit: k.unit}
			periods[k] = p
			ordered = append(ordered, p)
		}

		p.add(record)
	}

	slices.SortFunc(ordered, func(a, b *periodStatistics) int {
		return cmp.Or(a.start.Compare(b.start), cmp.Compare(a.unit, b.unit))
	})

	return ordered
}
