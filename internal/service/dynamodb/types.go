// Package dynamodb provides DynamoDB service emulation for kumo.
package dynamodb

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/sivchari/kumo/internal/service"
)

// ReturnValues constants for DynamoDB operations.
const (
	ReturnValuesNone       = "NONE"
	ReturnValuesAllOld     = "ALL_OLD"
	ReturnValuesAllNew     = "ALL_NEW"
	ReturnValuesUpdatedOld = "UPDATED_OLD"
	ReturnValuesUpdatedNew = "UPDATED_NEW"
)

// ReturnValuesOnConditionCheckFailure constants for DynamoDB write operations.
const (
	ReturnValuesOnConditionCheckFailureAllOld = "ALL_OLD"
	ReturnValuesOnConditionCheckFailureNone   = "NONE"
)

// Error code constants.
const (
	ErrCodeConditionalCheckFailed = "ConditionalCheckFailedException"
)

// AttributeValue represents a DynamoDB attribute value.
// Custom MarshalJSON/UnmarshalJSON handle serialization to preserve empty
// collections (e.g. "L": [], "SS": []) and omit nil fields.
type AttributeValue struct {
	S    *string
	N    *string
	B    []byte
	SS   []string
	NS   []string
	BS   [][]byte
	M    map[string]*AttributeValue
	L    []*AttributeValue
	NULL *bool
	BOOL *bool

	// What UnmarshalJSON saw where it set none of the above: an object without
	// a datatype, or a JSON null. Both are false in a value that was never sent.
	sentUntyped bool
	sentNull    bool
}

// MarshalJSON serializes AttributeValue, preserving empty slices/maps.
//
//nolint:gocritic // hugeParam: value receiver is required so json.Marshal works on map[string]AttributeValue (Item type).
func (av AttributeValue) MarshalJSON() ([]byte, error) {
	m := make(map[string]any)

	if av.S != nil {
		m["S"] = av.S
	}

	if av.N != nil {
		m["N"] = av.N
	}

	if av.B != nil {
		m["B"] = av.B
	}

	if av.SS != nil {
		m["SS"] = av.SS
	}

	if av.NS != nil {
		m["NS"] = av.NS
	}

	if av.BS != nil {
		m["BS"] = av.BS
	}

	if av.M != nil {
		m["M"] = av.M
	}

	if av.L != nil {
		m["L"] = av.L
	}

	if av.NULL != nil {
		m["NULL"] = av.NULL
	}

	if av.BOOL != nil {
		m["BOOL"] = av.BOOL
	}

	data, err := json.Marshal(m)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal attribute value: %w", err)
	}

	return data, nil
}

// UnmarshalJSON deserializes AttributeValue.
func (av *AttributeValue) UnmarshalJSON(data []byte) error {
	var raw struct {
		S    *string                    `json:"S"`
		N    *string                    `json:"N"`
		B    []byte                     `json:"B"`
		SS   []string                   `json:"SS"`
		NS   []string                   `json:"NS"`
		BS   [][]byte                   `json:"BS"`
		M    map[string]*AttributeValue `json:"M"`
		L    []*AttributeValue          `json:"L"`
		NULL *bool                      `json:"NULL"`
		BOOL *bool                      `json:"BOOL"`
	}

	// The tags above would also match another letter case.
	read, err := exactDescriptors(data)
	if err != nil {
		return err
	}

	if err := json.Unmarshal(read, &raw); err != nil {
		return err //nolint:wrapcheck // internal deserialization
	}

	if err := validateNumbers(raw.N, raw.NS); err != nil {
		return err
	}

	canonicalizeNumbers(raw.N, raw.NS)

	av.S = raw.S
	av.N = raw.N
	av.B = raw.B
	av.SS = raw.SS
	av.NS = uniqueNumbers(raw.NS)
	av.BS = raw.BS
	av.M = raw.M
	av.L = raw.L
	av.NULL = raw.NULL
	av.BOOL = raw.BOOL
	av.sentNull = string(data) == "null"
	av.sentUntyped = !av.sentNull && av.statedTypes() == 0

	return nil
}

// statedTypes returns how many datatypes av states.
func (av *AttributeValue) statedTypes() int {
	stated := 0

	for _, present := range [...]bool{
		av.S != nil, av.N != nil, av.B != nil, av.SS != nil, av.NS != nil,
		av.BS != nil, av.M != nil, av.L != nil, av.NULL != nil, av.BOOL != nil,
	} {
		if present {
			stated++
		}
	}

	return stated
}

// validateNumbers rejects the first of a number attribute's values that
// DynamoDB cannot store, so no out-of-range number ever enters a request.
func validateNumbers(n *string, ns []string) error {
	if n != nil {
		if err := validateNumber(*n); err != nil {
			return err
		}
	}

	for _, v := range ns {
		if err := validateNumber(v); err != nil {
			return err
		}
	}

	return nil
}

// canonicalizeNumbers rewrites a number attribute's values in place to the
// spelling DynamoDB returns them in.
func canonicalizeNumbers(n *string, ns []string) {
	if n != nil {
		*n = canonicalNumber(*n)
	}

	for i := range ns {
		ns[i] = canonicalNumber(ns[i])
	}
}

// KeySchemaElement represents a key schema element.
type KeySchemaElement struct {
	AttributeName string `json:"AttributeName"`
	KeyType       string `json:"KeyType"` // HASH or RANGE
}

// AttributeDefinition represents an attribute definition.
type AttributeDefinition struct {
	AttributeName string `json:"AttributeName"`
	AttributeType string `json:"AttributeType"` // S, N, or B
}

// ProvisionedThroughput represents provisioned throughput settings.
type ProvisionedThroughput struct {
	ReadCapacityUnits  int64 `json:"ReadCapacityUnits"`
	WriteCapacityUnits int64 `json:"WriteCapacityUnits"`
}

// ProvisionedThroughputDescription represents provisioned throughput description.
type ProvisionedThroughputDescription struct {
	ReadCapacityUnits      int64  `json:"ReadCapacityUnits"`
	WriteCapacityUnits     int64  `json:"WriteCapacityUnits"`
	LastIncreaseDateTime   *int64 `json:"LastIncreaseDateTime,omitempty"`
	LastDecreaseDateTime   *int64 `json:"LastDecreaseDateTime,omitempty"`
	NumberOfDecreasesToday int64  `json:"NumberOfDecreasesToday"`
}

// Projection represents a GSI projection.
type Projection struct {
	ProjectionType   string   `json:"ProjectionType"`
	NonKeyAttributes []string `json:"NonKeyAttributes,omitempty"`
}

// GlobalSecondaryIndex represents a GSI definition in CreateTable requests.
type GlobalSecondaryIndex struct {
	IndexName             string                 `json:"IndexName"`
	KeySchema             []KeySchemaElement     `json:"KeySchema"`
	Projection            Projection             `json:"Projection"`
	ProvisionedThroughput *ProvisionedThroughput `json:"ProvisionedThroughput,omitempty"`
}

// LocalSecondaryIndex represents an LSI definition in CreateTable requests.
type LocalSecondaryIndex struct {
	IndexName  string             `json:"IndexName"`
	KeySchema  []KeySchemaElement `json:"KeySchema"`
	Projection Projection         `json:"Projection"`
}

// LocalSecondaryIndexDescription represents an LSI in DescribeTable responses.
type LocalSecondaryIndexDescription struct {
	IndexName      string             `json:"IndexName"`
	KeySchema      []KeySchemaElement `json:"KeySchema"`
	Projection     Projection         `json:"Projection"`
	IndexArn       string             `json:"IndexArn"`
	ItemCount      int64              `json:"ItemCount"`
	IndexSizeBytes int64              `json:"IndexSizeBytes"`
}

// GlobalSecondaryIndexDescription represents a GSI in DescribeTable responses.
type GlobalSecondaryIndexDescription struct {
	IndexName             string                            `json:"IndexName"`
	KeySchema             []KeySchemaElement                `json:"KeySchema"`
	Projection            Projection                        `json:"Projection"`
	IndexStatus           string                            `json:"IndexStatus"`
	IndexArn              string                            `json:"IndexArn"`
	ItemCount             int64                             `json:"ItemCount"`
	IndexSizeBytes        int64                             `json:"IndexSizeBytes"`
	ProvisionedThroughput *ProvisionedThroughputDescription `json:"ProvisionedThroughput,omitempty"`
	WarmThroughput        *WarmThroughputDescription        `json:"WarmThroughput,omitempty"`
}

// Table represents a DynamoDB table.
type Table struct {
	Name string
	// TableID is the stable identifier DescribeTable and backups report. Tables
	// persisted before it existed carry none until a backup assigns one.
	TableID                string
	KeySchema              []KeySchemaElement
	AttributeDefinitions   []AttributeDefinition
	ProvisionedThroughput  *ProvisionedThroughput
	GlobalSecondaryIndexes []GlobalSecondaryIndex
	LocalSecondaryIndexes  []LocalSecondaryIndex
	CreationDateTime       time.Time
	TableStatus            string
	ItemCount              int64
	TableSizeBytes         int64
	TableARN               string
	BillingMode            string
	DeletionProtection     bool
	TTLAttributeName       string
	TTLEnabled             bool
	StreamEnabled          bool
	StreamViewType         string
	LatestStreamArn        string
	TableClass             string
	TableClassUpdatedAt    time.Time
	WarmThroughput         *WarmThroughput
	// Restore is set on a table created by RestoreTableFromBackup.
	Restore *TableRestore
	// PITR holds the point in time recovery settings; nil while disabled.
	PITR *PointInTimeRecovery
}

// PointInTimeRecovery records when point in time recovery was enabled on a
// table and how far back it reaches.
type PointInTimeRecovery struct {
	EnabledAt  time.Time
	PeriodDays int
}

// WarmThroughput carries warm throughput settings in CreateTable requests.
type WarmThroughput struct {
	ReadUnitsPerSecond  int64 `json:"ReadUnitsPerSecond,omitempty"`
	WriteUnitsPerSecond int64 `json:"WriteUnitsPerSecond,omitempty"`
}

// WarmThroughputDescription represents warm throughput in table and GSI
// descriptions. The AWS provider v6 polls DescribeTable until this field
// reports an ACTIVE status, so it must always be present.
type WarmThroughputDescription struct {
	ReadUnitsPerSecond  int64  `json:"ReadUnitsPerSecond"`
	WriteUnitsPerSecond int64  `json:"WriteUnitsPerSecond"`
	Status              string `json:"Status"`
}

// Warm throughput values AWS reports for new tables.
const (
	defaultWarmThroughputReadUnits  = 12000
	defaultWarmThroughputWriteUnits = 4000
)

// statusActive is the ACTIVE status reported for tables, GSIs, and warm
// throughput.
const statusActive = "ACTIVE"

// StreamSpecification represents DynamoDB stream settings.
type StreamSpecification struct {
	StreamEnabled  bool   `json:"StreamEnabled"`
	StreamViewType string `json:"StreamViewType,omitempty"`
}

// TableDescription represents a table description in responses.
type TableDescription struct {
	TableName                 string                            `json:"TableName"`
	TableStatus               string                            `json:"TableStatus"`
	TableARN                  string                            `json:"TableArn"`
	TableID                   string                            `json:"TableId,omitempty"`
	CreationDateTime          float64                           `json:"CreationDateTime"`
	KeySchema                 []KeySchemaElement                `json:"KeySchema"`
	AttributeDefinitions      []AttributeDefinition             `json:"AttributeDefinitions"`
	ProvisionedThroughput     *ProvisionedThroughputDescription `json:"ProvisionedThroughput,omitempty"`
	GlobalSecondaryIndexes    []GlobalSecondaryIndexDescription `json:"GlobalSecondaryIndexes,omitempty"`
	LocalSecondaryIndexes     []LocalSecondaryIndexDescription  `json:"LocalSecondaryIndexes,omitempty"`
	ItemCount                 int64                             `json:"ItemCount"`
	TableSizeBytes            int64                             `json:"TableSizeBytes"`
	BillingModeSummary        *BillingModeSummary               `json:"BillingModeSummary,omitempty"`
	StreamSpecification       *StreamSpecification              `json:"StreamSpecification,omitempty"`
	LatestStreamArn           string                            `json:"LatestStreamArn,omitempty"`
	LatestStreamLabel         string                            `json:"LatestStreamLabel,omitempty"`
	DeletionProtectionEnabled bool                              `json:"DeletionProtectionEnabled"`
	TableClassSummary         *TableClassSummary                `json:"TableClassSummary,omitempty"`
	WarmThroughput            *WarmThroughputDescription        `json:"WarmThroughput,omitempty"`
	RestoreSummary            *RestoreSummary                   `json:"RestoreSummary,omitempty"`
}

// TableClassSummary represents the table class in responses.
type TableClassSummary struct {
	TableClass         string  `json:"TableClass"`
	LastUpdateDateTime float64 `json:"LastUpdateDateTime,omitempty"`
}

// BillingModeSummary represents billing mode summary.
type BillingModeSummary struct {
	BillingMode                       string `json:"BillingMode"`
	LastUpdateToPayPerRequestDateTime *int64 `json:"LastUpdateToPayPerRequestDateTime,omitempty"`
}

// Item represents a DynamoDB item.
type Item map[string]AttributeValue

// JSON Request/Response Types for AWS JSON 1.0 Protocol.

// CreateTableRequest is the request for CreateTable.
type CreateTableRequest struct {
	TableName                 string                 `json:"TableName"`
	KeySchema                 []KeySchemaElement     `json:"KeySchema"`
	AttributeDefinitions      []AttributeDefinition  `json:"AttributeDefinitions"`
	ProvisionedThroughput     *ProvisionedThroughput `json:"ProvisionedThroughput,omitempty"`
	GlobalSecondaryIndexes    []GlobalSecondaryIndex `json:"GlobalSecondaryIndexes,omitempty"`
	LocalSecondaryIndexes     []LocalSecondaryIndex  `json:"LocalSecondaryIndexes,omitempty"`
	BillingMode               string                 `json:"BillingMode,omitempty"`
	DeletionProtectionEnabled bool                   `json:"DeletionProtectionEnabled,omitempty"`
	StreamSpecification       *StreamSpecification   `json:"StreamSpecification,omitempty"`
	Tags                      []Tag                  `json:"Tags,omitempty"`
	TableClass                string                 `json:"TableClass,omitempty"`
	WarmThroughput            *WarmThroughput        `json:"WarmThroughput,omitempty"`
}

// CreateTableResponse is the response for CreateTable.
type CreateTableResponse struct {
	TableDescription TableDescription `json:"TableDescription"`
}

// DeleteTableRequest is the request for DeleteTable.
type DeleteTableRequest struct {
	TableName string `json:"TableName"`
}

// DeleteTableResponse is the response for DeleteTable.
type DeleteTableResponse struct {
	TableDescription TableDescription `json:"TableDescription"`
}

// ListTablesRequest is the request for ListTables.
type ListTablesRequest struct {
	ExclusiveStartTableName string `json:"ExclusiveStartTableName,omitempty"`
	Limit                   *int   `json:"Limit,omitempty"`
}

// ListTablesResponse is the response for ListTables.
type ListTablesResponse struct {
	TableNames             []string `json:"TableNames"`
	LastEvaluatedTableName string   `json:"LastEvaluatedTableName,omitempty"`
}

// DescribeTableRequest is the request for DescribeTable.
type DescribeTableRequest struct {
	TableName string `json:"TableName"`
}

// DescribeTableResponse is the response for DescribeTable.
type DescribeTableResponse struct {
	Table TableDescription `json:"Table"`
}

// PutItemRequest is the request for PutItem.
type PutItemRequest struct {
	TableName                           string                            `json:"TableName"`
	Item                                Item                              `json:"Item"`
	Expected                            map[string]ExpectedAttributeValue `json:"Expected,omitempty"`
	ConditionalOperator                 string                            `json:"ConditionalOperator,omitempty"`
	ConditionExpression                 string                            `json:"ConditionExpression,omitempty"`
	ExpressionAttributeNames            map[string]string                 `json:"ExpressionAttributeNames,omitempty"`
	ExpressionAttributeValues           map[string]AttributeValue         `json:"ExpressionAttributeValues,omitempty"`
	ReturnValues                        string                            `json:"ReturnValues,omitempty"`
	ReturnValuesOnConditionCheckFailure string                            `json:"ReturnValuesOnConditionCheckFailure,omitempty"`
}

// PutItemResponse is the response for PutItem.
type PutItemResponse struct {
	Attributes Item `json:"Attributes,omitempty"`
}

// GetItemRequest is the request for GetItem.
type GetItemRequest struct {
	TableName                string            `json:"TableName"`
	Key                      Item              `json:"Key"`
	ProjectionExpression     string            `json:"ProjectionExpression,omitempty"`
	AttributesToGet          []string          `json:"AttributesToGet,omitempty"`
	ExpressionAttributeNames map[string]string `json:"ExpressionAttributeNames,omitempty"`
	ConsistentRead           bool              `json:"ConsistentRead,omitempty"`
}

// GetItemResponse is the response for GetItem.
type GetItemResponse struct {
	Item Item `json:"Item,omitempty"`
}

// DeleteItemRequest is the request for DeleteItem.
type DeleteItemRequest struct {
	TableName                           string                            `json:"TableName"`
	Key                                 Item                              `json:"Key"`
	Expected                            map[string]ExpectedAttributeValue `json:"Expected,omitempty"`
	ConditionalOperator                 string                            `json:"ConditionalOperator,omitempty"`
	ConditionExpression                 string                            `json:"ConditionExpression,omitempty"`
	ExpressionAttributeNames            map[string]string                 `json:"ExpressionAttributeNames,omitempty"`
	ExpressionAttributeValues           map[string]AttributeValue         `json:"ExpressionAttributeValues,omitempty"`
	ReturnValues                        string                            `json:"ReturnValues,omitempty"`
	ReturnValuesOnConditionCheckFailure string                            `json:"ReturnValuesOnConditionCheckFailure,omitempty"`
}

// DeleteItemResponse is the response for DeleteItem.
type DeleteItemResponse struct {
	Attributes Item `json:"Attributes,omitempty"`
}

// AttributeValueUpdate represents a legacy AttributeUpdates entry.
type AttributeValueUpdate struct {
	Action string         `json:"Action"` // PUT, DELETE, ADD
	Value  AttributeValue `json:"Value"`
}

// UpdateItemRequest is the request for UpdateItem.
type UpdateItemRequest struct {
	TableName                           string                            `json:"TableName"`
	Key                                 Item                              `json:"Key"`
	UpdateExpression                    string                            `json:"UpdateExpression,omitempty"`
	ConditionExpression                 string                            `json:"ConditionExpression,omitempty"`
	ExpressionAttributeNames            map[string]string                 `json:"ExpressionAttributeNames,omitempty"`
	ExpressionAttributeValues           map[string]AttributeValue         `json:"ExpressionAttributeValues,omitempty"`
	AttributeUpdates                    map[string]AttributeValueUpdate   `json:"AttributeUpdates,omitempty"`
	Expected                            map[string]ExpectedAttributeValue `json:"Expected,omitempty"`
	ConditionalOperator                 string                            `json:"ConditionalOperator,omitempty"`
	ReturnValues                        string                            `json:"ReturnValues,omitempty"`
	ReturnValuesOnConditionCheckFailure string                            `json:"ReturnValuesOnConditionCheckFailure,omitempty"`
}

// UpdateItemResponse is the response for UpdateItem.
type UpdateItemResponse struct {
	Attributes Item `json:"Attributes,omitempty"`
}

// KeyCondition is a legacy condition of KeyConditions, QueryFilter or
// ScanFilter.
type KeyCondition struct {
	AttributeValueList []AttributeValue `json:"AttributeValueList"`
	ComparisonOperator string           `json:"ComparisonOperator"`
}

// ExpectedAttributeValue is a legacy condition of Expected: a comparison, or
// the older Value and Exists form.
type ExpectedAttributeValue struct {
	Value              *AttributeValue  `json:"Value,omitempty"`
	Exists             *bool            `json:"Exists,omitempty"`
	ComparisonOperator string           `json:"ComparisonOperator,omitempty"`
	AttributeValueList []AttributeValue `json:"AttributeValueList,omitempty"`
}

// QueryRequest is the request for Query.
type QueryRequest struct {
	TableName                 string                    `json:"TableName"`
	IndexName                 string                    `json:"IndexName,omitempty"`
	KeyConditionExpression    string                    `json:"KeyConditionExpression,omitempty"`
	KeyConditions             map[string]KeyCondition   `json:"KeyConditions,omitempty"`
	QueryFilter               map[string]KeyCondition   `json:"QueryFilter,omitempty"`
	ConditionalOperator       string                    `json:"ConditionalOperator,omitempty"`
	AttributesToGet           []string                  `json:"AttributesToGet,omitempty"`
	FilterExpression          string                    `json:"FilterExpression,omitempty"`
	ProjectionExpression      string                    `json:"ProjectionExpression,omitempty"`
	ExpressionAttributeNames  map[string]string         `json:"ExpressionAttributeNames,omitempty"`
	ExpressionAttributeValues map[string]AttributeValue `json:"ExpressionAttributeValues,omitempty"`
	Limit                     *int                      `json:"Limit,omitempty"`
	ExclusiveStartKey         Item                      `json:"ExclusiveStartKey,omitempty"`
	ScanIndexForward          *bool                     `json:"ScanIndexForward,omitempty"`
	ConsistentRead            bool                      `json:"ConsistentRead,omitempty"`
	Select                    string                    `json:"Select,omitempty"`
}

// QueryResponse is the response for Query.
type QueryResponse struct {
	Items            []Item `json:"Items,omitzero"`
	Count            int    `json:"Count"`
	ScannedCount     int    `json:"ScannedCount"`
	LastEvaluatedKey Item   `json:"LastEvaluatedKey,omitempty"`
}

// ScanRequest is the request for Scan.
type ScanRequest struct {
	TableName                 string                    `json:"TableName"`
	IndexName                 string                    `json:"IndexName,omitempty"`
	ScanFilter                map[string]KeyCondition   `json:"ScanFilter,omitempty"`
	ConditionalOperator       string                    `json:"ConditionalOperator,omitempty"`
	AttributesToGet           []string                  `json:"AttributesToGet,omitempty"`
	FilterExpression          string                    `json:"FilterExpression,omitempty"`
	ProjectionExpression      string                    `json:"ProjectionExpression,omitempty"`
	ExpressionAttributeNames  map[string]string         `json:"ExpressionAttributeNames,omitempty"`
	ExpressionAttributeValues map[string]AttributeValue `json:"ExpressionAttributeValues,omitempty"`
	Limit                     *int                      `json:"Limit,omitempty"`
	ExclusiveStartKey         Item                      `json:"ExclusiveStartKey,omitempty"`
	ConsistentRead            bool                      `json:"ConsistentRead,omitempty"`
	Select                    string                    `json:"Select,omitempty"`
	Segment                   *int                      `json:"Segment,omitempty"`
	TotalSegments             *int                      `json:"TotalSegments,omitempty"`
}

// ScanResponse is the response for Scan.
type ScanResponse struct {
	Items            []Item `json:"Items,omitzero"`
	Count            int    `json:"Count"`
	ScannedCount     int    `json:"ScannedCount"`
	LastEvaluatedKey Item   `json:"LastEvaluatedKey,omitempty"`
}

// TimeToLiveSpecification represents a TTL specification for UpdateTimeToLive.
type TimeToLiveSpecification struct {
	AttributeName string `json:"AttributeName"`
	Enabled       bool   `json:"Enabled"`
}

// TimeToLiveDescription represents a TTL description in responses.
type TimeToLiveDescription struct {
	AttributeName    string `json:"AttributeName,omitempty"`
	TimeToLiveStatus string `json:"TimeToLiveStatus"`
}

// UpdateTimeToLiveRequest is the request for UpdateTimeToLive.
type UpdateTimeToLiveRequest struct {
	TableName               string                  `json:"TableName"`
	TimeToLiveSpecification TimeToLiveSpecification `json:"TimeToLiveSpecification"`
}

// UpdateTimeToLiveResponse is the response for UpdateTimeToLive.
type UpdateTimeToLiveResponse struct {
	TimeToLiveSpecification TimeToLiveSpecification `json:"TimeToLiveSpecification"`
}

// DescribeTimeToLiveRequest is the request for DescribeTimeToLive.
type DescribeTimeToLiveRequest struct {
	TableName string `json:"TableName"`
}

// DescribeTimeToLiveResponse is the response for DescribeTimeToLive.
type DescribeTimeToLiveResponse struct {
	TimeToLiveDescription TimeToLiveDescription `json:"TimeToLiveDescription"`
}

// DescribeLimitsResponse is the response for DescribeLimits.
type DescribeLimitsResponse struct {
	AccountMaxReadCapacityUnits  int64 `json:"AccountMaxReadCapacityUnits"`
	AccountMaxWriteCapacityUnits int64 `json:"AccountMaxWriteCapacityUnits"`
	TableMaxReadCapacityUnits    int64 `json:"TableMaxReadCapacityUnits"`
	TableMaxWriteCapacityUnits   int64 `json:"TableMaxWriteCapacityUnits"`
}

// TransactWriteItemsRequest is the request for TransactWriteItems.
type TransactWriteItemsRequest struct {
	TransactItems               []TransactWriteItem `json:"TransactItems"`
	ClientRequestToken          string              `json:"ClientRequestToken,omitempty"`
	ReturnConsumedCapacity      string              `json:"ReturnConsumedCapacity,omitempty"`
	ReturnItemCollectionMetrics string              `json:"ReturnItemCollectionMetrics,omitempty"`
}

// TransactWriteItem represents a single item in a TransactWriteItems request.
type TransactWriteItem struct {
	ConditionCheck *TransactConditionCheck `json:"ConditionCheck,omitempty"`
	Delete         *TransactDelete         `json:"Delete,omitempty"`
	Put            *TransactPut            `json:"Put,omitempty"`
	Update         *TransactUpdate         `json:"Update,omitempty"`
}

// TransactConditionCheck represents a ConditionCheck action in a transaction.
type TransactConditionCheck struct {
	TableName                           string                    `json:"TableName"`
	Key                                 Item                      `json:"Key"`
	ConditionExpression                 string                    `json:"ConditionExpression"`
	ExpressionAttributeNames            map[string]string         `json:"ExpressionAttributeNames,omitempty"`
	ExpressionAttributeValues           map[string]AttributeValue `json:"ExpressionAttributeValues,omitempty"`
	ReturnValuesOnConditionCheckFailure string                    `json:"ReturnValuesOnConditionCheckFailure,omitempty"`
}

// TransactDelete represents a Delete action in a transaction.
type TransactDelete struct {
	TableName                           string                    `json:"TableName"`
	Key                                 Item                      `json:"Key"`
	ConditionExpression                 string                    `json:"ConditionExpression,omitempty"`
	ExpressionAttributeNames            map[string]string         `json:"ExpressionAttributeNames,omitempty"`
	ExpressionAttributeValues           map[string]AttributeValue `json:"ExpressionAttributeValues,omitempty"`
	ReturnValuesOnConditionCheckFailure string                    `json:"ReturnValuesOnConditionCheckFailure,omitempty"`
}

// TransactPut represents a Put action in a transaction.
type TransactPut struct {
	TableName                           string                    `json:"TableName"`
	Item                                Item                      `json:"Item"`
	ConditionExpression                 string                    `json:"ConditionExpression,omitempty"`
	ExpressionAttributeNames            map[string]string         `json:"ExpressionAttributeNames,omitempty"`
	ExpressionAttributeValues           map[string]AttributeValue `json:"ExpressionAttributeValues,omitempty"`
	ReturnValuesOnConditionCheckFailure string                    `json:"ReturnValuesOnConditionCheckFailure,omitempty"`
}

// TransactUpdate represents an Update action in a transaction.
type TransactUpdate struct {
	TableName                           string                    `json:"TableName"`
	Key                                 Item                      `json:"Key"`
	UpdateExpression                    string                    `json:"UpdateExpression"`
	ConditionExpression                 string                    `json:"ConditionExpression,omitempty"`
	ExpressionAttributeNames            map[string]string         `json:"ExpressionAttributeNames,omitempty"`
	ExpressionAttributeValues           map[string]AttributeValue `json:"ExpressionAttributeValues,omitempty"`
	ReturnValuesOnConditionCheckFailure string                    `json:"ReturnValuesOnConditionCheckFailure,omitempty"`
}

// TransactWriteItemsResponse is the response for TransactWriteItems.
type TransactWriteItemsResponse struct {
	// Empty on success - DynamoDB returns minimal response.
}

// TransactGetItemsRequest is the request for TransactGetItems.
type TransactGetItemsRequest struct {
	TransactItems          []TransactGetItem `json:"TransactItems"`
	ReturnConsumedCapacity string            `json:"ReturnConsumedCapacity,omitempty"`
}

// TransactGetItem represents a single item in a TransactGetItems request.
type TransactGetItem struct {
	Get *TransactGet `json:"Get"`
}

// TransactGet represents a Get action in a transaction.
type TransactGet struct {
	TableName                string            `json:"TableName"`
	Key                      Item              `json:"Key"`
	ProjectionExpression     string            `json:"ProjectionExpression,omitempty"`
	ExpressionAttributeNames map[string]string `json:"ExpressionAttributeNames,omitempty"`
}

// TransactGetItemsResponse is the response for TransactGetItems.
type TransactGetItemsResponse struct {
	Responses []TransactGetItemResponse `json:"Responses"`
}

// TransactGetItemResponse wraps a single item in the TransactGetItems response.
type TransactGetItemResponse struct {
	Item Item `json:"Item,omitempty"`
}

// CancellationReason represents a reason for transaction cancellation.
type CancellationReason struct {
	Code    string `json:"Code"`
	Message string `json:"Message,omitempty"`
	// Item is the existing item, set for a failed condition when the action
	// requested ReturnValuesOnConditionCheckFailure ALL_OLD.
	Item Item `json:"Item,omitempty"`
}

// TransactionCanceledResponse represents the error response for canceled transactions.
type TransactionCanceledResponse struct {
	Type                string               `json:"__type"`
	Message             string               `json:"message"`
	CancellationReasons []CancellationReason `json:"CancellationReasons"`
}

// ConditionalCheckFailedResponse is the error response for a failed write
// condition. Item holds the existing item when the request set
// ReturnValuesOnConditionCheckFailure to ALL_OLD.
type ConditionalCheckFailedResponse struct {
	Type    string `json:"__type"`
	Message string `json:"message"`
	Item    Item   `json:"Item,omitempty"`
}

// BatchWriteItemRequest is the request for BatchWriteItem.
type BatchWriteItemRequest struct {
	RequestItems map[string][]WriteRequest `json:"RequestItems"`
}

// WriteRequest represents a single write request in a batch.
type WriteRequest struct {
	PutRequest    *BatchPutRequest    `json:"PutRequest,omitempty"`
	DeleteRequest *BatchDeleteRequest `json:"DeleteRequest,omitempty"`
}

// BatchPutRequest represents a put request in a batch write.
type BatchPutRequest struct {
	Item Item `json:"Item"`
}

// BatchDeleteRequest represents a delete request in a batch write.
type BatchDeleteRequest struct {
	Key Item `json:"Key"`
}

// BatchWriteItemResponse is the response for BatchWriteItem.
type BatchWriteItemResponse struct {
	UnprocessedItems map[string][]WriteRequest `json:"UnprocessedItems"`
}

// BatchGetItemRequest is the request for BatchGetItem.
type BatchGetItemRequest struct {
	RequestItems map[string]KeysAndAttributes `json:"RequestItems"`
}

// KeysAndAttributes represents keys and optional projection for batch get.
type KeysAndAttributes struct {
	Keys                     []Item            `json:"Keys"`
	ProjectionExpression     string            `json:"ProjectionExpression,omitempty"`
	AttributesToGet          []string          `json:"AttributesToGet,omitempty"`
	ExpressionAttributeNames map[string]string `json:"ExpressionAttributeNames,omitempty"`
	ConsistentRead           bool              `json:"ConsistentRead,omitempty"`
}

// BatchGetItemResponse is the response for BatchGetItem.
// DynamoDB always serializes both fields, even when empty.
type BatchGetItemResponse struct {
	Responses       map[string][]Item            `json:"Responses"`
	UnprocessedKeys map[string]KeysAndAttributes `json:"UnprocessedKeys"`
}

// ErrorResponse represents a DynamoDB error response in JSON format.
type ErrorResponse struct {
	Type    string `json:"__type"`
	Message string `json:"message"`
}

// TableError represents a DynamoDB table error.
type TableError = service.CodedError

// Tag represents a key-value tag for a DynamoDB resource.
type Tag struct {
	Key   string `json:"Key"`
	Value string `json:"Value"`
}

// UpdateTableRequest is the request for UpdateTable.
type UpdateTableRequest struct {
	TableName                   string                       `json:"TableName"`
	TableClass                  string                       `json:"TableClass,omitempty"`
	BillingMode                 string                       `json:"BillingMode,omitempty"`
	ProvisionedThroughput       *ProvisionedThroughput       `json:"ProvisionedThroughput,omitempty"`
	AttributeDefinitions        []AttributeDefinition        `json:"AttributeDefinitions,omitempty"`
	GlobalSecondaryIndexUpdates []GlobalSecondaryIndexUpdate `json:"GlobalSecondaryIndexUpdates,omitempty"`
	// Nil leaves the protection of the table as it is.
	DeletionProtectionEnabled *bool                `json:"DeletionProtectionEnabled,omitempty"`
	StreamSpecification       *StreamSpecification `json:"StreamSpecification,omitempty"`
}

// GlobalSecondaryIndexUpdate is one change UpdateTable makes to the global
// secondary indexes: exactly one of its members is set.
type GlobalSecondaryIndexUpdate struct {
	Create *GlobalSecondaryIndex       `json:"Create,omitempty"`
	Update *GlobalSecondaryIndexChange `json:"Update,omitempty"`
	Delete *GlobalSecondaryIndexChange `json:"Delete,omitempty"`
}

// GlobalSecondaryIndexChange names the index to update or delete. Delete takes
// the name alone.
type GlobalSecondaryIndexChange struct {
	IndexName             string                 `json:"IndexName"`
	ProvisionedThroughput *ProvisionedThroughput `json:"ProvisionedThroughput,omitempty"`
	// kumo keeps neither of these; only what an Update states of them matters.
	OnDemandThroughput *OnDemandThroughput `json:"OnDemandThroughput,omitempty"`
	WarmThroughput     json.RawMessage     `json:"WarmThroughput,omitempty"`
}

// UpdateTableResponse is the response for UpdateTable.
type UpdateTableResponse struct {
	TableDescription TableDescription `json:"TableDescription"`
}

// ListTagsOfResourceRequest is the request for ListTagsOfResource.
type ListTagsOfResourceRequest struct {
	ResourceArn string `json:"ResourceArn"`
	NextToken   string `json:"NextToken,omitempty"`
}

// ListTagsOfResourceResponse is the response for ListTagsOfResource.
//
// AWS returns at minimum an empty array; clients (notably terraform-provider-aws)
// require the field to be present even when no tags exist.
type ListTagsOfResourceResponse struct {
	Tags      []Tag  `json:"Tags"`
	NextToken string `json:"NextToken,omitempty"`
}

// TagResourceRequest is the request for TagResource.
type TagResourceRequest struct {
	ResourceArn string `json:"ResourceArn"`
	Tags        []Tag  `json:"Tags"`
}

// UntagResourceRequest is the request for UntagResource.
type UntagResourceRequest struct {
	ResourceArn string   `json:"ResourceArn"`
	TagKeys     []string `json:"TagKeys"`
}

// DescribeContinuousBackupsRequest is the request for DescribeContinuousBackups.
type DescribeContinuousBackupsRequest struct {
	TableName string `json:"TableName"`
}

// DescribeContinuousBackupsResponse is the response for DescribeContinuousBackups.
type DescribeContinuousBackupsResponse struct {
	ContinuousBackupsDescription ContinuousBackupsDescription `json:"ContinuousBackupsDescription"`
}

// ContinuousBackupsDescription describes the continuous backups status.
type ContinuousBackupsDescription struct {
	ContinuousBackupsStatus        string                         `json:"ContinuousBackupsStatus"`
	PointInTimeRecoveryDescription PointInTimeRecoveryDescription `json:"PointInTimeRecoveryDescription"`
}

// PointInTimeRecoveryDescription describes the PITR status.
type PointInTimeRecoveryDescription struct {
	PointInTimeRecoveryStatus  string   `json:"PointInTimeRecoveryStatus"`
	RecoveryPeriodInDays       *int     `json:"RecoveryPeriodInDays,omitempty"`
	EarliestRestorableDateTime *float64 `json:"EarliestRestorableDateTime,omitempty"`
	LatestRestorableDateTime   *float64 `json:"LatestRestorableDateTime,omitempty"`
}

// UpdateContinuousBackupsRequest is the request for UpdateContinuousBackups.
type UpdateContinuousBackupsRequest struct {
	TableName                        string                            `json:"TableName"`
	PointInTimeRecoverySpecification *PointInTimeRecoverySpecification `json:"PointInTimeRecoverySpecification"`
}

// PointInTimeRecoverySpecification carries the point in time recovery settings
// of an UpdateContinuousBackups request.
type PointInTimeRecoverySpecification struct {
	PointInTimeRecoveryEnabled *bool `json:"PointInTimeRecoveryEnabled"`
	RecoveryPeriodInDays       *int  `json:"RecoveryPeriodInDays,omitempty"`
}

// UpdateContinuousBackupsResponse is the response for UpdateContinuousBackups.
type UpdateContinuousBackupsResponse struct {
	ContinuousBackupsDescription ContinuousBackupsDescription `json:"ContinuousBackupsDescription"`
}

// BackupDetails describes a backup.
type BackupDetails struct {
	BackupArn              string  `json:"BackupArn"`
	BackupName             string  `json:"BackupName"`
	BackupSizeBytes        int64   `json:"BackupSizeBytes"`
	BackupStatus           string  `json:"BackupStatus"`
	BackupType             string  `json:"BackupType"`
	BackupCreationDateTime float64 `json:"BackupCreationDateTime"`
}

// BackupSummary summarizes a backup in a ListBackups response.
type BackupSummary struct {
	TableName              string  `json:"TableName"`
	TableID                string  `json:"TableId"`
	TableArn               string  `json:"TableArn"`
	BackupArn              string  `json:"BackupArn"`
	BackupName             string  `json:"BackupName"`
	BackupCreationDateTime float64 `json:"BackupCreationDateTime"`
	BackupStatus           string  `json:"BackupStatus"`
	BackupType             string  `json:"BackupType"`
	BackupSizeBytes        int64   `json:"BackupSizeBytes"`
}

// SourceTableDetails describes the table a backup was taken from.
type SourceTableDetails struct {
	TableName             string                `json:"TableName"`
	TableID               string                `json:"TableId"`
	TableArn              string                `json:"TableArn"`
	TableSizeBytes        int64                 `json:"TableSizeBytes"`
	KeySchema             []KeySchemaElement    `json:"KeySchema"`
	TableCreationDateTime float64               `json:"TableCreationDateTime"`
	ProvisionedThroughput ProvisionedThroughput `json:"ProvisionedThroughput"`
	ItemCount             int64                 `json:"ItemCount"`
	BillingMode           string                `json:"BillingMode"`
}

// LocalSecondaryIndexInfo describes an LSI of a backed-up table.
type LocalSecondaryIndexInfo struct {
	IndexName  string             `json:"IndexName"`
	KeySchema  []KeySchemaElement `json:"KeySchema"`
	Projection Projection         `json:"Projection"`
}

// GlobalSecondaryIndexInfo describes a GSI of a backed-up table.
type GlobalSecondaryIndexInfo struct {
	IndexName             string                 `json:"IndexName"`
	KeySchema             []KeySchemaElement     `json:"KeySchema"`
	Projection            Projection             `json:"Projection"`
	ProvisionedThroughput *ProvisionedThroughput `json:"ProvisionedThroughput,omitempty"`
}

// SourceTableFeatureDetails describes the features of a backed-up table.
type SourceTableFeatureDetails struct {
	LocalSecondaryIndexes  []LocalSecondaryIndexInfo  `json:"LocalSecondaryIndexes,omitempty"`
	GlobalSecondaryIndexes []GlobalSecondaryIndexInfo `json:"GlobalSecondaryIndexes,omitempty"`
	StreamDescription      *StreamSpecification       `json:"StreamDescription,omitempty"`
	TimeToLiveDescription  *TimeToLiveDescription     `json:"TimeToLiveDescription,omitempty"`
}

// BackupDescription describes a backup and the table it was taken from.
type BackupDescription struct {
	BackupDetails             BackupDetails             `json:"BackupDetails"`
	SourceTableDetails        SourceTableDetails        `json:"SourceTableDetails"`
	SourceTableFeatureDetails SourceTableFeatureDetails `json:"SourceTableFeatureDetails"`
}

// RestoreSummary describes the restore a table was created by.
type RestoreSummary struct {
	SourceBackupArn   string  `json:"SourceBackupArn,omitempty"`
	SourceTableArn    string  `json:"SourceTableArn,omitempty"`
	RestoreDateTime   float64 `json:"RestoreDateTime"`
	RestoreInProgress bool    `json:"RestoreInProgress"`
}

// CreateBackupRequest is the request for CreateBackup.
type CreateBackupRequest struct {
	TableName  string `json:"TableName"`
	BackupName string `json:"BackupName"`
}

// CreateBackupResponse is the response for CreateBackup.
type CreateBackupResponse struct {
	BackupDetails BackupDetails `json:"BackupDetails"`
}

// DeleteBackupRequest is the request for DeleteBackup.
type DeleteBackupRequest struct {
	BackupArn string `json:"BackupArn"`
}

// DeleteBackupResponse is the response for DeleteBackup.
type DeleteBackupResponse struct {
	BackupDescription BackupDescription `json:"BackupDescription"`
}

// DescribeBackupRequest is the request for DescribeBackup.
type DescribeBackupRequest struct {
	BackupArn string `json:"BackupArn"`
}

// DescribeBackupResponse is the response for DescribeBackup.
type DescribeBackupResponse struct {
	BackupDescription BackupDescription `json:"BackupDescription"`
}

// ListBackupsRequest is the request for ListBackups.
type ListBackupsRequest struct {
	TableName               string   `json:"TableName,omitempty"`
	Limit                   *int     `json:"Limit,omitempty"`
	TimeRangeLowerBound     *float64 `json:"TimeRangeLowerBound,omitempty"`
	TimeRangeUpperBound     *float64 `json:"TimeRangeUpperBound,omitempty"`
	ExclusiveStartBackupArn string   `json:"ExclusiveStartBackupArn,omitempty"`
	BackupType              string   `json:"BackupType,omitempty"`
}

// ListBackupsResponse is the response for ListBackups.
type ListBackupsResponse struct {
	BackupSummaries        []BackupSummary `json:"BackupSummaries"`
	LastEvaluatedBackupArn string          `json:"LastEvaluatedBackupArn,omitempty"`
}

// RestoreTableFromBackupRequest is the request for RestoreTableFromBackup.
//
// The slice overrides distinguish "absent" (nil, keep every index of the
// backup) from "empty" (non-nil, restore none of them).
type RestoreTableFromBackupRequest struct {
	TargetTableName               string                 `json:"TargetTableName"`
	BackupArn                     string                 `json:"BackupArn"`
	BillingModeOverride           string                 `json:"BillingModeOverride,omitempty"`
	GlobalSecondaryIndexOverride  []GlobalSecondaryIndex `json:"GlobalSecondaryIndexOverride,omitempty"`
	LocalSecondaryIndexOverride   []LocalSecondaryIndex  `json:"LocalSecondaryIndexOverride,omitempty"`
	ProvisionedThroughputOverride *ProvisionedThroughput `json:"ProvisionedThroughputOverride,omitempty"`
	SSESpecificationOverride      *SSESpecification      `json:"SSESpecificationOverride,omitempty"`
}

// SSESpecification carries server-side encryption settings. DynamoDB in kumo
// does not encrypt data, so the settings are accepted and not applied.
type SSESpecification struct {
	Enabled        *bool  `json:"Enabled,omitempty"`
	SSEType        string `json:"SSEType,omitempty"`
	KMSMasterKeyID string `json:"KMSMasterKeyId,omitempty"`
}

// RestoreTableFromBackupResponse is the response for RestoreTableFromBackup.
type RestoreTableFromBackupResponse struct {
	TableDescription TableDescription `json:"TableDescription"`
}

// DescribeEndpointsResponse is the response for DescribeEndpoints.
type DescribeEndpointsResponse struct {
	Endpoints []Endpoint `json:"Endpoints"`
}

// Endpoint is a regional endpoint a client may cache for CachePeriodInMinutes.
type Endpoint struct {
	Address              string `json:"Address"`
	CachePeriodInMinutes int64  `json:"CachePeriodInMinutes"`
}

// DescribeTableReplicaAutoScalingRequest is the request for DescribeTableReplicaAutoScaling.
type DescribeTableReplicaAutoScalingRequest struct {
	TableName string `json:"TableName"`
}

// ExportTableToPointInTimeRequest is the request for ExportTableToPointInTime.
type ExportTableToPointInTimeRequest struct {
	TableArn                       string                          `json:"TableArn"`
	S3Bucket                       string                          `json:"S3Bucket"`
	S3BucketOwner                  string                          `json:"S3BucketOwner,omitempty"`
	S3Prefix                       string                          `json:"S3Prefix,omitempty"`
	S3SseAlgorithm                 string                          `json:"S3SseAlgorithm,omitempty"`
	S3SseKmsKeyID                  string                          `json:"S3SseKmsKeyId,omitempty"`
	ExportFormat                   string                          `json:"ExportFormat,omitempty"`
	ExportType                     string                          `json:"ExportType,omitempty"`
	ExportTime                     *float64                        `json:"ExportTime,omitempty"`
	ClientToken                    *string                         `json:"ClientToken,omitempty"`
	IncrementalExportSpecification *IncrementalExportSpecification `json:"IncrementalExportSpecification,omitempty"`
	// FilterSpecification only records that one was sent: an export that
	// carries one is refused, so its members are never read.
	FilterSpecification *struct{} `json:"FilterSpecification,omitempty"`
}

// IncrementalExportSpecification carries the parameters of an incremental export.
type IncrementalExportSpecification struct {
	ExportFromTime *float64 `json:"ExportFromTime,omitempty"`
	ExportToTime   *float64 `json:"ExportToTime,omitempty"`
	ExportViewType string   `json:"ExportViewType,omitempty"`
}

// ExportTableToPointInTimeResponse is the response for ExportTableToPointInTime.
type ExportTableToPointInTimeResponse struct {
	ExportDescription ExportDescription `json:"ExportDescription"`
}

// ExportDescription describes a table export.
type ExportDescription struct {
	ExportArn       string   `json:"ExportArn"`
	ExportStatus    string   `json:"ExportStatus"`
	ExportType      string   `json:"ExportType"`
	ExportFormat    string   `json:"ExportFormat"`
	ExportManifest  string   `json:"ExportManifest,omitempty"`
	ExportTime      *float64 `json:"ExportTime,omitempty"`
	StartTime       *float64 `json:"StartTime,omitempty"`
	EndTime         *float64 `json:"EndTime,omitempty"`
	TableArn        string   `json:"TableArn"`
	TableID         string   `json:"TableId,omitempty"`
	ClientToken     string   `json:"ClientToken,omitempty"`
	S3Bucket        string   `json:"S3Bucket"`
	S3BucketOwner   string   `json:"S3BucketOwner,omitempty"`
	S3Prefix        string   `json:"S3Prefix,omitempty"`
	S3SseAlgorithm  string   `json:"S3SseAlgorithm,omitempty"`
	S3SseKmsKeyID   string   `json:"S3SseKmsKeyId,omitempty"`
	FailureCode     string   `json:"FailureCode,omitempty"`
	FailureMessage  string   `json:"FailureMessage,omitempty"`
	ItemCount       *int64   `json:"ItemCount,omitempty"`
	BilledSizeBytes *int64   `json:"BilledSizeBytes,omitempty"`
}

// DescribeExportRequest is the request for DescribeExport.
type DescribeExportRequest struct {
	ExportArn string `json:"ExportArn"`
}

// DescribeExportResponse is the response for DescribeExport.
type DescribeExportResponse struct {
	ExportDescription ExportDescription `json:"ExportDescription"`
}

// ListExportsRequest is the request for ListExports.
type ListExportsRequest struct {
	TableArn   string `json:"TableArn,omitempty"`
	MaxResults *int   `json:"MaxResults,omitempty"`
	NextToken  string `json:"NextToken,omitempty"`
}

// ListExportsResponse is the response for ListExports.
type ListExportsResponse struct {
	ExportSummaries []ExportSummary `json:"ExportSummaries"`
	NextToken       string          `json:"NextToken,omitempty"`
}

// ExportSummary summarizes an export in a ListExports response.
type ExportSummary struct {
	ExportArn    string `json:"ExportArn"`
	ExportStatus string `json:"ExportStatus"`
	ExportType   string `json:"ExportType"`
}

// S3BucketSource names the S3 objects an import reads.
type S3BucketSource struct {
	S3Bucket      string `json:"S3Bucket"`
	S3BucketOwner string `json:"S3BucketOwner,omitempty"`
	S3KeyPrefix   string `json:"S3KeyPrefix,omitempty"`
}

// CsvOptions describes how CSV input is laid out.
type CsvOptions struct {
	Delimiter  string   `json:"Delimiter,omitempty"`
	HeaderList []string `json:"HeaderList,omitempty"`
}

// InputFormatOptions carries the format-specific options of an import.
type InputFormatOptions struct {
	Csv *CsvOptions `json:"Csv,omitempty"`
}

// OnDemandThroughput caps the request units of an on-demand table.
type OnDemandThroughput struct {
	MaxReadRequestUnits  *int64 `json:"MaxReadRequestUnits,omitempty"`
	MaxWriteRequestUnits *int64 `json:"MaxWriteRequestUnits,omitempty"`
}

// TableCreationParameters describes the table an import creates.
type TableCreationParameters struct {
	TableName              string                 `json:"TableName"`
	AttributeDefinitions   []AttributeDefinition  `json:"AttributeDefinitions"`
	KeySchema              []KeySchemaElement     `json:"KeySchema"`
	BillingMode            string                 `json:"BillingMode,omitempty"`
	ProvisionedThroughput  *ProvisionedThroughput `json:"ProvisionedThroughput,omitempty"`
	OnDemandThroughput     *OnDemandThroughput    `json:"OnDemandThroughput,omitempty"`
	SSESpecification       *SSESpecification      `json:"SSESpecification,omitempty"`
	GlobalSecondaryIndexes []GlobalSecondaryIndex `json:"GlobalSecondaryIndexes,omitempty"`
}

// ImportTableRequest is the request for ImportTable.
type ImportTableRequest struct {
	ClientToken             *string                  `json:"ClientToken,omitempty"`
	S3BucketSource          *S3BucketSource          `json:"S3BucketSource"`
	InputFormat             string                   `json:"InputFormat"`
	InputFormatOptions      *InputFormatOptions      `json:"InputFormatOptions,omitempty"`
	InputCompressionType    string                   `json:"InputCompressionType,omitempty"`
	TableCreationParameters *TableCreationParameters `json:"TableCreationParameters"`
}

// ImportTableResponse is the response for ImportTable.
type ImportTableResponse struct {
	ImportTableDescription ImportTableDescription `json:"ImportTableDescription"`
}

// ImportTableDescription describes a table import.
type ImportTableDescription struct {
	ImportArn               string                  `json:"ImportArn"`
	ImportStatus            string                  `json:"ImportStatus"`
	TableArn                string                  `json:"TableArn"`
	TableID                 string                  `json:"TableId,omitempty"`
	ClientToken             string                  `json:"ClientToken,omitempty"`
	S3BucketSource          S3BucketSource          `json:"S3BucketSource"`
	ErrorCount              int64                   `json:"ErrorCount"`
	CloudWatchLogGroupArn   string                  `json:"CloudWatchLogGroupArn,omitempty"`
	InputFormat             string                  `json:"InputFormat"`
	InputFormatOptions      *InputFormatOptions     `json:"InputFormatOptions,omitempty"`
	InputCompressionType    string                  `json:"InputCompressionType"`
	TableCreationParameters TableCreationParameters `json:"TableCreationParameters"`
	StartTime               *float64                `json:"StartTime,omitempty"`
	EndTime                 *float64                `json:"EndTime,omitempty"`
	ProcessedSizeBytes      int64                   `json:"ProcessedSizeBytes"`
	ProcessedItemCount      int64                   `json:"ProcessedItemCount"`
	ImportedItemCount       int64                   `json:"ImportedItemCount"`
	FailureCode             string                  `json:"FailureCode,omitempty"`
	FailureMessage          string                  `json:"FailureMessage,omitempty"`
}

// DescribeImportRequest is the request for DescribeImport.
type DescribeImportRequest struct {
	ImportArn string `json:"ImportArn"`
}

// DescribeImportResponse is the response for DescribeImport.
type DescribeImportResponse struct {
	ImportTableDescription ImportTableDescription `json:"ImportTableDescription"`
}

// ListImportsRequest is the request for ListImports.
type ListImportsRequest struct {
	TableArn  string `json:"TableArn,omitempty"`
	PageSize  *int   `json:"PageSize,omitempty"`
	NextToken string `json:"NextToken,omitempty"`
}

// ListImportsResponse is the response for ListImports.
type ListImportsResponse struct {
	ImportSummaryList []ImportSummary `json:"ImportSummaryList"`
	NextToken         string          `json:"NextToken,omitempty"`
}

// ImportSummary summarizes an import in a ListImports response.
type ImportSummary struct {
	ImportArn             string         `json:"ImportArn"`
	ImportStatus          string         `json:"ImportStatus"`
	TableArn              string         `json:"TableArn"`
	S3BucketSource        S3BucketSource `json:"S3BucketSource"`
	CloudWatchLogGroupArn string         `json:"CloudWatchLogGroupArn,omitempty"`
	InputFormat           string         `json:"InputFormat"`
	StartTime             *float64       `json:"StartTime,omitempty"`
	EndTime               *float64       `json:"EndTime,omitempty"`
}
