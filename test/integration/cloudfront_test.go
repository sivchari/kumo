//go:build integration

package integration

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	awshttp "github.com/aws/aws-sdk-go-v2/aws/transport/http"
	"github.com/aws/aws-sdk-go-v2/service/cloudfront"
	"github.com/aws/aws-sdk-go-v2/service/cloudfront/types"
	"github.com/sivchari/golden"
)

func newCloudFrontClient(t *testing.T) *cloudfront.Client {
	t.Helper()

	return cloudfront.NewFromConfig(awsConfig(t), func(o *cloudfront.Options) {
		o.BaseEndpoint = aws.String(testEndpoint())
	})
}

// assertHTTPStatus checks the status of a rejected request, for errors whose
// code kumo does not yet report the way CloudFront does.
func assertHTTPStatus(t *testing.T, err error, want int) {
	t.Helper()

	var respErr *awshttp.ResponseError
	if !errors.As(err, &respErr) || respErr.HTTPStatusCode() != want {
		t.Errorf("err = %v, want HTTP %d", err, want)
	}
}

// createSigningKeys creates a public key and a key group holding it, and
// deletes both on cleanup.
func createSigningKeys(t *testing.T, client *cloudfront.Client, publicKeyPEM string) (*cloudfront.CreatePublicKeyOutput, *cloudfront.CreateKeyGroupOutput) {
	t.Helper()

	key, err := client.CreatePublicKey(t.Context(), &cloudfront.CreatePublicKeyInput{PublicKeyConfig: &types.PublicKeyConfig{
		CallerReference: aws.String(uniqueName("test-cf-key-ref")),
		Name:            aws.String(uniqueName("test-cf-key")),
		EncodedKey:      aws.String(publicKeyPEM),
		Comment:         aws.String("signing key"),
	}})
	if err != nil {
		t.Fatalf("CreatePublicKey: %v", err)
	}

	t.Cleanup(func() {
		_, _ = client.DeletePublicKey(context.Background(), &cloudfront.DeletePublicKeyInput{Id: key.PublicKey.Id, IfMatch: key.ETag})
	})

	group, err := client.CreateKeyGroup(t.Context(), &cloudfront.CreateKeyGroupInput{KeyGroupConfig: &types.KeyGroupConfig{
		Name:    aws.String(uniqueName("test-cf-key-group")),
		Items:   []string{aws.ToString(key.PublicKey.Id)},
		Comment: aws.String("signing key group"),
	}})
	if err != nil {
		t.Fatalf("CreateKeyGroup: %v", err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteKeyGroup(context.Background(), &cloudfront.DeleteKeyGroupInput{Id: group.KeyGroup.Id, IfMatch: group.ETag})
	})

	return key, group
}

// lifecycleDistributionConfig sets every distribution and origin setting that
// kumo stores, mostly to values other than its defaults.
func lifecycleDistributionConfig(ref, oacID, keyGroupID string) *types.DistributionConfig {
	web := customOrigin("web", "web.example.com")
	web.OriginPath = aws.String("/v1")
	web.ConnectionAttempts = aws.Int32(2)
	web.ConnectionTimeout = aws.Int32(7)
	web.CustomOriginConfig = &types.CustomOriginConfig{
		HTTPPort:               aws.Int32(8080),
		HTTPSPort:              aws.Int32(8443),
		OriginProtocolPolicy:   types.OriginProtocolPolicyHttpsOnly,
		OriginSslProtocols:     &types.OriginSslProtocols{Quantity: aws.Int32(1), Items: []types.SslProtocol{types.SslProtocolTLSv12}},
		OriginReadTimeout:      aws.Int32(45),
		OriginKeepaliveTimeout: aws.Int32(10),
	}

	assets := types.Origin{
		Id:                    aws.String("assets"),
		DomainName:            aws.String("assets.s3.us-east-1.amazonaws.com"),
		S3OriginConfig:        &types.S3OriginConfig{OriginAccessIdentity: aws.String("")},
		OriginAccessControlId: aws.String(oacID),
	}

	// Not the default GET and HEAD, which kumo also answers for a lost list.
	cached := []types.Method{types.MethodGet, types.MethodHead, types.MethodOptions}

	return &types.DistributionConfig{
		CallerReference:   aws.String(ref),
		Comment:           aws.String("lifecycle"),
		Enabled:           aws.Bool(true),
		Aliases:           &types.Aliases{Quantity: aws.Int32(1), Items: []string{"www.example.com"}},
		DefaultRootObject: aws.String("index.html"),
		HttpVersion:       types.HttpVersionHttp2and3,
		IsIPV6Enabled:     aws.Bool(true),
		ViewerCertificate: &types.ViewerCertificate{
			ACMCertificateArn:      aws.String("arn:aws:acm:us-east-1:000000000000:certificate/lifecycle"),
			SSLSupportMethod:       types.SSLSupportMethodSniOnly,
			MinimumProtocolVersion: types.MinimumProtocolVersionTLSv122021,
		},
		Origins: &types.Origins{Quantity: aws.Int32(2), Items: []types.Origin{web, assets}},
		DefaultCacheBehavior: &types.DefaultCacheBehavior{
			TargetOriginId:         aws.String("web"),
			ViewerProtocolPolicy:   types.ViewerProtocolPolicyRedirectToHttps,
			AllowedMethods:         &types.AllowedMethods{Quantity: aws.Int32(3), Items: []types.Method{types.MethodGet, types.MethodHead, types.MethodOptions}, CachedMethods: &types.CachedMethods{Quantity: aws.Int32(3), Items: cached}},
			Compress:               aws.Bool(true),
			SmoothStreaming:        aws.Bool(true),
			FieldLevelEncryptionId: aws.String("lifecycle-fle"),
			RealtimeLogConfigArn:   aws.String("arn:aws:cloudfront::000000000000:realtime-log-config/lifecycle"),
			TrustedKeyGroups:       &types.TrustedKeyGroups{Enabled: aws.Bool(true), Quantity: aws.Int32(1), Items: []string{keyGroupID}},
			CachePolicyId:          aws.String(cachingDisabledID),
		},
		// The second entry only sets a TTL, without a page or response code.
		CustomErrorResponses: &types.CustomErrorResponses{Quantity: aws.Int32(2), Items: []types.CustomErrorResponse{{
			ErrorCode:          aws.Int32(404),
			ResponseCode:       aws.String("404"),
			ResponsePagePath:   aws.String("/errors/404.html"),
			ErrorCachingMinTTL: aws.Int64(30),
		}, {
			ErrorCode:          aws.Int32(503),
			ErrorCachingMinTTL: aws.Int64(5),
		}}},
	}
}

// TestCloudFront_DistributionLifecycle — a distribution reads back as it was
// configured, changes only with its current ETag, and is gone once deleted.
func TestCloudFront_DistributionLifecycle(t *testing.T) {
	t.Parallel()

	client := newCloudFrontClient(t)
	ctx := t.Context()
	ref := uniqueName("test-cf-lifecycle")

	_, publicKeyPEM := generateTestKeyPair(t)
	_, group := createSigningKeys(t, client, publicKeyPEM)
	oac := createOAC(t, client, oacConfig(uniqueName("test-cf-lifecycle-oac"), types.OriginAccessControlOriginTypesS3, types.OriginAccessControlSigningBehaviorsAlways))

	config := lifecycleDistributionConfig(ref, aws.ToString(oac.OriginAccessControl.Id), aws.ToString(group.KeyGroup.Id))

	created, err := client.CreateDistribution(ctx, &cloudfront.CreateDistributionInput{DistributionConfig: config})
	if err != nil {
		t.Fatalf("CreateDistribution: %v", err)
	}

	id := created.Distribution.Id

	t.Cleanup(func() { _ = deletePagingDistribution(context.Background(), client, aws.ToString(id)) })

	if aws.ToString(created.Location) != "/2020-05-31/distribution/"+aws.ToString(id) || aws.ToString(created.ETag) == "" {
		t.Errorf("Location = %q, ETag = %q", aws.ToString(created.Location), aws.ToString(created.ETag))
	}

	got, err := client.GetDistribution(ctx, &cloudfront.GetDistributionInput{Id: id})
	if err != nil {
		t.Fatalf("GetDistribution: %v", err)
	}

	assertLifecycleDistribution(t, got, created, ref, aws.ToString(oac.OriginAccessControl.Id), aws.ToString(group.KeyGroup.Id))

	_, err = client.CreateDistribution(ctx, &cloudfront.CreateDistributionInput{DistributionConfig: config})
	assertCloudFrontAPIError(t, err, "DistributionAlreadyExists", http.StatusConflict)

	listed := findDistribution(t, client, aws.ToString(id))
	if listed == nil {
		t.Fatal("the distribution is not listed")
	}

	if aws.ToString(listed.ARN) != aws.ToString(created.Distribution.ARN) || aws.ToString(listed.DomainName) != aws.ToString(created.Distribution.DomainName) ||
		aws.ToString(listed.Status) != "Deployed" || aws.ToString(listed.Comment) != "lifecycle" || !aws.ToBool(listed.Enabled) ||
		listed.Aliases == nil || aws.ToInt32(listed.Aliases.Quantity) != 1 || listed.Origins == nil || aws.ToInt32(listed.Origins.Quantity) != 2 ||
		listed.ViewerCertificate == nil || listed.ViewerCertificate.MinimumProtocolVersion != types.MinimumProtocolVersionTLSv122021 ||
		listed.Restrictions == nil || listed.Restrictions.GeoRestriction == nil ||
		listed.CustomErrorResponses == nil || aws.ToInt32(listed.CustomErrorResponses.Quantity) != 2 {
		t.Errorf("summary = %+v", listed)
	}

	current, err := client.GetDistributionConfig(ctx, &cloudfront.GetDistributionConfigInput{Id: id})
	if err != nil {
		t.Fatalf("GetDistributionConfig: %v", err)
	}

	if aws.ToString(current.ETag) != aws.ToString(got.ETag) {
		t.Errorf("config ETag %q != get ETag %q", aws.ToString(current.ETag), aws.ToString(got.ETag))
	}

	changed := current.DistributionConfig
	changed.Comment = aws.String("disabled")
	changed.Enabled = aws.Bool(false)

	updated, err := client.UpdateDistribution(ctx, &cloudfront.UpdateDistributionInput{Id: id, IfMatch: current.ETag, DistributionConfig: changed})
	if err != nil {
		t.Fatalf("UpdateDistribution: %v", err)
	}

	if aws.ToString(updated.ETag) == aws.ToString(current.ETag) {
		t.Error("update must issue a new ETag")
	}

	changed.Comment = aws.String("stale")

	_, err = client.UpdateDistribution(ctx, &cloudfront.UpdateDistributionInput{Id: id, IfMatch: current.ETag, DistributionConfig: changed})
	assertHTTPStatus(t, err, http.StatusPreconditionFailed)

	_, err = client.DeleteDistribution(ctx, &cloudfront.DeleteDistributionInput{Id: id, IfMatch: current.ETag})
	assertHTTPStatus(t, err, http.StatusPreconditionFailed)

	after, err := client.GetDistributionConfig(ctx, &cloudfront.GetDistributionConfigInput{Id: id})
	if err != nil {
		t.Fatalf("GetDistributionConfig after update: %v", err)
	}

	if aws.ToString(after.DistributionConfig.Comment) != "disabled" || aws.ToBool(after.DistributionConfig.Enabled) || aws.ToString(after.ETag) != aws.ToString(updated.ETag) {
		t.Errorf("after update: Comment %q, Enabled %v, ETag %q", aws.ToString(after.DistributionConfig.Comment), aws.ToBool(after.DistributionConfig.Enabled), aws.ToString(after.ETag))
	}

	if _, err := client.DeleteDistribution(ctx, &cloudfront.DeleteDistributionInput{Id: id, IfMatch: updated.ETag}); err != nil {
		t.Fatalf("DeleteDistribution: %v", err)
	}

	_, err = client.GetDistribution(ctx, &cloudfront.GetDistributionInput{Id: id})
	assertCloudFrontAPIError(t, err, "NoSuchDistribution", http.StatusNotFound)

	if resp, _ := callEdgePath(t, http.MethodGet, aws.ToString(id), "/index.html", nil, ""); resp.StatusCode != http.StatusNotFound {
		t.Errorf("edge of a deleted distribution = %d, want 404", resp.StatusCode)
	}
}

// assertLifecycleDistribution compares a read distribution with the golden
// file, after replacing the identifiers that differ between runs.
func assertLifecycleDistribution(t *testing.T, got *cloudfront.GetDistributionOutput, created *cloudfront.CreateDistributionOutput, ref, oacID, keyGroupID string) {
	t.Helper()

	dist := *got.Distribution
	config := dist.DistributionConfig

	if aws.ToString(dist.Id) != aws.ToString(created.Distribution.Id) || aws.ToString(dist.ARN) != aws.ToString(created.Distribution.ARN) ||
		aws.ToString(dist.DomainName) != aws.ToString(created.Distribution.DomainName) || aws.ToString(got.ETag) != aws.ToString(created.ETag) {
		t.Errorf("get differs from create: Id %q ARN %q DomainName %q ETag %q", aws.ToString(dist.Id), aws.ToString(dist.ARN), aws.ToString(dist.DomainName), aws.ToString(got.ETag))
	}

	groups := config.DefaultCacheBehavior.TrustedKeyGroups
	if aws.ToString(config.CallerReference) != ref || aws.ToString(config.Origins.Items[1].OriginAccessControlId) != oacID ||
		groups == nil || !slices.Equal(groups.Items, []string{keyGroupID}) {
		t.Errorf("CallerReference %q, origins %+v, trusted key groups %+v", aws.ToString(config.CallerReference), config.Origins.Items, groups)

		return
	}

	config.CallerReference = aws.String("REF")
	config.Origins.Items[1].OriginAccessControlId = aws.String("OAC")
	groups.Items = []string{"KEY_GROUP"}
	dist.Id, dist.ARN, dist.DomainName, dist.LastModifiedTime = nil, nil, nil, nil
	// kumo does not report which key groups are active.
	dist.ActiveTrustedKeyGroups, dist.ActiveTrustedSigners = nil, nil

	golden.New(t).Assert(t.Name(), dist)
}

// findDistribution returns the listed summary with the id, reading every page.
func findDistribution(t *testing.T, client *cloudfront.Client, id string) *types.DistributionSummary {
	t.Helper()

	var marker *string

	for {
		out, err := client.ListDistributions(t.Context(), &cloudfront.ListDistributionsInput{Marker: marker})
		if err != nil {
			t.Fatalf("ListDistributions: %v", err)
		}

		for _, item := range out.DistributionList.Items {
			if aws.ToString(item.Id) == id {
				return &item
			}
		}

		next := out.DistributionList.NextMarker
		if next == nil {
			return nil
		}

		if aws.ToString(next) == aws.ToString(marker) {
			t.Fatalf("ListDistributions repeats marker %q", aws.ToString(next))
		}

		marker = next
	}
}

func TestCloudFront_Invalidations(t *testing.T) {
	t.Parallel()

	client := newCloudFrontClient(t)
	ctx := t.Context()

	dist, err := client.CreateDistribution(ctx, &cloudfront.CreateDistributionInput{DistributionConfig: cloudFrontTagsTestConfig(uniqueName("test-cf-invalidation"))})
	if err != nil {
		t.Fatalf("CreateDistribution: %v", err)
	}

	id := dist.Distribution.Id

	t.Cleanup(func() { _ = deletePagingDistribution(context.Background(), client, aws.ToString(id)) })

	invalidate := func(distributionID *string, ref string, paths ...string) (*cloudfront.CreateInvalidationOutput, error) {
		return client.CreateInvalidation(ctx, &cloudfront.CreateInvalidationInput{DistributionId: distributionID, InvalidationBatch: &types.InvalidationBatch{
			CallerReference: aws.String(ref),
			Paths:           &types.Paths{Quantity: aws.Int32(int32(len(paths))), Items: paths},
		}})
	}

	_, err = invalidate(aws.String("EDOESNOTEXIST1"), "missing", "/*")
	assertCloudFrontAPIError(t, err, "NoSuchDistribution", http.StatusNotFound)

	first, err := invalidate(id, "first", "/images/*", "/index.html")
	if err != nil {
		t.Fatalf("CreateInvalidation: %v", err)
	}

	if _, err := invalidate(id, "second", "/*"); err != nil {
		t.Fatalf("CreateInvalidation: %v", err)
	}

	if want := "/2020-05-31/distribution/" + aws.ToString(id) + "/invalidation/" + aws.ToString(first.Invalidation.Id); aws.ToString(first.Location) != want {
		t.Errorf("Location = %q, want %q", aws.ToString(first.Location), want)
	}

	got, err := client.GetInvalidation(ctx, &cloudfront.GetInvalidationInput{DistributionId: id, Id: first.Invalidation.Id})
	if err != nil {
		t.Fatalf("GetInvalidation: %v", err)
	}

	golden.New(t, golden.WithIgnoreFields("Id", "CreateTime", "ResultMetadata")).Assert(t.Name(), got)

	_, err = client.GetInvalidation(ctx, &cloudfront.GetInvalidationInput{DistributionId: id, Id: aws.String("IDOESNOTEXIST1")})
	assertCloudFrontAPIError(t, err, "NoSuchInvalidation", http.StatusNotFound)
}

// TestCloudFront_SigningResources — public keys and key groups read back, keep
// their names unique, and cannot be deleted while something refers to them.
func TestCloudFront_SigningResources(t *testing.T) {
	t.Parallel()

	client := newCloudFrontClient(t)
	ctx := t.Context()

	_, publicKeyPEM := generateTestKeyPair(t)
	key, group := createSigningKeys(t, client, publicKeyPEM)
	keyID, groupID := key.PublicKey.Id, group.KeyGroup.Id
	keyConfig, groupConfig := key.PublicKey.PublicKeyConfig, group.KeyGroup.KeyGroupConfig

	gotKey, err := client.GetPublicKey(ctx, &cloudfront.GetPublicKeyInput{Id: keyID})
	if err != nil {
		t.Fatalf("GetPublicKey: %v", err)
	}

	// The names are generated, so only their prefix is known.
	if config := gotKey.PublicKey.PublicKeyConfig; aws.ToString(config.EncodedKey) != publicKeyPEM || !strings.HasPrefix(aws.ToString(config.Name), "test-cf-key-") ||
		aws.ToString(config.Comment) != "signing key" || aws.ToString(gotKey.ETag) == "" || aws.ToString(gotKey.ETag) != aws.ToString(key.ETag) {
		t.Errorf("GetPublicKey = %+v, ETag %q", config, aws.ToString(gotKey.ETag))
	}

	gotGroup, err := client.GetKeyGroup(ctx, &cloudfront.GetKeyGroupInput{Id: groupID})
	if err != nil {
		t.Fatalf("GetKeyGroup: %v", err)
	}

	if config := gotGroup.KeyGroup.KeyGroupConfig; !slices.Equal(config.Items, []string{aws.ToString(keyID)}) || !strings.HasPrefix(aws.ToString(config.Name), "test-cf-key-group-") ||
		aws.ToString(config.Comment) != "signing key group" || aws.ToString(gotGroup.ETag) == "" || aws.ToString(gotGroup.ETag) != aws.ToString(group.ETag) {
		t.Errorf("GetKeyGroup = %+v, ETag %q", config, aws.ToString(gotGroup.ETag))
	}

	assertSigningResourcesListed(t, client, aws.ToString(keyID), aws.ToString(keyConfig.Name), aws.ToString(groupID))

	_, err = client.CreatePublicKey(ctx, &cloudfront.CreatePublicKeyInput{PublicKeyConfig: keyConfig})
	assertCloudFrontAPIError(t, err, "PublicKeyAlreadyExists", http.StatusConflict)

	_, err = client.CreateKeyGroup(ctx, &cloudfront.CreateKeyGroupInput{KeyGroupConfig: groupConfig})
	assertCloudFrontAPIError(t, err, "KeyGroupAlreadyExists", http.StatusConflict)

	if _, err := client.CreateKeyGroup(ctx, &cloudfront.CreateKeyGroupInput{KeyGroupConfig: &types.KeyGroupConfig{Name: aws.String(uniqueName("test-cf-key-group-unknown")), Items: []string{"KDOESNOTEXIST1"}}}); err == nil {
		t.Error("a key group naming an unknown public key was created")
	}

	_, err = client.DeletePublicKey(ctx, &cloudfront.DeletePublicKeyInput{Id: keyID, IfMatch: key.ETag})
	assertCloudFrontAPIError(t, err, "PublicKeyInUse", http.StatusConflict)

	// A distribution that trusts the group pins it, from any behavior.
	config := cloudFrontTagsTestConfig(uniqueName("test-cf-key-group-ref"))
	behavior := legacyCacheBehavior("/private/*", aws.ToString(config.Origins.Items[0].Id))
	behavior.TrustedKeyGroups = &types.TrustedKeyGroups{Enabled: aws.Bool(true), Quantity: aws.Int32(1), Items: []string{aws.ToString(groupID)}}
	config.CacheBehaviors = &types.CacheBehaviors{Quantity: aws.Int32(1), Items: []types.CacheBehavior{behavior}}

	dist, err := client.CreateDistribution(ctx, &cloudfront.CreateDistributionInput{DistributionConfig: config})
	if err != nil {
		t.Fatalf("CreateDistribution: %v", err)
	}

	t.Cleanup(func() { _ = deletePagingDistribution(context.Background(), client, aws.ToString(dist.Distribution.Id)) })

	_, err = client.DeleteKeyGroup(ctx, &cloudfront.DeleteKeyGroupInput{Id: groupID, IfMatch: group.ETag})
	assertCloudFrontAPIError(t, err, "ResourceInUse", http.StatusConflict)

	if _, err := client.DeleteDistribution(ctx, &cloudfront.DeleteDistributionInput{Id: dist.Distribution.Id, IfMatch: dist.ETag}); err != nil {
		t.Fatalf("DeleteDistribution: %v", err)
	}

	if _, err := client.DeleteKeyGroup(ctx, &cloudfront.DeleteKeyGroupInput{Id: groupID, IfMatch: group.ETag}); err != nil {
		t.Fatalf("DeleteKeyGroup: %v", err)
	}

	if _, err := client.DeletePublicKey(ctx, &cloudfront.DeletePublicKeyInput{Id: keyID, IfMatch: key.ETag}); err != nil {
		t.Fatalf("DeletePublicKey: %v", err)
	}

	_, err = client.GetKeyGroup(ctx, &cloudfront.GetKeyGroupInput{Id: groupID})
	assertCloudFrontAPIError(t, err, "NoSuchResource", http.StatusNotFound)

	_, err = client.GetPublicKey(ctx, &cloudfront.GetPublicKeyInput{Id: keyID})
	assertCloudFrontAPIError(t, err, "NoSuchPublicKey", http.StatusNotFound)
}

// assertSigningResourcesListed checks the listed public key and key group.
// Other tests create both too, so only these two are looked at.
func assertSigningResourcesListed(t *testing.T, client *cloudfront.Client, keyID, keyName, groupID string) {
	t.Helper()

	keys, err := client.ListPublicKeys(t.Context(), &cloudfront.ListPublicKeysInput{})
	if err != nil {
		t.Fatalf("ListPublicKeys: %v", err)
	}

	if !slices.ContainsFunc(keys.PublicKeyList.Items, func(item types.PublicKeySummary) bool {
		return aws.ToString(item.Id) == keyID && aws.ToString(item.Name) == keyName && aws.ToString(item.EncodedKey) != "" && aws.ToString(item.Comment) == "signing key"
	}) {
		t.Errorf("public key %s is not listed with its fields: %+v", keyID, keys.PublicKeyList.Items)
	}

	groups, err := client.ListKeyGroups(t.Context(), &cloudfront.ListKeyGroupsInput{})
	if err != nil {
		t.Fatalf("ListKeyGroups: %v", err)
	}

	if !slices.ContainsFunc(groups.KeyGroupList.Items, func(item types.KeyGroupSummary) bool {
		return aws.ToString(item.KeyGroup.Id) == groupID && slices.Equal(item.KeyGroup.KeyGroupConfig.Items, []string{keyID})
	}) {
		t.Errorf("key group %s is not listed with its key: %+v", groupID, groups.KeyGroupList.Items)
	}
}

// deletePagingDistribution deletes the distribution if it still exists.
func deletePagingDistribution(ctx context.Context, client *cloudfront.Client, id string) error {
	out, err := client.GetDistribution(ctx, &cloudfront.GetDistributionInput{Id: aws.String(id)})
	if err != nil {
		return err
	}

	_, err = client.DeleteDistribution(ctx, &cloudfront.DeleteDistributionInput{
		Id:      aws.String(id),
		IfMatch: out.ETag,
	})

	return err
}

func TestCloudFront_ListDistributionsPagingAfterDeletion(t *testing.T) {
	client := newCloudFrontClient(t)
	ids := make([]string, 0, 5)

	for i := range 5 {
		out, err := client.CreateDistribution(t.Context(), &cloudfront.CreateDistributionInput{
			DistributionConfig: &types.DistributionConfig{
				CallerReference: aws.String(fmt.Sprintf("test-paging-distribution-%d", i)),
				Comment:         aws.String("paging"),
				Enabled:         aws.Bool(false),
				Origins: &types.Origins{
					Quantity: aws.Int32(1),
					Items: []types.Origin{{
						Id:             aws.String("origin"),
						DomainName:     aws.String("mybucket.s3.amazonaws.com"),
						S3OriginConfig: &types.S3OriginConfig{OriginAccessIdentity: aws.String("")},
					}},
				},
				DefaultCacheBehavior: &types.DefaultCacheBehavior{
					TargetOriginId:       aws.String("origin"),
					ViewerProtocolPolicy: types.ViewerProtocolPolicyAllowAll,
					CachePolicyId:        aws.String("658327ea-f89d-4fab-a63d-7e88639e58f6"),
				},
			},
		})
		if err != nil {
			t.Fatal(err)
		}

		id := aws.ToString(out.Distribution.Id)
		ids = append(ids, id)

		t.Cleanup(func() {
			_ = deletePagingDistribution(context.Background(), client, id)
		})
	}

	outcome := readOnAfterDeletion(t, func(t *testing.T, token *string) ([]string, *string) {
		t.Helper()

		out, err := client.ListDistributions(t.Context(), &cloudfront.ListDistributionsInput{
			MaxItems: aws.Int32(1),
			Marker:   token,
		})
		if err != nil {
			t.Fatal(err)
		}

		if more := out.DistributionList.NextMarker != nil; aws.ToBool(out.DistributionList.IsTruncated) != more {
			t.Errorf("IsTruncated = %v with a next marker: %v", aws.ToBool(out.DistributionList.IsTruncated), more)
		}

		page := make([]string, 0, len(out.DistributionList.Items))
		for _, distribution := range out.DistributionList.Items {
			page = append(page, aws.ToString(distribution.Id))
		}

		return page, out.DistributionList.NextMarker
	}, lastOfPage, ids, func(id string) error {
		return deletePagingDistribution(t.Context(), client, id)
	})

	golden.New(t).Assert(t.Name(), outcome)
}
