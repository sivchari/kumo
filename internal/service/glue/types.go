// Package glue provides AWS Glue service emulation for kumo.
package glue

import (
	"encoding/json"
	"fmt"
	"math"
	"time"

	"github.com/sivchari/kumo/internal/service"
)

// AWSTimestamp is a time.Time that marshals to Unix timestamp (float64).
// AWS APIs use Unix timestamps in JSON responses.
type AWSTimestamp struct {
	time.Time
}

// MarshalJSON implements json.Marshaler.
func (t AWSTimestamp) MarshalJSON() ([]byte, error) {
	if t.IsZero() {
		return json.Marshal(nil) //nolint:wrapcheck // MarshalJSON interface requirement
	}

	return json.Marshal(float64(t.Unix()) + float64(t.Nanosecond())/1e9) //nolint:wrapcheck // MarshalJSON interface requirement
}

// UnmarshalJSON reads a Unix timestamp, or the RFC 3339 string that snapshots of
// earlier versions hold.
func (t *AWSTimestamp) UnmarshalJSON(data []byte) error {
	var seconds *float64
	if err := json.Unmarshal(data, &seconds); err != nil {
		if err := t.Time.UnmarshalJSON(data); err != nil {
			return fmt.Errorf("invalid timestamp %s: %w", data, err)
		}

		return nil
	}

	if seconds == nil {
		t.Time = time.Time{}

		return nil
	}

	whole, fraction := math.Modf(*seconds)
	t.Time = time.Unix(int64(whole), int64(math.Round(fraction*1e3))*int64(time.Millisecond))

	return nil
}

// now returns the current time with the precision the API answers in.
func now() AWSTimestamp {
	return AWSTimestamp{Time: time.Now().Truncate(time.Millisecond)}
}

// DatabaseInput is what a caller sets of a database.
type DatabaseInput struct {
	Name                          string                 `json:"Name"`
	Description                   string                 `json:"Description,omitempty"`
	LocationURI                   string                 `json:"LocationUri,omitempty"`
	Parameters                    map[string]string      `json:"Parameters,omitempty"`
	CreateTableDefaultPermissions []PrincipalPermissions `json:"CreateTableDefaultPermissions,omitempty"`
	// TargetDatabase makes the database a resource link to another one.
	TargetDatabase    *DatabaseIdentifier `json:"TargetDatabase,omitempty"`
	FederatedDatabase *FederatedDatabase  `json:"FederatedDatabase,omitempty"`

	// Tags are those of CreateDatabase, which names them beside DatabaseInput.
	Tags map[string]string `json:"-"`
}

// Database is a database of the Data Catalog, as it is stored and answered.
type Database struct {
	DatabaseInput

	CreateTime AWSTimestamp `json:"CreateTime"`
	CatalogID  string       `json:"CatalogId"`
}

// PrincipalPermissions grants a principal permissions.
type PrincipalPermissions struct {
	Permissions []string           `json:"Permissions,omitempty"`
	Principal   *DataLakePrincipal `json:"Principal,omitempty"`
}

// DataLakePrincipal names a Lake Formation principal.
type DataLakePrincipal struct {
	DataLakePrincipalIdentifier string `json:"DataLakePrincipalIdentifier,omitempty"`
}

// DatabaseIdentifier names the target of a database resource link.
type DatabaseIdentifier struct {
	CatalogID    string `json:"CatalogId,omitempty"`
	DatabaseName string `json:"DatabaseName,omitempty"`
	Region       string `json:"Region,omitempty"`
}

// TableIdentifier names the target of a table resource link.
type TableIdentifier struct {
	CatalogID    string `json:"CatalogId,omitempty"`
	DatabaseName string `json:"DatabaseName,omitempty"`
	Name         string `json:"Name,omitempty"`
	Region       string `json:"Region,omitempty"`
}

// FederatedDatabase names a database outside the Data Catalog.
type FederatedDatabase struct {
	ConnectionName string `json:"ConnectionName,omitempty"`
	ConnectionType string `json:"ConnectionType,omitempty"`
	Identifier     string `json:"Identifier,omitempty"`
}

// TableInput is what a caller sets of a table.
type TableInput struct {
	Name              string             `json:"Name"`
	Description       string             `json:"Description,omitempty"`
	Owner             string             `json:"Owner,omitempty"`
	LastAccessTime    *AWSTimestamp      `json:"LastAccessTime,omitempty"`
	LastAnalyzedTime  *AWSTimestamp      `json:"LastAnalyzedTime,omitempty"`
	Retention         int32              `json:"Retention,omitempty"`
	StorageDescriptor *StorageDescriptor `json:"StorageDescriptor,omitempty"`
	PartitionKeys     []Column           `json:"PartitionKeys,omitempty"`
	ViewOriginalText  string             `json:"ViewOriginalText,omitempty"`
	ViewExpandedText  string             `json:"ViewExpandedText,omitempty"`
	ViewDefinition    *ViewDefinition    `json:"ViewDefinition,omitempty"`
	TableType         string             `json:"TableType,omitempty"`
	Parameters        map[string]string  `json:"Parameters,omitempty"`
	// TargetTable makes the table a resource link to another one.
	TargetTable *TableIdentifier `json:"TargetTable,omitempty"`

	// PartitionIndexes are those of CreateTable, which names them beside
	// TableInput.
	PartitionIndexes []PartitionIndex `json:"-"`
}

// Table is a table of the Data Catalog, as it is stored and answered.
type Table struct {
	TableInput

	DatabaseName                  string       `json:"DatabaseName"`
	CatalogID                     string       `json:"CatalogId"`
	CreateTime                    AWSTimestamp `json:"CreateTime"`
	UpdateTime                    AWSTimestamp `json:"UpdateTime"`
	VersionID                     string       `json:"VersionId"`
	IsRegisteredWithLakeFormation bool         `json:"IsRegisteredWithLakeFormation"`
}

// TableVersion is one version of a table.
type TableVersion struct {
	Table     *Table `json:"Table"`
	VersionID string `json:"VersionId"`
}

// StorageDescriptor describes the physical storage of table data.
type StorageDescriptor struct {
	Columns                []Column          `json:"Columns,omitempty"`
	Location               string            `json:"Location,omitempty"`
	AdditionalLocations    []string          `json:"AdditionalLocations,omitempty"`
	InputFormat            string            `json:"InputFormat,omitempty"`
	OutputFormat           string            `json:"OutputFormat,omitempty"`
	Compressed             bool              `json:"Compressed,omitempty"`
	NumberOfBuckets        int32             `json:"NumberOfBuckets,omitempty"`
	SerdeInfo              *SerDeInfo        `json:"SerdeInfo,omitempty"`
	BucketColumns          []string          `json:"BucketColumns,omitempty"`
	SortColumns            []SortColumn      `json:"SortColumns,omitempty"`
	Parameters             map[string]string `json:"Parameters,omitempty"`
	SkewedInfo             *SkewedInfo       `json:"SkewedInfo,omitempty"`
	StoredAsSubDirectories bool              `json:"StoredAsSubDirectories,omitempty"`
	SchemaReference        *SchemaReference  `json:"SchemaReference,omitempty"`
}

// Column represents a column in a table.
type Column struct {
	Name       string            `json:"Name"`
	Type       string            `json:"Type,omitempty"`
	Comment    string            `json:"Comment,omitempty"`
	Parameters map[string]string `json:"Parameters,omitempty"`
}

// SerDeInfo contains serialization/deserialization information.
type SerDeInfo struct {
	Name                 string            `json:"Name,omitempty"`
	SerializationLibrary string            `json:"SerializationLibrary,omitempty"`
	Parameters           map[string]string `json:"Parameters,omitempty"`
}

// SortColumn specifies a column for sorting.
type SortColumn struct {
	Column    string `json:"Column"`
	SortOrder int32  `json:"SortOrder"`
}

// SkewedInfo names the values that occur very often in a table.
type SkewedInfo struct {
	SkewedColumnNames             []string          `json:"SkewedColumnNames,omitempty"`
	SkewedColumnValueLocationMaps map[string]string `json:"SkewedColumnValueLocationMaps,omitempty"`
	SkewedColumnValues            []string          `json:"SkewedColumnValues,omitempty"`
}

// SchemaReference points at a schema of the Schema Registry.
type SchemaReference struct {
	SchemaID            *SchemaID `json:"SchemaId,omitempty"`
	SchemaVersionID     string    `json:"SchemaVersionId,omitempty"`
	SchemaVersionNumber int64     `json:"SchemaVersionNumber,omitempty"`
}

// SchemaID names a schema of the Schema Registry.
type SchemaID struct {
	RegistryName string `json:"RegistryName,omitempty"`
	SchemaArn    string `json:"SchemaArn,omitempty"`
	SchemaName   string `json:"SchemaName,omitempty"`
}

// ViewDefinition is the definition of a view that several engines read.
type ViewDefinition struct {
	Definer             string               `json:"Definer,omitempty"`
	IsProtected         *bool                `json:"IsProtected,omitempty"`
	LastRefreshType     string               `json:"LastRefreshType,omitempty"`
	RefreshSeconds      int64                `json:"RefreshSeconds,omitempty"`
	Representations     []ViewRepresentation `json:"Representations,omitempty"`
	SubObjectVersionIDs []int64              `json:"SubObjectVersionIds,omitempty"`
	SubObjects          []string             `json:"SubObjects,omitempty"`
	ViewVersionID       int64                `json:"ViewVersionId,omitempty"`
	ViewVersionToken    string               `json:"ViewVersionToken,omitempty"`
}

// ViewRepresentation is a view in the dialect of one engine.
type ViewRepresentation struct {
	Dialect              string `json:"Dialect,omitempty"`
	DialectVersion       string `json:"DialectVersion,omitempty"`
	ValidationConnection string `json:"ValidationConnection,omitempty"`
	ViewExpandedText     string `json:"ViewExpandedText,omitempty"`
	ViewOriginalText     string `json:"ViewOriginalText,omitempty"`
}

// PartitionIndex is an index of a table on some of its partition keys.
type PartitionIndex struct {
	IndexName string   `json:"IndexName"`
	Keys      []string `json:"Keys"`
}

// PartitionIndexDescriptor is a partition index as GetPartitionIndexes answers it.
type PartitionIndexDescriptor struct {
	IndexName   string             `json:"IndexName"`
	IndexStatus string             `json:"IndexStatus"`
	Keys        []KeySchemaElement `json:"Keys"`
}

// KeySchemaElement is a key of a partition index.
type KeySchemaElement struct {
	Name string `json:"Name"`
	Type string `json:"Type"`
}

// PartitionInput is what a caller sets of a partition. Values are in the order
// of the partition keys of the table.
type PartitionInput struct {
	Values            []string           `json:"Values,omitempty"`
	LastAccessTime    *AWSTimestamp      `json:"LastAccessTime,omitempty"`
	LastAnalyzedTime  *AWSTimestamp      `json:"LastAnalyzedTime,omitempty"`
	Parameters        map[string]string  `json:"Parameters,omitempty"`
	StorageDescriptor *StorageDescriptor `json:"StorageDescriptor,omitempty"`
}

// Partition is a partition of a table, as it is stored and answered.
type Partition struct {
	PartitionInput

	DatabaseName string       `json:"DatabaseName"`
	TableName    string       `json:"TableName"`
	CatalogID    string       `json:"CatalogId"`
	CreationTime AWSTimestamp `json:"CreationTime"`
}

// PartitionRef names a table, whose partitions an operation is about.
type PartitionRef struct {
	CatalogID    string `json:"CatalogId,omitempty"`
	DatabaseName string `json:"DatabaseName"`
	TableName    string `json:"TableName"`
}

// PartitionValueList names a partition by its values.
type PartitionValueList struct {
	Values []string `json:"Values"`
}

// CreatePartitionInput is the request for CreatePartition.
type CreatePartitionInput struct {
	PartitionRef

	PartitionInput *PartitionInput `json:"PartitionInput"`
}

// BatchCreatePartitionInput is the request for BatchCreatePartition.
type BatchCreatePartitionInput struct {
	PartitionRef

	PartitionInputList []PartitionInput `json:"PartitionInputList"`
}

// GetPartitionInput is the request for GetPartition and DeletePartition.
type GetPartitionInput struct {
	PartitionRef

	PartitionValues []string `json:"PartitionValues"`
}

// GetPartitionOutput is the response for GetPartition.
type GetPartitionOutput struct {
	Partition *Partition `json:"Partition"`
}

// BatchGetPartitionInput is the request for BatchGetPartition.
type BatchGetPartitionInput struct {
	PartitionRef

	PartitionsToGet []PartitionValueList `json:"PartitionsToGet"`
}

// BatchGetPartitionOutput is the response for BatchGetPartition.
type BatchGetPartitionOutput struct {
	Partitions      []*Partition         `json:"Partitions"`
	UnprocessedKeys []PartitionValueList `json:"UnprocessedKeys"`
}

// Segment is one of the parts GetPartitions can split a table into.
type Segment struct {
	SegmentNumber int32 `json:"SegmentNumber"`
	TotalSegments int32 `json:"TotalSegments"`
}

// GetPartitionsInput is the request for GetPartitions.
type GetPartitionsInput struct {
	PartitionRef

	Expression          string   `json:"Expression,omitempty"`
	NextToken           string   `json:"NextToken,omitempty"`
	MaxResults          *int32   `json:"MaxResults,omitempty"`
	Segment             *Segment `json:"Segment,omitempty"`
	ExcludeColumnSchema bool     `json:"ExcludeColumnSchema,omitempty"`
}

// GetPartitionsOutput is the response for GetPartitions.
type GetPartitionsOutput struct {
	Partitions []*Partition `json:"Partitions"`
	NextToken  string       `json:"NextToken,omitempty"`
}

// UpdatePartitionInput is the request for UpdatePartition.
type UpdatePartitionInput struct {
	PartitionRef

	PartitionValueList []string        `json:"PartitionValueList"`
	PartitionInput     *PartitionInput `json:"PartitionInput"`
}

// BatchUpdatePartitionInput is the request for BatchUpdatePartition.
type BatchUpdatePartitionInput struct {
	PartitionRef

	Entries []BatchUpdatePartitionEntry `json:"Entries"`
}

// BatchUpdatePartitionEntry is one update of a BatchUpdatePartition.
type BatchUpdatePartitionEntry struct {
	PartitionValueList []string        `json:"PartitionValueList"`
	PartitionInput     *PartitionInput `json:"PartitionInput"`
}

// BatchDeletePartitionInput is the request for BatchDeletePartition.
type BatchDeletePartitionInput struct {
	PartitionRef

	PartitionsToDelete []PartitionValueList `json:"PartitionsToDelete"`
}

// BatchPartitionOutput is the response for BatchCreatePartition and
// BatchDeletePartition.
type BatchPartitionOutput struct {
	Errors []PartitionError `json:"Errors"`
}

// PartitionError is a partition a batch could not create or delete.
type PartitionError struct {
	PartitionValues []string    `json:"PartitionValues"`
	ErrorDetail     ErrorDetail `json:"ErrorDetail"`
}

// BatchUpdatePartitionOutput is the response for BatchUpdatePartition.
type BatchUpdatePartitionOutput struct {
	Errors []PartitionUpdateError `json:"Errors"`
}

// PartitionUpdateError is a partition a batch could not update.
type PartitionUpdateError struct {
	PartitionValueList []string    `json:"PartitionValueList"`
	ErrorDetail        ErrorDetail `json:"ErrorDetail"`
}

// OpenTableFormatInput asks CreateTable for a table of an open format.
type OpenTableFormatInput struct {
	IcebergInput *IcebergInput `json:"IcebergInput,omitempty"`
}

// IcebergInput describes the Iceberg table CreateTable makes.
type IcebergInput struct {
	MetadataOperation       string                   `json:"MetadataOperation"`
	Version                 string                   `json:"Version,omitempty"`
	CreateIcebergTableInput *CreateIcebergTableInput `json:"CreateIcebergTableInput,omitempty"`
}

// CreateIcebergTableInput describes an Iceberg table in Iceberg's terms.
type CreateIcebergTableInput struct {
	Location      string                `json:"Location"`
	Schema        *IcebergSchema        `json:"Schema"`
	PartitionSpec *IcebergPartitionSpec `json:"PartitionSpec,omitempty"`
	WriteOrder    *IcebergSortOrder     `json:"WriteOrder,omitempty"`
	Properties    map[string]string     `json:"Properties,omitempty"`
}

// IcebergSchema is the schema of an Iceberg table.
type IcebergSchema struct {
	SchemaID           int32                `json:"SchemaId,omitempty"`
	IdentifierFieldIDs []int32              `json:"IdentifierFieldIds,omitempty"`
	Fields             []IcebergStructField `json:"Fields"`
}

// IcebergStructField is a field of an Iceberg schema. Type is a type as Iceberg
// metadata writes it.
type IcebergStructField struct {
	ID       int32  `json:"Id"`
	Name     string `json:"Name"`
	Required bool   `json:"Required"`
	Type     any    `json:"Type"`
	Doc      string `json:"Doc,omitempty"`
}

// IcebergPartitionSpec says how an Iceberg table is partitioned.
type IcebergPartitionSpec struct {
	SpecID int32                   `json:"SpecId,omitempty"`
	Fields []IcebergPartitionField `json:"Fields"`
}

// IcebergPartitionField is a field of a partition spec.
type IcebergPartitionField struct {
	Name      string `json:"Name"`
	SourceID  int32  `json:"SourceId"`
	FieldID   int32  `json:"FieldId,omitempty"`
	Transform string `json:"Transform"`
}

// IcebergSortOrder says how an Iceberg table is sorted.
type IcebergSortOrder struct {
	OrderID int32              `json:"OrderId"`
	Fields  []IcebergSortField `json:"Fields"`
}

// IcebergSortField is a field of a sort order.
type IcebergSortField struct {
	SourceID  int32  `json:"SourceId"`
	Transform string `json:"Transform"`
	Direction string `json:"Direction"`
	NullOrder string `json:"NullOrder"`
}

// Job represents a Glue job.
type Job struct {
	Name                    string
	Description             string
	Role                    string
	Command                 *JobCommand
	DefaultArguments        map[string]string
	NonOverridableArguments map[string]string
	MaxRetries              int32
	AllocatedCapacity       int32
	Timeout                 int32
	MaxCapacity             float64
	WorkerType              string
	NumberOfWorkers         int32
	GlueVersion             string
	CreatedOn               time.Time
	LastModifiedOn          time.Time
	ExecutionProperty       *ExecutionProperty
}

// JobCommand specifies the job command.
type JobCommand struct {
	Name           string `json:"Name,omitempty"`
	ScriptLocation string `json:"ScriptLocation,omitempty"`
	PythonVersion  string `json:"PythonVersion,omitempty"`
	Runtime        string `json:"Runtime,omitempty"`
}

// ExecutionProperty specifies execution properties.
type ExecutionProperty struct {
	MaxConcurrentRuns int32 `json:"MaxConcurrentRuns,omitempty"`
}

// JobRun represents a job run.
type JobRun struct {
	ID                string
	Attempt           int32
	PreviousRunID     string
	TriggerName       string
	JobName           string
	StartedOn         time.Time
	LastModifiedOn    time.Time
	CompletedOn       *time.Time
	JobRunState       string
	Arguments         map[string]string
	ErrorMessage      string
	PredecessorRuns   []Predecessor
	AllocatedCapacity int32
	ExecutionTime     int32
	Timeout           int32
	MaxCapacity       float64
	WorkerType        string
	NumberOfWorkers   int32
	GlueVersion       string
}

// Predecessor represents a predecessor job run.
type Predecessor struct {
	JobName string `json:"JobName,omitempty"`
	RunID   string `json:"RunId,omitempty"`
}

// CreateDatabaseInput is the request for CreateDatabase.
type CreateDatabaseInput struct {
	CatalogID     string            `json:"CatalogId,omitempty"`
	DatabaseInput *DatabaseInput    `json:"DatabaseInput"`
	Tags          map[string]string `json:"Tags,omitempty"`
}

// GetDatabaseInput is the request for GetDatabase.
type GetDatabaseInput struct {
	CatalogID string `json:"CatalogId,omitempty"`
	Name      string `json:"Name"`
}

// GetDatabaseOutput is the response for GetDatabase.
type GetDatabaseOutput struct {
	Database *Database `json:"Database"`
}

// GetDatabasesInput is the request for GetDatabases.
type GetDatabasesInput struct {
	CatalogID  string `json:"CatalogId,omitempty"`
	NextToken  string `json:"NextToken,omitempty"`
	MaxResults *int32 `json:"MaxResults,omitempty"`
}

// GetDatabasesOutput is the response for GetDatabases.
type GetDatabasesOutput struct {
	DatabaseList []*Database `json:"DatabaseList"`
	NextToken    string      `json:"NextToken,omitempty"`
}

// UpdateDatabaseInput is the request for UpdateDatabase.
type UpdateDatabaseInput struct {
	CatalogID     string         `json:"CatalogId,omitempty"`
	Name          string         `json:"Name"`
	DatabaseInput *DatabaseInput `json:"DatabaseInput"`
}

// DeleteDatabaseInput is the request for DeleteDatabase.
type DeleteDatabaseInput struct {
	CatalogID string `json:"CatalogId,omitempty"`
	Name      string `json:"Name"`
}

// CreateTableInput is the request for CreateTable.
type CreateTableInput struct {
	CatalogID            string                `json:"CatalogId,omitempty"`
	DatabaseName         string                `json:"DatabaseName"`
	Name                 string                `json:"Name,omitempty"`
	TableInput           *TableInput           `json:"TableInput,omitempty"`
	PartitionIndexes     []PartitionIndex      `json:"PartitionIndexes,omitempty"`
	OpenTableFormatInput *OpenTableFormatInput `json:"OpenTableFormatInput,omitempty"`
}

// GetTableInput is the request for GetTable.
type GetTableInput struct {
	CatalogID    string `json:"CatalogId,omitempty"`
	DatabaseName string `json:"DatabaseName"`
	Name         string `json:"Name"`
}

// GetTableOutput is the response for GetTable.
type GetTableOutput struct {
	Table *Table `json:"Table"`
}

// GetTablesInput is the request for GetTables.
type GetTablesInput struct {
	CatalogID    string `json:"CatalogId,omitempty"`
	DatabaseName string `json:"DatabaseName"`
	Expression   string `json:"Expression,omitempty"`
	NextToken    string `json:"NextToken,omitempty"`
	MaxResults   *int32 `json:"MaxResults,omitempty"`
}

// GetTablesOutput is the response for GetTables.
type GetTablesOutput struct {
	TableList []*Table `json:"TableList"`
	NextToken string   `json:"NextToken,omitempty"`
}

// UpdateTableInput is the request for UpdateTable.
type UpdateTableInput struct {
	CatalogID    string      `json:"CatalogId,omitempty"`
	DatabaseName string      `json:"DatabaseName"`
	TableInput   *TableInput `json:"TableInput,omitempty"`
	VersionID    string      `json:"VersionId,omitempty"`
	SkipArchive  bool        `json:"SkipArchive,omitempty"`
}

// DeleteTableInput is the request for DeleteTable.
type DeleteTableInput struct {
	CatalogID    string `json:"CatalogId,omitempty"`
	DatabaseName string `json:"DatabaseName"`
	Name         string `json:"Name"`
}

// BatchDeleteTableInput is the request for BatchDeleteTable.
type BatchDeleteTableInput struct {
	CatalogID      string   `json:"CatalogId,omitempty"`
	DatabaseName   string   `json:"DatabaseName"`
	TablesToDelete []string `json:"TablesToDelete"`
}

// BatchDeleteTableOutput is the response for BatchDeleteTable.
type BatchDeleteTableOutput struct {
	Errors []TableError `json:"Errors"`
}

// TableError is a table a batch could not delete.
type TableError struct {
	TableName   string      `json:"TableName"`
	VersionID   string      `json:"VersionId,omitempty"`
	ErrorDetail ErrorDetail `json:"ErrorDetail"`
}

// ErrorDetail says why one item of a batch failed.
type ErrorDetail struct {
	ErrorCode    string `json:"ErrorCode"`
	ErrorMessage string `json:"ErrorMessage"`
}

// TableVersionInput names a version of a table, for GetTableVersion and
// DeleteTableVersion.
type TableVersionInput struct {
	CatalogID    string `json:"CatalogId,omitempty"`
	DatabaseName string `json:"DatabaseName"`
	TableName    string `json:"TableName"`
	VersionID    string `json:"VersionId,omitempty"`
}

// GetTableVersionOutput is the response for GetTableVersion.
type GetTableVersionOutput struct {
	TableVersion *TableVersion `json:"TableVersion"`
}

// GetTableVersionsInput is the request for GetTableVersions.
type GetTableVersionsInput struct {
	CatalogID    string `json:"CatalogId,omitempty"`
	DatabaseName string `json:"DatabaseName"`
	TableName    string `json:"TableName"`
	NextToken    string `json:"NextToken,omitempty"`
	MaxResults   *int32 `json:"MaxResults,omitempty"`
}

// GetTableVersionsOutput is the response for GetTableVersions.
type GetTableVersionsOutput struct {
	TableVersions []*TableVersion `json:"TableVersions"`
	NextToken     string          `json:"NextToken,omitempty"`
}

// BatchDeleteTableVersionInput is the request for BatchDeleteTableVersion.
type BatchDeleteTableVersionInput struct {
	CatalogID    string   `json:"CatalogId,omitempty"`
	DatabaseName string   `json:"DatabaseName"`
	TableName    string   `json:"TableName"`
	VersionIDs   []string `json:"VersionIds"`
}

// BatchDeleteTableVersionOutput is the response for BatchDeleteTableVersion.
type BatchDeleteTableVersionOutput struct {
	Errors []TableError `json:"Errors"`
}

// CreatePartitionIndexInput is the request for CreatePartitionIndex.
type CreatePartitionIndexInput struct {
	CatalogID      string          `json:"CatalogId,omitempty"`
	DatabaseName   string          `json:"DatabaseName"`
	TableName      string          `json:"TableName"`
	PartitionIndex *PartitionIndex `json:"PartitionIndex"`
}

// GetPartitionIndexesInput is the request for GetPartitionIndexes.
type GetPartitionIndexesInput struct {
	CatalogID    string `json:"CatalogId,omitempty"`
	DatabaseName string `json:"DatabaseName"`
	TableName    string `json:"TableName"`
}

// GetPartitionIndexesOutput is the response for GetPartitionIndexes.
type GetPartitionIndexesOutput struct {
	PartitionIndexDescriptorList []PartitionIndexDescriptor `json:"PartitionIndexDescriptorList"`
}

// DeletePartitionIndexInput is the request for DeletePartitionIndex.
type DeletePartitionIndexInput struct {
	CatalogID    string `json:"CatalogId,omitempty"`
	DatabaseName string `json:"DatabaseName"`
	TableName    string `json:"TableName"`
	IndexName    string `json:"IndexName"`
}

// CreateJobInput is the request for CreateJob.
type CreateJobInput struct {
	Name                    string             `json:"Name"`
	Description             string             `json:"Description,omitempty"`
	Role                    string             `json:"Role"`
	Command                 *JobCommand        `json:"Command"`
	DefaultArguments        map[string]string  `json:"DefaultArguments,omitempty"`
	NonOverridableArguments map[string]string  `json:"NonOverridableArguments,omitempty"`
	MaxRetries              int32              `json:"MaxRetries,omitempty"`
	AllocatedCapacity       int32              `json:"AllocatedCapacity,omitempty"`
	Timeout                 int32              `json:"Timeout,omitempty"`
	MaxCapacity             float64            `json:"MaxCapacity,omitempty"`
	WorkerType              string             `json:"WorkerType,omitempty"`
	NumberOfWorkers         int32              `json:"NumberOfWorkers,omitempty"`
	GlueVersion             string             `json:"GlueVersion,omitempty"`
	ExecutionProperty       *ExecutionProperty `json:"ExecutionProperty,omitempty"`
	Tags                    map[string]string  `json:"Tags,omitempty"`
}

// CreateJobOutput is the response for CreateJob.
type CreateJobOutput struct {
	Name string `json:"Name,omitempty"`
}

// DeleteJobInput is the request for DeleteJob.
type DeleteJobInput struct {
	JobName string `json:"JobName"`
}

// DeleteJobOutput is the response for DeleteJob.
type DeleteJobOutput struct {
	JobName string `json:"JobName,omitempty"`
}

// StartJobRunInput is the request for StartJobRun.
type StartJobRunInput struct {
	JobName              string            `json:"JobName"`
	JobRunID             string            `json:"JobRunId,omitempty"`
	Arguments            map[string]string `json:"Arguments,omitempty"`
	AllocatedCapacity    int32             `json:"AllocatedCapacity,omitempty"`
	Timeout              int32             `json:"Timeout,omitempty"`
	MaxCapacity          float64           `json:"MaxCapacity,omitempty"`
	WorkerType           string            `json:"WorkerType,omitempty"`
	NumberOfWorkers      int32             `json:"NumberOfWorkers,omitempty"`
	NotificationProperty *NotificationProp `json:"NotificationProperty,omitempty"`
}

// NotificationProp specifies notification properties.
type NotificationProp struct {
	NotifyDelayAfter int32 `json:"NotifyDelayAfter,omitempty"`
}

// StartJobRunOutput is the response for StartJobRun.
type StartJobRunOutput struct {
	JobRunID string `json:"JobRunId,omitempty"`
}

// Error represents a Glue error.
type Error = service.CodedError

// GetTagsInput is the request for GetTags.
type GetTagsInput struct {
	ResourceArn string `json:"ResourceArn"`
}

// GetTagsOutput is the response for GetTags.
type GetTagsOutput struct {
	Tags map[string]string `json:"Tags"`
}

// TagResourceInput is the request for TagResource.
type TagResourceInput struct {
	ResourceArn string            `json:"ResourceArn"`
	TagsToAdd   map[string]string `json:"TagsToAdd"`
}

// UntagResourceInput is the request for UntagResource.
type UntagResourceInput struct {
	ResourceArn  string   `json:"ResourceArn"`
	TagsToRemove []string `json:"TagsToRemove"`
}
