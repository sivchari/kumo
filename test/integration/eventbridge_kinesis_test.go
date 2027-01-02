//go:build integration

package integration

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/eventbridge"
	"github.com/aws/aws-sdk-go-v2/service/eventbridge/types"
	"github.com/aws/aws-sdk-go-v2/service/kinesis"
	kinesistypes "github.com/aws/aws-sdk-go-v2/service/kinesis/types"
	"github.com/sivchari/golden"
)

// readKinesisEvents waits for count records of the one shard of the stream.
func readKinesisEvents(t *testing.T, client *kinesis.Client, consumerARN *string, count int) []kinesistypes.Record {
	t.Helper()

	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()

	out, err := client.SubscribeToShard(ctx, &kinesis.SubscribeToShardInput{
		ConsumerARN:      consumerARN,
		ShardId:          aws.String("shardId-000000000000"),
		StartingPosition: &kinesistypes.StartingPosition{Type: kinesistypes.ShardIteratorTypeTrimHorizon},
	})
	if err != nil {
		t.Fatalf("SubscribeToShard: %v", err)
	}

	stream := out.GetStream()

	defer func() { _ = stream.Close() }()

	var records []kinesistypes.Record

	for event := range stream.Events() {
		if member, ok := event.(*kinesistypes.SubscribeToShardEventStreamMemberSubscribeToShardEvent); ok {
			records = append(records, member.Value.Records...)
		}

		if len(records) >= count {
			return records
		}
	}

	t.Fatalf("got %d records, want %d: %v", len(records), count, stream.Err())

	return nil
}

// A rule puts its events on a Kinesis stream, under the partition key that the
// path of the target selects, or else the ID of the event.
func TestEventBridge_KinesisTarget(t *testing.T) {
	events, streams := newEventBridgeClient(t), newKinesisClient(t)
	ctx := t.Context()

	tests := map[string]struct {
		parameters *types.KinesisParameters
		wantKey    func(event map[string]any) any
	}{
		"path": {
			parameters: &types.KinesisParameters{PartitionKeyPath: aws.String("$.detail.order")},
			wantKey:    func(map[string]any) any { return "order-1" },
		},
		"eventID": {
			wantKey: func(event map[string]any) any { return event["id"] },
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			resource := "test-events-kinesis-" + name
			createKinesisStream(t, streams, resource, 1)
			streamARN := kinesisARN(t, streams, resource)
			consumerARN := registerKinesisConsumer(t, streams, streamARN, "reader")

			t.Cleanup(func() {
				_, _ = streams.DeregisterStreamConsumer(context.Background(), &kinesis.DeregisterStreamConsumerInput{ConsumerARN: consumerARN})
			})

			createEventBus(t, events, &eventbridge.CreateEventBusInput{Name: aws.String(resource)})

			if _, err := events.PutRule(ctx, &eventbridge.PutRuleInput{
				Name: aws.String(resource), EventBusName: aws.String(resource),
				EventPattern: aws.String(`{"source":["kumo.test"]}`),
			}); err != nil {
				t.Fatalf("PutRule: %v", err)
			}

			t.Cleanup(func() {
				_, _ = events.RemoveTargets(context.Background(), &eventbridge.RemoveTargetsInput{
					Rule: aws.String(resource), EventBusName: aws.String(resource), Ids: []string{"stream"},
				})
				_, _ = events.DeleteRule(context.Background(), &eventbridge.DeleteRuleInput{
					Name: aws.String(resource), EventBusName: aws.String(resource),
				})
			})

			if _, err := events.PutTargets(ctx, &eventbridge.PutTargetsInput{
				Rule: aws.String(resource), EventBusName: aws.String(resource),
				Targets: []types.Target{{Id: aws.String("stream"), Arn: streamARN, KinesisParameters: tt.parameters}},
			}); err != nil {
				t.Fatalf("PutTargets: %v", err)
			}

			listed, err := events.ListTargetsByRule(ctx, &eventbridge.ListTargetsByRuleInput{
				Rule: aws.String(resource), EventBusName: aws.String(resource),
			})
			if err != nil {
				t.Fatalf("ListTargetsByRule: %v", err)
			}

			golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_targets", listed)

			if _, err := events.PutEvents(ctx, &eventbridge.PutEventsInput{Entries: []types.PutEventsRequestEntry{{
				EventBusName: aws.String(resource), Source: aws.String("kumo.test"),
				DetailType: aws.String("OrderPlaced"), Detail: aws.String(`{"order":"order-1"}`),
			}}}); err != nil {
				t.Fatalf("PutEvents: %v", err)
			}

			record := readKinesisEvents(t, streams, consumerARN, 1)[0]

			var event map[string]any
			if err := json.Unmarshal(record.Data, &event); err != nil {
				t.Fatalf("record %q: %v", record.Data, err)
			}

			if got, want := aws.ToString(record.PartitionKey), tt.wantKey(event); got != want {
				t.Errorf("partition key = %q, want %v", got, want)
			}

			golden.New(t).Assert(t.Name()+"_detail", event["detail"])
		})
	}
}

// A Kinesis target that names a partition key path needs one.
func TestEventBridge_KinesisTargetRefusals(t *testing.T) {
	events := newEventBridgeClient(t)
	name := "test-events-kinesis-refusals"

	createEventBus(t, events, &eventbridge.CreateEventBusInput{Name: aws.String(name)})

	if _, err := events.PutRule(t.Context(), &eventbridge.PutRuleInput{
		Name: aws.String(name), EventBusName: aws.String(name), EventPattern: aws.String(`{"source":["kumo.test"]}`),
	}); err != nil {
		t.Fatalf("PutRule: %v", err)
	}

	t.Cleanup(func() {
		_, _ = events.DeleteRule(context.Background(), &eventbridge.DeleteRuleInput{
			Name: aws.String(name), EventBusName: aws.String(name),
		})
	})

	got := map[string]map[string]string{}

	for label, path := range map[string]string{"empty": "", "notAPath": "detail.order"} {
		_, err := events.PutTargets(t.Context(), &eventbridge.PutTargetsInput{
			Rule: aws.String(name), EventBusName: aws.String(name),
			Targets: []types.Target{{
				Id:                aws.String("stream"),
				Arn:               aws.String(kinesisARNPrefix + name),
				KinesisParameters: &types.KinesisParameters{PartitionKeyPath: aws.String(path)},
			}},
		})
		got[label] = apiErrorOf(t, err)
	}

	golden.New(t).Assert(t.Name(), got)
}
