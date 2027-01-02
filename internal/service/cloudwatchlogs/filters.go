package cloudwatchlogs

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
)

// Limits of the filters of a log group.
const (
	maxMetricFiltersPerGroup       = 100
	maxSubscriptionFiltersPerGroup = 5
)

// limitExceededMessage is what a filter over the limit of its log group gets.
const limitExceededMessage = "Resource limit exceeded."

// filterKey is the place of a filter in the order filters are listed in: by
// filter name, then by log group.
type filterKey struct {
	name  string
	group string
}

func (k filterKey) compare(other filterKey) int {
	return cmp.Or(strings.Compare(k.name, other.name), strings.Compare(k.group, other.group))
}

func (f *MetricFilter) key() filterKey {
	return filterKey{name: f.FilterName, group: f.LogGroupName}
}

func (f *SubscriptionFilter) key() filterKey {
	return filterKey{name: f.FilterName, group: f.LogGroupName}
}

// filterableGroupLocked returns a log group that filters can be put on, while
// the caller holds the lock. Only the Standard class has them.
func (m *MemoryStorage) filterableGroupLocked(name string) (*LogGroupData, error) {
	_, group, err := m.requestedGroupLocked(name, "")
	if err != nil {
		return nil, err
	}

	if group.Group.LogGroupClass != classStandard {
		return nil, invalidParameter("This operation is only supported on the Standard log class.")
	}

	return group, nil
}

// PutMetricFilter creates a metric filter, or replaces the one of its name.
func (m *MemoryStorage) PutMetricFilter(_ context.Context, filter *MetricFilter) error {
	if err := m.validateMetricFilter(filter); err != nil {
		return err
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	group, err := m.filterableGroupLocked(filter.LogGroupName)
	if err != nil {
		return err
	}

	stored := *filter
	stored.CreationTime = time.Now().UnixMilli()

	if old, exists := group.MetricFilters[filter.FilterName]; exists {
		stored.CreationTime = old.CreationTime
	} else {
		if len(group.MetricFilters) >= maxMetricFiltersPerGroup {
			return &LogsError{Code: errLimitExceeded, Message: limitExceededMessage}
		}

		group.Group.MetricFilterCount++
	}

	if group.MetricFilters == nil {
		group.MetricFilters = map[string]*MetricFilter{}
	}

	group.MetricFilters[filter.FilterName] = &stored

	m.saveLocked()

	return nil
}

// DeleteMetricFilter deletes a metric filter of a log group.
func (m *MemoryStorage) DeleteMetricFilter(_ context.Context, groupName, filterName string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	_, group, err := m.requestedGroupLocked(groupName, "")
	if err != nil {
		return err
	}

	if _, exists := group.MetricFilters[filterName]; !exists {
		return &LogsError{Code: errResourceNotFoundException, Message: "The specified metric filter does not exist."}
	}

	delete(group.MetricFilters, filterName)

	group.Group.MetricFilterCount--

	m.saveLocked()

	return nil
}

// DescribeMetricFilters lists the metric filters of one log group or of all.
func (m *MemoryStorage) DescribeMetricFilters(_ context.Context, req *DescribeMetricFiltersRequest) (*DescribeMetricFiltersResponse, error) {
	if (req.MetricName == "") != (req.MetricNamespace == "") {
		return nil, invalidParameter("metricName and metricNamespace must be specified together.")
	}

	m.mu.RLock()
	defer m.mu.RUnlock()

	groups := m.LogGroups
	prefix := ""

	if req.LogGroupName != "" {
		_, group, err := m.requestedGroupLocked(req.LogGroupName, "")
		if err != nil {
			return nil, err
		}

		// AWS reads the prefix only along with a log group.
		groups, prefix = map[string]*LogGroupData{req.LogGroupName: group}, req.FilterNamePrefix
	}

	var filters []*MetricFilter

	for _, group := range groups {
		for name, filter := range group.MetricFilters {
			if strings.HasPrefix(name, prefix) && publishes(filter, req.MetricNamespace, req.MetricName) {
				filters = append(filters, filter)
			}
		}
	}

	listing := namesHash("DescribeMetricFilters", req.LogGroupName, prefix, req.MetricNamespace, req.MetricName)

	page, next, err := filterListPage(filters, listing, req.NextToken, req.Limit)
	if err != nil {
		return nil, err
	}

	return &DescribeMetricFiltersResponse{MetricFilters: page, NextToken: next}, nil
}

// publishes reports whether the filter publishes the metric, or any metric if
// none is named.
func publishes(filter *MetricFilter, namespace, name string) bool {
	return name == "" || slices.ContainsFunc(filter.MetricTransformations, func(t MetricTransformation) bool {
		return t.MetricNamespace == namespace && t.MetricName == name
	})
}

// PutSubscriptionFilter creates a subscription filter, or replaces the one of
// its name.
func (m *MemoryStorage) PutSubscriptionFilter(_ context.Context, filter *SubscriptionFilter) error {
	if err := m.validateSubscriptionFilter(filter); err != nil {
		return err
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	group, err := m.filterableGroupLocked(filter.LogGroupName)
	if err != nil {
		return err
	}

	stored := *filter
	stored.Distribution = cmp.Or(stored.Distribution, distributionByLogStream)
	stored.CreationTime = time.Now().UnixMilli()

	if old, exists := group.SubscriptionFilters[filter.FilterName]; exists {
		stored.CreationTime = old.CreationTime
	} else if len(group.SubscriptionFilters) >= maxSubscriptionFiltersPerGroup {
		return &LogsError{Code: errLimitExceeded, Message: limitExceededMessage}
	}

	if group.SubscriptionFilters == nil {
		group.SubscriptionFilters = map[string]*SubscriptionFilter{}
	}

	group.SubscriptionFilters[filter.FilterName] = &stored

	m.saveLocked()

	return nil
}

// DeleteSubscriptionFilter deletes a subscription filter of a log group.
func (m *MemoryStorage) DeleteSubscriptionFilter(_ context.Context, groupName, filterName string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	_, group, err := m.requestedGroupLocked(groupName, "")
	if err != nil {
		return err
	}

	if _, exists := group.SubscriptionFilters[filterName]; !exists {
		return &LogsError{Code: errResourceNotFoundException, Message: "The specified subscription filter does not exist."}
	}

	delete(group.SubscriptionFilters, filterName)

	m.saveLocked()

	return nil
}

// DescribeSubscriptionFilters lists the subscription filters of a log group.
func (m *MemoryStorage) DescribeSubscriptionFilters(_ context.Context, req *DescribeSubscriptionFiltersRequest) (*DescribeSubscriptionFiltersResponse, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	_, group, err := m.requestedGroupLocked(req.LogGroupName, "")
	if err != nil {
		return nil, err
	}

	filters := slices.DeleteFunc(slices.Collect(maps.Values(group.SubscriptionFilters)), func(f *SubscriptionFilter) bool {
		return !strings.HasPrefix(f.FilterName, req.FilterNamePrefix)
	})

	listing := namesHash("DescribeSubscriptionFilters", req.LogGroupName, req.FilterNamePrefix)

	page, next, err := filterListPage(filters, listing, req.NextToken, req.Limit)
	if err != nil {
		return nil, err
	}

	return &DescribeSubscriptionFiltersResponse{SubscriptionFilters: page, NextToken: next}, nil
}

// filterListPage returns the page of the filters that a token and a limit ask
// for, and the token of the page after it. listing tells apart what is listed, so
// that a token is refused anywhere else.
func filterListPage[F interface{ key() filterKey }](filters []F, listing, token string, limit *int32) ([]F, string, error) {
	size, err := describePageSize(limit)
	if err != nil {
		return nil, "", err
	}

	slices.SortFunc(filters, func(a, b F) int { return a.key().compare(b.key()) })

	start := 0

	if token != "" {
		issuedFor, first, _ := strings.Cut(token, "/")

		// A filter name holds no ":".
		name, group, found := strings.Cut(first, ":")
		if issuedFor != listing || !found {
			return nil, "", &LogsError{Code: errInvalidParameter, Message: invalidNextTokenMessage}
		}

		start, _ = slices.BinarySearchFunc(filters, filterKey{name: name, group: group}, func(f F, k filterKey) int {
			return f.key().compare(k)
		})
	}

	end := min(start+size, len(filters))
	next := ""

	if end < len(filters) {
		k := filters[end].key()
		next = fmt.Sprintf("%s/%s:%s", listing, k.name, k.group)
	}

	// Not nil, so that no filter is an empty list in the response.
	return append([]F{}, filters[start:end]...), next, nil
}

// ingestionLocked returns what the filters of a log group are to be given of the
// events just stored in a stream, the first of which is at index first, while
// the caller holds the lock.
func ingestionLocked(group *LogGroupData, groupName, streamName string, events []InputLogEvent, first int) ingestion {
	if len(events) == 0 || len(group.MetricFilters)+len(group.SubscriptionFilters) == 0 {
		return ingestion{}
	}

	in := ingestion{logGroup: groupName, logStream: streamName, events: make([]subscriptionEvent, len(events))}

	for i, event := range events {
		key := eventKey{timestamp: event.Timestamp, stream: streamName, index: first + i}
		in.events[i] = subscriptionEvent{ID: eventID(groupName, key), Timestamp: event.Timestamp, Message: event.Message}
	}

	for _, name := range slices.Sorted(maps.Keys(group.MetricFilters)) {
		in.metrics = append(in.metrics, group.MetricFilters[name])
	}

	for _, name := range slices.Sorted(maps.Keys(group.SubscriptionFilters)) {
		in.subscriptions = append(in.subscriptions, group.SubscriptionFilters[name])
	}

	return in
}
