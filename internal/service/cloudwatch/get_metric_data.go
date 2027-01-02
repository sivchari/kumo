package cloudwatch

import (
	"context"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	maxMetricDataQueries = 500
	// maxMetricDataDatapoints is how many datapoints one page of GetMetricData
	// can hold.
	maxMetricDataDatapoints = 100800

	statusComplete    = "Complete"
	statusPartialData = "PartialData"
)

var queryID = regexp.MustCompile(`^[a-z][a-zA-Z0-9_]{0,254}$`)

// point is a datapoint of a series.
type point struct {
	at    int64 // Unix seconds
	value float64
}

// series is the datapoints of one GetMetricData result, oldest first.
type series struct {
	label  string
	period int64 // seconds, 0 when no metric determines it
	points []point
}

// GetMetricData returns the series of the queries that ask for data. Without
// math expressions, it returns a page of at most MaxDatapoints at a time; with
// them, as in AWS, there is no NextToken and every datapoint is returned.
func (s *MemoryStorage) GetMetricData(_ context.Context, req *GetMetricDataRequest) (*GetMetricDataResult, error) {
	if err := validateMetricDataRequest(req); err != nil {
		return nil, err
	}

	cursor, err := parseMetricDataToken(req.NextToken)
	if err != nil {
		return nil, err
	}

	now := time.Now()
	evaluator := newEvaluator(req, s.metricSeries(req, now), now)
	page := newMetricDataPage(req, cursor)

	for i := range req.MetricDataQueries {
		query := &req.MetricDataQueries[i]

		// Evaluated even when not returned, so that every error is reported.
		reported, err := evaluator.results(query)
		if err != nil {
			return nil, err
		}

		if query.ReturnData != nil && !*query.ReturnData {
			continue
		}

		for _, found := range reported {
			page.add(query.ID, found)
		}
	}

	return page.result(), nil
}

// metricDataPage collects the datapoints of one page of GetMetricData.
type metricDataPage struct {
	cursor    metricDataToken
	ascending bool
	budget    int
	results   []MetricDataResult
	last      metricDataToken
	truncated bool
}

func newMetricDataPage(req *GetMetricDataRequest, cursor metricDataToken) *metricDataPage {
	page := &metricDataPage{
		cursor:    cursor,
		ascending: req.ScanBy == scanByTimestampAscending,
		budget:    maxMetricDataDatapoints,
		results:   []MetricDataResult{},
	}

	switch {
	case slices.ContainsFunc(req.MetricDataQueries, func(q MetricDataQuery) bool { return q.Expression != "" }):
		page.budget = math.MaxInt
	case req.MaxDatapoints != nil:
		page.budget = int(*req.MaxDatapoints)
	}

	return page
}

// add appends the result of the series s of the query id, with the datapoints
// that are neither on an earlier page nor beyond this one.
func (p *metricDataPage) add(id string, s series) {
	index := len(p.results)
	points := slices.Clone(s.points)

	if !p.ascending {
		slices.Reverse(points)
	}

	points = p.cursor.remaining(index, points, p.ascending)
	status := statusComplete

	if len(points) > p.budget {
		points, status, p.truncated = points[:p.budget], statusPartialData, true
	}

	p.budget -= len(points)

	if len(points) > 0 {
		p.last = metricDataToken{index: index, at: points[len(points)-1].at}
	}

	p.results = append(p.results, newMetricDataResult(id, s.label, points, status))
}

func (p *metricDataPage) result() *GetMetricDataResult {
	result := &GetMetricDataResult{MetricDataResults: p.results}
	if p.truncated {
		result.NextToken = p.last.String()
	}

	return result
}

// metricSeries returns the series of each MetricStat query by its Id.
func (s *MemoryStorage) metricSeries(req *GetMetricDataRequest, now time.Time) map[string]series {
	s.mu.RLock()
	defer s.mu.RUnlock()

	result := make(map[string]series, len(req.MetricDataQueries))

	for _, query := range req.MetricDataQueries {
		stat := query.MetricStat
		if stat == nil {
			continue
		}

		start := roundStart(req.StartTime.Time, time.Duration(stat.Period)*time.Second, now)
		result[query.ID] = s.statSeriesLocked(&query, start, req.EndTime.Time)
	}

	return result
}

// statSeriesLocked returns the series of a MetricStat query, with its periods
// counted from start. The caller must hold at least a read lock.
func (s *MemoryStorage) statSeriesLocked(query *MetricDataQuery, start, end time.Time) series {
	stat := query.MetricStat

	found := series{label: query.Label, period: int64(stat.Period)}
	if found.label == "" {
		found.label = stat.Metric.MetricName
	}

	key := s.makeMetricKey(stat.Metric.Namespace, stat.Metric.MetricName, stat.Metric.Dimensions)

	metric, exists := s.Metrics[key]
	if !exists {
		return found
	}

	period := time.Duration(stat.Period) * time.Second

	for _, p := range aggregatePeriods(metric.Records, start, end, period, stat.Unit, false) {
		if value, ok := p.statistic(stat.Stat); ok {
			found.points = append(found.points, point{at: p.start.Unix(), value: value})
		}
	}

	return found
}

func newMetricDataResult(id, label string, points []point, status string) MetricDataResult {
	result := MetricDataResult{
		ID:         id,
		Label:      label,
		Timestamps: make([]jsonTimestamp, len(points)),
		Values:     make([]float64, len(points)),
		StatusCode: status,
	}

	for i, p := range points {
		result.Timestamps[i] = jsonTimestamp{time.Unix(p.at, 0).UTC()}
		result.Values[i] = p.value
	}

	return result
}

// metricDataToken is where a page of GetMetricData ended: the last datapoint
// it returned and the result that holds it.
type metricDataToken struct {
	index int
	at    int64
}

// String returns the NextToken of t.
func (t metricDataToken) String() string {
	return strconv.Itoa(t.index) + ":" + strconv.FormatInt(t.at, 10)
}

// parseMetricDataToken reads a NextToken. Without one, no page has come
// before: the token then ends ahead of the first result.
func parseMetricDataToken(token string) (metricDataToken, error) {
	if token == "" {
		return metricDataToken{index: -1}, nil
	}

	index, at, ok := strings.Cut(token, ":")
	i, indexErr := strconv.Atoi(index)
	seconds, atErr := strconv.ParseInt(at, 10, 64)

	if !ok || indexErr != nil || atErr != nil || i < 0 {
		return metricDataToken{}, errUnusableNextToken
	}

	return metricDataToken{index: i, at: seconds}, nil
}

// remaining returns the points of the result at index, in scan order, that
// the pages up to t did not hold.
func (t metricDataToken) remaining(index int, points []point, ascending bool) []point {
	switch {
	case index > t.index:
		return points
	case index < t.index:
		return nil
	}

	for i, p := range points {
		if ascending && p.at > t.at || !ascending && p.at < t.at {
			return points[i:]
		}
	}

	return nil
}

func validateMetricDataRequest(req *GetMetricDataRequest) error {
	if err := validateTimeRange(req.StartTime.Time, req.EndTime.Time); err != nil {
		return err
	}

	if len(req.MetricDataQueries) > maxMetricDataQueries {
		return &Error{Code: errInvalidParameter, Message: fmt.Sprintf(
			"The collection MetricDataQueries must not have a size greater than %d", maxMetricDataQueries)}
	}

	if req.ScanBy != "" && !slices.Contains(validScanBy, req.ScanBy) {
		return invalidEnumError("ScanBy", req.ScanBy, validScanBy)
	}

	if m := req.MaxDatapoints; m != nil && (*m < 1 || *m > maxMetricDataDatapoints) {
		return &Error{Code: errInvalidParameter, Message: fmt.Sprintf(
			"MaxDatapoints must be between 1 and %d", maxMetricDataDatapoints)}
	}

	ids := make(map[string]bool, len(req.MetricDataQueries))

	for i := range req.MetricDataQueries {
		query := &req.MetricDataQueries[i]
		if ids[query.ID] {
			return &Error{Code: errInvalidParameter, Message: fmt.Sprintf("The Id %q is used by more than one query", query.ID)}
		}

		ids[query.ID] = true

		if err := validateMetricDataQuery(fmt.Sprintf("MetricDataQueries.member.%d", i+1), query); err != nil {
			return err
		}
	}

	return nil
}

func validateMetricDataQuery(path string, query *MetricDataQuery) error {
	switch {
	case !queryID.MatchString(query.ID):
		return &Error{Code: errInvalidParameter, Message: "The parameter " + path +
			".Id must start with a lowercase letter and hold only letters, numbers and underscores"}
	case (query.MetricStat == nil) == (query.Expression == ""):
		return &Error{Code: errInvalidParameter, Message: path + " must have either MetricStat or Expression"}
	case query.Expression != "":
		if query.Period != nil {
			return validatePeriod(path+".Period", *query.Period)
		}

		return nil
	}

	stat := query.MetricStat

	switch {
	case stat.Metric.Namespace == "" || stat.Metric.MetricName == "":
		return &Error{Code: errMissingParameter, Message: "The parameter " + path + ".MetricStat.Metric requires Namespace and MetricName"}
	case !slices.Contains(basicStatistics, stat.Stat) && !percentileName.MatchString(stat.Stat):
		return &Error{Code: errInvalidParameter, Message: fmt.Sprintf(
			"Unsupported statistic %q: only %s and percentiles (p0 to p100) are computed",
			stat.Stat, strings.Join(basicStatistics, ", "))}
	}

	if err := validatePeriod(path+".MetricStat.Period", stat.Period); err != nil {
		return err
	}

	return validateUnit(path+".MetricStat.Unit", stat.Unit)
}
