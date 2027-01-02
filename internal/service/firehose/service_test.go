package firehose

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/sivchari/kumo/internal/storage"
)

const createStream = "CreateDeliveryStream"

const keptStream = `{"DeliveryStreamName":"kept"}`

const s3Destination = `"ExtendedS3DestinationConfiguration":` +
	`{"BucketARN":"arn:aws:s3:::bucket","RoleARN":"arn:aws:iam::000000000000:role/firehose","Prefix":"in/"}`

const kinesisSource = `"DeliveryStreamType":"KinesisStreamAsSource","KinesisStreamSourceConfiguration":` +
	`{"KinesisStreamARN":"arn:aws:kinesis:us-east-1:000000000000:stream/in",` +
	`"RoleARN":"arn:aws:iam::000000000000:role/source"},` + s3Destination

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
		{"StartDeliveryStreamEncryption", keptStream},
		{"StopDeliveryStreamEncryption", keptStream},
		{"StartDeliveryStreamEncryption", keptStream},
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

		// The clock of the bubble starts on a whole second.
		time.Sleep(1500 * time.Millisecond)

		created := float64(time.Now().UnixMilli()) / 1000

		call(t, svc, createStream, `{"DeliveryStreamName":"timed",`+kinesisSource+`}`)

		before := describe(t, svc, "timed")
		source, _ := before["Source"].(map[string]any)
		kinesis, _ := source["KinesisStreamSourceDescription"].(map[string]any)

		if before["CreateTimestamp"] != created || before["LastUpdateTimestamp"] != created ||
			kinesis["DeliveryStartTimestamp"] != created {
			t.Fatalf("created %v, last updated %v, reading from %v, want all %v",
				before["CreateTimestamp"], before["LastUpdateTimestamp"], kinesis["DeliveryStartTimestamp"], created)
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

// The AWS SDK cannot send a member that it does not know, or one of the wrong
// type, so these are sent as they are.
func TestCreateDeliveryStream_Members(t *testing.T) {
	t.Parallel()

	const arns = `"BucketARN":"arn:aws:s3:::bucket","RoleARN":"arn:aws:iam::000000000000:role/firehose"`

	tests := map[string]struct {
		destination string
		code        string
	}{
		"an unknown member":          {arns + `,"Colour":"red"`, errInvalidArgument},
		"a member in the wrong case": {arns + `,"prefix":"in/"`, errInvalidArgument},
		"a member of another type":   {arns + `,"Prefix":1`, errSerialization},
		"a member that is null":      {arns + `,"Prefix":null`, ""},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			w := send(t, New(NewMemoryStorage()), createStream,
				`{"DeliveryStreamName":"s","ExtendedS3DestinationConfiguration":{`+tt.destination+`}}`)

			var body map[string]any
			if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}

			if code, _ := body["__type"].(string); code != tt.code {
				t.Fatalf("got %d %s, want the code %q", w.Code, w.Body.String(), tt.code)
			}
		})
	}
}

// The AWS SDK has no field for a secret in a description, so only the wire shows
// whether one is described.
func TestDescribeDeliveryStream_Secrets(t *testing.T) {
	t.Parallel()

	const (
		role   = `"RoleARN":"arn:aws:iam::000000000000:role/firehose"`
		backup = `"S3Configuration":{"BucketARN":"arn:aws:s3:::bucket",` + role + `}`
	)

	destinations := map[string]string{
		"HttpEndpoint": `"EndpointConfiguration":{"Url":"http://localhost:1","AccessKey":"hidden"},` + backup,
		"Redshift": role + `,"ClusterJDBCURL":"jdbc:redshift://localhost:1/dev",` +
			`"CopyCommand":{"DataTableName":"t"},"Password":"hidden",` + backup,
		"Snowflake": role + `,"AccountUrl":"http://localhost:1","Database":"d","Schema":"s","Table":"t",` +
			`"PrivateKey":"hidden","KeyPassphrase":"hidden",` + backup,
	}

	for kind, destination := range destinations {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()

			svc := New(NewMemoryStorage())
			call(t, svc, createStream, `{"DeliveryStreamName":"s","`+kind+`DestinationConfiguration":{`+destination+`}}`)

			body := call(t, svc, "DescribeDeliveryStream", `{"DeliveryStreamName":"s"}`)
			if strings.Contains(string(body), "hidden") {
				t.Fatalf("a secret is described: %s", body)
			}
		})
	}
}

// earlierSnapshot was written by an earlier version: an S3 destination under
// its own member, which an update of the other member left partly empty, a
// start time that is a string, and no defaults.
const earlierSnapshot = `{"streams":{` +
	`"extended":{"stream":{"DeliveryStreamName":"extended",` +
	`"Destinations":[{"DestinationId":"d587db10","ExtendedS3DestinationDescription":` +
	`{"BucketARN":"arn:aws:s3:::bucket","RoleARN":"arn:aws:iam::000000000000:role/firehose"}}]},` +
	`"records":[]},` +
	`"s3":{"stream":{"DeliveryStreamName":"s3",` +
	`"DeliveryStreamARN":"arn:aws:firehose:us-east-1:000000000000:deliverystream/s3",` +
	`"DeliveryStreamStatus":"ACTIVE","DeliveryStreamType":"DirectPut",` +
	`"CreateTimestamp":"2027-01-03T00:09:23.159994+09:00",` +
	`"LastUpdateTimestamp":"2027-01-03T00:09:23.159994+09:00","VersionID":"1",` +
	`"Destinations":[{"DestinationId":"d17fb30f","S3DestinationDescription":` +
	`{"BucketARN":"arn:aws:s3:::bucket","Prefix":"old/","RoleARN":"arn:aws:iam::000000000000:role/firehose",` +
	`"BufferingHints":{"SizeInMBs":7}},` +
	`"ExtendedS3DestinationDescription":{"BucketARN":"","RoleARN":"","CompressionFormat":"GZIP"}}],` +
	`"HasMoreDestinations":false,"Source":null},` +
	`"records":[{"recordId":"383fd363","data":"YQ==","received":"2027-01-03T00:09:23.160986+09:00"}]},` +
	`"sourced":{"stream":{"DeliveryStreamName":"sourced",` +
	`"DeliveryStreamARN":"arn:aws:firehose:us-east-1:000000000000:deliverystream/sourced",` +
	`"DeliveryStreamStatus":"ACTIVE","DeliveryStreamType":"KinesisStreamAsSource",` +
	`"CreateTimestamp":"2027-01-03T00:09:23.16086+09:00",` +
	`"LastUpdateTimestamp":"2027-01-03T00:09:23.16086+09:00","VersionID":"1",` +
	`"Destinations":[{"DestinationId":"b779ff55"}],"HasMoreDestinations":false,` +
	`"Source":{"KinesisStreamSourceDescription":{"KinesisStreamARN":"arn:aws:kinesis:us-east-1:000000000000:stream/in",` +
	`"RoleARN":"arn:aws:iam::000000000000:role/source",` +
	`"DeliveryStartTimestamp":"2027-01-03T00:09:23.16086+09:00"}}},"records":[]}}}`

func TestMemoryStorage_EarlierSnapshot(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "firehose.json"), []byte(earlierSnapshot), 0o600); err != nil {
		t.Fatal(err)
	}

	svc := New(NewMemoryStorage(WithDataDir(dir)))

	got := map[string]any{
		"extended":     describe(t, svc, "extended")["Destinations"],
		"destinations": describe(t, svc, "s3")["Destinations"],
		"source":       describe(t, svc, "sourced")["Source"],
	}

	const extendedSettings = `"BucketARN":"arn:aws:s3:::bucket",` +
		`"RoleARN":"arn:aws:iam::000000000000:role/firehose",` +
		`"BufferingHints":{"SizeInMBs":5,"IntervalInSeconds":300},"CompressionFormat":"UNCOMPRESSED",` +
		`"EncryptionConfiguration":{"NoEncryptionConfig":"NoEncryption"}`

	const s3Settings = `"BucketARN":"arn:aws:s3:::bucket","Prefix":"old/",` +
		`"RoleARN":"arn:aws:iam::000000000000:role/firehose",` +
		`"BufferingHints":{"SizeInMBs":7,"IntervalInSeconds":300},"CompressionFormat":"GZIP",` +
		`"EncryptionConfiguration":{"NoEncryptionConfig":"NoEncryption"}`

	var want map[string]any

	if err := json.Unmarshal([]byte(`{"extended":[{"DestinationId":"d587db10",`+
		`"S3DestinationDescription":{`+extendedSettings+`},`+
		`"ExtendedS3DestinationDescription":{`+extendedSettings+`,"S3BackupMode":"Disabled","CustomTimeZone":"UTC"}}],`+
		`"destinations":[{"DestinationId":"d17fb30f",`+
		`"S3DestinationDescription":{`+s3Settings+`},`+
		`"ExtendedS3DestinationDescription":{`+s3Settings+`,"S3BackupMode":"Disabled","CustomTimeZone":"UTC"}}],`+
		`"source":{"KinesisStreamSourceDescription":{`+
		`"KinesisStreamARN":"arn:aws:kinesis:us-east-1:000000000000:stream/in",`+
		`"RoleARN":"arn:aws:iam::000000000000:role/source","DeliveryStartTimestamp":1798902563.16}}}`), &want); err != nil {
		t.Fatal(err)
	}

	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v\nwant %v", got, want)
	}
}

// An operation that kumo lacks must not look as if it had worked.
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

	destinations, ok := describe(t, svc, "shared")["Destinations"].([]any)
	if !ok || len(destinations) != 1 {
		t.Fatalf("destinations = %v, want one", destinations)
	}

	destination, _ := destinations[0].(map[string]any)

	var wg sync.WaitGroup

	// A description is written out while updates of the same stream go on.
	wg.Go(func() {
		for version := range 50 {
			body := fmt.Sprintf(`{"DeliveryStreamName":"shared","CurrentDeliveryStreamVersionId":"%d",`+
				`"DestinationId":%q,"ExtendedS3DestinationUpdate":{"Prefix":"out/"}}`, version+1, destination["DestinationId"])
			if w := send(t, svc, "UpdateDestination", body); w.Code != http.StatusOK {
				t.Errorf("UpdateDestination: got %d (body=%s)", w.Code, w.Body.String())
			}
		}
	})
	wg.Go(func() {
		for range 50 {
			if w := send(t, svc, "DescribeDeliveryStream", `{"DeliveryStreamName":"shared"}`); w.Code != http.StatusOK {
				t.Errorf("DescribeDeliveryStream: got %d (body=%s)", w.Code, w.Body.String())
			}
		}
	})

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
