package dynamodb

import "time"

// ExportStatus values.
const (
	exportStatusInProgress = "IN_PROGRESS"
	exportStatusCompleted  = "COMPLETED"
	exportStatusFailed     = "FAILED"
)

// ExportFormat values.
const (
	exportFormatDynamoDBJSON = "DYNAMODB_JSON"
	exportFormatIon          = "ION"
)

// ExportType values.
const (
	exportTypeFull        = "FULL_EXPORT"
	exportTypeIncremental = "INCREMENTAL_EXPORT"
)

// S3SseAlgorithm values.
const (
	sseAlgorithmAES256 = "AES256"
	sseAlgorithmKMS    = "KMS"
)

// Error codes of the export and import operations.
const (
	errCodeExportNotFound    = "ExportNotFoundException"
	errCodeExportConflict    = "ExportConflictException"
	errCodeInvalidExportTime = "InvalidExportTimeException"
	errCodePITRUnavailable   = "PointInTimeRecoveryUnavailableException"
	errCodeImportNotFound    = "ImportNotFoundException"
	errCodeImportConflict    = "ImportConflictException"
	errCodeResourceInUse     = "ResourceInUseException"
)

// Failure codes and messages an export or import records.
const (
	failureCodeS3NoSuchBucket      = "S3NoSuchBucket"
	failureCodeS3NoSuchKey         = "S3NoSuchKey"
	failureCodeItemValidationError = "ItemValidationError"
	failureCodeInternalServerError = "InternalServerError"

	failureMessageNoSuchBucket        = "The specified bucket does not exist (Service: Amazon S3; Status Code: 404; Error Code: NoSuchBucket)"
	failureMessageNoSuchKey           = "The specified key does not exist (Service: Amazon S3; Status Code: 404; Error Code: NoSuchKey)"
	failureMessageItemValidationError = "Some of the items failed validation checks and were not imported. " +
		"Please check CloudWatch error logs for more details."
	failureMessageNoObjectStore = "Amazon S3 is not available"
	failureMessageInterrupted   = "kumo stopped before the task finished"
)

// Export is a table export to S3 and the outcome of writing it.
//
// The exported data is the table as it stood when the export was requested:
// kumo keeps no write history to export an earlier ExportTime from.
type Export struct {
	ARN         string
	ClientToken string
	// Fingerprint identifies the request parameters, so a repeated ClientToken
	// can be told from a reused one.
	Fingerprint string
	Status      string
	Type        string
	Format      string
	TableARN    string
	TableID     string
	StartTime   time.Time
	// EndTime is the zero time while the export is in progress.
	EndTime    time.Time
	ExportTime time.Time

	S3Bucket       string
	S3BucketOwner  string
	S3Prefix       string
	S3SseAlgorithm string
	S3SseKmsKeyID  string

	// Manifest is the S3 key of manifest-summary.json, set once the export completed.
	Manifest        string
	FailureCode     string
	FailureMessage  string
	ItemCount       int64
	BilledSizeBytes int64
}

// exportManifestSummary is the manifest-summary.json an export writes.
type exportManifestSummary struct {
	Version            string  `json:"version"`
	ExportArn          string  `json:"exportArn"`
	StartTime          string  `json:"startTime"`
	EndTime            string  `json:"endTime"`
	TableArn           string  `json:"tableArn"`
	TableID            string  `json:"tableId"`
	ExportTime         string  `json:"exportTime"`
	S3Bucket           string  `json:"s3Bucket"`
	S3Prefix           *string `json:"s3Prefix"`
	S3SseAlgorithm     string  `json:"s3SseAlgorithm"`
	S3SseKmsKeyID      *string `json:"s3SseKmsKeyId"`
	ManifestFilesS3Key string  `json:"manifestFilesS3Key"`
	BilledSizeBytes    int64   `json:"billedSizeBytes"`
	ItemCount          int64   `json:"itemCount"`
	OutputFormat       string  `json:"outputFormat"`
}

// exportManifestFile is a line of manifest-files.json.
type exportManifestFile struct {
	ItemCount     int64  `json:"itemCount"`
	MD5Checksum   string `json:"md5Checksum"`
	ETag          string `json:"etag"`
	DataFileS3Key string `json:"dataFileS3Key"`
}
