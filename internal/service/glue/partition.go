package glue

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"net/http"
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	// The most partitions one batch may create, get, update or delete.
	maxBatchCreatePartitions = 100
	maxBatchGetPartitions    = 1000
	maxBatchUpdatePartitions = 100
	maxBatchDeletePartitions = 25

	// maxPartitionPage is the largest MaxResults GetPartitions accepts, and the
	// page size of a request that names none.
	maxPartitionPage = 1000

	// maxSegments is the most parts GetPartitions can split a table into.
	maxSegments = 10

	// maxValueLength is the longest value of a partition.
	maxValueLength = 1024
)

// CreatePartition handles the CreatePartition operation.
func (s *Service) CreatePartition(w http.ResponseWriter, r *http.Request) {
	serve(w, r, func(ctx context.Context, req *CreatePartitionInput) (any, error) {
		if err := requiredTable(&req.PartitionRef); err != nil {
			return nil, err
		}

		if err := s.storage.CreatePartition(ctx, req.CatalogID, req.DatabaseName, req.TableName, req.PartitionInput); err != nil {
			return nil, fmt.Errorf("create partition: %w", err)
		}

		return struct{}{}, nil
	})
}

// BatchCreatePartition handles the BatchCreatePartition operation.
func (s *Service) BatchCreatePartition(w http.ResponseWriter, r *http.Request) {
	serve(w, r, func(ctx context.Context, req *BatchCreatePartitionInput) (any, error) {
		if err := s.requiredPartitionedTable(ctx, &req.PartitionRef); err != nil {
			return nil, err
		}

		failed, err := each(req.PartitionInputList, maxBatchCreatePartitions, func(input PartitionInput) error {
			return s.storage.CreatePartition(ctx, req.CatalogID, req.DatabaseName, req.TableName, &input)
		})
		if err != nil {
			return nil, err
		}

		out := BatchPartitionOutput{Errors: []PartitionError{}}
		for _, f := range failed {
			out.Errors = append(out.Errors, PartitionError{PartitionValues: f.item.Values, ErrorDetail: f.detail})
		}

		return out, nil
	})
}

// GetPartition handles the GetPartition operation.
func (s *Service) GetPartition(w http.ResponseWriter, r *http.Request) {
	serve(w, r, func(ctx context.Context, req *GetPartitionInput) (any, error) {
		if err := requiredTable(&req.PartitionRef); err != nil {
			return nil, err
		}

		partition, err := s.storage.GetPartition(ctx, req.CatalogID, req.DatabaseName, req.TableName, req.PartitionValues)
		if err != nil {
			return nil, fmt.Errorf("get partition: %w", err)
		}

		return GetPartitionOutput{Partition: partition}, nil
	})
}

// BatchGetPartition handles the BatchGetPartition operation. A partition that
// does not exist is in neither list of the answer: clients ask again for the
// unprocessed keys, and every key is processed here.
func (s *Service) BatchGetPartition(w http.ResponseWriter, r *http.Request) {
	serve(w, r, func(ctx context.Context, req *BatchGetPartitionInput) (any, error) {
		if err := requiredTable(&req.PartitionRef); err != nil {
			return nil, err
		}

		if len(req.PartitionsToGet) > maxBatchGetPartitions {
			return nil, invalidInput("A batch gets at most %d partitions", maxBatchGetPartitions)
		}

		keys := make([][]string, 0, len(req.PartitionsToGet))
		for _, key := range req.PartitionsToGet {
			keys = append(keys, key.Values)
		}

		partitions, err := s.storage.BatchGetPartition(ctx, req.CatalogID, req.DatabaseName, req.TableName, keys)
		if err != nil {
			return nil, fmt.Errorf("batch get partition: %w", err)
		}

		return BatchGetPartitionOutput{Partitions: partitions, UnprocessedKeys: []PartitionValueList{}}, nil
	})
}

// GetPartitions handles the GetPartitions operation.
func (s *Service) GetPartitions(w http.ResponseWriter, r *http.Request) {
	serve(w, r, func(ctx context.Context, req *GetPartitionsInput) (any, error) {
		if err := requiredTable(&req.PartitionRef); err != nil {
			return nil, err
		}

		partitions, nextToken, err := s.storage.GetPartitions(ctx, req)
		if err != nil {
			return nil, fmt.Errorf("get partitions: %w", err)
		}

		return GetPartitionsOutput{Partitions: partitions, NextToken: nextToken}, nil
	})
}

// UpdatePartition handles the UpdatePartition operation.
func (s *Service) UpdatePartition(w http.ResponseWriter, r *http.Request) {
	serve(w, r, func(ctx context.Context, req *UpdatePartitionInput) (any, error) {
		if err := requiredTable(&req.PartitionRef); err != nil {
			return nil, err
		}

		err := s.storage.UpdatePartition(ctx, req.CatalogID, req.DatabaseName, req.TableName, req.PartitionValueList, req.PartitionInput)
		if err != nil {
			return nil, fmt.Errorf("update partition: %w", err)
		}

		return struct{}{}, nil
	})
}

// BatchUpdatePartition handles the BatchUpdatePartition operation.
func (s *Service) BatchUpdatePartition(w http.ResponseWriter, r *http.Request) {
	serve(w, r, func(ctx context.Context, req *BatchUpdatePartitionInput) (any, error) {
		if err := s.requiredPartitionedTable(ctx, &req.PartitionRef); err != nil {
			return nil, err
		}

		if len(req.Entries) == 0 {
			return nil, invalidInput("Entries is required")
		}

		failed, err := each(req.Entries, maxBatchUpdatePartitions, func(entry BatchUpdatePartitionEntry) error {
			return s.storage.UpdatePartition(ctx, req.CatalogID, req.DatabaseName, req.TableName, entry.PartitionValueList, entry.PartitionInput)
		})
		if err != nil {
			return nil, err
		}

		out := BatchUpdatePartitionOutput{Errors: []PartitionUpdateError{}}
		for _, f := range failed {
			out.Errors = append(out.Errors, PartitionUpdateError{PartitionValueList: f.item.PartitionValueList, ErrorDetail: f.detail})
		}

		return out, nil
	})
}

// DeletePartition handles the DeletePartition operation.
func (s *Service) DeletePartition(w http.ResponseWriter, r *http.Request) {
	serve(w, r, func(ctx context.Context, req *GetPartitionInput) (any, error) {
		if err := requiredTable(&req.PartitionRef); err != nil {
			return nil, err
		}

		if err := s.storage.DeletePartition(ctx, req.CatalogID, req.DatabaseName, req.TableName, req.PartitionValues); err != nil {
			return nil, fmt.Errorf("delete partition: %w", err)
		}

		return struct{}{}, nil
	})
}

// BatchDeletePartition handles the BatchDeletePartition operation.
func (s *Service) BatchDeletePartition(w http.ResponseWriter, r *http.Request) {
	serve(w, r, func(ctx context.Context, req *BatchDeletePartitionInput) (any, error) {
		if err := s.requiredPartitionedTable(ctx, &req.PartitionRef); err != nil {
			return nil, err
		}

		failed, err := each(req.PartitionsToDelete, maxBatchDeletePartitions, func(key PartitionValueList) error {
			return s.storage.DeletePartition(ctx, req.CatalogID, req.DatabaseName, req.TableName, key.Values)
		})
		if err != nil {
			return nil, err
		}

		out := BatchPartitionOutput{Errors: []PartitionError{}}
		for _, f := range failed {
			out.Errors = append(out.Errors, PartitionError{PartitionValues: f.item.Values, ErrorDetail: f.detail})
		}

		return out, nil
	})
}

// requiredTable refuses a request that does not name its table.
func requiredTable(ref *PartitionRef) error {
	return required("DatabaseName", ref.DatabaseName, "TableName", ref.TableName)
}

// requiredPartitionedTable also refuses a table that does not exist, which fails
// a batch as a whole rather than each of its entries.
func (s *Service) requiredPartitionedTable(ctx context.Context, ref *PartitionRef) error {
	if err := requiredTable(ref); err != nil {
		return err
	}

	if _, err := s.storage.GetTable(ctx, ref.CatalogID, ref.DatabaseName, ref.TableName); err != nil {
		return fmt.Errorf("get table: %w", err)
	}

	return nil
}

// partitionTable is a table whose partitions a request is about.
type partitionTable struct {
	// view is the table under the names the request used, and key that of the
	// table that holds the partitions, which differ through a resource link.
	view *Table
	key  string
}

// partitionTableLocked returns the table that holds the partitions of the name,
// which for a table resource link is its target.
func (s *MemoryStorage) partitionTableLocked(catalogID, databaseName, tableName string) (partitionTable, error) {
	view, stored, err := s.tableViewLocked(catalogID, databaseName, tableName)
	if err != nil {
		return partitionTable{}, err
	}

	return partitionTable{view: view, key: keyOf(stored)}, nil
}

// answer returns a copy of a stored partition under the names of the table that
// was asked.
func (t partitionTable) answer(stored *Partition) *Partition {
	partition := clone(stored)
	partition.CatalogID, partition.DatabaseName, partition.TableName = t.view.CatalogID, t.view.DatabaseName, t.view.Name

	return partition
}

// valuesKey returns the key a partition is kept under within its table.
func valuesKey(values []string) string {
	escaped := make([]string, len(values))
	for i, value := range values {
		escaped[i] = keyEscaper.Replace(value)
	}

	return strings.Join(escaped, "/")
}

// validateValues checks that values name a partition of the table: one value of
// each partition key.
func validateValues(table *Table, values []string) error {
	if len(table.PartitionKeys) == 0 {
		return invalidInput("Table %s has no partition keys", table.Name)
	}

	if len(values) != len(table.PartitionKeys) {
		return invalidInput("A partition of table %s takes %d values, not %d", table.Name, len(table.PartitionKeys), len(values))
	}

	for _, value := range values {
		if value == "" || utf8.RuneCountInString(value) > maxValueLength {
			return invalidInput("A partition value has 1 to %d characters", maxValueLength)
		}
	}

	return nil
}

// findPartitionLocked returns the stored partition with those values. A partition
// made before the partition keys of its table changed is still found by its
// values.
func (s *MemoryStorage) findPartitionLocked(table partitionTable, values []string) (*Partition, error) {
	if partition, ok := s.Partitions[table.key][valuesKey(values)]; ok {
		return partition, nil
	}

	if err := validateValues(table.view, values); err != nil {
		return nil, err
	}

	return nil, notFound("Partition of values %q not found", values)
}

// putPartitionLocked stores a partition of the table.
func (s *MemoryStorage) putPartitionLocked(table partitionTable, partition *Partition) {
	if s.Partitions[table.key] == nil {
		s.Partitions[table.key] = map[string]*Partition{}
	}

	s.Partitions[table.key][valuesKey(partition.Values)] = partition

	s.saveLocked()
}

// CreatePartition adds a partition to the table.
func (s *MemoryStorage) CreatePartition(_ context.Context, catalogID, databaseName, tableName string, input *PartitionInput) error {
	if input == nil {
		return invalidInput("PartitionInput is required")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	table, err := s.partitionTableLocked(catalogID, databaseName, tableName)
	if err != nil {
		return err
	}

	if err := validateValues(table.view, input.Values); err != nil {
		return err
	}

	if _, exists := s.Partitions[table.key][valuesKey(input.Values)]; exists {
		return &Error{Code: errAlreadyExists, Message: "Partition already exists"}
	}

	// The partition is that of the table that holds it, whose names are stored.
	stored := s.Tables[table.key]
	s.putPartitionLocked(table, &Partition{
		PartitionInput: *clone(input),
		CatalogID:      stored.CatalogID,
		DatabaseName:   stored.DatabaseName,
		TableName:      stored.Name,
		CreationTime:   now(),
	})

	return nil
}

// GetPartition returns the partition with those values.
func (s *MemoryStorage) GetPartition(_ context.Context, catalogID, databaseName, tableName string, values []string) (*Partition, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	table, err := s.partitionTableLocked(catalogID, databaseName, tableName)
	if err != nil {
		return nil, err
	}

	partition, err := s.findPartitionLocked(table, values)
	if err != nil {
		return nil, err
	}

	return table.answer(partition), nil
}

// BatchGetPartition returns the partitions with the values of keys that exist,
// each once.
func (s *MemoryStorage) BatchGetPartition(_ context.Context, catalogID, databaseName, tableName string, keys [][]string) ([]*Partition, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	table, err := s.partitionTableLocked(catalogID, databaseName, tableName)
	if err != nil {
		return nil, err
	}

	partitions := []*Partition{}
	asked := map[string]bool{}

	for _, values := range keys {
		partition, err := s.findPartitionLocked(table, values)

		var glueErr *Error

		switch {
		case errors.As(err, &glueErr) && glueErr.Code == errEntityNotFound:
			continue
		case err != nil:
			return nil, err
		}

		if key := valuesKey(values); !asked[key] {
			asked[key] = true

			partitions = append(partitions, table.answer(partition))
		}
	}

	return partitions, nil
}

// GetPartitions returns a page of the partitions of the table that the request
// selects, in the order of their values.
func (s *MemoryStorage) GetPartitions(_ context.Context, req *GetPartitionsInput) ([]*Partition, string, error) {
	size, err := pageSizeUpTo(req.MaxResults, maxPartitionPage)
	if err != nil {
		return nil, "", err
	}

	segment, err := segmentAsked(req.Segment)
	if err != nil {
		return nil, "", err
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	table, err := s.partitionTableLocked(req.CatalogID, req.DatabaseName, req.TableName)
	if err != nil {
		return nil, "", err
	}

	matches, err := partitionMatcher(req.Expression, table.view.PartitionKeys)
	if err != nil {
		return nil, "", err
	}

	selected := map[string]*Partition{}

	for key, partition := range s.Partitions[table.key] {
		if segmentOf(key, segment.TotalSegments) == int64(segment.SegmentNumber) && matches(partition.Values) {
			selected[key] = partition
		}
	}

	list := fmt.Sprintf("partitions of %s matching %q in segment %d of %d",
		tableKey(req.CatalogID, req.DatabaseName, req.TableName), req.Expression, segment.SegmentNumber, segment.TotalSegments)

	page, next, err := pageOf(selected, list, cmp.Or(size, maxPartitionPage), req.NextToken)
	if err != nil {
		return nil, "", err
	}

	for i, partition := range page {
		page[i] = table.answer(partition)

		if req.ExcludeColumnSchema && page[i].StorageDescriptor != nil {
			page[i].StorageDescriptor.Columns = nil
		}
	}

	return page, next, nil
}

// segmentAsked returns the segment a GetPartitions asks for: the only one of
// one when it names none.
func segmentAsked(segment *Segment) (Segment, error) {
	if segment == nil {
		return Segment{TotalSegments: 1}, nil
	}

	if segment.TotalSegments < 1 || segment.TotalSegments > maxSegments ||
		segment.SegmentNumber < 0 || segment.SegmentNumber >= segment.TotalSegments {
		return Segment{}, invalidInput("A Segment has 1 to %d segments, numbered from 0", maxSegments)
	}

	return *segment, nil
}

// segmentOf returns the segment of total that the partition of that key is in.
func segmentOf(key string, total int32) int64 {
	hash := fnv.New32a()
	_, _ = hash.Write([]byte(key))

	return int64(hash.Sum32()) % int64(total)
}

// UpdatePartition replaces the partition with those values. Its values cannot be
// changed.
func (s *MemoryStorage) UpdatePartition(_ context.Context, catalogID, databaseName, tableName string, values []string, input *PartitionInput) error {
	if input == nil {
		return invalidInput("PartitionInput is required")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	table, err := s.partitionTableLocked(catalogID, databaseName, tableName)
	if err != nil {
		return err
	}

	partition, err := s.findPartitionLocked(table, values)
	if err != nil {
		return err
	}

	if len(input.Values) > 0 && !slices.Equal(input.Values, partition.Values) {
		return invalidInput("The values of a partition cannot be changed")
	}

	next := *partition
	next.PartitionInput = *clone(input)
	next.Values = partition.Values

	s.putPartitionLocked(table, &next)

	return nil
}

// DeletePartition removes the partition with those values.
func (s *MemoryStorage) DeletePartition(_ context.Context, catalogID, databaseName, tableName string, values []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	table, err := s.partitionTableLocked(catalogID, databaseName, tableName)
	if err != nil {
		return err
	}

	if _, err := s.findPartitionLocked(table, values); err != nil {
		return err
	}

	delete(s.Partitions[table.key], valuesKey(values))

	s.saveLocked()

	return nil
}
