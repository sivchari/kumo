// Package cloudwatch provides CloudWatch metrics service emulation for kumo.
package cloudwatch

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"time"

	"github.com/fxamacker/cbor/v2"

	"github.com/sivchari/kumo/internal/service"
)

// CBORTime wraps time.Time for CBOR serialization.
// CBOR uses Tag 1 for timestamps (epoch time).
type CBORTime struct {
	time.Time
}

// ToRFC3339 returns the time as an RFC3339 string.
func (t CBORTime) ToRFC3339() string {
	return t.Format(time.RFC3339)
}

// jsonTimestamp is a timestamp on the AWS JSON wire: epoch seconds with
// millisecond precision.
type jsonTimestamp struct {
	time.Time
}

// Epoch seconds of 0001-01-01T00:00:00Z and 9999-12-31T23:59:59Z.
const (
	minEpochSeconds = -62135596800
	maxEpochSeconds = 253402300799
)

func (t *jsonTimestamp) UnmarshalJSON(data []byte) error {
	if bytes.Equal(data, []byte("null")) {
		return nil
	}

	// Strings come from the Query protocol's form-to-JSON conversion.
	if bytes.HasPrefix(data, []byte(`"`)) {
		var s string
		if err := json.Unmarshal(data, &s); err != nil {
			return fmt.Errorf("invalid timestamp string: %w", err)
		}

		parsed, err := parseTimestamp(s)
		if err != nil {
			return err
		}

		t.Time = parsed

		return nil
	}

	seconds, err := strconv.ParseFloat(string(data), 64)
	if err != nil {
		return fmt.Errorf("invalid epoch timestamp: %w", err)
	}

	if math.IsNaN(seconds) || seconds < minEpochSeconds || seconds > maxEpochSeconds {
		return fmt.Errorf("epoch timestamp %s is out of range", data)
	}

	t.Time = time.UnixMilli(int64(math.Round(seconds * 1000))).UTC()

	return nil
}

// UnmarshalCBOR accepts the epoch time of RPC v2 CBOR, for request types
// that the AWS JSON and CBOR protocols share.
func (t *jsonTimestamp) UnmarshalCBOR(data []byte) error {
	var v time.Time
	if err := cbor.Unmarshal(data, &v); err != nil {
		return fmt.Errorf("invalid timestamp: %w", err)
	}

	t.Time = v.UTC()

	return nil
}

func (t jsonTimestamp) MarshalJSON() ([]byte, error) {
	millis := t.Round(time.Millisecond).UnixMilli()

	return strconv.AppendFloat(nil, float64(millis)/1000, 'f', -1, 64), nil
}

// Metric represents a CloudWatch metric.
type Metric struct {
	Namespace  string      `json:"Namespace"`
	MetricName string      `json:"MetricName"`
	Dimensions []Dimension `json:"Dimensions,omitempty"`
}

// Dimension represents a CloudWatch dimension.
type Dimension struct {
	Name  string `json:"Name"`
	Value string `json:"Value"`
}

// MetricDatum represents a single metric data point.
type MetricDatum struct {
	MetricName        string        `json:"MetricName"`
	Dimensions        []Dimension   `json:"Dimensions,omitempty"`
	Timestamp         jsonTimestamp `json:"Timestamp,omitzero"`
	Value             *float64      `json:"Value,omitempty"`
	StatisticValues   *StatisticSet `json:"StatisticValues,omitempty"`
	Values            []float64     `json:"Values,omitempty"`
	Counts            []float64     `json:"Counts,omitempty"`
	Unit              string        `json:"Unit,omitempty"`
	StorageResolution *int32        `json:"StorageResolution,omitempty"`
}

// StatisticSet represents a set of statistics.
type StatisticSet struct {
	SampleCount float64 `json:"SampleCount"`
	Sum         float64 `json:"Sum"`
	Minimum     float64 `json:"Minimum"`
	Maximum     float64 `json:"Maximum"`
}

// MetricDatapoint is a datapoint as snapshots of older versions hold it.
type MetricDatapoint struct {
	Timestamp time.Time
	Value     float64
	Unit      string
}

// Alarm represents a CloudWatch alarm.
type Alarm struct {
	AlarmName          string
	AlarmARN           string
	AlarmDescription   string
	MetricName         string
	Namespace          string
	Statistic          string
	Dimensions         []Dimension
	Period             int32
	EvaluationPeriods  int32
	Threshold          float64
	ComparisonOperator string
	ActionsEnabled     bool
	AlarmActions       []string
	OKActions          []string
	StateValue         string
	StateReason        string
	StateUpdatedAt     time.Time
	CreatedAt          time.Time

	// Snapshots of older versions lack the fields below, whose zero values
	// mean what leaving them out of PutMetricAlarm means.
	ExtendedStatistic       string
	Unit                    string
	DatapointsToAlarm       int32 // 0 stands for EvaluationPeriods
	TreatMissingData        string
	InsufficientDataActions []string

	EvaluateLowSampleCountPercentile string

	// Metrics replaces MetricName and the fields that describe it in an alarm
	// on metric math.
	Metrics []MetricDataQuery

	StateReasonData string // JSON, or empty
}

// PutMetricDataRequest is the request for PutMetricData.
type PutMetricDataRequest struct {
	Namespace  string        `json:"Namespace"`
	MetricData []MetricDatum `json:"MetricData"`
}

// GetMetricDataRequest is the request for GetMetricData.
type GetMetricDataRequest struct {
	MetricDataQueries []MetricDataQuery `json:"MetricDataQueries"`
	StartTime         jsonTimestamp     `json:"StartTime,omitzero"`
	EndTime           jsonTimestamp     `json:"EndTime,omitzero"`
	NextToken         string            `json:"NextToken,omitempty"`
	MaxDatapoints     *int32            `json:"MaxDatapoints,omitempty"`
	ScanBy            string            `json:"ScanBy,omitempty"`
}

// MetricDataQuery represents a metric data query.
type MetricDataQuery struct {
	ID         string      `json:"Id"`
	MetricStat *MetricStat `json:"MetricStat,omitempty"`
	Expression string      `json:"Expression,omitempty"`
	Label      string      `json:"Label,omitempty"`
	ReturnData *bool       `json:"ReturnData,omitempty"`
	Period     *int32      `json:"Period,omitempty"`
}

// MetricStat defines the metric and stat to return.
type MetricStat struct {
	Metric Metric `json:"Metric"`
	Period int32  `json:"Period"`
	Stat   string `json:"Stat"`
	Unit   string `json:"Unit,omitempty"`
}

// GetMetricStatisticsRequest is the request for GetMetricStatistics.
type GetMetricStatisticsRequest struct {
	Namespace  string        `json:"Namespace"`
	MetricName string        `json:"MetricName"`
	Dimensions []Dimension   `json:"Dimensions,omitempty"`
	StartTime  jsonTimestamp `json:"StartTime,omitzero"`
	EndTime    jsonTimestamp `json:"EndTime,omitzero"`
	Period     int32         `json:"Period"`
	Statistics []string      `json:"Statistics,omitempty"`
	Unit       string        `json:"Unit,omitempty"`
	// ExtendedStatistics are percentiles such as p99.
	ExtendedStatistics []string `json:"ExtendedStatistics,omitempty"`
}

// ListMetricsRequest is the request for ListMetrics.
type ListMetricsRequest struct {
	Namespace          string            `json:"Namespace,omitempty"`
	MetricName         string            `json:"MetricName,omitempty"`
	Dimensions         []DimensionFilter `json:"Dimensions,omitempty"`
	NextToken          string            `json:"NextToken,omitempty"`
	RecentlyActive     string            `json:"RecentlyActive,omitempty"`
	IncludeLinkedAccts *bool             `json:"IncludeLinkedAccounts,omitempty"`
	OwningAccount      queryString       `json:"OwningAccount,omitempty"`
}

// DimensionFilter is used for filtering metrics by dimension.
type DimensionFilter struct {
	Name  string `json:"Name"`
	Value string `json:"Value,omitempty"`
}

// PutMetricAlarmRequest is the request for PutMetricAlarm.
type PutMetricAlarmRequest struct {
	AlarmName          string      `json:"AlarmName"`
	AlarmDescription   string      `json:"AlarmDescription,omitempty"`
	MetricName         string      `json:"MetricName"`
	Namespace          string      `json:"Namespace"`
	Statistic          string      `json:"Statistic,omitempty"`
	Dimensions         []Dimension `json:"Dimensions,omitempty"`
	Period             int32       `json:"Period"`
	EvaluationPeriods  int32       `json:"EvaluationPeriods"`
	Threshold          *float64    `json:"Threshold"`
	ComparisonOperator string      `json:"ComparisonOperator"`
	ActionsEnabled     *bool       `json:"ActionsEnabled,omitempty"`
	AlarmActions       []string    `json:"AlarmActions,omitempty"`
	OKActions          []string    `json:"OKActions,omitempty"`
	ExtendedStatistic  string      `json:"ExtendedStatistic,omitempty"`
	Unit               string      `json:"Unit,omitempty"`
	DatapointsToAlarm  *int32      `json:"DatapointsToAlarm,omitempty"`
	TreatMissingData   string      `json:"TreatMissingData,omitempty"`
	Tags               []Tag       `json:"Tags,omitempty"` // only for a new alarm

	InsufficientDataActions          []string `json:"InsufficientDataActions,omitempty"`
	EvaluateLowSampleCountPercentile string   `json:"EvaluateLowSampleCountPercentile,omitempty"`

	Metrics []MetricDataQuery `json:"Metrics,omitempty"`
}

// SetAlarmStateRequest is the request for SetAlarmState.
type SetAlarmStateRequest struct {
	AlarmName       string  `json:"AlarmName"`
	StateValue      string  `json:"StateValue"`
	StateReason     *string `json:"StateReason"` // required, but may be empty
	StateReasonData string  `json:"StateReasonData,omitempty"`
}

// SetAlarmStateCBORRequest is the CBOR request for SetAlarmState.
type SetAlarmStateCBORRequest struct {
	AlarmName       string  `cbor:"AlarmName"`
	StateValue      string  `cbor:"StateValue"`
	StateReason     *string `cbor:"StateReason"`
	StateReasonData string  `cbor:"StateReasonData,omitempty"`
}

// DeleteAlarmsRequest is the request for DeleteAlarms.
type DeleteAlarmsRequest struct {
	AlarmNames []string `json:"AlarmNames"`
}

// DescribeAlarmsRequest is the request for DescribeAlarms.
type DescribeAlarmsRequest struct {
	AlarmNames      []string `json:"AlarmNames,omitempty"`
	AlarmNamePrefix string   `json:"AlarmNamePrefix,omitempty"`
	StateValue      string   `json:"StateValue,omitempty"`
	ActionPrefix    string   `json:"ActionPrefix,omitempty"`
	MaxRecords      *int32   `json:"MaxRecords,omitempty"`
	NextToken       string   `json:"NextToken,omitempty"`

	AlarmTypes          []string `json:"AlarmTypes,omitempty"`
	ChildrenOfAlarmName string   `json:"ChildrenOfAlarmName,omitempty"`
	ParentsOfAlarmName  string   `json:"ParentsOfAlarmName,omitempty"`
}

// JSON Response types for CloudWatch JSON protocol.

// GetMetricDataResponse is the response for GetMetricData.
type GetMetricDataResponse struct {
	MetricDataResults []MetricDataResult `json:"MetricDataResults"`
	NextToken         string             `json:"NextToken,omitempty"`
}

// MetricDataResult represents a single metric data result.
type MetricDataResult struct {
	ID         string          `json:"Id"`
	Label      string          `json:"Label"`
	Timestamps []jsonTimestamp `json:"Timestamps"`
	Values     []float64       `json:"Values"`
	StatusCode string          `json:"StatusCode"`
}

// GetMetricStatisticsResponse is the response for GetMetricStatistics.
type GetMetricStatisticsResponse struct {
	Label      string      `json:"Label"`
	Datapoints []Datapoint `json:"Datapoints"`
}

// Datapoint represents a single datapoint.
type Datapoint struct {
	Timestamp   jsonTimestamp `json:"Timestamp,omitzero"`
	SampleCount *float64      `json:"SampleCount,omitempty"`
	Average     *float64      `json:"Average,omitempty"`
	Sum         *float64      `json:"Sum,omitempty"`
	Minimum     *float64      `json:"Minimum,omitempty"`
	Maximum     *float64      `json:"Maximum,omitempty"`
	Unit        string        `json:"Unit,omitempty"`

	ExtendedStatistics map[string]float64 `json:"ExtendedStatistics,omitempty"`
}

// ListMetricsResponse is the response for ListMetrics.
type ListMetricsResponse struct {
	Metrics        []Metric `json:"Metrics"`
	NextToken      string   `json:"NextToken,omitempty"`
	OwningAccounts []string `json:"OwningAccounts,omitempty"`
}

// DescribeAlarmsResponse is the response for DescribeAlarms.
type DescribeAlarmsResponse struct {
	MetricAlarms []MetricAlarm `json:"MetricAlarms"`
	NextToken    string        `json:"NextToken,omitempty"`
}

// MetricAlarm represents a single metric alarm in JSON response.
type MetricAlarm struct {
	AlarmName                          string        `json:"AlarmName"`
	AlarmArn                           string        `json:"AlarmArn"`
	AlarmDescription                   string        `json:"AlarmDescription,omitempty"`
	MetricName                         string        `json:"MetricName,omitempty"`
	Namespace                          string        `json:"Namespace,omitempty"`
	Statistic                          string        `json:"Statistic,omitempty"`
	Dimensions                         []Dimension   `json:"Dimensions,omitempty"`
	Period                             int32         `json:"Period,omitempty"`
	EvaluationPeriods                  int32         `json:"EvaluationPeriods"`
	Threshold                          float64       `json:"Threshold"`
	ComparisonOperator                 string        `json:"ComparisonOperator"`
	ActionsEnabled                     bool          `json:"ActionsEnabled"`
	AlarmActions                       []string      `json:"AlarmActions,omitempty"`
	OKActions                          []string      `json:"OKActions,omitempty"`
	StateValue                         string        `json:"StateValue"`
	StateReason                        string        `json:"StateReason"`
	StateUpdatedTimestamp              jsonTimestamp `json:"StateUpdatedTimestamp,omitzero"`
	AlarmConfigurationUpdatedTimestamp jsonTimestamp `json:"AlarmConfigurationUpdatedTimestamp,omitzero"`
	ExtendedStatistic                  string        `json:"ExtendedStatistic,omitempty"`
	Unit                               string        `json:"Unit,omitempty"`
	DatapointsToAlarm                  int32         `json:"DatapointsToAlarm,omitempty"`
	TreatMissingData                   string        `json:"TreatMissingData,omitempty"`
	InsufficientDataActions            []string      `json:"InsufficientDataActions,omitempty"`
	EvaluateLowSampleCountPercentile   string        `json:"EvaluateLowSampleCountPercentile,omitempty"`

	Metrics         []MetricDataQuery `json:"Metrics,omitempty"`
	StateReasonData string            `json:"StateReasonData,omitempty"`
}

// ListTagsForResourceResponse is the response for ListTagsForResource.
type ListTagsForResourceResponse struct {
	Tags []Tag `json:"Tags"`
}

// ErrorResponse represents a CloudWatch error response in JSON format.
type ErrorResponse struct {
	Type    string `json:"__type"`
	Message string `json:"message"`
}

// Error represents a CloudWatch error.
type Error = service.CodedError

// CBOR Request types for RPC v2 CBOR protocol.
// These types use time.Time for timestamps which are sent as CBOR Tag (ID: 1).

// GetMetricDataCBORRequest is the CBOR request for GetMetricData.
type GetMetricDataCBORRequest struct {
	MetricDataQueries []MetricDataQuery `cbor:"MetricDataQueries"`
	StartTime         time.Time         `cbor:"StartTime"`
	EndTime           time.Time         `cbor:"EndTime"`
	NextToken         string            `cbor:"NextToken,omitempty"`
	MaxDatapoints     *int32            `cbor:"MaxDatapoints,omitempty"`
	ScanBy            string            `cbor:"ScanBy,omitempty"`
}

// GetMetricStatisticsCBORRequest is the CBOR request for GetMetricStatistics.
type GetMetricStatisticsCBORRequest struct {
	Namespace          string      `cbor:"Namespace"`
	MetricName         string      `cbor:"MetricName"`
	Dimensions         []Dimension `cbor:"Dimensions,omitempty"`
	StartTime          time.Time   `cbor:"StartTime"`
	EndTime            time.Time   `cbor:"EndTime"`
	Period             int32       `cbor:"Period"`
	Statistics         []string    `cbor:"Statistics,omitempty"`
	ExtendedStatistics []string    `cbor:"ExtendedStatistics,omitempty"`
	Unit               string      `cbor:"Unit,omitempty"`
}

// CBOR Response types for RPC v2 CBOR protocol.

// GetMetricDataCBORResponse is the CBOR response for GetMetricData.
type GetMetricDataCBORResponse struct {
	MetricDataResults []MetricDataCBORResult `cbor:"MetricDataResults"`
	NextToken         string                 `cbor:"NextToken,omitempty"`
}

// MetricDataCBORResult represents a single metric data result for CBOR.
type MetricDataCBORResult struct {
	ID         string      `cbor:"Id"`
	Label      string      `cbor:"Label"`
	Timestamps []time.Time `cbor:"Timestamps"`
	Values     []float64   `cbor:"Values"`
	StatusCode string      `cbor:"StatusCode"`
}

// GetMetricStatisticsCBORResponse is the CBOR response for GetMetricStatistics.
type GetMetricStatisticsCBORResponse struct {
	Label      string          `cbor:"Label"`
	Datapoints []CBORDatapoint `cbor:"Datapoints"`
}

// CBORDatapoint represents a single datapoint for CBOR.
type CBORDatapoint struct {
	Timestamp          time.Time          `cbor:"Timestamp"`
	SampleCount        *float64           `cbor:"SampleCount,omitempty"`
	Average            *float64           `cbor:"Average,omitempty"`
	Sum                *float64           `cbor:"Sum,omitempty"`
	Minimum            *float64           `cbor:"Minimum,omitempty"`
	Maximum            *float64           `cbor:"Maximum,omitempty"`
	ExtendedStatistics map[string]float64 `cbor:"ExtendedStatistics,omitempty"`
	Unit               string             `cbor:"Unit,omitempty"`
}

// DescribeAlarmsCBORResponse is the CBOR response for DescribeAlarms.
type DescribeAlarmsCBORResponse struct {
	MetricAlarms []MetricAlarmCBOR `cbor:"MetricAlarms"`
	NextToken    string            `cbor:"NextToken,omitempty"`
}

// MetricAlarmCBOR represents a single metric alarm for CBOR response.
type MetricAlarmCBOR struct {
	AlarmName                          string      `cbor:"AlarmName"`
	AlarmArn                           string      `cbor:"AlarmArn"`
	AlarmDescription                   string      `cbor:"AlarmDescription,omitempty"`
	MetricName                         string      `cbor:"MetricName,omitempty"`
	Namespace                          string      `cbor:"Namespace,omitempty"`
	Statistic                          string      `cbor:"Statistic,omitempty"`
	Dimensions                         []Dimension `cbor:"Dimensions,omitempty"`
	Period                             int32       `cbor:"Period,omitempty"`
	EvaluationPeriods                  int32       `cbor:"EvaluationPeriods"`
	Threshold                          float64     `cbor:"Threshold"`
	ComparisonOperator                 string      `cbor:"ComparisonOperator"`
	ActionsEnabled                     bool        `cbor:"ActionsEnabled"`
	AlarmActions                       []string    `cbor:"AlarmActions,omitempty"`
	OKActions                          []string    `cbor:"OKActions,omitempty"`
	StateValue                         string      `cbor:"StateValue"`
	StateReason                        string      `cbor:"StateReason"`
	StateUpdatedTimestamp              time.Time   `cbor:"StateUpdatedTimestamp"`
	AlarmConfigurationUpdatedTimestamp time.Time   `cbor:"AlarmConfigurationUpdatedTimestamp"`
	ExtendedStatistic                  string      `cbor:"ExtendedStatistic,omitempty"`
	Unit                               string      `cbor:"Unit,omitempty"`
	DatapointsToAlarm                  int32       `cbor:"DatapointsToAlarm,omitempty"`
	TreatMissingData                   string      `cbor:"TreatMissingData,omitempty"`
	InsufficientDataActions            []string    `cbor:"InsufficientDataActions,omitempty"`
	EvaluateLowSampleCountPercentile   string      `cbor:"EvaluateLowSampleCountPercentile,omitempty"`

	Metrics         []MetricDataQuery `cbor:"Metrics,omitempty"`
	StateReasonData string            `cbor:"StateReasonData,omitempty"`
}

// ListTagsForResourceCBORResponse is the CBOR response for ListTagsForResource.
type ListTagsForResourceCBORResponse struct {
	Tags []Tag `cbor:"Tags"`
}

// GetMetricDataResult is the result for GetMetricData storage operation.
type GetMetricDataResult struct {
	MetricDataResults []MetricDataResult
	NextToken         string
}

// GetMetricStatisticsResult is the result for GetMetricStatistics storage operation.
type GetMetricStatisticsResult struct {
	Label      string
	Datapoints []Datapoint
}

// ListMetricsResult is the result for ListMetrics storage operation.
type ListMetricsResult struct {
	Metrics        []Metric
	NextToken      string
	OwningAccounts []string
}

// DescribeAlarmsResult is the result for DescribeAlarms storage operation.
type DescribeAlarmsResult struct {
	MetricAlarms []MetricAlarm
	NextToken    string
}

// Tag represents a CloudWatch resource tag.
type Tag struct {
	Key   string `json:"Key"`
	Value string `json:"Value"`
}

// ListTagsForResourceRequest is the request for ListTagsForResource.
type ListTagsForResourceRequest struct {
	ResourceARN string `json:"ResourceARN"`
}

// TagResourceRequest is the request for TagResource.
type TagResourceRequest struct {
	ResourceARN string `json:"ResourceARN"`
	Tags        []Tag  `json:"Tags"`
}

// UntagResourceRequest is the request for UntagResource.
type UntagResourceRequest struct {
	ResourceARN string   `json:"ResourceARN"`
	TagKeys     []string `json:"TagKeys"`
}

// Comparison operators of an alarm with a static threshold.
const (
	operatorGreaterThanOrEqual = "GreaterThanOrEqualToThreshold"
	operatorGreaterThan        = "GreaterThanThreshold"
	operatorLessThan           = "LessThanThreshold"
	operatorLessThanOrEqual    = "LessThanOrEqualToThreshold"
)

// How an alarm treats missing data, and percentiles of few samples.
const (
	treatBreaching    = "breaching"
	treatNotBreaching = "notBreaching"
	treatIgnore       = "ignore"
	treatMissing      = "missing"
	lowSampleEvaluate = "evaluate"
	lowSampleIgnore   = "ignore"
)

// States of an alarm.
const (
	stateOK               = "OK"
	stateAlarm            = "ALARM"
	stateInsufficientData = "INSUFFICIENT_DATA"
)

// Alarm history constants.
const (
	alarmTypeMetricAlarm           = "MetricAlarm"
	historyItemConfigurationUpdate = "ConfigurationUpdate"
	historyItemStateUpdate         = "StateUpdate"
	historyItemAction              = "Action"
	actionSucceeded                = "Succeeded"
	actionFailed                   = "Failed"
	scanByTimestampAscending       = "TimestampAscending"
	scanByTimestampDescending      = "TimestampDescending"
	maxAlarmHistoryRecords         = 100
	defaultDescribeAlarmsRecords   = 50
	maxDescribeAlarmsRecords       = 100
	alarmHistoryRetention          = 30 * 24 * time.Hour
	alarmHistoryDataVersion        = "1.0"
	alarmHistoryTimestampLayout    = "2006-01-02T15:04:05.000-0700"
)

// Values DescribeAlarmHistory accepts, including those kumo never records.
var (
	validScanBy           = []string{scanByTimestampDescending, scanByTimestampAscending}
	validAlarmTypes       = []string{"CompositeAlarm", alarmTypeMetricAlarm, "LogAlarm"}
	validStateValues      = []string{stateOK, stateAlarm, stateInsufficientData}
	validHistoryItemTypes = []string{
		historyItemConfigurationUpdate, historyItemStateUpdate, historyItemAction,
		"AlarmContributorStateUpdate", "AlarmContributorAction",
	}
)

// AlarmHistoryItem is one recorded change of an alarm. It is also the CBOR
// response item, where Timestamp is sent as a CBOR time tag.
type AlarmHistoryItem struct {
	ID              int64     `cbor:"-"` // recording order, used for paging
	AlarmName       string    `cbor:"AlarmName"`
	AlarmType       string    `cbor:"AlarmType"`
	Timestamp       time.Time `cbor:"Timestamp"`
	HistoryItemType string    `cbor:"HistoryItemType"`
	HistorySummary  string    `cbor:"HistorySummary"`
	HistoryData     string    `cbor:"HistoryData"`
}

// DescribeAlarmHistoryRequest is the request for DescribeAlarmHistory.
type DescribeAlarmHistoryRequest struct {
	AlarmContributorID string        `json:"AlarmContributorId,omitempty"`
	AlarmName          string        `json:"AlarmName,omitempty"`
	AlarmTypes         []string      `json:"AlarmTypes,omitempty"`
	HistoryItemType    string        `json:"HistoryItemType,omitempty"`
	StartDate          jsonTimestamp `json:"StartDate,omitzero"`
	EndDate            jsonTimestamp `json:"EndDate,omitzero"`
	MaxRecords         *int32        `json:"MaxRecords,omitempty"`
	NextToken          string        `json:"NextToken,omitempty"`
	ScanBy             string        `json:"ScanBy,omitempty"`
}

// DescribeAlarmHistoryCBORRequest is the CBOR request for DescribeAlarmHistory.
type DescribeAlarmHistoryCBORRequest struct {
	AlarmContributorID string    `cbor:"AlarmContributorId,omitempty"`
	AlarmName          string    `cbor:"AlarmName,omitempty"`
	AlarmTypes         []string  `cbor:"AlarmTypes,omitempty"`
	HistoryItemType    string    `cbor:"HistoryItemType,omitempty"`
	StartDate          time.Time `cbor:"StartDate"`
	EndDate            time.Time `cbor:"EndDate"`
	MaxRecords         *int32    `cbor:"MaxRecords,omitempty"`
	NextToken          string    `cbor:"NextToken,omitempty"`
	ScanBy             string    `cbor:"ScanBy,omitempty"`
}

// DescribeAlarmHistoryResult is the storage result for DescribeAlarmHistory.
type DescribeAlarmHistoryResult struct {
	AlarmHistoryItems []AlarmHistoryItem
	NextToken         string
}

// DescribeAlarmHistoryResponse is the JSON response for DescribeAlarmHistory.
type DescribeAlarmHistoryResponse struct {
	AlarmHistoryItems []AlarmHistoryItemJSON `json:"AlarmHistoryItems"`
	NextToken         string                 `json:"NextToken,omitempty"`
}

// AlarmHistoryItemJSON is an alarm history item on the JSON wire.
type AlarmHistoryItemJSON struct {
	AlarmName       string        `json:"AlarmName"`
	AlarmType       string        `json:"AlarmType"`
	Timestamp       jsonTimestamp `json:"Timestamp"`
	HistoryItemType string        `json:"HistoryItemType"`
	HistorySummary  string        `json:"HistorySummary"`
	HistoryData     string        `json:"HistoryData"`
}

// DescribeAlarmHistoryCBORResponse is the CBOR response for DescribeAlarmHistory.
type DescribeAlarmHistoryCBORResponse struct {
	AlarmHistoryItems []AlarmHistoryItem `cbor:"AlarmHistoryItems"`
	NextToken         string             `cbor:"NextToken,omitempty"`
}

// alarmConfigurationHistoryData is the HistoryData document of a
// ConfigurationUpdate item.
type alarmConfigurationHistoryData struct {
	Version      string              `json:"version"`
	Type         string              `json:"type"`
	CreatedAlarm *alarmHistoryConfig `json:"createdAlarm,omitempty"`
	UpdatedAlarm *alarmHistoryConfig `json:"updatedAlarm,omitempty"`
}

// alarmHistoryConfig is an alarm's configuration as AWS writes it in
// HistoryData, including its lower-case "okactions" key.
type alarmHistoryConfig struct {
	AlarmName                          string                  `json:"alarmName"`
	AlarmArn                           string                  `json:"alarmArn"`
	AlarmDescription                   string                  `json:"alarmDescription,omitempty"`
	AlarmConfigurationUpdatedTimestamp string                  `json:"alarmConfigurationUpdatedTimestamp"`
	Namespace                          string                  `json:"namespace,omitempty"`
	MetricName                         string                  `json:"metricName,omitempty"`
	Dimensions                         []alarmHistoryDimension `json:"dimensions"`
	Statistic                          string                  `json:"statistic,omitempty"`
	Period                             int32                   `json:"period,omitempty"`
	Metrics                            []MetricDataQuery       `json:"metrics,omitempty"`
	EvaluationPeriods                  int32                   `json:"evaluationPeriods"`
	Threshold                          float64                 `json:"threshold"`
	ComparisonOperator                 string                  `json:"comparisonOperator"`
	ActionsEnabled                     bool                    `json:"actionsEnabled"`
	AlarmActions                       []string                `json:"alarmActions"`
	OKActions                          []string                `json:"okactions"`
	ExtendedStatistic                  string                  `json:"extendedStatistic,omitempty"`
	Unit                               string                  `json:"unit,omitempty"`
	DatapointsToAlarm                  int32                   `json:"datapointsToAlarm,omitempty"`
	TreatMissingData                   string                  `json:"treatMissingData,omitempty"`
	InsufficientDataActions            []string                `json:"insufficientDataActions,omitempty"`
	EvaluateLowSampleCountPercentile   string                  `json:"evaluateLowSampleCountPercentile,omitempty"`
}

type alarmHistoryDimension struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

func newAlarmHistoryConfig(alarm *Alarm) alarmHistoryConfig {
	dimensions := make([]alarmHistoryDimension, 0, len(alarm.Dimensions))
	for _, d := range alarm.Dimensions {
		dimensions = append(dimensions, alarmHistoryDimension(d))
	}

	return alarmHistoryConfig{
		AlarmName:                          alarm.AlarmName,
		AlarmArn:                           alarm.AlarmARN,
		AlarmDescription:                   alarm.AlarmDescription,
		AlarmConfigurationUpdatedTimestamp: alarm.CreatedAt.Format(alarmHistoryTimestampLayout),
		Namespace:                          alarm.Namespace,
		MetricName:                         alarm.MetricName,
		Dimensions:                         dimensions,
		Statistic:                          alarm.Statistic,
		Period:                             alarm.Period,
		EvaluationPeriods:                  alarm.EvaluationPeriods,
		Threshold:                          alarm.Threshold,
		ComparisonOperator:                 alarm.ComparisonOperator,
		ActionsEnabled:                     alarm.ActionsEnabled,
		AlarmActions:                       append([]string{}, alarm.AlarmActions...),
		OKActions:                          append([]string{}, alarm.OKActions...),
		ExtendedStatistic:                  alarm.ExtendedStatistic,
		Unit:                               alarm.Unit,
		DatapointsToAlarm:                  alarm.DatapointsToAlarm,
		TreatMissingData:                   alarm.TreatMissingData,
		InsufficientDataActions:            alarm.InsufficientDataActions,
		EvaluateLowSampleCountPercentile:   alarm.EvaluateLowSampleCountPercentile,
		Metrics:                            alarm.Metrics,
	}
}

// alarmStateHistoryData is the HistoryData document of a StateUpdate item.
type alarmStateHistoryData struct {
	Version  string            `json:"version"`
	OldState alarmHistoryState `json:"oldState"`
	NewState alarmHistoryState `json:"newState"`
}

type alarmHistoryState struct {
	StateValue      string          `json:"stateValue"`
	StateReason     string          `json:"stateReason"`
	StateReasonData json.RawMessage `json:"stateReasonData,omitempty"`
}

// alarmReasonData is the StateReasonData of a state that evaluation gave.
type alarmReasonData struct {
	Version          string    `json:"version"`
	QueryDate        string    `json:"queryDate"`
	StartDate        string    `json:"startDate,omitempty"`
	Statistic        string    `json:"statistic,omitempty"`
	Period           int64     `json:"period"`
	RecentDatapoints []float64 `json:"recentDatapoints"`
	Threshold        float64   `json:"threshold"`
}

// alarmActionHistoryData is the HistoryData of an action of an alarm.
type alarmActionHistoryData struct {
	Version              string `json:"version"`
	ActionState          string `json:"actionState"` // Succeeded or Failed
	StateUpdateTimestamp int64  `json:"stateUpdateTimestamp"`
	NotificationResource string `json:"notificationResource"`
	PublishedMessage     string `json:"publishedMessage"`
	Error                string `json:"error,omitempty"`
}
