//go:build integration

package integration

import (
	"context"
	"net/http"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudfront"
	cloudfronttypes "github.com/aws/aws-sdk-go-v2/service/cloudfront/types"
)

// deleteDistribution disables the distribution if it is enabled and deletes
// it: CloudFront deletes only disabled distributions.
func deleteDistribution(ctx context.Context, client *cloudfront.Client, id *string) error {
	current, err := client.GetDistributionConfig(ctx, &cloudfront.GetDistributionConfigInput{Id: id})
	if err != nil {
		return err
	}

	etag := current.ETag

	if aws.ToBool(current.DistributionConfig.Enabled) {
		current.DistributionConfig.Enabled = aws.Bool(false)

		updated, err := client.UpdateDistribution(ctx, &cloudfront.UpdateDistributionInput{Id: id, IfMatch: etag, DistributionConfig: current.DistributionConfig})
		if err != nil {
			return err
		}

		etag = updated.ETag
	}

	_, err = client.DeleteDistribution(ctx, &cloudfront.DeleteDistributionInput{Id: id, IfMatch: etag})

	return err
}

// minimalDistributionConfig is the smallest configuration over one custom
// origin, enabled.
func minimalDistributionConfig(t *testing.T, originURL string) *cloudfronttypes.DistributionConfig {
	t.Helper()

	return &cloudfronttypes.DistributionConfig{
		CallerReference: aws.String(uniqueName("test-cf-api")),
		Comment:         aws.String("distribution API"),
		Enabled:         aws.Bool(true),
		Origins:         &cloudfronttypes.Origins{Quantity: aws.Int32(1), Items: []cloudfronttypes.Origin{localOrigin(t, "origin", originURL)}},
		DefaultCacheBehavior: &cloudfronttypes.DefaultCacheBehavior{
			TargetOriginId:       aws.String("origin"),
			ViewerProtocolPolicy: cloudfronttypes.ViewerProtocolPolicyAllowAll,
			CachePolicyId:        aws.String(cachingDisabledID),
		},
	}
}

func createConfiguredDistribution(t *testing.T, client *cloudfront.Client, config *cloudfronttypes.DistributionConfig) *cloudfront.CreateDistributionOutput {
	t.Helper()

	created, err := client.CreateDistribution(t.Context(), &cloudfront.CreateDistributionInput{DistributionConfig: config})
	if err != nil {
		t.Fatalf("CreateDistribution: %v", err)
	}

	t.Cleanup(func() {
		_ = deleteDistribution(context.Background(), client, created.Distribution.Id)
	})

	return created
}

func TestCloudFront_DeleteDistributionRefusesEnabled(t *testing.T) {
	client := newCloudFrontClient(t)
	ctx := t.Context()
	created := createConfiguredDistribution(t, client, minimalDistributionConfig(t, "http://127.0.0.1:1"))

	_, err := client.DeleteDistribution(ctx, &cloudfront.DeleteDistributionInput{Id: created.Distribution.Id, IfMatch: created.ETag})
	assertCloudFrontAPIError(t, err, "DistributionNotDisabled", http.StatusConflict)

	if err := deleteDistribution(ctx, client, created.Distribution.Id); err != nil {
		t.Fatalf("delete after disabling: %v", err)
	}
}

func TestCloudFront_DistributionIfMatchErrors(t *testing.T) {
	client := newCloudFrontClient(t)
	ctx := t.Context()
	config := minimalDistributionConfig(t, "http://127.0.0.1:1")
	created := createConfiguredDistribution(t, client, config)
	id := created.Distribution.Id

	for ifMatch, want := range map[string]struct {
		code   string
		status int
	}{
		"":      {"InvalidIfMatchVersion", http.StatusBadRequest},
		"stale": {"PreconditionFailed", http.StatusPreconditionFailed},
	} {
		var header *string
		if ifMatch != "" {
			header = aws.String(ifMatch)
		}

		_, err := client.UpdateDistribution(ctx, &cloudfront.UpdateDistributionInput{Id: id, IfMatch: header, DistributionConfig: config})
		assertCloudFrontAPIError(t, err, want.code, want.status)

		_, err = client.DeleteDistribution(ctx, &cloudfront.DeleteDistributionInput{Id: id, IfMatch: header})
		assertCloudFrontAPIError(t, err, want.code, want.status)
	}
}
