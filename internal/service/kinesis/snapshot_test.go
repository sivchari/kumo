package kinesis

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sivchari/kumo/internal/storage"
)

// legacySnapshot is what kumo persisted for a stream of two shards before
// sequence numbers named their shard, with the arrival time left open: shard 0
// holds the numbers 3 and 5, and shard 1 the number 4.
const legacySnapshot = `{"streams":{"kept":{"stream":{"StreamName":"kept",` +
	`"StreamARN":"arn:aws:kinesis:us-east-1:000000000000:stream/kept","StreamStatus":"ACTIVE","ShardCount":2,` +
	`"RetentionPeriodHours":24,"StreamCreationTimestamp":"%[1]s",` +
	`"EnhancedMonitoring":[{"ShardLevelMetrics":[]}],"EncryptionType":"","KeyID":"",` +
	`"StreamModeDetails":{"StreamMode":"PROVISIONED"},"HasMoreShards":false,"OpenShardCount":2,"ConsumerCount":0},` +
	`"shards":{"shardId-000000000000":{"shard":{"ShardID":"shardId-000000000000","ParentShardID":"",` +
	`"AdjacentParentShardID":"","HashKeyRange":{"StartingHashKey":"0",` +
	`"EndingHashKey":"170141183460469231731687303715884105726"},` +
	`"SequenceNumberRange":{"StartingSequenceNumber":"000000000000000000001"}},"records":[` +
	`{"Data":"Zmlyc3Q=","PartitionKey":"pk","SequenceNumber":"000000000000000000003",` +
	`"ApproximateArrivalTimestamp":"%[1]s","EncryptionType":""},` +
	`{"Data":"c2Vjb25k","PartitionKey":"pk","SequenceNumber":"000000000000000000005",` +
	`"ApproximateArrivalTimestamp":"%[1]s","EncryptionType":""}]},` +
	`"shardId-000000000001":{"shard":{"ShardID":"shardId-000000000001","ParentShardID":"",` +
	`"AdjacentParentShardID":"","HashKeyRange":{"StartingHashKey":"170141183460469231731687303715884105727",` +
	`"EndingHashKey":"340282366920938463463374607431768211455"},` +
	`"SequenceNumberRange":{"StartingSequenceNumber":"000000000000000000002"}},"records":[` +
	`{"Data":"b3RoZXI=","PartitionKey":"pk","SequenceNumber":"000000000000000000004",` +
	`"ApproximateArrivalTimestamp":"%[1]s","EncryptionType":""}]}}}},"sequenceCounter":5}`

// jsonCall sends a request in JSON and decodes the response into out.
func jsonCall(t *testing.T, svc *Service, action, request string, out any) int {
	t.Helper()

	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", strings.NewReader(request))
	req.Header.Set("X-Amz-Target", svc.TargetPrefix()+"."+action)
	req.Header.Set("Content-Type", "application/x-amz-json-1.1")

	rec := httptest.NewRecorder()
	svc.DispatchAction(rec, req)

	if out != nil {
		if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
			t.Fatalf("%s: decode %s: %v", action, rec.Body.String(), err)
		}
	}

	return rec.Code
}

// readAfter returns the data of the records of a shard from a sequence number
// on, or the type of the error that refuses the iterator.
func readAfter(t *testing.T, svc *Service, shard string, iteratorType ShardIteratorType, number string) string {
	t.Helper()

	var iterator map[string]string

	status := jsonCall(t, svc, "GetShardIterator", fmt.Sprintf(
		`{"StreamName":"kept","ShardId":%q,"ShardIteratorType":%q,"StartingSequenceNumber":%q}`,
		shard, iteratorType, number), &iterator)
	if status != http.StatusOK {
		return iterator["__type"]
	}

	var page struct{ Records []struct{ Data string } }

	jsonCall(t, svc, "GetRecords", fmt.Sprintf(`{"ShardIterator":%q}`, iterator["ShardIterator"]), &page)

	data := make([]string, 0, len(page.Records))

	for _, r := range page.Records {
		decoded, err := base64.StdEncoding.DecodeString(r.Data)
		if err != nil {
			t.Fatalf("decode %q: %v", r.Data, err)
		}

		data = append(data, string(decoded))
	}

	return strings.Join(data, ",")
}

// TestMemoryStorage_LegacySnapshot checks that a snapshot of an earlier version
// loads, and that consumers can go on from the sequence numbers they saved.
func TestMemoryStorage_LegacySnapshot(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	snapshot := fmt.Sprintf(legacySnapshot, time.Now().Format(time.RFC3339Nano))

	if err := os.WriteFile(filepath.Join(dir, "kinesis.json"), []byte(snapshot), 0o600); err != nil {
		t.Fatalf("write snapshot: %v", err)
	}

	svc := New(NewMemoryStorage(WithDataDir(dir)))

	t.Cleanup(func() { storage.FlushSnapshots() })

	first, second := testShardID, "shardId-000000000001"

	var put struct{ SequenceNumber string }

	jsonCall(t, svc, "PutRecord",
		`{"StreamName":"kept","Data":"dGhpcmQ=","PartitionKey":"pk","ExplicitHashKey":"0"}`, &put)

	newNumber, ok := new(big.Int).SetString(put.SequenceNumber, 10)
	if !ok || newNumber.Cmp(big.NewInt(5)) <= 0 || strings.HasPrefix(put.SequenceNumber, "0") {
		t.Errorf("new sequence number %q, want one above the saved ones without leading zeros", put.SequenceNumber)
	}

	const at, after = ShardIteratorTypeAtSequenceNumber, ShardIteratorTypeAfterSequenceNumber

	tests := []struct {
		name, shard  string
		iteratorType ShardIteratorType
		number, want string
	}{
		{"after a saved number", first, after, "000000000000000000003", "second,third"},
		{"at a saved number", first, at, "000000000000000000005", "second,third"},
		{"at the start of the shard", first, at, "000000000000000000001", "first,second,third"},
		{"number of the other shard", first, after, "000000000000000000004", errInvalidArgument},
		{"start of the other shard", second, at, "000000000000000000001", errInvalidArgument},
		{"number never saved", first, at, "000000000000000000006", errInvalidArgument},
		{"new number", first, at, put.SequenceNumber, "third"},
		{"new number of the other shard", second, at, put.SequenceNumber, errInvalidArgument},
	}
	for _, tt := range tests {
		if got := readAfter(t, svc, tt.shard, tt.iteratorType, tt.number); got != tt.want {
			t.Errorf("%s: %q, want %q", tt.name, got, tt.want)
		}
	}

	var described struct {
		StreamDescriptionSummary struct {
			EncryptionType     string
			MaxRecordSizeInKiB int32
		}
	}

	jsonCall(t, svc, "DescribeStreamSummary", `{"StreamName":"kept"}`, &described)

	summary := described.StreamDescriptionSummary
	if summary.EncryptionType != "NONE" || summary.MaxRecordSizeInKiB != 1024 {
		t.Errorf("summary = %+v, want the defaults of a new stream", summary)
	}
}

// TestMemoryStorage_RestartKeepsSettings checks that the settings of a stream
// survive a restart of kumo.
func TestMemoryStorage_RestartKeepsSettings(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	store := NewMemoryStorage(WithDataDir(dir))
	svc := New(store)

	for _, call := range [][2]string{
		{"CreateStream", `{"StreamName":"kept","ShardCount":1,"Tags":{"team":"a"},"MaxRecordSizeInKiB":2048}`},
		{"IncreaseStreamRetentionPeriod", `{"StreamName":"kept","RetentionPeriodHours":72}`},
		{"StartStreamEncryption", `{"StreamName":"kept","EncryptionType":"KMS","KeyId":"alias/key"}`},
	} {
		if status := jsonCall(t, svc, call[0], call[1], nil); status != http.StatusOK {
			t.Fatalf("%s: status %d", call[0], status)
		}
	}

	if err := svc.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	t.Cleanup(func() { storage.FlushSnapshots() })

	restarted := New(NewMemoryStorage(WithDataDir(dir)))

	var described struct{ StreamDescriptionSummary map[string]any }

	jsonCall(t, restarted, "DescribeStreamSummary", `{"StreamName":"kept"}`, &described)

	var tags struct{ Tags []struct{ Key, Value string } }

	jsonCall(t, restarted, "ListTagsForStream", `{"StreamName":"kept"}`, &tags)

	summary := described.StreamDescriptionSummary
	got := fmt.Sprintf("%v %v %v %v %v", summary["RetentionPeriodHours"], summary["EncryptionType"], summary["KeyId"],
		summary["MaxRecordSizeInKiB"], tags.Tags)

	if want := "72 KMS alias/key 2048 [{team a}]"; got != want {
		t.Errorf("after restart: %s, want %s", got, want)
	}
}

// TestGetRecords_LeavesSnapshot checks that reading records changes nothing
// that kumo persists.
func TestGetRecords_LeavesSnapshot(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	store := NewMemoryStorage(WithDataDir(dir))
	// A save still pending would race the removal of dir.
	t.Cleanup(func() { _ = store.Close() })

	// settle writes everything that is scheduled, and waits for a write that
	// the flush loop already started.
	settle := func() {
		storage.FlushSnapshots()

		if err := storage.SaveNow(t.TempDir(), "barrier", json.RawMessage("{}")); err != nil {
			t.Fatalf("SaveNow: %v", err)
		}
	}

	createKinesisTestStream(t, store)
	putTestRecord(t, store, "kept")
	settle()

	path := filepath.Join(dir, "kinesis.json")
	if err := os.Remove(path); err != nil {
		t.Fatalf("remove snapshot: %v", err)
	}

	if got := readTestShard(t, store, ShardIteratorTypeTrimHorizon, ""); len(got) != 1 {
		t.Fatalf("read %q, want one record", got)
	}

	settle()

	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("reading wrote the snapshot again: %v", err)
	}
}
