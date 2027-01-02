package glue

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/sivchari/kumo/internal/service"
)

// DispatchAction routes Glue requests based on the X-Amz-Target header.
func (s *Service) DispatchAction(w http.ResponseWriter, r *http.Request) {
	target := r.Header.Get("X-Amz-Target")
	if target == "" {
		writeError(w, errInvalidInput, "Missing X-Amz-Target header", http.StatusBadRequest)

		return
	}

	// Extract operation from target (e.g., "AWSGlue.CreateDatabase").
	parts := strings.Split(target, ".")
	if len(parts) != 2 {
		writeError(w, errInvalidInput, "Invalid X-Amz-Target header", http.StatusBadRequest)

		return
	}

	operation := parts[1]

	handler, ok := s.actionHandlers()[operation]
	if !ok {
		writeError(w, errInvalidInput, fmt.Sprintf("Unknown operation: %s", operation), http.StatusBadRequest)

		return
	}

	handler(w, r)
}

// actionHandlers returns the operation → handler map.
func (s *Service) actionHandlers() map[string]http.HandlerFunc {
	return map[string]http.HandlerFunc{
		"CreateDatabase":          s.CreateDatabase,
		"GetDatabase":             s.GetDatabase,
		"GetDatabases":            s.GetDatabases,
		"UpdateDatabase":          s.UpdateDatabase,
		"DeleteDatabase":          s.DeleteDatabase,
		"CreateTable":             s.CreateTable,
		"GetTable":                s.GetTable,
		"GetTables":               s.GetTables,
		"UpdateTable":             s.UpdateTable,
		"DeleteTable":             s.DeleteTable,
		"BatchDeleteTable":        s.BatchDeleteTable,
		"GetTableVersion":         s.GetTableVersion,
		"GetTableVersions":        s.GetTableVersions,
		"DeleteTableVersion":      s.DeleteTableVersion,
		"BatchDeleteTableVersion": s.BatchDeleteTableVersion,
		"CreatePartitionIndex":    s.CreatePartitionIndex,
		"GetPartitionIndexes":     s.GetPartitionIndexes,
		"DeletePartitionIndex":    s.DeletePartitionIndex,
		"CreatePartition":         s.CreatePartition,
		"BatchCreatePartition":    s.BatchCreatePartition,
		"GetPartition":            s.GetPartition,
		"BatchGetPartition":       s.BatchGetPartition,
		"GetPartitions":           s.GetPartitions,
		"UpdatePartition":         s.UpdatePartition,
		"BatchUpdatePartition":    s.BatchUpdatePartition,
		"DeletePartition":         s.DeletePartition,
		"BatchDeletePartition":    s.BatchDeletePartition,
		"CreateJob":               s.CreateJob,
		"DeleteJob":               s.DeleteJob,
		"StartJobRun":             s.StartJobRun,
		"GetTags":                 s.GetTags,
		"TagResource":             s.TagResource,
		"UntagResource":           s.UntagResource,
	}
}

// serve decodes the request of an operation, runs it and writes what it answers.
func serve[In any](w http.ResponseWriter, r *http.Request, run func(context.Context, *In) (any, error)) {
	var req In
	if err := service.ReadJSONRequest(r, &req); err != nil {
		writeError(w, errInvalidInput, "Invalid request body", http.StatusBadRequest)

		return
	}

	out, err := run(r.Context(), &req)
	if err != nil {
		handleStorageError(w, err)

		return
	}

	writeJSONResponse(w, out)
}

// required refuses a request that leaves one of the values empty. Each pair is
// the name of a member and its value.
func required(pairs ...string) error {
	for i := 0; i+1 < len(pairs); i += 2 {
		if pairs[i+1] == "" {
			return invalidInput("%s is required", pairs[i])
		}
	}

	return nil
}

// CreateDatabase handles the CreateDatabase operation.
func (s *Service) CreateDatabase(w http.ResponseWriter, r *http.Request) {
	serve(w, r, func(ctx context.Context, req *CreateDatabaseInput) (any, error) {
		if req.DatabaseInput == nil {
			return nil, invalidInput("DatabaseInput is required")
		}

		req.DatabaseInput.Tags = req.Tags

		if err := s.storage.CreateDatabase(ctx, req.CatalogID, req.DatabaseInput); err != nil {
			return nil, fmt.Errorf("create database: %w", err)
		}

		return struct{}{}, nil
	})
}

// GetDatabase handles the GetDatabase operation.
func (s *Service) GetDatabase(w http.ResponseWriter, r *http.Request) {
	serve(w, r, func(ctx context.Context, req *GetDatabaseInput) (any, error) {
		if err := required("Name", req.Name); err != nil {
			return nil, err
		}

		db, err := s.storage.GetDatabase(ctx, req.CatalogID, req.Name)
		if err != nil {
			return nil, fmt.Errorf("get database: %w", err)
		}

		return GetDatabaseOutput{Database: db}, nil
	})
}

// GetDatabases handles the GetDatabases operation.
func (s *Service) GetDatabases(w http.ResponseWriter, r *http.Request) {
	serve(w, r, func(ctx context.Context, req *GetDatabasesInput) (any, error) {
		size, err := pageSize(req.MaxResults)
		if err != nil {
			return nil, err
		}

		databases, nextToken, err := s.storage.GetDatabases(ctx, req.CatalogID, size, req.NextToken)
		if err != nil {
			return nil, fmt.Errorf("get databases: %w", err)
		}

		return GetDatabasesOutput{DatabaseList: databases, NextToken: nextToken}, nil
	})
}

// UpdateDatabase handles the UpdateDatabase operation.
func (s *Service) UpdateDatabase(w http.ResponseWriter, r *http.Request) {
	serve(w, r, func(ctx context.Context, req *UpdateDatabaseInput) (any, error) {
		if err := required("Name", req.Name); err != nil {
			return nil, err
		}

		if err := s.storage.UpdateDatabase(ctx, req.CatalogID, req.Name, req.DatabaseInput); err != nil {
			return nil, fmt.Errorf("update database: %w", err)
		}

		return struct{}{}, nil
	})
}

// DeleteDatabase handles the DeleteDatabase operation.
func (s *Service) DeleteDatabase(w http.ResponseWriter, r *http.Request) {
	serve(w, r, func(ctx context.Context, req *DeleteDatabaseInput) (any, error) {
		if err := required("Name", req.Name); err != nil {
			return nil, err
		}

		if err := s.storage.DeleteDatabase(ctx, req.CatalogID, req.Name); err != nil {
			return nil, fmt.Errorf("delete database: %w", err)
		}

		return struct{}{}, nil
	})
}

// CreateTable handles the CreateTable operation.
func (s *Service) CreateTable(w http.ResponseWriter, r *http.Request) {
	serve(w, r, func(ctx context.Context, req *CreateTableInput) (any, error) {
		if err := required("DatabaseName", req.DatabaseName); err != nil {
			return nil, err
		}

		input := req.TableInput

		if req.OpenTableFormatInput != nil {
			var err error

			input, err = s.icebergTable(ctx, req)
			if err != nil {
				return nil, err
			}
		}

		if input == nil {
			return nil, invalidInput("TableInput is required")
		}

		input.PartitionIndexes = req.PartitionIndexes

		if err := s.storage.CreateTable(ctx, req.CatalogID, req.DatabaseName, input); err != nil {
			return nil, fmt.Errorf("create table: %w", err)
		}

		return struct{}{}, nil
	})
}

// GetTable handles the GetTable operation.
func (s *Service) GetTable(w http.ResponseWriter, r *http.Request) {
	serve(w, r, func(ctx context.Context, req *GetTableInput) (any, error) {
		if err := required("DatabaseName", req.DatabaseName, "Name", req.Name); err != nil {
			return nil, err
		}

		table, err := s.storage.GetTable(ctx, req.CatalogID, req.DatabaseName, req.Name)
		if err != nil {
			return nil, fmt.Errorf("get table: %w", err)
		}

		return GetTableOutput{Table: table}, nil
	})
}

// GetTables handles the GetTables operation.
func (s *Service) GetTables(w http.ResponseWriter, r *http.Request) {
	serve(w, r, func(ctx context.Context, req *GetTablesInput) (any, error) {
		if err := required("DatabaseName", req.DatabaseName); err != nil {
			return nil, err
		}

		size, err := pageSize(req.MaxResults)
		if err != nil {
			return nil, err
		}

		tables, nextToken, err := s.storage.GetTables(ctx, req.CatalogID, req.DatabaseName, size, req.NextToken, WithExpression(req.Expression))
		if err != nil {
			return nil, fmt.Errorf("get tables: %w", err)
		}

		return GetTablesOutput{TableList: tables, NextToken: nextToken}, nil
	})
}

// UpdateTable handles the UpdateTable operation.
func (s *Service) UpdateTable(w http.ResponseWriter, r *http.Request) {
	serve(w, r, func(ctx context.Context, req *UpdateTableInput) (any, error) {
		if err := required("DatabaseName", req.DatabaseName); err != nil {
			return nil, err
		}

		err := s.storage.UpdateTable(ctx, req.CatalogID, req.DatabaseName, req.TableInput, req.VersionID, req.SkipArchive)
		if err != nil {
			return nil, fmt.Errorf("update table: %w", err)
		}

		return struct{}{}, nil
	})
}

// DeleteTable handles the DeleteTable operation.
func (s *Service) DeleteTable(w http.ResponseWriter, r *http.Request) {
	serve(w, r, func(ctx context.Context, req *DeleteTableInput) (any, error) {
		if err := required("DatabaseName", req.DatabaseName, "Name", req.Name); err != nil {
			return nil, err
		}

		if err := s.storage.DeleteTable(ctx, req.CatalogID, req.DatabaseName, req.Name); err != nil {
			return nil, fmt.Errorf("delete table: %w", err)
		}

		return struct{}{}, nil
	})
}

// CreateJob handles the CreateJob operation.
func (s *Service) CreateJob(w http.ResponseWriter, r *http.Request) {
	serve(w, r, func(ctx context.Context, req *CreateJobInput) (any, error) {
		job, err := s.storage.CreateJob(ctx, req)
		if err != nil {
			return nil, fmt.Errorf("create job: %w", err)
		}

		return CreateJobOutput{Name: job.Name}, nil
	})
}

// DeleteJob handles the DeleteJob operation.
func (s *Service) DeleteJob(w http.ResponseWriter, r *http.Request) {
	serve(w, r, func(ctx context.Context, req *DeleteJobInput) (any, error) {
		if err := required("JobName", req.JobName); err != nil {
			return nil, err
		}

		if err := s.storage.DeleteJob(ctx, req.JobName); err != nil {
			return nil, fmt.Errorf("delete job: %w", err)
		}

		return DeleteJobOutput(*req), nil
	})
}

// StartJobRun handles the StartJobRun operation.
func (s *Service) StartJobRun(w http.ResponseWriter, r *http.Request) {
	serve(w, r, func(ctx context.Context, req *StartJobRunInput) (any, error) {
		if err := required("JobName", req.JobName); err != nil {
			return nil, err
		}

		jobRun, err := s.storage.StartJobRun(ctx, req)
		if err != nil {
			return nil, fmt.Errorf("start job run: %w", err)
		}

		return StartJobRunOutput{JobRunID: jobRun.ID}, nil
	})
}

// GetTags handles the GetTags operation.
func (s *Service) GetTags(w http.ResponseWriter, r *http.Request) {
	serve(w, r, func(ctx context.Context, req *GetTagsInput) (any, error) {
		tags, err := s.storage.GetTags(ctx, req.ResourceArn)
		if err != nil {
			return nil, fmt.Errorf("get tags: %w", err)
		}

		return GetTagsOutput{Tags: tags}, nil
	})
}

// TagResource handles the TagResource operation.
func (s *Service) TagResource(w http.ResponseWriter, r *http.Request) {
	serve(w, r, func(ctx context.Context, req *TagResourceInput) (any, error) {
		if err := s.storage.TagResource(ctx, req.ResourceArn, req.TagsToAdd); err != nil {
			return nil, fmt.Errorf("tag resource: %w", err)
		}

		return struct{}{}, nil
	})
}

// UntagResource handles the UntagResource operation.
func (s *Service) UntagResource(w http.ResponseWriter, r *http.Request) {
	serve(w, r, func(ctx context.Context, req *UntagResourceInput) (any, error) {
		if err := s.storage.UntagResource(ctx, req.ResourceArn, req.TagsToRemove); err != nil {
			return nil, fmt.Errorf("untag resource: %w", err)
		}

		return struct{}{}, nil
	})
}

// writeJSONResponse writes a JSON response with HTTP 200 OK.
func writeJSONResponse(w http.ResponseWriter, v any) {
	service.WriteJSONResponse(w, service.ContentTypeJSON, v)
}

// writeError writes an error response.
func writeError(w http.ResponseWriter, code, message string, status int) {
	service.WriteJSONError(w, service.ContentTypeJSON, code, message, status)
}

// handleStorageError handles storage errors and writes appropriate response.
// Glue answers every refusal with HTTP 400.
func handleStorageError(w http.ResponseWriter, err error) {
	var glueErr *Error
	if errors.As(err, &glueErr) {
		writeError(w, glueErr.Code, glueErr.Message, http.StatusBadRequest)

		return
	}

	writeError(w, "InternalServiceError", "Internal server error", http.StatusInternalServerError)
}
