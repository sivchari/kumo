package cloudwatch

import (
	"fmt"
	"math"
	"slices"
	"time"
	"unicode/utf8"
)

// Limits of PutMetricAlarm.
const (
	maxAlarmNameLength        = 255
	maxAlarmNames             = 100
	maxAlarmDescriptionLength = 1024
	maxAlarmActions           = 5
	maxAlarmTags              = 50
	maxAlarmMetricStats       = 10
	maxAlarmExpressions       = 10

	// An alarm looks back at most one day, or seven days with periods of at
	// least an hour.
	longAlarmPeriod          = 3600
	maxShortAlarmPeriodRange = 86400
	maxLongAlarmPeriodRange  = 604800
)

// staticOperators compare a metric with a fixed threshold. The operators of
// anomaly detection are not supported.
var staticOperators = []string{
	operatorGreaterThanOrEqual, operatorGreaterThan, operatorLessThan, operatorLessThanOrEqual,
}

var (
	validTreatMissingData = []string{treatBreaching, treatNotBreaching, treatIgnore, treatMissing}
	validLowSample        = []string{lowSampleEvaluate, lowSampleIgnore}
)

// validateAlarmRequest refuses an alarm that AWS refuses or that kumo cannot
// evaluate.
func validateAlarmRequest(req *PutMetricAlarmRequest) error {
	checks := []func(*PutMetricAlarmRequest) error{
		validateAlarmLimits, validateAlarmTarget, validateAlarmCondition, validateAlarmRange,
	}

	for _, check := range checks {
		if err := check(req); err != nil {
			return err
		}
	}

	return nil
}

func missingParameter(name string) error {
	return &Error{Code: errMissingParameter, Message: "The parameter " + name + " is required"}
}

func invalidParameter(format string, args ...any) error {
	return &Error{Code: errInvalidParameter, Message: fmt.Sprintf(format, args...)}
}

// validateAlarmLimits checks the sizes of what an alarm holds.
func validateAlarmLimits(req *PutMetricAlarmRequest) error {
	for _, limit := range []struct {
		name      string
		size, max int
	}{
		{"AlarmName", utf8.RuneCountInString(req.AlarmName), maxAlarmNameLength},
		{"AlarmDescription", utf8.RuneCountInString(req.AlarmDescription), maxAlarmDescriptionLength},
		{"AlarmActions", len(req.AlarmActions), maxAlarmActions},
		{"OKActions", len(req.OKActions), maxAlarmActions},
		{"InsufficientDataActions", len(req.InsufficientDataActions), maxAlarmActions},
		{"Tags", len(req.Tags), maxAlarmTags},
	} {
		if limit.size > limit.max {
			return invalidParameter("%s must not be larger than %d", limit.name, limit.max)
		}
	}

	return nil
}

// validateAlarmTarget checks what an alarm watches: one metric, or the
// queries of metric math.
func validateAlarmTarget(req *PutMetricAlarmRequest) error {
	if len(req.Metrics) > 0 {
		return validateAlarmMetrics(req)
	}

	switch {
	case req.MetricName == "":
		return missingParameter("MetricName")
	case req.Namespace == "":
		return missingParameter("Namespace")
	}

	if err := validateDimensions("Dimensions", req.Dimensions); err != nil {
		return err
	}

	if err := validateAlarmStatistic(req.Statistic, req.ExtendedStatistic); err != nil {
		return err
	}

	if err := validateAlarmPeriod(req.Period); err != nil {
		return err
	}

	return validateUnit("Unit", req.Unit)
}

func validateAlarmStatistic(statistic, extended string) error {
	switch {
	case statistic == "" && extended == "":
		return missingParameter("Statistic")
	case statistic != "" && extended != "":
		return &Error{Code: errInvalidCombination, Message: "An alarm has either Statistic or ExtendedStatistic"}
	case statistic != "" && !slices.Contains(basicStatistics, statistic):
		return invalidEnumError("Statistic", statistic, basicStatistics)
	case extended != "" && !extendedStatisticName.MatchString(extended):
		return invalidParameter("Invalid ExtendedStatistic %q", extended)
	}

	return nil
}

func validateAlarmPeriod(period int32) error {
	switch {
	case period == 0:
		return missingParameter("Period")
	case period != 10 && period != 20 && period != 30 && (period < 0 || period%60 != 0):
		return invalidParameter("Period must be 10, 20, 30 or a multiple of 60")
	}

	return nil
}

// validateAlarmCondition checks when the alarm goes to ALARM.
func validateAlarmCondition(req *PutMetricAlarmRequest) error {
	if req.ComparisonOperator == "" {
		return missingParameter("ComparisonOperator")
	}

	if !slices.Contains(staticOperators, req.ComparisonOperator) {
		return invalidEnumError("ComparisonOperator", req.ComparisonOperator, staticOperators)
	}

	switch {
	case req.Threshold == nil:
		return missingParameter("Threshold")
	case math.IsNaN(*req.Threshold) || math.IsInf(*req.Threshold, 0):
		return invalidParameter("Threshold must be a finite number")
	case req.EvaluationPeriods < 1:
		return invalidParameter("EvaluationPeriods must be at least 1")
	case req.DatapointsToAlarm != nil && (*req.DatapointsToAlarm < 1 || *req.DatapointsToAlarm > req.EvaluationPeriods):
		return invalidParameter("DatapointsToAlarm must be between 1 and EvaluationPeriods")
	case req.TreatMissingData != "" && !slices.Contains(validTreatMissingData, req.TreatMissingData):
		return invalidEnumError("TreatMissingData", req.TreatMissingData, validTreatMissingData)
	}

	if s := req.EvaluateLowSampleCountPercentile; s != "" && !slices.Contains(validLowSample, s) {
		return invalidEnumError("EvaluateLowSampleCountPercentile", s, validLowSample)
	}

	return nil
}

// validateAlarmRange checks how far back the evaluation periods reach.
func validateAlarmRange(req *PutMetricAlarmRequest) error {
	period := int64(req.Period)

	for _, query := range req.Metrics {
		if query.MetricStat != nil {
			period = max(period, int64(query.MetricStat.Period))
		}
	}

	limit := int64(maxShortAlarmPeriodRange)
	if period >= longAlarmPeriod {
		limit = maxLongAlarmPeriodRange
	}

	if period*int64(req.EvaluationPeriods) > limit {
		return &Error{Code: errInvalidCombination, Message: fmt.Sprintf(
			"Period times EvaluationPeriods must not be more than %d seconds", limit)}
	}

	return nil
}

// validateAlarmMetrics checks the queries of an alarm on metric math, which
// must yield the one time series the alarm watches.
func validateAlarmMetrics(req *PutMetricAlarmRequest) error {
	for _, single := range []struct {
		name string
		set  bool
	}{
		{"MetricName", req.MetricName != ""},
		{"Namespace", req.Namespace != ""},
		{"Dimensions", len(req.Dimensions) > 0},
		{"Period", req.Period != 0},
		{"Unit", req.Unit != ""},
		{"Statistic", req.Statistic != ""},
		{"ExtendedStatistic", req.ExtendedStatistic != ""},
	} {
		if single.set {
			return &Error{Code: errInvalidCombination, Message: "An alarm has either Metrics or " + single.name}
		}
	}

	returned, err := validateAlarmQueries(req.Metrics)
	if err != nil {
		return err
	}

	return validateAlarmSeries(req.Metrics, returned)
}

// validateAlarmQueries checks each query by itself and returns the index of
// the one that returns data.
func validateAlarmQueries(queries []MetricDataQuery) (int, error) {
	ids := make(map[string]bool, len(queries))
	returned := []int{}
	stats := 0

	for i := range queries {
		query := &queries[i]
		if ids[query.ID] {
			return 0, invalidParameter("The Id %q is used by more than one query", query.ID)
		}

		ids[query.ID] = true

		if err := validateMetricDataQuery(fmt.Sprintf("Metrics.member.%d", i+1), query); err != nil {
			return 0, err
		}

		if query.MetricStat != nil {
			stats++

			if err := validateAlarmPeriod(query.MetricStat.Period); err != nil {
				return 0, err
			}
		}

		if query.ReturnData == nil || *query.ReturnData {
			returned = append(returned, i)
		}
	}

	switch {
	case stats > maxAlarmMetricStats || len(queries)-stats > maxAlarmExpressions:
		return 0, invalidParameter("Metrics can hold %d metrics and %d expressions", maxAlarmMetricStats, maxAlarmExpressions)
	case len(returned) != 1:
		return 0, &Error{Code: errValidation, Message: "Exactly one element of the metrics list should return data."}
	}

	return returned[0], nil
}

// validateAlarmSeries refuses what evaluating the alarm would fail on, by
// evaluating the queries over metrics without data.
func validateAlarmSeries(queries []MetricDataQuery, returned int) error {
	now := time.Now()
	metrics := make(map[string]series, len(queries))

	for _, query := range queries {
		if stat := query.MetricStat; stat != nil {
			metrics[query.ID] = series{label: stat.Metric.MetricName, period: int64(stat.Period)}
		}
	}

	evaluator := newEvaluator(&GetMetricDataRequest{
		MetricDataQueries: queries,
		StartTime:         jsonTimestamp{now.Add(-time.Hour)},
		EndTime:           jsonTimestamp{now},
	}, metrics, now)

	for i := range queries {
		result, err := evaluator.results(&queries[i])
		if err != nil {
			return err
		}

		if i == returned && len(result) != 1 {
			return &Error{Code: errValidation, Message: "The expression of an alarm must return a single time series"}
		}
	}

	return nil
}
