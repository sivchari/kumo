//go:build integration

package integration

import (
	"context"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/kinesis"
	"github.com/sivchari/golden"
)

func registerKinesisConsumer(t *testing.T, client *kinesis.Client, streamARN *string, name string) *string {
	t.Helper()

	out, err := client.RegisterStreamConsumer(t.Context(), &kinesis.RegisterStreamConsumerInput{
		StreamARN: streamARN, ConsumerName: aws.String(name),
	})
	if err != nil {
		t.Fatalf("RegisterStreamConsumer: %v", err)
	}

	return out.Consumer.ConsumerARN
}

// Enhanced fan-out consumers are found by their ARN or their name, counted by
// their stream, tagged, and hold it back from being deleted.
func TestKinesis_StreamConsumers(t *testing.T) {
	client := newKinesisClient(t)
	ctx := t.Context()
	name := "test-consumers-stream"
	createKinesisStream(t, client, name, 1)
	streamARN := kinesisARN(t, client, name)

	first := registerKinesisConsumer(t, client, streamARN, "first")
	registerKinesisConsumer(t, client, streamARN, "second")

	_, err := client.RegisterStreamConsumer(ctx, &kinesis.RegisterStreamConsumerInput{StreamARN: streamARN, ConsumerName: aws.String("first")})
	expectKinesisError(t, "RegisterStreamConsumer of a name in use", err, "ResourceInUseException")

	// names lists the consumers, page by page.
	names := func() []string {
		var (
			found []string
			token *string
		)

		// A NextToken that does not advance would page for ever.
		for range 10 {
			input := &kinesis.ListStreamConsumersInput{StreamARN: streamARN, MaxResults: aws.Int32(1), NextToken: token}

			out, err := client.ListStreamConsumers(ctx, input)
			if err != nil {
				t.Fatalf("ListStreamConsumers: %v", err)
			}

			for _, consumer := range out.Consumers {
				found = append(found, aws.ToString(consumer.ConsumerName)+" "+string(consumer.ConsumerStatus))
			}

			if token = out.NextToken; token == nil {
				break
			}
		}

		return found
	}

	listed := names()

	described, err := client.DescribeStreamConsumer(ctx, &kinesis.DescribeStreamConsumerInput{
		StreamARN: streamARN, ConsumerName: aws.String("first"),
	})
	if err != nil {
		t.Fatalf("DescribeStreamConsumer: %v", err)
	}

	description := described.ConsumerDescription
	if aws.ToString(description.ConsumerARN) != aws.ToString(first) || aws.ToString(description.StreamARN) != aws.ToString(streamARN) {
		t.Errorf("described %s of %s", aws.ToString(description.ConsumerARN), aws.ToString(description.StreamARN))
	}

	if _, err := client.TagResource(ctx, &kinesis.TagResourceInput{ResourceARN: first, Tags: map[string]string{"team": "data"}}); err != nil {
		t.Fatalf("TagResource: %v", err)
	}

	tags, err := client.ListTagsForResource(ctx, &kinesis.ListTagsForResourceInput{ResourceARN: first})
	if err != nil {
		t.Fatalf("ListTagsForResource: %v", err)
	}

	count := aws.ToInt32(kinesisSummary(t, client, name).ConsumerCount)

	_, err = client.DeleteStream(ctx, &kinesis.DeleteStreamInput{StreamName: aws.String(name)})
	expectKinesisError(t, "DeleteStream of a stream with consumers", err, "ResourceInUseException")

	if _, err := client.DeregisterStreamConsumer(ctx, &kinesis.DeregisterStreamConsumerInput{ConsumerARN: first}); err != nil {
		t.Fatalf("DeregisterStreamConsumer: %v", err)
	}

	_, err = client.DescribeStreamConsumer(ctx, &kinesis.DescribeStreamConsumerInput{ConsumerARN: first})
	expectKinesisError(t, "DescribeStreamConsumer of a deregistered one", err, "ResourceNotFoundException")

	golden.New(t).Assert(t.Name(), map[string]any{
		"listed":    listed,
		"count":     count,
		"tags":      kinesisTags(tags.Tags),
		"remaining": names(),
	})

	_, err = client.DeleteStream(ctx, &kinesis.DeleteStreamInput{StreamName: aws.String(name), EnforceConsumerDeletion: aws.Bool(true)})
	if err != nil {
		t.Errorf("DeleteStream with EnforceConsumerDeletion: %v", err)
	}
}

// A resource policy is read back as it was put, on a stream and on a consumer.
func TestKinesis_ResourcePolicy(t *testing.T) {
	client := newKinesisClient(t)
	ctx := t.Context()
	name := "test-policy-stream"
	createKinesisStream(t, client, name, 1)
	streamARN := kinesisARN(t, client, name)
	consumerARN := registerKinesisConsumer(t, client, streamARN, "reader")

	t.Cleanup(func() {
		_, _ = client.DeregisterStreamConsumer(context.Background(), &kinesis.DeregisterStreamConsumerInput{ConsumerARN: consumerARN})
	})

	for _, arn := range []*string{streamARN, consumerARN} {
		policy := `{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Principal":{"AWS":"111122223333"},` +
			`"Action":"kinesis:GetRecords","Resource":"` + aws.ToString(arn) + `"}]}`

		get := func() (string, error) {
			out, err := client.GetResourcePolicy(ctx, &kinesis.GetResourcePolicyInput{ResourceARN: arn})
			if err != nil {
				return "", err
			}

			return aws.ToString(out.Policy), nil
		}
		put := func(policy string) error {
			_, err := client.PutResourcePolicy(ctx, &kinesis.PutResourcePolicyInput{ResourceARN: arn, Policy: aws.String(policy)})

			return err
		}

		_, err := get()
		expectKinesisError(t, "GetResourcePolicy without one", err, "ResourceNotFoundException")
		expectKinesisError(t, "PutResourcePolicy of no policy", put("{"), "InvalidArgumentException")

		if err := put(policy); err != nil {
			t.Fatalf("PutResourcePolicy: %v", err)
		}

		if got, err := get(); err != nil || got != policy {
			t.Errorf("GetResourcePolicy: %q, %v; want %q", got, err, policy)
		}

		if _, err := client.DeleteResourcePolicy(ctx, &kinesis.DeleteResourcePolicyInput{ResourceARN: arn}); err != nil {
			t.Fatalf("DeleteResourcePolicy: %v", err)
		}

		_, err = get()
		expectKinesisError(t, "GetResourcePolicy of a deleted one", err, "ResourceNotFoundException")
	}
}
