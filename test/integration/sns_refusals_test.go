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
