package cloudwatchlogs

import (
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/sivchari/kumo/internal/service/cloudwatchlogs/filterpattern"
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

func TestMemoryStorage_OlderSnapshot(t *testing.T) {
	t.Parallel()

	// The older kumo recorded no ingestionTime for an event, and the times of
	// the events put first and last for a stream.
	const snapshot = `{"logGroups":{"g":{"group":{},"streams":{"s":{` +
		`"stream":{"FirstEventTimestamp":5,"LastEventTimestamp":1,"LastIngestionTime":7},` +
		`"events":[{"Timestamp":5},{"Timestamp":9},{"Timestamp":1}]}}}}}`

	storage := NewMemoryStorage("")
	if err := storage.UnmarshalJSON([]byte(snapshot)); err != nil {
		t.Fatalf("UnmarshalJSON() = %v", err)
	}

	streams, err := storage.DescribeLogStreams(t.Context(), &DescribeLogStreamsRequest{LogGroupName: testLogGroup})
	if err != nil || len(streams.LogStreams) != 1 {
		t.Fatalf("failed to describe the log stream: %v", err)
	}

	stream := streams.LogStreams[0]
	if stream.FirstEventTimestamp == nil || *stream.FirstEventTimestamp != 1 ||
		stream.LastEventTimestamp == nil || *stream.LastEventTimestamp != 9 {
		t.Errorf("event times = %v and %v, want 1 and 9", stream.FirstEventTimestamp, stream.LastEventTimestamp)
	}

	got, err := storage.GetLogEvents(t.Context(), &GetLogEventsRequest{LogGroupName: testLogGroup, LogStreamName: testLogStream})
	if err != nil || len(got.Events) != 3 || got.Events[0].IngestionTime != 7 {
		t.Fatalf("GetLogEvents() = %+v, %v, want three events ingested at 7", got, err)
	}

	// It saved no class for a group created without one.
	groups, err := storage.DescribeLogGroups(t.Context(), &DescribeLogGroupsRequest{LogGroupClass: classStandard})
	if err != nil || len(groups.LogGroups) != 1 {
		t.Fatalf("DescribeLogGroups() = %+v, %v, want the group as a Standard one", groups, err)
	}
}

// The test module's SDK has no FilterLogEvents startFromHead to ask for this.
func TestFilterLogEvents_NewestFirst(t *testing.T) {
	t.Parallel()

	storage := newStorageWithStream(t)
	now := time.Now().UnixMilli()
	putTestEvents(t, storage, now-4, now-3, now-2, now-1, now)

	start, limit, fromHead := now-time.Hour.Milliseconds(), int32(2), false
	req := &FilterLogEventsRequest{LogGroupName: testLogGroup, StartTime: &start, Limit: &limit, StartFromHead: &fromHead}

	var got []int64

	for range 5 {
		resp, err := storage.FilterLogEvents(t.Context(), req)
		if err != nil {
			t.Fatalf("FilterLogEvents() = %v", err)
		}

		for _, event := range resp.Events {
			got = append(got, now-event.Timestamp)
		}

		if resp.NextToken == "" {
			break
		}

		// The token keeps the direction without startFromHead.
		req.NextToken, req.StartFromHead = resp.NextToken, nil
	}

	if want := []int64{0, 1, 2, 3, 4}; !slices.Equal(got, want) {
		t.Errorf("ages of the events read = %v, want %v", got, want)
	}
}

func TestFilterDirection_StartTime(t *testing.T) {
	t.Parallel()

	newestFirst, oldestFirst := false, true
	old, since := int64(newestFirstSince-1), int64(newestFirstSince)

	tests := []struct {
		name          string
		startFromHead *bool
		startTime     *int64
		want          string
		wantErr       bool
	}{
		{name: "default", want: cursorForward},
		{name: "oldest first", startFromHead: &oldestFirst, want: cursorForward},
		{name: "newest first", startFromHead: &newestFirst, startTime: &since, want: cursorBackward},
		{name: "newest first without a start", startFromHead: &newestFirst, wantErr: true},
		{name: "newest first from before 2024", startFromHead: &newestFirst, startTime: &old, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := filterDirection(eventCursor{}, tt.startFromHead, tt.startTime)
			if (err != nil) != tt.wantErr || got != tt.want {
				t.Errorf("filterDirection() = %q, %v, want %q, wantErr %t", got, err, tt.want, tt.wantErr)
			}
		})
	}
}

// A slow pattern must not hold up PutLogEvents.
func TestFilterLogEvents_MatchesWithoutLock(t *testing.T) {
	t.Parallel()

	storage := newStorageWithStream(t)
	putTestEvents(t, storage, time.Now().UnixMilli())

	storage.parsePattern = func(string) (filterpattern.Matcher, error) {
		return func(string) bool {
			if !storage.mu.TryLock() {
				t.Error("FilterLogEvents matches while it holds the storage lock")

				return false
			}

			storage.mu.Unlock()

			return true
		}, nil
	}

	if _, err := storage.FilterLogEvents(t.Context(), &FilterLogEventsRequest{LogGroupName: testLogGroup}); err != nil {
		t.Fatalf("FilterLogEvents() failed: %v", err)
	}
}
