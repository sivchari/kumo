// Package cloudwatchlogs provides CloudWatch Logs service emulation for kumo.
package cloudwatchlogs

import "github.com/sivchari/kumo/internal/service"

// LogGroup represents a log group in CloudWatch Logs.
type LogGroup struct {
	LogGroupName      string
	LogGroupARN       string
	CreationTime      int64
	RetentionInDays   *int32
	MetricFilterCount int32
	StoredBytes       int64
	KmsKeyID          string
	DataProtection    string
	LogGroupClass     string
	Tags              map[string]string
}

// LogStream represents a log stream in CloudWatch Logs.
type LogStream struct {
	LogStreamName       string
	CreationTime        int64
	FirstEventTimestamp *int64
	LastEventTimestamp  *int64
	LastIngestionTime   *int64
	UploadSequenceToken string
	LogStreamARN        string
}

// LogEvent represents a log event in CloudWatch Logs.
type LogEvent struct {
	Timestamp     int64
	Message       string
	IngestionTime int64
}

// OutputLogEvent represents a log event in get/filter responses.
type OutputLogEvent struct {
	Timestamp     int64  `json:"timestamp"`
	Message       string `json:"message"`
	IngestionTime int64  `json:"ingestionTime"`
}

// CreateLogGroupRequest is the request for CreateLogGroup.
type CreateLogGroupRequest struct {
	LogGroupName  string            `json:"logGroupName"`
	KmsKeyID      string            `json:"kmsKeyId,omitempty"`
	Tags          map[string]string `json:"tags,omitempty"`
	LogGroupClass string            `json:"logGroupClass,omitempty"`
}

// ListTagsLogGroupRequest is the request for ListTagsLogGroup.
type ListTagsLogGroupRequest struct {
	LogGroupName string `json:"logGroupName"`
}

// ListTagsForResourceRequest is the request for ListTagsForResource.
type ListTagsForResourceRequest struct {
	ResourceARN string `json:"resourceArn"`
}

// TagsResponse is the response for tag listing.
type TagsResponse struct {
	Tags map[string]string `json:"tags"`
}

// TagLogGroupRequest is the request for TagLogGroup.
type TagLogGroupRequest struct {
	LogGroupName string            `json:"logGroupName"`
	Tags         map[string]string `json:"tags"`
}

// TagResourceRequest is the request for TagResource.
type TagResourceRequest struct {
	ResourceARN string            `json:"resourceArn"`
	Tags        map[string]string `json:"tags"`
}

// UntagLogGroupRequest is the request for UntagLogGroup.
type UntagLogGroupRequest struct {
	LogGroupName string   `json:"logGroupName"`
	Tags         []string `json:"tags"`
}

// UntagResourceRequest is the request for UntagResource.
type UntagResourceRequest struct {
	ResourceARN string   `json:"resourceArn"`
	TagKeys     []string `json:"tagKeys"`
}

// DeleteLogGroupRequest is the request for DeleteLogGroup.
type DeleteLogGroupRequest struct {
	LogGroupName string `json:"logGroupName"`
}

// PutRetentionPolicyRequest is the request for PutRetentionPolicy.
type PutRetentionPolicyRequest struct {
	LogGroupName    string `json:"logGroupName"`
	RetentionInDays int32  `json:"retentionInDays"`
}

// DeleteRetentionPolicyRequest is the request for DeleteRetentionPolicy.
type DeleteRetentionPolicyRequest struct {
	LogGroupName string `json:"logGroupName"`
}

// CreateLogStreamRequest is the request for CreateLogStream.
type CreateLogStreamRequest struct {
	LogGroupName  string `json:"logGroupName"`
	LogStreamName string `json:"logStreamName"`
}

// DeleteLogStreamRequest is the request for DeleteLogStream.
type DeleteLogStreamRequest struct {
	LogGroupName  string `json:"logGroupName"`
	LogStreamName string `json:"logStreamName"`
}

// InputLogEvent represents a log event in put requests.
type InputLogEvent struct {
	Timestamp int64  `json:"timestamp"`
	Message   string `json:"message"`
}

// PutLogEventsRequest is the request for PutLogEvents.
type PutLogEventsRequest struct {
	LogGroupName  string          `json:"logGroupName"`
	LogStreamName string          `json:"logStreamName"`
	LogEvents     []InputLogEvent `json:"logEvents"`
	SequenceToken string          `json:"sequenceToken,omitempty"`
}

// PutLogEventsResponse is the response for PutLogEvents.
type PutLogEventsResponse struct {
	NextSequenceToken     string                 `json:"nextSequenceToken,omitempty"`
	RejectedLogEventsInfo *RejectedLogEventsInfo `json:"rejectedLogEventsInfo,omitempty"`
	RejectedEntityInfo    *RejectedEntityInfo    `json:"rejectedEntityInfo,omitempty"`

	// ingestion is what the filters of the log group are to be given.
	ingestion ingestion
}

// MetricFilter is a metric filter of a log group, as requests put it and
// responses describe it. A stored one is replaced, never changed.
type MetricFilter struct {
	FilterName                string                 `json:"filterName"`
	LogGroupName              string                 `json:"logGroupName"`
	FilterPattern             *string                `json:"filterPattern"`
	MetricTransformations     []MetricTransformation `json:"metricTransformations"`
	ApplyOnTransformedLogs    bool                   `json:"applyOnTransformedLogs,omitempty"`
	EmitSystemFieldDimensions []string               `json:"emitSystemFieldDimensions,omitempty"`
	FieldSelectionCriteria    string                 `json:"fieldSelectionCriteria,omitempty"`
	CreationTime              int64                  `json:"creationTime,omitempty"`
}

// MetricTransformation says what metric the events a metric filter selects
// publish.
type MetricTransformation struct {
	MetricName      string            `json:"metricName"`
	MetricNamespace string            `json:"metricNamespace"`
	MetricValue     string            `json:"metricValue"`
	DefaultValue    *float64          `json:"defaultValue,omitempty"`
	Dimensions      map[string]string `json:"dimensions,omitempty"`
	Unit            string            `json:"unit,omitempty"`
}

// DescribeMetricFiltersRequest is the request for DescribeMetricFilters.
type DescribeMetricFiltersRequest struct {
	LogGroupName     string `json:"logGroupName,omitempty"`
	FilterNamePrefix string `json:"filterNamePrefix,omitempty"`
	MetricName       string `json:"metricName,omitempty"`
	MetricNamespace  string `json:"metricNamespace,omitempty"`
	NextToken        string `json:"nextToken,omitempty"`
	Limit            *int32 `json:"limit,omitempty"`
}

// DescribeMetricFiltersResponse is the response for DescribeMetricFilters.
type DescribeMetricFiltersResponse struct {
	MetricFilters []*MetricFilter `json:"metricFilters"`
	NextToken     string          `json:"nextToken,omitempty"`
}

// DeleteFilterRequest is the request for DeleteMetricFilter and
// DeleteSubscriptionFilter.
type DeleteFilterRequest struct {
	LogGroupName string `json:"logGroupName"`
	FilterName   string `json:"filterName"`
}

// TestMetricFilterRequest is the request for TestMetricFilter.
type TestMetricFilterRequest struct {
	FilterPattern    *string  `json:"filterPattern"`
	LogEventMessages []string `json:"logEventMessages"`
}

// TestMetricFilterResponse is the response for TestMetricFilter.
type TestMetricFilterResponse struct {
	Matches []MetricFilterMatch `json:"matches"`
}

// MetricFilterMatch is a message TestMetricFilter selects, and what the pattern
// reads in it.
type MetricFilterMatch struct {
	// EventNumber is the 1-based position of the message in the request.
	EventNumber     int               `json:"eventNumber"`
	EventMessage    string            `json:"eventMessage"`
	ExtractedValues map[string]string `json:"extractedValues"`
}

// SubscriptionFilter is a subscription filter of a log group, as requests put it
// and responses describe it. A stored one is replaced, never changed.
type SubscriptionFilter struct {
	FilterName             string   `json:"filterName"`
	LogGroupName           string   `json:"logGroupName"`
	FilterPattern          *string  `json:"filterPattern"`
	DestinationARN         string   `json:"destinationArn"`
	RoleARN                string   `json:"roleArn,omitempty"`
	Distribution           string   `json:"distribution,omitempty"`
	ApplyOnTransformedLogs bool     `json:"applyOnTransformedLogs,omitempty"`
	EmitSystemFields       []string `json:"emitSystemFields,omitempty"`
	FieldSelectionCriteria string   `json:"fieldSelectionCriteria,omitempty"`
	CreationTime           int64    `json:"creationTime,omitempty"`
}

// DescribeSubscriptionFiltersRequest is the request for
// DescribeSubscriptionFilters.
type DescribeSubscriptionFiltersRequest struct {
	LogGroupName     string `json:"logGroupName"`
	FilterNamePrefix string `json:"filterNamePrefix,omitempty"`
	NextToken        string `json:"nextToken,omitempty"`
	Limit            *int32 `json:"limit,omitempty"`
}

// DescribeSubscriptionFiltersResponse is the response for
// DescribeSubscriptionFilters.
type DescribeSubscriptionFiltersResponse struct {
	SubscriptionFilters []*SubscriptionFilter `json:"subscriptionFilters"`
	NextToken           string                `json:"nextToken,omitempty"`
}

// RejectedLogEventsInfo contains info about rejected log events.
type RejectedLogEventsInfo struct {
	// The indexes are pointers as 0 is an index too.
	TooNewLogEventStartIndex *int32 `json:"tooNewLogEventStartIndex,omitempty"`
	TooOldLogEventEndIndex   *int32 `json:"tooOldLogEventEndIndex,omitempty"`
	ExpiredLogEventEndIndex  *int32 `json:"expiredLogEventEndIndex,omitempty"`
}

// RejectedEntityInfo contains info about rejected entity.
type RejectedEntityInfo struct {
	ErrorType string `json:"errorType,omitempty"`
}

// GetLogEventsRequest is the request for GetLogEvents.
type GetLogEventsRequest struct {
	LogGroupName       string `json:"logGroupName"`
	LogGroupIdentifier string `json:"logGroupIdentifier,omitempty"`
	LogStreamName      string `json:"logStreamName"`
	StartTime          *int64 `json:"startTime,omitempty"`
	EndTime            *int64 `json:"endTime,omitempty"`
	NextToken          string `json:"nextToken,omitempty"`
	Limit              *int32 `json:"limit,omitempty"`
	StartFromHead      *bool  `json:"startFromHead,omitempty"`
	Unmask             bool   `json:"unmask,omitempty"`
}

// GetLogEventsResponse is the response for GetLogEvents.
type GetLogEventsResponse struct {
	Events            []OutputLogEvent `json:"events"`
	NextForwardToken  string           `json:"nextForwardToken,omitempty"`
	NextBackwardToken string           `json:"nextBackwardToken,omitempty"`
}

// FilterLogEventsRequest is the request for FilterLogEvents.
type FilterLogEventsRequest struct {
	LogGroupName        string   `json:"logGroupName,omitempty"`
	LogGroupIdentifier  string   `json:"logGroupIdentifier,omitempty"`
	LogStreamNames      []string `json:"logStreamNames,omitempty"`
	LogStreamNamePrefix string   `json:"logStreamNamePrefix,omitempty"`
	StartTime           *int64   `json:"startTime,omitempty"`
	EndTime             *int64   `json:"endTime,omitempty"`
	FilterPattern       string   `json:"filterPattern,omitempty"`
	NextToken           string   `json:"nextToken,omitempty"`
	Limit               *int32   `json:"limit,omitempty"`
	Unmask              bool     `json:"unmask,omitempty"`
	StartFromHead       *bool    `json:"startFromHead,omitempty"`
}

// FilteredLogEvent represents a filtered log event.
type FilteredLogEvent struct {
	LogStreamName string `json:"logStreamName"`
	Timestamp     int64  `json:"timestamp"`
	Message       string `json:"message"`
	IngestionTime int64  `json:"ingestionTime"`
	EventID       string `json:"eventId"`
}

// SearchedLogStream represents a searched log stream.
type SearchedLogStream struct {
	LogStreamName      string `json:"logStreamName"`
	SearchedCompletely bool   `json:"searchedCompletely"`
}

// FilterLogEventsResponse is the response for FilterLogEvents.
type FilterLogEventsResponse struct {
	Events             []FilteredLogEvent  `json:"events"`
	SearchedLogStreams []SearchedLogStream `json:"searchedLogStreams"`
	NextToken          string              `json:"nextToken,omitempty"`
}

// DescribeLogGroupsRequest is the request for DescribeLogGroups.
type DescribeLogGroupsRequest struct {
	AccountIdentifiers    []string `json:"accountIdentifiers,omitempty"`
	LogGroupNamePrefix    string   `json:"logGroupNamePrefix,omitempty"`
	LogGroupNamePattern   string   `json:"logGroupNamePattern,omitempty"`
	NextToken             string   `json:"nextToken,omitempty"`
	Limit                 *int32   `json:"limit,omitempty"`
	IncludeLinkedAccounts bool     `json:"includeLinkedAccounts,omitempty"`
	LogGroupClass         string   `json:"logGroupClass,omitempty"`
	LogGroupIdentifiers   []string `json:"logGroupIdentifiers,omitempty"`
}

// LogGroupResponse represents a log group in API responses.
type LogGroupResponse struct {
	LogGroupName         string   `json:"logGroupName"`
	LogGroupARN          string   `json:"arn"`
	CreationTime         int64    `json:"creationTime"`
	RetentionInDays      *int32   `json:"retentionInDays,omitempty"`
	MetricFilterCount    *int32   `json:"metricFilterCount,omitempty"`
	StoredBytes          *int64   `json:"storedBytes,omitempty"`
	KmsKeyID             string   `json:"kmsKeyId,omitempty"`
	DataProtectionStatus string   `json:"dataProtectionStatus,omitempty"`
	InheritedProperties  []string `json:"inheritedProperties,omitempty"`
	LogGroupClass        string   `json:"logGroupClass,omitempty"`
	LogGroupArn          string   `json:"logGroupArn,omitempty"`
}

// DescribeLogGroupsResponse is the response for DescribeLogGroups.
type DescribeLogGroupsResponse struct {
	LogGroups []LogGroupResponse `json:"logGroups"`
	NextToken string             `json:"nextToken,omitempty"`
}

// DescribeLogStreamsRequest is the request for DescribeLogStreams.
type DescribeLogStreamsRequest struct {
	LogGroupName        string `json:"logGroupName,omitempty"`
	LogGroupIdentifier  string `json:"logGroupIdentifier,omitempty"`
	LogStreamNamePrefix string `json:"logStreamNamePrefix,omitempty"`
	OrderBy             string `json:"orderBy,omitempty"`
	Descending          *bool  `json:"descending,omitempty"`
	NextToken           string `json:"nextToken,omitempty"`
	Limit               *int32 `json:"limit,omitempty"`
}

// LogStreamResponse represents a log stream in API responses.
type LogStreamResponse struct {
	LogStreamName       string `json:"logStreamName"`
	CreationTime        int64  `json:"creationTime"`
	FirstEventTimestamp *int64 `json:"firstEventTimestamp,omitempty"`
	LastEventTimestamp  *int64 `json:"lastEventTimestamp,omitempty"`
	LastIngestionTime   *int64 `json:"lastIngestionTime,omitempty"`
	UploadSequenceToken string `json:"uploadSequenceToken,omitempty"`
	Arn                 string `json:"arn,omitempty"`
	StoredBytes         int64  `json:"storedBytes"`
}

// DescribeLogStreamsResponse is the response for DescribeLogStreams.
type DescribeLogStreamsResponse struct {
	LogStreams []LogStreamResponse `json:"logStreams"`
	NextToken  string              `json:"nextToken,omitempty"`
}

// ErrorResponse represents a CloudWatch Logs error response.
type ErrorResponse struct {
	Type    string `json:"__type"`
	Message string `json:"message"`
}

// LogsError represents a CloudWatch Logs error.
type LogsError = service.CodedError
