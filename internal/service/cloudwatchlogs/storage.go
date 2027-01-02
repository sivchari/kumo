package cloudwatchlogs

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/sivchari/kumo/internal/service"
	"github.com/sivchari/kumo/internal/service/cloudwatchlogs/filterpattern"
	"github.com/sivchari/kumo/internal/storage"
)

const (
	defaultRegion = "us-east-1"
	// maxDescribeLimit bounds a page of log groups or log streams, maxLimit
	// one of log events.
	maxDescribeLimit = 50
	maxLimit         = 10000

	maxTagsPerResource = 50
)

const (
	errResourceNotFoundException = "ResourceNotFoundException"
	errTooManyTagsException      = "TooManyTagsException"
	errLimitExceeded             = "LimitExceededException"
)

// Storage defines the CloudWatch Logs storage interface.
type Storage interface {
	CreateLogGroup(ctx context.Context, req *CreateLogGroupRequest) error
	DeleteLogGroup(ctx context.Context, name string) error
	CreateLogStream(ctx context.Context, groupName, streamName string) error
	DeleteLogStream(ctx context.Context, groupName, streamName string) error
	PutLogEvents(ctx context.Context, groupName, streamName string, events []InputLogEvent, sequenceToken string) (*PutLogEventsResponse, error)
	GetLogEvents(ctx context.Context, req *GetLogEventsRequest) (*GetLogEventsResponse, error)
	FilterLogEvents(ctx context.Context, req *FilterLogEventsRequest) (*FilterLogEventsResponse, error)
	DescribeLogGroups(ctx context.Context, req *DescribeLogGroupsRequest) (*DescribeLogGroupsResponse, error)
	DescribeLogStreams(ctx context.Context, req *DescribeLogStreamsRequest) (*DescribeLogStreamsResponse, error)
	PutRetentionPolicy(ctx context.Context, groupName string, retentionInDays int32) error
	DeleteRetentionPolicy(ctx context.Context, groupName string) error
	ListTags(ctx context.Context, groupNameOrArn string) (map[string]string, error)
	Tag(ctx context.Context, groupNameOrArn string, tags map[string]string) error
	Untag(ctx context.Context, groupNameOrArn string, keys []string) error
	PutMetricFilter(ctx context.Context, filter *MetricFilter) error
	DescribeMetricFilters(ctx context.Context, req *DescribeMetricFiltersRequest) (*DescribeMetricFiltersResponse, error)
	DeleteMetricFilter(ctx context.Context, groupName, filterName string) error
	PutSubscriptionFilter(ctx context.Context, filter *SubscriptionFilter) error
	DescribeSubscriptionFilters(ctx context.Context, req *DescribeSubscriptionFiltersRequest) (*DescribeSubscriptionFiltersResponse, error)
	DeleteSubscriptionFilter(ctx context.Context, groupName, filterName string) error
}

// LogStreamData holds log stream data with events.
type LogStreamData struct {
	Stream *LogStream  `json:"stream"`
	Events []*LogEvent `json:"events"`
}

// LogGroupData holds log group data with streams.
type LogGroupData struct {
	Group   *LogGroup                 `json:"group"`
	Streams map[string]*LogStreamData `json:"streams"`
	// The filters are by name. A snapshot of an older kumo holds none.
	MetricFilters       map[string]*MetricFilter       `json:"metricFilters,omitempty"`
	SubscriptionFilters map[string]*SubscriptionFilter `json:"subscriptionFilters,omitempty"`
}

// Option is a configuration option for MemoryStorage.
type Option func(*MemoryStorage)

// WithDataDir enables persistent storage in the specified directory.
func WithDataDir(dir string) Option {
	return func(s *MemoryStorage) {
		s.dataDir = dir
	}
}

// Compile-time interface checks.
var (
	_ json.Marshaler   = (*MemoryStorage)(nil)
	_ json.Unmarshaler = (*MemoryStorage)(nil)
)

// MemoryStorage implements Storage with in-memory data.
type MemoryStorage struct {
	mu        sync.RWMutex             `json:"-"`
	LogGroups map[string]*LogGroupData `json:"logGroups"`
	baseURL   string
	region    string
	dataDir   string
	// parsePattern parses the filterPattern of a request; a test replaces it to
	// observe what a slow one holds up.
	parsePattern func(pattern string) (filterpattern.Matcher, error)
}

// NewMemoryStorage creates a new in-memory CloudWatch Logs storage.
func NewMemoryStorage(baseURL string, opts ...Option) *MemoryStorage {
	region := os.Getenv("AWS_DEFAULT_REGION")
	if region == "" {
		region = defaultRegion
	}

	s := &MemoryStorage{
		LogGroups:    make(map[string]*LogGroupData),
		baseURL:      baseURL,
		region:       region,
		parsePattern: filterpattern.Parse,
	}
	for _, o := range opts {
		o(s)
	}

	if s.dataDir != "" {
		_ = storage.Load(s.dataDir, "logs", s)
	}

	return s
}

// MarshalJSON serializes the storage state to JSON.
func (m *MemoryStorage) MarshalJSON() ([]byte, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	type Alias MemoryStorage

	data, err := json.Marshal(&struct{ *Alias }{Alias: (*Alias)(m)})
	if err != nil {
		return nil, fmt.Errorf("failed to marshal: %w", err)
	}

	return data, nil
}

// UnmarshalJSON restores the storage state from JSON.
func (m *MemoryStorage) UnmarshalJSON(data []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	type Alias MemoryStorage

	aux := &struct{ *Alias }{Alias: (*Alias)(m)}

	if err := json.Unmarshal(data, aux); err != nil {
		return fmt.Errorf("failed to unmarshal: %w", err)
	}

	if m.LogGroups == nil {
		m.LogGroups = make(map[string]*LogGroupData)
	}

	for _, group := range m.LogGroups {
		if group != nil && group.Streams == nil {
			group.Streams = make(map[string]*LogStreamData)
		}

		upgradeSnapshot(group)
	}

	return nil
}

// upgradeSnapshot completes a group that an older kumo saved, and its streams.
func upgradeSnapshot(group *LogGroupData) {
	if group == nil {
		return
	}

	if group.Group != nil {
		group.Group.LogGroupClass = cmp.Or(group.Group.LogGroupClass, classStandard)
	}

	for _, stream := range group.Streams {
		if stream != nil && stream.Stream != nil {
			upgradeStream(stream)
		}
	}
}

// upgradeStream recomputes the earliest and latest event times, which an older
// snapshot holds as those of the events put first and last, and gives an event
// without an ingestion time the last one of the stream.
func upgradeStream(data *LogStreamData) {
	if len(data.Events) > 0 {
		data.Stream.FirstEventTimestamp, data.Stream.LastEventTimestamp = nil, nil
	}

	for _, event := range data.Events {
		if event == nil {
			continue
		}

		data.Stream.recordEventTime(event.Timestamp)

		if event.IngestionTime == 0 && data.Stream.LastIngestionTime != nil {
			event.IngestionTime = *data.Stream.LastIngestionTime
		}
	}
}

// saveLocked persists the current state to disk while the caller holds the lock.
func (m *MemoryStorage) saveLocked() {
	if m.dataDir == "" {
		return
	}

	storage.ScheduleSave(m.dataDir, "logs", m.MarshalJSON)
}

// Close saves the storage state to disk if persistence is enabled.
func (m *MemoryStorage) Close() error {
	if m.dataDir == "" {
		return nil
	}

	if err := storage.Save(m.dataDir, "logs", m); err != nil {
		return fmt.Errorf("failed to save: %w", err)
	}

	return nil
}

// CreateLogGroup creates a new log group.
func (m *MemoryStorage) CreateLogGroup(_ context.Context, req *CreateLogGroupRequest) error {
	if err := errors.Join(validateLogGroupName(req.LogGroupName), validateLogGroupClass(req.LogGroupClass)); err != nil {
		return err
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if _, exists := m.LogGroups[req.LogGroupName]; exists {
		return &LogsError{
			Code:    "ResourceAlreadyExistsException",
			Message: fmt.Sprintf("The specified log group already exists: %s", req.LogGroupName),
		}
	}

	if len(req.Tags) > maxTagsPerResource {
		return newTooManyTagsError()
	}

	now := time.Now().UnixMilli()
	logGroup := &LogGroup{
		LogGroupName:  req.LogGroupName,
		LogGroupARN:   m.buildLogGroupARN(req.LogGroupName),
		CreationTime:  now,
		KmsKeyID:      req.KmsKeyID,
		LogGroupClass: cmp.Or(req.LogGroupClass, classStandard),
		Tags:          copyStringMap(req.Tags),
	}

	m.LogGroups[req.LogGroupName] = &LogGroupData{
		Group:   logGroup,
		Streams: make(map[string]*LogStreamData),
	}

	m.saveLocked()

	return nil
}

// ListTags returns the tags for a log group.
func (m *MemoryStorage) ListTags(_ context.Context, groupNameOrArn string) (map[string]string, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	group, err := m.lookupLogGroupByNameOrArn(groupNameOrArn)
	if err != nil {
		return nil, err
	}

	return copyStringMap(group.Tags), nil
}

// Tag adds or updates tags on a log group.
func (m *MemoryStorage) Tag(_ context.Context, groupNameOrArn string, tags map[string]string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	group, err := m.lookupLogGroupByNameOrArn(groupNameOrArn)
	if err != nil {
		return err
	}

	if group.Tags == nil {
		group.Tags = make(map[string]string)
	}

	added := 0

	for key := range tags {
		if _, exists := group.Tags[key]; !exists {
			added++
		}
	}

	if len(group.Tags)+added > maxTagsPerResource {
		return newTooManyTagsError()
	}

	for key, value := range tags {
		group.Tags[key] = value
	}

	m.saveLocked()

	return nil
}

// Untag removes tags from a log group.
func (m *MemoryStorage) Untag(_ context.Context, groupNameOrArn string, keys []string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	group, err := m.lookupLogGroupByNameOrArn(groupNameOrArn)
	if err != nil {
		return err
	}

	for _, key := range keys {
		delete(group.Tags, key)
	}

	m.saveLocked()

	return nil
}

// DeleteLogGroup deletes a log group.
func (m *MemoryStorage) DeleteLogGroup(_ context.Context, name string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if _, exists := m.LogGroups[name]; !exists {
		return &LogsError{
			Code:    errResourceNotFoundException,
			Message: fmt.Sprintf("The specified log group does not exist: %s", name),
		}
	}

	delete(m.LogGroups, name)

	m.saveLocked()

	return nil
}

// CreateLogStream creates a new log stream in a log group.
func (m *MemoryStorage) CreateLogStream(_ context.Context, groupName, streamName string) error {
	if err := validateLogStreamName(streamName); err != nil {
		return err
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	groupData, exists := m.LogGroups[groupName]
	if !exists {
		return &LogsError{
			Code:    errResourceNotFoundException,
			Message: fmt.Sprintf("The specified log group does not exist: %s", groupName),
		}
	}

	if _, exists := groupData.Streams[streamName]; exists {
		return &LogsError{
			Code:    "ResourceAlreadyExistsException",
			Message: fmt.Sprintf("The specified log stream already exists: %s", streamName),
		}
	}

	now := time.Now().UnixMilli()
	stream := &LogStream{
		LogStreamName:       streamName,
		CreationTime:        now,
		UploadSequenceToken: uuid.New().String(),
		LogStreamARN:        m.buildLogStreamARN(groupName, streamName),
	}

	groupData.Streams[streamName] = &LogStreamData{
		Stream: stream,
		Events: make([]*LogEvent, 0),
	}

	m.saveLocked()

	return nil
}

// DeleteLogStream deletes a log stream from a log group.
func (m *MemoryStorage) DeleteLogStream(_ context.Context, groupName, streamName string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	groupData, exists := m.LogGroups[groupName]
	if !exists {
		return &LogsError{
			Code:    errResourceNotFoundException,
			Message: fmt.Sprintf("The specified log group does not exist: %s", groupName),
		}
	}

	if _, exists := groupData.Streams[streamName]; !exists {
		return &LogsError{
			Code:    errResourceNotFoundException,
			Message: fmt.Sprintf("The specified log stream does not exist: %s", streamName),
		}
	}

	delete(groupData.Streams, streamName)

	m.saveLocked()

	return nil
}

// PutLogEvents puts log events into a log stream.
func (m *MemoryStorage) PutLogEvents(_ context.Context, groupName, streamName string, events []InputLogEvent, _ string) (*PutLogEventsResponse, error) {
	if err := validateBatch(events); err != nil {
		return nil, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	groupData, exists := m.LogGroups[groupName]
	if !exists {
		return nil, &LogsError{
			Code:    errResourceNotFoundException,
			Message: fmt.Sprintf("The specified log group does not exist: %s", groupName),
		}
	}

	streamData, exists := groupData.Streams[streamName]
	if !exists {
		return nil, &LogsError{
			Code:    errResourceNotFoundException,
			Message: fmt.Sprintf("The specified log stream does not exist: %s", streamName),
		}
	}

	received := time.Now()
	now := received.UnixMilli()
	accepted, rejected := acceptedEvents(events, groupData.Group.RetentionInDays, received)

	if err := validateSpan(accepted); err != nil {
		return nil, err
	}

	for _, event := range accepted {
		logEvent := &LogEvent{
			Timestamp:     event.Timestamp,
			Message:       event.Message,
			IngestionTime: now,
		}
		streamData.Events = append(streamData.Events, logEvent)

		streamData.Stream.recordEventTime(event.Timestamp)
		streamData.Stream.LastIngestionTime = &now
	}

	groupData.Group.StoredBytes += sumEventBytes(accepted)

	newToken := uuid.New().String()
	streamData.Stream.UploadSequenceToken = newToken

	m.saveLocked()

	return &PutLogEventsResponse{
		NextSequenceToken:     newToken,
		RejectedLogEventsInfo: rejected,
		ingestion:             ingestionLocked(groupData, groupName, streamName, accepted, len(streamData.Events)-len(accepted)),
	}, nil
}

// recordEventTime widens the event times of the stream to hold the timestamp,
// which can be earlier than those of the batches before it.
func (s *LogStream) recordEventTime(timestamp int64) {
	if s.FirstEventTimestamp == nil || timestamp < *s.FirstEventTimestamp {
		s.FirstEventTimestamp = &timestamp
	}

	if s.LastEventTimestamp == nil || timestamp > *s.LastEventTimestamp {
		s.LastEventTimestamp = &timestamp
	}
}

// requestedGroupLocked returns the name and the data of the log group a request
// names by name or identifier, while the caller holds the lock.
func (m *MemoryStorage) requestedGroupLocked(name, identifier string) (string, *LogGroupData, error) {
	groupName, err := requestedLogGroup(name, identifier)
	if err != nil {
		return "", nil, err
	}

	groupData, exists := m.LogGroups[groupName]
	if !exists {
		return "", nil, &LogsError{
			Code:    errResourceNotFoundException,
			Message: fmt.Sprintf("The specified log group does not exist: %s", groupName),
		}
	}

	return groupName, groupData, nil
}

// GetLogEvents retrieves log events from a log stream.
func (m *MemoryStorage) GetLogEvents(_ context.Context, req *GetLogEventsRequest) (*GetLogEventsResponse, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	groupName, groupData, err := m.requestedGroupLocked(req.LogGroupName, req.LogGroupIdentifier)
	if err != nil {
		return nil, err
	}

	streamData, exists := groupData.Streams[req.LogStreamName]
	if !exists {
		return nil, &LogsError{
			Code:    errResourceNotFoundException,
			Message: fmt.Sprintf("The specified log stream does not exist: %s", req.LogStreamName),
		}
	}

	if err := validateTimeRange(req.StartTime, req.EndTime); err != nil {
		return nil, err
	}

	limit, err := eventPageSize(req.Limit)
	if err != nil {
		return nil, err
	}

	listing := namesHash("GetLogEvents", groupName, req.LogStreamName)

	cursor, err := parseEventCursor(req.NextToken, listing)
	if err != nil {
		return nil, err
	}

	// Unlike FilterLogEvents, GetLogEvents leaves out an event at endTime.
	events := streamEvents(req.LogStreamName, streamData.Events, func(event *LogEvent) bool {
		return matchesTimeRange(event.Timestamp, req.StartTime, req.EndTime) &&
			(req.EndTime == nil || event.Timestamp != *req.EndTime)
	})
	sortEvents(events)

	page := logEventsPage(events, cursor, req.StartFromHead != nil && *req.StartFromHead, limit)
	outputEvents := make([]OutputLogEvent, 0, len(page))

	for _, event := range page {
		outputEvents = append(outputEvents, OutputLogEvent{
			Timestamp:     event.event.Timestamp,
			Message:       event.event.Message,
			IngestionTime: event.event.IngestionTime,
		})
	}

	forward, backward := logEventsTokens(page, cursor, listing)

	return &GetLogEventsResponse{
		Events:            outputEvents,
		NextForwardToken:  forward,
		NextBackwardToken: backward,
	}, nil
}

// FilterLogEvents filters log events across log streams.
func (m *MemoryStorage) FilterLogEvents(_ context.Context, req *FilterLogEventsRequest) (*FilterLogEventsResponse, error) {
	groupName, selected, err := m.selectEvents(req)
	if err != nil {
		return nil, err
	}

	limit, err := eventPageSize(req.Limit)
	if err != nil {
		return nil, err
	}

	listing := namesHash("FilterLogEvents", groupName)

	cursor, err := parseEventCursor(req.NextToken, listing)
	if err != nil {
		return nil, err
	}

	direction, err := filterDirection(cursor, req.StartFromHead, req.StartTime)
	if err != nil {
		return nil, err
	}

	matches, err := m.filterMatcher(req.FilterPattern)
	if err != nil {
		return nil, err
	}

	// Matching runs without the lock, so that a slow pattern holds up no other
	// request.
	events := slices.DeleteFunc(selected, func(e keyedEvent) bool { return !matches(e.event.Message) })
	sortEvents(events)

	page, nextToken := filterPage(events, cursor, direction, listing, limit)

	return &FilterLogEventsResponse{
		Events: filteredLogEvents(groupName, page),
		// AWS no longer says which streams it searched.
		SearchedLogStreams: []SearchedLogStream{},
		NextToken:          nextToken,
	}, nil
}

// maxFilterPatternLength is how long the filterPattern of a request can be.
const maxFilterPatternLength = 1024

// filterMatcher returns the matcher of the filterPattern of a request.
func (m *MemoryStorage) filterMatcher(pattern string) (filterpattern.Matcher, error) {
	return patternMatcher(pattern, m.parsePattern)
}

// patternMatcher returns the matcher that parse makes of the filterPattern of a
// request.
func patternMatcher(pattern string, parse func(string) (filterpattern.Matcher, error)) (filterpattern.Matcher, error) {
	if utf8.RuneCountInString(pattern) > maxFilterPatternLength {
		return nil, invalidParameter("1 validation error detected: Value at 'filterPattern' failed to satisfy constraint: Member must have length less than or equal to %d", maxFilterPatternLength)
	}

	matches, err := parse(pattern)
	if err != nil {
		return nil, invalidParameter("%s", err)
	}

	return matches, nil
}

// selectEvents returns the name of the log group of a request and the events of
// the streams and time range it asks for. The list is the caller's own, and a
// stored event does not change, so both can be read without the lock.
func (m *MemoryStorage) selectEvents(req *FilterLogEventsRequest) (string, []keyedEvent, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	groupName, groupData, err := m.requestedGroupLocked(req.LogGroupName, req.LogGroupIdentifier)
	if err != nil {
		return "", nil, err
	}

	if err := validateTimeRange(req.StartTime, req.EndTime); err != nil {
		return "", nil, err
	}

	if err := validateStreamSelection(req.LogStreamNames, req.LogStreamNamePrefix); err != nil {
		return "", nil, err
	}

	return groupName, m.filterEventsFromStreams(groupData, req), nil
}

// filterEventsFromStreams returns the events in the streams and time range of the request.
func (m *MemoryStorage) filterEventsFromStreams(groupData *LogGroupData, req *FilterLogEventsRequest) []keyedEvent {
	var allEvents []keyedEvent

	for _, streamName := range slices.Sorted(maps.Keys(groupData.Streams)) {
		if !m.shouldIncludeStream(streamName, req.LogStreamNames, req.LogStreamNamePrefix) {
			continue
		}

		events := streamEvents(streamName, groupData.Streams[streamName].Events, func(event *LogEvent) bool {
			return matchesTimeRange(event.Timestamp, req.StartTime, req.EndTime)
		})
		allEvents = append(allEvents, events...)
	}

	return allEvents
}

// filteredLogEvents returns the events as FilterLogEvents reports them.
func filteredLogEvents(group string, events []keyedEvent) []FilteredLogEvent {
	result := make([]FilteredLogEvent, 0, len(events))

	for _, event := range events {
		result = append(result, FilteredLogEvent{
			LogStreamName: event.key.stream,
			Timestamp:     event.event.Timestamp,
			Message:       event.event.Message,
			IngestionTime: event.event.IngestionTime,
			EventID:       eventID(group, event.key),
		})
	}

	return result
}

// streamEvents returns the events of a stream that keep accepts, with their keys.
func streamEvents(streamName string, events []*LogEvent, keep func(*LogEvent) bool) []keyedEvent {
	var result []keyedEvent

	for i, event := range events {
		if keep(event) {
			result = append(result, keyedEvent{
				key:   eventKey{timestamp: event.Timestamp, stream: streamName, index: i},
				event: event,
			})
		}
	}

	return result
}

// shouldIncludeStream checks if a stream should be included in the filter results.
func (m *MemoryStorage) shouldIncludeStream(streamName string, streamNames []string, prefix string) bool {
	if len(streamNames) > 0 && !slices.Contains(streamNames, streamName) {
		return false
	}

	if prefix != "" && !strings.HasPrefix(streamName, prefix) {
		return false
	}

	return true
}

// matchesTimeRange checks if a timestamp is within the given time range.
func matchesTimeRange(timestamp int64, startTime, endTime *int64) bool {
	if startTime != nil && timestamp < *startTime {
		return false
	}

	if endTime != nil && timestamp > *endTime {
		return false
	}

	return true
}

// describePageSize returns the page size of a DescribeLogGroups or
// DescribeLogStreams request. Without a limit it is the largest one.
func describePageSize(limit *int32) (int, error) {
	if limit == nil {
		return maxDescribeLimit, nil
	}

	if *limit < 1 || *limit > maxDescribeLimit {
		return 0, invalidParameter("1 validation error detected: Value at 'limit' failed to satisfy constraint: Member must have value between 1 and %d", maxDescribeLimit)
	}

	return int(*limit), nil
}

// DescribeLogGroups describes log groups.
func (m *MemoryStorage) DescribeLogGroups(_ context.Context, req *DescribeLogGroupsRequest) (*DescribeLogGroupsResponse, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	limit, err := describePageSize(req.Limit)
	if err != nil {
		return nil, err
	}

	if err := validateGroupNameFilter(req.LogGroupNamePrefix, req.LogGroupNamePattern); err != nil {
		return nil, err
	}

	if err := validateGroupIdentifiers(req); err != nil {
		return nil, err
	}

	if err := validateLogGroupClass(req.LogGroupClass); err != nil {
		return nil, err
	}

	listing := groupListing(req)

	first, err := parseGroupToken(req.NextToken, listing)
	if err != nil {
		return nil, err
	}

	groups := m.filterLogGroups(req)

	sort.Slice(groups, func(i, j int) bool {
		return groups[i].LogGroupName < groups[j].LogGroupName
	})

	result, nextToken := paginateLogGroups(groups, first, limit)
	if nextToken != "" {
		nextToken = listing + "/" + nextToken
	}

	return &DescribeLogGroupsResponse{
		LogGroups: result,
		NextToken: nextToken,
	}, nil
}

// filterLogGroups filters log groups based on request criteria.
func (m *MemoryStorage) filterLogGroups(req *DescribeLogGroupsRequest) []LogGroupResponse {
	// Not nil, so that no match is an empty list in the response.
	groups := []LogGroupResponse{}

	identified := make([]string, len(req.LogGroupIdentifiers))
	for i, identifier := range req.LogGroupIdentifiers {
		identified[i] = logGroupNameOf(identifier)
	}

	for name, groupData := range m.LogGroups {
		if !m.matchLogGroupFilters(name, groupData.Group, req) ||
			(req.LogGroupIdentifiers != nil && !slices.Contains(identified, name)) {
			continue
		}

		response := buildLogGroupResponse(groupData.Group)
		if req.LogGroupNamePattern != "" {
			// AWS describes less of the groups it finds by pattern.
			response = LogGroupResponse{LogGroupName: name, LogGroupARN: response.LogGroupARN, CreationTime: response.CreationTime}
		}

		groups = append(groups, response)
	}

	return groups
}

// matchLogGroupFilters checks if a log group matches the filter criteria.
func (m *MemoryStorage) matchLogGroupFilters(name string, group *LogGroup, req *DescribeLogGroupsRequest) bool {
	if req.LogGroupNamePrefix != "" && !strings.HasPrefix(name, req.LogGroupNamePrefix) {
		return false
	}

	if req.LogGroupNamePattern != "" && !strings.Contains(name, req.LogGroupNamePattern) {
		return false
	}

	if req.LogGroupClass != "" && !selectsClass(req.LogGroupClass, group.LogGroupClass) {
		return false
	}

	return true
}

// buildLogGroupResponse builds a LogGroupResponse from a LogGroup.
func buildLogGroupResponse(group *LogGroup) LogGroupResponse {
	// Copies, as the response is encoded after the lock is released.
	metricFilterCount, storedBytes := group.MetricFilterCount, group.StoredBytes

	return LogGroupResponse{
		LogGroupName: group.LogGroupName,
		// arn covers the streams of the group, logGroupArn names the group.
		LogGroupARN:       group.LogGroupARN + ":*",
		LogGroupArn:       group.LogGroupARN,
		CreationTime:      group.CreationTime,
		RetentionInDays:   group.RetentionInDays,
		MetricFilterCount: &metricFilterCount,
		StoredBytes:       &storedBytes,
		KmsKeyID:          group.KmsKeyID,
		LogGroupClass:     group.LogGroupClass,
	}
}

func (m *MemoryStorage) lookupLogGroupByNameOrArn(groupNameOrArn string) (*LogGroup, error) {
	if groupData, exists := m.LogGroups[groupNameOrArn]; exists {
		return groupData.Group, nil
	}

	for _, groupData := range m.LogGroups {
		if groupData.Group.LogGroupARN == groupNameOrArn {
			return groupData.Group, nil
		}
	}

	return nil, &LogsError{
		Code:    errResourceNotFoundException,
		Message: fmt.Sprintf("The specified log group does not exist: %s", groupNameOrArn),
	}
}

func newTooManyTagsError() *LogsError {
	return &LogsError{
		Code:    errTooManyTagsException,
		Message: fmt.Sprintf("A resource can have no more than %d tags", maxTagsPerResource),
	}
}

func copyStringMap(in map[string]string) map[string]string {
	out := make(map[string]string, len(in))
	for key, value := range in {
		out[key] = value
	}

	return out
}

// paginateLogGroups applies pagination to log groups.
func paginateLogGroups(groups []LogGroupResponse, nextToken string, limit int) ([]LogGroupResponse, string) {
	startIdx := findLogGroupStartIndex(groups, nextToken)
	endIdx := min(startIdx+limit, len(groups))
	result := groups[startIdx:endIdx]

	var newNextToken string

	if endIdx < len(groups) {
		newNextToken = groups[endIdx].LogGroupName
	}

	return result, newNextToken
}

// findLogGroupStartIndex returns where the page of nextToken starts in groups
// sorted by name: at the token, or where it would be once that group is deleted.
func findLogGroupStartIndex(groups []LogGroupResponse, nextToken string) int {
	return sort.Search(len(groups), func(i int) bool { return groups[i].LogGroupName >= nextToken })
}

// DescribeLogStreams describes log streams in a log group.
func (m *MemoryStorage) DescribeLogStreams(_ context.Context, req *DescribeLogStreamsRequest) (*DescribeLogStreamsResponse, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	_, groupData, err := m.requestedGroupLocked(req.LogGroupName, req.LogGroupIdentifier)
	if err != nil {
		return nil, err
	}

	limit, err := describePageSize(req.Limit)
	if err != nil {
		return nil, err
	}

	if err := validateStreamOrder(req.OrderBy, req.LogStreamNamePrefix); err != nil {
		return nil, err
	}

	streams := m.filterLogStreams(groupData, req.LogStreamNamePrefix)
	order := newLogStreamOrder(req.OrderBy, req.Descending)
	order.sort(streams)
	result, nextToken := paginateLogStreams(streams, order, req.NextToken, limit)

	return &DescribeLogStreamsResponse{
		LogStreams: result,
		NextToken:  nextToken,
	}, nil
}

// filterLogStreams filters log streams based on prefix.
func (m *MemoryStorage) filterLogStreams(groupData *LogGroupData, prefix string) []LogStreamResponse {
	streams := []LogStreamResponse{}

	for name, streamData := range groupData.Streams {
		if prefix != "" && !strings.HasPrefix(name, prefix) {
			continue
		}

		streams = append(streams, buildLogStreamResponse(streamData.Stream))
	}

	return streams
}

// buildLogStreamResponse builds a LogStreamResponse from a LogStream.
func buildLogStreamResponse(stream *LogStream) LogStreamResponse {
	return LogStreamResponse{
		LogStreamName:       stream.LogStreamName,
		CreationTime:        stream.CreationTime,
		FirstEventTimestamp: stream.FirstEventTimestamp,
		LastEventTimestamp:  stream.LastEventTimestamp,
		LastIngestionTime:   stream.LastIngestionTime,
		UploadSequenceToken: stream.UploadSequenceToken,
		Arn:                 stream.LogStreamARN,
		// AWS no longer counts the bytes of a stream and always reports 0.
		StoredBytes: 0,
	}
}

// paginateLogStreams applies pagination to streams sorted by order.
func paginateLogStreams(
	streams []LogStreamResponse, order logStreamOrder, nextToken string, limit int,
) ([]LogStreamResponse, string) {
	startIdx := order.startIndex(streams, nextToken)
	endIdx := min(startIdx+limit, len(streams))
	result := streams[startIdx:endIdx]

	var newNextToken string

	if endIdx < len(streams) {
		newNextToken = order.token(&streams[endIdx])
	}

	return result, newNextToken
}

// buildLogGroupARN builds an ARN for a log group.
func (m *MemoryStorage) buildLogGroupARN(name string) string {
	return fmt.Sprintf("arn:aws:logs:%s:%s:log-group:%s",
		m.region, service.AccountID(), name)
}

// buildLogStreamARN builds an ARN for a log stream.
func (m *MemoryStorage) buildLogStreamARN(groupName, streamName string) string {
	return fmt.Sprintf("arn:aws:logs:%s:%s:log-group:%s:log-stream:%s",
		m.region, service.AccountID(), groupName, streamName)
}

// sumEventBytes sums the bytes of all events.
func sumEventBytes(events []InputLogEvent) int64 {
	var total int64

	for _, event := range events {
		total += int64(len(event.Message))
	}

	return total
}

// PutRetentionPolicy sets the retention period (in days) for a log group.
func (m *MemoryStorage) PutRetentionPolicy(_ context.Context, groupName string, retentionInDays int32) error {
	if err := validateRetention(retentionInDays); err != nil {
		return err
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	group, ok := m.LogGroups[groupName]
	if !ok {
		return &LogsError{
			Code:    errResourceNotFoundException,
			Message: fmt.Sprintf("The specified log group %s does not exist.", groupName),
		}
	}

	v := retentionInDays
	group.Group.RetentionInDays = &v

	m.saveLocked()

	return nil
}

// DeleteRetentionPolicy clears the retention period on a log group, returning
// the group to "never expire".
func (m *MemoryStorage) DeleteRetentionPolicy(_ context.Context, groupName string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	group, ok := m.LogGroups[groupName]
	if !ok {
		return &LogsError{
			Code:    errResourceNotFoundException,
			Message: fmt.Sprintf("The specified log group %s does not exist.", groupName),
		}
	}

	group.Group.RetentionInDays = nil

	m.saveLocked()

	return nil
}
