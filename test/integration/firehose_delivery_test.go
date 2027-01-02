//go:build integration

package integration

import (
	"bytes"
	"compress/gzip"
	"context"
	"io"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs"
	"github.com/aws/aws-sdk-go-v2/service/firehose"
	"github.com/aws/aws-sdk-go-v2/service/firehose/types"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/sivchari/golden"
)

// deliveryWait is the most a test waits for an object of a stream that buffers
// for a second at most.
const deliveryWait = 30 * time.Second

// The parts of an object key that differ from run to run.
var (
	objectNameStamp = regexp.MustCompile(`\d{4}(-\d{2}){5}-[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}`)
	hourPrefix      = regexp.MustCompile(`\d{4}/\d{2}/\d{2}/\d{2}/`)
	yearPrefix      = regexp.MustCompile(`year=\d{4}`)
)

// deliveredObject is what a delivery stream wrote, without what differs from
// run to run.
type deliveredObject struct {
	Key  string
	Body string
}

// newDeliveryBucket creates a bucket for the objects of a delivery stream.
func newDeliveryBucket(t *testing.T, client *s3.Client, name string) {
	t.Helper()

	if _, err := client.CreateBucket(t.Context(), &s3.CreateBucketInput{Bucket: aws.String(name)}); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		ctx := context.Background()

		if out, err := client.ListObjectsV2(ctx, &s3.ListObjectsV2Input{Bucket: aws.String(name)}); err == nil {
			for _, object := range out.Contents {
				_, _ = client.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: aws.String(name), Key: object.Key})
			}
		}

		_, _ = client.DeleteBucket(ctx, &s3.DeleteBucketInput{Bucket: aws.String(name)})
	})
}

// waitForObjects waits until the bucket holds want objects, and returns them in
// the order of their keys.
func waitForObjects(t *testing.T, client *s3.Client, bucket string, want int) []deliveredObject {
	t.Helper()

	ctx, cancel := context.WithTimeout(t.Context(), deliveryWait)
	defer cancel()

	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()

	for {
		out, err := client.ListObjectsV2(ctx, &s3.ListObjectsV2Input{Bucket: aws.String(bucket)})
		if err != nil {
			t.Fatal(err)
		}

		if len(out.Contents) >= want {
			objects := make([]deliveredObject, 0, len(out.Contents))
			for _, object := range out.Contents {
				objects = append(objects, readDelivered(t, client, bucket, aws.ToString(object.Key)))
			}

			slices.SortFunc(objects, func(a, b deliveredObject) int { return strings.Compare(a.Key, b.Key) })

			return objects
		}

		select {
		case <-ctx.Done():
			t.Fatalf("bucket %s holds %d objects after %v, want %d", bucket, len(out.Contents), deliveryWait, want)
		case <-ticker.C:
		}
	}
}

func readDelivered(t *testing.T, client *s3.Client, bucket, key string) deliveredObject {
	t.Helper()

	out, err := client.GetObject(t.Context(), &s3.GetObjectInput{Bucket: aws.String(bucket), Key: aws.String(key)})
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = out.Body.Close() }()

	body, err := io.ReadAll(out.Body)
	if err != nil {
		t.Fatal(err)
	}

	if strings.HasSuffix(key, ".gz") {
		reader, err := gzip.NewReader(bytes.NewReader(body))
		if err != nil {
			t.Fatalf("%s: %v", key, err)
		}

		if body, err = io.ReadAll(reader); err != nil {
			t.Fatalf("%s: %v", key, err)
		}
	}

	key = objectNameStamp.ReplaceAllString(key, "<time>-<uuid>")
	key = hourPrefix.ReplaceAllString(key, "<hour>/")

	return deliveredObject{Key: yearPrefix.ReplaceAllString(key, "year=<year>"), Body: string(body)}
}

func putRecords(t *testing.T, client *firehose.Client, stream string, records ...string) {
	t.Helper()

	batch := make([]types.Record, len(records))
	for i, record := range records {
		batch[i] = types.Record{Data: []byte(record)}
	}

	out, err := client.PutRecordBatch(t.Context(), &firehose.PutRecordBatchInput{
		DeliveryStreamName: aws.String(stream),
		Records:            batch,
	})
	if err != nil {
		t.Fatal(err)
	}

	if failed := aws.ToInt32(out.FailedPutCount); failed != 0 {
		t.Fatalf("FailedPutCount = %d", failed)
	}
}

func delimiterProcessing() *types.ProcessingConfiguration {
	return &types.ProcessingConfiguration{
		Enabled:    aws.Bool(true),
		Processors: []types.Processor{{Type: types.ProcessorTypeAppendDelimiterToRecord}},
	}
}

// Records reach the bucket as one object under the evaluated prefix,
// compressed and delimited, and as they were put under the backup prefix. An
// update takes effect for the records put after it.
func TestFirehose_DeliverToS3(t *testing.T) {
	t.Parallel()

	client, buckets := createFirehoseClient(t), newS3Client(t)
	name, bucket := "test-deliver-s3", "test-firehose-deliver-s3"
	newDeliveryBucket(t, buckets, bucket)
	createDeliveryStream(t, client, &firehose.CreateDeliveryStreamInput{
		DeliveryStreamName: aws.String(name),
		ExtendedS3DestinationConfiguration: &types.ExtendedS3DestinationConfiguration{
			BucketARN:               aws.String("arn:aws:s3:::" + bucket),
			RoleARN:                 aws.String(firehoseRoleARN),
			Prefix:                  aws.String("data/year=!{timestamp:yyyy}/"),
			ErrorOutputPrefix:       aws.String("errors/!{firehose:error-output-type}/"),
			BufferingHints:          buffering(1, 1),
			CompressionFormat:       types.CompressionFormatGzip,
			ProcessingConfiguration: delimiterProcessing(),
			S3BackupMode:            types.S3BackupModeEnabled,
			S3BackupConfiguration: &types.S3DestinationConfiguration{
				BucketARN:      aws.String("arn:aws:s3:::" + bucket),
				RoleARN:        aws.String(firehoseRoleARN),
				Prefix:         aws.String("raw/"),
				BufferingHints: buffering(1, 0),
			},
		},
	})

	putRecords(t, client, name, `{"n":1}`, `{"n":2}`)
	golden.New(t).Assert(t.Name()+"_delivered", waitForObjects(t, buckets, bucket, 2))

	updateDeliveryStream(t, client, name, &firehose.UpdateDestinationInput{
		ExtendedS3DestinationUpdate: &types.ExtendedS3DestinationUpdate{
			Prefix:            aws.String("second/"),
			CompressionFormat: types.CompressionFormatUncompressed,
			FileExtension:     aws.String(".jsonl"),
		},
	})
	putRecords(t, client, name, `{"n":3}`)
	golden.New(t).Assert(t.Name()+"_updated", waitForObjects(t, buckets, bucket, 4))
}

// A subscription filter delivers the messages of its log events once the stream
// decompresses them and extracts the messages.
func TestFirehose_DeliverFromCloudWatchLogs(t *testing.T) {
	t.Parallel()

	client, buckets := createFirehoseClient(t), newS3Client(t)
	logs := newCloudWatchLogsClient(t)
	name, bucket := "test-deliver-logs", "test-firehose-deliver-logs"
	group, logStream := "test-firehose-deliver-logs", "app"

	newDeliveryBucket(t, buckets, bucket)

	created := createDeliveryStream(t, client, &firehose.CreateDeliveryStreamInput{
		DeliveryStreamName: aws.String(name),
		ExtendedS3DestinationConfiguration: &types.ExtendedS3DestinationConfiguration{
			BucketARN:      aws.String("arn:aws:s3:::" + bucket),
			RoleARN:        aws.String(firehoseRoleARN),
			BufferingHints: buffering(1, 0),
			ProcessingConfiguration: &types.ProcessingConfiguration{
				Enabled: aws.Bool(true),
				Processors: []types.Processor{
					{Type: types.ProcessorTypeDecompression},
					{Type: types.ProcessorTypeCloudWatchLogProcessing, Parameters: []types.ProcessorParameter{{
						ParameterName:  types.ProcessorParameterNameDataMessageExtraction,
						ParameterValue: aws.String("true"),
					}}},
				},
			},
		},
	})

	newFilteredLogGroup(t, logs, group, logStream)

	if _, err := logs.PutSubscriptionFilter(t.Context(), &cloudwatchlogs.PutSubscriptionFilterInput{
		LogGroupName:   aws.String(group),
		FilterName:     aws.String("all"),
		FilterPattern:  aws.String(""),
		DestinationArn: created.DeliveryStreamARN,
	}); err != nil {
		t.Fatal(err)
	}

	putMessages(t, logs, group, logStream, time.Now().Add(-time.Minute), "first line", "second line")
	golden.New(t).Assert(t.Name(), waitForObjects(t, buckets, bucket, 1))
}

// A record that cannot be processed is written to the error output.
func TestFirehose_DeliveryErrorOutput(t *testing.T) {
	t.Parallel()

	client, buckets := createFirehoseClient(t), newS3Client(t)
	name, bucket := "test-deliver-errors", "test-firehose-deliver-errors"
	newDeliveryBucket(t, buckets, bucket)
	createDeliveryStream(t, client, &firehose.CreateDeliveryStreamInput{
		DeliveryStreamName: aws.String(name),
		ExtendedS3DestinationConfiguration: &types.ExtendedS3DestinationConfiguration{
			BucketARN:      aws.String("arn:aws:s3:::" + bucket),
			RoleARN:        aws.String(firehoseRoleARN),
			BufferingHints: buffering(1, 0),
			ProcessingConfiguration: &types.ProcessingConfiguration{
				Enabled:    aws.Bool(true),
				Processors: []types.Processor{{Type: types.ProcessorTypeDecompression}},
			},
		},
	})

	putRecords(t, client, name, "not compressed")

	objects := waitForObjects(t, buckets, bucket, 1)
	// The times of the error document differ from run to run.
	objects[0].Body = regexp.MustCompile(`("\w+Timestamp"):\d+`).ReplaceAllString(objects[0].Body, "$1:0")
	golden.New(t).Assert(t.Name(), objects)
}
