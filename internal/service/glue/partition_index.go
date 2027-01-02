package glue

import (
	"cmp"
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
)

const (
	// maxPartitionIndexes is the most indexes a table can have.
	maxPartitionIndexes = 3

	// indexActive is the status of every index, as kumo has nothing to build.
	indexActive = "ACTIVE"
)

// CreatePartitionIndex handles the CreatePartitionIndex operation.
func (s *Service) CreatePartitionIndex(w http.ResponseWriter, r *http.Request) {
	serve(w, r, func(ctx context.Context, req *CreatePartitionIndexInput) (any, error) {
		if err := required("DatabaseName", req.DatabaseName, "TableName", req.TableName); err != nil {
			return nil, err
		}

		if req.PartitionIndex == nil {
			return nil, invalidInput("PartitionIndex is required")
		}

		err := s.storage.CreatePartitionIndex(ctx, req.CatalogID, req.DatabaseName, req.TableName, *req.PartitionIndex)
		if err != nil {
			return nil, fmt.Errorf("create partition index: %w", err)
		}

		return struct{}{}, nil
	})
}

// GetPartitionIndexes handles the GetPartitionIndexes operation.
func (s *Service) GetPartitionIndexes(w http.ResponseWriter, r *http.Request) {
	serve(w, r, func(ctx context.Context, req *GetPartitionIndexesInput) (any, error) {
		if err := required("DatabaseName", req.DatabaseName, "TableName", req.TableName); err != nil {
			return nil, err
		}

		indexes, err := s.storage.GetPartitionIndexes(ctx, req.CatalogID, req.DatabaseName, req.TableName)
		if err != nil {
			return nil, fmt.Errorf("get partition indexes: %w", err)
		}

		return GetPartitionIndexesOutput{PartitionIndexDescriptorList: indexes}, nil
	})
}

// DeletePartitionIndex handles the DeletePartitionIndex operation.
func (s *Service) DeletePartitionIndex(w http.ResponseWriter, r *http.Request) {
	serve(w, r, func(ctx context.Context, req *DeletePartitionIndexInput) (any, error) {
		err := required("DatabaseName", req.DatabaseName, "TableName", req.TableName, "IndexName", req.IndexName)
		if err != nil {
			return nil, err
		}

		if err := s.storage.DeletePartitionIndex(ctx, req.CatalogID, req.DatabaseName, req.TableName, req.IndexName); err != nil {
			return nil, fmt.Errorf("delete partition index: %w", err)
		}

		return struct{}{}, nil
	})
}

// CreatePartitionIndex adds an index on partition keys of the table.
func (s *MemoryStorage) CreatePartitionIndex(_ context.Context, catalogID, databaseName, tableName string, index PartitionIndex) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	_, table, err := s.tableViewLocked(catalogID, databaseName, tableName)
	if err != nil {
		return err
	}

	key := keyOf(table)

	indexes := append(slices.Clone(s.PartitionIndexes[key]), *clone(&index))
	if err := validateIndexes(indexes, table.PartitionKeys); err != nil {
		return err
	}

	s.PartitionIndexes[key] = indexes

	s.saveLocked()

	return nil
}

// GetPartitionIndexes returns the indexes of the table.
func (s *MemoryStorage) GetPartitionIndexes(_ context.Context, catalogID, databaseName, tableName string) ([]PartitionIndexDescriptor, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	_, table, err := s.tableViewLocked(catalogID, databaseName, tableName)
	if err != nil {
		return nil, err
	}

	descriptors := []PartitionIndexDescriptor{}

	for _, index := range s.PartitionIndexes[keyOf(table)] {
		descriptor := PartitionIndexDescriptor{IndexName: index.IndexName, IndexStatus: indexActive, Keys: []KeySchemaElement{}}

		for _, name := range index.Keys {
			column := partitionKey(table.PartitionKeys, name)
			descriptor.Keys = append(descriptor.Keys, KeySchemaElement{Name: name, Type: column.Type})
		}

		descriptors = append(descriptors, descriptor)
	}

	return descriptors, nil
}

// DeletePartitionIndex removes an index of the table.
func (s *MemoryStorage) DeletePartitionIndex(_ context.Context, catalogID, databaseName, tableName, indexName string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	_, table, err := s.tableViewLocked(catalogID, databaseName, tableName)
	if err != nil {
		return err
	}

	key := keyOf(table)
	kept := slices.DeleteFunc(slices.Clone(s.PartitionIndexes[key]), func(i PartitionIndex) bool { return i.IndexName == indexName })

	if len(kept) == len(s.PartitionIndexes[key]) {
		return notFound("Partition index %s not found", indexName)
	}

	s.PartitionIndexes[key] = kept

	s.saveLocked()

	return nil
}

// partitionKey returns the partition key of that name, or a column without a
// type when there is none.
func partitionKey(keys []Column, name string) Column {
	i := slices.IndexFunc(keys, func(c Column) bool { return strings.EqualFold(c.Name, name) })
	if i < 0 {
		return Column{}
	}

	return keys[i]
}

// validateIndexes checks the indexes of a table with those partition keys.
func validateIndexes(indexes []PartitionIndex, keys []Column) error {
	if len(indexes) > maxPartitionIndexes {
		return &Error{Code: errResourceLimit, Message: fmt.Sprintf("A table has at most %d partition indexes", maxPartitionIndexes)}
	}

	names := map[string]bool{}

	for _, index := range indexes {
		if err := validateName("Partition index", index.IndexName); err != nil {
			return err
		}

		if names[index.IndexName] {
			return &Error{Code: errAlreadyExists, Message: fmt.Sprintf("Partition index %s already exists", index.IndexName)}
		}

		names[index.IndexName] = true

		if err := validateIndexKeys(index, keys); err != nil {
			return err
		}
	}

	return nil
}

// validateIndexKeys checks that the keys of an index are partition keys of a type
// that can be indexed: a string, an integer or a date.
func validateIndexKeys(index PartitionIndex, keys []Column) error {
	if len(index.Keys) == 0 {
		return invalidInput("Partition index %s has no keys", index.IndexName)
	}

	for _, name := range index.Keys {
		key := partitionKey(keys, name)

		kind, _, _ := strings.Cut(strings.ToLower(key.Type), "(")
		if kind == "" {
			return invalidInput("%s is not a partition key of the table", name)
		}

		if err := validateKeyType(key); err != nil {
			return err
		}

		// The Hive types that are strings or integers to Iceberg, and dates.
		if mapped := cmp.Or(icebergPrimitives[kind], kind); !slices.Contains([]string{hiveString, hiveInt, icebergLong, hiveDate}, mapped) {
			return invalidInput("Partition key %s of type %s cannot be indexed", name, kind)
		}
	}

	return nil
}
