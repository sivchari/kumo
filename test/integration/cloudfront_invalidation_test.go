//go:build integration

package integration

import (
	"errors"
	"net/http"
	"slices"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudfront"
	cloudfronttypes "github.com/aws/aws-sdk-go-v2/service/cloudfront/types"
)

func TestCloudFront_InvalidationChecks(t *testing.T) {
	client := newCloudFrontClient(t)
	ctx := t.Context()
	created := createConfiguredDistribution(t, client, minimalDistributionConfig(t, "http://127.0.0.1:1"))
	reference := aws.String(uniqueName("batch"))

	invalidate := func(reference *string, quantity int32, paths ...string) (*cloudfront.CreateInvalidationOutput, error) {
		return client.CreateInvalidation(ctx, &cloudfront.CreateInvalidationInput{
			DistributionId:    created.Distribution.Id,
			InvalidationBatch: &cloudfronttypes.InvalidationBatch{CallerReference: reference, Paths: &cloudfronttypes.Paths{Quantity: aws.Int32(quantity), Items: paths}},
		})
	}

	_, err := invalidate(aws.String(uniqueName("batch")), 1, "index.html")
	assertCloudFrontAPIError(t, err, "InvalidArgument", http.StatusBadRequest)

	_, err = invalidate(aws.String(uniqueName("batch")), 2, "/index.html")
	assertCloudFrontAPIError(t, err, "InconsistentQuantities", http.StatusBadRequest)

	first, err := invalidate(reference, 1, "/a")
	if err != nil {
		t.Fatalf("CreateInvalidation: %v", err)
	}

	again, err := invalidate(reference, 1, "/a")
	if err != nil {
		t.Fatalf("resubmitting the batch: %v", err)
	}

	if aws.ToString(again.Invalidation.Id) != aws.ToString(first.Invalidation.Id) {
		t.Errorf("resubmitting the batch made %s, want %s", aws.ToString(again.Invalidation.Id), aws.ToString(first.Invalidation.Id))
	}

	_, err = invalidate(reference, 1, "/b")
	assertCloudFrontAPIError(t, err, "InvalidationBatchAlreadyExists", http.StatusConflict)
}

func TestCloudFront_ListInvalidationsNewestFirst(t *testing.T) {
	client := newCloudFrontClient(t)
	ctx := t.Context()
	created := createConfiguredDistribution(t, client, minimalDistributionConfig(t, "http://127.0.0.1:1"))

	// want is filled from its end, so that it is newest first.
	want := make([]string, 3)

	for i := len(want) - 1; i >= 0; i-- {
		out, err := client.CreateInvalidation(ctx, &cloudfront.CreateInvalidationInput{
			DistributionId: created.Distribution.Id,
			InvalidationBatch: &cloudfronttypes.InvalidationBatch{
				CallerReference: aws.String(uniqueName("list")),
				Paths:           &cloudfronttypes.Paths{Quantity: aws.Int32(1), Items: []string{"/*"}},
			},
		})
		if err != nil {
			t.Fatalf("CreateInvalidation: %v", err)
		}

		want[i] = aws.ToString(out.Invalidation.Id)
	}

	var got []string

	input := &cloudfront.ListInvalidationsInput{DistributionId: created.Distribution.Id, MaxItems: aws.Int32(2)}

	for range want {
		page, err := client.ListInvalidations(ctx, input)
		if err != nil {
			t.Fatalf("ListInvalidations: %v", err)
		}

		for _, item := range page.InvalidationList.Items {
			got = append(got, aws.ToString(item.Id))
		}

		if !aws.ToBool(page.InvalidationList.IsTruncated) {
			break
		}

		input.Marker = page.InvalidationList.NextMarker
	}

	if !slices.Equal(got, want) {
		t.Errorf("invalidations = %v, want %v", got, want)
	}

	_, err := client.ListInvalidations(ctx, &cloudfront.ListInvalidationsInput{DistributionId: aws.String("EMISSING")})

	var missing *cloudfronttypes.NoSuchDistribution
	if !errors.As(err, &missing) {
		t.Errorf("listing a missing distribution: %v, want NoSuchDistribution", err)
	}
}
