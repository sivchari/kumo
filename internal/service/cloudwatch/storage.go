package cloudwatch

import (
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/sivchari/kumo/internal/service"
	"github.com/sivchari/kumo/internal/storage"
)

// defaultRegion is the default AWS region used in the emulator.
const defaultRegion = "us-east-1"

// SNSPublisher is an interface for publishing alarm action notifications to SNS topics.
type SNSPublisher interface {
	Publish(ctx context.Context, topicARN, message, subject string) error
}

// Storage defines the CloudWatch storage interface.
type Storage interface {
	PutMetricData(ctx context.Context, namespace string, metricData []MetricDatum) error
	GetMetricData(ctx context.Context, req *GetMetricDataRequest) (*GetMetricDataResult, error)
	GetMetricStatistics(ctx context.Context, req *GetMetricStatisticsRequest) (*GetMetricStatisticsResult, error)
	ListMetrics(ctx context.Context, req *ListMetricsRequest) (*ListMetricsResult, error)
	PutMetricAlarm(ctx context.Context, req *PutMetricAlarmRequest) error
	DeleteAlarms(ctx context.Context, alarmNames []string) error
	DescribeAlarms(ctx context.Context, req *DescribeAlarmsRequest) (*DescribeAlarmsResult, error)
	DescribeAlarmHistory(ctx context.Context, req *DescribeAlarmHistoryRequest) (*DescribeAlarmHistoryResult, error)
	SetAlarmState(ctx context.Context, alarmName, stateValue, stateReason string, opts ...SetAlarmStateOption) error
	TagResource(ctx context.Context, resourceARN string, tags []Tag) error
	UntagResource(ctx context.Context, resourceARN string, tagKeys []string) error
	ListTagsForResource(ctx context.Context, resourceARN string) ([]Tag, error)
}

// MetricKey uniquely identifies a metric.
type MetricKey struct {
	Namespace  string `json:"namespace"`
	MetricName string `json:"metricName"`
	Dimensions string `json:"dimensions"` // sorted dimension string for consistency
}

// StoredMetric holds metric data in memory.
type StoredMetric struct {
	Namespace  string         `json:"namespace"`
	MetricName string         `json:"metricName"`
	Dimensions []Dimension    `json:"dimensions"`
	Records    []MetricRecord `json:"records"` // ordered by time and unit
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
	mu            sync.RWMutex                  `json:"-"`
	Metrics       map[MetricKey]*StoredMetric   `json:"metrics"`
	Alarms        map[string]*Alarm             `json:"alarms"`
	AlarmHistory  map[string][]AlarmHistoryItem `json:"alarmHistory"`
	Tags          map[string][]Tag              `json:"tags"`
	lastHistoryID int64
	baseURL       string
	region        string
	dataDir       string
	snsPublisher  SNSPublisher `json:"-"`
	evaluator     evaluatorState
}

// NewMemoryStorage creates a new in-memory CloudWatch storage.
func NewMemoryStorage(baseURL string, opts ...Option) *MemoryStorage {
	region := os.Getenv("AWS_DEFAULT_REGION")
	if region == "" {
		region = defaultRegion
	}

	s := &MemoryStorage{
		Metrics:      make(map[MetricKey]*StoredMetric),
		Alarms:       make(map[string]*Alarm),
		AlarmHistory: make(map[string][]AlarmHistoryItem),
		Tags:         make(map[string][]Tag),
		baseURL:      baseURL,
		region:       region,
	}
	for _, o := range opts {
		o(s)
	}

	if s.dataDir != "" {
		_ = storage.Load(s.dataDir, "monitoring", s)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	s.startEvaluatorLocked()

	return s
}

// metricKeyToString returns k as a map key of a snapshot.
func metricKeyToString(k MetricKey) string {
	// Marshaling strings cannot fail.
	data, _ := json.Marshal([]string{k.Namespace, k.MetricName, k.Dimensions})

	return string(data)
}

// snapshotMetricKey returns the key of a metric read from a snapshot. Older
// versions joined the parts with a character that names may hold, so their
// keys are rebuilt from the metric itself.
func (s *MemoryStorage) snapshotMetricKey(key string, metric *StoredMetric) MetricKey {
	var parts []string
	if err := json.Unmarshal([]byte(key), &parts); err == nil && len(parts) == 3 {
		return MetricKey{Namespace: parts[0], MetricName: parts[1], Dimensions: parts[2]}
	}

	return s.makeMetricKey(metric.Namespace, metric.MetricName, metric.Dimensions)
}

// marshalableStorage is a JSON-serializable representation of MemoryStorage.
type marshalableStorage struct {
	Metrics      map[string]*StoredMetric      `json:"metrics"`
	Alarms       map[string]*Alarm             `json:"alarms"`
	AlarmHistory map[string][]AlarmHistoryItem `json:"alarmHistory"`
	Tags         map[string][]Tag              `json:"tags"`
}

// MarshalJSON serializes the storage state to JSON.
func (s *MemoryStorage) MarshalJSON() ([]byte, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	m := &marshalableStorage{
		Metrics:      make(map[string]*StoredMetric, len(s.Metrics)),
		Alarms:       s.Alarms,
		AlarmHistory: s.AlarmHistory,
		Tags:         s.Tags,
	}

	for k, v := range s.Metrics {
		m.Metrics[metricKeyToString(k)] = v
	}

	data, err := json.Marshal(m)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal: %w", err)
	}

	return data, nil
}

// UnmarshalJSON restores the storage state from JSON.
func (s *MemoryStorage) UnmarshalJSON(data []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	var m marshalableStorage

	if err := json.Unmarshal(data, &m); err != nil {
		return fmt.Errorf("failed to unmarshal: %w", err)
	}

	s.Metrics = make(map[MetricKey]*StoredMetric, len(m.Metrics))

	for k, v := range m.Metrics {
		if v != nil {
			s.Metrics[s.snapshotMetricKey(k, v)] = v
		}
	}

	s.Alarms = m.Alarms

	if s.Alarms == nil {
		s.Alarms = make(map[string]*Alarm)
	}

	s.AlarmHistory = m.AlarmHistory

	if s.AlarmHistory == nil {
		s.AlarmHistory = make(map[string][]AlarmHistoryItem)
	}

	s.lastHistoryID = 0

	for _, items := range s.AlarmHistory {
		for _, item := range items {
			s.lastHistoryID = max(s.lastHistoryID, item.ID)
		}
	}

	s.Tags = m.Tags

	if s.Tags == nil {
		s.Tags = make(map[string][]Tag)
	}

	return nil
}

// saveLocked persists the current state to disk while the caller holds the lock.
func (s *MemoryStorage) saveLocked() {
	if s.dataDir == "" {
		return
	}

	storage.ScheduleSave(s.dataDir, "monitoring", s.MarshalJSON)
}

// Close stops the evaluation of alarms, and saves the storage state to disk if
// persistence is enabled.
func (s *MemoryStorage) Close() error {
	s.stopEvaluator()

	if s.dataDir == "" {
		return nil
	}

	if err := storage.Save(s.dataDir, "monitoring", s); err != nil {
		return fmt.Errorf("failed to save: %w", err)
	}

	return nil
}

// SetSNSPublisher sets the SNS publisher for alarm action notifications.
func (s *MemoryStorage) SetSNSPublisher(publisher SNSPublisher) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.snsPublisher = publisher
}

// PutMetricData stores metric data, refusing the whole request if any datum is
// invalid.
func (s *MemoryStorage) PutMetricData(_ context.Context, namespace string, metricData []MetricDatum) error {
	now := time.Now()
	if err := validateMetricData(metricData, now); err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	for i := range metricData {
		datum := &metricData[i]
		key := s.makeMetricKey(namespace, datum.MetricName, datum.Dimensions)

		metric, exists := s.Metrics[key]
		if !exists {
			metric = &StoredMetric{
				Namespace:  namespace,
				MetricName: datum.MetricName,
				Dimensions: datum.Dimensions,
			}
			s.Metrics[key] = metric
		}

		record := datumRecord(datum, now)
		metric.add(&record)
		metric.dropBefore(now.Add(-metricRetention))
	}

	s.saveLocked()

	return nil
}

// PutMetricAlarm creates or updates an alarm.
func (s *MemoryStorage) PutMetricAlarm(_ context.Context, req *PutMetricAlarmRequest) error {
	if err := validateAlarmRequest(req); err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	alarmARN := fmt.Sprintf("arn:aws:cloudwatch:%s:%s:alarm:%s", s.region, service.AccountID(), req.AlarmName)
	alarm := newAlarm(req, alarmARN, time.Now().UTC())

	existing, updated := s.Alarms[req.AlarmName]
	if updated {
		alarm.StateValue = existing.StateValue
		alarm.StateReason = existing.StateReason
		alarm.StateReasonData = existing.StateReasonData
		alarm.StateUpdatedAt = existing.StateUpdatedAt
	} else {
		// Snapshots of older versions can hold tags of a deleted alarm.
		s.Tags[alarmARN] = mergeTags(nil, req.Tags)
	}

	s.Alarms[req.AlarmName] = alarm
	s.recordConfigurationUpdate(alarm, updated)
	// The new configuration is evaluated at the next tick.
	delete(s.evaluator.next, req.AlarmName)
	s.startEvaluatorLocked()

	s.saveLocked()

	return nil
}

// newAlarm returns the alarm that req configures, in the state of an alarm not
// evaluated yet.
func newAlarm(req *PutMetricAlarmRequest, arn string, now time.Time) *Alarm {
	alarm := &Alarm{
		AlarmName:          req.AlarmName,
		AlarmARN:           arn,
		AlarmDescription:   req.AlarmDescription,
		MetricName:         req.MetricName,
		Namespace:          req.Namespace,
		Statistic:          req.Statistic,
		Dimensions:         req.Dimensions,
		Period:             req.Period,
		EvaluationPeriods:  req.EvaluationPeriods,
		Threshold:          *req.Threshold,
		ComparisonOperator: req.ComparisonOperator,
		ActionsEnabled:     req.ActionsEnabled == nil || *req.ActionsEnabled,
		AlarmActions:       req.AlarmActions,
		OKActions:          req.OKActions,
		StateValue:         stateInsufficientData,
		StateReason:        "Unchecked: Initial alarm creation",
		StateUpdatedAt:     now,
		CreatedAt:          now,

		ExtendedStatistic:                req.ExtendedStatistic,
		Unit:                             req.Unit,
		TreatMissingData:                 req.TreatMissingData,
		InsufficientDataActions:          req.InsufficientDataActions,
		EvaluateLowSampleCountPercentile: req.EvaluateLowSampleCountPercentile,
		Metrics:                          req.Metrics,
	}

	if req.DatapointsToAlarm != nil {
		alarm.DatapointsToAlarm = *req.DatapointsToAlarm
	}

	return alarm
}

// DeleteAlarms deletes the specified alarms. Their history is kept, as in AWS.
//
// As AWS documents, the alarms that exist are deleted even when other names
// do not, and the request then fails with ResourceNotFound.
func (s *MemoryStorage) DeleteAlarms(_ context.Context, alarmNames []string) error {
	if len(alarmNames) > maxAlarmNames {
		return invalidParameter("AlarmNames must not hold more than %d names", maxAlarmNames)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	missing := []string{}

	for _, name := range alarmNames {
		if _, exists := s.Alarms[name]; !exists {
			missing = append(missing, name)
		}
	}

	for _, name := range alarmNames {
		if alarm, exists := s.Alarms[name]; exists {
			s.recordDeletion(alarm)
			delete(s.Tags, alarm.AlarmARN)
			delete(s.Alarms, name)
			delete(s.evaluator.next, name)
		}
	}

	s.saveLocked()

	if len(missing) > 0 {
		return &Error{
			Code:    errResourceNotFound,
			Message: fmt.Sprintf("Alarm %s does not exist", strings.Join(missing, ", ")),
		}
	}

	return nil
}

// alarmNotification mirrors the JSON structure AWS CloudWatch sends to
// SNS action targets when an alarm state changes.
//
//nolint:tagliatelle // AWS notification uses PascalCase JSON fields.
type alarmNotification struct {
	AlarmName        string                   `json:"AlarmName"`
	AlarmDescription string                   `json:"AlarmDescription,omitempty"`
	AWSAccountID     string                   `json:"AWSAccountId"`
	NewStateValue    string                   `json:"NewStateValue"`
	NewStateReason   string                   `json:"NewStateReason"`
	OldStateValue    string                   `json:"OldStateValue"`
	StateChangeTime  string                   `json:"StateChangeTime"`
	Region           string                   `json:"Region"`
	AlarmARN         string                   `json:"AlarmArn"`
	Trigger          alarmNotificationTrigger `json:"Trigger"`
}

// alarmNotificationTrigger contains the metric details that triggered the
// alarm.
//
//nolint:tagliatelle // AWS notification uses PascalCase JSON fields.
type alarmNotificationTrigger struct {
	MetricName         string      `json:"MetricName"`
	Namespace          string      `json:"Namespace"`
	Statistic          string      `json:"Statistic,omitempty"`
	Dimensions         []Dimension `json:"Dimensions,omitempty"`
	Period             int32       `json:"Period"`
	EvaluationPeriods  int32       `json:"EvaluationPeriods"`
	Threshold          float64     `json:"Threshold"`
	ComparisonOperator string      `json:"ComparisonOperator"`

	Metrics []MetricDataQuery `json:"Metrics,omitempty"`
}

// buildAlarmNotification creates an alarm notification message from alarm
// state. The caller must hold at least a read lock on s.mu.
func (s *MemoryStorage) buildAlarmNotification(alarm *Alarm, previousState string) *alarmNotification {
	return &alarmNotification{
		AlarmName:        alarm.AlarmName,
		AlarmDescription: alarm.AlarmDescription,
		AWSAccountID:     service.AccountID(),
		NewStateValue:    alarm.StateValue,
		NewStateReason:   alarm.StateReason,
		OldStateValue:    previousState,
		StateChangeTime:  alarm.StateUpdatedAt.Format(time.RFC3339),
		Region:           s.region,
		AlarmARN:         alarm.AlarmARN,
		Trigger: alarmNotificationTrigger{
			MetricName:         alarm.MetricName,
			Namespace:          alarm.Namespace,
			Statistic:          alarm.Statistic,
			Dimensions:         alarm.Dimensions,
			Period:             alarm.Period,
			EvaluationPeriods:  alarm.EvaluationPeriods,
			Threshold:          alarm.Threshold,
			ComparisonOperator: alarm.ComparisonOperator,
			Metrics:            alarm.Metrics,
		},
	}
}

// DescribeAlarmHistory returns the history of one alarm, or of every alarm
// when AlarmName is empty, filtered, ordered by ScanBy and paged. An unknown
// alarm has no history rather than being an error, as in AWS.
func (s *MemoryStorage) DescribeAlarmHistory(_ context.Context, req *DescribeAlarmHistoryRequest) (*DescribeAlarmHistoryResult, error) {
	if err := validateAlarmHistoryRequest(req); err != nil {
		return nil, err
	}

	maxRecords := maxAlarmHistoryRecords
	if req.MaxRecords != nil {
		maxRecords = int(*req.MaxRecords)
	}

	var lastID int64

	if req.NextToken != "" {
		id, err := strconv.ParseInt(req.NextToken, 10, 64)
		if err != nil || id < 1 {
			return nil, errUnusableNextToken
		}

		lastID = id
	}

	s.mu.RLock()
	items := s.matchingHistoryItems(req)
	s.mu.RUnlock()

	ascending := req.ScanBy == scanByTimestampAscending

	// Continue after the last returned item rather than at an offset, so items
	// recorded between two pages do not shift the next one.
	if lastID != 0 {
		items = slices.DeleteFunc(items, func(item AlarmHistoryItem) bool {
			if ascending {
				return item.ID <= lastID
			}

			return item.ID >= lastID
		})
	}

	slices.SortFunc(items, func(a, b AlarmHistoryItem) int {
		if ascending {
			return cmp.Compare(a.ID, b.ID)
		}

		return cmp.Compare(b.ID, a.ID)
	})

	result := &DescribeAlarmHistoryResult{AlarmHistoryItems: items}

	if len(items) > maxRecords {
		result.AlarmHistoryItems = items[:maxRecords]
		result.NextToken = strconv.FormatInt(items[maxRecords-1].ID, 10)
	}

	return result, nil
}

func validateAlarmHistoryRequest(req *DescribeAlarmHistoryRequest) error {
	if req.MaxRecords != nil && (*req.MaxRecords < 1 || *req.MaxRecords > maxAlarmHistoryRecords) {
		return &Error{Code: errInvalidParameter, Message: "MaxRecords must be between 1 and 100"}
	}

	if req.ScanBy != "" && !slices.Contains(validScanBy, req.ScanBy) {
		return invalidEnumError("ScanBy", req.ScanBy, validScanBy)
	}

	if req.HistoryItemType != "" && !slices.Contains(validHistoryItemTypes, req.HistoryItemType) {
		return invalidEnumError("HistoryItemType", req.HistoryItemType, validHistoryItemTypes)
	}

	for _, alarmType := range req.AlarmTypes {
		if !slices.Contains(validAlarmTypes, alarmType) {
			return invalidEnumError("AlarmTypes", alarmType, validAlarmTypes)
		}
	}

	return nil
}

func invalidEnumError(param, value string, valid []string) error {
	return &Error{
		Code:    errInvalidParameter,
		Message: fmt.Sprintf("Invalid value %q for %s, must be one of: %s", value, param, strings.Join(valid, ", ")),
	}
}

// matchingHistoryItems returns the history items that pass req's filters, in
// recording order per alarm. The caller must hold at least a read lock.
func (s *MemoryStorage) matchingHistoryItems(req *DescribeAlarmHistoryRequest) []AlarmHistoryItem {
	alarmNames := []string{req.AlarmName}
	if req.AlarmName == "" {
		alarmNames = slices.Sorted(maps.Keys(s.AlarmHistory))
	}

	cutoff := time.Now().Add(-alarmHistoryRetention)

	items := []AlarmHistoryItem{}

	for _, name := range alarmNames {
		for _, item := range s.AlarmHistory[name] {
			if !item.Timestamp.Before(cutoff) && historyItemMatches(&item, req) {
				items = append(items, item)
			}
		}
	}

	return items
}

func historyItemMatches(item *AlarmHistoryItem, req *DescribeAlarmHistoryRequest) bool {
	switch {
	case req.AlarmContributorID != "": // kumo records no contributor items
		return false
	case len(req.AlarmTypes) > 0 && !slices.Contains(req.AlarmTypes, item.AlarmType):
		return false
	case req.HistoryItemType != "" && item.HistoryItemType != req.HistoryItemType:
		return false
	case !req.StartDate.IsZero() && item.Timestamp.Before(req.StartDate.Time):
		return false
	case !req.EndDate.IsZero() && item.Timestamp.After(req.EndDate.Time):
		return false
	default:
		return true
	}
}

// recordConfigurationUpdate appends the history item for an alarm created or
// updated by PutMetricAlarm. The caller must hold the write lock.
func (s *MemoryStorage) recordConfigurationUpdate(alarm *Alarm, updated bool) {
	data := alarmConfigurationHistoryData{Version: alarmHistoryDataVersion, Type: "Create"}
	summary := fmt.Sprintf("Alarm %q created", alarm.AlarmName)
	config := newAlarmHistoryConfig(alarm)

	if updated {
		data.Type = "Update"
		summary = fmt.Sprintf("Alarm %q updated", alarm.AlarmName)
		data.UpdatedAlarm = &config
	} else {
		data.CreatedAlarm = &config
	}

	s.appendHistory(alarm, historyItemConfigurationUpdate, summary, data)
}

// recordStateUpdate appends the history item for an alarm state change. The
// caller must hold the write lock.
func (s *MemoryStorage) recordStateUpdate(alarm *Alarm, previous alarmState) {
	historyState := func(state alarmState) alarmHistoryState {
		return alarmHistoryState{
			StateValue:      state.value,
			StateReason:     state.reason,
			StateReasonData: json.RawMessage(state.reasonData),
		}
	}

	s.appendHistory(alarm, historyItemStateUpdate,
		fmt.Sprintf("Alarm updated from %s to %s", previous.value, alarm.StateValue),
		alarmStateHistoryData{
			Version:  alarmHistoryDataVersion,
			OldState: historyState(previous),
			NewState: historyState(alarmState{value: alarm.StateValue, reason: alarm.StateReason, reasonData: alarm.StateReasonData}),
		})
}

// recordDeletion appends the history item for a deleted alarm. The caller must
// hold the write lock.
func (s *MemoryStorage) recordDeletion(alarm *Alarm) {
	s.appendHistory(alarm, historyItemConfigurationUpdate, fmt.Sprintf("Alarm %q deleted", alarm.AlarmName),
		alarmConfigurationHistoryData{Version: alarmHistoryDataVersion, Type: "Delete"})
}

func (s *MemoryStorage) appendHistory(alarm *Alarm, itemType, summary string, data any) {
	historyData, err := json.Marshal(data)
	if err != nil {
		return
	}

	// Millisecond precision, as in responses, so that a returned timestamp
	// matches its own item when used as StartDate or EndDate.
	now := time.Now().UTC().Truncate(time.Millisecond)
	s.dropExpiredHistory(now)

	s.lastHistoryID++

	s.AlarmHistory[alarm.AlarmName] = append(s.AlarmHistory[alarm.AlarmName], AlarmHistoryItem{
		ID:              s.lastHistoryID,
		AlarmName:       alarm.AlarmName,
		AlarmType:       alarmTypeMetricAlarm,
		Timestamp:       now,
		HistoryItemType: itemType,
		HistorySummary:  summary,
		HistoryData:     string(historyData),
	})
}

// dropExpiredHistory removes items past the retention period, for every alarm
// so that deleted ones are covered. The caller must hold the write lock.
func (s *MemoryStorage) dropExpiredHistory(now time.Time) {
	cutoff := now.Add(-alarmHistoryRetention)

	for name, items := range s.AlarmHistory {
		items = slices.DeleteFunc(items, func(item AlarmHistoryItem) bool {
			return item.Timestamp.Before(cutoff)
		})

		if len(items) == 0 {
			delete(s.AlarmHistory, name)

			continue
		}

		s.AlarmHistory[name] = items
	}
}

// DescribeAlarms returns a page of the metric alarms that pass req's filters,
// ordered by name.
func (s *MemoryStorage) DescribeAlarms(_ context.Context, req *DescribeAlarmsRequest) (*DescribeAlarmsResult, error) {
	after, err := validateDescribeAlarmsRequest(req)
	if err != nil {
		return nil, err
	}

	result := &DescribeAlarmsResult{MetricAlarms: []MetricAlarm{}}
	if !asksForMetricAlarms(req) {
		return result, nil
	}

	limit := defaultDescribeAlarmsRecords
	if req.MaxRecords != nil {
		limit = int(*req.MaxRecords)
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	for _, name := range slices.Sorted(maps.Keys(s.Alarms)) {
		alarm := s.Alarms[name]
		if name <= after || !s.alarmMatchesFilter(alarm, req) {
			continue
		}

		if len(result.MetricAlarms) == limit {
			result.NextToken = base64.RawURLEncoding.EncodeToString([]byte(result.MetricAlarms[limit-1].AlarmName))

			break
		}

		result.MetricAlarms = append(result.MetricAlarms, convertAlarmToJSON(alarm))
	}

	return result, nil
}

// validateDescribeAlarmsRequest checks req and returns the alarm name that its
// NextToken continues after.
func validateDescribeAlarmsRequest(req *DescribeAlarmsRequest) (string, error) {
	switch {
	case len(req.AlarmNames) > 0 && req.AlarmNamePrefix != "":
		return "", &Error{Code: errInvalidCombination, Message: "AlarmNames and AlarmNamePrefix cannot be specified together"}
	case len(req.AlarmNames) > maxAlarmNames:
		return "", invalidParameter("AlarmNames must not hold more than %d names", maxAlarmNames)
	case req.MaxRecords != nil && (*req.MaxRecords < 1 || *req.MaxRecords > maxDescribeAlarmsRecords):
		return "", invalidParameter("MaxRecords must be between 1 and %d", maxDescribeAlarmsRecords)
	case req.StateValue != "" && !slices.Contains(validStateValues, req.StateValue):
		return "", invalidEnumError("StateValue", req.StateValue, validStateValues)
	}

	for _, alarmType := range req.AlarmTypes {
		if !slices.Contains(validAlarmTypes, alarmType) {
			return "", invalidEnumError("AlarmTypes", alarmType, validAlarmTypes)
		}
	}

	name, err := base64.RawURLEncoding.DecodeString(req.NextToken)
	if err != nil {
		return "", errUnusableNextToken
	}

	return string(name), nil
}

// asksForMetricAlarms reports whether metric alarms can answer req. kumo has no
// composite alarms, so no alarm is the child or the parent of one.
func asksForMetricAlarms(req *DescribeAlarmsRequest) bool {
	if req.ChildrenOfAlarmName != "" || req.ParentsOfAlarmName != "" {
		return false
	}

	return len(req.AlarmTypes) == 0 || slices.Contains(req.AlarmTypes, alarmTypeMetricAlarm)
}

// alarmMatchesFilter checks if an alarm matches the filter criteria.
func (s *MemoryStorage) alarmMatchesFilter(alarm *Alarm, req *DescribeAlarmsRequest) bool {
	if len(req.AlarmNames) > 0 && !slices.Contains(req.AlarmNames, alarm.AlarmName) {
		return false
	}

	if req.AlarmNamePrefix != "" && !strings.HasPrefix(alarm.AlarmName, req.AlarmNamePrefix) {
		return false
	}

	if req.StateValue != "" && alarm.StateValue != req.StateValue {
		return false
	}

	hasPrefix := func(arn string) bool { return strings.HasPrefix(arn, req.ActionPrefix) }

	return req.ActionPrefix == "" || slices.ContainsFunc(
		slices.Concat(alarm.AlarmActions, alarm.OKActions, alarm.InsufficientDataActions), hasPrefix)
}

// convertAlarmToJSON converts an Alarm to MetricAlarm JSON response.
func convertAlarmToJSON(alarm *Alarm) MetricAlarm {
	return MetricAlarm{
		AlarmName:                          alarm.AlarmName,
		AlarmArn:                           alarm.AlarmARN,
		AlarmDescription:                   alarm.AlarmDescription,
		MetricName:                         alarm.MetricName,
		Namespace:                          alarm.Namespace,
		Statistic:                          alarm.Statistic,
		Dimensions:                         alarm.Dimensions,
		Period:                             alarm.Period,
		EvaluationPeriods:                  alarm.EvaluationPeriods,
		Threshold:                          alarm.Threshold,
		ComparisonOperator:                 alarm.ComparisonOperator,
		ActionsEnabled:                     alarm.ActionsEnabled,
		AlarmActions:                       alarm.AlarmActions,
		OKActions:                          alarm.OKActions,
		StateValue:                         alarm.StateValue,
		StateReason:                        alarm.StateReason,
		StateUpdatedTimestamp:              jsonTimestamp{alarm.StateUpdatedAt},
		AlarmConfigurationUpdatedTimestamp: jsonTimestamp{alarm.CreatedAt},

		ExtendedStatistic:                alarm.ExtendedStatistic,
		Unit:                             alarm.Unit,
		DatapointsToAlarm:                alarm.DatapointsToAlarm,
		TreatMissingData:                 alarm.TreatMissingData,
		InsufficientDataActions:          alarm.InsufficientDataActions,
		EvaluateLowSampleCountPercentile: alarm.EvaluateLowSampleCountPercentile,
		Metrics:                          alarm.Metrics,
		StateReasonData:                  alarm.StateReasonData,
	}
}

// makeMetricKey creates a unique key for a metric.
func (s *MemoryStorage) makeMetricKey(namespace, metricName string, dimensions []Dimension) MetricKey {
	sorted := make([]Dimension, len(dimensions))
	copy(sorted, dimensions)
	sort.Slice(sorted, func(i, j int) bool {
		return sorted[i].Name < sorted[j].Name
	})

	dimParts := make([]string, 0, len(sorted))

	// Quoted, so that no character of a name or value reads as a separator.
	for _, d := range sorted {
		dimParts = append(dimParts, strconv.Quote(d.Name)+"="+strconv.Quote(d.Value))
	}

	return MetricKey{
		Namespace:  namespace,
		MetricName: metricName,
		Dimensions: strings.Join(dimParts, ","),
	}
}

// matchesDimensionFilters checks if dimensions match the filters.
func (s *MemoryStorage) matchesDimensionFilters(dimensions []Dimension, filters []DimensionFilter) bool {
	if len(filters) == 0 {
		return true
	}

	dimMap := make(map[string]string)
	for _, d := range dimensions {
		dimMap[d.Name] = d.Value
	}

	for _, f := range filters {
		val, exists := dimMap[f.Name]
		if !exists {
			return false
		}

		if f.Value != "" && val != f.Value {
			return false
		}
	}

	return true
}

// checkTaggedResourceLocked refuses an ARN that names no alarm, which is the
// only taggable resource kumo has. The caller must hold at least a read lock.
func (s *MemoryStorage) checkTaggedResourceLocked(resourceARN string) error {
	for _, alarm := range s.Alarms {
		if alarm.AlarmARN == resourceARN {
			return nil
		}
	}

	return &Error{Code: errTaggedResourceNotFound, Message: "Resource " + resourceARN + " does not exist"}
}

// TagResource adds or overwrites tags on a resource identified by its ARN.
func (s *MemoryStorage) TagResource(_ context.Context, resourceARN string, tags []Tag) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.checkTaggedResourceLocked(resourceARN); err != nil {
		return err
	}

	merged := mergeTags(s.Tags[resourceARN], tags)
	if len(merged) > maxAlarmTags {
		return invalidParameter("A resource can have %d tags", maxAlarmTags)
	}

	s.Tags[resourceARN] = merged

	s.saveLocked()

	return nil
}

// mergeTags returns existing with tags added or overwriting, ordered by key.
func mergeTags(existing, tags []Tag) []Tag {
	values := make(map[string]string, len(existing)+len(tags))

	for _, tag := range slices.Concat(existing, tags) {
		values[tag.Key] = tag.Value
	}

	merged := make([]Tag, 0, len(values))

	for _, k := range slices.Sorted(maps.Keys(values)) {
		merged = append(merged, Tag{Key: k, Value: values[k]})
	}

	return merged
}

// UntagResource removes the specified tag keys from a resource.
func (s *MemoryStorage) UntagResource(_ context.Context, resourceARN string, tagKeys []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.checkTaggedResourceLocked(resourceARN); err != nil {
		return err
	}

	existing := s.Tags[resourceARN]

	keySet := make(map[string]bool, len(tagKeys))
	for _, key := range tagKeys {
		keySet[key] = true
	}

	remaining := make([]Tag, 0, len(existing))

	for _, tag := range existing {
		if !keySet[tag.Key] {
			remaining = append(remaining, tag)
		}
	}

	s.Tags[resourceARN] = remaining

	s.saveLocked()

	return nil
}

// ListTagsForResource returns the tags attached to a resource.
func (s *MemoryStorage) ListTagsForResource(_ context.Context, resourceARN string) ([]Tag, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if err := s.checkTaggedResourceLocked(resourceARN); err != nil {
		return nil, err
	}

	tags := s.Tags[resourceARN]
	if tags == nil {
		tags = make([]Tag, 0)
	}

	return tags, nil
}
