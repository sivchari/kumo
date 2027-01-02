package cloudwatch

import (
	"context"
	"fmt"
	"slices"
	"time"
)

const (
	// maxStatisticsDatapoints is how many datapoints one GetMetricStatistics
	// call can answer.
	maxStatisticsDatapoints = 1440
	maxStatistics           = 5
	maxExtendedStatistics   = 10
)

var validUnits = []string{
	"Seconds", "Microseconds", "Milliseconds", "Bytes", "Kilobytes", "Megabytes", "Gigabytes", "Terabytes",
	"Bits", "Kilobits", "Megabits", "Gigabits", "Terabits", "Percent", "Count", "Bytes/Second",
	"Kilobytes/Second", "Megabytes/Second", "Gigabytes/Second", "Terabytes/Second", "Bits/Second",
	"Kilobits/Second", "Megabits/Second", "Gigabits/Second", "Terabits/Second", "Count/Second", unitNone,
}

// GetMetricStatistics returns the statistics of a metric for each period that
// has data, one datapoint for each unit.
func (s *MemoryStorage) GetMetricStatistics(_ context.Context, req *GetMetricStatisticsRequest) (*GetMetricStatisticsResult, error) {
	if err := validateMetricStatisticsRequest(req); err != nil {
		return nil, err
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	result := &GetMetricStatisticsResult{Label: req.MetricName, Datapoints: []Datapoint{}}

	metric, exists := s.Metrics[s.makeMetricKey(req.Namespace, req.MetricName, req.Dimensions)]
	if !exists {
		return result, nil
	}

	period := time.Duration(req.Period) * time.Second
	start := roundStart(req.StartTime.Time, period, time.Now())

	for _, p := range aggregatePeriods(metric.Records, start, req.EndTime.Time, period, req.Unit, true) {
		if dp, ok := newDatapoint(p, req.Statistics, req.ExtendedStatistics); ok {
			result.Datapoints = append(result.Datapoints, dp)
		}
	}

	return result, nil
}

// newDatapoint returns the requested statistics of a period, and false when it
// has none of them.
func newDatapoint(p *periodStatistics, statistics, extended []string) (Datapoint, bool) {
	dp := Datapoint{Timestamp: jsonTimestamp{p.start}, Unit: p.unit}
	fields := map[string]**float64{
		statSampleCount: &dp.SampleCount,
		statAverage:     &dp.Average,
		statSum:         &dp.Sum,
		statMinimum:     &dp.Minimum,
		statMaximum:     &dp.Maximum,
	}

	for _, name := range statistics {
		if v, ok := p.statistic(name); ok {
			*fields[name] = &v
		}
	}

	for _, name := range extended {
		if v, ok := p.statistic(name); ok {
			if dp.ExtendedStatistics == nil {
				dp.ExtendedStatistics = make(map[string]float64, len(extended))
			}

			dp.ExtendedStatistics[name] = v
		}
	}

	return dp, len(statistics) > 0 || len(dp.ExtendedStatistics) > 0
}

func validateMetricStatisticsRequest(req *GetMetricStatisticsRequest) error {
	if err := validateTimeRange(req.StartTime.Time, req.EndTime.Time); err != nil {
		return err
	}

	if err := validatePeriod("Period", req.Period); err != nil {
		return err
	}

	if err := validateStatistics(req.Statistics, req.ExtendedStatistics); err != nil {
		return err
	}

	if err := validateUnit("Unit", req.Unit); err != nil {
		return err
	}

	points := int64(req.EndTime.Sub(req.StartTime.Time) / (time.Duration(req.Period) * time.Second))
	if points > maxStatisticsDatapoints {
		return &Error{Code: errInvalidCombination, Message: fmt.Sprintf(
			"You have requested up to %d datapoints, which exceeds the limit of %d. "+
				"You may reduce the datapoints requested by increasing Period, or decreasing the time range.",
			points, maxStatisticsDatapoints)}
	}

	return nil
}

func validateStatistics(statistics, extended []string) error {
	switch {
	case len(statistics) == 0 && len(extended) == 0:
		return &Error{Code: errMissingParameter, Message: "One of the parameters Statistics and ExtendedStatistics is required"}
	case len(statistics) > 0 && len(extended) > 0:
		return &Error{Code: errInvalidCombination, Message: "Statistics and ExtendedStatistics cannot be used together"}
	case len(statistics) > maxStatistics || len(extended) > maxExtendedStatistics:
		return &Error{Code: errInvalidParameter, Message: fmt.Sprintf(
			"At most %d Statistics or %d ExtendedStatistics can be requested", maxStatistics, maxExtendedStatistics)}
	}

	for _, name := range statistics {
		if !slices.Contains(basicStatistics, name) {
			return invalidEnumError("Statistics", name, basicStatistics)
		}
	}

	for _, name := range extended {
		if !percentileName.MatchString(name) {
			return &Error{Code: errInvalidParameter, Message: fmt.Sprintf(
				"Unsupported extended statistic %q: only percentiles (p0 to p100) are computed", name)}
		}
	}

	return nil
}

func validateTimeRange(start, end time.Time) error {
	switch {
	case start.IsZero():
		return &Error{Code: errMissingParameter, Message: "The parameter StartTime is required"}
	case end.IsZero():
		return &Error{Code: errMissingParameter, Message: "The parameter EndTime is required"}
	case !start.Before(end):
		return &Error{Code: errInvalidParameter, Message: "The parameter StartTime must be less than the parameter EndTime"}
	default:
		return nil
	}
}

func validatePeriod(param string, period int32) error {
	switch {
	case period == 0:
		return &Error{Code: errMissingParameter, Message: "The parameter " + param + " is required"}
	case !validPeriod(period):
		return &Error{Code: errInvalidParameter, Message: "The parameter " + param + " must be 1, 5, 10, 20, 30 or a multiple of 60"}
	default:
		return nil
	}
}

func validateUnit(param, unit string) error {
	if unit != "" && !slices.Contains(validUnits, unit) {
		return invalidEnumError(param, unit, validUnits)
	}

	return nil
}
