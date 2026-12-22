package dynamodb

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	testExportBucket = "bucket"
	testSourceTable  = "source"
	testTargetTable  = "target"
	testExportPrefix = "p"
)

// memoryObjectStore is an in-memory ObjectStore.
type memoryObjectStore struct {
	mu      sync.Mutex
	buckets map[string]map[string][]byte
	// gate, when set, holds every ListKeys call until it is closed, so a test
	// can look at an import while it is still running.
	gate chan struct{}
}

func newMemoryObjectStore(buckets ...string) *memoryObjectStore {
	store := &memoryObjectStore{buckets: make(map[string]map[string][]byte)}
	for _, bucket := range buckets {
		store.buckets[bucket] = make(map[string][]byte)
	}

	return store
}

func (s *memoryObjectStore) BucketExists(_ context.Context, bucket string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	_, ok := s.buckets[bucket]

	return ok, nil
}

func (s *memoryObjectStore) PutObject(_ context.Context, bucket, key, _ string, body []byte) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	objects, ok := s.buckets[bucket]
	if !ok {
		return "", ErrNoSuchBucket
	}

	objects[key] = bytes.Clone(body)

	sum := sha256.Sum256(body)

	return hex.EncodeToString(sum[:16]), nil
}

func (s *memoryObjectStore) ListKeys(_ context.Context, bucket, prefix string) ([]string, error) {
	if s.gate != nil {
		<-s.gate
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	objects, ok := s.buckets[bucket]
	if !ok {
		return nil, ErrNoSuchBucket
	}

	var keys []string

	for key := range objects {
		if strings.HasPrefix(key, prefix) {
			keys = append(keys, key)
		}
	}

	sort.Strings(keys)

	return keys, nil
}

func (s *memoryObjectStore) GetObject(_ context.Context, bucket, key string) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	objects, ok := s.buckets[bucket]
	if !ok {
		return nil, ErrNoSuchBucket
	}

	body, ok := objects[key]
	if !ok {
		return nil, errors.New("no such key")
	}

	return body, nil
}

func strPtr(s string) *string { return &s }

// newTestStorage returns an empty storage that is closed when the test ends.
func newTestStorage(t *testing.T) *MemoryStorage {
	t.Helper()

	m := NewMemoryStorage("")

	t.Cleanup(func() { _ = m.Close() })

	return m
}

// newExportTestStorage returns a storage holding a table with point in time
// recovery enabled and three items.
func newExportTestStorage(t *testing.T, store ObjectStore) *MemoryStorage {
	t.Helper()

	m := newTestStorage(t)
	m.SetObjectStore(store)

	ctx := t.Context()

	_, err := m.CreateTable(ctx, &CreateTableRequest{
		TableName:            testSourceTable,
		KeySchema:            []KeySchemaElement{{AttributeName: "pk", KeyType: keyTypeHash}},
		AttributeDefinitions: []AttributeDefinition{{AttributeName: "pk", AttributeType: "S"}},
		BillingMode:          billingModePayPerRequest,
	})
	if err != nil {
		t.Fatalf("CreateTable() error = %v", err)
	}

	for _, pk := range []string{"a", "b", "c"} {
		item := Item{"pk": {S: strPtr(pk)}, "n": {N: strPtr("1.5")}, testAttrTags: {SS: []string{"x", "y"}}}
		if _, err := m.PutItem(ctx, testSourceTable, item, false, ConditionInput{}); err != nil {
			t.Fatalf("PutItem() error = %v", err)
		}
	}

	enabled := true

	_, err = m.UpdateContinuousBackups(ctx, &UpdateContinuousBackupsRequest{
		TableName:                        testSourceTable,
		PointInTimeRecoverySpecification: &PointInTimeRecoverySpecification{PointInTimeRecoveryEnabled: &enabled},
	})
	if err != nil {
		t.Fatalf("UpdateContinuousBackups() error = %v", err)
	}

	return m
}

// runExport exports the source table and waits for the export to finish.
func runExport(t *testing.T, m *MemoryStorage, format string) *ExportDescription {
	t.Helper()

	source, err := m.DescribeTable(t.Context(), testSourceTable)
	if err != nil {
		t.Fatalf("DescribeTable() error = %v", err)
	}

	started, err := m.ExportTableToPointInTime(t.Context(), &ExportTableToPointInTimeRequest{
		TableArn:     source.TableARN,
		S3Bucket:     testExportBucket,
		S3Prefix:     testExportPrefix,
		ExportFormat: format,
	})
	if err != nil {
		t.Fatalf("ExportTableToPointInTime() error = %v", err)
	}

	if started.ExportStatus != exportStatusInProgress {
		t.Fatalf("started status = %s, want %s", started.ExportStatus, exportStatusInProgress)
	}

	m.jobs.Wait()

	done, err := m.DescribeExport(t.Context(), started.ExportArn)
	if err != nil {
		t.Fatalf("DescribeExport() error = %v", err)
	}

	return done
}

// importExport starts an import of an export's data files into the target table.
func importExport(t *testing.T, m *MemoryStorage, export *ExportDescription, format string) *ImportTableDescription {
	t.Helper()

	source, err := m.DescribeTable(t.Context(), testSourceTable)
	if err != nil {
		t.Fatalf("DescribeTable() error = %v", err)
	}

	inputFormat := inputFormatDynamoDBJSON
	if format == exportFormatIon {
		inputFormat = inputFormatIon
	}

	imported, err := m.ImportTable(t.Context(), &ImportTableRequest{
		InputFormat:          inputFormat,
		InputCompressionType: compressionGzip,
		S3BucketSource: &S3BucketSource{
			S3Bucket:    testExportBucket,
			S3KeyPrefix: testExportPrefix + "/AWSDynamoDB/" + exportTaskID(export.ExportArn) + "/data/",
		},
		TableCreationParameters: &TableCreationParameters{
			TableName:            testTargetTable,
			KeySchema:            source.KeySchema,
			AttributeDefinitions: source.AttributeDefinitions,
			BillingMode:          billingModePayPerRequest,
		},
	})
	if err != nil {
		t.Fatalf("ImportTable() error = %v", err)
	}

	return imported
}

func TestExportImport_RoundTrip(t *testing.T) {
	t.Parallel()

	for _, format := range []string{exportFormatDynamoDBJSON, exportFormatIon} {
		t.Run(format, func(t *testing.T) {
			t.Parallel()

			store := newMemoryObjectStore(testExportBucket)
			m := newExportTestStorage(t, store)

			done := runExport(t, m, format)
			if done.ExportStatus != exportStatusCompleted || *done.ItemCount != 3 || done.EndTime == nil {
				t.Fatalf("export = %+v, want COMPLETED with 3 items", done)
			}

			imported := importExport(t, m, done, format)
			m.jobs.Wait()

			finished, err := m.DescribeImport(t.Context(), imported.ImportArn)
			if err != nil {
				t.Fatalf("DescribeImport() error = %v", err)
			}

			if finished.ImportStatus != importStatusCompleted || finished.ImportedItemCount != 3 ||
				finished.ProcessedItemCount != 3 || finished.ErrorCount != 0 {
				t.Fatalf("import = %+v, want COMPLETED with 3 items and no errors", finished)
			}

			for _, pk := range []string{"a", "b", "c"} {
				want, _ := m.GetItem(t.Context(), testSourceTable, Item{"pk": {S: strPtr(pk)}})

				got, err := m.GetItem(t.Context(), testTargetTable, Item{"pk": {S: strPtr(pk)}})
				if err != nil || mustJSON(t, got) != mustJSON(t, want) {
					t.Errorf("target item %s = %s, %v, want %s", pk, mustJSON(t, got), err, mustJSON(t, want))
				}
			}

			if target, _ := m.DescribeTable(t.Context(), testTargetTable); target.TableStatus != statusActive || target.ItemCount != 3 {
				t.Errorf("target table = %s with %d items, want ACTIVE with 3", target.TableStatus, target.ItemCount)
			}
		})
	}
}

// TestImport_TableIsCreatingWhileRunning keeps the import from reading S3 until
// the test has looked at it.
func TestImport_TableIsCreatingWhileRunning(t *testing.T) {
	t.Parallel()

	store := newMemoryObjectStore(testExportBucket)
	m := newExportTestStorage(t, store)

	done := runExport(t, m, exportFormatDynamoDBJSON)

	store.gate = make(chan struct{})

	imported := importExport(t, m, done, exportFormatDynamoDBJSON)

	if imported.ImportStatus != importStatusInProgress || imported.EndTime != nil {
		t.Fatalf("started import = %+v, want IN_PROGRESS without an end time", imported)
	}

	target, err := m.DescribeTable(t.Context(), testTargetTable)
	if err != nil || target.TableStatus != statusCreating {
		t.Fatalf("table while importing = %+v, %v, want status CREATING", target, err)
	}

	if _, err := m.CreateBackup(t.Context(), testTargetTable, "backup"); err == nil {
		t.Error("CreateBackup() of a CREATING table succeeded, want TableInUseException")
	}

	_, err = m.DeleteTable(t.Context(), testTargetTable)

	var tErr *TableError
	if !errors.As(err, &tErr) || tErr.Code != errCodeResourceInUse {
		t.Errorf("DeleteTable() of a CREATING table error = %v, want %s", err, errCodeResourceInUse)
	}

	close(store.gate)
	m.jobs.Wait()

	if target, _ := m.DescribeTable(t.Context(), testTargetTable); target.TableStatus != statusActive {
		t.Errorf("table after the import = %s, want %s", target.TableStatus, statusActive)
	}
}

func TestExport_Splits(t *testing.T) {
	t.Parallel()

	job := &exportJob{
		export: Export{ARN: "arn:aws:dynamodb:us-east-1:000000000000:table/t/export/1-a", S3Bucket: testExportBucket, Format: exportFormatDynamoDBJSON},
		store:  newMemoryObjectStore(testExportBucket),
	}

	for i := range exportItemsPerFile + 1 {
		job.items = append(job.items, Item{"pk": {N: strPtr(strings.Repeat("1", 1+i%3))}})
	}

	outcome := job.run(t.Context())
	if outcome.failureCode != "" || outcome.itemCount != exportItemsPerFile+1 {
		t.Fatalf("run() = %+v, want %d items and no failure", outcome, exportItemsPerFile+1)
	}

	keys, err := job.store.ListKeys(t.Context(), testExportBucket, "AWSDynamoDB/1-a/data/")
	if err != nil || len(keys) != 2 {
		t.Fatalf("data files = %v, %v, want 2", keys, err)
	}

	files, err := job.store.GetObject(t.Context(), testExportBucket, "AWSDynamoDB/1-a/manifest-files.json")
	if err != nil || strings.Count(string(files), "\n") != 2 {
		t.Fatalf("manifest-files.json = %q, %v, want 2 lines", files, err)
	}
}

func TestExport_EmptyTableWritesOneFile(t *testing.T) {
	t.Parallel()

	job := &exportJob{
		export: Export{ARN: "arn:aws:dynamodb:us-east-1:000000000000:table/t/export/1-a", S3Bucket: testExportBucket, Format: exportFormatIon},
		store:  newMemoryObjectStore(testExportBucket),
	}

	if outcome := job.run(t.Context()); outcome.failureCode != "" || outcome.itemCount != 0 {
		t.Fatalf("run() = %+v, want an empty export without failure", outcome)
	}

	keys, err := job.store.ListKeys(t.Context(), testExportBucket, "AWSDynamoDB/1-a/data/")
	if err != nil || len(keys) != 1 || !strings.HasSuffix(keys[0], ".ion.gz") {
		t.Fatalf("data files = %v, %v, want one .ion.gz file", keys, err)
	}
}

func TestExport_WithoutObjectStore(t *testing.T) {
	t.Parallel()

	m := newExportTestStorage(t, nil)

	done := runExport(t, m, exportFormatDynamoDBJSON)
	if done.ExportStatus != exportStatusFailed || done.FailureCode != failureCodeInternalServerError {
		t.Fatalf("export = %+v, want FAILED with %s", done, failureCodeInternalServerError)
	}
}

func TestImport_Formats(t *testing.T) {
	t.Parallel()

	table := &Table{
		KeySchema:            []KeySchemaElement{{AttributeName: "id", KeyType: keyTypeHash}},
		AttributeDefinitions: []AttributeDefinition{{AttributeName: "id", AttributeType: "N"}, {AttributeName: "blob", AttributeType: "B"}},
	}

	tests := []struct {
		name        string
		format      string
		compression string
		options     *InputFormatOptions
		body        string
		wantItems   int
		wantErrors  int64
	}{
		{"csv with header", inputFormatCSV, compressionNone, nil, "id,name\n1,a\n2,b\n", 2, 0},
		{"csv with header list", inputFormatCSV, compressionNone,
			&InputFormatOptions{Csv: &CsvOptions{Delimiter: "|", HeaderList: []string{"id", "name"}}}, "1|a\n2|b\n3|c\n", 3, 0},
		{"csv skips empty columns", inputFormatCSV, compressionNone, nil, "id,name\n1,\n", 1, 0},
		{"csv wrong column count", inputFormatCSV, compressionNone, nil, "id,name\n1\n2,b\n", 1, 1},
		{"csv bad number key", inputFormatCSV, compressionNone, nil, "id,name\nx,a\n3,c\n", 1, 1},
		{"csv bad quote", inputFormatCSV, compressionNone, nil, "id,name\n1,\"a\n", 0, 1},
		{"csv missing key column", inputFormatCSV, compressionNone, nil, "name\na\n", 0, 1},
		{"json lines with blank lines", inputFormatDynamoDBJSON, compressionNone, nil,
			"\n{\"Item\":{\"id\":{\"N\":\"1\"}}}\n\n{\"Item\":{\"id\":{\"N\":\"2\"}}}\n", 2, 0},
		{"json without trailing newline", inputFormatDynamoDBJSON, compressionNone, nil, `{"Item":{"id":{"N":"1"}}}`, 1, 0},
		{"json key of the wrong type", inputFormatDynamoDBJSON, compressionNone, nil, `{"Item":{"id":{"S":"1"}}}`, 0, 1},
		{"json attribute without a type", inputFormatDynamoDBJSON, compressionNone, nil, `{"Item":{"id":{"N":"1"},"x":{}}}`, 0, 1},
		{"json indexed attribute of the wrong type", inputFormatDynamoDBJSON, compressionNone, nil, `{"Item":{"id":{"N":"1"},"blob":{"S":"x"}}}`, 0, 1},
		{"json empty item", inputFormatDynamoDBJSON, compressionNone, nil, `{"Item":{}}`, 0, 1},
		{"ion", inputFormatIon, compressionNone, nil, "$ion_1_0 {Item:{id:1.}}\n$ion_1_0 {Item:{id:2.}}\n", 2, 0},
		{"ion timestamp", inputFormatIon, compressionNone, nil, "$ion_1_0 {Item:{id:2020-01-01T}}\n", 0, 1},
		{"gzip", inputFormatDynamoDBJSON, compressionGzip, nil, gzipString(t, `{"Item":{"id":{"N":"1"}}}`+"\n"), 1, 0},
		{"gzip declared but plain", inputFormatDynamoDBJSON, compressionGzip, nil, `{"Item":{"id":{"N":"1"}}}`, 0, 1},
		{"truncated gzip", inputFormatDynamoDBJSON, compressionGzip, nil, gzipString(t, strings.Repeat(`{"Item":{"id":{"N":"1"}}}`+"\n", 100))[:10], 0, 1},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			m := newTestStorage(t)
			job := &importJob{imp: Import{InputFormat: tt.format, Compression: tt.compression, Options: tt.options}, table: table}
			out := importOutcome{items: make(map[string]Item)}

			m.importObject(job, keyAttributeTypes(table), []byte(tt.body), &out)

			if len(out.items) != tt.wantItems || out.errorCount != tt.wantErrors {
				t.Errorf("imported %d items with %d errors, want %d items with %d errors",
					len(out.items), out.errorCount, tt.wantItems, tt.wantErrors)
			}
		})
	}
}

func gzipString(t *testing.T, s string) string {
	t.Helper()

	var buf bytes.Buffer

	zw := gzip.NewWriter(&buf)
	if _, err := io.WriteString(zw, s); err != nil {
		t.Fatalf("failed to gzip: %v", err)
	}

	if err := zw.Close(); err != nil {
		t.Fatalf("failed to gzip: %v", err)
	}

	return buf.String()
}

func TestOpenCompressed(t *testing.T) {
	t.Parallel()

	// A zstd frame holding the 26 bytes of payload in one raw block, written by
	// hand so the package needs no encoder: the magic number, a single-segment
	// frame header that states the content size, and the block header.
	payload := `{"Item":{"id":{"N":"1"}}}` + "\n"
	frame := append([]byte{0x28, 0xb5, 0x2f, 0xfd, 0x20, 0x1a, 0xd1, 0x00, 0x00}, payload...)

	if len(payload) != 0x1a {
		t.Fatalf("payload is %d bytes, the frame header says %d", len(payload), 0x1a)
	}

	r, err := openCompressed(compressionZstd, frame)
	if err != nil {
		t.Fatalf("openCompressed() error = %v", err)
	}

	defer func() { _ = r.Close() }()

	got, err := io.ReadAll(r)
	if err != nil || string(got) != payload {
		t.Fatalf("zstd decoded to %q, %v, want %q", got, err, payload)
	}

	if _, err := openCompressed(compressionGzip, []byte("not gzip")); err == nil {
		t.Error("openCompressed(gzip, garbage) succeeded, want an error")
	}
}

func TestImport_DuplicateKeysAreNotErrors(t *testing.T) {
	t.Parallel()

	table := &Table{
		KeySchema:            []KeySchemaElement{{AttributeName: "pk", KeyType: keyTypeHash}},
		AttributeDefinitions: []AttributeDefinition{{AttributeName: "pk", AttributeType: "S"}},
	}

	m := newTestStorage(t)
	job := &importJob{imp: Import{InputFormat: inputFormatDynamoDBJSON, Compression: compressionNone}, table: table}
	out := importOutcome{items: make(map[string]Item)}

	body := `{"Item":{"pk":{"S":"a"},"v":{"N":"1"}}}` + "\n" + `{"Item":{"pk":{"S":"a"},"v":{"N":"2"}}}` + "\n"

	m.importObject(job, keyAttributeTypes(table), []byte(body), &out)

	if out.errorCount != 0 || out.processedItem != 2 || out.importedItem != 2 || len(out.items) != 1 {
		t.Fatalf("outcome = %+v, want 2 processed, 2 imported and 1 distinct item", out)
	}

	for _, item := range out.items {
		if *item["v"].N != "2" {
			t.Errorf("v = %s, want the later record to win", *item["v"].N)
		}
	}
}

func TestFailInterruptedJobs(t *testing.T) {
	t.Parallel()

	m := newTestStorage(t)

	m.Tables["t"] = &tableData{Table: &Table{Name: "t", TableID: "id", TableStatus: statusCreating}, Items: map[string]Item{}}
	m.Exports["e"] = &Export{ARN: "e", Status: exportStatusInProgress}
	m.Exports["done"] = &Export{ARN: "done", Status: exportStatusCompleted}
	m.Imports["i"] = &Import{ARN: "i", Status: importStatusInProgress, TableName: "t", TableID: "id"}

	m.failInterruptedJobs()

	if got := m.Exports["e"]; got.Status != exportStatusFailed || got.FailureMessage == "" || got.EndTime.IsZero() {
		t.Errorf("interrupted export = %+v, want FAILED with a message and an end time", got)
	}

	if got := m.Exports["done"]; got.Status != exportStatusCompleted {
		t.Errorf("finished export status = %s, want it left COMPLETED", got.Status)
	}

	if got := m.Imports["i"]; got.Status != importStatusFailed || got.FailureMessage == "" {
		t.Errorf("interrupted import = %+v, want FAILED with a message", got)
	}

	if got := m.Tables["t"].Table.TableStatus; got != statusActive {
		t.Errorf("table status = %s, want %s so it is usable after the restart", got, statusActive)
	}
}

func TestDeleteTable_RemovesTags(t *testing.T) {
	t.Parallel()

	m := newTestStorage(t)
	req := &CreateTableRequest{
		TableName:            testSourceTable,
		KeySchema:            []KeySchemaElement{{AttributeName: "pk", KeyType: keyTypeHash}},
		AttributeDefinitions: []AttributeDefinition{{AttributeName: "pk", AttributeType: "S"}},
		Tags:                 []Tag{{Key: "team", Value: "platform"}},
	}

	table, err := m.CreateTable(t.Context(), req)
	if err != nil {
		t.Fatalf("CreateTable() error = %v", err)
	}

	if _, err := m.DeleteTable(t.Context(), testSourceTable); err != nil {
		t.Fatalf("DeleteTable() error = %v", err)
	}

	req.Tags = nil
	if _, err := m.CreateTable(t.Context(), req); err != nil {
		t.Fatalf("CreateTable() error = %v", err)
	}

	tags, err := m.ListTagsOfResource(t.Context(), table.TableARN)
	if err != nil || len(tags) != 0 {
		t.Errorf("tags of the recreated table = %v, %v, want none", tags, err)
	}
}

func TestImportTable_InvalidCsvOptions(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		csv  CsvOptions
	}{
		{"delimiter_not_allowed", CsvOptions{Delimiter: "#"}},
		{"delimiter_too_long", CsvOptions{Delimiter: ";;"}},
		{"header_list_empty", CsvOptions{HeaderList: []string{}}},
		{"header_list_too_long", CsvOptions{HeaderList: make([]string, 256)}},
		{"header_empty", CsvOptions{HeaderList: []string{"pk", ""}}},
		{"header_with_comma", CsvOptions{HeaderList: []string{"pk,name"}}},
		{"header_with_quote", CsvOptions{HeaderList: []string{`"pk"`}}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			m := newTestStorage(t)

			_, err := m.ImportTable(t.Context(), &ImportTableRequest{
				InputFormat:        inputFormatCSV,
				InputFormatOptions: &InputFormatOptions{Csv: &tt.csv},
				S3BucketSource:     &S3BucketSource{S3Bucket: testExportBucket},
				TableCreationParameters: &TableCreationParameters{
					TableName:            testTargetTable,
					KeySchema:            []KeySchemaElement{{AttributeName: "pk", KeyType: keyTypeHash}},
					AttributeDefinitions: []AttributeDefinition{{AttributeName: "pk", AttributeType: "S"}},
				},
			})

			var tErr *TableError
			if !errors.As(err, &tErr) || tErr.Code != "ValidationException" {
				t.Errorf("ImportTable() error = %v, want ValidationException", err)
			}
		})
	}
}

func TestExportTableToPointInTime_FilterSpecification(t *testing.T) {
	t.Parallel()

	m := newExportTestStorage(t, newMemoryObjectStore(testExportBucket))

	source, err := m.DescribeTable(t.Context(), testSourceTable)
	if err != nil {
		t.Fatalf("DescribeTable() error = %v", err)
	}

	_, err = m.ExportTableToPointInTime(t.Context(), &ExportTableToPointInTimeRequest{
		TableArn:            source.TableARN,
		S3Bucket:            testExportBucket,
		FilterSpecification: &struct{}{},
	})

	var tErr *TableError
	if !errors.As(err, &tErr) || tErr.Code != "ValidationException" {
		t.Errorf("ExportTableToPointInTime() error = %v, want ValidationException", err)
	}
}

// TestListTasks_Retention keeps tasks older than the retention period out of
// ListExports and ListImports.
func TestListTasks_Retention(t *testing.T) {
	t.Parallel()

	const (
		kept    = "started-inside-the-retention"
		expired = "started-before-the-retention"
		margin  = time.Hour
	)

	m := newTestStorage(t)

	for arn, age := range map[string]time.Duration{kept: taskListRetention - margin, expired: taskListRetention + margin} {
		m.Exports[arn] = &Export{ARN: arn, StartTime: time.Now().Add(-age)}
		m.Imports[arn] = &Import{ARN: arn, StartTime: time.Now().Add(-age)}
	}

	exports, _, err := m.ListExports(t.Context(), &ListExportsRequest{})
	if err != nil || len(exports) != 1 || exports[0].ExportArn != kept {
		t.Errorf("ListExports() = %v, %v, want only %s", exports, err, kept)
	}

	imports, _, err := m.ListImports(t.Context(), &ListImportsRequest{})
	if err != nil || len(imports) != 1 || imports[0].ImportArn != kept {
		t.Errorf("ListImports() = %v, %v, want only %s", imports, err, kept)
	}
}

func TestPageToken(t *testing.T) {
	t.Parallel()

	arns := []string{
		"arn:aws:dynamodb:us-east-1:000000000000:table/t/export/01234567890123-abcdef01",
		"arn:aws:dynamodb:us-east-1:000000000000:table/some-longer-name/import/01234567890123-abcdef01",
	}

	for _, arn := range arns {
		token := encodePageToken(arn)

		if len(token) < 112 || len(token)%16 != 0 || strings.Trim(token, "0123456789abcdef") != "" {
			t.Errorf("encodePageToken(%q) = %q, want a hex string of whole 16-digit groups, at least 112 long", arn, token)
		}

		if got, err := decodePageToken(token); err != nil || got != arn {
			t.Errorf("decodePageToken(%q) = %q, %v, want %q", token, got, err, arn)
		}
	}

	if _, err := decodePageToken("not hex"); err == nil {
		t.Error("decodePageToken(not hex) succeeded, want an error")
	}
}

func TestPITRWindowStart(t *testing.T) {
	t.Parallel()

	now := time.Now()

	tests := []struct {
		name    string
		pitr    *PointInTimeRecovery
		wantAge time.Duration
	}{
		{"enabled recently", &PointInTimeRecovery{EnabledAt: now.Add(-time.Hour), PeriodDays: 35}, time.Hour},
		{"enabled before the period", &PointInTimeRecovery{EnabledAt: now.Add(-100 * hoursPerDay * time.Hour), PeriodDays: 7}, 7 * hoursPerDay * time.Hour},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if age := now.Sub(pitrWindowStart(tt.pitr, now)); age != tt.wantAge {
				t.Errorf("window starts %v ago, want %v", age, tt.wantAge)
			}
		})
	}
}
