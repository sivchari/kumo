//go:build integration

package integration

import (
	"net/http"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudfront"
	cloudfronttypes "github.com/aws/aws-sdk-go-v2/service/cloudfront/types"
)

// The Terraform data sources find a managed policy by name in the list and
// then get it.
func TestCloudFront_ManagedCachePolicyIsListedAndRead(t *testing.T) {
	client := newCloudFrontClient(t)
	ctx := t.Context()

	listed, err := client.ListCachePolicies(ctx, &cloudfront.ListCachePoliciesInput{Type: cloudfronttypes.CachePolicyTypeManaged})
	if err != nil {
		t.Fatalf("ListCachePolicies: %v", err)
	}

	var found *cloudfronttypes.CachePolicySummary

	for _, summary := range listed.CachePolicyList.Items {
		if aws.ToString(summary.CachePolicy.CachePolicyConfig.Name) == "Managed-CachingOptimized" {
			found = &summary
		}
	}

	if found == nil || found.Type != cloudfronttypes.CachePolicyTypeManaged || aws.ToString(found.CachePolicy.Id) != managedCachingOptimizedID {
		t.Fatalf("Managed-CachingOptimized in the managed list: %+v", found)
	}

	got, err := client.GetCachePolicy(ctx, &cloudfront.GetCachePolicyInput{Id: found.CachePolicy.Id})
	if err != nil {
		t.Fatalf("GetCachePolicy: %v", err)
	}

	config := got.CachePolicy.CachePolicyConfig
	if aws.ToInt64(config.DefaultTTL) != 86400 || !aws.ToBool(config.ParametersInCacheKeyAndForwardedToOrigin.EnableAcceptEncodingGzip) {
		t.Errorf("config = %+v", config)
	}

	_, err = client.DeleteCachePolicy(ctx, &cloudfront.DeleteCachePolicyInput{Id: found.CachePolicy.Id, IfMatch: got.ETag})
	assertCloudFrontAPIError(t, err, "IllegalDelete", http.StatusBadRequest)

	_, err = client.UpdateCachePolicy(ctx, &cloudfront.UpdateCachePolicyInput{Id: found.CachePolicy.Id, IfMatch: got.ETag, CachePolicyConfig: config})
	assertCloudFrontAPIError(t, err, "IllegalUpdate", http.StatusBadRequest)
}

func TestCloudFront_ManagedResponseHeadersPolicyIsListedAndRead(t *testing.T) {
	client := newCloudFrontClient(t)
	ctx := t.Context()

	listed, err := client.ListResponseHeadersPolicies(ctx, &cloudfront.ListResponseHeadersPoliciesInput{Type: cloudfronttypes.ResponseHeadersPolicyTypeManaged})
	if err != nil {
		t.Fatalf("ListResponseHeadersPolicies: %v", err)
	}

	var id *string

	for _, summary := range listed.ResponseHeadersPolicyList.Items {
		if aws.ToString(summary.ResponseHeadersPolicy.ResponseHeadersPolicyConfig.Name) == "Managed-SecurityHeadersPolicy" {
			id = summary.ResponseHeadersPolicy.Id
		}
	}

	got, err := client.GetResponseHeadersPolicy(ctx, &cloudfront.GetResponseHeadersPolicyInput{Id: id})
	if err != nil {
		t.Fatalf("GetResponseHeadersPolicy: %v", err)
	}

	security := got.ResponseHeadersPolicy.ResponseHeadersPolicyConfig.SecurityHeadersConfig
	if security == nil || security.FrameOptions.FrameOption != cloudfronttypes.FrameOptionsListSameorigin {
		t.Errorf("security headers = %+v", security)
	}

	_, err = client.DeleteResponseHeadersPolicy(ctx, &cloudfront.DeleteResponseHeadersPolicyInput{Id: id, IfMatch: got.ETag})
	assertCloudFrontAPIError(t, err, "IllegalDelete", http.StatusBadRequest)
}
