//go:build integration

package integration

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	awshttp "github.com/aws/aws-sdk-go-v2/aws/transport/http"
	"github.com/aws/aws-sdk-go-v2/service/firehose"
	"github.com/aws/aws-sdk-go-v2/service/firehose/types"
	"github.com/aws/smithy-go"
	"github.com/sivchari/golden"
)

const firehoseRoleARN = "arn:aws:iam::000000000000:role/firehose"

func createFirehoseClient(t *testing.T) *firehose.Client {
	t.Helper()

	return firehose.NewFromConfig(awsConfig(t), func(o *firehose.Options) {
		o.BaseEndpoint = aws.String(testEndpoint())
	})
}

// firehoseS3 is the least an S3 destination needs.
func firehoseS3() *types.ExtendedS3DestinationConfiguration {
	return &types.ExtendedS3DestinationConfiguration{
		BucketARN: aws.String("arn:aws:s3:::fh-bucket"),
		RoleARN:   aws.String(firehoseRoleARN),
	}
}

// createDeliveryStream creates a delivery stream that is deleted with the test,
// replacing one of the same name that an interrupted run may have left.
func createDeliveryStream(t *testing.T, client *firehose.Client, input *firehose.CreateDeliveryStreamInput) *firehose.CreateDeliveryStreamOutput {
	t.Helper()

	remove := &firehose.DeleteDeliveryStreamInput{DeliveryStreamName: input.DeliveryStreamName}
	_, _ = client.DeleteDeliveryStream(t.Context(), remove)

	out, err := client.CreateDeliveryStream(t.Context(), input)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteDeliveryStream(context.Background(), remove)
	})

	return out
}

func describeDeliveryStream(t *testing.T, client *firehose.Client, name string) *types.DeliveryStreamDescription {
	t.Helper()

	out, err := client.DescribeDeliveryStream(t.Context(), &firehose.DescribeDeliveryStreamInput{
		DeliveryStreamName: aws.String(name),
	})
	if err != nil {
		t.Fatal(err)
	}

	return out.DeliveryStreamDescription
}

// assertDeliveryStream records everything a description says that does not
// change from run to run.
func assertDeliveryStream(t *testing.T, step string, description *types.DeliveryStreamDescription) {
	t.Helper()

	golden.New(t,
		golden.WithIgnoreFields("CreateTimestamp", "LastUpdateTimestamp", "DestinationId", "DeliveryStartTimestamp"),
		golden.WithIgnoreOrder(false),
	).Assert(t.Name()+"_"+step, description)
}

// updateDeliveryStream updates the only destination of a delivery stream, at its current version.
func updateDeliveryStream(t *testing.T, client *firehose.Client, name string, update *firehose.UpdateDestinationInput) {
	t.Helper()

	description := describeDeliveryStream(t, client, name)
	if len(description.Destinations) != 1 {
		t.Fatalf("got %d destinations, want 1", len(description.Destinations))
	}

	update.DeliveryStreamName = aws.String(name)
	update.CurrentDeliveryStreamVersionId = description.VersionId
	update.DestinationId = description.Destinations[0].DestinationId

	if _, err := client.UpdateDestination(t.Context(), update); err != nil {
		t.Fatal(err)
	}
}

func cloudWatchLogging(group string) *types.CloudWatchLoggingOptions {
	return &types.CloudWatchLoggingOptions{
		Enabled:       aws.Bool(true),
		LogGroupName:  aws.String(group),
		LogStreamName: aws.String(group + "-delivery"),
	}
}

func buffering(size, interval int32) *types.BufferingHints {
	return &types.BufferingHints{SizeInMBs: aws.Int32(size), IntervalInSeconds: aws.Int32(interval)}
}

func lambdaProcessing(function string) *types.ProcessingConfiguration {
	return &types.ProcessingConfiguration{
		Enabled: aws.Bool(true),
		Processors: []types.Processor{{
			Type: types.ProcessorTypeLambda,
			Parameters: []types.ProcessorParameter{
				{
					ParameterName:  types.ProcessorParameterNameLambdaArn,
					ParameterValue: aws.String("arn:aws:lambda:us-east-1:000000000000:function:" + function),
				},
				{ParameterName: types.ProcessorParameterNameBufferSizeInMb, ParameterValue: aws.String("1")},
			},
		}},
	}
}

func TestFirehose_S3Destination(t *testing.T) {
	t.Parallel()

	client := createFirehoseClient(t)
	name := "fh-s3-destination"

	created := createDeliveryStream(t, client, &firehose.CreateDeliveryStreamInput{
		DeliveryStreamName: aws.String(name),
		S3DestinationConfiguration: &types.S3DestinationConfiguration{
			BucketARN:                aws.String("arn:aws:s3:::fh-first"),
			RoleARN:                  aws.String(firehoseRoleARN),
			Prefix:                   aws.String("data/"),
			ErrorOutputPrefix:        aws.String("errors/"),
			BufferingHints:           buffering(64, 120),
			CompressionFormat:        types.CompressionFormatGzip,
			CloudWatchLoggingOptions: cloudWatchLogging("first"),
		},
	})
	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_arn", created)
	assertDeliveryStream(t, "created", describeDeliveryStream(t, client, name))

	// What an update leaves out is kept.
	updateDeliveryStream(t, client, name, &firehose.UpdateDestinationInput{
		S3DestinationUpdate: &types.S3DestinationUpdate{Prefix: aws.String("data/v2/")},
	})
	assertDeliveryStream(t, "prefix_updated", describeDeliveryStream(t, client, name))

	updateDeliveryStream(t, client, name, &firehose.UpdateDestinationInput{
		S3DestinationUpdate: &types.S3DestinationUpdate{
			BucketARN:                aws.String("arn:aws:s3:::fh-second"),
			RoleARN:                  aws.String(firehoseRoleARN + "-v2"),
			ErrorOutputPrefix:        aws.String("errors/v2/"),
			BufferingHints:           buffering(1, 60),
			CompressionFormat:        types.CompressionFormatZip,
			CloudWatchLoggingOptions: cloudWatchLogging("second"),
		},
	})
	assertDeliveryStream(t, "rest_updated", describeDeliveryStream(t, client, name))

	// An S3 destination is the same destination as an extended S3 one.
	updateDeliveryStream(t, client, name, &firehose.UpdateDestinationInput{
		ExtendedS3DestinationUpdate: &types.ExtendedS3DestinationUpdate{FileExtension: aws.String(".log")},
	})
	assertDeliveryStream(t, "extended", describeDeliveryStream(t, client, name))
}

// A destination that names only what it needs is described with the defaults.
func TestFirehose_DefaultSettings(t *testing.T) {
	t.Parallel()

	client := createFirehoseClient(t)
	name := "fh-default-settings"

	createDeliveryStream(t, client, &firehose.CreateDeliveryStreamInput{
		DeliveryStreamName:                 aws.String(name),
		ExtendedS3DestinationConfiguration: firehoseS3(),
	})
	assertDeliveryStream(t, "created", describeDeliveryStream(t, client, name))
}

func TestFirehose_ExtendedS3Destination(t *testing.T) {
	t.Parallel()

	client := createFirehoseClient(t)
	name := "fh-extended-s3-destination"

	createDeliveryStream(t, client, &firehose.CreateDeliveryStreamInput{
		DeliveryStreamName: aws.String(name),
		DeliveryStreamType: types.DeliveryStreamTypeDirectPut,
		ExtendedS3DestinationConfiguration: &types.ExtendedS3DestinationConfiguration{
			BucketARN:                aws.String("arn:aws:s3:::fh-first"),
			RoleARN:                  aws.String(firehoseRoleARN),
			Prefix:                   aws.String("data/"),
			ErrorOutputPrefix:        aws.String("errors/"),
			BufferingHints:           buffering(64, 120),
			CompressionFormat:        types.CompressionFormatGzip,
			CloudWatchLoggingOptions: cloudWatchLogging("first"),
			ProcessingConfiguration:  lambdaProcessing("first"),
			S3BackupMode:             types.S3BackupModeEnabled,
			S3BackupConfiguration: &types.S3DestinationConfiguration{
				BucketARN: aws.String("arn:aws:s3:::fh-backup"),
				RoleARN:   aws.String(firehoseRoleARN),
				Prefix:    aws.String("raw/"),
			},
			CustomTimeZone: aws.String("Asia/Tokyo"),
			FileExtension:  aws.String(".json"),
			EncryptionConfiguration: &types.EncryptionConfiguration{
				KMSEncryptionConfig: &types.KMSEncryptionConfig{
					AWSKMSKeyARN: aws.String("arn:aws:kms:us-east-1:000000000000:key/first"),
				},
			},
			DynamicPartitioningConfiguration: &types.DynamicPartitioningConfiguration{
				Enabled:      aws.Bool(true),
				RetryOptions: &types.RetryOptions{DurationInSeconds: aws.Int32(60)},
			},
			DataFormatConversionConfiguration: &types.DataFormatConversionConfiguration{
				Enabled: aws.Bool(false),
				InputFormatConfiguration: &types.InputFormatConfiguration{
					Deserializer: &types.Deserializer{OpenXJsonSerDe: &types.OpenXJsonSerDe{
						ColumnToJsonKeyMappings: map[string]string{"ts": "time"},
					}},
				},
				OutputFormatConfiguration: &types.OutputFormatConfiguration{
					Serializer: &types.Serializer{ParquetSerDe: &types.ParquetSerDe{Compression: types.ParquetCompressionSnappy}},
				},
				SchemaConfiguration: &types.SchemaConfiguration{
					DatabaseName: aws.String("db"),
					TableName:    aws.String("events"),
					RoleARN:      aws.String(firehoseRoleARN),
				},
			},
		},
	})
	assertDeliveryStream(t, "created", describeDeliveryStream(t, client, name))

	updateDeliveryStream(t, client, name, &firehose.UpdateDestinationInput{
		ExtendedS3DestinationUpdate: &types.ExtendedS3DestinationUpdate{Prefix: aws.String("data/v2/")},
	})
	assertDeliveryStream(t, "prefix_updated", describeDeliveryStream(t, client, name))

	updateDeliveryStream(t, client, name, &firehose.UpdateDestinationInput{
		ExtendedS3DestinationUpdate: &types.ExtendedS3DestinationUpdate{
			BucketARN:                aws.String("arn:aws:s3:::fh-second"),
			RoleARN:                  aws.String(firehoseRoleARN + "-v2"),
			ErrorOutputPrefix:        aws.String("errors/v2/"),
			BufferingHints:           buffering(1, 60),
			CompressionFormat:        types.CompressionFormatZip,
			CloudWatchLoggingOptions: cloudWatchLogging("second"),
			ProcessingConfiguration:  lambdaProcessing("second"),
			S3BackupMode:             types.S3BackupModeDisabled,
			S3BackupUpdate:           &types.S3DestinationUpdate{Prefix: aws.String("raw/v2/")},
		},
	})
	assertDeliveryStream(t, "rest_updated", describeDeliveryStream(t, client, name))

	// An empty string clears what it names.
	updateDeliveryStream(t, client, name, &firehose.UpdateDestinationInput{
		ExtendedS3DestinationUpdate: &types.ExtendedS3DestinationUpdate{
			Prefix:            aws.String(""),
			ErrorOutputPrefix: aws.String(""),
			CustomTimeZone:    aws.String(""),
			FileExtension:     aws.String(""),
		},
	})

	updated := describeDeliveryStream(t, client, name)
	assertDeliveryStream(t, "cleared", updated)

	// A version that an update has replaced changes nothing.
	_, err := client.UpdateDestination(t.Context(), &firehose.UpdateDestinationInput{
		DeliveryStreamName:             aws.String(name),
		CurrentDeliveryStreamVersionId: aws.String("1"),
		DestinationId:                  updated.Destinations[0].DestinationId,
		ExtendedS3DestinationUpdate:    &types.ExtendedS3DestinationUpdate{Prefix: aws.String("stale/")},
	})

	var conflict *types.ConcurrentModificationException
	if !errors.As(err, &conflict) {
		t.Fatalf("update of a replaced version: got %v, want ConcurrentModificationException", err)
	}

	assertDeliveryStream(t, "stale_update", describeDeliveryStream(t, client, name))
}

func TestFirehose_PutRecords(t *testing.T) {
	t.Parallel()

	client := createFirehoseClient(t)
	name := aws.String("fh-put-records")

	createDeliveryStream(t, client, &firehose.CreateDeliveryStreamInput{
		DeliveryStreamName:                 name,
		ExtendedS3DestinationConfiguration: firehoseS3(),
	})

	// The largest record, the largest batch by count and by size, and empty data
	// are all accepted.
	largest := make([]byte, 1024000)
	full := []types.Record{{Data: largest}, {Data: largest}, {Data: largest}, {Data: largest}, {Data: make([]byte, 4<<20-4*len(largest))}}

	for _, records := range [][]types.Record{full, make([]types.Record, 500)} {
		for i := range records {
			if records[i].Data == nil {
				records[i].Data = []byte{}
			}
		}

		if _, err := client.PutRecordBatch(t.Context(), &firehose.PutRecordBatchInput{
			DeliveryStreamName: name,
			Records:            records,
		}); err != nil {
			t.Fatal(err)
		}
	}

	var ids []string

	for range 2 {
		out, err := client.PutRecord(t.Context(), &firehose.PutRecordInput{
			DeliveryStreamName: name,
			Record:             &types.Record{Data: []byte("record")},
		})
		if err != nil {
			t.Fatal(err)
		}

		ids = append(ids, aws.ToString(out.RecordId))
	}

	batch, err := client.PutRecordBatch(t.Context(), &firehose.PutRecordBatchInput{
		DeliveryStreamName: name,
		Records:            []types.Record{{Data: []byte("one")}, {Data: []byte("two")}, {Data: []byte("three")}},
	})
	if err != nil {
		t.Fatal(err)
	}

	if aws.ToInt32(batch.FailedPutCount) != 0 || len(batch.RequestResponses) != 3 {
		t.Fatalf("batch: %d failed and %d responses, want 0 and 3",
			aws.ToInt32(batch.FailedPutCount), len(batch.RequestResponses))
	}

	for _, response := range batch.RequestResponses {
		ids = append(ids, aws.ToString(response.RecordId))
	}

	seen := map[string]bool{"": true}
	for _, id := range ids {
		if seen[id] {
			t.Fatalf("record ids are empty or repeated: %q", ids)
		}

		seen[id] = true
	}
}

// listTags returns a page of tags as key=value words, followed by "more" when the page says so.
func listTags(t *testing.T, client *firehose.Client, input *firehose.ListTagsForDeliveryStreamInput) string {
	t.Helper()

	out, err := client.ListTagsForDeliveryStream(t.Context(), input)
	if err != nil {
		t.Fatal(err)
	}

	words := make([]string, 0, len(out.Tags)+1)
	for _, tag := range out.Tags {
		words = append(words, aws.ToString(tag.Key)+"="+aws.ToString(tag.Value))
	}

	if aws.ToBool(out.HasMoreTags) {
		words = append(words, "more")
	}

	return strings.Join(words, " ")
}

func firehoseTags(pairs ...string) []types.Tag {
	tags := make([]types.Tag, 0, len(pairs))

	for _, pair := range pairs {
		key, value, _ := strings.Cut(pair, "=")
		tags = append(tags, types.Tag{Key: aws.String(key), Value: aws.String(value)})
	}

	return tags
}

// manyFirehoseTags returns n tags with different keys.
func manyFirehoseTags(n int) []types.Tag {
	pairs := make([]string, n)
	for i := range pairs {
		pairs[i] = "key" + strconv.Itoa(i) + "=v"
	}

	return firehoseTags(pairs...)
}

func TestFirehose_Tags(t *testing.T) {
	t.Parallel()

	client := createFirehoseClient(t)
	name := aws.String("fh-tags")
	page := func(limit *int32, after *string) string {
		return listTags(t, client, &firehose.ListTagsForDeliveryStreamInput{
			DeliveryStreamName:   name,
			Limit:                limit,
			ExclusiveStartTagKey: after,
		})
	}

	createDeliveryStream(t, client, &firehose.CreateDeliveryStreamInput{
		DeliveryStreamName:                 name,
		ExtendedS3DestinationConfiguration: firehoseS3(),
		Tags:                               firehoseTags("c=3", "a=1", "b=2"),
	})

	pages := map[string]string{"created": page(nil, nil)}

	// Enough tags that a page without a Limit cannot be a small default.
	added := []string{"a=10"}
	for i := range 10 {
		added = append(added, "d"+strconv.Itoa(i)+"=new")
	}

	if _, err := client.TagDeliveryStream(t.Context(), &firehose.TagDeliveryStreamInput{
		DeliveryStreamName: name,
		Tags:               firehoseTags(added...),
	}); err != nil {
		t.Fatal(err)
	}

	pages["tagged"] = page(nil, nil)
	pages["first two"] = page(aws.Int32(2), nil)
	pages["two after b"] = page(aws.Int32(2), aws.String("b"))
	pages["all that remain after d7"] = page(aws.Int32(2), aws.String("d7"))

	if _, err := client.UntagDeliveryStream(t.Context(), &firehose.UntagDeliveryStreamInput{
		DeliveryStreamName: name,
		TagKeys:            []string{"b", "d0", "d1", "d2", "d3", "d4", "d5", "d6", "d7", "d8", "d9"},
	}); err != nil {
		t.Fatal(err)
	}

	pages["untagged"] = page(nil, nil)
	pages["after the removed b"] = page(nil, aws.String("b"))

	// A stream created without tags takes them later.
	later := aws.String("fh-tags-later")
	createDeliveryStream(t, client, &firehose.CreateDeliveryStreamInput{
		DeliveryStreamName:                 later,
		ExtendedS3DestinationConfiguration: firehoseS3(),
	})

	if _, err := client.TagDeliveryStream(t.Context(), &firehose.TagDeliveryStreamInput{
		DeliveryStreamName: later,
		Tags:               firehoseTags("env=local"),
	}); err != nil {
		t.Fatal(err)
	}

	pages["tagged later"] = listTags(t, client, &firehose.ListTagsForDeliveryStreamInput{DeliveryStreamName: later})

	golden.New(t).Assert(t.Name(), pages)
}

// The prefix of the listed streams sorts after the names of the other tests, so
// that a page starting after it holds only the streams of this test.
func TestFirehose_ListDeliveryStreams(t *testing.T) {
	t.Parallel()

	client := createFirehoseClient(t)

	const prefix = "zz-list-"

	// Created out of order, and more of them than a default page holds.
	for _, suffix := range []string{"07", "03", "11", "00", "09", "01", "05", "10", "02", "08", "04", "06"} {
		createDeliveryStream(t, client, &firehose.CreateDeliveryStreamInput{
			DeliveryStreamName:                 aws.String(prefix + suffix),
			ExtendedS3DestinationConfiguration: firehoseS3(),
		})
	}

	createDeliveryStream(t, client, &firehose.CreateDeliveryStreamInput{
		DeliveryStreamName:                 aws.String(prefix + "05-sourced"),
		DeliveryStreamType:                 types.DeliveryStreamTypeKinesisStreamAsSource,
		ExtendedS3DestinationConfiguration: firehoseS3(),
		KinesisStreamSourceConfiguration: &types.KinesisStreamSourceConfiguration{
			KinesisStreamARN: aws.String("arn:aws:kinesis:us-east-1:000000000000:stream/fh-source"),
			RoleARN:          aws.String(firehoseRoleARN),
		},
	})

	page := func(after string, limit *int32, streamType types.DeliveryStreamType) string {
		out, err := client.ListDeliveryStreams(t.Context(), &firehose.ListDeliveryStreamsInput{
			ExclusiveStartDeliveryStreamName: aws.String(prefix + after),
			Limit:                            limit,
			DeliveryStreamType:               streamType,
		})
		if err != nil {
			t.Fatal(err)
		}

		words := make([]string, 0, len(out.DeliveryStreamNames)+1)
		for _, name := range out.DeliveryStreamNames {
			words = append(words, strings.TrimPrefix(name, prefix))
		}

		if aws.ToBool(out.HasMoreDeliveryStreams) {
			words = append(words, "more")
		}

		return strings.Join(words, " ")
	}

	pages := map[string]string{
		"default page":     page("", nil, ""),
		"after 08":         page("08", nil, ""),
		"exactly the rest": page("", aws.Int32(13), ""),
		"sourced only":     page("", nil, types.DeliveryStreamTypeKinesisStreamAsSource),
		"three direct":     page("04", aws.Int32(3), types.DeliveryStreamTypeDirectPut),
	}

	// A caller may delete the stream it listed last before asking for the next page.
	if _, err := client.DeleteDeliveryStream(t.Context(), &firehose.DeleteDeliveryStreamInput{
		DeliveryStreamName: aws.String(prefix + "01"),
	}); err != nil {
		t.Fatal(err)
	}

	pages["after the deleted 01"] = page("01", aws.Int32(1), "")

	golden.New(t).Assert(t.Name(), pages)
}

// firehoseRefusal is what a caller learns from a refused request.
type firehoseRefusal struct {
	Code   string
	Status int
	// Message is recorded where it is AWS's own.
	Message string `json:",omitempty"`
}

func firehoseRefusalOf(t *testing.T, name string, err error) firehoseRefusal {
	t.Helper()

	var apiErr smithy.APIError

	var respErr *awshttp.ResponseError

	if !errors.As(err, &apiErr) || !errors.As(err, &respErr) {
		t.Fatalf("%s: got %v, want an API error", name, err)
	}

	refusal := firehoseRefusal{Code: apiErr.ErrorCode(), Status: respErr.HTTPStatusCode()}

	if strings.Contains(apiErr.ErrorMessage(), "validation error detected") {
		refusal.Message = apiErr.ErrorMessage()
	}

	return refusal
}

func TestFirehose_Refusals(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	client := createFirehoseClient(t)
	name := aws.String("fh-refusals")
	missing := aws.String("fh-refusals-missing")
	deleted := aws.String("fh-refusals-deleted")
	tags := firehoseTags("k=v")
	record := &types.Record{Data: []byte("record")}

	// The longest name, the most and the longest tags, and the ends of the
	// buffering ranges are accepted.
	createDeliveryStream(t, client, &firehose.CreateDeliveryStreamInput{
		DeliveryStreamName:                 name,
		ExtendedS3DestinationConfiguration: firehoseS3(),
		Tags:                               manyFirehoseTags(50),
	})
	createDeliveryStream(t, client, &firehose.CreateDeliveryStreamInput{
		DeliveryStreamName: aws.String("fh-refusals-" + strings.Repeat("n", 52)),
		ExtendedS3DestinationConfiguration: &types.ExtendedS3DestinationConfiguration{
			BucketARN:      aws.String("arn:aws:s3:::fh-bucket"),
			RoleARN:        aws.String(firehoseRoleARN),
			BufferingHints: buffering(128, 900),
		},
		Tags: firehoseTags(strings.Repeat("k", 128) + "=" + strings.Repeat("v", 256)),
	})
	createDeliveryStream(t, client, &firehose.CreateDeliveryStreamInput{
		DeliveryStreamName:                 deleted,
		ExtendedS3DestinationConfiguration: firehoseS3(),
	})

	if _, err := client.DeleteDeliveryStream(ctx, &firehose.DeleteDeliveryStreamInput{DeliveryStreamName: deleted}); err != nil {
		t.Fatal(err)
	}

	destination := describeDeliveryStream(t, client, *name).Destinations[0].DestinationId

	create := func(stream *string) error {
		_, err := client.CreateDeliveryStream(ctx, &firehose.CreateDeliveryStreamInput{
			DeliveryStreamName:                 stream,
			ExtendedS3DestinationConfiguration: firehoseS3(),
		})

		return err
	}
	// createWith is a create of a stream that is right but for what change does.
	createWith := func(change func(*firehose.CreateDeliveryStreamInput)) error {
		bad := aws.String("fh-refusals-bad")
		input := &firehose.CreateDeliveryStreamInput{
			DeliveryStreamName:                 bad,
			ExtendedS3DestinationConfiguration: firehoseS3(),
		}
		change(input)

		_, err := client.CreateDeliveryStream(ctx, input)
		if err == nil {
			_, _ = client.DeleteDeliveryStream(ctx, &firehose.DeleteDeliveryStreamInput{DeliveryStreamName: bad})
		}

		return err
	}
	createS3With := func(change func(*types.ExtendedS3DestinationConfiguration)) error {
		return createWith(func(input *firehose.CreateDeliveryStreamInput) { change(input.ExtendedS3DestinationConfiguration) })
	}
	change := func(version string, input firehose.UpdateDestinationInput) error {
		input.DeliveryStreamName = name
		input.CurrentDeliveryStreamVersionId = aws.String(version)
		input.DestinationId = destination

		_, err := client.UpdateDestination(ctx, &input)

		return err
	}
	describe := func(stream *string) error {
		_, err := client.DescribeDeliveryStream(ctx, &firehose.DescribeDeliveryStreamInput{DeliveryStreamName: stream})

		return err
	}
	put := func(stream *string) error {
		_, err := client.PutRecord(ctx, &firehose.PutRecordInput{DeliveryStreamName: stream, Record: record})

		return err
	}
	putBatch := func(stream *string, records []types.Record) error {
		_, err := client.PutRecordBatch(ctx, &firehose.PutRecordBatchInput{DeliveryStreamName: stream, Records: records})

		return err
	}
	update := func(stream *string, version string, id *string) error {
		_, err := client.UpdateDestination(ctx, &firehose.UpdateDestinationInput{
			DeliveryStreamName:             stream,
			CurrentDeliveryStreamVersionId: aws.String(version),
			DestinationId:                  id,
		})

		return err
	}
	list := func(limit int32) error {
		_, err := client.ListDeliveryStreams(ctx, &firehose.ListDeliveryStreamsInput{Limit: aws.Int32(limit)})

		return err
	}
	listTagsOf := func(stream *string, limit *int32) error {
		_, err := client.ListTagsForDeliveryStream(ctx, &firehose.ListTagsForDeliveryStreamInput{
			DeliveryStreamName: stream,
			Limit:              limit,
		})

		return err
	}
	tag := func(stream *string, tags []types.Tag) error {
		_, err := client.TagDeliveryStream(ctx, &firehose.TagDeliveryStreamInput{DeliveryStreamName: stream, Tags: tags})

		return err
	}
	untag := func(stream *string, keys []string) error {
		_, err := client.UntagDeliveryStream(ctx, &firehose.UntagDeliveryStreamInput{DeliveryStreamName: stream, TagKeys: keys})

		return err
	}
	remove := func(stream *string) error {
		_, err := client.DeleteDeliveryStream(ctx, &firehose.DeleteDeliveryStreamInput{DeliveryStreamName: stream})

		return err
	}

	// The limits at both ends of each range are accepted.
	for _, err := range []error{list(1), list(10000), listTagsOf(name, aws.Int32(1)), listTagsOf(name, aws.Int32(50))} {
		if err != nil {
			t.Fatal(err)
		}
	}

	refused := map[string]error{
		"create a used name":      create(name),
		"create without a name":   create(aws.String("")),
		"create with a space":     create(aws.String("fh refusals")),
		"create with a long name": create(aws.String(strings.Repeat("n", 65))),
		"create without a destination": createWith(func(input *firehose.CreateDeliveryStreamInput) {
			input.ExtendedS3DestinationConfiguration = nil
		}),
		"create with two destinations": createWith(func(input *firehose.CreateDeliveryStreamInput) {
			input.S3DestinationConfiguration = &types.S3DestinationConfiguration{
				BucketARN: aws.String("arn:aws:s3:::fh-bucket"),
				RoleARN:   aws.String(firehoseRoleARN),
			}
		}),
		"create a source stream without its source": createWith(func(input *firehose.CreateDeliveryStreamInput) {
			input.DeliveryStreamType = types.DeliveryStreamTypeKinesisStreamAsSource
		}),
		"create with 51 tags": createWith(func(input *firehose.CreateDeliveryStreamInput) {
			input.Tags = manyFirehoseTags(51)
		}),
		"create with an aws tag": createWith(func(input *firehose.CreateDeliveryStreamInput) {
			input.Tags = firehoseTags("aws:name=v")
		}),
		"create with a long tag key": createWith(func(input *firehose.CreateDeliveryStreamInput) {
			input.Tags = firehoseTags(strings.Repeat("k", 129) + "=v")
		}),
		"create with a long tag value": createWith(func(input *firehose.CreateDeliveryStreamInput) {
			input.Tags = firehoseTags("k=" + strings.Repeat("v", 257))
		}),
		"back up without a backup destination": createS3With(func(s3 *types.ExtendedS3DestinationConfiguration) {
			s3.S3BackupMode = types.S3BackupModeEnabled
		}),
		"buffer more than 128 MB": createS3With(func(s3 *types.ExtendedS3DestinationConfiguration) {
			s3.BufferingHints = buffering(129, 60)
		}),
		"buffer longer than 900 seconds": createS3With(func(s3 *types.ExtendedS3DestinationConfiguration) {
			s3.BufferingHints = buffering(1, 901)
		}),
		"buffer a size without an interval": createS3With(func(s3 *types.ExtendedS3DestinationConfiguration) {
			s3.BufferingHints = &types.BufferingHints{SizeInMBs: aws.Int32(5)}
		}),
		"a long prefix": createS3With(func(s3 *types.ExtendedS3DestinationConfiguration) {
			s3.Prefix = aws.String(strings.Repeat("p", 1025))
		}),
		"a file extension without a dot": createS3With(func(s3 *types.ExtendedS3DestinationConfiguration) {
			s3.FileExtension = aws.String("json")
		}),
		"an unknown compression": createS3With(func(s3 *types.ExtendedS3DestinationConfiguration) {
			s3.CompressionFormat = "TAR"
		}),
		"a malformed bucket": createS3With(func(s3 *types.ExtendedS3DestinationConfiguration) {
			s3.BucketARN = aws.String("fh-bucket")
		}),
		"put a record over 1,000 KiB": func() error {
			_, err := client.PutRecord(ctx, &firehose.PutRecordInput{
				DeliveryStreamName: name,
				Record:             &types.Record{Data: make([]byte, 1024001)},
			})

			return err
		}(),
		"batch 501 records": putBatch(name, slices.Repeat([]types.Record{*record}, 501)),
		"batch over 4 MiB":  putBatch(name, slices.Repeat([]types.Record{{Data: make([]byte, 900<<10)}}, 5)),
		"update a replaced version": change("7", firehose.UpdateDestinationInput{
			ExtendedS3DestinationUpdate: &types.ExtendedS3DestinationUpdate{Prefix: aws.String("p/")},
		}),
		"update nothing": change("1", firehose.UpdateDestinationInput{}),
		"update two destinations": change("1", firehose.UpdateDestinationInput{
			S3DestinationUpdate:         &types.S3DestinationUpdate{Prefix: aws.String("p/")},
			ExtendedS3DestinationUpdate: &types.ExtendedS3DestinationUpdate{Prefix: aws.String("p/")},
		}),
		"switch to OpenSearch": change("1", firehose.UpdateDestinationInput{
			AmazonopensearchserviceDestinationUpdate: &types.AmazonopensearchserviceDestinationUpdate{
				RoleARN:   aws.String(firehoseRoleARN),
				DomainARN: aws.String("arn:aws:es:us-east-1:000000000000:domain/fh"),
				IndexName: aws.String("events"),
				S3Update:  &types.S3DestinationUpdate{BucketARN: aws.String("arn:aws:s3:::fh-bucket")},
			},
		}),
		"switch to Redshift without what it needs": change("1", firehose.UpdateDestinationInput{
			RedshiftDestinationUpdate: &types.RedshiftDestinationUpdate{Username: aws.String("fh")},
		}),
		"switch to HTTP without a backup bucket": change("1", firehose.UpdateDestinationInput{
			HttpEndpointDestinationUpdate: &types.HttpEndpointDestinationUpdate{
				EndpointConfiguration: &types.HttpEndpointConfiguration{Url: aws.String("http://localhost:1")},
				S3Update:              &types.S3DestinationUpdate{Prefix: aws.String("failed/")},
			},
		}),
		"clear the bucket": change("1", firehose.UpdateDestinationInput{
			ExtendedS3DestinationUpdate: &types.ExtendedS3DestinationUpdate{BucketARN: aws.String("")},
		}),
		"add a 51st tag":                tag(name, firehoseTags("one-more=v")),
		"describe a missing stream":     describe(missing),
		"describe a deleted stream":     describe(deleted),
		"delete a missing stream":       remove(missing),
		"put to a missing stream":       put(missing),
		"put without a name":            put(aws.String("")),
		"batch to a missing stream":     putBatch(missing, []types.Record{*record}),
		"batch without records":         putBatch(name, []types.Record{}),
		"update a missing stream":       update(missing, "1", destination),
		"update without a version":      update(name, "", destination),
		"update without an id":          update(name, "1", aws.String("")),
		"update a missing destination":  update(name, "1", aws.String("destinationId-000000000009")),
		"list 0 streams":                list(0),
		"list 10001 streams":            list(10001),
		"list tags of a missing stream": listTagsOf(missing, nil),
		"list 0 tags":                   listTagsOf(name, aws.Int32(0)),
		"list 51 tags":                  listTagsOf(name, aws.Int32(51)),
		"tag a missing stream":          tag(missing, tags),
		"tag without tags":              tag(name, []types.Tag{}),
		"untag a missing stream":        untag(missing, []string{"k"}),
		"untag without keys":            untag(name, []string{}),
	}

	refusals := make(map[string]firehoseRefusal, len(refused))
	for what, err := range refused {
		refusals[what] = firehoseRefusalOf(t, what, err)
	}

	golden.New(t).Assert(t.Name(), refusals)
}
