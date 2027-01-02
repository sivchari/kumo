//go:build integration

package integration

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/kinesis"
	"github.com/aws/aws-sdk-go-v2/service/kinesis/types"
	"github.com/sivchari/golden"
)

// kinesisSubscription reads the events of a subscription.
type kinesisSubscription struct {
	t      *testing.T
	stream *kinesis.SubscribeToShardEventStream
	// continuation is where the latest event left off.
	continuation string
	children     []string
}

// read returns the records of the events up to the one that brings their number
// to count, or up to the end of the subscription.
func (s *kinesisSubscription) read(count int) []string {
	s.t.Helper()

	var data []string

	for event := range s.stream.Events() {
		member, ok := event.(*types.SubscribeToShardEventStreamMemberSubscribeToShardEvent)
		if !ok {
			s.t.Fatalf("got a %T", event)
		}

		data = append(data, kinesisData(member.Value.Records)...)
		s.continuation = aws.ToString(member.Value.ContinuationSequenceNumber)

		for _, child := range member.Value.ChildShards {
			s.children = append(s.children, aws.ToString(child.ShardId))
		}

		if len(data) >= count {
			return data
		}
	}

	return data
}

// A subscriber gets the records of a shard as they arrive, and its child shards
// when the shard is split.
func TestKinesis_SubscribeToShard(t *testing.T) {
	client := newKinesisClient(t)
	name := "test-subscribe-stream"
	createKinesisStream(t, client, name, 1)
	streamARN := kinesisARN(t, client, name)
	consumerARN := registerKinesisConsumer(t, client, streamARN, "subscriber")

	t.Cleanup(func() {
		_, _ = client.DeregisterStreamConsumer(context.Background(), &kinesis.DeregisterStreamConsumerInput{ConsumerARN: consumerARN})
	})

	// A subscription that delivers nothing would otherwise be waited for.
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()

	const shard = "shardId-000000000000"

	putKinesisAt(t, client, name, "one", "0")

	subscribe := func() (*kinesis.SubscribeToShardOutput, error) {
		return client.SubscribeToShard(ctx, &kinesis.SubscribeToShardInput{
			ConsumerARN:      consumerARN,
			ShardId:          aws.String(shard),
			StartingPosition: &types.StartingPosition{Type: types.ShardIteratorTypeTrimHorizon},
		})
	}

	out, err := subscribe()
	if err != nil {
		t.Fatalf("SubscribeToShard: %v", err)
	}

	subscription := &kinesisSubscription{t: t, stream: out.GetStream()}

	defer func() { _ = subscription.stream.Close() }()

	first := subscription.read(1)

	putKinesisAt(t, client, name, "two", "0")

	second := subscription.read(1)

	// The continuation sequence number is where a consumer goes on from.
	iterator := kinesisIterator(t, client, &kinesis.GetShardIteratorInput{
		StreamName:             aws.String(name),
		ShardId:                aws.String(shard),
		ShardIteratorType:      types.ShardIteratorTypeAfterSequenceNumber,
		StartingSequenceNumber: aws.String(subscription.continuation),
	})
	putKinesisAt(t, client, name, "three", "0")

	resumed := kinesisData(getKinesisRecords(t, client, iterator, nil).Records)

	_, err = subscribe()
	expectKinesisError(t, "a second subscription within 5 seconds", err, "ResourceInUseException")

	_, err = client.SplitShard(ctx, &kinesis.SplitShardInput{
		StreamName: aws.String(name), ShardToSplit: aws.String(shard), NewStartingHashKey: aws.String("1000"),
	})
	if err != nil {
		t.Fatalf("SplitShard: %v", err)
	}

	// The events run out once the child shards are named.
	rest := subscription.read(2)

	if err := subscription.stream.Err(); err != nil {
		t.Errorf("subscription failed: %v", err)
	}

	slices.Sort(subscription.children)

	golden.New(t).Assert(t.Name(), map[string]any{
		"first":    first,
		"second":   second,
		"resumed":  resumed,
		"rest":     rest,
		"children": subscription.children,
		// Consumers tell by its absence that the shard has ended.
		"continuationAtShardEnd": subscription.continuation,
	})
}
