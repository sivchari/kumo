//go:build integration

package integration

import (
	"net/http"
	"slices"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudfront"
	cloudfronttypes "github.com/aws/aws-sdk-go-v2/service/cloudfront/types"
)

// settingsDistributionConfig sets fields that kumo does not act on.
func settingsDistributionConfig(t *testing.T) *cloudfronttypes.DistributionConfig {
	t.Helper()

	config := minimalDistributionConfig(t, "http://127.0.0.1:1")
	config.WebACLId = aws.String("arn:aws:wafv2:us-east-1:123456789012:global/webacl/acl/1")
	config.Restrictions = &cloudfronttypes.Restrictions{GeoRestriction: &cloudfronttypes.GeoRestriction{
		RestrictionType: cloudfronttypes.GeoRestrictionTypeWhitelist,
		Quantity:        aws.Int32(1),
		Items:           []string{"JP"},
	}}
	config.Origins.Items[0].CustomHeaders = &cloudfronttypes.CustomHeaders{
		Quantity: aws.Int32(1),
		Items:    []cloudfronttypes.OriginCustomHeader{{HeaderName: aws.String("X-Origin-Secret"), HeaderValue: aws.String("s3cr3t <&>")}},
	}
	config.DefaultCacheBehavior.LambdaFunctionAssociations = &cloudfronttypes.LambdaFunctionAssociations{
		Quantity: aws.Int32(1),
		Items: []cloudfronttypes.LambdaFunctionAssociation{{
			EventType:         cloudfronttypes.EventTypeViewerRequest,
			LambdaFunctionARN: aws.String("arn:aws:lambda:us-east-1:123456789012:function:rewrite:1"),
		}},
	}

	return config
}

func assertSettingsKept(t *testing.T, restrictions *cloudfronttypes.Restrictions, webACL *string, origins *cloudfronttypes.Origins, behavior *cloudfronttypes.DefaultCacheBehavior) {
	t.Helper()

	if restrictions == nil || restrictions.GeoRestriction == nil || !slices.Equal(restrictions.GeoRestriction.Items, []string{"JP"}) {
		t.Errorf("Restrictions = %+v, want a whitelist of JP", restrictions)
	}

	if aws.ToString(webACL) == "" {
		t.Error("WebACLId was dropped")
	}

	headers := origins.Items[0].CustomHeaders
	if headers == nil || len(headers.Items) != 1 || aws.ToString(headers.Items[0].HeaderValue) != "s3cr3t <&>" {
		t.Errorf("CustomHeaders = %+v, want the one header", headers)
	}

	functions := behavior.LambdaFunctionAssociations
	if functions == nil || len(functions.Items) != 1 || functions.Items[0].EventType != cloudfronttypes.EventTypeViewerRequest {
		t.Errorf("LambdaFunctionAssociations = %+v, want the one association", functions)
	}
}

// The Terraform provider reads these back, so dropping one is a diff in every
// plan.
func TestCloudFront_DistributionKeepsSettingsItDoesNotActOn(t *testing.T) {
	client := newCloudFrontClient(t)
	created := createConfiguredDistribution(t, client, settingsDistributionConfig(t))

	got, err := client.GetDistribution(t.Context(), &cloudfront.GetDistributionInput{Id: created.Distribution.Id})
	if err != nil {
		t.Fatalf("GetDistribution: %v", err)
	}

	config := got.Distribution.DistributionConfig
	assertSettingsKept(t, config.Restrictions, config.WebACLId, config.Origins, config.DefaultCacheBehavior)
}

func TestCloudFront_ListDistributionsSummarizesSettings(t *testing.T) {
	client := newCloudFrontClient(t)
	config := settingsDistributionConfig(t)
	alias := uniqueName("cdn") + ".example.com"
	config.Aliases = &cloudfronttypes.Aliases{Quantity: aws.Int32(1), Items: []string{alias}}
	config.ViewerCertificate = &cloudfronttypes.ViewerCertificate{
		ACMCertificateArn: aws.String("arn:aws:acm:us-east-1:123456789012:certificate/1"),
		SSLSupportMethod:  cloudfronttypes.SSLSupportMethodSniOnly,
	}
	created := createConfiguredDistribution(t, client, config)

	paginator := cloudfront.NewListDistributionsPaginator(client, &cloudfront.ListDistributionsInput{})
	for paginator.HasMorePages() {
		page, err := paginator.NextPage(t.Context())
		if err != nil {
			t.Fatalf("ListDistributions: %v", err)
		}

		for _, summary := range page.DistributionList.Items {
			if aws.ToString(summary.Id) != aws.ToString(created.Distribution.Id) {
				continue
			}

			assertSettingsKept(t, summary.Restrictions, summary.WebACLId, summary.Origins, summary.DefaultCacheBehavior)

			if origin := summary.Origins.Items[0]; origin.CustomOriginConfig == nil || aws.ToInt32(origin.CustomOriginConfig.HTTPPort) == 0 {
				t.Errorf("CustomOriginConfig = %+v", origin.CustomOriginConfig)
			}

			if !slices.Equal(summary.Aliases.Items, []string{alias}) {
				t.Errorf("Aliases = %v, want %s", summary.Aliases.Items, alias)
			}

			if aws.ToString(summary.ViewerCertificate.ACMCertificateArn) == "" {
				t.Errorf("ViewerCertificate = %+v, want the ACM certificate", summary.ViewerCertificate)
			}

			return
		}
	}

	t.Fatal("the distribution is not listed")
}

func TestCloudFront_ListDistributionsRejectsBadMaxItems(t *testing.T) {
	client := newCloudFrontClient(t)

	_, err := client.ListDistributions(t.Context(), &cloudfront.ListDistributionsInput{MaxItems: aws.Int32(0)})
	assertCloudFrontAPIError(t, err, "InvalidArgument", http.StatusBadRequest)
}
