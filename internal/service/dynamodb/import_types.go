package dynamodb

import "time"

// ImportStatus values. CANCELLING and CANCELLED are not used: kumo has no
// operation that cancels an import.
const (
	importStatusInProgress = "IN_PROGRESS"
	importStatusCompleted  = "COMPLETED"
	importStatusFailed     = "FAILED"
)

// InputFormat values.
const (
	inputFormatDynamoDBJSON = "DYNAMODB_JSON"
	inputFormatIon          = "ION"
	inputFormatCSV          = "CSV"
)

// InputCompressionType values.
const (
	compressionNone = "NONE"
	compressionGzip = "GZIP"
	compressionZstd = "ZSTD"
)

// statusCreating is the status of a table while an import fills it.
const statusCreating = "CREATING"

// importLogGroupName is the CloudWatch log group AWS reports for imports.
const importLogGroupName = "/aws-dynamodb/imports"

// Import is a table import from S3 and the outcome of reading it.
type Import struct {
	ARN         string
	ClientToken string
	// Fingerprint identifies the request parameters, so a repeated ClientToken
	// can be told from a reused one.
	Fingerprint string
	Status      string

	TableName string
	TableARN  string
	TableID   string

	Source      S3BucketSource
	InputFormat string
	Compression string
	Options     *InputFormatOptions
	// Params is the table description the request carried, echoed back as sent.
	Params        TableCreationParameters
	LogGroupARN   string
	StartTime     time.Time
	EndTime       time.Time
	ErrorCount    int64
	ProcessedSize int64
	ProcessedItem int64
	ImportedItem  int64

	FailureCode    string
	FailureMessage string
}
