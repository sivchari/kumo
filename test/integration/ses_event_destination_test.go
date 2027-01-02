//go:build integration

package integration

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatch"
	"github.com/aws/aws-sdk-go-v2/service/eventbridge"
	eventbridgetypes "github.com/aws/aws-sdk-go-v2/service/eventbridge/types"
	"github.com/aws/aws-sdk-go-v2/service/firehose"
	firehosetypes "github.com/aws/aws-sdk-go-v2/service/firehose/types"
	"github.com/aws/aws-sdk-go-v2/service/ses"
	sestypes "github.com/aws/aws-sdk-go-v2/service/ses/types"
	"github.com/aws/aws-sdk-go-v2/service/sesv2"
	"github.com/aws/aws-sdk-go-v2/service/sesv2/types"
	"github.com/aws/aws-sdk-go-v2/service/sns"
	"github.com/aws/aws-sdk-go-v2/service/sqs"
	"github.com/sivchari/golden"
)

// newSESEventQueue returns a queue for the events of a test, and its ARN.
func newSESEventQueue(t *testing.T, client *sqs.Client, name string) (*string, string) {
	t.Helper()

	queueURL := newSQSAttributeTestQueue(t, client, name, nil)

	return queueURL, sqsQueueARN(t, client, queueURL)
}

// sesv2SimpleContent returns a simple message of SES v2 without a body.
func sesv2SimpleContent(subject string) *types.EmailContent {
	return &types.EmailContent{Simple: &types.Message{
		Subject: &types.Content{Data: aws.String(subject)},
		Body:    &types.Body{},
	}}
}

// The event destinations of a configuration set are the same in both APIs.
func TestSESv2_ConfigurationSetEventDestinations(t *testing.T) {
	v1 := newSESClient(t)
	v2 := newSESv2Client(t)
	ctx := t.Context()

	const set = "sesv2-destinations"

	createSESv2ConfigurationSet(t, v2, &sesv2.CreateConfigurationSetInput{ConfigurationSetName: aws.String(set)})

	create := func(name string, definition *types.EventDestinationDefinition) error {
		_, err := v2.CreateConfigurationSetEventDestination(ctx, &sesv2.CreateConfigurationSetEventDestinationInput{
			ConfigurationSetName: aws.String(set),
			EventDestinationName: aws.String(name),
			EventDestination:     definition,
		})

		return err
	}
	topic := &types.EventDestinationDefinition{
		Enabled:            true,
		MatchingEventTypes: []types.EventType{types.EventTypeSend, types.EventTypeRenderingFailure},
		SnsDestination:     &types.SnsDestination{TopicArn: aws.String("arn:aws:sns:us-east-1:000000000000:sesv2-destinations")},
	}

	if err := create("topic", topic); err != nil {
		t.Fatal(err)
	}

	assertAPIErrorCode(t, create("topic", topic), "AlreadyExistsException")
	assertAPIErrorCode(t, create("nothing", &types.EventDestinationDefinition{
		MatchingEventTypes: []types.EventType{types.EventTypeSend},
	}), "BadRequestException")

	if _, err := v2.UpdateConfigurationSetEventDestination(ctx, &sesv2.UpdateConfigurationSetEventDestinationInput{
		ConfigurationSetName: aws.String(set),
		EventDestinationName: aws.String("topic"),
		EventDestination: &types.EventDestinationDefinition{
			MatchingEventTypes: []types.EventType{types.EventTypeBounce},
			EventBridgeDestination: &types.EventBridgeDestination{
				EventBusArn: aws.String("arn:aws:events:us-east-1:000000000000:event-bus/default"),
			},
		},
	}); err != nil {
		t.Fatal(err)
	}

	got, err := v2.GetConfigurationSetEventDestinations(ctx, &sesv2.GetConfigurationSetEventDestinationsInput{
		ConfigurationSetName: aws.String(set),
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_v2", got)

	described, err := v1.DescribeConfigurationSet(ctx, &ses.DescribeConfigurationSetInput{
		ConfigurationSetName:           aws.String(set),
		ConfigurationSetAttributeNames: []sestypes.ConfigurationSetAttribute{sestypes.ConfigurationSetAttributeEventDestinations},
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_v1", described.EventDestinations)

	if _, err := v2.DeleteConfigurationSetEventDestination(ctx, &sesv2.DeleteConfigurationSetEventDestinationInput{
		ConfigurationSetName: aws.String(set),
		EventDestinationName: aws.String("topic"),
	}); err != nil {
		t.Fatal(err)
	}

	_, err = v2.DeleteConfigurationSetEventDestination(ctx, &sesv2.DeleteConfigurationSetEventDestinationInput{
		ConfigurationSetName: aws.String(set),
		EventDestinationName: aws.String("topic"),
	})
	assertAPIErrorCode(t, err, "NotFoundException")
}

// SES v1 makes event destinations in its own shape.
func TestSES_ConfigurationSetEventDestination(t *testing.T) {
	client := newSESClient(t)
	ctx := t.Context()

	const set = "ses-v1-destinations"

	createSESConfigurationSet(t, client, set)

	destination := &sestypes.EventDestination{
		Name:               aws.String("metrics"),
		Enabled:            true,
		MatchingEventTypes: []sestypes.EventType{sestypes.EventTypeSend, sestypes.EventTypeRenderingFailure},
		CloudWatchDestination: &sestypes.CloudWatchDestination{
			DimensionConfigurations: []sestypes.CloudWatchDimensionConfiguration{{
				DimensionName:         aws.String("kind"),
				DimensionValueSource:  sestypes.DimensionValueSourceMessageTag,
				DefaultDimensionValue: aws.String("none"),
			}},
		},
	}
	create := &ses.CreateConfigurationSetEventDestinationInput{ConfigurationSetName: aws.String(set), EventDestination: destination}

	if _, err := client.CreateConfigurationSetEventDestination(ctx, create); err != nil {
		t.Fatal(err)
	}

	_, err := client.CreateConfigurationSetEventDestination(ctx, create)
	assertAPIErrorCode(t, err, "EventDestinationAlreadyExists")

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name(), describeSESConfigurationSet(t, client, set))

	destination.Enabled = false
	if _, err := client.UpdateConfigurationSetEventDestination(ctx, &ses.UpdateConfigurationSetEventDestinationInput{
		ConfigurationSetName: aws.String(set), EventDestination: destination,
	}); err != nil {
		t.Fatal(err)
	}

	if got := describeSESConfigurationSet(t, client, set).EventDestinations; len(got) != 1 || got[0].Enabled {
		t.Errorf("EventDestinations after disabling = %+v", got)
	}

	remove := &ses.DeleteConfigurationSetEventDestinationInput{
		ConfigurationSetName: aws.String(set), EventDestinationName: aws.String("metrics"),
	}
	if _, err := client.DeleteConfigurationSetEventDestination(ctx, remove); err != nil {
		t.Fatal(err)
	}

	_, err = client.DeleteConfigurationSetEventDestination(ctx, remove)
	assertAPIErrorCode(t, err, "EventDestinationDoesNotExist")
}

// Sending through a configuration set puts a send event into its SNS topic,
// its event bus and its metrics.
func TestSESv2_SendEvents(t *testing.T) {
	client := newSESv2Client(t)
	queues := newSQSClient(t)
	topics := newSNSClient(t)
	events := newEventBridgeClient(t)
	ctx := t.Context()

	const (
		set  = "sesv2-send-events"
		from = "events@send.sesv2.example.com"
	)

	topicQueue, topicQueueARN := newSESEventQueue(t, queues, "ses-events-topic")
	busQueue, busQueueARN := newSESEventQueue(t, queues, "ses-events-bus")

	topic, err := topics.CreateTopic(ctx, &sns.CreateTopicInput{Name: aws.String("ses-events")})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = topics.DeleteTopic(context.Background(), &sns.DeleteTopicInput{TopicArn: topic.TopicArn})
	})

	if _, err := topics.Subscribe(ctx, &sns.SubscribeInput{
		TopicArn: topic.TopicArn, Protocol: aws.String("sqs"), Endpoint: aws.String(topicQueueARN),
		Attributes: map[string]string{"RawMessageDelivery": "true"},
	}); err != nil {
		t.Fatal(err)
	}

	rule := aws.String("ses-send-events")
	if _, err := events.PutRule(ctx, &eventbridge.PutRuleInput{
		Name:         rule,
		EventPattern: aws.String(`{"source":["aws.ses"],"detail-type":["Email Sent"],"detail":{"mail":{"source":["` + from + `"]}}}`),
	}); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = events.RemoveTargets(context.Background(), &eventbridge.RemoveTargetsInput{Rule: rule, Ids: []string{"queue"}})
		_, _ = events.DeleteRule(context.Background(), &eventbridge.DeleteRuleInput{Name: rule})
	})

	if _, err := events.PutTargets(ctx, &eventbridge.PutTargetsInput{
		Rule: rule, Targets: []eventbridgetypes.Target{{Id: aws.String("queue"), Arn: aws.String(busQueueARN)}},
	}); err != nil {
		t.Fatal(err)
	}

	createSESv2ConfigurationSet(t, client, &sesv2.CreateConfigurationSetInput{ConfigurationSetName: aws.String(set)})

	matching := []types.EventType{types.EventTypeSend}

	for name, definition := range map[string]*types.EventDestinationDefinition{
		"topic": {Enabled: true, MatchingEventTypes: matching, SnsDestination: &types.SnsDestination{TopicArn: topic.TopicArn}},
		"bus": {Enabled: true, MatchingEventTypes: matching, EventBridgeDestination: &types.EventBridgeDestination{
			EventBusArn: aws.String("arn:aws:events:us-east-1:000000000000:event-bus/default"),
		}},
		"metrics": {Enabled: true, MatchingEventTypes: matching, CloudWatchDestination: &types.CloudWatchDestination{
			DimensionConfigurations: []types.CloudWatchDimensionConfiguration{{
				DimensionName:         aws.String("kind"),
				DimensionValueSource:  types.DimensionValueSourceMessageTag,
				DefaultDimensionValue: aws.String("none"),
			}},
		}},
	} {
		if _, err := client.CreateConfigurationSetEventDestination(ctx, &sesv2.CreateConfigurationSetEventDestinationInput{
			ConfigurationSetName: aws.String(set), EventDestinationName: aws.String(name), EventDestination: definition,
		}); err != nil {
			t.Fatal(err)
		}
	}

	sent, err := client.SendEmail(ctx, &sesv2.SendEmailInput{
		FromEmailAddress:     aws.String(from),
		ConfigurationSetName: aws.String(set),
		Destination:          &types.Destination{ToAddresses: []string{"to@example.com"}},
		Content:              sesv2SimpleContent("event subject"),
		EmailTags:            []types.MessageTag{{Name: aws.String("kind"), Value: aws.String("welcome")}},
	})
	if err != nil {
		t.Fatal(err)
	}

	var record map[string]any
	if err := json.Unmarshal([]byte(aws.ToString(receiveSNSTestMessages(t, aws.ToString(topicQueue), 1)[0].Body)), &record); err != nil {
		t.Fatal(err)
	}

	mail, _ := record["mail"].(map[string]any)
	if mail["messageId"] != aws.ToString(sent.MessageId) {
		t.Errorf("messageId = %v, want %q", mail["messageId"], aws.ToString(sent.MessageId))
	}

	delete(mail, "messageId")
	delete(mail, "timestamp")

	if headers, ok := mail["commonHeaders"].(map[string]any); ok {
		delete(headers, "messageId")
	}

	golden.New(t).Assert(t.Name()+"_record", record)

	event := receiveEventBridgeMessage(t, queues, aws.ToString(busQueue))
	if event.Source != "aws.ses" || event.DetailType != "Email Sent" {
		t.Errorf("event = %q %q", event.Source, event.DetailType)
	}

	metrics, err := newCloudWatchClient(t).ListMetrics(ctx, &cloudwatch.ListMetricsInput{
		Namespace: aws.String("AWS/SES"), MetricName: aws.String("Send"),
	})
	if err != nil {
		t.Fatal(err)
	}

	found := false
	for _, metric := range metrics.Metrics {
		for _, dimension := range metric.Dimensions {
			found = found || aws.ToString(dimension.Name) == "kind" && aws.ToString(dimension.Value) == "welcome"
		}
	}

	if !found {
		t.Errorf("no Send metric with the dimension kind=welcome: %+v", metrics.Metrics)
	}
}

// A send event that goes to a delivery stream ends up in the bucket of the
// stream, as one line.
func TestSESv2_SendEventsThroughFirehose(t *testing.T) {
	client := newSESv2Client(t)
	buckets := newS3Client(t)
	ctx := t.Context()

	const (
		set    = "sesv2-firehose-events"
		bucket = "test-ses-events-firehose"
	)

	newDeliveryBucket(t, buckets, bucket)
	stream := createDeliveryStream(t, createFirehoseClient(t), &firehose.CreateDeliveryStreamInput{
		DeliveryStreamName: aws.String("ses-events-to-s3"),
		ExtendedS3DestinationConfiguration: &firehosetypes.ExtendedS3DestinationConfiguration{
			BucketARN:      aws.String("arn:aws:s3:::" + bucket),
			RoleARN:        aws.String(firehoseRoleARN),
			BufferingHints: buffering(1, 0),
		},
	})

	createSESv2ConfigurationSet(t, client, &sesv2.CreateConfigurationSetInput{ConfigurationSetName: aws.String(set)})

	if _, err := client.CreateConfigurationSetEventDestination(ctx, &sesv2.CreateConfigurationSetEventDestinationInput{
		ConfigurationSetName: aws.String(set),
		EventDestinationName: aws.String("stream"),
		EventDestination: &types.EventDestinationDefinition{
			Enabled:            true,
			MatchingEventTypes: []types.EventType{types.EventTypeSend},
			KinesisFirehoseDestination: &types.KinesisFirehoseDestination{
				DeliveryStreamArn: stream.DeliveryStreamARN,
				IamRoleArn:        aws.String(firehoseRoleARN),
			},
		},
	}); err != nil {
		t.Fatal(err)
	}

	sent, err := client.SendEmail(ctx, &sesv2.SendEmailInput{
		FromEmailAddress:     aws.String("events@firehose.sesv2.example.com"),
		ConfigurationSetName: aws.String(set),
		Destination:          &types.Destination{ToAddresses: []string{"to@example.com"}},
		Content:              sesv2SimpleContent("event subject"),
	})
	if err != nil {
		t.Fatal(err)
	}

	line, ended := strings.CutSuffix(waitForObjects(t, buckets, bucket, 1)[0].Body, "\n")
	if !ended || strings.Contains(line, "\n") {
		t.Fatalf("the object is not one line: %q", line)
	}

	var record struct {
		EventType string `json:"eventType"`
		Mail      struct {
			MessageID string `json:"messageId"`
		} `json:"mail"`
	}
	if err := json.Unmarshal([]byte(line), &record); err != nil {
		t.Fatal(err)
	}

	if record.EventType != "Send" || record.Mail.MessageID != aws.ToString(sent.MessageId) {
		t.Errorf("record = %s, want the Send event of %s", line, aws.ToString(sent.MessageId))
	}
}
