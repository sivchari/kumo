package dynamodb

import (
	"context"
	"testing"
)

const testPanicValue = "object store bug"

// panickingObjectStore panics where a job writes or reads its objects.
type panickingObjectStore struct {
	*memoryObjectStore
	put  bool
	read bool
}

func (s *panickingObjectStore) PutObject(ctx context.Context, bucket, key, contentType string, body []byte) (string, error) {
	if s.put {
		panic(testPanicValue)
	}

	return s.memoryObjectStore.PutObject(ctx, bucket, key, contentType, body)
}

func (s *panickingObjectStore) GetObject(ctx context.Context, bucket, key string) ([]byte, error) {
	if s.read {
		panic(testPanicValue)
	}

	return s.memoryObjectStore.GetObject(ctx, bucket, key)
}

func TestExport_PanicFailsTheExport(t *testing.T) {
	t.Parallel()

	store := &panickingObjectStore{memoryObjectStore: newMemoryObjectStore(testExportBucket), put: true}
	m := newExportTestStorage(t, store)

	done := runExport(t, m, exportFormatDynamoDBJSON)

	if done.ExportStatus != exportStatusFailed || done.FailureCode != failureCodeInternalServerError ||
		done.FailureMessage != "kumo internal error: "+testPanicValue || done.EndTime == nil {
		t.Errorf("export = %+v, want FAILED with InternalServerError, the panic and an end time", done)
	}

	// The lock is free and the job is over, so the storage still works and closes.
	if _, err := m.DescribeTable(t.Context(), testSourceTable); err != nil {
		t.Errorf("DescribeTable() error = %v", err)
	}

	if err := m.Close(); err != nil {
		t.Errorf("Close() error = %v", err)
	}
}

func TestImport_PanicFailsTheImport(t *testing.T) {
	t.Parallel()

	store := &panickingObjectStore{memoryObjectStore: newMemoryObjectStore(testExportBucket)}
	m := newExportTestStorage(t, store)
	done := runExport(t, m, exportFormatDynamoDBJSON)

	store.read = true
	started := importExport(t, m, done, exportFormatDynamoDBJSON)

	m.jobs.Wait()

	imp, err := m.DescribeImport(t.Context(), started.ImportArn)
	if err != nil {
		t.Fatalf("DescribeImport() error = %v", err)
	}

	if imp.ImportStatus != importStatusFailed || imp.FailureCode != failureCodeInternalServerError ||
		imp.FailureMessage != "kumo internal error: "+testPanicValue || imp.EndTime == nil {
		t.Errorf("import = %+v, want FAILED with InternalServerError, the panic and an end time", imp)
	}

	target, err := m.DescribeTable(t.Context(), testTargetTable)
	if err != nil || target.TableStatus != statusActive {
		t.Fatalf("table = %+v, %v, want status ACTIVE", target, err)
	}

	item := Item{"pk": {S: strPtr("a")}}
	if _, err := m.PutItem(t.Context(), testTargetTable, item, false, ConditionInput{}); err != nil {
		t.Errorf("PutItem() into the table of the failed import error = %v", err)
	}
}

func TestReapExpiredItems_PanicReleasesTheLock(t *testing.T) {
	t.Parallel()

	m := newTestStorage(t)

	// A table without a description makes the round dereference nil.
	m.mu.Lock()
	m.Tables["broken"] = &tableData{}
	m.mu.Unlock()

	m.reapExpiredItems()

	if !m.mu.TryLock() {
		t.Fatal("the lock is still held after the round panicked")
	}

	delete(m.Tables, "broken")
	m.mu.Unlock()
}
