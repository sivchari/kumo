//go:build integration

package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sns"
	snstypes "github.com/aws/aws-sdk-go-v2/service/sns/types"
	"github.com/sivchari/golden"
)

func TestSNS_CreateExistingTopic(t *testing.T) {
	client := newSNSClient(t)
	ctx := t.Context()
	input := sns.CreateTopicInput{
		Name:       aws.String("existing-topic-" + uniqueSuffix()),
		Attributes: map[string]string{"DisplayName": "Orders"},
		Tags:       []snstypes.Tag{{Key: aws.String("team"), Value: aws.String("payments")}},
	}

	first, err := client.CreateTopic(ctx, &input)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteTopic(context.Background(), &sns.DeleteTopicInput{TopicArn: first.TopicArn})
	})

	again, err := client.CreateTopic(ctx, &input)
	if err != nil {
		t.Fatal(err)
	}

	if aws.ToString(again.TopicArn) != aws.ToString(first.TopicArn) {
		t.Errorf("TopicArn = %s, want %s", aws.ToString(again.TopicArn), aws.ToString(first.TopicArn))
	}

	var policy bytes.Buffer

	if err := json.Indent(&policy, []byte(snsTopicAttributes(t, client, first.TopicArn)["Policy"]), "", "  "); err != nil {
		t.Fatal(err)
	}

	// What a call leaves out is not compared, and an attribute the topic was not
	// given has its default.
	for name, attributes := range map[string]map[string]string{
		"nothing named":                     nil,
		"defaults spelled out":              {"FifoTopic": "false", "TracingConfig": "PassThrough", "SignatureVersion": "1", "MaximumMessageSize": "262144"},
		"the policy laid out in other ways": {"Policy": policy.String()},
	} {
		out, err := client.CreateTopic(ctx, &sns.CreateTopicInput{Name: input.Name, Attributes: attributes})
		if err != nil {
			t.Errorf("CreateTopic with %s: %v", name, err)
		} else if aws.ToString(out.TopicArn) != aws.ToString(first.TopicArn) {
			t.Errorf("CreateTopic with %s = %s, want %s", name, aws.ToString(out.TopicArn), aws.ToString(first.TopicArn))
		}
	}

	attributes := input
	attributes.Attributes = map[string]string{"DisplayName": "Invoices"}

	tags := input
	tags.Tags = []snstypes.Tag{{Key: aws.String("team"), Value: aws.String("search")}}

	refusals := map[string]snsError{}

	for name, different := range map[string]sns.CreateTopicInput{"other attributes": attributes, "other tags": tags} {
		_, err := client.CreateTopic(ctx, &different)
		refusals[name] = snsErrorOf(t, err)
	}

	for name, topic := range map[string]string{"a name with a space": "not valid", "a name too long": strings.Repeat("n", 257)} {
		_, err := client.CreateTopic(ctx, &sns.CreateTopicInput{Name: aws.String(topic)})
		refusals[name] = snsErrorOf(t, err)
	}

	golden.New(t).Assert(t.Name(), refusals)
}
