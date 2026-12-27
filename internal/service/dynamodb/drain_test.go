package dynamodb

import (
	"context"
	"testing"
	"testing/synctest"
	"time"
)

// heldStore holds every PutObject and ListKeys until release is closed.
type heldStore struct {
	*memoryObjectStore

	release chan struct{}
}

func (s heldStore) PutObject(ctx context.Context, bucket, key, contentType string, body []byte) (string, error) {
	<-s.release

	return s.memoryObjectStore.PutObject(ctx, bucket, key, contentType, body)
}

func (s heldStore) ListKeys(ctx context.Context, bucket, prefix string) ([]string, error) {
	<-s.release

	return s.memoryObjectStore.ListKeys(ctx, bucket, prefix)
}

func startExport(t *testing.T, m *MemoryStorage) string {
	t.Helper()

	source, err := m.DescribeTable(t.Context(), testSourceTable)
	if err != nil {
		t.Fatalf("DescribeTable() error = %v", err)
	}

	export, err := m.ExportTableToPointInTime(t.Context(), &ExportTableToPointInTimeRequest{
		TableArn: source.TableARN, S3Bucket: testExportBucket, S3Prefix: testExportPrefix,
	})
	if err != nil {
		t.Fatalf("ExportTableToPointInTime() error = %v", err)
	}

	return export.ExportArn
}

func TestDrain_WaitsForTheExport(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		store := newMemoryObjectStore(testExportBucket)
		m := newExportTestStorage(t, store)
		release := make(chan struct{})
		m.SetObjectStore(heldStore{memoryObjectStore: store, release: release})
		arn := startExport(t, m)

		drained := make(chan error, 1)

		go func() { drained <- m.Drain(t.Context()) }()

		synctest.Wait()

		if len(drained) != 0 {
			t.Error("Drain() returned while the export was running")
		}

		close(release)

		if err := <-drained; err != nil {
			t.Fatalf("Drain() error = %v", err)
		}

		export, err := m.DescribeExport(t.Context(), arn)
		if err != nil || export.ExportStatus != exportStatusCompleted {
			t.Errorf("export after Drain() = %+v, %v, want COMPLETED", export, err)
		}
	})
}

// The services behind DynamoDB cannot close while it waits, and a job Drain has
// failed has nothing left to report.
func TestClose_DoesNotWaitForTheJobsDrainGaveUp(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		store := newMemoryObjectStore(testExportBucket)
		m := newExportTestStorage(t, store)
		release := make(chan struct{})
		m.SetObjectStore(heldStore{memoryObjectStore: store, release: release})
		startExport(t, m)

		ended, cancel := context.WithCancel(t.Context())
		cancel()

		if err := m.Drain(ended); err == nil {
			t.Error("Drain() with a job still running succeeded")
		}

		closed := make(chan error, 1)

		go func() { closed <- m.Close() }()

		synctest.Wait()

		if len(closed) == 0 {
			t.Error("Close() waits for a job that Drain gave up")
		}

		close(release)
		m.jobs.Wait()

		if err := <-closed; err != nil {
			t.Errorf("Close() error = %v", err)
		}
	})
}

// Close without a drain before it waits for the jobs, but not for longer than
// the server has to stop.
func TestClose_GivesUpOnJobsAfterASecond(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		store := newMemoryObjectStore(testExportBucket)
		m := newExportTestStorage(t, store)
		release := make(chan struct{})
		m.SetObjectStore(heldStore{memoryObjectStore: store, release: release})
		exportARN := startExport(t, m)

		synctest.Wait()

		start := time.Now()

		if err := m.Close(); err != nil {
			t.Fatalf("Close() error = %v", err)
		}

		if elapsed := time.Since(start); elapsed != time.Second {
			t.Errorf("gave up after %s, want 1s", elapsed)
		}

		export, err := m.DescribeExport(t.Context(), exportARN)
		if err != nil {
			t.Fatalf("DescribeExport() error = %v", err)
		}

		if export.ExportStatus != exportStatusFailed {
			t.Errorf("export status = %s, want %s", export.ExportStatus, exportStatusFailed)
		}

		close(release)
		m.jobs.Wait()
	})
}

// What a job writes after the drain has given up may reach a service that no
// longer saves, so the job must not be recorded as done.
func TestDrain_FailsTheJobsThatOutlastIt(t *testing.T) {
	t.Parallel()

	store := newMemoryObjectStore(testExportBucket)
	m := newExportTestStorage(t, store)
	done := runExport(t, m, exportFormatDynamoDBJSON)

	release := make(chan struct{})
	m.SetObjectStore(heldStore{memoryObjectStore: store, release: release})
	exportARN := startExport(t, m)
	importARN := importExport(t, m, done, exportFormatDynamoDBJSON).ImportArn

	ended, cancel := context.WithCancel(t.Context())
	cancel()

	if err := m.Drain(ended); err == nil {
		t.Error("Drain() with jobs still running succeeded")
	}

	assertFailed := func() {
		t.Helper()

		export, err := m.DescribeExport(t.Context(), exportARN)
		if err != nil || export.ExportStatus != exportStatusFailed {
			t.Errorf("export = %+v, %v, want FAILED", export, err)
		}

		imported, err := m.DescribeImport(t.Context(), importARN)
		if err != nil || imported.ImportStatus != importStatusFailed {
			t.Errorf("import = %+v, %v, want FAILED", imported, err)
		}

		if target, err := m.DescribeTable(t.Context(), testTargetTable); err != nil || target.ItemCount != 0 {
			t.Errorf("target table = %+v, %v, want it empty", target, err)
		}
	}

	assertFailed()
	close(release)
	m.jobs.Wait()
	assertFailed()
}
