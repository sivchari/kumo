//go:build integration

package integration

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/kinesis"
	"github.com/aws/aws-sdk-go-v2/service/lambda"
	"github.com/aws/aws-sdk-go-v2/service/lambda/types"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	s3types "github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/aws/aws-sdk-go-v2/service/sqs"
	"github.com/sivchari/golden"
)

// kinesisDeliveryTimeout is how long a record may take to reach a function.
const kinesisDeliveryTimeout = 30 * time.Second

type kinesisEventRecord struct {
	Kinesis struct {
		SchemaVersion    string  `json:"kinesisSchemaVersion"`
		PartitionKey     string  `json:"partitionKey"`
		SequenceNumber   string  `json:"sequenceNumber"`
		Data             []byte  `json:"data"`
		ArrivalTimestamp float64 `json:"approximateArrivalTimestamp"`
	} `json:"kinesis"`
	EventSource       string `json:"eventSource"`
	EventVersion      string `json:"eventVersion"`
	EventID           string `json:"eventID"`
	EventName         string `json:"eventName"`
	InvokeIdentityArn string `json:"invokeIdentityArn"`
	AWSRegion         string `json:"awsRegion"`
	EventSourceARN    string `json:"eventSourceARN"`
}

// kinesisBatch is the records of one invocation.
type kinesisBatch []kinesisEventRecord

func (b kinesisBatch) data() []string {
	out := make([]string, 0, len(b))
	for i := range b {
		out = append(out, string(b[i].Kinesis.Data))
	}

	return out
}

// functionReply is how a function answers a batch. The zero value succeeds.
type functionReply struct {
	failed bool
	body   string
}

// kinesisFunction is a Lambda function served by the test, which hands over
// every batch it is invoked with.
type kinesisFunction struct {
	name    string
	batches chan kinesisBatch
}

func newKinesisFunction(t *testing.T, answer func(kinesisBatch) functionReply) *kinesisFunction {
	t.Helper()

	f := &kinesisFunction{name: uniqueName("kinesis-function"), batches: make(chan kinesisBatch, 64)}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var event struct{ Records kinesisBatch }
		if err := json.NewDecoder(r.Body).Decode(&event); err != nil {
			w.WriteHeader(http.StatusBadRequest)

			return
		}

		var reply functionReply
		if answer != nil {
			reply = answer(event.Records)
		}

		if reply.failed {
			w.Header().Set("X-Amz-Function-Error", "Unhandled")
		}

		_, _ = w.Write([]byte(reply.body))

		select {
		case f.batches <- event.Records:
		default:
		}
	}))
	t.Cleanup(server.Close)

	createLambdaWithEndpoint(t, f.name, server.URL)

	return f
}

// next returns the batch of the next invocation.
func (f *kinesisFunction) next(t *testing.T) kinesisBatch {
	t.Helper()

	select {
	case batch := <-f.batches:
		return batch
	case <-time.After(kinesisDeliveryTimeout):
		t.Fatal("the function was not invoked")

		return nil
	}
}

func createKinesisMapping(t *testing.T, client *lambda.Client, input *lambda.CreateEventSourceMappingInput) *lambda.CreateEventSourceMappingOutput {
	t.Helper()

	out, err := client.CreateEventSourceMapping(t.Context(), input)
	if err != nil {
		t.Fatalf("CreateEventSourceMapping: %v", err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteEventSourceMapping(context.Background(), &lambda.DeleteEventSourceMappingInput{UUID: out.UUID})
	})

	return out
}

// A mapping invokes its function with the records of the stream, in the event
// that Lambda gives a Kinesis source.
func TestLambda_KinesisMapping_Delivers(t *testing.T) {
	streams, functions := newKinesisClient(t), newLambdaClient(t)
	stream := "test-mapping-delivers"
	createKinesisStream(t, streams, stream, 1)
	streamARN := kinesisARN(t, streams, stream)
	function := newKinesisFunction(t, nil)

	putKinesisAt(t, streams, stream, "one", "0")
	putKinesisAt(t, streams, stream, "two", "0")

	mapping := createKinesisMapping(t, functions, &lambda.CreateEventSourceMappingInput{
		FunctionName:     aws.String(function.name),
		EventSourceArn:   streamARN,
		StartingPosition: types.EventSourcePositionTrimHorizon,
		BatchSize:        aws.Int32(10),
	})

	batch := function.next(t)

	for i := range batch {
		record := &batch[i]
		if want := "shardId-000000000000:" + record.Kinesis.SequenceNumber; record.EventID != want {
			t.Errorf("eventID = %q, want %q", record.EventID, want)
		}

		if record.Kinesis.ArrivalTimestamp <= 0 || record.Kinesis.SequenceNumber == "" {
			t.Errorf("record %d has no sequence number or arrival time", i)
		}

		if !strings.HasSuffix(record.InvokeIdentityArn, ":role/test-role") {
			t.Errorf("invokeIdentityArn = %q, want the role of the function", record.InvokeIdentityArn)
		}

		record.EventID, record.Kinesis.SequenceNumber, record.Kinesis.ArrivalTimestamp = "", "", 0
		record.InvokeIdentityArn = ""
	}

	golden.New(t).Assert(t.Name()+"_event", batch)

	// The first batch is over once the function gets the next one.
	putKinesisAt(t, streams, stream, "three", "0")

	if got := function.next(t).data(); !slices.Equal(got, []string{"three"}) {
		t.Errorf("second batch = %q, want three alone", got)
	}

	got, err := functions.GetEventSourceMapping(t.Context(), &lambda.GetEventSourceMappingInput{UUID: mapping.UUID})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields(
		"ResultMetadata", "UUID", "FunctionArn", "LastModified", "EventSourceMappingArn",
	)).Assert(t.Name()+"_mapping", got)
}

// LATEST leaves out what the stream had when the mapping was created.
func TestLambda_KinesisMapping_Latest(t *testing.T) {
	streams, functions := newKinesisClient(t), newLambdaClient(t)
	stream := "test-mapping-latest"
	createKinesisStream(t, streams, stream, 1)
	function := newKinesisFunction(t, nil)

	putKinesisAt(t, streams, stream, "old", "0")

	createKinesisMapping(t, functions, &lambda.CreateEventSourceMappingInput{
		FunctionName:     aws.String(function.name),
		EventSourceArn:   kinesisARN(t, streams, stream),
		StartingPosition: types.EventSourcePositionLatest,
	})

	putKinesisAt(t, streams, stream, "new", "0")

	if got := function.next(t).data(); !slices.Equal(got, []string{"new"}) {
		t.Errorf("first batch = %q, want new alone", got)
	}
}

// A failing batch is split until the record that fails is alone. It is retried
// as often as the mapping says, then described to the destination, and the
// records after it are processed.
func TestLambda_KinesisMapping_BisectAndDestination(t *testing.T) {
	streams, functions, queues := newKinesisClient(t), newLambdaClient(t), newSQSClient(t)
	stream := "test-mapping-bisect"
	createKinesisStream(t, streams, stream, 1)
	streamARN := kinesisARN(t, streams, stream)
	queueURL := createEventBridgeQueue(t, queues, "test-mapping-bisect-failures", nil)
	function := newKinesisFunction(t, func(batch kinesisBatch) functionReply {
		return functionReply{failed: slices.Contains(batch.data(), "poison")}
	})

	for _, data := range []string{"one", "two", "poison", "four"} {
		putKinesisAt(t, streams, stream, data, "0")
	}

	createKinesisMapping(t, functions, &lambda.CreateEventSourceMappingInput{
		FunctionName:               aws.String(function.name),
		EventSourceArn:             streamARN,
		StartingPosition:           types.EventSourcePositionTrimHorizon,
		BisectBatchOnFunctionError: aws.Bool(true),
		MaximumRetryAttempts:       aws.Int32(1),
		DestinationConfig: &types.DestinationConfig{OnFailure: &types.OnFailure{
			Destination: aws.String("arn:aws:sqs:us-east-1:000000000000:test-mapping-bisect-failures"),
		}},
	})

	var (
		batches [][]string
		poison  string
	)

	for range 6 {
		batch := function.next(t)
		batches = append(batches, batch.data())

		if len(batch) == 1 && string(batch[0].Kinesis.Data) == "poison" {
			poison = batch[0].Kinesis.SequenceNumber
		}
	}

	golden.New(t).Assert(t.Name()+"_batches", batches)

	var body string

	waitFor(t, kinesisDeliveryTimeout, "the failed record is described to the queue", func() bool {
		out, err := queues.ReceiveMessage(t.Context(), &sqs.ReceiveMessageInput{QueueUrl: aws.String(queueURL)})
		if err != nil {
			t.Fatal(err)
		}

		if len(out.Messages) == 0 {
			return false
		}

		body = aws.ToString(out.Messages[0].Body)

		return true
	})

	var record map[string]map[string]any

	// version and timestamp are strings, which the other members are not.
	var whole map[string]any
	if err := json.Unmarshal([]byte(body), &whole); err != nil {
		t.Fatalf("invocation record %q: %v", body, err)
	}

	record = map[string]map[string]any{}
	for _, member := range []string{"requestContext", "responseContext", "KinesisBatchInfo"} {
		record[member], _ = whole[member].(map[string]any)
	}

	info := record["KinesisBatchInfo"]
	if info["startSequenceNumber"] != poison || info["endSequenceNumber"] != poison {
		t.Errorf("sequence numbers = %v to %v, want %s", info["startSequenceNumber"], info["endSequenceNumber"], poison)
	}

	delete(info, "startSequenceNumber")
	delete(info, "endSequenceNumber")
	delete(info, "approximateArrivalOfFirstRecord")
	delete(info, "approximateArrivalOfLastRecord")
	delete(record["requestContext"], "requestId")
	delete(record["requestContext"], "functionArn")

	golden.New(t).Assert(t.Name()+"_record", record)
}

// An S3 destination gets the records themselves, not only where they are.
func TestLambda_KinesisMapping_S3Destination(t *testing.T) {
	streams, functions, buckets := newKinesisClient(t), newLambdaClient(t), newS3Client(t)
	stream, bucket := "test-mapping-s3", "test-mapping-s3-failures"
	createKinesisStream(t, streams, stream, 1)
	function := newKinesisFunction(t, func(kinesisBatch) functionReply { return functionReply{failed: true} })

	if _, err := buckets.CreateBucket(t.Context(), &s3.CreateBucketInput{Bucket: aws.String(bucket)}); err != nil {
		t.Fatalf("CreateBucket: %v", err)
	}

	var key string

	t.Cleanup(func() {
		ctx := context.Background()
		_, _ = buckets.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: aws.String(bucket), Key: aws.String(key)})
		_, _ = buckets.DeleteBucket(ctx, &s3.DeleteBucketInput{Bucket: aws.String(bucket)})
	})

	// The record is stored as any object is, which the bucket tells of.
	queueARN, notified := notificationQueue(t, "test-mapping-s3-notified")

	if _, err := buckets.PutBucketNotificationConfiguration(t.Context(), &s3.PutBucketNotificationConfigurationInput{
		Bucket: aws.String(bucket),
		NotificationConfiguration: &s3types.NotificationConfiguration{
			QueueConfigurations: []s3types.QueueConfiguration{{
				QueueArn: aws.String(queueARN), Events: []s3types.Event{"s3:ObjectCreated:*"},
			}},
		},
	}); err != nil {
		t.Fatalf("PutBucketNotificationConfiguration: %v", err)
	}

	putKinesisAt(t, streams, stream, "lost", "0")

	mapping := createKinesisMapping(t, functions, &lambda.CreateEventSourceMappingInput{
		FunctionName:         aws.String(function.name),
		EventSourceArn:       kinesisARN(t, streams, stream),
		StartingPosition:     types.EventSourcePositionTrimHorizon,
		MaximumRetryAttempts: aws.Int32(0),
		DestinationConfig: &types.DestinationConfig{OnFailure: &types.OnFailure{
			Destination: aws.String("arn:aws:s3:::" + bucket),
		}},
	})

	waitFor(t, kinesisDeliveryTimeout, "the failed record is stored", func() bool {
		out, err := buckets.ListObjectsV2(t.Context(), &s3.ListObjectsV2Input{Bucket: aws.String(bucket)})
		if err != nil {
			t.Fatal(err)
		}

		if len(out.Contents) == 0 {
			return false
		}

		key = aws.ToString(out.Contents[0].Key)

		return true
	})

	if want := "aws/lambda/" + aws.ToString(mapping.UUID) + "/shardId-000000000000/"; !strings.HasPrefix(key, want) {
		t.Errorf("key = %q, want one below %q", key, want)
	}

	object, err := buckets.GetObject(t.Context(), &s3.GetObjectInput{Bucket: aws.String(bucket), Key: aws.String(key)})
	if err != nil {
		t.Fatalf("GetObject: %v", err)
	}

	defer func() { _ = object.Body.Close() }()

	var record struct{ Payload string }
	if err := json.NewDecoder(object.Body).Decode(&record); err != nil {
		t.Fatalf("invocation record: %v", err)
	}

	var event struct{ Records kinesisBatch }
	if err := json.Unmarshal([]byte(record.Payload), &event); err != nil {
		t.Fatalf("payload %q: %v", record.Payload, err)
	}

	if got := event.Records.data(); !slices.Equal(got, []string{"lost"}) {
		t.Errorf("payload holds %q, want the lost record", got)
	}

	// The queue may hold the test event of the configuration first.
	message := notified()
	for !strings.Contains(message, "ObjectCreated:Put") {
		message = notified()
	}
}

// With ReportBatchItemFailures only the records from the reported one on are
// processed again.
func TestLambda_KinesisMapping_PartialBatchResponse(t *testing.T) {
	streams, functions := newKinesisClient(t), newLambdaClient(t)
	stream := "test-mapping-partial"
	createKinesisStream(t, streams, stream, 1)

	var once sync.Once

	function := newKinesisFunction(t, func(batch kinesisBatch) (reply functionReply) {
		once.Do(func() {
			body, _ := json.Marshal(map[string]any{"batchItemFailures": []map[string]string{
				{"itemIdentifier": batch[1].Kinesis.SequenceNumber},
			}})
			reply.body = string(body)
		})

		return reply
	})

	for _, data := range []string{"one", "two", "three"} {
		putKinesisAt(t, streams, stream, data, "0")
	}

	createKinesisMapping(t, functions, &lambda.CreateEventSourceMappingInput{
		FunctionName:          aws.String(function.name),
		EventSourceArn:        kinesisARN(t, streams, stream),
		StartingPosition:      types.EventSourcePositionTrimHorizon,
		FunctionResponseTypes: []types.FunctionResponseType{types.FunctionResponseTypeReportBatchItemFailures},
	})

	golden.New(t).Assert(t.Name(), [][]string{function.next(t).data(), function.next(t).data()})
}

// A mapping of an enhanced fan-out consumer reads its stream, names the
// consumer as the source and delivers what its filter lets through.
func TestLambda_KinesisMapping_ConsumerAndFilter(t *testing.T) {
	streams, functions := newKinesisClient(t), newLambdaClient(t)
	stream := "test-mapping-consumer"
	createKinesisStream(t, streams, stream, 1)
	consumerARN := registerKinesisConsumer(t, streams, kinesisARN(t, streams, stream), "reader")

	t.Cleanup(func() {
		_, _ = streams.DeregisterStreamConsumer(context.Background(), &kinesis.DeregisterStreamConsumerInput{ConsumerARN: consumerARN})
	})

	function := newKinesisFunction(t, nil)

	for _, data := range []string{`{"type":"buy","n":1}`, `{"type":"sell","n":2}`, "not JSON", `{"type":"buy","n":3}`} {
		putKinesisAt(t, streams, stream, data, "0")
	}

	createKinesisMapping(t, functions, &lambda.CreateEventSourceMappingInput{
		FunctionName:     aws.String(function.name),
		EventSourceArn:   consumerARN,
		StartingPosition: types.EventSourcePositionTrimHorizon,
		FilterCriteria:   &types.FilterCriteria{Filters: []types.Filter{{Pattern: aws.String(`{"data":{"type":["buy"]}}`)}}},
	})

	batch := function.next(t)
	if want := []string{`{"type":"buy","n":1}`, `{"type":"buy","n":3}`}; !slices.Equal(batch.data(), want) {
		t.Fatalf("batch = %q, want %q", batch.data(), want)
	}

	if got := batch[0].EventSourceARN; got != aws.ToString(consumerARN) {
		t.Errorf("eventSourceARN = %q, want the consumer %q", got, aws.ToString(consumerARN))
	}
}

// The records of a shard that was split are processed before those of its
// children.
func TestLambda_KinesisMapping_Reshard(t *testing.T) {
	streams, functions := newKinesisClient(t), newLambdaClient(t)
	stream := "test-mapping-reshard"
	createKinesisStream(t, streams, stream, 1)
	function := newKinesisFunction(t, nil)

	putKinesisAt(t, streams, stream, "parent", "0")

	if _, err := streams.SplitShard(t.Context(), &kinesis.SplitShardInput{
		StreamName:         aws.String(stream),
		ShardToSplit:       aws.String("shardId-000000000000"),
		NewStartingHashKey: aws.String("170141183460469231731687303715884105728"),
	}); err != nil {
		t.Fatalf("SplitShard: %v", err)
	}

	putKinesisAt(t, streams, stream, "lower", "0")
	putKinesisAt(t, streams, stream, "upper", "340282366920938463463374607431768211455")

	createKinesisMapping(t, functions, &lambda.CreateEventSourceMappingInput{
		FunctionName:     aws.String(function.name),
		EventSourceArn:   kinesisARN(t, streams, stream),
		StartingPosition: types.EventSourcePositionTrimHorizon,
	})

	if got := function.next(t).data(); !slices.Equal(got, []string{"parent"}) {
		t.Fatalf("first batch = %q, want parent alone", got)
	}

	children := slices.Concat(function.next(t).data(), function.next(t).data())
	slices.Sort(children)

	if want := []string{"lower", "upper"}; !slices.Equal(children, want) {
		t.Errorf("batches of the children = %q, want %q", children, want)
	}
}

// A mapping of a stream says where to start reading it.
func TestLambda_KinesisMapping_Refusals(t *testing.T) {
	streams, functions := newKinesisClient(t), newLambdaClient(t)
	stream := "test-mapping-refusals"
	createKinesisStream(t, streams, stream, 1)
	streamARN := kinesisARN(t, streams, stream)
	function := newKinesisFunction(t, nil)
	hourAgo, inAnHour := time.Now().Add(-time.Hour), time.Now().Add(time.Hour)

	tests := map[string]lambda.CreateEventSourceMappingInput{
		"noStartingPosition": {EventSourceArn: streamARN},
		"noTimestamp": {
			EventSourceArn: streamARN, StartingPosition: types.EventSourcePositionAtTimestamp,
		},
		"futureTimestamp": {
			EventSourceArn: streamARN, StartingPosition: types.EventSourcePositionAtTimestamp,
			StartingPositionTimestamp: &inAnHour,
		},
		"timestampWithoutAtTimestamp": {
			EventSourceArn: streamARN, StartingPosition: types.EventSourcePositionLatest,
			StartingPositionTimestamp: &hourAgo,
		},
	}

	got := map[string]string{}

	for name, input := range tests {
		input.FunctionName = aws.String(function.name)
		_, err := functions.CreateEventSourceMapping(t.Context(), &input)
		got[name] = apiErrorOf(t, err)["Code"]
	}

	golden.New(t).Assert(t.Name(), got)
}
