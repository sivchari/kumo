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
		item := Item{"pk": {S: strPtr(pk)}, "n": {N: strPtr("1.5")}}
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
func runExport(t *testing.T, m *MemoryStorage) *ExportDescription {
	t.Helper()

	source, err := m.DescribeTable(t.Context(), testSourceTable)
	if err != nil {
		t.Fatalf("DescribeTable() error = %v", err)
	}

	started, err := m.ExportTableToPointInTime(t.Context(), &ExportTableToPointInTimeRequest{
		TableArn:     source.TableARN,
		S3Bucket:     testExportBucket,
		S3Prefix:     testExportPrefix,
		ExportFormat: exportFormatDynamoDBJSON,
	})
	if err != nil {
		t.Fatalf("ExportTableToPointInTime() error = %v", err)
	}

	m.jobs.Wait()

	done, err := m.DescribeExport(t.Context(), started.ExportArn)
	if err != nil {
		t.Fatalf("DescribeExport() error = %v", err)
	}

	return done
}

// importExport starts an import of an export's data files into the target table.
func importExport(t *testing.T, m *MemoryStorage, export *ExportDescription) *ImportTableDescription {
	t.Helper()

	source, err := m.DescribeTable(t.Context(), testSourceTable)
	if err != nil {
		t.Fatalf("DescribeTable() error = %v", err)
	}

	imported, err := m.ImportTable(t.Context(), &ImportTableRequest{
		InputFormat:          inputFormatDynamoDBJSON,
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

// TestImport_TableIsCreatingWhileRunning keeps the import from reading S3 until
// the test has looked at it.
func TestImport_TableIsCreatingWhileRunning(t *testing.T) {
	t.Parallel()

	store := newMemoryObjectStore(testExportBucket)
	m := newExportTestStorage(t, store)

	done := runExport(t, m)

	store.gate = make(chan struct{})

	imported := importExport(t, m, done)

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

// A large export is split into several data files, which together hold every
// item once; an empty table still writes one file.
func TestExport_DataFiles(t *testing.T) {
	t.Parallel()

	for _, items := range []int{0, exportItemsPerFile + 1} {
		job := &exportJob{
			export: Export{ARN: "arn:aws:dynamodb:us-east-1:000000000000:table/t/export/1-a", S3Bucket: testExportBucket, Format: exportFormatDynamoDBJSON},
			store:  newMemoryObjectStore(testExportBucket),
		}

		for range items {
			job.items = append(job.items, Item{"pk": {N: strPtr("1")}})
		}

		if outcome := job.run(t.Context()); outcome.failureCode != "" || outcome.itemCount != int64(items) {
			t.Fatalf("run() of %d items = %+v", items, outcome)
		}

		keys, err := job.store.ListKeys(t.Context(), testExportBucket, "AWSDynamoDB/1-a/data/")
		if want := max(1, (items+exportItemsPerFile-1)/exportItemsPerFile); err != nil || len(keys) != want {
			t.Fatalf("data files of %d items = %v, %v, want %d", items, keys, err, want)
		}

		written := 0

		for _, key := range keys {
			written += gzipLines(t, job.store, key)
		}

		if written != items {
			t.Errorf("data files of %d items hold %d lines", items, written)
		}
	}
}

func gzipLines(t *testing.T, store ObjectStore, key string) int {
	t.Helper()

	body, err := store.GetObject(t.Context(), testExportBucket, key)
	if err != nil {
		t.Fatal(err)
	}

	r, err := gzip.NewReader(bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}

	data, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}

	return bytes.Count(data, []byte("\n"))
}

// keyedByID returns a table keyed by "id" of idType, which also defines the
// index key "blob".
func keyedByID(idType string) *Table {
	return &Table{
		KeySchema:            []KeySchemaElement{{AttributeName: "id", KeyType: keyTypeHash}},
		AttributeDefinitions: []AttributeDefinition{{AttributeName: "id", AttributeType: idType}, {AttributeName: "blob", AttributeType: "B"}},
	}
}

func TestImport_Formats(t *testing.T) {
	t.Parallel()

	table, texts := keyedByID("N"), keyedByID("S")

	tests := []struct {
		name        string
		table       *Table
		format      string
		compression string
		options     *InputFormatOptions
		body        string
		wantItems   int
		wantErrors  int64
	}{
		{"csv with header", table, inputFormatCSV, compressionNone, nil, "id,name\n1,a\n2,b\n", 2, 0},
		{"csv with header list", table, inputFormatCSV, compressionNone,
			&InputFormatOptions{Csv: &CsvOptions{Delimiter: "|", HeaderList: []string{"id", "name"}}}, "1|a\n2|b\n3|c\n", 3, 0},
		{"csv skips empty columns", table, inputFormatCSV, compressionNone, nil, "id,name\n1,\n", 1, 0},
		{"csv wrong column count", table, inputFormatCSV, compressionNone, nil, "id,name\n1\n2,b\n", 1, 1},
		{"csv bad number key", table, inputFormatCSV, compressionNone, nil, "id,name\nx,a\n3,c\n", 1, 1},
		{"csv bad quote", table, inputFormatCSV, compressionNone, nil, "id,name\n1,\"a\n", 0, 1},
		{"csv missing key column", table, inputFormatCSV, compressionNone, nil, "name\na\n", 0, 1},
		{"csv empty key", texts, inputFormatCSV, compressionNone, nil, "id,name\n\"\",a\n", 0, 1},
		{"csv key that is not UTF-8", texts, inputFormatCSV, compressionNone, nil, "id\n\xff\n", 0, 1},
		{"json lines with blank lines", table, inputFormatDynamoDBJSON, compressionNone, nil,
			"\n{\"Item\":{\"id\":{\"N\":\"1\"}}}\n\n{\"Item\":{\"id\":{\"N\":\"2\"}}}", 2, 0},
		{"json key of the wrong type", table, inputFormatDynamoDBJSON, compressionNone, nil, `{"Item":{"id":{"S":"1"}}}`, 0, 1},
		{"json value without a type", table, inputFormatDynamoDBJSON, compressionNone, nil, `{"Item":{"id":{"N":"1"},"x":{}}}`, 0, 1},
		{"json repeated number in a set", table, inputFormatDynamoDBJSON, compressionNone, nil,
			`{"Item":{"id":{"N":"1"},"x":{"NS":["1","1.0"]}}}`, 0, 1},
		{"json index key of the wrong type", table, inputFormatDynamoDBJSON, compressionNone, nil,
			`{"Item":{"id":{"N":"1"},"blob":{"S":"x"}}}`, 0, 1},
		{"json empty item", table, inputFormatDynamoDBJSON, compressionNone, nil, `{"Item":{}}`, 0, 1},
		{"ion", table, inputFormatIon, compressionNone, nil, "$ion_1_0 {Item:{id:1.}}\n$ion_1_0 {Item:{id:2.}}\n", 2, 0},
		{"gzip declared but plain", table, inputFormatDynamoDBJSON, compressionGzip, nil, `{"Item":{"id":{"N":"1"}}}`, 0, 1},
		{"truncated gzip", table, inputFormatDynamoDBJSON, compressionGzip, nil,
			gzipString(t, strings.Repeat(`{"Item":{"id":{"N":"1"}}}`+"\n", 100))[:10], 0, 1},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			m := newTestStorage(t)
			job := &importJob{imp: Import{InputFormat: tt.format, Compression: tt.compression, Options: tt.options}, table: tt.table}
			out := importOutcome{items: make(map[string]Item)}

			m.importObject(job, keyAttributeTypes(tt.table), []byte(tt.body), &out)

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

// The SDK of the integration tests cannot send a FilterSpecification.
func TestExportTableToPointInTime_FilterRefused(t *testing.T) {
	t.Parallel()

	service := New(newExportTestStorage(t, newMemoryObjectStore(testExportBucket)))

	got := call(t, service, "ExportTableToPointInTime",
		`{"TableArn":"arn:aws:dynamodb:us-east-1:000000000000:table/`+testSourceTable+
			`","S3Bucket":"`+testExportBucket+`","FilterSpecification":{"FilterExpression":"pk = :p"}}`)

	assertRefusal(t, got, "FilterSpecification is not supported by kumo")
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
