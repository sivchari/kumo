package kinesis

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

// The data of records that tests tell apart.
const (
	youngRecord = "young"
	nextRecord  = "second"
)

// putString writes a record to the test stream through the API.
func putString(t *testing.T, svc *Service, data string) {
	t.Helper()

	request := fmt.Sprintf(`{"StreamName":%q,"Data":%q,"PartitionKey":"pk","ExplicitHashKey":"0"}`,
		testStreamName, base64.StdEncoding.EncodeToString([]byte(data)))
	if status := jsonCall(t, svc, "PutRecord", request, nil); status != http.StatusOK {
		t.Fatalf("PutRecord: status %d", status)
	}
}

type recordPage struct {
	Records []struct {
		Data           string
		SequenceNumber string
	}
	NextShardIterator  string
	MillisBehindLatest int64
}

func (p recordPage) data() string {
	data := make([]string, 0, len(p.Records))

	for _, r := range p.Records {
		decoded, _ := base64.StdEncoding.DecodeString(r.Data)
		data = append(data, string(decoded))
	}

	return strings.Join(data, ",")
}

// iteratorFor returns an iterator of the first shard of the test stream. extra
// holds further members of the request.
func iteratorFor(t *testing.T, svc *Service, iteratorType ShardIteratorType, extra string) string {
	t.Helper()

	var out struct{ ShardIterator string }

	jsonCall(t, svc, "GetShardIterator", fmt.Sprintf(`{"StreamName":%q,"ShardId":%q,"ShardIteratorType":%q%s}`,
		testStreamName, testShardID, iteratorType, extra), &out)

	if out.ShardIterator == "" {
		t.Fatalf("no %s iterator", iteratorType)
	}

	return out.ShardIterator
}

func poll(t *testing.T, svc *Service, iterator string, limit int) recordPage {
	t.Helper()

	var page recordPage

	if status := jsonCall(t, svc, "GetRecords",
		fmt.Sprintf(`{"ShardIterator":%q,"Limit":%d}`, iterator, limit), &page); status != http.StatusOK {
		t.Fatalf("GetRecords: status %d", status)
	}

	return page
}

// TestGetRecords_Retention checks that records are gone once they are older than
// the retention period, and stay gone when the period grows afterwards.
func TestGetRecords_Retention(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		store := NewMemoryStorage()
		createKinesisTestStream(t, store)
		svc := New(store)
		horizon := func() string { return poll(t, svc, iteratorFor(t, svc, ShardIteratorTypeTrimHorizon, ""), 10).data() }

		putString(t, svc, "old")

		number := poll(t, svc, iteratorFor(t, svc, ShardIteratorTypeTrimHorizon, ""), 10)

		time.Sleep(20 * time.Hour)
		putString(t, svc, youngRecord)
		time.Sleep(4 * time.Hour)

		if got := horizon(); got != "old,young" {
			t.Errorf("at 24h: %q", got)
		}

		time.Sleep(time.Second)

		if got := horizon(); got != youngRecord {
			t.Errorf("past 24h: %q", got)
		}

		// A number of a record that is gone reads on from the oldest one.
		after := iteratorFor(t, svc, ShardIteratorTypeAfterSequenceNumber,
			fmt.Sprintf(`,"StartingSequenceNumber":%q`, number.Records[0].SequenceNumber))
		if got := poll(t, svc, after, 10).data(); got != youngRecord {
			t.Errorf("after a trimmed record: %q", got)
		}

		if status := jsonCall(t, svc, "IncreaseStreamRetentionPeriod",
			fmt.Sprintf(`{"StreamName":%q,"RetentionPeriodHours":48}`, testStreamName), nil); status != http.StatusOK {
			t.Fatalf("IncreaseStreamRetentionPeriod: status %d", status)
		}

		if got := horizon(); got != youngRecord {
			t.Errorf("after the increase: %q", got)
		}

		time.Sleep(30 * time.Hour)

		if got := horizon(); got != youngRecord {
			t.Errorf("within 48h: %q", got)
		}
	})
}

// TestGetRecords_MillisBehindLatest checks the distance to the latest record in
// time, which is zero once nothing is left to read.
func TestGetRecords_MillisBehindLatest(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		store := NewMemoryStorage()
		createKinesisTestStream(t, store)
		svc := New(store)

		putString(t, svc, "first")
		putString(t, svc, nextRecord)
		time.Sleep(3 * time.Second)

		page := poll(t, svc, iteratorFor(t, svc, ShardIteratorTypeTrimHorizon, ""), 1)
		if page.MillisBehindLatest != 3000 {
			t.Errorf("behind: %d, want 3000", page.MillisBehindLatest)
		}

		if rest := poll(t, svc, page.NextShardIterator, 1); rest.MillisBehindLatest != 0 || rest.data() != nextRecord {
			t.Errorf("caught up: %q, %d behind", rest.data(), rest.MillisBehindLatest)
		}
	})
}

// TestGetShardIterator_AtTimestamp checks that an AT_TIMESTAMP iterator starts
// at the first record of that time or later, even one that is yet to come.
func TestGetShardIterator_AtTimestamp(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		store := NewMemoryStorage()
		createKinesisTestStream(t, store)
		svc := New(store)
		start := time.Now()

		putString(t, svc, "first")
		time.Sleep(time.Second)
		putString(t, svc, nextRecord)

		at := func(offset time.Duration) string {
			return iteratorFor(t, svc, ShardIteratorTypeAtTimestamp,
				fmt.Sprintf(`,"Timestamp":%.3f`, float64(start.Add(offset).UnixMilli())/1000))
		}

		for _, tt := range []struct {
			offset time.Duration
			want   string
		}{
			{-time.Hour, "first,second"},
			{0, "first,second"},
			{time.Millisecond, nextRecord},
			{time.Second, nextRecord},
		} {
			if got := poll(t, svc, at(tt.offset), 10).data(); got != tt.want {
				t.Errorf("at %s: %q, want %q", tt.offset, got, tt.want)
			}
		}

		later := poll(t, svc, at(time.Minute), 10)
		putString(t, svc, "too early")
		time.Sleep(time.Minute)
		putString(t, svc, "in time")

		if got := poll(t, svc, later.NextShardIterator, 10).data(); got != "in time" {
			t.Errorf("after a wait: %q, want in time", got)
		}
	})
}

// TestGetRecords_PageBytes checks that a page holds 10 MiB of records, and a
// single record however large it is.
func TestGetRecords_PageBytes(t *testing.T) {
	t.Parallel()

	store := NewMemoryStorage()
	if status := jsonCall(t, New(store), "CreateStream",
		fmt.Sprintf(`{"StreamName":%q,"ShardCount":1,"MaxRecordSizeInKiB":10240}`, testStreamName),
		nil); status != http.StatusOK {
		t.Fatalf("CreateStream: status %d", status)
	}

	// The records go in and out through the storage, which spares encoding them.
	large := strings.Repeat("x", 4<<20)
	for range 3 {
		putTestRecord(t, store, large)
	}

	iterator, err := store.GetShardIterator(t.Context(), testStreamName, testShardID,
		string(ShardIteratorTypeTrimHorizon), "", 0)
	if err != nil {
		t.Fatalf("GetShardIterator: %v", err)
	}

	for _, want := range []int{2, 1} {
		records, next, _, err := store.GetRecords(t.Context(), iterator, 0)
		if err != nil {
			t.Fatalf("GetRecords: %v", err)
		}

		if len(records) != want {
			t.Fatalf("page holds %d records, want %d", len(records), want)
		}

		iterator = next
	}
}

// TestPutRecord_AutoDistribution checks that a stream that places its records
// itself needs no partition key and spreads them over its shards.
func TestPutRecord_AutoDistribution(t *testing.T) {
	t.Parallel()

	svc := New(NewMemoryStorage())
	if status := jsonCall(t, svc, "CreateStream",
		`{"StreamName":"auto","RecordDistributionStrategy":"AUTO"}`, nil); status != http.StatusOK {
		t.Fatalf("CreateStream: status %d", status)
	}

	shards := make(map[string]bool)

	for range 4 {
		var out struct{ ShardID string }

		jsonCall(t, svc, "PutRecord", `{"StreamName":"auto","Data":"eA=="}`, &out)

		shards[out.ShardID] = true
	}

	if len(shards) != 4 {
		t.Errorf("4 records went to %v, want each of the 4 shards", shards)
	}
}
