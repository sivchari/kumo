package cloudwatch

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// mathFixture is a request over six minutes of two metrics: m1 is 2, 4, -, 8,
// -, 12 and m2 is 1, 0, 1, -, -, 4.
func mathFixture(t *testing.T, expression string) (*evaluator, *MetricDataQuery) {
	t.Helper()

	start := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	minutes := func(values map[int]float64) []point {
		points := []point{}

		for i := range 6 {
			if v, ok := values[i]; ok {
				points = append(points, point{at: start.Unix() + int64(i)*60, value: v})
			}
		}

		return points
	}

	req := &GetMetricDataRequest{
		StartTime: jsonTimestamp{start},
		EndTime:   jsonTimestamp{start.Add(6 * time.Minute)},
		MetricDataQueries: []MetricDataQuery{
			{ID: "m1", MetricStat: &MetricStat{}},
			{ID: "m2", MetricStat: &MetricStat{}},
			{ID: "e1", Expression: expression},
		},
	}
	metrics := map[string]series{
		"m1": {label: "a", period: 60, points: minutes(map[int]float64{0: 2, 1: 4, 3: 8, 5: 12})},
		"m2": {label: "b", period: 60, points: minutes(map[int]float64{0: 1, 1: 0, 2: 1, 5: 4})},
	}

	return newEvaluator(req, metrics, start.Add(time.Hour)), &req.MetricDataQueries[2]
}

// formatSeries writes each series as its label and minute:value datapoints.
func formatSeries(result []series) string {
	out := make([]string, 0, len(result))

	for _, s := range result {
		points := make([]string, 0, len(s.points))
		for _, p := range s.points {
			points = append(points, fmt.Sprintf("%d:%.4g", time.Unix(p.at, 0).UTC().Minute(), p.value))
		}

		out = append(out, s.label+"["+strings.Join(points, " ")+"]")
	}

	return strings.Join(out, " ")
}

func TestEvaluator_Results(t *testing.T) {
	tests := []struct {
		expression string
		want       string
	}{
		// A value missing on one side counts as 0, and a division by 0 leaves
		// no datapoint.
		{"m1+m2", "e1[0:3 1:4 2:1 3:8 5:16]"},
		{"m1/m2", "e1[0:2 2:0 5:3]"},
		{"2+m1*3", "e1[0:8 1:14 3:26 5:38]"},
		{"(2+m1)*3", "e1[0:12 1:18 3:30 5:42]"},
		{"-m1^2", "e1[0:-4 1:-16 3:-64 5:-144]"},
		{"2^3^2 * m2", "e1[0:512 1:0 2:512 5:2048]"},
		{"100 - 10 - 5 + m2", "e1[0:86 1:85 2:86 5:89]"},
		{"m1 > 3", "e1[0:0 1:1 3:1 5:1]"},
		{"m1 >= 4 AND m2 > 0", "e1[0:0 1:0 2:0 3:0 5:1]"},
		{"m1 == 2 || m2 == 4", "e1[0:1 1:0 2:0 3:0 5:1]"},
		{"IF(m1 > 3, m1, 0)", "e1[0:0 1:4 3:8 5:12]"},
		{"IF(m1 > 3, m2)", "e1[1:0 3:0 5:4]"},
		{"IF(AVG(m1) > 3, m2, m1)", "e1[0:1 1:0 2:1 5:4]"},
		{"m1 - AVG(m1)", "e1[0:-4.5 1:-2.5 3:1.5 5:5.5]"},
		{"m1 * SUM(m2) + MIN(m1) + MAX(m1)", "e1[0:26 1:38 3:62 5:86]"},
		{"SUM([m1,m2])", "e1[0:3 1:4 2:1 3:8 5:16]"},
		{"AVG(METRICS())", "e1[0:1.5 1:2 2:0.5 3:4 5:8]"},
		{"MIN(METRICS())", "e1[0:1 1:0 2:1 3:8 5:4]"},
		{`SUM(METRICS("2"))`, "e1[0:1 1:0 2:1 5:4]"},
		{"DATAPOINT_COUNT(METRICS())", "e1[0:2 1:2 2:1 3:1 5:2]"},
		{"m2 * DATAPOINT_COUNT(m1) * METRIC_COUNT(METRICS())", "e1[0:8 1:0 2:8 5:32]"},
		{"METRICS()*10", "a[0:20 1:40 3:80 5:120] b[0:10 1:0 2:10 5:40]"},
		{"FILL(m1, 0)", "e1[0:2 1:4 2:0 3:8 4:0 5:12]"},
		{"FILL(m1, REPEAT)", "e1[0:2 1:4 2:4 3:8 4:8 5:12]"},
		{"FILL(m1, LINEAR)", "e1[0:2 1:4 2:6 3:8 4:10 5:12]"},
		{"FILL(m1, m2)", "e1[0:2 1:4 2:1 3:8 5:12]"},
		{"DIFF(m1)", "e1[1:2 3:4 5:4]"},
		{"DIFF_TIME(m1)", "e1[1:60 3:120 5:120]"},
		{"RATE(m1)", "e1[1:0.03333 3:0.03333 5:0.03333]"},
		{"RUNNING_SUM(m1)", "e1[0:2 1:6 3:14 5:26]"},
		{"FLOOR(m1/3) + CEIL(m1/3)", "e1[0:1 1:3 3:5 5:8]"},
		{"ABS(0 - m2) + LOG10(m2*100) + LOG(m2/m2)", "e1[0:3 1:0 2:3 5:6.602]"},
		{"m1 / PERIOD(m1)", "e1[0:0.03333 1:0.06667 3:0.1333 5:0.2]"},
		{"TIME_SERIES(5)", "e1[0:5 1:5 2:5 3:5 4:5 5:5]"},
		{"SUM(REMOVE_EMPTY([m1, m1 / 0]) / 2)", "e1[0:1 1:2 3:4 5:6]"},
	}

	for _, tt := range tests {
		e, query := mathFixture(t, tt.expression)

		result, err := e.results(query)
		if err != nil {
			t.Errorf("%s: %v", tt.expression, err)

			continue
		}

		if got := formatSeries(result); got != tt.want {
			t.Errorf("%s = %s, want %s", tt.expression, got, tt.want)
		}
	}
}

func TestEvaluator_ResultsRefusesWhatItCannotEvaluate(t *testing.T) {
	tests := []struct {
		expression string
		want       string
	}{
		{"STDDEV(m1)", "the function STDDEV is not supported"},
		{"SELECT AVG(x) FROM y", "a Metrics Insights query is not supported"},
		{"m1 +", "ends too early"},
		{"(m1", "missing )"},
		{"m1 m2", `unexpected "m2"`},
		{"m1 % 2", "unexpected character"},
		{"m3 * 2", `no query has the Id "m3"`},
		{"e1 * 2", "refers to itself"},
		{"AVG(m1)", "must be a time series"},
		{"1 + 1", "must be a time series"},
		{"METRICS() + METRICS()", "does not combine two arrays"},
		{"SUM(1)", "takes a time series"},
		{"PERIOD(m1 * 2)", "takes the Id of a MetricStat query"},
		{"IF(m1, METRICS(), 0)", "does not take arrays"},
		{strings.Repeat("m1+", 700) + "m1", "at most 2048 characters"},
	}

	for _, tt := range tests {
		e, query := mathFixture(t, tt.expression)

		if _, err := e.results(query); err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%s: error %v, want %q", tt.expression, err, tt.want)
		}
	}
}
