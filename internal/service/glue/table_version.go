package glue

import (
	"context"
	"errors"
	"fmt"
	"net/http"
)

// maxBatchDeletes is the most tables or versions one batch may delete.
const maxBatchDeletes = 100

// GetTableVersion handles the GetTableVersion operation.
func (s *Service) GetTableVersion(w http.ResponseWriter, r *http.Request) {
	serve(w, r, func(ctx context.Context, req *TableVersionInput) (any, error) {
		if err := required("DatabaseName", req.DatabaseName, "TableName", req.TableName); err != nil {
			return nil, err
		}

		version, err := s.storage.GetTableVersion(ctx, req.CatalogID, req.DatabaseName, req.TableName, req.VersionID)
		if err != nil {
			return nil, fmt.Errorf("get table version: %w", err)
		}

		return GetTableVersionOutput{TableVersion: version}, nil
	})
}

// GetTableVersions handles the GetTableVersions operation.
func (s *Service) GetTableVersions(w http.ResponseWriter, r *http.Request) {
	serve(w, r, func(ctx context.Context, req *GetTableVersionsInput) (any, error) {
		if err := required("DatabaseName", req.DatabaseName, "TableName", req.TableName); err != nil {
			return nil, err
		}

		size, err := pageSize(req.MaxResults)
		if err != nil {
			return nil, err
		}

		versions, nextToken, err := s.storage.GetTableVersions(ctx, req.CatalogID, req.DatabaseName, req.TableName, size, req.NextToken)
		if err != nil {
			return nil, fmt.Errorf("get table versions: %w", err)
		}

		return GetTableVersionsOutput{TableVersions: versions, NextToken: nextToken}, nil
	})
}

// DeleteTableVersion handles the DeleteTableVersion operation.
func (s *Service) DeleteTableVersion(w http.ResponseWriter, r *http.Request) {
	serve(w, r, func(ctx context.Context, req *TableVersionInput) (any, error) {
		err := required("DatabaseName", req.DatabaseName, "TableName", req.TableName, "VersionId", req.VersionID)
		if err != nil {
			return nil, err
		}

		if err := s.storage.DeleteTableVersion(ctx, req.CatalogID, req.DatabaseName, req.TableName, req.VersionID); err != nil {
			return nil, fmt.Errorf("delete table version: %w", err)
		}

		return struct{}{}, nil
	})
}

// BatchDeleteTable handles the BatchDeleteTable operation.
func (s *Service) BatchDeleteTable(w http.ResponseWriter, r *http.Request) {
	serve(w, r, func(ctx context.Context, req *BatchDeleteTableInput) (any, error) {
		if err := required("DatabaseName", req.DatabaseName); err != nil {
			return nil, err
		}

		failed, err := each(req.TablesToDelete, maxBatchDeletes, func(name string) error {
			return s.storage.DeleteTable(ctx, req.CatalogID, req.DatabaseName, name)
		})
		if err != nil {
			return nil, err
		}

		out := BatchDeleteTableOutput{Errors: []TableError{}}
		for _, f := range failed {
			out.Errors = append(out.Errors, TableError{TableName: f.item, ErrorDetail: f.detail})
		}

		return out, nil
	})
}

// BatchDeleteTableVersion handles the BatchDeleteTableVersion operation.
func (s *Service) BatchDeleteTableVersion(w http.ResponseWriter, r *http.Request) {
	serve(w, r, func(ctx context.Context, req *BatchDeleteTableVersionInput) (any, error) {
		if err := required("DatabaseName", req.DatabaseName, "TableName", req.TableName); err != nil {
			return nil, err
		}

		failed, err := each(req.VersionIDs, maxBatchDeletes, func(id string) error {
			return s.storage.DeleteTableVersion(ctx, req.CatalogID, req.DatabaseName, req.TableName, id)
		})
		if err != nil {
			return nil, err
		}

		out := BatchDeleteTableVersionOutput{Errors: []TableError{}}
		for _, f := range failed {
			out.Errors = append(out.Errors, TableError{TableName: req.TableName, VersionID: f.item, ErrorDetail: f.detail})
		}

		return out, nil
	})
}

// failure is an item of a batch that was refused.
type failure[T any] struct {
	item   T
	detail ErrorDetail
}

// each runs a batch of at most limit items one by one and returns those that
// were refused.
func each[T any](items []T, limit int, run func(T) error) ([]failure[T], error) {
	if len(items) > limit {
		return nil, invalidInput("A batch holds at most %d items", limit)
	}

	var failed []failure[T]

	for _, item := range items {
		err := run(item)
		if err == nil {
			continue
		}

		var glueErr *Error
		if !errors.As(err, &glueErr) {
			return nil, fmt.Errorf("batch: %w", err)
		}

		failed = append(failed, failure[T]{item: item, detail: ErrorDetail{ErrorCode: glueErr.Code, ErrorMessage: glueErr.Message}})
	}

	return failed, nil
}
