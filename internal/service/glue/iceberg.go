package glue

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"strings"

	"github.com/google/uuid"
)

// Table parameters by which engines recognize an Iceberg table and find its
// metadata.
const (
	parameterTableType        = "table_type"
	parameterMetadataLocation = "metadata_location"
	tableTypeIceberg          = "ICEBERG"
)

// Members of the metadata file, and the first id Iceberg gives a partition field.
const (
	keyType   = "type"
	keyName   = "name"
	keyFields = "fields"

	icebergStruct = "struct"

	firstPartitionFieldID = 1000
)

// ObjectStore writes objects to S3, where the metadata of an Iceberg table lives.
type ObjectStore interface {
	PutObject(ctx context.Context, bucket, key string, body []byte) error
}

// SetObjectStore gives CreateTable the S3 to write Iceberg metadata to.
func (s *Service) SetObjectStore(objects ObjectStore) {
	s.objects = objects
}

// icebergTable returns the table that a CreateTable request with an
// OpenTableFormatInput makes, after writing its first metadata file. What
// would keep the table from being created is refused before that.
func (s *Service) icebergTable(ctx context.Context, req *CreateTableInput) (*TableInput, error) {
	iceberg := req.OpenTableFormatInput.IcebergInput
	if iceberg == nil || iceberg.MetadataOperation != "CREATE" {
		return nil, invalidInput("OpenTableFormatInput needs an IcebergInput with MetadataOperation CREATE")
	}

	version := cmp.Or(iceberg.Version, "2")
	if version != "1" && version != "2" {
		return nil, invalidInput("Iceberg version %s is not supported", version)
	}

	input, metadata, err := describeIceberg(req)
	if err != nil {
		return nil, err
	}

	if err := validateName("Table", input.Name); err != nil {
		return nil, err
	}

	if _, err := s.storage.GetDatabase(ctx, req.CatalogID, req.DatabaseName); err != nil {
		return nil, fmt.Errorf("get database: %w", err)
	}

	var glueErr *Error

	_, err = s.storage.GetTable(ctx, req.CatalogID, req.DatabaseName, input.Name)
	if err == nil {
		return nil, &Error{Code: errAlreadyExists, Message: fmt.Sprintf("Table %s already exists", foldName(input.Name))}
	}

	if !errors.As(err, &glueErr) || glueErr.Code != errEntityNotFound {
		return nil, fmt.Errorf("get table: %w", err)
	}

	location, err := s.writeMetadata(ctx, input.StorageDescriptor.Location, version, metadata)
	if err != nil {
		return nil, err
	}

	parameters := map[string]string{}
	maps.Copy(parameters, input.Parameters)
	parameters[parameterTableType] = tableTypeIceberg
	parameters[parameterMetadataLocation] = location
	input.Parameters = parameters

	return input, nil
}

// icebergMetadata is what the metadata file says about the schema of a table.
type icebergMetadata struct {
	schema       IcebergSchema
	partitions   []IcebergPartitionField
	sortOrder    *IcebergSortOrder
	properties   map[string]string
	lastColumnID int32
}

// describeIceberg returns the table and its metadata, from the Iceberg terms of
// the request or else from the columns of its TableInput.
func describeIceberg(req *CreateTableInput) (*TableInput, *icebergMetadata, error) {
	if create := req.OpenTableFormatInput.IcebergInput.CreateIcebergTableInput; create != nil {
		if req.TableInput != nil {
			return nil, nil, invalidInput("TableInput and CreateIcebergTableInput cannot both be given")
		}

		return fromIcebergInput(req.Name, create)
	}

	if req.TableInput == nil || req.TableInput.StorageDescriptor == nil {
		return nil, nil, invalidInput("An Iceberg table needs a TableInput with a StorageDescriptor")
	}

	metadata, err := fromColumns(req.TableInput.StorageDescriptor.Columns, req.TableInput.PartitionKeys)
	if err != nil {
		return nil, nil, err
	}

	return clone(req.TableInput), metadata, nil
}

// fromIcebergInput builds the table a CreateIcebergTableInput describes.
func fromIcebergInput(name string, create *CreateIcebergTableInput) (*TableInput, *icebergMetadata, error) {
	if create.Schema == nil || len(create.Schema.Fields) == 0 {
		return nil, nil, invalidInput("CreateIcebergTableInput needs a Schema with Fields")
	}

	metadata := &icebergMetadata{schema: *create.Schema, sortOrder: create.WriteOrder, properties: create.Properties}
	if create.PartitionSpec != nil {
		metadata.partitions = create.PartitionSpec.Fields
	}

	columns := make([]Column, 0, len(create.Schema.Fields))

	for _, field := range create.Schema.Fields {
		columnType, err := hiveType(field.Type)
		if err != nil || field.Name == "" {
			return nil, nil, invalidInput("Iceberg field %d needs a Name and a Type that Iceberg knows", field.ID)
		}

		columns = append(columns, Column{Name: field.Name, Type: columnType, Comment: field.Doc})
		metadata.lastColumnID = max(metadata.lastColumnID, field.ID, lastFieldID(field.Type))
	}

	input := &TableInput{
		Name:              name,
		TableType:         "EXTERNAL_TABLE",
		StorageDescriptor: &StorageDescriptor{Columns: columns, Location: create.Location},
	}

	return input, metadata, nil
}

// fromColumns builds the schema of the columns of a Hive table. Its partition
// keys become columns the table is partitioned by as they are.
func fromColumns(columns, partitionKeys []Column) (*icebergMetadata, error) {
	all := append(append([]Column{}, columns...), partitionKeys...)
	if len(all) == 0 {
		return nil, invalidInput("An Iceberg table needs columns")
	}

	// The columns get the first ids, and what is nested in them the ones after.
	metadata := &icebergMetadata{}
	for range all {
		metadata.lastColumnID++
	}

	newID := func() int32 {
		metadata.lastColumnID++

		return metadata.lastColumnID
	}

	var id int32

	for i, column := range all {
		id++

		fieldType, err := icebergType(column.Type, newID)
		if err != nil {
			return nil, err
		}

		metadata.schema.Fields = append(metadata.schema.Fields, IcebergStructField{ID: id, Name: column.Name, Type: fieldType, Doc: column.Comment})

		if i >= len(columns) {
			metadata.partitions = append(metadata.partitions, IcebergPartitionField{Name: column.Name, SourceID: id, Transform: "identity"})
		}
	}

	return metadata, nil
}

// writeMetadata writes the first metadata file of a table at location and
// returns its URI.
func (s *Service) writeMetadata(ctx context.Context, location, version string, metadata *icebergMetadata) (string, error) {
	path, ok := strings.CutPrefix(location, "s3://")
	bucket, prefix, _ := strings.Cut(strings.TrimSuffix(path, "/"), "/")

	if !ok || bucket == "" {
		return "", invalidInput("An Iceberg table needs an s3:// location, not %q", location)
	}

	if s.objects == nil {
		return "", invalidInput("There is no S3 to write the Iceberg metadata to")
	}

	body, err := json.Marshal(metadata.document(strings.TrimSuffix(location, "/"), version))
	if err != nil {
		return "", invalidInput("The Iceberg table cannot be written: %v", err)
	}

	key := strings.TrimPrefix(prefix+"/metadata/00000-"+uuid.NewString()+".metadata.json", "/")

	if err := s.objects.PutObject(ctx, bucket, key, body); err != nil {
		return "", invalidInput("Cannot write the Iceberg metadata to %s: %v", location, err)
	}

	return "s3://" + bucket + "/" + key, nil
}

// document returns the metadata file of the Iceberg table format.
func (m *icebergMetadata) document(location, version string) map[string]any {
	schema := m.schemaDocument()
	partitions, lastPartitionID := m.partitionDocument()
	sortOrders, sortOrderID := m.sortOrderDocument()

	properties := map[string]string{}
	maps.Copy(properties, m.properties)

	document := map[string]any{
		"table-uuid":            uuid.NewString(),
		"location":              location,
		"last-updated-ms":       now().UnixMilli(),
		"last-column-id":        m.lastColumnID,
		"schemas":               []any{schema},
		"current-schema-id":     m.schema.SchemaID,
		"partition-specs":       []any{map[string]any{"spec-id": 0, keyFields: partitions}},
		"default-spec-id":       0,
		"last-partition-id":     lastPartitionID,
		"sort-orders":           sortOrders,
		"default-sort-order-id": sortOrderID,
		"properties":            properties,
		"current-snapshot-id":   -1,
		"snapshots":             []any{},
		"snapshot-log":          []any{},
		"metadata-log":          []any{},
	}

	if version == "1" {
		document["format-version"] = 1
		document["schema"] = schema
		document["partition-spec"] = partitions
	} else {
		document["format-version"] = 2
		document["last-sequence-number"] = 0
	}

	return document
}

// partitionDocument returns the fields of the partition spec and the highest of
// their ids. Fields without an id get one by their place.
func (m *icebergMetadata) partitionDocument() ([]map[string]any, int32) {
	partitions := make([]map[string]any, 0, len(m.partitions))
	next, last := int32(firstPartitionFieldID), int32(firstPartitionFieldID-1)

	for _, field := range m.partitions {
		id := cmp.Or(field.FieldID, next)
		next++
		last = max(last, id)
		partitions = append(partitions, map[string]any{keyName: field.Name, "source-id": field.SourceID, "field-id": id, "transform": field.Transform})
	}

	return partitions, last
}

// sortOrderDocument returns the sort orders and the id of the default one. Order
// 0 is the unsorted one of the format.
func (m *icebergMetadata) sortOrderDocument() ([]map[string]any, int32) {
	unsorted := map[string]any{"order-id": 0, keyFields: []any{}}
	if m.sortOrder == nil || len(m.sortOrder.Fields) == 0 {
		return []map[string]any{unsorted}, 0
	}

	fields := make([]map[string]any, 0, len(m.sortOrder.Fields))
	for _, f := range m.sortOrder.Fields {
		fields = append(fields, map[string]any{"source-id": f.SourceID, "transform": f.Transform, "direction": f.Direction, "null-order": f.NullOrder})
	}

	id := max(m.sortOrder.OrderID, 1)

	return []map[string]any{unsorted, {"order-id": id, keyFields: fields}}, id
}

// schemaDocument returns the schema as the metadata file writes it.
func (m *icebergMetadata) schemaDocument() map[string]any {
	fields := make([]map[string]any, 0, len(m.schema.Fields))

	for _, f := range m.schema.Fields {
		field := map[string]any{"id": f.ID, keyName: f.Name, "required": f.Required, keyType: f.Type}
		if f.Doc != "" {
			field["doc"] = f.Doc
		}

		fields = append(fields, field)
	}

	schema := map[string]any{keyType: icebergStruct, "schema-id": m.schema.SchemaID, keyFields: fields}
	if len(m.schema.IdentifierFieldIDs) > 0 {
		schema["identifier-field-ids"] = m.schema.IdentifierFieldIDs
	}

	return schema
}
