package dynamodb

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/sivchari/kumo/internal/panics"
	"github.com/sivchari/kumo/internal/service"
)

const (
	s3KeyPrefixMaxLength = 1024
	maxKeySchemaElements = 2

	csvHeaderListMaxMembers = 255
	csvHeaderMaxLength      = 65536
)

// CsvOptions patterns as DynamoDB documents them.
const (
	csvDelimiterPatternText = `[,;:|\t ]`
	csvHeaderPatternText    = `[\x20-\x21\x23-\x2B\x2D-\x7E]*`
)

var (
	csvDelimiterPattern = regexp.MustCompile(`^` + csvDelimiterPatternText + `$`)
	csvHeaderPattern    = regexp.MustCompile(`^` + csvHeaderPatternText + `$`)
)

// importParams are the validated parameters of an ImportTable request.
type importParams struct {
	source      S3BucketSource
	format      string
	compression string
	options     *InputFormatOptions
	table       TableCreationParameters
	clientToken string
	fingerprint string
}

// ImportTable creates a table and fills it from S3 objects.
//
// The call returns while the import is IN_PROGRESS and the table is CREATING;
// the objects are read in the background. A missing bucket fails the import
// before the table is kept, as in AWS. Objects with records that fail
// validation fail the import too, but the table stays with the records that
// passed.
func (m *MemoryStorage) ImportTable(ctx context.Context, req *ImportTableRequest) (*ImportTableDescription, error) {
	params, err := newImportParams(req)
	if err != nil {
		return nil, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	now := time.Now().Truncate(time.Millisecond)

	if existing := m.importForToken(params.clientToken, now); existing != nil {
		if existing.Fingerprint != params.fingerprint {
			return nil, &TableError{
				Code:    errCodeImportConflict,
				Message: "ClientToken " + params.clientToken + " was already used for a different import request",
			}
		}

		desc := existing.description()

		return &desc, nil
	}

	if _, taken := m.Tables[params.table.TableName]; taken {
		return nil, &TableError{
			Code:    errCodeResourceInUse,
			Message: "Table already exists: " + params.table.TableName,
		}
	}

	table, err := m.createTableLocked(params.createTableRequest())
	if err != nil {
		return nil, err
	}

	table.TableStatus = statusCreating

	imp := m.newImport(params, table, now)

	m.Imports[imp.ARN] = imp

	m.saveLocked()

	job := &importJob{imp: *imp, table: cloneTable(table), store: m.objectStore}

	m.jobs.Add(1)

	go m.runImportJob(context.WithoutCancel(ctx), imp.ARN, job)

	desc := imp.description()

	return &desc, nil
}

// runImportJob runs job and records its outcome on the import arn names. A job
// that panics fails the import and, as for one a restart cuts short, leaves the
// table ACTIVE.
func (m *MemoryStorage) runImportJob(ctx context.Context, arn string, job *importJob) {
	defer m.jobs.Done()
	defer panics.Recover("dynamodb: recording an import panicked", "importArn", arn)

	var outcome importOutcome

	if err := panics.Run(func() { outcome = m.runImport(ctx, job) }, "dynamodb: import panicked", "importArn", arn); err != nil {
		outcome = importOutcome{
			items:          make(map[string]Item),
			endTime:        time.Now().Truncate(time.Millisecond),
			failureCode:    failureCodeInternalServerError,
			failureMessage: err.Error(),
		}
	}

	m.finishImport(arn, &outcome)
}

// newImport makes the IN_PROGRESS record of an import into table.
func (m *MemoryStorage) newImport(params *importParams, table *Table, now time.Time) *Import {
	return &Import{
		ARN:         table.TableARN + "/import/" + newTaskID(now),
		ClientToken: params.clientToken,
		Fingerprint: params.fingerprint,
		Status:      importStatusInProgress,
		TableName:   table.Name,
		TableARN:    table.TableARN,
		TableID:     table.TableID,
		Source:      params.source,
		InputFormat: params.format,
		Compression: params.compression,
		Options:     params.options,
		Params:      params.table,
		LogGroupARN: fmt.Sprintf("arn:aws:logs:%s:%s:log-group:%s:*", m.region, service.AccountID(), importLogGroupName),
		StartTime:   now,
	}
}

// importForToken returns the import a ClientToken still names, or nil.
func (m *MemoryStorage) importForToken(token string, now time.Time) *Import {
	for _, imp := range m.Imports {
		if imp.ClientToken == token && now.Sub(imp.StartTime) < idempotencyWindow {
			return imp
		}
	}

	return nil
}

// importOutcome is what a background import reports back.
type importOutcome struct {
	items          map[string]Item
	endTime        time.Time
	processedSize  int64
	processedItem  int64
	importedItem   int64
	errorCount     int64
	failureCode    string
	failureMessage string
	// dropTable is set when the import failed before it read any data, so the
	// table it created is not kept.
	dropTable bool
}

// importJob reads the S3 objects of one import.
type importJob struct {
	imp   Import
	table *Table
	store ObjectStore
}

// runImport reads every object under the import's key prefix.
func (m *MemoryStorage) runImport(ctx context.Context, job *importJob) importOutcome {
	out := importOutcome{items: make(map[string]Item)}

	finish := func(code, message string, dropTable bool) importOutcome {
		out.endTime = time.Now().Truncate(time.Millisecond)
		out.failureCode, out.failureMessage, out.dropTable = code, message, dropTable

		return out
	}

	if job.store == nil {
		return finish(failureCodeInternalServerError, failureMessageNoObjectStore, true)
	}

	keys, err := job.store.ListKeys(ctx, job.imp.Source.S3Bucket, job.imp.Source.S3KeyPrefix)

	switch {
	case errors.Is(err, ErrNoSuchBucket):
		return finish(failureCodeS3NoSuchBucket, failureMessageNoSuchBucket, true)
	case err != nil:
		return finish(failureCodeInternalServerError, err.Error(), true)
	}

	keys = objectKeys(keys)
	if len(keys) == 0 {
		return finish(failureCodeS3NoSuchKey, failureMessageNoSuchKey, true)
	}

	attrTypes := keyAttributeTypes(job.table)

	for _, key := range keys {
		body, err := job.store.GetObject(ctx, job.imp.Source.S3Bucket, key)

		switch {
		case errors.Is(err, ErrNoSuchBucket):
			return finish(failureCodeS3NoSuchBucket, failureMessageNoSuchBucket, false)
		case err != nil:
			return finish(failureCodeInternalServerError, err.Error(), false)
		}

		out.processedSize += int64(len(body))

		m.importObject(job, attrTypes, body, &out)
	}

	if out.errorCount > 0 {
		return finish(failureCodeItemValidationError, failureMessageItemValidationError, false)
	}

	return finish("", "", false)
}

// objectKeys drops the zero-byte placeholders S3 consoles create for folders.
func objectKeys(keys []string) []string {
	objects := make([]string, 0, len(keys))

	for _, key := range keys {
		if !strings.HasSuffix(key, "/") {
			objects = append(objects, key)
		}
	}

	return objects
}

// importObject reads the records of one object into out. An object that
// cannot be decompressed counts as one error and is skipped.
func (m *MemoryStorage) importObject(job *importJob, attrTypes map[string]string, body []byte, out *importOutcome) {
	r, err := openCompressed(job.imp.Compression, body)
	if err != nil {
		out.errorCount++

		return
	}

	defer func() { _ = r.Close() }()

	readImportRecords(job.imp.InputFormat, job.imp.Options, attrTypes, r, func(item Item, err error) {
		var stream *streamError

		if errors.As(err, &stream) {
			out.errorCount++

			return
		}

		out.processedItem++

		if err == nil {
			err = validateImportedItem(job.table, item)
		}

		if err != nil {
			out.errorCount++

			return
		}

		out.importedItem++
		// A later record with the same key overwrites the earlier one without
		// counting as an error.
		out.items[m.serializeKey(job.table, item)] = item
	})
}

// finishImport records the outcome of a background import and hands the table
// its items.
func (m *MemoryStorage) finishImport(arn string, outcome *importOutcome) {
	m.mu.Lock()
	defer m.mu.Unlock()

	// An import that Drain has already failed stays failed.
	imp, exists := m.Imports[arn]
	if !exists || imp.Status != importStatusInProgress {
		return
	}

	imp.EndTime = outcome.endTime
	imp.ProcessedSize = outcome.processedSize
	imp.ProcessedItem = outcome.processedItem
	imp.ImportedItem = outcome.importedItem
	imp.ErrorCount = outcome.errorCount

	if outcome.failureCode != "" {
		imp.Status = importStatusFailed
		imp.FailureCode = outcome.failureCode
		imp.FailureMessage = outcome.failureMessage
	} else {
		imp.Status = importStatusCompleted
	}

	if td, ok := m.Tables[imp.TableName]; ok && td.Table.TableID == imp.TableID {
		if outcome.dropTable {
			delete(m.Tables, imp.TableName)
			delete(m.Tags, td.Table.TableARN)
		} else {
			td.Items = outcome.items
			td.Table.ItemCount = int64(len(outcome.items))
			td.Table.TableStatus = statusActive
		}
	}

	m.saveLocked()
}

// DescribeImport describes an import.
func (m *MemoryStorage) DescribeImport(_ context.Context, importArn string) (*ImportTableDescription, error) {
	if err := validateTaskARN("importArn", importArn); err != nil {
		return nil, err
	}

	m.mu.RLock()
	defer m.mu.RUnlock()

	imp, exists := m.Imports[importArn]
	if !exists {
		return nil, &TableError{Code: errCodeImportNotFound, Message: "Import not found: " + importArn}
	}

	desc := imp.description()

	return &desc, nil
}

// ListImports lists the imports of the past 90 days in reverse ImportArn order.
//
// The returned token is empty when the page is the last one.
func (m *MemoryStorage) ListImports(_ context.Context, req *ListImportsRequest) ([]ImportSummary, string, error) {
	limit, err := pageLimit("pageSize", req.PageSize)
	if err != nil {
		return nil, "", err
	}

	after, err := decodePageToken(req.NextToken)
	if err != nil {
		return nil, "", err
	}

	m.mu.RLock()
	defer m.mu.RUnlock()

	arns := make([]string, 0, len(m.Imports))
	oldest := time.Now().Add(-taskListRetention)

	for arn, imp := range m.Imports {
		if imp.StartTime.After(oldest) && (req.TableArn == "" || imp.TableARN == req.TableArn) && (after == "" || arn < after) {
			arns = append(arns, arn)
		}
	}

	sort.Sort(sort.Reverse(sort.StringSlice(arns)))

	var next string

	if len(arns) > limit {
		arns = arns[:limit]
		next = encodePageToken(arns[len(arns)-1])
	}

	summaries := make([]ImportSummary, 0, len(arns))
	for _, arn := range arns {
		summaries = append(summaries, m.Imports[arn].summary())
	}

	return summaries, next, nil
}

// description projects an import into the ImportTableDescription the API
// returns.
func (i *Import) description() ImportTableDescription {
	start := epochSeconds(i.StartTime)

	desc := ImportTableDescription{
		ImportArn:               i.ARN,
		ImportStatus:            i.Status,
		TableArn:                i.TableARN,
		TableID:                 i.TableID,
		ClientToken:             i.ClientToken,
		S3BucketSource:          i.Source,
		ErrorCount:              i.ErrorCount,
		CloudWatchLogGroupArn:   i.LogGroupARN,
		InputFormat:             i.InputFormat,
		InputFormatOptions:      i.Options,
		InputCompressionType:    i.Compression,
		TableCreationParameters: i.Params,
		StartTime:               &start,
		ProcessedSizeBytes:      i.ProcessedSize,
		ProcessedItemCount:      i.ProcessedItem,
		ImportedItemCount:       i.ImportedItem,
		FailureCode:             i.FailureCode,
		FailureMessage:          i.FailureMessage,
	}

	if i.Status != importStatusInProgress {
		end := epochSeconds(i.EndTime)
		desc.EndTime = &end
	}

	return desc
}

// summary projects an import into the ImportSummary ListImports reports.
func (i *Import) summary() ImportSummary {
	desc := i.description()

	return ImportSummary{
		ImportArn:             desc.ImportArn,
		ImportStatus:          desc.ImportStatus,
		TableArn:              desc.TableArn,
		S3BucketSource:        desc.S3BucketSource,
		CloudWatchLogGroupArn: desc.CloudWatchLogGroupArn,
		InputFormat:           desc.InputFormat,
		StartTime:             desc.StartTime,
		EndTime:               desc.EndTime,
	}
}

// newImportParams validates an ImportTable request.
func newImportParams(req *ImportTableRequest) (*importParams, error) {
	if req.S3BucketSource == nil || req.TableCreationParameters == nil {
		return nil, newValidationException("S3BucketSource and TableCreationParameters are required")
	}

	params := &importParams{
		source:      *req.S3BucketSource,
		format:      req.InputFormat,
		compression: req.InputCompressionType,
		options:     req.InputFormatOptions,
		table:       *req.TableCreationParameters,
	}

	if err := params.validate(); err != nil {
		return nil, err
	}

	if req.ClientToken != nil {
		if err := validateClientToken(*req.ClientToken); err != nil {
			return nil, err
		}

		params.clientToken = *req.ClientToken
	} else {
		params.clientToken = uuid.NewString()
	}

	fingerprint, err := json.Marshal(struct {
		Source      S3BucketSource
		Format      string
		Compression string
		Options     *InputFormatOptions
		Table       TableCreationParameters
	}{params.source, params.format, params.compression, params.options, params.table})
	if err != nil {
		return nil, fmt.Errorf("failed to fingerprint the import request: %w", err)
	}

	params.fingerprint = string(fingerprint)

	return params, nil
}

// validate checks the source, the format and the table to create.
func (p *importParams) validate() *TableError {
	switch p.format {
	case inputFormatDynamoDBJSON, inputFormatIon, inputFormatCSV:
	default:
		return enumViolation("inputFormat", p.format, inputFormatCSV, inputFormatDynamoDBJSON, inputFormatIon)
	}

	switch p.compression {
	case "":
		p.compression = compressionNone
	case compressionNone, compressionGzip, compressionZstd:
	default:
		return enumViolation("inputCompressionType", p.compression, compressionGzip, compressionZstd, compressionNone)
	}

	if len(p.source.S3Bucket) > exportS3BucketMaxLength {
		return maxLengthViolation("s3BucketSource.s3Bucket", exportS3BucketMaxLength)
	}

	if !s3BucketPattern.MatchString(p.source.S3Bucket) {
		return patternViolation("s3BucketSource.s3Bucket", p.source.S3Bucket, s3BucketPatternText)
	}

	if len(p.source.S3KeyPrefix) > s3KeyPrefixMaxLength {
		return maxLengthViolation("s3BucketSource.s3KeyPrefix", s3KeyPrefixMaxLength)
	}

	if p.source.S3BucketOwner != "" && !accountIDPattern.MatchString(p.source.S3BucketOwner) {
		return patternViolation("s3BucketSource.s3BucketOwner", p.source.S3BucketOwner, accountIDPatternText)
	}

	if err := p.validateCSVOptions(); err != nil {
		return err
	}

	return p.validateTable()
}

func (p *importParams) validateCSVOptions() *TableError {
	if p.options == nil || p.options.Csv == nil {
		return nil
	}

	delimiter := p.options.Csv.Delimiter
	if delimiter != "" && !csvDelimiterPattern.MatchString(delimiter) {
		return patternViolation("inputFormatOptions.csv.delimiter", delimiter, csvDelimiterPatternText)
	}

	return validateCSVHeaderList(p.options.Csv.HeaderList)
}

// validateCSVHeaderList checks the headers a request lists; nil means they come
// from the file.
func validateCSVHeaderList(headers []string) *TableError {
	const field = "inputFormatOptions.csv.headerList"

	if headers == nil {
		return nil
	}

	if len(headers) == 0 {
		return newValidationException(fmt.Sprintf(
			"1 validation error detected: Value '[]' at '%s' failed to satisfy constraint: "+
				"Member must have length greater than or equal to 1", field))
	}

	if len(headers) > csvHeaderListMaxMembers {
		return maxLengthViolation(field, csvHeaderListMaxMembers)
	}

	for _, header := range headers {
		if header == "" || len(header) > csvHeaderMaxLength || !csvHeaderPattern.MatchString(header) {
			return newValidationException(fmt.Sprintf(
				"1 validation error detected: Value at '%s' failed to satisfy constraint: "+
					"Member must satisfy constraint: [Member must have length less than or equal to %d, "+
					"Member must have length greater than or equal to 1, "+
					"Member must satisfy regular expression pattern: %s]", field, csvHeaderMaxLength, csvHeaderPatternText))
		}
	}

	return nil
}

func (p *importParams) validateTable() *TableError {
	if err := validateName("tableCreationParameters.tableName", p.table.TableName); err != nil {
		return err
	}

	switch p.table.BillingMode {
	case "", billingModeProvisioned, billingModePayPerRequest:
	default:
		return enumViolation("tableCreationParameters.billingMode", p.table.BillingMode,
			billingModeProvisioned, billingModePayPerRequest)
	}

	if len(p.table.KeySchema) == 0 || len(p.table.KeySchema) > maxKeySchemaElements {
		return newValidationException(
			"One or more parameter values were invalid: Number of KeySchema elements must be 1 or 2")
	}

	types := make(map[string]string, len(p.table.AttributeDefinitions))
	for _, def := range p.table.AttributeDefinitions {
		types[def.AttributeName] = def.AttributeType
	}

	for _, ks := range p.table.KeySchema {
		if _, defined := types[ks.AttributeName]; !defined {
			return newValidationException(
				"One or more parameter values were invalid: Some index key attributes are not defined in AttributeDefinitions. " +
					"Keys: [" + ks.AttributeName + "]")
		}
	}

	return nil
}

// createTableRequest is the CreateTable request that makes the table an
// import fills.
func (p *importParams) createTableRequest() *CreateTableRequest {
	return &CreateTableRequest{
		TableName:              p.table.TableName,
		KeySchema:              p.table.KeySchema,
		AttributeDefinitions:   p.table.AttributeDefinitions,
		ProvisionedThroughput:  p.table.ProvisionedThroughput,
		GlobalSecondaryIndexes: p.table.GlobalSecondaryIndexes,
		BillingMode:            p.table.BillingMode,
	}
}
