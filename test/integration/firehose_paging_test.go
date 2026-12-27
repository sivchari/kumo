//go:build integration

package integration

import (
	"context"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/firehose"
	"github.com/aws/aws-sdk-go-v2/service/firehose/types"
	"github.com/sivchari/golden"
)

// A caller may delete the stream it listed last before asking for the next page.
func TestFirehose_ListDeliveryStreamsAfterDeletedName(t *testing.T) {
	client := createFirehoseClient(t)
	prefix := uniqueName("paging") + "-"

	for _, suffix := range []string{"c", "a", "b"} {
		name := aws.String(prefix + suffix)

		if _, err := client.CreateDeliveryStream(t.Context(), &firehose.CreateDeliveryStreamInput{
			DeliveryStreamName: name,
		}); err != nil {
			t.Fatal(err)
		}

		t.Cleanup(func() {
			_, _ = client.DeleteDeliveryStream(context.Background(), &firehose.DeleteDeliveryStreamInput{
				DeliveryStreamName: name,
			})
		})
	}

	if _, err := client.DeleteDeliveryStream(t.Context(), &firehose.DeleteDeliveryStreamInput{
		DeliveryStreamName: aws.String(prefix + "b"),
	}); err != nil {
		t.Fatal(err)
	}

	page, err := client.ListDeliveryStreams(t.Context(), &firehose.ListDeliveryStreamsInput{
		ExclusiveStartDeliveryStreamName: aws.String(prefix + "b"),
		Limit:                            aws.Int32(1),
	})
	if err != nil {
		t.Fatal(err)
	}

	names := make([]string, 0, len(page.DeliveryStreamNames))
	for _, name := range page.DeliveryStreamNames {
		names = append(names, strings.TrimPrefix(name, prefix))
	}

	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name()+"_names", names)

	_, err = client.ListDeliveryStreams(t.Context(), &firehose.ListDeliveryStreamsInput{Limit: aws.Int32(10001)})
	golden.New(t).Assert(t.Name()+"_limit", pageSizeRefusalOf(t, err))
}

func TestFirehose_ListTagsAfterRemovedKey(t *testing.T) {
	client := createFirehoseClient(t)
	name := aws.String(uniqueName("paging-tags"))

	if _, err := client.CreateDeliveryStream(t.Context(), &firehose.CreateDeliveryStreamInput{
		DeliveryStreamName: name,
		Tags: []types.Tag{
			{Key: aws.String("c"), Value: aws.String("3")},
			{Key: aws.String("a"), Value: aws.String("1")},
			{Key: aws.String("b"), Value: aws.String("2")},
		},
	}); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteDeliveryStream(context.Background(), &firehose.DeleteDeliveryStreamInput{
			DeliveryStreamName: name,
		})
	})

	if _, err := client.UntagDeliveryStream(t.Context(), &firehose.UntagDeliveryStreamInput{
		DeliveryStreamName: name,
		TagKeys:            []string{"b"},
	}); err != nil {
		t.Fatal(err)
	}

	page, err := client.ListTagsForDeliveryStream(t.Context(), &firehose.ListTagsForDeliveryStreamInput{
		DeliveryStreamName:   name,
		ExclusiveStartTagKey: aws.String("b"),
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata"), golden.WithIgnoreOrder(false)).Assert(t.Name(), page)
}
