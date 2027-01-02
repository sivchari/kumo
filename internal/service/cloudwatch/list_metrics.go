package cloudwatch

import (
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/sivchari/kumo/internal/service"
)

// maxListedMetrics is the number of metrics a page of ListMetrics holds.
const maxListedMetrics = 500

const (
	// recentlyActiveThreeHours is the only value of RecentlyActive.
	recentlyActiveThreeHours = "PT3H"
	recentlyActiveWindow     = 3 * time.Hour
)

// ListMetrics returns the metrics that match the request, a page at a time,
// ordered by namespace, name and dimensions.
func (s *MemoryStorage) ListMetrics(_ context.Context, req *ListMetricsRequest) (*ListMetricsResult, error) {
	if req.RecentlyActive != "" && req.RecentlyActive != recentlyActiveThreeHours {
		return nil, &Error{Code: errInvalidParameter, Message: fmt.Sprintf(
			"The parameter RecentlyActive must be %s", recentlyActiveThreeHours)}
	}

	after, err := parseListMetricsToken(req.NextToken)
	if err != nil {
		return nil, err
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	keys := s.listedKeys(req, after, time.Now())
	result := &ListMetricsResult{Metrics: []Metric{}}

	if len(keys) > maxListedMetrics {
		keys = keys[:maxListedMetrics]
		result.NextToken = listMetricsToken(keys[maxListedMetrics-1])
	}

	// Source accounts are only reported to a monitoring account that asks.
	linked := req.IncludeLinkedAccts != nil && *req.IncludeLinkedAccts

	for _, key := range keys {
		m := s.Metrics[key]
		result.Metrics = append(result.Metrics, Metric{Namespace: m.Namespace, MetricName: m.MetricName, Dimensions: m.Dimensions})

		if linked {
			result.OwningAccounts = append(result.OwningAccounts, service.AccountID())
		}
	}

	return result, nil
}

// listedKeys returns, in order, the keys after the given one of the metrics that
// match the request. The caller holds the lock.
func (s *MemoryStorage) listedKeys(req *ListMetricsRequest, after MetricKey, now time.Time) []MetricKey {
	if owner := string(req.OwningAccount); owner != "" && owner != service.AccountID() {
		return nil
	}

	var keys []MetricKey

	for key, m := range s.Metrics {
		switch {
		case compareMetricKeys(key, after) <= 0,
			req.Namespace != "" && m.Namespace != req.Namespace,
			req.MetricName != "" && m.MetricName != req.MetricName,
			!s.matchesDimensionFilters(m.Dimensions, req.Dimensions),
			req.RecentlyActive != "" && !m.publishedSince(now.Add(-recentlyActiveWindow)):
			continue
		}

		keys = append(keys, key)
	}

	slices.SortFunc(keys, compareMetricKeys)

	return keys
}

// publishedSince reports whether the metric has a datapoint at or after t.
func (m *StoredMetric) publishedSince(t time.Time) bool {
	return len(m.Records) > 0 && !m.Records[len(m.Records)-1].Timestamp.Before(t)
}

func compareMetricKeys(a, b MetricKey) int {
	return cmp.Or(
		cmp.Compare(a.Namespace, b.Namespace),
		cmp.Compare(a.MetricName, b.MetricName),
		cmp.Compare(a.Dimensions, b.Dimensions),
	)
}

// listMetricsToken names the last metric of a page, so that metrics published
// between two pages neither repeat nor hide others.
func listMetricsToken(last MetricKey) string {
	return base64.RawURLEncoding.EncodeToString([]byte(metricKeyToString(last)))
}

// parseListMetricsToken returns the zero key, which precedes every metric, for
// an empty token.
func parseListMetricsToken(token string) (MetricKey, error) {
	if token == "" {
		return MetricKey{}, nil
	}

	var parts []string

	data, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil || json.Unmarshal(data, &parts) != nil || len(parts) != 3 {
		return MetricKey{}, errUnusableNextToken
	}

	return MetricKey{Namespace: parts[0], MetricName: parts[1], Dimensions: parts[2]}, nil
}
