package cloudwatch

import (
	"fmt"
	"time"
)

// Limits of the Metrics of an alarm.
const (
	maxAlarmMetricStats = 10
	maxAlarmExpressions = 10
)

// validateAlarmRequest checks what PutMetricAlarm requires.
func validateAlarmRequest(req *PutMetricAlarmRequest) error {
	switch {
	case len(req.Metrics) > 0:
		if err := validateAlarmMetrics(req); err != nil {
			return err
		}
	case req.MetricName == "":
		return missingParameter("MetricName")
	case req.Namespace == "":
		return missingParameter("Namespace")
	}

	if req.ComparisonOperator == "" {
		return missingParameter("ComparisonOperator")
	}

	return nil
}

func missingParameter(name string) error {
	return &Error{Code: errMissingParameter, Message: "The parameter " + name + " is required"}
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
			return 0, &Error{Code: errInvalidParameter, Message: fmt.Sprintf("The Id %q is used by more than one query", query.ID)}
		}

		ids[query.ID] = true

		if err := validateMetricDataQuery(fmt.Sprintf("Metrics.member.%d", i+1), query); err != nil {
			return 0, err
		}

		if query.MetricStat != nil {
			stats++
		}

		if query.ReturnData == nil || *query.ReturnData {
			returned = append(returned, i)
		}
	}

	switch {
	case stats > maxAlarmMetricStats || len(queries)-stats > maxAlarmExpressions:
		return 0, &Error{Code: errInvalidParameter, Message: fmt.Sprintf(
			"Metrics can hold %d metrics and %d expressions", maxAlarmMetricStats, maxAlarmExpressions)}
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
