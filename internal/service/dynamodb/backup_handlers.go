package dynamodb

import (
	"errors"
	"net/http"
	"net/url"

	"github.com/sivchari/kumo/internal/service"
)

// endpointCachePeriodMinutes is how long a client may cache the endpoint
// DescribeEndpoints reports (24 hours, the value AWS returns).
const endpointCachePeriodMinutes = 24 * 60

// CreateBackup handles the CreateBackup action.
func (s *Service) CreateBackup(w http.ResponseWriter, r *http.Request) {
	var req CreateBackupRequest
	if !decodeDynamoDBRequest(w, r, &req) {
		return
	}

	if !requireDynamoDBField(w, req.TableName == "", "TableName is required") ||
		!requireDynamoDBField(w, req.BackupName == "", "BackupName is required") {
		return
	}

	details, err := s.storage.CreateBackup(r.Context(), req.TableName, req.BackupName)
	if err != nil {
		writeStorageError(w, err)

		return
	}

	writeJSONResponse(w, CreateBackupResponse{BackupDetails: *details})
}

// DeleteBackup handles the DeleteBackup action.
func (s *Service) DeleteBackup(w http.ResponseWriter, r *http.Request) {
	var req DeleteBackupRequest
	if !decodeDynamoDBRequest(w, r, &req) {
		return
	}

	if !requireDynamoDBField(w, req.BackupArn == "", "BackupArn is required") {
		return
	}

	desc, err := s.storage.DeleteBackup(r.Context(), req.BackupArn)
	if err != nil {
		writeStorageError(w, err)

		return
	}

	writeJSONResponse(w, DeleteBackupResponse{BackupDescription: *desc})
}

// DescribeBackup handles the DescribeBackup action.
func (s *Service) DescribeBackup(w http.ResponseWriter, r *http.Request) {
	var req DescribeBackupRequest
	if !decodeDynamoDBRequest(w, r, &req) {
		return
	}

	if !requireDynamoDBField(w, req.BackupArn == "", "BackupArn is required") {
		return
	}

	desc, err := s.storage.DescribeBackup(r.Context(), req.BackupArn)
	if err != nil {
		writeStorageError(w, err)

		return
	}

	writeJSONResponse(w, DescribeBackupResponse{BackupDescription: *desc})
}

// ListBackups handles the ListBackups action.
func (s *Service) ListBackups(w http.ResponseWriter, r *http.Request) {
	var req ListBackupsRequest
	if !decodeDynamoDBRequest(w, r, &req) {
		return
	}

	summaries, lastEvaluated, err := s.storage.ListBackups(r.Context(), &req)
	if err != nil {
		writeStorageError(w, err)

		return
	}

	writeJSONResponse(w, ListBackupsResponse{
		BackupSummaries:        summaries,
		LastEvaluatedBackupArn: lastEvaluated,
	})
}

// RestoreTableFromBackup handles the RestoreTableFromBackup action.
func (s *Service) RestoreTableFromBackup(w http.ResponseWriter, r *http.Request) {
	var req RestoreTableFromBackupRequest
	if !decodeDynamoDBRequest(w, r, &req) {
		return
	}

	if !requireDynamoDBField(w, req.TargetTableName == "", "TargetTableName is required") ||
		!requireDynamoDBField(w, req.BackupArn == "", "BackupArn is required") {
		return
	}

	table, err := s.storage.RestoreTableFromBackup(r.Context(), &req)
	if err != nil {
		writeStorageError(w, err)

		return
	}

	writeJSONResponse(w, RestoreTableFromBackupResponse{TableDescription: tableToDescription(table)})
}

// DescribeEndpoints handles the DescribeEndpoints action.
//
// It reports the address kumo itself listens on, so an endpoint-discovery
// client that re-targets itself at the answer still reaches kumo.
func (s *Service) DescribeEndpoints(w http.ResponseWriter, _ *http.Request) {
	address := service.BaseURL()
	if u, err := url.Parse(address); err == nil && u.Host != "" {
		address = u.Host
	}

	writeJSONResponse(w, DescribeEndpointsResponse{
		Endpoints: []Endpoint{{
			Address:              address,
			CachePeriodInMinutes: endpointCachePeriodMinutes,
		}},
	})
}

// DescribeTableReplicaAutoScaling handles the DescribeTableReplicaAutoScaling action.
//
// kumo has no global tables, so no table has replicas whose auto scaling could
// be described. AWS answers ResourceNotFoundException both for a table that
// does not exist and for one that replicates nowhere.
func (s *Service) DescribeTableReplicaAutoScaling(w http.ResponseWriter, r *http.Request) {
	var req DescribeTableReplicaAutoScalingRequest
	if !decodeDynamoDBRequest(w, r, &req) {
		return
	}

	if !requireDynamoDBField(w, req.TableName == "", "TableName is required") {
		return
	}

	writeDynamoDBError(w, errCodeResourceNotFound,
		"Global table with name: '"+resolveTableName(req.TableName)+"' does not exist.", http.StatusBadRequest)
}

// writeStorageError writes a storage failure: a coded DynamoDB error as a 400
// and anything else as an internal server error.
func writeStorageError(w http.ResponseWriter, err error) {
	if tErr, ok := errors.AsType[*TableError](err); ok {
		writeDynamoDBError(w, tErr.Code, tErr.Message, http.StatusBadRequest)

		return
	}

	writeDynamoDBError(w, "InternalServerError", "Internal server error", http.StatusInternalServerError)
}
