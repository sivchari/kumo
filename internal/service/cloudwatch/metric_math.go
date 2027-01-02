package cloudwatch

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
	"time"
)

// maxEvaluatedDatapoints bounds what the expressions of one request may build.
const maxEvaluatedDatapoints = 10 * maxMetricDataDatapoints

type valueKind int

const (
	scalarKind valueKind = iota
	seriesKind
	arrayKind
)

// mathValue is what an expression evaluates to: a scalar, a time series or an
// array of time series. A time series is held as the only element of series.
type mathValue struct {
	kind   valueKind
	scalar float64
	series []series
}

// evaluator evaluates the expressions of one GetMetricData request over the
// series of its MetricStat queries.
type evaluator struct {
	queries []MetricDataQuery
	metrics map[string]series
	start   time.Time
	end     time.Time
	now     time.Time

	values   map[string]mathValue
	visiting map[string]bool
	built    int
}

func newEvaluator(req *GetMetricDataRequest, metrics map[string]series, now time.Time) *evaluator {
	return &evaluator{
		queries:  req.MetricDataQueries,
		metrics:  metrics,
		start:    req.StartTime.Time,
		end:      req.EndTime.Time,
		now:      now,
		values:   make(map[string]mathValue),
		visiting: make(map[string]bool),
	}
}

// results returns the series that the query reports.
func (e *evaluator) results(query *MetricDataQuery) ([]series, error) {
	if query.MetricStat != nil {
		return []series{e.metrics[query.ID]}, nil
	}

	v, err := e.value(query.ID)
	if err == nil && v.kind == scalarKind {
		err = fmt.Errorf("the result must be a time series or an array of time series")
	}

	if err != nil {
		return nil, &Error{Code: errValidation, Message: fmt.Sprintf("Error in expression %q: %s", query.ID, err)}
	}

	result := slices.Clone(v.series)

	for i := range result {
		switch {
		case v.kind == seriesKind:
			result[i].label = query.Label
			if result[i].label == "" {
				result[i].label = query.ID
			}
		case query.Label != "":
			result[i].label = query.Label + " " + result[i].label
		}
	}

	return result, nil
}

// value returns the value of the query of that Id.
func (e *evaluator) value(id string) (mathValue, error) {
	if s, ok := e.metrics[id]; ok {
		return mathValue{kind: seriesKind, series: []series{s}}, nil
	}

	if v, ok := e.values[id]; ok {
		return v, nil
	}

	i := slices.IndexFunc(e.queries, func(q MetricDataQuery) bool { return q.ID == id })

	switch {
	case i < 0:
		return mathValue{}, fmt.Errorf("no query has the Id %q", id)
	case e.visiting[id]:
		return mathValue{}, fmt.Errorf("the query %q refers to itself", id)
	}

	e.visiting[id] = true
	defer delete(e.visiting, id)

	parsed, err := parseExpression(e.queries[i].Expression)
	if err != nil {
		return mathValue{}, err
	}

	v, err := e.eval(parsed)
	if err != nil {
		return mathValue{}, err
	}

	e.values[id] = v

	return v, nil
}

func (e *evaluator) eval(x expression) (mathValue, error) {
	switch x := x.(type) {
	case numberExpr:
		return mathValue{scalar: float64(x)}, nil
	case nameExpr:
		return e.value(string(x))
	case arrayExpr:
		return e.array(x)
	case binaryExpr:
		return e.binary(x)
	case callExpr:
		return e.call(x)
	default:
		return mathValue{}, fmt.Errorf("a string is only an argument of METRICS")
	}
}

func (e *evaluator) array(items arrayExpr) (mathValue, error) {
	result := mathValue{kind: arrayKind}

	for _, item := range items {
		v, err := e.eval(item)
		if err != nil {
			return mathValue{}, err
		}

		if v.kind == scalarKind {
			return mathValue{}, fmt.Errorf("an array holds time series only")
		}

		for _, s := range v.series {
			if err := e.count(s); err != nil {
				return mathValue{}, err
			}
		}

		result.series = append(result.series, v.series...)
	}

	return result, nil
}

// count adds a built series to what the request has built.
func (e *evaluator) count(s series) error {
	e.built += len(s.points) + 1
	if e.built > maxEvaluatedDatapoints {
		return fmt.Errorf("the expressions build more than %d datapoints", maxEvaluatedDatapoints)
	}

	return nil
}

func (e *evaluator) binary(x binaryExpr) (mathValue, error) {
	left, err := e.eval(x.x)
	if err != nil {
		return mathValue{}, err
	}

	right, err := e.eval(x.y)
	if err != nil {
		return mathValue{}, err
	}

	op := operators[x.op]

	switch {
	case left.kind == scalarKind && right.kind == scalarKind:
		return mathValue{scalar: op(left.scalar, right.scalar)}, nil
	case left.kind == arrayKind && right.kind == arrayKind:
		return mathValue{}, fmt.Errorf("%s does not combine two arrays", x.op)
	}

	result := mathValue{kind: max(left.kind, right.kind)}
	many := left

	if right.kind > left.kind {
		many = right
	}

	for i := range many.series {
		var s series

		switch {
		case left.kind == scalarKind:
			s = mapPoints(right.series[i], func(v float64) float64 { return op(left.scalar, v) })
		case right.kind == scalarKind:
			s = mapPoints(left.series[i], func(v float64) float64 { return op(v, right.scalar) })
		case left.kind == arrayKind:
			s = joinSeries(left.series[i], right.series[0], op)
		case right.kind == arrayKind:
			s = joinSeries(left.series[0], right.series[i], op)
		default:
			s = joinSeries(left.series[0], right.series[0], op)
		}

		if err := e.count(s); err != nil {
			return mathValue{}, err
		}

		result.series = append(result.series, s)
	}

	return result, nil
}

var operators = map[string]func(a, b float64) float64{
	"+":   func(a, b float64) float64 { return a + b },
	"-":   func(a, b float64) float64 { return a - b },
	"*":   func(a, b float64) float64 { return a * b },
	"/":   func(a, b float64) float64 { return a / b },
	"^":   math.Pow,
	"==":  func(a, b float64) float64 { return truth(a == b) },
	"!=":  func(a, b float64) float64 { return truth(a != b) },
	"<":   func(a, b float64) float64 { return truth(a < b) },
	"<=":  func(a, b float64) float64 { return truth(a <= b) },
	">":   func(a, b float64) float64 { return truth(a > b) },
	">=":  func(a, b float64) float64 { return truth(a >= b) },
	"AND": func(a, b float64) float64 { return truth(a != 0 && b != 0) },
	"&&":  func(a, b float64) float64 { return truth(a != 0 && b != 0) },
	"OR":  func(a, b float64) float64 { return truth(a != 0 || b != 0) },
	"||":  func(a, b float64) float64 { return truth(a != 0 || b != 0) },
}

func truth(b bool) float64 {
	if b {
		return 1
	}

	return 0
}

// withPoint appends a datapoint, dropping one that is no number, such as the
// result of a division by zero.
func withPoint(points []point, at int64, value float64) []point {
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return points
	}

	return append(points, point{at: at, value: value})
}

// derived returns a series computed from s, without points.
func derived(s series) series {
	return series{label: s.label, period: s.period}
}

func mapPoints(s series, f func(float64) float64) series {
	result := derived(s)
	for _, p := range s.points {
		result.points = withPoint(result.points, p.at, f(p.value))
	}

	return result
}

// joinSeries applies op to the datapoints of the same time, taking a value
// missing on one side as 0.
func joinSeries(a, b series, op func(x, y float64) float64) series {
	result := derived(a)
	if b.period > 0 && (result.period == 0 || b.period < result.period) {
		result.period = b.period
	}

	left, right := valuesByTime(a), valuesByTime(b)
	times := maps.Clone(left)
	maps.Copy(times, right)

	for _, at := range slices.Sorted(maps.Keys(times)) {
		result.points = withPoint(result.points, at, op(left[at], right[at]))
	}

	return result
}

func valuesByTime(s series) map[int64]float64 {
	values := make(map[int64]float64, len(s.points))
	for _, p := range s.points {
		values[p.at] = p.value
	}

	return values
}

// defaultPeriod is the period of a series no metric determines: the shortest
// of the request's metrics.
func (e *evaluator) defaultPeriod() int64 {
	var period int64

	for _, s := range e.metrics {
		if period == 0 || s.period < period {
			period = s.period
		}
	}

	if period == 0 {
		return 60
	}

	return period
}

// grid returns the start of every period of the time range.
func (e *evaluator) grid(period int64) ([]int64, error) {
	if period == 0 {
		period = e.defaultPeriod()
	}

	step := time.Duration(period) * time.Second
	first := roundStart(e.start, step, e.now)

	n := int64((e.end.Sub(first) + step - 1) / step)
	if n > maxMetricDataDatapoints {
		return nil, fmt.Errorf("the time range holds more than %d periods", maxMetricDataDatapoints)
	}

	times := make([]int64, 0, n)
	for i := range n {
		times = append(times, first.Unix()+i*period)
	}

	return times, nil
}

// functions maps the names of the supported functions to their implementations.
var functions map[string]func(e *evaluator, args []expression) (mathValue, error)

func init() {
	functions = map[string]func(e *evaluator, args []expression) (mathValue, error){
		"ABS":             elementwise(math.Abs),
		"CEIL":            elementwise(math.Ceil),
		"FLOOR":           elementwise(math.Floor),
		"LOG":             elementwise(math.Log),
		"LOG10":           elementwise(math.Log10),
		"SUM":             reduction(sumValues, false),
		"AVG":             reduction(averageValues, true),
		"MIN":             reduction(slices.Min[[]float64], false),
		"MAX":             reduction(slices.Max[[]float64], false),
		"DATAPOINT_COUNT": reduction(countValues, false),
		"DIFF":            sequential(func(prev, p point) float64 { return p.value - prev.value }),
		"DIFF_TIME":       sequential(func(prev, p point) float64 { return float64(p.at - prev.at) }),
		"RATE": sequential(func(prev, p point) float64 {
			return (p.value - prev.value) / float64(p.at-prev.at)
		}),
		"RUNNING_SUM":  runningSum,
		"FILL":         (*evaluator).fill,
		"IF":           (*evaluator).choose,
		"METRICS":      (*evaluator).allMetrics,
		"METRIC_COUNT": (*evaluator).metricCount,
		"REMOVE_EMPTY": (*evaluator).removeEmpty,
		"PERIOD":       (*evaluator).period,
		"TIME_SERIES":  (*evaluator).timeSeries,
	}
}

func (e *evaluator) call(x callExpr) (mathValue, error) {
	function, ok := functions[x.function]
	if !ok {
		return mathValue{}, fmt.Errorf("the function %s is not supported", x.function)
	}

	v, err := function(e, x.args)
	if err != nil {
		return mathValue{}, fmt.Errorf("%s: %w", x.function, err)
	}

	return v, nil
}

// arguments evaluates exactly n arguments.
func (e *evaluator) arguments(args []expression, n int) ([]mathValue, error) {
	if len(args) != n {
		return nil, fmt.Errorf("takes %d arguments", n)
	}

	values := make([]mathValue, n)

	for i, arg := range args {
		v, err := e.eval(arg)
		if err != nil {
			return nil, err
		}

		values[i] = v
	}

	return values, nil
}

// timeSeriesArgument evaluates the only argument, a time series or an array.
func (e *evaluator) timeSeriesArgument(args []expression) (mathValue, error) {
	values, err := e.arguments(args, 1)
	if err != nil {
		return mathValue{}, err
	}

	if values[0].kind == scalarKind {
		return mathValue{}, fmt.Errorf("takes a time series")
	}

	return values[0], nil
}

// each replaces every series of v with what f makes of it.
func (e *evaluator) each(v mathValue, f func(series) (series, error)) (mathValue, error) {
	result := mathValue{kind: v.kind, series: make([]series, 0, len(v.series))}

	for _, s := range v.series {
		made, err := f(s)
		if err != nil {
			return mathValue{}, err
		}

		if err := e.count(made); err != nil {
			return mathValue{}, err
		}

		result.series = append(result.series, made)
	}

	return result, nil
}

func elementwise(f func(float64) float64) func(*evaluator, []expression) (mathValue, error) {
	return func(e *evaluator, args []expression) (mathValue, error) {
		v, err := e.timeSeriesArgument(args)
		if err != nil {
			return mathValue{}, err
		}

		return e.each(v, func(s series) (series, error) { return mapPoints(s, f), nil })
	}
}

func sumValues(values []float64) float64 {
	var sum float64
	for _, v := range values {
		sum += v
	}

	return sum
}

func averageValues(values []float64) float64 {
	return sumValues(values) / float64(len(values))
}

func countValues(values []float64) float64 {
	return float64(len(values))
}

// reduction returns f over the values of a time series as a scalar, or over
// the values of each time of an array as a time series. With missingIsZero, a
// series without a value at a time counts as 0 there.
func reduction(f func([]float64) float64, missingIsZero bool) func(*evaluator, []expression) (mathValue, error) {
	return func(e *evaluator, args []expression) (mathValue, error) {
		v, err := e.timeSeriesArgument(args)
		if err != nil {
			return mathValue{}, err
		}

		if v.kind == seriesKind {
			values := make([]float64, 0, len(v.series[0].points))
			for _, p := range v.series[0].points {
				values = append(values, p.value)
			}

			if len(values) == 0 {
				return mathValue{scalar: math.NaN()}, nil
			}

			return mathValue{scalar: f(values)}, nil
		}

		byTime := make(map[int64][]float64)
		result := series{}

		for _, s := range v.series {
			result.period = s.period

			for _, p := range s.points {
				byTime[p.at] = append(byTime[p.at], p.value)
			}
		}

		for _, at := range slices.Sorted(maps.Keys(byTime)) {
			values := byTime[at]
			for missingIsZero && len(values) < len(v.series) {
				values = append(values, 0)
			}

			result.points = withPoint(result.points, at, f(values))
		}

		return mathValue{kind: seriesKind, series: []series{result}}, e.count(result)
	}
}

// sequential returns f of each datapoint and the one before it. The first
// datapoint of a series has none.
func sequential(f func(prev, p point) float64) func(*evaluator, []expression) (mathValue, error) {
	return func(e *evaluator, args []expression) (mathValue, error) {
		v, err := e.timeSeriesArgument(args)
		if err != nil {
			return mathValue{}, err
		}

		return e.each(v, func(s series) (series, error) {
			result := derived(s)
			for i := 1; i < len(s.points); i++ {
				result.points = withPoint(result.points, s.points[i].at, f(s.points[i-1], s.points[i]))
			}

			return result, nil
		})
	}
}

func runningSum(e *evaluator, args []expression) (mathValue, error) {
	v, err := e.timeSeriesArgument(args)
	if err != nil {
		return mathValue{}, err
	}

	return e.each(v, func(s series) (series, error) {
		var sum float64

		return mapPoints(s, func(v float64) float64 {
			sum += v

			return sum
		}), nil
	})
}

// fill gives every period without a datapoint one: a constant, the value of
// another series, the previous value (REPEAT) or one on the line between its
// neighbors (LINEAR).
func (e *evaluator) fill(args []expression) (mathValue, error) {
	if len(args) != 2 {
		return mathValue{}, fmt.Errorf("takes 2 arguments")
	}

	v, err := e.eval(args[0])
	if err != nil {
		return mathValue{}, err
	}

	if v.kind == scalarKind {
		return mathValue{}, fmt.Errorf("fills a time series")
	}

	var filler mathValue

	keyword, _ := args[1].(nameExpr)
	if keyword != "REPEAT" && keyword != "LINEAR" {
		filler, err = e.eval(args[1])
		if err == nil && filler.kind == arrayKind {
			err = fmt.Errorf("does not fill from an array")
		}

		if err != nil {
			return mathValue{}, err
		}
	}

	return e.each(v, func(s series) (series, error) {
		times, err := e.grid(s.period)
		if err != nil {
			return series{}, err
		}

		return fillSeries(s, times, string(keyword), filler), nil
	})
}

func fillSeries(s series, times []int64, keyword string, filler mathValue) series {
	result := derived(s)
	present := valuesByTime(s)

	var other map[int64]float64
	if filler.kind == seriesKind {
		other = valuesByTime(filler.series[0])
	}

	next := 0 // the first datapoint of s at or after the time

	for _, at := range times {
		for next < len(s.points) && s.points[next].at < at {
			next++
		}

		value, ok := present[at]

		switch {
		case ok:
		case keyword == "REPEAT":
			if ok = next > 0; ok {
				value = s.points[next-1].value
			}
		case keyword == "LINEAR":
			if ok = next > 0 && next < len(s.points); ok {
				a, b := s.points[next-1], s.points[next]
				value = a.value + (b.value-a.value)*float64(at-a.at)/float64(b.at-a.at)
			}
		case filler.kind == seriesKind:
			value, ok = other[at]
		default:
			value, ok = filler.scalar, true
		}

		if ok {
			result.points = withPoint(result.points, at, value)
		}
	}

	return result
}

// choose implements IF(condition, trueValue, falseValue): any value but 0 is
// true. Over a time series, a time at which the condition has no datapoint, or
// is false without a falseValue there, has none.
func (e *evaluator) choose(args []expression) (mathValue, error) {
	if len(args) == 2 {
		args = append(slices.Clip(args), nil)
	}

	if len(args) != 3 {
		return mathValue{}, fmt.Errorf("takes 2 or 3 arguments")
	}

	var values [3]*mathValue

	for i, arg := range args {
		if arg == nil {
			continue
		}

		v, err := e.eval(arg)
		if err == nil && v.kind == arrayKind {
			err = fmt.Errorf("does not take arrays")
		}

		if err != nil {
			return mathValue{}, err
		}

		values[i] = &v
	}

	condition, then, otherwise := values[0], values[1], values[2]

	if condition.kind == scalarKind {
		switch {
		case condition.scalar != 0:
			return *then, nil
		case otherwise != nil:
			return *otherwise, nil
		default:
			return mathValue{kind: seriesKind, series: []series{{}}}, nil
		}
	}

	result := derived(condition.series[0])
	whenTrue, whenFalse := lookup(then), lookup(otherwise)

	for _, p := range condition.series[0].points {
		if p.value != 0 {
			value, _ := whenTrue(p.at)
			result.points = withPoint(result.points, p.at, value)
		} else if value, ok := whenFalse(p.at); ok {
			result.points = withPoint(result.points, p.at, value)
		}
	}

	return mathValue{kind: seriesKind, series: []series{result}}, e.count(result)
}

// lookup returns the value of v at a time, and whether it has one there. A nil
// v has none.
func lookup(v *mathValue) func(at int64) (float64, bool) {
	switch {
	case v == nil:
		return func(int64) (float64, bool) { return 0, false }
	case v.kind == scalarKind:
		return func(int64) (float64, bool) { return v.scalar, true }
	default:
		values := valuesByTime(v.series[0])

		return func(at int64) (float64, bool) {
			value, ok := values[at]

			return value, ok
		}
	}
}

// allMetrics implements METRICS(), the series of the MetricStat queries, and
// METRICS("text"), those whose Id contains text.
func (e *evaluator) allMetrics(args []expression) (mathValue, error) {
	var filter string

	if len(args) > 0 {
		text, ok := args[0].(stringExpr)
		if !ok || len(args) > 1 {
			return mathValue{}, fmt.Errorf("takes at most a string")
		}

		filter = string(text)
	}

	result := mathValue{kind: arrayKind}

	for i := range e.queries {
		id := e.queries[i].ID
		if s, ok := e.metrics[id]; ok && strings.Contains(id, filter) {
			if err := e.count(s); err != nil {
				return mathValue{}, err
			}

			result.series = append(result.series, s)
		}
	}

	return result, nil
}

func (e *evaluator) arrayArgument(args []expression) (mathValue, error) {
	v, err := e.timeSeriesArgument(args)
	if err == nil && v.kind != arrayKind {
		err = fmt.Errorf("takes an array")
	}

	return v, err
}

func (e *evaluator) metricCount(args []expression) (mathValue, error) {
	v, err := e.arrayArgument(args)

	return mathValue{scalar: float64(len(v.series))}, err
}

func (e *evaluator) removeEmpty(args []expression) (mathValue, error) {
	v, err := e.arrayArgument(args)
	if err != nil {
		return mathValue{}, err
	}

	v.series = slices.DeleteFunc(slices.Clone(v.series), func(s series) bool { return len(s.points) == 0 })

	return v, nil
}

func (e *evaluator) period(args []expression) (mathValue, error) {
	if len(args) == 1 {
		if name, ok := args[0].(nameExpr); ok {
			if s, ok := e.metrics[string(name)]; ok {
				return mathValue{scalar: float64(s.period)}, nil
			}
		}
	}

	return mathValue{}, fmt.Errorf("takes the Id of a MetricStat query")
}

func (e *evaluator) timeSeries(args []expression) (mathValue, error) {
	values, err := e.arguments(args, 1)
	if err == nil && values[0].kind != scalarKind {
		err = fmt.Errorf("takes a scalar")
	}

	if err != nil {
		return mathValue{}, err
	}

	period := e.defaultPeriod()

	times, err := e.grid(period)
	if err != nil {
		return mathValue{}, err
	}

	result := series{period: period}
	for _, at := range times {
		result.points = withPoint(result.points, at, values[0].scalar)
	}

	return mathValue{kind: seriesKind, series: []series{result}}, e.count(result)
}
