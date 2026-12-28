package dynamodb

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/sivchari/kumo/internal/service/dynamodbstreams"
	"github.com/sivchari/kumo/internal/streams"
)

const streamTableBody = `{"TableName":"t","KeySchema":[{"AttributeName":"pk","KeyType":"HASH"}],
	"AttributeDefinitions":[{"AttributeName":"pk","AttributeType":"S"}],
	"StreamSpecification":{"StreamEnabled":true,"StreamViewType":"NEW_AND_OLD_IMAGES"}}`

func withStreamStore(store *streams.Store) Option {
	return func(m *MemoryStorage) { m.streamStore = store }
}

// onlyShard returns the ID of the one shard of the stream.
func onlyShard(t *testing.T, store *streams.Store, arn string) string {
	t.Helper()

	_, shards, err := store.DescribeStream(arn)
	if err != nil {
		t.Fatal(err)
	}

	return shards[0].ShardID
}

// streamRecords returns what a consumer of the only shard reads with an
// iterator of the type.
func streamRecords(t *testing.T, store *streams.Store, arn, iteratorType, sequenceNumber string) []map[string]any {
	t.Helper()

	svc := dynamodbstreams.New(dynamodbstreams.NewMemoryStorage(store))
	ask := func(action string, body map[string]string) map[string]any {
		encoded, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}

		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", strings.NewReader(string(encoded)))
		req.Header.Set("X-Amz-Target", "DynamoDBStreams_20120810."+action)

		w := httptest.NewRecorder()
		svc.DispatchAction(w, req)

		var answered map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &answered); err != nil || w.Code != http.StatusOK {
			t.Fatalf("%s %s: status %d: %s", action, encoded, w.Code, w.Body)
		}

		return answered
	}

	iterator := ask("GetShardIterator", map[string]string{
		"StreamArn": arn, "ShardId": onlyShard(t, store, arn),
		"ShardIteratorType": iteratorType, "SequenceNumber": sequenceNumber,
	})
	next, _ := iterator["ShardIterator"].(string)
	listed, _ := ask("GetRecords", map[string]string{"ShardIterator": next})["Records"].([]any)
	records := make([]map[string]any, 0, len(listed))

	for _, record := range listed {
		fields, _ := record.(map[string]any)
		records = append(records, fields)
	}

	return records
}

func streamARN(t *testing.T, created answer) string {
	t.Helper()

	table, _ := created.body["TableDescription"].(map[string]any)

	arn, _ := table["LatestStreamArn"].(string)
	if arn == "" {
		t.Fatalf("no LatestStreamArn in %v", created.body)
	}

	return arn
}

// A consumer tells an item that Time to Live deleted from one that a client
// deleted by the userIdentity of the record.
func TestTTLDeletion_StreamRecord(t *testing.T) {
	t.Parallel()

	storage := NewMemoryStorage("", withStreamStore(streams.NewStore()))

	t.Cleanup(func() { _ = storage.Close() })

	svc := New(storage)
	arn := streamARN(t, mustCall(t, svc, "CreateTable", streamTableBody))

	mustCall(t, svc, "UpdateTimeToLive",
		`{"TableName":"t","TimeToLiveSpecification":{"Enabled":true,"AttributeName":"ttl"}}`)
	mustCall(t, svc, putItemAction, `{"TableName":"t","Item":{"pk":{"S":"old"},"ttl":{"N":"1000"}}}`)

	storage.deleteExpiredItems()

	records := streamRecords(t, storage.streamStore, arn, "TRIM_HORIZON", "")
	if len(records) != 2 {
		t.Fatalf("records = %v, want the insert and the removal", records)
	}

	want := map[string]any{"PrincipalId": "dynamodb.amazonaws.com", "Type": "Service"}
	if records[1]["eventName"] != "REMOVE" || !reflect.DeepEqual(records[1]["userIdentity"], want) {
		t.Errorf("record = %v, want a REMOVE by %v", records[1], want)
	}
}

// A stream outlives a restart, and a consumer resumes after the last sequence
// number it saw before it.
func TestRestart_StreamContinues(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	before := streams.NewStore()
	storage := NewMemoryStorage("", WithDataDir(dir), withStreamStore(before))
	svc := New(storage)
	arn := streamARN(t, mustCall(t, svc, "CreateTable", streamTableBody))

	for _, key := range []string{"a", "b"} {
		mustCall(t, svc, putItemAction, `{"TableName":"t","Item":{"pk":{"S":"`+key+`"}}}`)
	}

	seen := streamRecords(t, before, arn, "TRIM_HORIZON", "")
	change, _ := seen[len(seen)-1]["dynamodb"].(map[string]any)
	checkpoint, _ := change["SequenceNumber"].(string)
	shard := onlyShard(t, before, arn)

	if err := storage.Close(); err != nil {
		t.Fatal(err)
	}

	after := streams.NewStore()
	storage = NewMemoryStorage("", WithDataDir(dir), withStreamStore(after))

	t.Cleanup(func() { _ = storage.Close() })

	// Long enough for a clock of coarse steps to move on.
	time.Sleep(time.Millisecond)

	mustCall(t, New(storage), putItemAction, `{"TableName":"t","Item":{"pk":{"S":"c"}}}`)

	// A consumer keys its checkpoint by the shard.
	if got := onlyShard(t, after, arn); got != shard {
		t.Errorf("shard after the restart = %s, want %s", got, shard)
	}

	if records := streamRecords(t, after, arn, "AFTER_SEQUENCE_NUMBER", checkpoint); len(records) != 1 {
		t.Errorf("records after %q = %v, want the one written after the restart", checkpoint, records)
	}
}
