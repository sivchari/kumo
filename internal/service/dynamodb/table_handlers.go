package dynamodb

import (
	"fmt"
	"net/http"
	"unicode/utf8"
)

// Default AWS service quotas for provisioned mode, reported by DescribeLimits.
// See https://docs.aws.amazon.com/amazondynamodb/latest/developerguide/ServiceQuotas.html
const (
	defaultAccountMaxReadCapacityUnits  = 80000
	defaultAccountMaxWriteCapacityUnits = 80000
	defaultTableMaxReadCapacityUnits    = 40000
	defaultTableMaxWriteCapacityUnits   = 40000
)

// CreateTable handles the CreateTable action.
func (s *Service) CreateTable(w http.ResponseWriter, r *http.Request) {
	var req CreateTableRequest
	if !decodeDynamoDBRequest(w, r, &req) {
		return
	}

	if !requireDynamoDBField(w, req.TableName == "", "TableName is required") {
		return
	}

	if !requireDynamoDBField(w, len(req.KeySchema) == 0, "KeySchema is required") {
		return
	}

	table, err := s.storage.CreateTable(r.Context(), &req)
	if err != nil {
		writeStorageError(w, err)

		return
	}

	writeJSONResponse(w, CreateTableResponse{
		TableDescription: tableToDescription(table),
	})
}

// DeleteTable handles the DeleteTable action.
func (s *Service) DeleteTable(w http.ResponseWriter, r *http.Request) {
	var req DeleteTableRequest
	if !decodeDynamoDBRequest(w, r, &req) {
		return
	}

	if !requireDynamoDBField(w, req.TableName == "", "TableName is required") {
		return
	}

	table, err := s.storage.DeleteTable(r.Context(), req.TableName)
	if err != nil {
		writeStorageError(w, err)

		return
	}

	writeJSONResponse(w, DeleteTableResponse{
		TableDescription: tableToDescription(table),
	})
}

// ListTables handles the ListTables action.
func (s *Service) ListTables(w http.ResponseWriter, r *http.Request) {
	var req ListTablesRequest
	if !decodeDynamoDBRequest(w, r, &req) {
		return
	}

	limit, ok := requireValidLimit(w, req.Limit, maxListTablesLimit)
	if !ok {
		return
	}

	names, lastEvaluated, err := s.storage.ListTables(r.Context(), req.ExclusiveStartTableName, limit)
	if err != nil {
		writeStorageError(w, err)

		return
	}

	writeJSONResponse(w, ListTablesResponse{
		TableNames:             names,
		LastEvaluatedTableName: lastEvaluated,
	})
}

// DescribeTable handles the DescribeTable action.
func (s *Service) DescribeTable(w http.ResponseWriter, r *http.Request) {
	var req DescribeTableRequest
	if !decodeDynamoDBRequest(w, r, &req) {
		return
	}

	if !requireDynamoDBField(w, req.TableName == "", "TableName is required") {
		return
	}

	table, err := s.storage.DescribeTable(r.Context(), req.TableName)
	if err != nil {
		writeStorageError(w, err)

		return
	}

	writeJSONResponse(w, DescribeTableResponse{
		Table: tableToDescription(table),
	})
}

// tableToDescription converts a Table to TableDescription.
func tableToDescription(table *Table) TableDescription {
	desc := TableDescription{
		TableName:                 table.Name,
		TableStatus:               table.TableStatus,
		TableARN:                  table.TableARN,
		TableID:                   table.TableID,
		CreationDateTime:          float64(table.CreationDateTime.Unix()),
		KeySchema:                 table.KeySchema,
		AttributeDefinitions:      table.AttributeDefinitions,
		ItemCount:                 table.ItemCount,
		TableSizeBytes:            table.TableSizeBytes,
		DeletionProtectionEnabled: table.DeletionProtection,
		LatestStreamArn:           table.LatestStreamArn,
		LatestStreamLabel:         streamLabel(table.LatestStreamArn),
	}

	if table.StreamEnabled {
		desc.StreamSpecification = &StreamSpecification{
			StreamEnabled:  true,
			StreamViewType: table.StreamViewType,
		}
	}

	desc.ProvisionedThroughput = throughputDescription(table.BillingMode, table.ProvisionedThroughput)

	if table.BillingMode != "" {
		desc.BillingModeSummary = &BillingModeSummary{
			BillingMode: table.BillingMode,
		}
	}

	if table.TableClass != "" {
		desc.TableClassSummary = &TableClassSummary{
			TableClass:         table.TableClass,
			LastUpdateDateTime: float64(table.TableClassUpdatedAt.Unix()),
		}
	}

	desc.WarmThroughput = warmThroughputDescription(table.WarmThroughput)

	desc.RestoreSummary = restoreSummary(table.Restore)

	for i := range table.GlobalSecondaryIndexes {
		desc.GlobalSecondaryIndexes = append(desc.GlobalSecondaryIndexes, gsiToDescription(table, &table.GlobalSecondaryIndexes[i]))
	}

	for i := range table.LocalSecondaryIndexes {
		desc.LocalSecondaryIndexes = append(desc.LocalSecondaryIndexes, lsiToDescription(table, &table.LocalSecondaryIndexes[i]))
	}

	return desc
}

// gsiToDescription converts a stored GSI to its API description form.
func gsiToDescription(table *Table, gsi *GlobalSecondaryIndex) GlobalSecondaryIndexDescription {
	desc := GlobalSecondaryIndexDescription{
		IndexName:      gsi.IndexName,
		KeySchema:      gsi.KeySchema,
		Projection:     gsi.Projection,
		IndexStatus:    statusActive,
		IndexArn:       fmt.Sprintf("%s/index/%s", table.TableARN, gsi.IndexName),
		ItemCount:      table.ItemCount,
		IndexSizeBytes: table.TableSizeBytes,
	}

	desc.ProvisionedThroughput = throughputDescription(table.BillingMode, gsi.ProvisionedThroughput)

	desc.WarmThroughput = warmThroughputDescription(nil)

	return desc
}

// throughputDescription describes the throughput of a table or of one of its
// global indexes. Billed on demand, both read 0 whatever is stored.
func throughputDescription(billingMode string, throughput *ProvisionedThroughput) *ProvisionedThroughputDescription {
	switch {
	case billingMode == billingModePayPerRequest:
		return &ProvisionedThroughputDescription{}
	case throughput == nil:
		return nil
	default:
		return &ProvisionedThroughputDescription{
			ReadCapacityUnits:  throughput.ReadCapacityUnits,
			WriteCapacityUnits: throughput.WriteCapacityUnits,
		}
	}
}

// warmThroughputForCreate resolves the warm throughput stored for a new
// table, falling back to the AWS defaults for unset values.
func warmThroughputForCreate(req *WarmThroughput) *WarmThroughput {
	warm := &WarmThroughput{
		ReadUnitsPerSecond:  defaultWarmThroughputReadUnits,
		WriteUnitsPerSecond: defaultWarmThroughputWriteUnits,
	}

	if req != nil {
		if req.ReadUnitsPerSecond > 0 {
			warm.ReadUnitsPerSecond = req.ReadUnitsPerSecond
		}

		if req.WriteUnitsPerSecond > 0 {
			warm.WriteUnitsPerSecond = req.WriteUnitsPerSecond
		}
	}

	return warm
}

// warmThroughputDescription builds the always-present WarmThroughput block,
// using the AWS defaults when no value is stored (tables persisted before
// warm throughput support, and GSIs).
func warmThroughputDescription(warm *WarmThroughput) *WarmThroughputDescription {
	if warm == nil {
		warm = warmThroughputForCreate(nil)
	}

	return &WarmThroughputDescription{
		ReadUnitsPerSecond:  warm.ReadUnitsPerSecond,
		WriteUnitsPerSecond: warm.WriteUnitsPerSecond,
		Status:              statusActive,
	}
}

// lsiToDescription converts a stored LSI to its API description form.
func lsiToDescription(table *Table, lsi *LocalSecondaryIndex) LocalSecondaryIndexDescription {
	return LocalSecondaryIndexDescription{
		IndexName:      lsi.IndexName,
		KeySchema:      lsi.KeySchema,
		Projection:     lsi.Projection,
		IndexArn:       fmt.Sprintf("%s/index/%s", table.TableARN, lsi.IndexName),
		ItemCount:      table.ItemCount,
		IndexSizeBytes: table.TableSizeBytes,
	}
}

// maxTimeToLiveAttributeName is the longest attribute name Time to Live takes.
const maxTimeToLiveAttributeName = 255

// UpdateTimeToLive handles the UpdateTimeToLive action.
func (s *Service) UpdateTimeToLive(w http.ResponseWriter, r *http.Request) {
	var req UpdateTimeToLiveRequest
	if !decodeDynamoDBRequest(w, r, &req) {
		return
	}

	if !requireDynamoDBField(w, req.TableName == "", "TableName is required") {
		return
	}

	if length := utf8.RuneCountInString(req.TimeToLiveSpecification.AttributeName); !requireDynamoDBField(w,
		length == 0 || length > maxTimeToLiveAttributeName,
		"1 validation error detected: Value at 'timeToLiveSpecification.attributeName' failed to satisfy constraint: "+
			"Member must have length between 1 and 255") {
		return
	}

	if err := s.storage.UpdateTimeToLive(r.Context(), req.TableName, req.TimeToLiveSpecification.AttributeName, req.TimeToLiveSpecification.Enabled); err != nil {
		writeStorageError(w, err)

		return
	}

	writeJSONResponse(w, UpdateTimeToLiveResponse{
		TimeToLiveSpecification: req.TimeToLiveSpecification,
	})
}

// DescribeTimeToLive handles the DescribeTimeToLive action.
func (s *Service) DescribeTimeToLive(w http.ResponseWriter, r *http.Request) {
	var req DescribeTimeToLiveRequest
	if !decodeDynamoDBRequest(w, r, &req) {
		return
	}

	if !requireDynamoDBField(w, req.TableName == "", "TableName is required") {
		return
	}

	attrName, enabled, err := s.storage.DescribeTimeToLive(r.Context(), req.TableName)
	if err != nil {
		writeStorageError(w, err)

		return
	}

	status := "DISABLED"
	if enabled {
		status = "ENABLED"
	}

	writeJSONResponse(w, DescribeTimeToLiveResponse{
		TimeToLiveDescription: TimeToLiveDescription{
			AttributeName:    attrName,
			TimeToLiveStatus: status,
		},
	})
}

// DescribeLimits handles the DescribeLimits action.
func (s *Service) DescribeLimits(w http.ResponseWriter, _ *http.Request) {
	writeJSONResponse(w, DescribeLimitsResponse{
		AccountMaxReadCapacityUnits:  defaultAccountMaxReadCapacityUnits,
		AccountMaxWriteCapacityUnits: defaultAccountMaxWriteCapacityUnits,
		TableMaxReadCapacityUnits:    defaultTableMaxReadCapacityUnits,
		TableMaxWriteCapacityUnits:   defaultTableMaxWriteCapacityUnits,
	})
}

// UpdateTable applies the requested changes of TableClass, of the billing mode,
// of the provisioned throughput, of the global secondary indexes, of deletion
// protection and of the stream, and returns the updated table description.
//
// Other members of the request are accepted and not applied. A created index
// is ACTIVE at once.
func (s *Service) UpdateTable(w http.ResponseWriter, r *http.Request) {
	var req UpdateTableRequest
	if !decodeDynamoDBRequest(w, r, &req) {
		return
	}

	if !requireDynamoDBField(w, req.TableName == "", "TableName is required") {
		return
	}

	table, err := s.storage.UpdateTable(r.Context(), &req)
	if err != nil {
		writeStorageError(w, err)

		return
	}

	writeJSONResponse(w, UpdateTableResponse{
		TableDescription: tableToDescription(table),
	})
}

// ListTagsOfResource returns the tags for a DynamoDB resource.
func (s *Service) ListTagsOfResource(w http.ResponseWriter, r *http.Request) {
	var req ListTagsOfResourceRequest
	if !decodeDynamoDBRequest(w, r, &req) {
		return
	}

	tags, err := s.storage.ListTagsOfResource(r.Context(), req.ResourceArn)
	if err != nil {
		writeStorageError(w, err)

		return
	}

	writeJSONResponse(w, ListTagsOfResourceResponse{Tags: tags})
}

// TagResource adds tags to a DynamoDB resource.
func (s *Service) TagResource(w http.ResponseWriter, r *http.Request) {
	var req TagResourceRequest
	if !decodeDynamoDBRequest(w, r, &req) {
		return
	}

	if err := s.storage.TagResource(r.Context(), req.ResourceArn, req.Tags); err != nil {
		writeStorageError(w, err)

		return
	}

	writeJSONResponse(w, struct{}{})
}

// UntagResource removes tags from a DynamoDB resource.
func (s *Service) UntagResource(w http.ResponseWriter, r *http.Request) {
	var req UntagResourceRequest
	if !decodeDynamoDBRequest(w, r, &req) {
		return
	}

	if err := s.storage.UntagResource(r.Context(), req.ResourceArn, req.TagKeys); err != nil {
		writeStorageError(w, err)

		return
	}

	writeJSONResponse(w, struct{}{})
}

// DescribeContinuousBackups reports continuous backups as DISABLED for any
// existing table, returning TableNotFoundException for missing tables to
// match AWS semantics that terraform refresh paths depend on.
func (s *Service) DescribeContinuousBackups(w http.ResponseWriter, r *http.Request) {
	var req DescribeContinuousBackupsRequest
	if !decodeDynamoDBRequest(w, r, &req) {
		return
	}

	if !requireDynamoDBField(w, req.TableName == "", "TableName is required") {
		return
	}

	desc, err := s.storage.DescribeContinuousBackups(r.Context(), req.TableName)
	if err != nil {
		writeStorageError(w, err)

		return
	}

	writeJSONResponse(w, DescribeContinuousBackupsResponse{
		ContinuousBackupsDescription: *desc,
	})
}
