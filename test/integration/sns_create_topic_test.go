//go:build integration

package integration

import (
	"context"
	"errors"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sns"
	snstypes "github.com/aws/aws-sdk-go-v2/service/sns/types"
	"github.com/aws/smithy-go"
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

	attributes := input
	attributes.Attributes = map[string]string{"DisplayName": "Invoices"}

	tags := input
	tags.Tags = []snstypes.Tag{{Key: aws.String("team"), Value: aws.String("search")}}

	for name, different := range map[string]sns.CreateTopicInput{"attributes": attributes, "tags": tags} {
		_, err := client.CreateTopic(ctx, &different)

		var apiErr smithy.APIError
		if !errors.As(err, &apiErr) || apiErr.ErrorCode() != "InvalidParameter" {
			t.Errorf("CreateTopic with other %s = %v, want InvalidParameter", name, err)
		}
	}
}
