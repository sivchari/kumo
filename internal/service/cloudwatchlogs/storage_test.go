package cloudwatchlogs

import (
	"testing"
	"testing/synctest"
	"time"
)

const (
	testLogGroup  = "g"
	testLogStream = "s"
)

// newStorageWithStream returns a storage that holds testLogStream in testLogGroup.
func newStorageWithStream(t *testing.T) *MemoryStorage {
	t.Helper()

	storage := NewMemoryStorage("http://localhost:4566")
	if err := storage.CreateLogGroup(t.Context(), &CreateLogGroupRequest{LogGroupName: testLogGroup}); err != nil {
		t.Fatalf("failed to create log group: %v", err)
	}

	if err := storage.CreateLogStream(t.Context(), testLogGroup, testLogStream); err != nil {
		t.Fatalf("failed to create log stream: %v", err)
	}

	return storage
}

// putTestEvents puts a batch of events with these timestamps into testLogStream.
func putTestEvents(t *testing.T, storage *MemoryStorage, timestamps ...int64) {
	t.Helper()

	events := make([]InputLogEvent, len(timestamps))
	for i, timestamp := range timestamps {
		events[i] = InputLogEvent{Timestamp: timestamp, Message: "event"}
	}

	if _, err := storage.PutLogEvents(t.Context(), testLogGroup, testLogStream, events, ""); err != nil {
		t.Fatalf("failed to put log events: %v", err)
	}
}

// describeTestStream returns what DescribeLogStreams says about testLogStream.
func describeTestStream(t *testing.T, storage *MemoryStorage) LogStreamResponse {
	t.Helper()

	resp, err := storage.DescribeLogStreams(t.Context(), &DescribeLogStreamsRequest{LogGroupName: testLogGroup})
	if err != nil || len(resp.LogStreams) != 1 {
		t.Fatalf("failed to describe the log stream: %v", err)
	}

	return resp.LogStreams[0]
}

func TestLogEvents_IngestionTime(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		storage := newStorageWithStream(t)
		ingested := time.Now().UnixMilli()
		putTestEvents(t, storage, ingested)

		// The time of ingestion, not that of the request that reads the event.
		time.Sleep(time.Hour)

		got, err := storage.GetLogEvents(t.Context(), &GetLogEventsRequest{LogGroupName: testLogGroup, LogStreamName: testLogStream})
		if err != nil || len(got.Events) != 1 || got.Events[0].IngestionTime != ingested {
			t.Fatalf("GetLogEvents() = %+v, %v, want one event ingested at %d", got, err, ingested)
		}

		filtered, err := storage.FilterLogEvents(t.Context(), &FilterLogEventsRequest{LogGroupName: testLogGroup})
		if err != nil || len(filtered.Events) != 1 || filtered.Events[0].IngestionTime != ingested {
			t.Fatalf("FilterLogEvents() = %+v, %v, want one event ingested at %d", filtered, err, ingested)
		}
	})
}

func TestMemoryStorage_IngestionTimeOfOlderSnapshot(t *testing.T) {
	t.Parallel()

	const snapshot = `{"logGroups":{"g":{"group":{},"streams":{"s":{"stream":{"LastIngestionTime":7},"events":[{"Timestamp":1,"Message":"a"}]}}}}}`

	storage := NewMemoryStorage("")
	if err := storage.UnmarshalJSON([]byte(snapshot)); err != nil {
		t.Fatalf("UnmarshalJSON() = %v", err)
	}

	got, err := storage.GetLogEvents(t.Context(), &GetLogEventsRequest{LogGroupName: testLogGroup, LogStreamName: testLogStream})
	if err != nil || len(got.Events) != 1 || got.Events[0].IngestionTime != 7 {
		t.Fatalf("GetLogEvents() = %+v, %v, want one event ingested at 7", got, err)
	}
}

func TestPutLogEvents_EventTimesAcrossBatches(t *testing.T) {
	t.Parallel()

	storage := newStorageWithStream(t)
	now := time.Now().UnixMilli()

	putTestEvents(t, storage, now-3000, now-1000)
	putTestEvents(t, storage, now-5000, now-2000)

	stream := describeTestStream(t, storage)
	if stream.FirstEventTimestamp == nil || *stream.FirstEventTimestamp != now-5000 {
		t.Errorf("FirstEventTimestamp = %v, want %d", stream.FirstEventTimestamp, now-5000)
	}

	if stream.LastEventTimestamp == nil || *stream.LastEventTimestamp != now-1000 {
		t.Errorf("LastEventTimestamp = %v, want %d", stream.LastEventTimestamp, now-1000)
	}

	// AWS always reports 0 for a stream.
	if stream.StoredBytes != 0 {
		t.Errorf("StoredBytes = %d, want 0", stream.StoredBytes)
	}
}
