//go:build integration

package integration

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs/types"
	"github.com/aws/aws-sdk-go-v2/service/kinesis"
	kinesistypes "github.com/aws/aws-sdk-go-v2/service/kinesis/types"
	"github.com/sivchari/golden"
)

// deliveredEvents is what a subscription filter delivers, decompressed.
type deliveredEvents struct {
	MessageType         string   `json:"messageType"`
	Owner               string   `json:"owner"`
	LogGroup            string   `json:"logGroup"`
	LogStream           string   `json:"logStream"`
	SubscriptionFilters []string `json:"subscriptionFilters"`
	LogEvents           []struct {
		ID              string            `json:"id"`
		Timestamp       int64             `json:"timestamp"`
		Message         string            `json:"message"`
		ExtractedFields map[string]string `json:"extractedFields"`
	} `json:"logEvents"`
}

func decompressDelivery(t *testing.T, data []byte) deliveredEvents {
	t.Helper()

	reader, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("the delivery is not gzip: %v: %q", err, data)
	}

	var delivered deliveredEvents
	if err := json.NewDecoder(reader).Decode(&delivered); err != nil {
		t.Fatal(err)
	}

	return delivered
}

// withoutIdentity checks that each delivered event has an id and the time it was
// put with, and drops them, as they change from run to run.
func withoutIdentity(t *testing.T, delivered deliveredEvents, at time.Time) deliveredEvents {
	t.Helper()

	for i := range delivered.LogEvents {
		event := &delivered.LogEvents[i]
		if event.ID == "" || event.Timestamp != at.UnixMilli() {
			t.Errorf("event %d has id %q and timestamp %d, want an id and %d", i, event.ID, event.Timestamp, at.UnixMilli())
		}

		event.ID, event.Timestamp = "", 0
	}

	return delivered
}

// newKinesisDestination creates a stream for a subscription filter to deliver to
// and returns its name and ARN.
func newKinesisDestination(t *testing.T, client *kinesis.Client) (name, arn string) {
	t.Helper()

	name = uniqueName("subscription")
	if _, err := client.CreateStream(t.Context(), &kinesis.CreateStreamInput{StreamName: aws.String(name), ShardCount: aws.Int32(1)}); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteStream(context.Background(), &kinesis.DeleteStreamInput{StreamName: aws.String(name)})
	})

	out, err := client.DescribeStream(t.Context(), &kinesis.DescribeStreamInput{StreamName: aws.String(name)})
	if err != nil {
		t.Fatal(err)
	}

	return name, aws.ToString(out.StreamDescription.StreamARN)
}

func streamRecords(t *testing.T, client *kinesis.Client, name string) []kinesistypes.Record {
	t.Helper()

	stream, err := client.DescribeStream(t.Context(), &kinesis.DescribeStreamInput{StreamName: aws.String(name)})
	if err != nil {
		t.Fatal(err)
	}

	iterator, err := client.GetShardIterator(t.Context(), &kinesis.GetShardIteratorInput{
		StreamName:        aws.String(name),
		ShardId:           stream.StreamDescription.Shards[0].ShardId,
		ShardIteratorType: kinesistypes.ShardIteratorTypeTrimHorizon,
	})
	if err != nil {
		t.Fatal(err)
	}

	out, err := client.GetRecords(t.Context(), &kinesis.GetRecordsInput{ShardIterator: iterator.ShardIterator})
	if err != nil {
		t.Fatal(err)
	}

	return out.Records
}

func TestCloudWatchLogs_SubscriptionFilterToKinesis(t *testing.T) {
	client := newCloudWatchLogsClient(t)
	streams := newKinesisClient(t)
	group, logStream := "test-subscription-kinesis", "app/1"
	newFilteredLogGroup(t, client, group, logStream)
	name, arn := newKinesisDestination(t, streams)

	if _, err := client.PutSubscriptionFilter(t.Context(), &cloudwatchlogs.PutSubscriptionFilterInput{
		LogGroupName:   aws.String(group),
		FilterName:     aws.String("errors"),
		FilterPattern:  aws.String("[level = ERROR, code, message]"),
		DestinationArn: aws.String(arn),
	}); err != nil {
		t.Fatal(err)
	}

	at := time.Now().Add(-time.Minute)
	// A batch the pattern selects nothing of is not delivered.
	putMessages(t, client, group, logStream, at, "INFO 0 started")
	putMessages(t, client, group, logStream, at, "ERROR 7 disk", "INFO 1 ready", "ERROR 9 net")

	records := streamRecords(t, streams, name)
	if len(records) != 1 {
		t.Fatalf("the stream has %d records, want 1", len(records))
	}

	if key := aws.ToString(records[0].PartitionKey); key != logStream {
		t.Errorf("partition key = %q, want the log stream %q", key, logStream)
	}

	delivered := decompressDelivery(t, records[0].Data)

	// An id names the event as FilterLogEvents does.
	found, err := client.FilterLogEvents(t.Context(), &cloudwatchlogs.FilterLogEventsInput{
		LogGroupName:  aws.String(group),
		FilterPattern: aws.String("ERROR"),
	})
	if err != nil {
		t.Fatal(err)
	}

	if len(found.Events) != len(delivered.LogEvents) {
		t.Fatalf("FilterLogEvents found %d events, the delivery has %d", len(found.Events), len(delivered.LogEvents))
	}

	for i, event := range delivered.LogEvents {
		if event.ID != aws.ToString(found.Events[i].EventId) {
			t.Errorf("delivered id %q, FilterLogEvents has %q", event.ID, aws.ToString(found.Events[i].EventId))
		}
	}

	golden.New(t).Assert(t.Name(), withoutIdentity(t, delivered, at))
}

func TestCloudWatchLogs_SubscriptionFilterToLambda(t *testing.T) {
	client := newCloudWatchLogsClient(t)
	group, logStream := "test-subscription-lambda", "app"
	newFilteredLogGroup(t, client, group, logStream)

	received := make(chan []byte, 4)
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		received <- body

		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(endpoint.Close)

	function := uniqueName("subscriber")
	createLambdaWithEndpoint(t, function, endpoint.URL)

	if _, err := client.PutSubscriptionFilter(t.Context(), &cloudwatchlogs.PutSubscriptionFilterInput{
		LogGroupName:   aws.String(group),
		FilterName:     aws.String("everything"),
		FilterPattern:  aws.String(""),
		DestinationArn: aws.String("arn:aws:lambda:us-east-1:000000000000:function:" + function),
	}); err != nil {
		t.Fatal(err)
	}

	at := time.Now().Add(-time.Minute)
	putMessages(t, client, group, logStream, at, "first", "second")

	var body []byte

	select {
	case body = <-received:
	case <-time.After(10 * time.Second):
		t.Fatal("the subscribed function was not invoked")
	}

	var event struct {
		AWSLogs struct {
			Data string `json:"data"`
		} `json:"awslogs"`
	}
	if err := json.Unmarshal(body, &event); err != nil {
		t.Fatalf("the function got %s: %v", body, err)
	}

	data, err := base64.StdEncoding.DecodeString(event.AWSLogs.Data)
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t).Assert(t.Name(), withoutIdentity(t, decompressDelivery(t, data), at))
}

func TestCloudWatchLogs_SubscriptionFilterLifecycle(t *testing.T) {
	client := newCloudWatchLogsClient(t)
	streams := newKinesisClient(t)
	group, logStream := "test-subscription-lifecycle", "app"
	newFilteredLogGroup(t, client, group, logStream)
	name, arn := newKinesisDestination(t, streams)

	put := func(filter string) error {
		_, err := client.PutSubscriptionFilter(t.Context(), &cloudwatchlogs.PutSubscriptionFilterInput{
			LogGroupName:   aws.String(group),
			FilterName:     aws.String(filter),
			FilterPattern:  aws.String("ERROR"),
			DestinationArn: aws.String(arn),
			// The SDK retries LimitExceededException, which the limit answers.
		}, func(o *cloudwatchlogs.Options) { o.RetryMaxAttempts = 1 })

		return err
	}

	for _, filter := range []string{"e", "d", "c", "b", "a"} {
		if err := put(filter); err != nil {
			t.Fatal(err)
		}
	}

	// A filter of the same name is replaced, even at the limit.
	if err := put("a"); err != nil {
		t.Fatal(err)
	}

	sixth := refusalFrom(t, put("f"))

	for _, filter := range []string{"b", "c", "d", "e"} {
		if _, err := client.DeleteSubscriptionFilter(t.Context(), &cloudwatchlogs.DeleteSubscriptionFilterInput{
			LogGroupName: aws.String(group),
			FilterName:   aws.String(filter),
		}); err != nil {
			t.Fatal(err)
		}
	}

	out, err := client.DescribeSubscriptionFilters(t.Context(), &cloudwatchlogs.DescribeSubscriptionFiltersInput{LogGroupName: aws.String(group)})
	if err != nil {
		t.Fatal(err)
	}

	// Only the filter that is left delivers.
	putMessages(t, client, group, logStream, time.Now().Add(-time.Minute), "ERROR once")

	if records := streamRecords(t, streams, name); len(records) != 1 {
		t.Errorf("the stream has %d records, want 1", len(records))
	}

	ignored := golden.WithIgnoreFields("CreationTime", "DestinationArn", "ResultMetadata")
	golden.New(t, ignored).Assert(t.Name()+"_describe", out)
	golden.New(t).Assert(t.Name()+"_sixth", sixth)
}

func TestCloudWatchLogs_RefusedFilters(t *testing.T) {
	client := newCloudWatchLogsClient(t)
	group := "test-refused-filters"
	newFilteredLogGroup(t, client, group, "app")

	infrequent := "test-refused-filters-infrequent"
	createLogGroupOfClass(t, client, infrequent, types.LogGroupClassInfrequentAccess)

	transformation := types.MetricTransformation{
		MetricName:      aws.String("m"),
		MetricNamespace: aws.String("n"),
		MetricValue:     aws.String("1"),
	}
	metricFilter := func(group, name, pattern string, transformations ...types.MetricTransformation) error {
		_, err := client.PutMetricFilter(t.Context(), &cloudwatchlogs.PutMetricFilterInput{
			LogGroupName:          aws.String(group),
			FilterName:            aws.String(name),
			FilterPattern:         aws.String(pattern),
			MetricTransformations: transformations,
		})

		return err
	}
	subscribe := func(destination string) error {
		_, err := client.PutSubscriptionFilter(t.Context(), &cloudwatchlogs.PutSubscriptionFilterInput{
			LogGroupName:   aws.String(group),
			FilterName:     aws.String("f"),
			FilterPattern:  aws.String(""),
			DestinationArn: aws.String(destination),
		})

		return err
	}

	withDefault := transformation
	withDefault.DefaultValue = aws.Float64(0)
	withDefault.Dimensions = map[string]string{"d": "$.d"}

	_, deleteMetric := client.DeleteMetricFilter(t.Context(), &cloudwatchlogs.DeleteMetricFilterInput{
		LogGroupName: aws.String(group), FilterName: aws.String("absent"),
	})
	_, deleteSubscription := client.DeleteSubscriptionFilter(t.Context(), &cloudwatchlogs.DeleteSubscriptionFilterInput{
		LogGroupName: aws.String(group), FilterName: aws.String("absent"),
	})

	answers := map[string]refusal{}
	for name, err := range map[string]error{
		"name with a colon":            metricFilter(group, "a:b", "", transformation),
		"unreadable pattern":           metricFilter(group, "f", "[a", transformation),
		"default value and dimensions": metricFilter(group, "f", "", withDefault),
		"two transformations":          metricFilter(group, "f", "", transformation, transformation),
		"group of another class":       metricFilter(infrequent, "f", "", transformation),
		"absent group":                 metricFilter("test-refused-filters-absent", "f", "", transformation),
		"absent stream":                subscribe("arn:aws:kinesis:us-east-1:000000000000:stream/absent"),
		"absent function":              subscribe("arn:aws:lambda:us-east-1:000000000000:function:absent"),
		"delete absent metric filter":  deleteMetric,
		"delete absent subscription":   deleteSubscription,
	} {
		answers[name] = refusalFrom(t, err)
	}

	golden.New(t).Assert(t.Name(), answers)
}
