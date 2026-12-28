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

	done := runExport(t, m)

	if done.ExportStatus != exportStatusFailed || done.FailureCode != failureCodeInternalServerError ||
		done.FailureMessage != "kumo internal error: "+testPanicValue || done.EndTime == nil {
		t.Errorf("export = %+v, want FAILED with InternalServerError, the panic and an end time", done)
	}
}

func TestImport_PanicFailsTheImport(t *testing.T) {
	t.Parallel()

	store := &panickingObjectStore{memoryObjectStore: newMemoryObjectStore(testExportBucket)}
	m := newExportTestStorage(t, store)
	done := runExport(t, m)

	store.read = true
	started := importExport(t, m, done)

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
		t.Errorf("table = %+v, %v, want status ACTIVE", target, err)
	}
}
