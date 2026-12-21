package dynamodb

import "net/http"

// UpdateContinuousBackups handles the UpdateContinuousBackups action.
func (s *Service) UpdateContinuousBackups(w http.ResponseWriter, r *http.Request) {
	var req UpdateContinuousBackupsRequest
	if !decodeDynamoDBRequest(w, r, &req) {
		return
	}

	if !requireDynamoDBField(w, req.TableName == "", "TableName is required") ||
		!requireDynamoDBField(w, req.PointInTimeRecoverySpecification == nil,
			"PointInTimeRecoverySpecification is required") {
		return
	}

	desc, err := s.storage.UpdateContinuousBackups(r.Context(), &req)
	if err != nil {
		writeStorageError(w, err)

		return
	}

	writeJSONResponse(w, UpdateContinuousBackupsResponse{ContinuousBackupsDescription: *desc})
}

// ExportTableToPointInTime handles the ExportTableToPointInTime action.
func (s *Service) ExportTableToPointInTime(w http.ResponseWriter, r *http.Request) {
	var req ExportTableToPointInTimeRequest
	if !decodeDynamoDBRequest(w, r, &req) {
		return
	}

	if !requireDynamoDBField(w, req.TableArn == "", "TableArn is required") ||
		!requireDynamoDBField(w, req.S3Bucket == "", "S3Bucket is required") {
		return
	}

	desc, err := s.storage.ExportTableToPointInTime(r.Context(), &req)
	if err != nil {
		writeStorageError(w, err)

		return
	}

	writeJSONResponse(w, ExportTableToPointInTimeResponse{ExportDescription: *desc})
}

// DescribeExport handles the DescribeExport action.
func (s *Service) DescribeExport(w http.ResponseWriter, r *http.Request) {
	var req DescribeExportRequest
	if !decodeDynamoDBRequest(w, r, &req) {
		return
	}

	if !requireDynamoDBField(w, req.ExportArn == "", "ExportArn is required") {
		return
	}

	desc, err := s.storage.DescribeExport(r.Context(), req.ExportArn)
	if err != nil {
		writeStorageError(w, err)

		return
	}

	writeJSONResponse(w, DescribeExportResponse{ExportDescription: *desc})
}

// ListExports handles the ListExports action.
func (s *Service) ListExports(w http.ResponseWriter, r *http.Request) {
	var req ListExportsRequest
	if !decodeDynamoDBRequest(w, r, &req) {
		return
	}

	summaries, next, err := s.storage.ListExports(r.Context(), &req)
	if err != nil {
		writeStorageError(w, err)

		return
	}

	writeJSONResponse(w, ListExportsResponse{ExportSummaries: summaries, NextToken: next})
}

// ImportTable handles the ImportTable action.
func (s *Service) ImportTable(w http.ResponseWriter, r *http.Request) {
	var req ImportTableRequest
	if !decodeDynamoDBRequest(w, r, &req) {
		return
	}

	if !requireDynamoDBField(w, req.InputFormat == "", "InputFormat is required") ||
		!requireDynamoDBField(w, req.S3BucketSource == nil || req.S3BucketSource.S3Bucket == "", "S3BucketSource.S3Bucket is required") ||
		!requireDynamoDBField(w, req.TableCreationParameters == nil, "TableCreationParameters is required") {
		return
	}

	desc, err := s.storage.ImportTable(r.Context(), &req)
	if err != nil {
		writeStorageError(w, err)

		return
	}

	writeJSONResponse(w, ImportTableResponse{ImportTableDescription: *desc})
}

// DescribeImport handles the DescribeImport action.
func (s *Service) DescribeImport(w http.ResponseWriter, r *http.Request) {
	var req DescribeImportRequest
	if !decodeDynamoDBRequest(w, r, &req) {
		return
	}

	if !requireDynamoDBField(w, req.ImportArn == "", "ImportArn is required") {
		return
	}

	desc, err := s.storage.DescribeImport(r.Context(), req.ImportArn)
	if err != nil {
		writeStorageError(w, err)

		return
	}

	writeJSONResponse(w, DescribeImportResponse{ImportTableDescription: *desc})
}

// ListImports handles the ListImports action.
func (s *Service) ListImports(w http.ResponseWriter, r *http.Request) {
	var req ListImportsRequest
	if !decodeDynamoDBRequest(w, r, &req) {
		return
	}

	summaries, next, err := s.storage.ListImports(r.Context(), &req)
	if err != nil {
		writeStorageError(w, err)

		return
	}

	writeJSONResponse(w, ListImportsResponse{ImportSummaryList: summaries, NextToken: next})
}
