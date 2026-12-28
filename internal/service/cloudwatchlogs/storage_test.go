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

func TestDescribeLogGroups_ARNs(t *testing.T) {
	t.Parallel()

	storage := newStorageWithStream(t)

	resp, err := storage.DescribeLogGroups(t.Context(), &DescribeLogGroupsRequest{})
	if err != nil || len(resp.LogGroups) != 1 {
		t.Fatalf("DescribeLogGroups() = %+v, %v, want one group", resp, err)
	}

	arn := storage.buildLogGroupARN(testLogGroup)
	if got := resp.LogGroups[0]; got.LogGroupARN != arn+":*" || got.LogGroupArn != arn {
		t.Errorf("arn = %q, logGroupArn = %q, want %q and %q", got.LogGroupARN, got.LogGroupArn, arn+":*", arn)
	}
}

func TestDescribeLogGroups_Identifiers(t *testing.T) {
	t.Parallel()

	storage := newStorageWithStream(t)
	if err := storage.CreateLogGroup(t.Context(), &CreateLogGroupRequest{LogGroupName: "other"}); err != nil {
		t.Fatalf("failed to create log group: %v", err)
	}

	describe := func(req *DescribeLogGroupsRequest) ([]string, error) {
		resp, err := storage.DescribeLogGroups(t.Context(), req)
		if err != nil {
			return nil, err
		}

		var names []string
		for _, group := range resp.LogGroups {
			names = append(names, group.LogGroupName)
		}

		return names, nil
	}

	identifiers := []string{storage.buildLogGroupARN(testLogGroup), "unknown"}

	got, err := describe(&DescribeLogGroupsRequest{LogGroupIdentifiers: identifiers})
	if want := []string{testLogGroup}; err != nil || !slices.Equal(got, want) {
		t.Errorf("DescribeLogGroups() = %v, %v, want %v", got, err, want)
	}

	for name, req := range map[string]*DescribeLogGroupsRequest{
		"empty list":  {LogGroupIdentifiers: []string{}},
		"too many":    {LogGroupIdentifiers: make([]string, maxGroupIdentifiers+1)},
		"with prefix": {LogGroupIdentifiers: identifiers, LogGroupNamePrefix: testLogGroup},
	} {
		if _, err := describe(req); err == nil {
			t.Errorf("DescribeLogGroups() with %s = nil error, want one", name)
		}
	}
}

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

func TestMemoryStorage_EventTimesOfOlderSnapshot(t *testing.T) {
	t.Parallel()

	// The older kumo recorded the times of the events put first and last.
	const snapshot = `{"logGroups":{"g":{"group":{},"streams":{"s":{"stream":{"FirstEventTimestamp":5,"LastEventTimestamp":1},` +
		`"events":[{"Timestamp":5},{"Timestamp":9},{"Timestamp":1}]}}}}}`

	storage := NewMemoryStorage("")
	if err := storage.UnmarshalJSON([]byte(snapshot)); err != nil {
		t.Fatalf("UnmarshalJSON() = %v", err)
	}

	stream := describeTestStream(t, storage)
	if stream.FirstEventTimestamp == nil || *stream.FirstEventTimestamp != 1 ||
		stream.LastEventTimestamp == nil || *stream.LastEventTimestamp != 9 {
		t.Errorf("event times = %v and %v, want 1 and 9", stream.FirstEventTimestamp, stream.LastEventTimestamp)
	}
}

func TestFilterLogEvents_PutDuringSlowMatch(t *testing.T) {
	t.Parallel()

	storage := newStorageWithStream(t)
	now := time.Now().UnixMilli()
	putTestEvents(t, storage, now)

	// A matcher that waits for a put stands for a pattern that takes long.
	storage.parsePattern = func(string) (filterpattern.Matcher, error) {
		return func(string) bool {
			put := make(chan error, 1)

			go func() {
				events := []InputLogEvent{{Timestamp: now, Message: "during the match"}}
				_, err := storage.PutLogEvents(t.Context(), testLogGroup, testLogStream, events, "")
				put <- err
			}()

			select {
			case err := <-put:
				if err != nil {
					t.Errorf("PutLogEvents() failed: %v", err)
				}
			case <-time.After(5 * time.Second):
				t.Error("PutLogEvents waited for the match")
			}

			return true
		}, nil
	}

	resp, err := storage.FilterLogEvents(t.Context(), &FilterLogEventsRequest{LogGroupName: testLogGroup})
	if err != nil {
		t.Fatalf("FilterLogEvents() failed: %v", err)
	}

	// The search covers the events there were when it began.
	if len(resp.Events) != 1 {
		t.Errorf("FilterLogEvents() returned %d events, want 1", len(resp.Events))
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
