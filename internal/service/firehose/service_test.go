package firehose

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/sivchari/kumo/internal/storage"
)

const createStream = "CreateDeliveryStream"

const s3Destination = `"ExtendedS3DestinationConfiguration":` +
	`{"BucketARN":"arn:aws:s3:::bucket","RoleARN":"arn:aws:iam::000000000000:role/firehose","Prefix":"in/"}`

const kinesisSource = `"DeliveryStreamType":"KinesisStreamAsSource","KinesisStreamSourceConfiguration":` +
	`{"KinesisStreamARN":"arn:aws:kinesis:us-east-1:000000000000:stream/in",` +
	`"RoleARN":"arn:aws:iam::000000000000:role/source"}`

// TestMain keeps the background flusher from ticking, so that the tests alone
// decide when a scheduled snapshot is written.
func TestMain(m *testing.M) {
	if err := os.Setenv("KUMO_PERSIST_FLUSH_INTERVAL_MS", "3600000"); err != nil {
		panic(err)
	}

	os.Exit(m.Run())
}

// send dispatches an action to svc and returns the response.
func send(t *testing.T, svc *Service, action, body string) *httptest.ResponseRecorder {
	t.Helper()

	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", strings.NewReader(body))
	req.Header.Set("X-Amz-Target", "Firehose_20150804."+action)

	w := httptest.NewRecorder()
	svc.DispatchAction(w, req)

	return w
}

// call is send for a request that must succeed.
func call(t *testing.T, svc *Service, action, body string) []byte {
	t.Helper()

	w := send(t, svc, action, body)
	if w.Code != http.StatusOK {
		t.Fatalf("%s %s: got %d (body=%s)", action, body, w.Code, w.Body.String())
	}

	return w.Body.Bytes()
}

// describe returns the description of a delivery stream as it is on the wire.
func describe(t *testing.T, svc *Service, name string) map[string]any {
	t.Helper()

	var out map[string]map[string]any

	body := call(t, svc, "DescribeDeliveryStream", `{"DeliveryStreamName":"`+name+`"}`)
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatal(err)
	}

	return out["DeliveryStreamDescription"]
}

// state returns what a client can read of every delivery stream.
func state(t *testing.T, svc *Service) string {
	t.Helper()

	list := call(t, svc, "ListDeliveryStreams", `{}`)

	var names ListDeliveryStreamsOutput
	if err := json.Unmarshal(list, &names); err != nil {
		t.Fatal(err)
	}

	read := make([]string, 0, 1+2*len(names.DeliveryStreamNames))
	read = append(read, string(list))

	for _, name := range names.DeliveryStreamNames {
		body := `{"DeliveryStreamName":"` + name + `"}`
		read = append(read,
			string(call(t, svc, "DescribeDeliveryStream", body)),
			string(call(t, svc, "ListTagsForDeliveryStream", body)))
	}

	return strings.Join(read, "")
}

// Every change must be on disk after a flush, for a server that is killed, and
// after Close, for one that is stopped.
func TestMemoryStorage_Restart(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	open := func() *Service { return New(NewMemoryStorage(WithDataDir(dir))) }
	svc := open()

	changes := []struct{ action, body string }{
		{createStream, `{"DeliveryStreamName":"kept",` + s3Destination + `}`},
		{createStream, `{"DeliveryStreamName":"sourced",` + kinesisSource + `}`},
		{"TagDeliveryStream", `{"DeliveryStreamName":"kept","Tags":[{"Key":"a","Value":"1"},{"Key":"b","Value":"2"}]}`},
		{"UntagDeliveryStream", `{"DeliveryStreamName":"kept","TagKeys":["a"]}`},
		{"UpdateDestination", ""},
		{"DeleteDeliveryStream", `{"DeliveryStreamName":"sourced"}`},
		{createStream, `{"DeliveryStreamName":"sourced",` + kinesisSource + `}`},
	}

	for _, change := range changes {
		if change.action == "UpdateDestination" {
			destinations, ok := describe(t, svc, "kept")["Destinations"].([]any)
			if !ok || len(destinations) != 1 {
				t.Fatalf("destinations = %v, want one", destinations)
			}

			destination, _ := destinations[0].(map[string]any)
			change.body = fmt.Sprintf(`{"DeliveryStreamName":"kept","CurrentDeliveryStreamVersionId":"1",`+
				`"DestinationId":%q,"ExtendedS3DestinationUpdate":{"Prefix":"out/"}}`, destination["DestinationId"])
		}

		call(t, svc, change.action, change.body)
		storage.FlushSnapshots()

		if got, want := state(t, open()), state(t, svc); got != want {
			t.Fatalf("after %s and a crash:\n got %s\nwant %s", change.action, got, want)
		}
	}

	call(t, svc, "TagDeliveryStream", `{"DeliveryStreamName":"kept","Tags":[{"Key":"c","Value":"3"}]}`)
	want := state(t, svc)

	if err := svc.Close(); err != nil {
		t.Fatal(err)
	}

	if got := state(t, open()); got != want {
		t.Fatalf("after Close:\n got %s\nwant %s", got, want)
	}
}

func TestDescribeDeliveryStream_Timestamps(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		svc := New(NewMemoryStorage())
		created := float64(time.Now().Unix())

		call(t, svc, createStream, `{"DeliveryStreamName":"timed",`+s3Destination+`}`)

		before := describe(t, svc, "timed")
		if before["CreateTimestamp"] != created || before["LastUpdateTimestamp"] != created {
			t.Fatalf("created %v, last updated %v, want both %v",
				before["CreateTimestamp"], before["LastUpdateTimestamp"], created)
		}

		destinations, ok := before["Destinations"].([]any)
		if !ok || len(destinations) != 1 {
			t.Fatalf("destinations = %v, want one", destinations)
		}

		destination, _ := destinations[0].(map[string]any)

		time.Sleep(time.Hour)
		call(t, svc, "UpdateDestination", fmt.Sprintf(`{"DeliveryStreamName":"timed",`+
			`"CurrentDeliveryStreamVersionId":"1","DestinationId":%q,`+
			`"ExtendedS3DestinationUpdate":{"Prefix":"out/"}}`, destination["DestinationId"]))

		got := describe(t, svc, "timed")
		if got["CreateTimestamp"] != created || got["LastUpdateTimestamp"] != created+time.Hour.Seconds() {
			t.Fatalf("created %v, updated %v, want %v and an hour later",
				got["CreateTimestamp"], got["LastUpdateTimestamp"], created)
		}
	})
}

// The source is read from the wire: the AWS SDK for Go cannot decode the
// description of a stream with a source, whose start time is a string.
func TestDescribeDeliveryStream_KinesisSource(t *testing.T) {
	t.Parallel()

	svc := New(NewMemoryStorage())
	call(t, svc, createStream, `{"DeliveryStreamName":"sourced",`+kinesisSource+`}`)

	source, _ := describe(t, svc, "sourced")["Source"].(map[string]any)
	kinesis, _ := source["KinesisStreamSourceDescription"].(map[string]any)

	got := fmt.Sprint(kinesis["KinesisStreamARN"], " ", kinesis["RoleARN"])
	if want := "arn:aws:kinesis:us-east-1:000000000000:stream/in arn:aws:iam::000000000000:role/source"; got != want {
		t.Fatalf("source = %s, want %s", got, want)
	}
}

// An operation that kumo lacks, such as StartDeliveryStreamEncryption, must not
// look as if it had worked.
func TestDispatchAction_Unknown(t *testing.T) {
	t.Parallel()

	w := send(t, New(NewMemoryStorage()), "NoSuchAction", `{}`)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("got %d, want 400 (body=%s)", w.Code, w.Body.String())
	}
}

// Run with -race: a call that skips the lock crashes a busy server with
// concurrent map writes.
func TestMemoryStorage_ConcurrentCalls(t *testing.T) {
	t.Parallel()

	svc := New(NewMemoryStorage())
	call(t, svc, createStream, `{"DeliveryStreamName":"shared",`+s3Destination+`}`)

	var wg sync.WaitGroup

	for i := range 8 {
		wg.Go(func() {
			own := fmt.Sprintf(`{"DeliveryStreamName":"own-%d",%s}`, i, s3Destination)

			for _, c := range []struct{ action, body string }{
				{createStream, own},
				{"ListDeliveryStreams", `{}`},
				{"PutRecord", `{"DeliveryStreamName":"shared","Record":{"Data":"YQ=="}}`},
				{"PutRecordBatch", `{"DeliveryStreamName":"shared","Records":[{"Data":"Yg=="}]}`},
				{"TagDeliveryStream", `{"DeliveryStreamName":"shared","Tags":[{"Key":"k","Value":"v"}]}`},
				{"ListTagsForDeliveryStream", `{"DeliveryStreamName":"shared"}`},
				{"UntagDeliveryStream", `{"DeliveryStreamName":"shared","TagKeys":["k"]}`},
				{"DeleteDeliveryStream", own},
			} {
				if w := send(t, svc, c.action, c.body); w.Code != http.StatusOK {
					t.Errorf("%s: got %d (body=%s)", c.action, w.Code, w.Body.String())
				}
			}
		})
	}

	wg.Wait()
}
