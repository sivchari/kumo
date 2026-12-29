//go:build integration

package integration

import (
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sns"
	snstypes "github.com/aws/aws-sdk-go-v2/service/sns/types"
	"github.com/sivchari/golden"
)

func TestSNS_TagsOfNoTopic(t *testing.T) {
	client := newSNSClient(t)
	ctx := t.Context()
	arn := createSNSTestTopic(t, client, uniqueName("zz-gone"), nil)

	if _, err := client.TagResource(ctx, &sns.TagResourceInput{
		ResourceArn: arn,
		Tags:        []snstypes.Tag{{Key: aws.String("k"), Value: aws.String("v")}},
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := client.DeleteTopic(ctx, &sns.DeleteTopicInput{TopicArn: arn}); err != nil {
		t.Fatal(err)
	}

	_, list := client.ListTagsForResource(ctx, &sns.ListTagsForResourceInput{ResourceArn: arn})
	_, tag := client.TagResource(ctx, &sns.TagResourceInput{
		ResourceArn: arn,
		Tags:        []snstypes.Tag{{Key: aws.String("k"), Value: aws.String("v")}},
	})
	_, untag := client.UntagResource(ctx, &sns.UntagResourceInput{ResourceArn: arn, TagKeys: []string{"k"}})

	// The messages name no ARN, so they are stable.
	golden.New(t).Assert(t.Name(), map[string]snsError{
		"1 list":  snsErrorOf(t, list),
		"2 tag":   snsErrorOf(t, tag),
		"3 untag": snsErrorOf(t, untag),
	})
}

func TestSNS_DeleteMissingTopic(t *testing.T) {
	client := newSNSClient(t)
	ctx := t.Context()
	arn := createSNSTestTopic(t, client, uniqueName("zz-deleted-twice"), nil)

	for range 2 {
		if _, err := client.DeleteTopic(ctx, &sns.DeleteTopicInput{TopicArn: arn}); err != nil {
			t.Fatal(err)
		}
	}

	_, err := client.DeleteTopic(ctx, &sns.DeleteTopicInput{TopicArn: aws.String("not-an-arn")})

	golden.New(t).Assert(t.Name()+"_not_an_arn", snsErrorOf(t, err))
}

// TestSNS_AttributeRefusals sends attribute names and values that topics and
// subscriptions do not take.
func TestSNS_AttributeRefusals(t *testing.T) {
	client := newSNSClient(t)
	ctx := t.Context()
	topicARN := createSNSTestTopic(t, client, "test-attribute-refusals-topic", nil)

	sub, err := client.Subscribe(ctx, &sns.SubscribeInput{
		TopicArn: topicARN, Protocol: aws.String("sqs"),
		Endpoint: aws.String("arn:aws:sqs:us-east-1:000000000000:test-attribute-refusals-queue"),
	})
	if err != nil {
		t.Fatal(err)
	}

	setTopic := func(name, value string) error {
		_, err := client.SetTopicAttributes(ctx, &sns.SetTopicAttributesInput{
			TopicArn: topicARN, AttributeName: aws.String(name), AttributeValue: aws.String(value),
		})

		return err
	}
	setSubscription := func(name, value string) error {
		_, err := client.SetSubscriptionAttributes(ctx, &sns.SetSubscriptionAttributesInput{
			SubscriptionArn: sub.SubscriptionArn, AttributeName: aws.String(name), AttributeValue: aws.String(value),
		})

		return err
	}

	_, create := client.CreateTopic(ctx, &sns.CreateTopicInput{
		Name: aws.String("test-attribute-refusals-other"), Attributes: map[string]string{"Bogus": "1"},
	})
	_, subscribe := client.Subscribe(ctx, &sns.SubscribeInput{
		TopicArn: topicARN, Protocol: aws.String("sqs"),
		Endpoint:   aws.String("arn:aws:sqs:us-east-1:000000000000:test-attribute-refusals-other"),
		Attributes: map[string]string{"Owner": "999999999999"},
	})

	golden.New(t).Assert(t.Name(), map[string]snsError{
		"create, unknown name":       snsErrorOf(t, create),
		"subscribe, unknown name":    snsErrorOf(t, subscribe),
		"topic, unknown name":        snsErrorOf(t, setTopic("Owner", "999999999999")),
		"topic, type":                snsErrorOf(t, setTopic("FifoTopic", "true")),
		"topic, size not a number":   snsErrorOf(t, setTopic("MaximumMessageSize", "abc")),
		"topic, size below range":    snsErrorOf(t, setTopic("MaximumMessageSize", "1023")),
		"subscription, unknown name": snsErrorOf(t, setSubscription("Protocol", "email")),
		"subscription, not a flag":   snsErrorOf(t, setSubscription("RawMessageDelivery", "yes")),
	})

	if err := setSubscription("RawMessageDelivery", "True"); err != nil {
		t.Fatal(err)
	}

	if got := snsSubscriptionAttributes(t, client, topicARN, aws.ToString(sub.SubscriptionArn))["RawMessageDelivery"]; got != "true" {
		t.Errorf("RawMessageDelivery = %q, want true", got)
	}
}

// TestSNS_EndpointRefusals subscribes endpoints their protocol cannot deliver
// to.
func TestSNS_EndpointRefusals(t *testing.T) {
	client := newSNSClient(t)
	topicARN := createSNSTestTopic(t, client, "test-endpoint-refusals-topic", nil)

	endpoints := map[string][2]string{
		"sqs, a name":             {"sqs", "a-queue"},
		"sqs, a function":         {"sqs", "arn:aws:lambda:us-east-1:000000000000:function:f"},
		"lambda, a name":          {"lambda", "f"},
		"http, not a URL":         {"http", "not a url"},
		"https, an http URL":      {"https", "http://subscriber.invalid/"},
		"email, no at sign":       {"email", "someone"},
		"sms, not a number":       {"sms", "someone"},
		"application, a topic":    {"application", aws.ToString(topicARN)},
		"firehose, no stream ARN": {"firehose", "stream"},
	}

	got := make(map[string]snsError, len(endpoints))

	for name, endpoint := range endpoints {
		_, err := client.Subscribe(t.Context(), &sns.SubscribeInput{
			TopicArn: topicARN, Protocol: aws.String(endpoint[0]), Endpoint: aws.String(endpoint[1]),
		})
		got[name] = snsErrorOf(t, err)
	}

	golden.New(t).Assert(t.Name(), got)
}

// TestSNS_FIFOTopicRules asks for what only one kind of topic has.
func TestSNS_FIFOTopicRules(t *testing.T) {
	client := newSNSClient(t)
	ctx := t.Context()
	standard := createSNSTestTopic(t, client, "test-fifo-rules-standard", nil)
	fifo := createSNSTestTopic(t, client, "test-fifo-rules.fifo", map[string]string{"FifoTopic": "true"})

	create := func(name string, attributes map[string]string) error {
		_, err := client.CreateTopic(ctx, &sns.CreateTopicInput{Name: aws.String(name), Attributes: attributes})

		return err
	}
	subscribe := func(protocol, endpoint string) error {
		_, err := client.Subscribe(ctx, &sns.SubscribeInput{TopicArn: fifo, Protocol: aws.String(protocol), Endpoint: aws.String(endpoint)})

		return err
	}

	_, set := client.SetTopicAttributes(ctx, &sns.SetTopicAttributesInput{
		TopicArn: standard, AttributeName: aws.String("ContentBasedDeduplication"), AttributeValue: aws.String("true"),
	})

	golden.New(t).Assert(t.Name(), map[string]snsError{
		"FIFO without the suffix":      snsErrorOf(t, create("test-fifo-rules-unsuffixed", map[string]string{"FifoTopic": "true"})),
		"suffix without FifoTopic":     snsErrorOf(t, create("test-fifo-rules-undeclared.fifo", nil)),
		"standard, content dedup":      snsErrorOf(t, create("test-fifo-rules-dedup", map[string]string{"ContentBasedDeduplication": "true"})),
		"standard, content dedup, set": snsErrorOf(t, set),
		"FIFO, email":                  snsErrorOf(t, subscribe("email", "someone@example.com")),
		"FIFO, http":                   snsErrorOf(t, subscribe("http", "http://subscriber.invalid/")),
	})
}

func TestSNS_PublishToPhoneNumber(t *testing.T) {
	client := newSNSClient(t)
	ctx := t.Context()

	out, err := client.Publish(ctx, &sns.PublishInput{PhoneNumber: aws.String("+15551234567"), Message: aws.String("hello")})
	if err != nil {
		t.Fatal(err)
	}

	if aws.ToString(out.MessageId) == "" {
		t.Error("Publish to a phone number returned no MessageId")
	}

	_, err = client.Publish(ctx, &sns.PublishInput{PhoneNumber: aws.String("555-1234"), Message: aws.String("hello")})

	golden.New(t).Assert(t.Name()+"_not_e164", snsErrorOf(t, err))
}

func TestSNS_ForeignNextToken(t *testing.T) {
	client := newSNSClient(t)
	ctx := t.Context()
	arn := createSNSTestTopic(t, client, uniqueName("zz-token"), nil)
	other := aws.ToString(arn) + "-other"
	refused := map[string]pageSizeRefusal{}

	_, err := client.ListTopics(ctx, &sns.ListTopicsInput{NextToken: aws.String("garbage")})
	refused["1 topics, broken"] = pageSizeRefusalOf(t, err)

	_, err = client.ListSubscriptions(ctx, &sns.ListSubscriptionsInput{NextToken: arn})
	refused["2 subscriptions, a topic"] = pageSizeRefusalOf(t, err)

	_, err = client.ListSubscriptionsByTopic(ctx, &sns.ListSubscriptionsByTopicInput{
		TopicArn:  arn,
		NextToken: aws.String(other + ":00000000-0000-0000-0000-000000000000"),
	})
	refused["3 subscriptions of a topic, another topic's"] = pageSizeRefusalOf(t, err)

	_, err = client.ListPlatformApplications(ctx, &sns.ListPlatformApplicationsInput{NextToken: arn})
	refused["4 platform applications, a topic"] = pageSizeRefusalOf(t, err)

	_, err = client.ListPhoneNumbersOptedOut(ctx, &sns.ListPhoneNumbersOptedOutInput{NextToken: arn})
	refused["5 phone numbers, a topic"] = pageSizeRefusalOf(t, err)

	_, err = client.ListTopics(ctx, &sns.ListTopicsInput{
		NextToken: aws.String(aws.ToString(arn) + ":00000000-0000-0000-0000-000000000000"),
	})
	refused["6 topics, a subscription"] = pageSizeRefusalOf(t, err)

	app := createSNSTestPlatformApplication(t, client, "test-token-app", snsPlatformGCM, map[string]string{"PlatformCredential": pushCredential})

	_, err = client.ListEndpointsByPlatformApplication(ctx, &sns.ListEndpointsByPlatformApplicationInput{
		PlatformApplicationArn: app,
		NextToken:              aws.String("arn:aws:sns:us-east-1:000000000000:endpoint/GCM/test-token-other/00000000-0000-0000-0000-000000000000"),
	})
	refused["7 endpoints, another application's"] = pageSizeRefusalOf(t, err)

	golden.New(t).Assert(t.Name(), refused)
}
