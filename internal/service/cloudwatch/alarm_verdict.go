package cloudwatch

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	// extraEvaluationPeriods widens the evaluation range beyond the
	// evaluation periods, so that a datapoint that is late or missing can be
	// made up for. AWS does not document the width; its examples use 2.
	extraEvaluationPeriods = 2

	// dynamoDBNamespace holds metrics whose alarms always ignore missing data.
	dynamoDBNamespace = "AWS/DynamoDB"

	// alarmReasonTimeLayout is how AWS writes the time of a datapoint in a
	// StateReason.
	alarmReasonTimeLayout = "02/01/06 15:04:05"

	// alarmQueryID names the one query of an alarm on a single metric.
	alarmQueryID = "m1"
)

// datapoint is the value of one period of an evaluation range.
type datapoint struct {
	at      time.Time
	value   float64
	present bool
	few     bool // too few samples for its percentile to mean something
}

// alarmCondition is what the datapoints of an alarm are held against.
type alarmCondition struct {
	periods   int // EvaluationPeriods
	toAlarm   int // DatapointsToAlarm
	operator  string
	threshold float64
	missing   string // TreatMissingData
}

// judgement is what an evaluation range says about an alarm.
type judgement struct {
	state  string      // empty when the alarm keeps its state
	listed []datapoint // the datapoints that decided it, oldest first
	filled int         // the missing datapoints counted as treated
}

func conditionOf(alarm *Alarm) alarmCondition {
	condition := alarmCondition{
		periods:   int(alarm.EvaluationPeriods),
		toAlarm:   int(cmp.Or(alarm.DatapointsToAlarm, alarm.EvaluationPeriods)),
		operator:  alarm.ComparisonOperator,
		threshold: alarm.Threshold,
		missing:   cmp.Or(alarm.TreatMissingData, treatMissing),
	}

	if alarm.Namespace == dynamoDBNamespace {
		condition.missing = treatIgnore
	}

	return condition
}

func (c alarmCondition) breaches(value float64) bool {
	switch c.operator {
	case operatorGreaterThan:
		return value > c.threshold
	case operatorGreaterThanOrEqual:
		return value >= c.threshold
	case operatorLessThan:
		return value < c.threshold
	default:
		return value <= c.threshold
	}
}

func (c alarmCondition) split(points []datapoint) (breaching, within []datapoint) {
	for _, p := range points {
		if c.breaches(p.value) {
			breaching = append(breaching, p)
		} else {
			within = append(within, p)
		}
	}

	return breaching, within
}

// judge applies the evaluation of AWS to an evaluation range, oldest first.
// With as many datapoints as evaluation periods, the most recent ones decide
// and missing data plays no part. With fewer, TreatMissingData does.
func (c alarmCondition) judge(window []datapoint) judgement {
	present := recentDatapoints(window, c.periods)
	breaching, within := c.split(present)
	fill := c.periods - len(present)

	switch {
	case fill > 0 && c.missing == treatBreaching && len(breaching)+fill >= c.toAlarm:
		return judgement{state: stateAlarm, listed: breaching, filled: fill}
	case len(breaching) >= c.toAlarm:
		return judgement{state: stateAlarm, listed: breaching}
	case fill == 0 || c.missing == treatBreaching:
		return judgement{state: stateOK, listed: within}
	case c.missing == treatNotBreaching:
		return judgement{state: stateOK, listed: within, filled: fill}
	case len(within) > 0:
		return judgement{state: stateOK, listed: within}
	case c.missing == treatIgnore:
		return judgement{}
	case len(breaching) == 0:
		return judgement{state: stateInsufficientData}
	case c.lasting(window):
		return judgement{state: stateAlarm, listed: breaching}
	}

	return judgement{}
}

// lasting reports whether the oldest breaching datapoint within the evaluation
// periods is at least DatapointsToAlarm periods old. AWS then alarms although
// the data after it is missing, and not before.
func (c alarmCondition) lasting(window []datapoint) bool {
	recent := window[len(window)-c.periods:]
	oldest := slices.IndexFunc(recent, func(p datapoint) bool { return p.present && c.breaches(p.value) })

	return oldest >= 0 && len(recent)-oldest >= c.toAlarm
}

// recentDatapoints returns the last n periods of window that have data.
func recentDatapoints(window []datapoint, n int) []datapoint {
	present := slices.DeleteFunc(slices.Clone(window), func(p datapoint) bool { return !p.present })

	return present[max(0, len(present)-n):]
}

// evaluateLocked returns the state that the data of the metrics gives alarm at
// now, and false when the alarm keeps its state. The caller must hold at least
// a read lock.
func (s *MemoryStorage) evaluateLocked(alarm *Alarm, now time.Time) (alarmState, bool) {
	if !evaluable(alarm) {
		return alarmState{}, false
	}

	period := alarmPeriod(alarm)
	end := now.UTC().Truncate(min(period, time.Minute))

	window, err := s.alarmWindowLocked(alarm, end, now)
	if err != nil {
		return alarmState{}, false
	}

	condition := conditionOf(alarm)
	if slices.ContainsFunc(recentDatapoints(window, condition.periods), func(p datapoint) bool { return p.few }) {
		return alarmState{}, false
	}

	verdict := condition.judge(window)
	if verdict.state == "" {
		return alarmState{}, false
	}

	return alarmState{
		value:      verdict.state,
		reason:     condition.reason(alarm.StateValue, verdict),
		reasonData: reasonData(alarm, verdict, now),
	}, true
}

// evaluable reports whether kumo can evaluate alarm. Snapshots of older
// versions can hold alarms that PutMetricAlarm now refuses, and some extended
// statistics are accepted but not computed.
func evaluable(alarm *Alarm) bool {
	period := alarmPeriod(alarm)
	// Dividing the limit cannot overflow, as multiplying the periods can.
	if !slices.Contains(staticOperators, alarm.ComparisonOperator) || alarm.EvaluationPeriods < 1 ||
		period <= 0 || time.Duration(alarm.EvaluationPeriods) > maxLongAlarmPeriodRange*time.Second/period {
		return false
	}

	statistic := cmp.Or(alarm.Statistic, alarm.ExtendedStatistic)

	return len(alarm.Metrics) > 0 || slices.Contains(basicStatistics, statistic) || percentileName.MatchString(statistic)
}

// alarmQueries returns the queries that yield the time series alarm watches.
func alarmQueries(alarm *Alarm) []MetricDataQuery {
	if len(alarm.Metrics) > 0 {
		return alarm.Metrics
	}

	return []MetricDataQuery{{
		ID: alarmQueryID,
		MetricStat: &MetricStat{
			Metric: Metric{Namespace: alarm.Namespace, MetricName: alarm.MetricName, Dimensions: alarm.Dimensions},
			Period: alarm.Period,
			Stat:   cmp.Or(alarm.Statistic, alarm.ExtendedStatistic),
			Unit:   alarm.Unit,
		},
	}}
}

// alarmWindowLocked returns the datapoint of each period of the evaluation
// range of alarm that ends at end, oldest first.
func (s *MemoryStorage) alarmWindowLocked(alarm *Alarm, end, now time.Time) ([]datapoint, error) {
	period := alarmPeriod(alarm)
	window := make([]datapoint, int(alarm.EvaluationPeriods)+extraEvaluationPeriods)
	start := end.Add(-time.Duration(len(window)) * period)

	for i := range window {
		window[i].at = start.Add(time.Duration(i) * period)
	}

	points, err := s.alarmPointsLocked(alarmQueries(alarm), start, end, now)
	if err != nil {
		return nil, err
	}

	index := func(at int64) (int, bool) {
		i := int(time.Unix(at, 0).Sub(start) / period)

		return i, i >= 0 && i < len(window)
	}

	for _, p := range points {
		if i, ok := index(p.at); ok {
			window[i].value, window[i].present = p.value, true
		}
	}

	for _, at := range s.fewSamplesLocked(alarm, start, end) {
		if i, ok := index(at); ok {
			window[i].few = true
		}
	}

	return window, nil
}

// alarmPointsLocked evaluates the queries of an alarm and returns the
// datapoints of the one that returns data.
func (s *MemoryStorage) alarmPointsLocked(queries []MetricDataQuery, start, end, now time.Time) ([]point, error) {
	metrics := make(map[string]series, len(queries))

	for i := range queries {
		if queries[i].MetricStat != nil {
			metrics[queries[i].ID] = s.statSeriesLocked(&queries[i], start, end)
		}
	}

	evaluator := newEvaluator(&GetMetricDataRequest{
		MetricDataQueries: queries,
		StartTime:         jsonTimestamp{start},
		EndTime:           jsonTimestamp{end},
	}, metrics, now)

	for i := range queries {
		if queries[i].ReturnData != nil && !*queries[i].ReturnData {
			continue
		}

		result, err := evaluator.results(&queries[i])
		if err != nil {
			return nil, err
		}

		// PutMetricAlarm refuses queries that yield more than one series.
		if len(result) == 1 {
			return result[0].points, nil
		}
	}

	return nil, nil
}

// fewSamplesLocked returns the periods whose percentile rests on too few
// samples, for an alarm that ignores those.
func (s *MemoryStorage) fewSamplesLocked(alarm *Alarm, start, end time.Time) []int64 {
	match := percentileName.FindStringSubmatch(alarm.ExtendedStatistic)
	if alarm.EvaluateLowSampleCountPercentile != lowSampleIgnore || match == nil {
		return nil
	}

	percent, err := strconv.ParseFloat(match[1], 64)
	if err != nil || percent <= 0 || percent >= 100 {
		return nil
	}

	// As AWS documents: 10/(1-p) samples from the median up, 10/p below it.
	required := 1000 / min(percent, 100-percent)

	query := alarmQueries(alarm)[0]
	query.MetricStat.Stat = statSampleCount

	few := []int64{}

	for _, p := range s.statSeriesLocked(&query, start, end).points {
		if p.value < required {
			few = append(few, p.at)
		}
	}

	return few
}

var operatorWords = map[string]string{
	operatorGreaterThan:        "greater than",
	operatorGreaterThanOrEqual: "greater than or equal to",
	operatorLessThan:           "less than",
	operatorLessThanOrEqual:    "less than or equal to",
}

// reason words a verdict as the StateReason of AWS does.
func (c alarmCondition) reason(previous string, verdict judgement) string {
	treated := "NonBreaching"
	if c.missing == treatBreaching {
		treated = "Breaching"
	}

	switch {
	case verdict.state == stateInsufficientData:
		return fmt.Sprintf("Insufficient Data: %d datapoints were unknown.", c.periods)
	case len(verdict.listed) == 0:
		return fmt.Sprintf("Threshold Crossed: no datapoints were received for %d periods and "+
			"%d missing datapoints were treated as [%s].", c.periods, verdict.filled, treated)
	}

	listed := make([]string, 0, len(verdict.listed))
	for _, p := range slices.Backward(verdict.listed) {
		listed = append(listed, fmt.Sprintf("%s (%s)", decimal(p.value), p.at.Format(alarmReasonTimeLayout)))
	}

	verb := "was"
	if len(listed) > 1 {
		verb = "were"
	}

	needed := c.toAlarm

	if verdict.state == stateOK {
		verb += " not"
		needed = c.periods - c.toAlarm + 1
	}

	unit := "datapoint"
	if needed > 1 {
		unit = "datapoints"
	}

	filled := ""
	if verdict.filled > 0 {
		filled = fmt.Sprintf(" %d missing datapoints were treated as [%s].", verdict.filled, treated)
	}

	return fmt.Sprintf("Threshold Crossed: %d out of the last %d datapoints [%s] %s %s the threshold (%s) "+
		"(minimum %d %s for %s -> %s transition).%s",
		len(listed), c.periods-verdict.filled, strings.Join(listed, ", "), verb, operatorWords[c.operator],
		decimal(c.threshold), needed, unit, previous, verdict.state, filled)
}

// decimal writes a number with a decimal point, as AWS does in a StateReason.
func decimal(value float64) string {
	text := strconv.FormatFloat(value, 'f', -1, 64)
	if !strings.Contains(text, ".") {
		text += ".0"
	}

	return text
}

// reasonData returns the StateReasonData of a verdict.
func reasonData(alarm *Alarm, verdict judgement, now time.Time) string {
	data := alarmReasonData{
		Version:          alarmHistoryDataVersion,
		QueryDate:        now.UTC().Format(alarmHistoryTimestampLayout),
		Statistic:        cmp.Or(alarm.Statistic, alarm.ExtendedStatistic),
		Period:           int64(alarmPeriod(alarm) / time.Second),
		RecentDatapoints: []float64{},
		Threshold:        alarm.Threshold,
	}

	for _, p := range verdict.listed {
		data.RecentDatapoints = append(data.RecentDatapoints, p.value)
	}

	if len(verdict.listed) > 0 {
		data.StartDate = verdict.listed[0].at.Format(alarmHistoryTimestampLayout)
	}

	// Marshaling fails only on a value that is not finite, such as a result
	// of metric math; the state then has no data.
	encoded, err := json.Marshal(data)
	if err != nil {
		return ""
	}

	return string(encoded)
}
