package firehose

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/aws/aws-sdk-go-v2/service/firehose/types"
	"github.com/klauspost/compress/snappy"
	"github.com/klauspost/compress/snappy/xerial"
)

var errNoBucket = errors.New("no such bucket")

// object is one object that the delivery stored, and when.
type object struct {
	bucket, key, body string
	after             time.Duration
}

// buckets stores what is delivered. A bucket that is missing takes nothing.
type buckets struct {
	mu      sync.Mutex
	start   time.Time
	missing map[string]bool
	stored  []object
}

func (b *buckets) Deliver(_ context.Context, bucket, key string, body []byte) error {
	b.mu.Lock()
	defer b.mu.Unlock()

	if b.missing[bucket] {
		return errNoBucket
	}

	b.stored = append(b.stored, object{bucket: bucket, key: key, body: string(body), after: time.Since(b.start)})

	return nil
}

func (b *buckets) create(bucket string) {
	b.mu.Lock()
	defer b.mu.Unlock()

	delete(b.missing, bucket)
}

func (b *buckets) objects() []object {
	b.mu.Lock()
	defer b.mu.Unlock()

	return slices.Clone(b.stored)
}

const atOnce = `,"BufferingHints":{"SizeInMBs":1,"IntervalInSeconds":0}`

// deliver starts the delivery of a new service into b.
func deliver(b *buckets) *Service {
	b.start = time.Now()
	svc := New(NewMemoryStorage())
	svc.SetTargets(Targets{Objects: b})
	svc.Start()

	return svc
}

// createS3Stream creates a stream named s to the bucket, with more members of
// its destination.
func createS3Stream(t *testing.T, svc *Service, bucket, members string) {
	t.Helper()

	call(t, svc, createStream, `{"DeliveryStreamName":"s","ExtendedS3DestinationConfiguration":`+
		`{"BucketARN":"arn:aws:s3:::`+bucket+`","RoleARN":"arn:aws:iam::000000000000:role/firehose"`+members+`}}`)
}

func put(t *testing.T, svc *Service, data string) {
	t.Helper()

	call(t, svc, "PutRecord", `{"DeliveryStreamName":"s","Record":{"Data":"`+
		base64.StdEncoding.EncodeToString([]byte(data))+`"}}`)
}

// The time in a key is that of the zone of the destination. The records are put
// at midnight UTC of the clock of synctest.
func TestDelivery_CustomTimeZone(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		stored := &buckets{}
		svc := deliver(stored)

		defer func() { _ = svc.Close() }()

		createS3Stream(t, svc, "bucket", atOnce+`,"CustomTimeZone":"Asia/Tokyo"`)
		put(t, svc, "a")
		synctest.Wait()

		objects := stored.objects()
		if len(objects) != 1 || !strings.HasPrefix(objects[0].key, "2000/01/01/09/s-1-2000-01-01-09-00-00-") {
			t.Errorf("objects = %v, want one at 09:00 of Tokyo", objects)
		}
	})
}

// A record is delivered when its buffer has the size or the age of the hints,
// not before.
func TestDelivery_Buffering(t *testing.T) {
	t.Parallel()

	const hints = `,"BufferingHints":{"SizeInMBs":1,"IntervalInSeconds":60}`

	megabyte := strings.Repeat("x", 1<<20)

	for _, tt := range []struct {
		name    string
		members string
		records []string
		after   time.Duration
	}{
		{name: "interval", members: hints, records: []string{"a", "b"}, after: time.Minute},
		{name: "size", members: hints, records: []string{megabyte[:1<<19], megabyte[:1<<19]}},
		{name: "no interval", members: atOnce, records: []string{"a"}},
		{name: "default", records: []string{"a"}, after: 5 * time.Minute},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				stored := &buckets{}
				svc := deliver(stored)

				defer func() { _ = svc.Close() }()

				createS3Stream(t, svc, "bucket", tt.members)

				for _, record := range tt.records {
					put(t, svc, record)
				}

				time.Sleep(time.Hour)
				synctest.Wait()

				objects := stored.objects()
				if len(objects) != 1 {
					t.Fatalf("objects = %d, want 1", len(objects))
				}

				if objects[0].after != tt.after || objects[0].body != strings.Join(tt.records, "") {
					t.Errorf("object of %d bytes after %v, want %d bytes after %v",
						len(objects[0].body), objects[0].after, len(strings.Join(tt.records, "")), tt.after)
				}
			})
		})
	}
}

// An object that cannot be stored is tried again, and is dropped once Firehose
// would no longer keep its records.
func TestDelivery_Retry(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name    string
		missing time.Duration
		want    int
	}{
		{name: "the bucket is created", missing: time.Hour, want: 1},
		{name: "the retention passes", missing: 25 * time.Hour},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				stored := &buckets{missing: map[string]bool{"late": true}}
				svc := deliver(stored)

				defer func() { _ = svc.Close() }()

				createS3Stream(t, svc, "late", atOnce)
				put(t, svc, "kept")
				time.Sleep(tt.missing)
				stored.create("late")
				time.Sleep(2 * objectRetryDelayCap)
				synctest.Wait()

				if objects := stored.objects(); len(objects) != tt.want {
					t.Errorf("objects = %v, want %d", objects, tt.want)
				}
			})
		})
	}
}

// What is not delivered when kumo stops is delivered by the next run, and once.
func TestDelivery_Restart(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	stored := &buckets{missing: map[string]bool{"bucket": true}}

	svc := New(NewMemoryStorage(WithDataDir(dir)))
	createS3Stream(t, svc, "bucket", atOnce)
	put(t, svc, "buffered")

	if err := svc.Close(); err != nil {
		t.Fatal(err)
	}

	stored.create("bucket")

	kept := NewMemoryStorage(WithDataDir(dir))
	if records := kept.Streams["s"].Records; len(records) != 1 || string(records[0].Data) != "buffered" {
		t.Fatalf("records after a restart = %v", records)
	}

	svc = New(kept)
	svc.SetTargets(Targets{Objects: stored})
	svc.Start()

	for len(stored.objects()) == 0 {
		select {
		case <-t.Context().Done():
			t.Fatal("nothing was delivered")
		case <-time.After(time.Millisecond):
		}
	}

	if err := svc.Close(); err != nil {
		t.Fatal(err)
	}

	after := NewMemoryStorage(WithDataDir(dir)).Streams["s"]
	if len(after.Records) != 0 || len(after.Pending) != 0 {
		t.Errorf("delivered records are kept: %d buffered, %d pending", len(after.Records), len(after.Pending))
	}
}

// A record that a processor cannot process goes to the error output as it was
// put.
func TestDelivery_ProcessingFailed(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		stored := &buckets{}
		svc := deliver(stored)

		defer func() { _ = svc.Close() }()

		createS3Stream(t, svc, "bucket", atOnce+`,"Prefix":"in/",`+
			`"ProcessingConfiguration":{"Enabled":true,"Processors":[{"Type":"Decompression"}]}`)
		put(t, svc, "plain")
		synctest.Wait()

		objects := stored.objects()
		if len(objects) != 1 || !strings.HasPrefix(objects[0].key, "in/processing-failed/2000/01/01/00/s-1-2000-01-01-00-00-00-") {
			t.Fatalf("objects = %v, want one of the error output", objects)
		}

		// cGxhaW4= is "plain".
		for _, member := range []string{
			`"attemptsMade":1`, `"arrivalTimestamp":946684800000`,
			`"errorCode":"DataProcessing.ProcessingFailed"`, `"rawData":"cGxhaW4="`,
		} {
			if !strings.Contains(objects[0].body, member) {
				t.Errorf("error document = %s, want %s", objects[0].body, member)
			}
		}
	})
}

func TestPrefixes(t *testing.T) {
	t.Parallel()

	tokyo, err := time.LoadLocation("Asia/Tokyo")
	if err != nil {
		t.Fatal(err)
	}

	at := time.Date(2018, time.August, 7, 22, 5, 9, 0, time.UTC)

	for _, tt := range []struct {
		name, got, want string
	}{
		{name: "default", got: dataPrefix("", at), want: "2018/08/07/22/"},
		{name: "no expression", got: dataPrefix("logs/", at), want: "logs/2018/08/07/22/"},
		{name: "time zone", got: dataPrefix("", at.In(tokyo)), want: "2018/08/08/07/"},
		{
			name: "expressions",
			got:  dataPrefix("y=!{timestamp:yyyy}/m=!{timestamp:MM}/'at'=!{timestamp:'d'd'T'HH-mm-ss}/", at),
			want: "y=2018/m=08/'at'=d7T22-05-09/",
		},
		{
			name: "default error output",
			got:  errorPrefix(&s3Location{prefix: "logs/"}, at),
			want: "logs/processing-failed/2018/08/07/22/",
		},
		{
			name: "error output without expression",
			got:  errorPrefix(&s3Location{prefix: "logs/", errorPrefix: "failed/"}, at),
			want: "failed/processing-failed/2018/08/07/22/",
		},
		{
			name: "error output with expressions",
			got:  errorPrefix(&s3Location{errorPrefix: "!{firehose:error-output-type}/!{timestamp:yy}/"}, at),
			want: "processing-failed/18/",
		},
	} {
		if tt.got != tt.want {
			t.Errorf("%s: prefix = %q, want %q", tt.name, tt.got, tt.want)
		}
	}

	first, second := dataPrefix("!{firehose:random-string}/", at), dataPrefix("!{firehose:random-string}/", at)
	if first == second || len(first) != len("xxxxxxxxxxx/2018/08/07/22/") {
		t.Errorf("random strings = %q and %q, want two of 11 characters", first, second)
	}
}

// readZip returns the contents of the only entry of an archive.
func readZip(body []byte) ([]byte, error) {
	archive, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil {
		return nil, fmt.Errorf("zip: %w", err)
	}

	entry, err := archive.File[0].Open()
	if err != nil {
		return nil, fmt.Errorf("zip: %w", err)
	}

	contents, err := io.ReadAll(entry)
	if err != nil {
		return nil, fmt.Errorf("zip: %w", err)
	}

	return contents, nil
}

// An object of each format reads back with the library that defines the format.
func TestCompress(t *testing.T) {
	t.Parallel()

	data := bytes.Repeat([]byte("compressible "), 40000)

	readers := map[types.CompressionFormat]struct {
		extension string
		read      func([]byte) ([]byte, error)
	}{
		types.CompressionFormatZip:    {extension: ".zip", read: readZip},
		types.CompressionFormatSnappy: {extension: ".snappy", read: xerial.Decode},
		types.CompressionFormatHadoopSnappy: {extension: ".hsnappy", read: func(body []byte) ([]byte, error) {
			var plain []byte

			for len(body) > 0 {
				size, compressed := binary.BigEndian.Uint32(body), binary.BigEndian.Uint32(body[4:])

				block, err := snappy.Decode(nil, body[8:8+compressed])
				if err != nil || len(block) != int(size) {
					return nil, errors.Join(err, io.ErrUnexpectedEOF)
				}

				plain, body = append(plain, block...), body[8+compressed:]
			}

			return plain, nil
		}},
	}

	for format, want := range readers {
		compressed, extension, err := compress(format, data)
		if err != nil || extension != want.extension || len(compressed) >= len(data) {
			t.Fatalf("%s: %d bytes with extension %q, err %v", format, len(compressed), extension, err)
		}

		if plain, err := want.read(compressed); err != nil || !bytes.Equal(plain, data) {
			t.Errorf("%s: read back %d bytes of %d, err %v", format, len(plain), len(data), err)
		}
	}
}
