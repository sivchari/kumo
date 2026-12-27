package dynamodb

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/rand"
	"encoding/base32"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/sivchari/kumo/internal/panics"
)

const (
	exportManifestVersion = "2020-06-30"

	// exportDirectory is the folder under the S3 prefix that holds every export.
	exportDirectory = "AWSDynamoDB"

	// exportItemsPerFile is how many items go into one data file.
	exportItemsPerFile = 50000

	// dataFileNameLength is the length of the random name of a data file.
	dataFileNameLength = 26
	dataFileNameBytes  = 16

	maxExportResults = 25

	// idempotencyWindow is how long a ClientToken keeps naming its task.
	idempotencyWindow = 8 * time.Hour

	// taskListRetention is how long ListExports and ListImports report a task.
	taskListRetention = 90 * 24 * time.Hour

	manifestTimeLayout = "2006-01-02T15:04:05.000Z"

	exportS3BucketMaxLength = 255
	exportS3PrefixMaxLength = 1024
	exportKMSKeyMaxLength   = 2048
	tableARNMaxLength       = 1024
	taskARNMinLength        = 37
	taskARNMaxLength        = 1024

	contentTypeJSON = "application/json"
	contentTypeGzip = "application/gzip"
)

// Patterns as DynamoDB documents them, for the messages that quote them.
const (
	s3BucketPatternText  = `^[a-z0-9A-Z]+[\.\-\w]*[a-z0-9A-Z]+$`
	accountIDPatternText = `[0-9]{12}`
)

var (
	s3BucketPattern  = regexp.MustCompile(`^[a-z0-9A-Z]+[.\-\w]*[a-z0-9A-Z]+$`)
	accountIDPattern = regexp.MustCompile(`^\d{12}$`)
	tableARNPattern  = regexp.MustCompile(`^arn:[^:]+:dynamodb:[^:]*:[^:]*:table/[^/]+$`)
)

// exportParams are the validated parameters of an ExportTableToPointInTime request.
type exportParams struct {
	tableARN     string
	bucket       string
	bucketOwner  string
	prefix       string
	sseAlgorithm string
	kmsKeyID     string
	format       string
	exportType   string
	exportTime   *time.Time
	clientToken  string
	fingerprint  string
	tableName    string
}

// ExportTableToPointInTime starts an export of a table to S3.
//
// The call returns while the export is IN_PROGRESS; the data is written in the
// background and DescribeExport reports the outcome. The export holds the items
// the table had when it was requested, whatever ExportTime says, because kumo
// keeps no history to rebuild an earlier state from.
func (m *MemoryStorage) ExportTableToPointInTime(ctx context.Context, req *ExportTableToPointInTimeRequest) (*ExportDescription, error) {
	params, err := newExportParams(req)
	if err != nil {
		return nil, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	now := time.Now().Truncate(time.Millisecond)

	if existing := m.exportForToken(params.clientToken, now); existing != nil {
		if existing.Fingerprint != params.fingerprint {
			return nil, &TableError{
				Code:    errCodeExportConflict,
				Message: "ClientToken " + params.clientToken + " was already used for a different export request",
			}
		}

		desc := existing.description()

		return &desc, nil
	}

	td, exportTime, err := m.exportableTable(params, now)
	if err != nil {
		return nil, err
	}

	if td.Table.TableID == "" {
		td.Table.TableID = uuid.NewString()
	}

	export := newExport(params, td.Table, now, exportTime)

	m.Exports[export.ARN] = export

	m.saveLocked()

	job := &exportJob{export: *export, items: m.sortedItems(td), store: m.objectStore}

	m.jobs.Add(1)

	go m.runExportJob(context.WithoutCancel(ctx), export.ARN, job)

	desc := export.description()

	return &desc, nil
}

// runExportJob runs job and records its outcome on the export arn names. A job
// that panics fails the export.
func (m *MemoryStorage) runExportJob(ctx context.Context, arn string, job *exportJob) {
	defer m.jobs.Done()
	defer panics.Recover("dynamodb: recording an export panicked", "exportArn", arn)

	var outcome exportOutcome

	if err := panics.Run(func() { outcome = job.run(ctx) }, "dynamodb: export panicked", "exportArn", arn); err != nil {
		outcome = exportOutcome{
			endTime:        time.Now().Truncate(time.Millisecond),
			failureCode:    failureCodeInternalServerError,
			failureMessage: err.Error(),
		}
	}

	m.finishExport(arn, &outcome)
}

// newExport makes the IN_PROGRESS record of an export of table.
func newExport(params *exportParams, table *Table, now, exportTime time.Time) *Export {
	return &Export{
		ARN:            table.TableARN + "/export/" + newTaskID(now),
		ClientToken:    params.clientToken,
		Fingerprint:    params.fingerprint,
		Status:         exportStatusInProgress,
		Type:           params.exportType,
		Format:         params.format,
		TableARN:       table.TableARN,
		TableID:        table.TableID,
		StartTime:      now,
		ExportTime:     exportTime,
		S3Bucket:       params.bucket,
		S3BucketOwner:  params.bucketOwner,
		S3Prefix:       params.prefix,
		S3SseAlgorithm: params.sseAlgorithm,
		S3SseKmsKeyID:  params.kmsKeyID,
	}
}

// exportForToken returns the export a ClientToken still names, or nil.
func (m *MemoryStorage) exportForToken(token string, now time.Time) *Export {
	for _, export := range m.Exports {
		if export.ClientToken == token && now.Sub(export.StartTime) < idempotencyWindow {
			return export
		}
	}

	return nil
}

// exportableTable finds the table an export reads and the instant it reads it
// at, refusing a table without point in time recovery and an ExportTime
// outside the recovery window.
func (m *MemoryStorage) exportableTable(params *exportParams, now time.Time) (*tableData, time.Time, error) {
	td, exists := m.Tables[params.tableName]
	if !exists || td.Table.TableARN != params.tableARN {
		return nil, time.Time{}, &TableError{
			Code:    errCodeTableNotFound,
			Message: "Table not found: " + params.tableName,
		}
	}

	if td.Table.PITR == nil {
		return nil, time.Time{}, &TableError{
			Code:    errCodePITRUnavailable,
			Message: fmt.Sprintf("Point in time recovery is not enabled for table '%s'", params.tableName),
		}
	}

	if params.exportTime == nil {
		return td, now, nil
	}

	earliest := pitrWindowStart(td.Table.PITR, now).Truncate(time.Second)
	if params.exportTime.Before(earliest) || params.exportTime.After(now) {
		return nil, time.Time{}, &TableError{
			Code:    errCodeInvalidExportTime,
			Message: "The specified ExportTime is outside of the point in time recovery window.",
		}
	}

	return td, *params.exportTime, nil
}

// sortedItems copies a table's items in key order.
func (m *MemoryStorage) sortedItems(td *tableData) []Item {
	keys := make([]string, 0, len(td.Items))
	for key := range td.Items {
		keys = append(keys, key)
	}

	sort.Strings(keys)

	items := make([]Item, 0, len(keys))
	for _, key := range keys {
		items = append(items, m.copyItem(td.Items[key]))
	}

	return items
}

// finishExport records the outcome of a background export.
func (m *MemoryStorage) finishExport(arn string, outcome *exportOutcome) {
	m.mu.Lock()
	defer m.mu.Unlock()

	// An export that Drain has already failed stays failed.
	export, exists := m.Exports[arn]
	if !exists || export.Status != exportStatusInProgress {
		return
	}

	export.EndTime = outcome.endTime

	if outcome.failureCode != "" {
		export.Status = exportStatusFailed
		export.FailureCode = outcome.failureCode
		export.FailureMessage = outcome.failureMessage
	} else {
		export.Status = exportStatusCompleted
		export.Manifest = outcome.manifestKey
		export.ItemCount = outcome.itemCount
		export.BilledSizeBytes = outcome.billedSizeBytes
	}

	m.saveLocked()
}

// failInterruptedJobs fails the exports and imports a restart cut short. The
// caller holds the write lock.
func (m *MemoryStorage) failInterruptedJobs() {
	now := time.Now().Truncate(time.Millisecond)

	for _, export := range m.Exports {
		if export.Status == exportStatusInProgress {
			export.Status = exportStatusFailed
			export.EndTime = now
			export.FailureCode = failureCodeInternalServerError
			export.FailureMessage = failureMessageInterrupted
		}
	}

	for _, imp := range m.Imports {
		if imp.Status != importStatusInProgress {
			continue
		}

		imp.Status = importStatusFailed
		imp.EndTime = now
		imp.FailureCode = failureCodeInternalServerError
		imp.FailureMessage = failureMessageInterrupted

		if td, exists := m.Tables[imp.TableName]; exists && td.Table.TableID == imp.TableID {
			td.Table.TableStatus = statusActive
		}
	}
}

// DescribeExport describes an export.
func (m *MemoryStorage) DescribeExport(_ context.Context, exportArn string) (*ExportDescription, error) {
	if err := validateTaskARN("exportArn", exportArn); err != nil {
		return nil, err
	}

	m.mu.RLock()
	defer m.mu.RUnlock()

	export, exists := m.Exports[exportArn]
	if !exists {
		return nil, &TableError{Code: errCodeExportNotFound, Message: "Export not found: " + exportArn}
	}

	desc := export.description()

	return &desc, nil
}

// ListExports lists the exports of the past 90 days in reverse ExportArn order.
//
// The returned token is empty when the page is the last one.
func (m *MemoryStorage) ListExports(_ context.Context, req *ListExportsRequest) ([]ExportSummary, string, error) {
	limit, err := pageLimit("maxResults", req.MaxResults)
	if err != nil {
		return nil, "", err
	}

	after, err := decodePageToken(req.NextToken)
	if err != nil {
		return nil, "", err
	}

	m.mu.RLock()
	defer m.mu.RUnlock()

	arns := make([]string, 0, len(m.Exports))
	oldest := time.Now().Add(-taskListRetention)

	for arn, export := range m.Exports {
		if export.StartTime.After(oldest) && (req.TableArn == "" || export.TableARN == req.TableArn) && (after == "" || arn < after) {
			arns = append(arns, arn)
		}
	}

	sort.Sort(sort.Reverse(sort.StringSlice(arns)))

	var next string

	if len(arns) > limit {
		arns = arns[:limit]
		next = encodePageToken(arns[len(arns)-1])
	}

	summaries := make([]ExportSummary, 0, len(arns))

	for _, arn := range arns {
		export := m.Exports[arn]
		summaries = append(summaries, ExportSummary{
			ExportArn:    export.ARN,
			ExportStatus: export.Status,
			ExportType:   export.Type,
		})
	}

	return summaries, next, nil
}

// description projects an export into the ExportDescription the API returns.
// Fields that only exist once the export finished stay empty before that.
func (e *Export) description() ExportDescription {
	start := epochSeconds(e.StartTime)
	exportTime := epochSeconds(e.ExportTime)

	desc := ExportDescription{
		ExportArn:      e.ARN,
		ExportStatus:   e.Status,
		ExportType:     e.Type,
		ExportFormat:   e.Format,
		ExportTime:     &exportTime,
		StartTime:      &start,
		TableArn:       e.TableARN,
		TableID:        e.TableID,
		ClientToken:    e.ClientToken,
		S3Bucket:       e.S3Bucket,
		S3BucketOwner:  e.S3BucketOwner,
		S3Prefix:       e.S3Prefix,
		S3SseAlgorithm: e.S3SseAlgorithm,
		S3SseKmsKeyID:  e.S3SseKmsKeyID,
	}

	if e.Status == exportStatusInProgress {
		return desc
	}

	end := epochSeconds(e.EndTime)
	desc.EndTime = &end

	if e.Status == exportStatusFailed {
		desc.FailureCode = e.FailureCode
		desc.FailureMessage = e.FailureMessage

		return desc
	}

	itemCount, billedSize := e.ItemCount, e.BilledSizeBytes

	desc.ExportManifest = e.Manifest
	desc.ItemCount = &itemCount
	desc.BilledSizeBytes = &billedSize

	return desc
}

// newExportParams validates an ExportTableToPointInTime request.
func newExportParams(req *ExportTableToPointInTimeRequest) (*exportParams, error) {
	params := &exportParams{
		tableARN:     req.TableArn,
		bucket:       req.S3Bucket,
		bucketOwner:  req.S3BucketOwner,
		prefix:       req.S3Prefix,
		sseAlgorithm: req.S3SseAlgorithm,
		kmsKeyID:     req.S3SseKmsKeyID,
		format:       req.ExportFormat,
		exportType:   req.ExportType,
	}

	if err := params.validateTarget(); err != nil {
		return nil, err
	}

	if err := params.validateOptions(); err != nil {
		return nil, err
	}

	if err := params.applyDefaults(req); err != nil {
		return nil, err
	}

	if err := rejectUnsupportedExportType(req); err != nil {
		return nil, err
	}

	// Exporting every item when a filter asked for some would hand the caller
	// wrong data.
	if req.FilterSpecification != nil {
		return nil, newValidationException("FilterSpecification is not supported by kumo")
	}

	fingerprint, err := json.Marshal(struct {
		TableARN, Bucket, Owner, Prefix, SSE, KMS, Format, Type string
		ExportTime                                              *int64
	}{
		params.tableARN, params.bucket, params.bucketOwner, params.prefix, params.sseAlgorithm, params.kmsKeyID,
		params.format, params.exportType, unixMilli(params.exportTime),
	})
	if err != nil {
		return nil, fmt.Errorf("failed to fingerprint the export request: %w", err)
	}

	params.fingerprint = string(fingerprint)

	return params, nil
}

// validateTarget checks the table and the S3 destination.
func (p *exportParams) validateTarget() *TableError {
	if len(p.tableARN) > tableARNMaxLength || !tableARNPattern.MatchString(p.tableARN) {
		return newValidationException("Invalid TableArn: " + p.tableARN)
	}

	p.tableName = resolveTableName(p.tableARN)

	if len(p.bucket) > exportS3BucketMaxLength {
		return maxLengthViolation("s3Bucket", exportS3BucketMaxLength)
	}

	if !s3BucketPattern.MatchString(p.bucket) {
		return patternViolation("s3Bucket", p.bucket, s3BucketPatternText)
	}

	if p.bucketOwner != "" && !accountIDPattern.MatchString(p.bucketOwner) {
		return patternViolation("s3BucketOwner", p.bucketOwner, accountIDPatternText)
	}

	if len(p.prefix) > exportS3PrefixMaxLength {
		return maxLengthViolation("s3Prefix", exportS3PrefixMaxLength)
	}

	return nil
}

// validateOptions checks the enumerated options and the encryption key.
func (p *exportParams) validateOptions() *TableError {
	if p.format == "" {
		p.format = exportFormatDynamoDBJSON
	}

	if p.format != exportFormatDynamoDBJSON && p.format != exportFormatIon {
		return enumViolation("exportFormat", p.format, exportFormatDynamoDBJSON, exportFormatIon)
	}

	if p.exportType == "" {
		p.exportType = exportTypeFull
	}

	if p.exportType != exportTypeFull && p.exportType != exportTypeIncremental {
		return enumViolation("exportType", p.exportType, exportTypeFull, exportTypeIncremental)
	}

	switch p.sseAlgorithm {
	case "":
		p.sseAlgorithm = sseAlgorithmAES256
	case sseAlgorithmAES256, sseAlgorithmKMS:
	default:
		return enumViolation("s3SseAlgorithm", p.sseAlgorithm, sseAlgorithmAES256, sseAlgorithmKMS)
	}

	if p.kmsKeyID != "" && len(p.kmsKeyID) > exportKMSKeyMaxLength {
		return maxLengthViolation("s3SseKmsKeyId", exportKMSKeyMaxLength)
	}

	return nil
}

// applyDefaults resolves the ClientToken and ExportTime of the request.
func (p *exportParams) applyDefaults(req *ExportTableToPointInTimeRequest) *TableError {
	if req.ClientToken != nil {
		if err := validateClientToken(*req.ClientToken); err != nil {
			return err
		}

		p.clientToken = *req.ClientToken
	} else {
		p.clientToken = uuid.NewString()
	}

	p.exportTime = timeFromEpoch(req.ExportTime)

	return nil
}

// rejectUnsupportedExportType refuses the incremental exports kumo cannot
// produce: they need the writes made during the export period, and kumo keeps
// no write history.
func rejectUnsupportedExportType(req *ExportTableToPointInTimeRequest) *TableError {
	if req.ExportType != exportTypeIncremental {
		return nil
	}

	if req.IncrementalExportSpecification == nil {
		return newValidationException("IncrementalExportSpecification must be specified for an INCREMENTAL_EXPORT")
	}

	return newValidationException(
		"INCREMENTAL_EXPORT is not supported by kumo: it keeps no history of the writes made to a table")
}

func unixMilli(t *time.Time) *int64 {
	if t == nil {
		return nil
	}

	millis := t.UnixMilli()

	return &millis
}

// validateClientToken holds a ClientToken to the pattern ^[^\$]+$.
func validateClientToken(token string) *TableError {
	if token == "" || strings.Contains(token, "$") {
		return patternViolation("clientToken", token, `^[^\$]+$`)
	}

	return nil
}

// validateTaskARN checks the length of an export or import ARN, the only
// constraint DynamoDB publishes for them.
func validateTaskARN(field, arn string) *TableError {
	if len(arn) < taskARNMinLength {
		return newValidationException(fmt.Sprintf(
			"1 validation error detected: Value '%s' at '%s' failed to satisfy constraint: "+
				"Member must have length greater than or equal to %d", arn, field, taskARNMinLength))
	}

	if len(arn) > taskARNMaxLength {
		return maxLengthViolation(field, taskARNMaxLength)
	}

	return nil
}

// pageLimit validates the page size of a list call, which DynamoDB bounds to 1..25.
func pageLimit(field string, size *int) (int, *TableError) {
	if size == nil {
		return maxExportResults, nil
	}

	if *size < 1 || *size > maxExportResults {
		return 0, newValidationException(fmt.Sprintf(
			"1 validation error detected: Value '%d' at '%s' failed to satisfy constraint: "+
				"Member must have value between 1 and %d", *size, field, maxExportResults))
	}

	return *size, nil
}

func enumViolation(field, value string, allowed ...string) *TableError {
	return newValidationException(fmt.Sprintf(
		"1 validation error detected: Value '%s' at '%s' failed to satisfy constraint: "+
			"Member must satisfy enum value set: [%s]", value, field, strings.Join(allowed, ", ")))
}

func patternViolation(field, value, pattern string) *TableError {
	return newValidationException(fmt.Sprintf(
		"1 validation error detected: Value '%s' at '%s' failed to satisfy constraint: "+
			"Member must satisfy regular expression pattern: %s", value, field, pattern))
}

func maxLengthViolation(field string, limit int) *TableError {
	return newValidationException(fmt.Sprintf(
		"1 validation error detected: Value at '%s' failed to satisfy constraint: "+
			"Member must have length less than or equal to %d", field, limit))
}

// newTaskID mints the ID that ends an export or import ARN: the zero-padded
// epoch millis and eight hex characters, as AWS does.
func newTaskID(requestedAt time.Time) string {
	suffix := strings.ReplaceAll(uuid.NewString(), "-", "")[:backupSuffixLength]

	return fmt.Sprintf("%014d-%s", requestedAt.UnixMilli(), suffix)
}

// encodePageToken makes the opaque NextToken of a list call: the ARN to resume
// after, in hex and padded to whole 8-byte groups to fit the documented
// ([0-9a-f]{16})+ pattern.
func encodePageToken(arn string) string {
	const group = 8

	padded := arn + strings.Repeat(" ", (group-len(arn)%group)%group)

	return hex.EncodeToString([]byte(padded))
}

// decodePageToken reads a token made by encodePageToken. An empty token starts
// at the first page.
func decodePageToken(token string) (string, *TableError) {
	if token == "" {
		return "", nil
	}

	raw, err := hex.DecodeString(token)
	if err != nil {
		return "", newValidationException("Invalid NextToken")
	}

	return strings.TrimRight(string(raw), " "), nil
}

// exportOutcome is what a background export reports back.
type exportOutcome struct {
	endTime         time.Time
	manifestKey     string
	itemCount       int64
	billedSizeBytes int64
	failureCode     string
	failureMessage  string
}

// exportJob writes one export to S3 from a private copy of the table's items.
type exportJob struct {
	export Export
	items  []Item
	store  ObjectStore
}

// run writes the export and returns how it ended.
//
// The manifest summary is written last, so a reader that finds it knows every
// data file is in place.
func (j *exportJob) run(ctx context.Context) exportOutcome {
	if j.store == nil {
		return j.failure(failureCodeInternalServerError, failureMessageNoObjectStore)
	}

	exists, err := j.store.BucketExists(ctx, j.export.S3Bucket)
	if err != nil {
		return j.failure(failureCodeInternalServerError, err.Error())
	}

	if !exists {
		return j.failure(failureCodeS3NoSuchBucket, failureMessageNoSuchBucket)
	}

	base := joinKey(j.export.S3Prefix, exportDirectory, exportTaskID(j.export.ARN))

	if _, err := j.store.PutObject(ctx, j.export.S3Bucket, base+"/_started", contentTypeJSON, nil); err != nil {
		return j.writeFailure(err)
	}

	files, size, err := j.writeDataFiles(ctx, base)
	if err != nil {
		return j.writeFailure(err)
	}

	manifestFilesKey := base + "/manifest-files.json"

	if err := j.putManifestFiles(ctx, manifestFilesKey, files); err != nil {
		return j.writeFailure(err)
	}

	outcome := exportOutcome{
		endTime:         time.Now().Truncate(time.Millisecond),
		manifestKey:     base + "/manifest-summary.json",
		itemCount:       int64(len(j.items)),
		billedSizeBytes: size,
	}

	if err := j.putManifestSummary(ctx, &outcome, manifestFilesKey); err != nil {
		return j.writeFailure(err)
	}

	return outcome
}

func (j *exportJob) failure(code, message string) exportOutcome {
	return exportOutcome{endTime: time.Now().Truncate(time.Millisecond), failureCode: code, failureMessage: message}
}

func (j *exportJob) writeFailure(err error) exportOutcome {
	if errors.Is(err, ErrNoSuchBucket) {
		return j.failure(failureCodeS3NoSuchBucket, failureMessageNoSuchBucket)
	}

	return j.failure(failureCodeInternalServerError, err.Error())
}

// writeDataFiles writes the items as gzip files of exportItemsPerFile items
// each, and at least one file even for an empty table. It returns the manifest
// entries and the uncompressed size of the data.
func (j *exportJob) writeDataFiles(ctx context.Context, base string) ([]exportManifestFile, int64, error) {
	extension := ".json.gz"
	if j.export.Format == exportFormatIon {
		extension = ".ion.gz"
	}

	var (
		files []exportManifestFile
		size  int64
	)

	for start := 0; start == 0 || start < len(j.items); start += exportItemsPerFile {
		chunk := j.items[start:min(start+exportItemsPerFile, len(j.items))]

		raw, err := encodeExportItems(j.export.Format, chunk)
		if err != nil {
			return nil, 0, err
		}

		compressed, err := gzipBytes(raw)
		if err != nil {
			return nil, 0, err
		}

		name, err := newDataFileName()
		if err != nil {
			return nil, 0, err
		}

		key := base + "/data/" + name + extension

		etag, err := j.store.PutObject(ctx, j.export.S3Bucket, key, contentTypeGzip, compressed)
		if err != nil {
			return nil, 0, fmt.Errorf("failed to write %s: %w", key, err)
		}

		files = append(files, exportManifestFile{
			ItemCount:     int64(len(chunk)),
			MD5Checksum:   md5Base64(etag),
			ETag:          etag,
			DataFileS3Key: key,
		})
		size += int64(len(raw))
	}

	return files, size, nil
}

func (j *exportJob) putManifestFiles(ctx context.Context, key string, files []exportManifestFile) error {
	var body bytes.Buffer

	enc := json.NewEncoder(&body)

	for i := range files {
		if err := enc.Encode(&files[i]); err != nil {
			return fmt.Errorf("failed to encode manifest-files.json: %w", err)
		}
	}

	if _, err := j.store.PutObject(ctx, j.export.S3Bucket, key, contentTypeJSON, body.Bytes()); err != nil {
		return fmt.Errorf("failed to write %s: %w", key, err)
	}

	return nil
}

func (j *exportJob) putManifestSummary(ctx context.Context, outcome *exportOutcome, manifestFilesKey string) error {
	e := &j.export

	summary := exportManifestSummary{
		Version:            exportManifestVersion,
		ExportArn:          e.ARN,
		StartTime:          e.StartTime.UTC().Format(manifestTimeLayout),
		EndTime:            outcome.endTime.UTC().Format(manifestTimeLayout),
		TableArn:           e.TableARN,
		TableID:            e.TableID,
		ExportTime:         e.ExportTime.UTC().Format(manifestTimeLayout),
		S3Bucket:           e.S3Bucket,
		S3Prefix:           nonEmpty(e.S3Prefix),
		S3SseAlgorithm:     e.S3SseAlgorithm,
		S3SseKmsKeyID:      nonEmpty(e.S3SseKmsKeyID),
		ManifestFilesS3Key: manifestFilesKey,
		BilledSizeBytes:    outcome.billedSizeBytes,
		ItemCount:          outcome.itemCount,
		OutputFormat:       e.Format,
	}

	body, err := json.Marshal(&summary)
	if err != nil {
		return fmt.Errorf("failed to encode manifest-summary.json: %w", err)
	}

	if _, err := j.store.PutObject(ctx, e.S3Bucket, outcome.manifestKey, contentTypeJSON, body); err != nil {
		return fmt.Errorf("failed to write %s: %w", outcome.manifestKey, err)
	}

	return nil
}

// encodeExportItems writes items one per line in the export format.
func encodeExportItems(format string, items []Item) ([]byte, error) {
	var buf []byte

	for _, item := range items {
		if format == exportFormatIon {
			buf = appendIonItem(buf, item)

			continue
		}

		line, err := json.Marshal(item)
		if err != nil {
			return nil, fmt.Errorf("failed to encode an item: %w", err)
		}

		buf = append(buf, `{"Item":`...)
		buf = append(buf, line...)
		buf = append(buf, '}', '\n')
	}

	return buf, nil
}

func gzipBytes(data []byte) ([]byte, error) {
	var out bytes.Buffer

	zw := gzip.NewWriter(&out)

	if _, err := zw.Write(data); err != nil {
		return nil, fmt.Errorf("failed to compress: %w", err)
	}

	if err := zw.Close(); err != nil {
		return nil, fmt.Errorf("failed to compress: %w", err)
	}

	return out.Bytes(), nil
}

// newDataFileName returns the random lowercase name of a data file.
func newDataFileName() (string, error) {
	raw := make([]byte, dataFileNameBytes)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("failed to name a data file: %w", err)
	}

	name := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(raw)

	return strings.ToLower(name)[:dataFileNameLength], nil
}

// md5Base64 turns the hex MD5 ETag of an S3 object into the base64 MD5 a
// manifest records; an ETag that is not a plain MD5 yields no checksum.
func md5Base64(etag string) string {
	raw, err := hex.DecodeString(etag)
	if err != nil {
		return ""
	}

	return base64.StdEncoding.EncodeToString(raw)
}

func nonEmpty(s string) *string {
	if s == "" {
		return nil
	}

	return &s
}

// joinKey joins non-empty S3 key segments with a slash.
func joinKey(segments ...string) string {
	parts := make([]string, 0, len(segments))

	for _, segment := range segments {
		if segment = strings.Trim(segment, "/"); segment != "" {
			parts = append(parts, segment)
		}
	}

	return strings.Join(parts, "/")
}

// exportTaskID returns the ID that ends an export or import ARN.
func exportTaskID(arn string) string {
	return arn[strings.LastIndex(arn, "/")+1:]
}
