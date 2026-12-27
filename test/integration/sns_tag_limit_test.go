//go:build integration

package integration

import (
	"context"
	"strconv"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sns"
	snstypes "github.com/aws/aws-sdk-go-v2/service/sns/types"
)

func snsNumberedTags(n int) []snstypes.Tag {
	tags := make([]snstypes.Tag, 0, n)
	for i := range n {
		tags = append(tags, snstypes.Tag{Key: aws.String("key-" + strconv.Itoa(i)), Value: aws.String("v")})
	}

	return tags
}

func TestSNS_TagLimit(t *testing.T) {
	client := newSNSClient(t)
	ctx := t.Context()

	_, err := client.CreateTopic(ctx, &sns.CreateTopicInput{
		Name: aws.String(uniqueName("test-tag-limit-over")), Tags: snsNumberedTags(51),
	})
	assertAPIErrorCode(t, err, "TagLimitExceeded")

	created, err := client.CreateTopic(ctx, &sns.CreateTopicInput{
		Name: aws.String(uniqueName("test-tag-limit")), Tags: snsNumberedTags(50),
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteTopic(context.Background(), &sns.DeleteTopicInput{TopicArn: created.TopicArn})
	})

	_, err = client.TagResource(ctx, &sns.TagResourceInput{
		ResourceArn: created.TopicArn,
		Tags:        []snstypes.Tag{{Key: aws.String("extra"), Value: aws.String("v")}},
	})
	assertAPIErrorCode(t, err, "TagLimitExceeded")

	tagged, err := client.ListTagsForResource(ctx, &sns.ListTagsForResourceInput{ResourceArn: created.TopicArn})
	if err != nil {
		t.Fatal(err)
	}

	if len(tagged.Tags) != 50 {
		t.Errorf("tags after a refused TagResource = %d, want 50", len(tagged.Tags))
	}
}
