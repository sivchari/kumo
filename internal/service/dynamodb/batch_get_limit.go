package dynamodb

import (
	"context"
	"fmt"
	"maps"
	"slices"
)

// batchGet reads the items of a BatchGetItem, and leaves the keys that would
// take the answer past maxBatchGetSize unprocessed.
func (s *Service) batchGet(ctx context.Context, requested map[string]KeysAndAttributes) (map[string][]Item, map[string]KeysAndAttributes, error) {
	// Reading everything first refuses an invalid request as a whole.
	responses, err := s.storage.BatchGetItem(ctx, requested)
	if err != nil {
		return nil, nil, fmt.Errorf("batch-get-item failed: %w", err)
	}

	var size int64

	for _, items := range responses {
		for _, item := range items {
			size += itemSize(item)
		}
	}

	if size <= maxBatchGetSize {
		return responses, map[string]KeysAndAttributes{}, nil
	}

	return s.batchGetPage(ctx, requested)
}

// batchGetPage reads the requested keys one at a time, in the order of the
// tables and of the request, until the next item no longer fits. An item is far
// smaller than the limit, so at least one is returned.
func (s *Service) batchGetPage(ctx context.Context, requested map[string]KeysAndAttributes) (map[string][]Item, map[string]KeysAndAttributes, error) {
	responses := make(map[string][]Item, len(requested))
	unprocessed := map[string]KeysAndAttributes{}

	var size int64

	full := false

	for _, table := range slices.Sorted(maps.Keys(requested)) {
		ka := requested[table]
		responses[table] = []Item{}

		for i, key := range ka.Keys {
			var items []Item

			if !full {
				one, err := s.storage.BatchGetItem(ctx, map[string]KeysAndAttributes{table: {Keys: []Item{key}}})
				if err != nil {
					return nil, nil, fmt.Errorf("batch-get-item failed: %w", err)
				}

				items = one[table]
				for _, item := range items {
					size += itemSize(item)
				}

				full = size > maxBatchGetSize
			}

			if full {
				left := ka
				left.Keys = ka.Keys[i:]
				unprocessed[table] = left

				break
			}

			responses[table] = append(responses[table], items...)
		}
	}

	return responses, unprocessed, nil
}
