package cloudwatch

import (
	"context"
	"fmt"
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
	points []point
}

// GetMetricData returns the series of the queries that ask for data, a page of
// at most MaxDatapoints at a time.
func (s *MemoryStorage) GetMetricData(_ context.Context, req *GetMetricDataRequest) (*GetMetricDataResult, error) {
	if err := validateMetricDataRequest(req); err != nil {
		return nil, err
	}

	cursor, err := parseMetricDataToken(req.NextToken)
	if err != nil {
		return nil, err
	}

	metrics := s.metricSeries(req)
	ascending := req.ScanBy == scanByTimestampAscending
	budget := maxMetricDataDatapoints

	if req.MaxDatapoints != nil {
		budget = int(*req.MaxDatapoints)
	}

	result := &GetMetricDataResult{MetricDataResults: []MetricDataResult{}}
	index, truncated := 0, false

	for _, query := range req.MetricDataQueries {
		if query.ReturnData != nil && !*query.ReturnData {
			continue
		}

		points := slices.Clone(metrics[query.ID].points)
		if !ascending {
			slices.Reverse(points)
		}

		points = cursor.remaining(index, points, ascending)
		status := statusComplete

		if len(points) > budget {
			points, status, truncated = points[:budget], statusPartialData, true
		}

		budget -= len(points)

		if len(points) > 0 {
			result.NextToken = metricDataToken{index: index, at: points[len(points)-1].at}.String()
		}

		result.MetricDataResults = append(result.MetricDataResults,
			newMetricDataResult(query.ID, metrics[query.ID].label, points, status))
		index++
	}

	if !truncated {
		result.NextToken = ""
	}

	return result, nil
}

// metricSeries returns the series of each MetricStat query by its Id.
func (s *MemoryStorage) metricSeries(req *GetMetricDataRequest) map[string]series {
	s.mu.RLock()
	defer s.mu.RUnlock()

	now := time.Now()
	result := make(map[string]series, len(req.MetricDataQueries))

	for _, query := range req.MetricDataQueries {
		stat := query.MetricStat
		if stat == nil {
			continue
		}

		found := series{label: query.Label}
		if found.label == "" {
			found.label = stat.Metric.MetricName
		}

		key := s.makeMetricKey(stat.Metric.Namespace, stat.Metric.MetricName, stat.Metric.Dimensions)
		if metric, exists := s.Metrics[key]; exists {
			period := time.Duration(stat.Period) * time.Second
			start := roundStart(req.StartTime.Time, period, now)

			for _, p := range aggregatePeriods(metric.Records, start, req.EndTime.Time, period, stat.Unit, false) {
				if value, ok := p.statistic(stat.Stat); ok {
					found.points = append(found.points, point{at: p.start.Unix(), value: value})
				}
			}
		}

		result[query.ID] = found
	}

	return result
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
		return metricDataToken{}, &Error{Code: errInvalidNextToken, Message: "The service couldn't process the NextToken"}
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
		return &Error{Code: errValidation, Message: fmt.Sprintf("Error in expression %q: metric math is not supported", query.ID)}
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
