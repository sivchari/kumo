//go:build integration

package integration

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha1" //nolint:gosec // CloudFront uses RSA-SHA1 for legacy signed URL/cookie verification.
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	cfapi "github.com/aws/aws-sdk-go-v2/service/cloudfront"
	"github.com/aws/aws-sdk-go-v2/service/cloudfront/types"
)

// generateTestKeyPair creates a 2048-bit RSA key pair for testing.
func generateTestKeyPair(t *testing.T) (*rsa.PrivateKey, string) {
	t.Helper()

	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}

	pubDER, err := x509.MarshalPKIXPublicKey(&priv.PublicKey)
	if err != nil {
		t.Fatalf("marshal public key: %v", err)
	}

	pubPEM := pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: pubDER})

	return priv, string(pubPEM)
}

// cfBase64 encodes bytes using CloudFront's modified Base64.
func cfBase64(data []byte) string {
	s := base64.StdEncoding.EncodeToString(data)
	s = strings.ReplaceAll(s, "+", "-")
	s = strings.ReplaceAll(s, "=", "_")
	s = strings.ReplaceAll(s, "/", "~")

	return s
}

// signPolicy signs a policy JSON with RSA-SHA1 and returns a
// CloudFront-Base64-encoded signature.
func signPolicy(t *testing.T, priv *rsa.PrivateKey, policy []byte) string {
	t.Helper()

	//nolint:gosec // CloudFront mandates SHA1.
	h := sha1.Sum(policy)

	sig, err := rsa.SignPKCS1v15(rand.Reader, priv, crypto.SHA1, h[:])
	if err != nil {
		t.Fatalf("sign: %v", err)
	}

	return cfBase64(sig)
}

// TestCloudFront_EdgeSignedCookie — a behavior that trusts a key group serves
// only viewers holding cookies signed with one of its keys.
func TestCloudFront_EdgeSignedCookie(t *testing.T) {
	t.Parallel()

	client := newCloudFrontClient(t)
	ctx := t.Context()

	priv, pubPEM := generateTestKeyPair(t)
	key, group := createSigningKeys(t, client, pubPEM)
	pkID, kgID := aws.ToString(key.PublicKey.Id), aws.ToString(group.KeyGroup.Id)

	// A test origin that always returns 200.
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		_, _ = io.WriteString(w, "origin-ok")
	}))
	t.Cleanup(origin.Close)

	// Parse origin host:port for the Distribution config.
	originAddr := strings.TrimPrefix(origin.URL, "http://")
	originHost, originPort := originAddr, 80

	if parts := strings.SplitN(originAddr, ":", 2); len(parts) == 2 {
		originHost = parts[0]
		fmt.Sscanf(parts[1], "%d", &originPort)
	}

	// 4. Create Distribution with TrustedKeyGroups and the test origin.
	distResult, err := client.CreateDistribution(ctx, &cfapi.CreateDistributionInput{
		DistributionConfig: &types.DistributionConfig{
			CallerReference: aws.String("test-edge-signed-cookie-dist"),
			Origins: &types.Origins{
				Quantity: aws.Int32(1),
				Items: []types.Origin{{
					Id:         aws.String("test-origin"),
					DomainName: aws.String(originHost),
					CustomOriginConfig: &types.CustomOriginConfig{
						HTTPPort:             aws.Int32(int32(originPort)),
						HTTPSPort:            aws.Int32(443),
						OriginProtocolPolicy: types.OriginProtocolPolicyHttpOnly,
					},
				}},
			},
			DefaultCacheBehavior: &types.DefaultCacheBehavior{
				TargetOriginId:       aws.String("test-origin"),
				ViewerProtocolPolicy: types.ViewerProtocolPolicyAllowAll,
				TrustedKeyGroups: &types.TrustedKeyGroups{
					Enabled:  aws.Bool(true),
					Quantity: aws.Int32(1),
					Items:    []string{kgID},
				},
				MinTTL:     aws.Int64(0),
				DefaultTTL: aws.Int64(0),
				MaxTTL:     aws.Int64(0),
				ForwardedValues: &types.ForwardedValues{
					QueryString: aws.Bool(false),
					Cookies:     &types.CookiePreference{Forward: types.ItemSelectionNone},
				},
			},
			Comment: aws.String("Signed cookie test"),
			Enabled: aws.Bool(true),
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	distID := *distResult.Distribution.Id

	t.Cleanup(func() {
		_, _ = client.DeleteDistribution(context.Background(), &cfapi.DeleteDistributionInput{
			Id:      distResult.Distribution.Id,
			IfMatch: distResult.ETag,
		})
	})

	edgeURL := fmt.Sprintf("%s/kumo/cdn/%s/test.txt", testEndpoint(), distID)

	t.Run("no_credentials_returns_403", func(t *testing.T) {
		t.Parallel()

		req, err := http.NewRequestWithContext(ctx, http.MethodGet, edgeURL, http.NoBody)
		if err != nil {
			t.Fatal(err)
		}

		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = resp.Body.Close() }()

		if resp.StatusCode != http.StatusForbidden {
			t.Errorf("status = %d, want %d", resp.StatusCode, http.StatusForbidden)
		}
	})

	t.Run("valid_signed_cookie_passes", func(t *testing.T) {
		t.Parallel()

		// Build a custom policy with a far-future expiry.
		policy := []byte(`{"Statement":[{"Resource":"*","Condition":{"DateLessThan":{"AWS:EpochTime":9999999999}}}]}`)
		sig := signPolicy(t, priv, policy)

		req, err := http.NewRequestWithContext(ctx, http.MethodGet, edgeURL, http.NoBody)
		if err != nil {
			t.Fatal(err)
		}

		req.AddCookie(&http.Cookie{Name: "CloudFront-Policy", Value: cfBase64(policy)})
		req.AddCookie(&http.Cookie{Name: "CloudFront-Signature", Value: sig})
		req.AddCookie(&http.Cookie{Name: "CloudFront-Key-Pair-Id", Value: pkID})

		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = resp.Body.Close() }()

		if resp.StatusCode != http.StatusOK {
			body, _ := io.ReadAll(resp.Body)
			t.Errorf("status = %d, want %d; body = %s", resp.StatusCode, http.StatusOK, body)
		}
	})
}

// TestCloudFront_CreatePublicKeyNeedsAKey — a value that is not a PEM public
// key is refused.
func TestCloudFront_CreatePublicKeyNeedsAKey(t *testing.T) {
	t.Parallel()

	_, err := newCloudFrontClient(t).CreatePublicKey(t.Context(), &cfapi.CreatePublicKeyInput{PublicKeyConfig: &types.PublicKeyConfig{
		CallerReference: aws.String(uniqueName("test-cf-not-a-key")),
		Name:            aws.String(uniqueName("test-cf-not-a-key")),
		EncodedKey:      aws.String("x"),
	}})
	assertCloudFrontAPIError(t, err, "InvalidArgument", http.StatusBadRequest)
}

// TestCloudFront_SigningKeyDeletesNeedTheETag — public keys and key groups are
// deleted only with their current ETag.
func TestCloudFront_SigningKeyDeletesNeedTheETag(t *testing.T) {
	t.Parallel()

	client := newCloudFrontClient(t)
	_, pubPEM := generateTestKeyPair(t)
	key, group := createSigningKeys(t, client, pubPEM)

	for ifMatch, want := range map[string]struct {
		code   string
		status int
	}{
		"":      {"InvalidIfMatchVersion", http.StatusBadRequest},
		"STALE": {"PreconditionFailed", http.StatusPreconditionFailed},
	} {
		_, err := client.DeleteKeyGroup(t.Context(), &cfapi.DeleteKeyGroupInput{Id: group.KeyGroup.Id, IfMatch: aws.String(ifMatch)})
		assertCloudFrontAPIError(t, err, want.code, want.status)

		_, err = client.DeletePublicKey(t.Context(), &cfapi.DeletePublicKeyInput{Id: key.PublicKey.Id, IfMatch: aws.String(ifMatch)})
		assertCloudFrontAPIError(t, err, want.code, want.status)
	}
}

// TestCloudFront_SigningKeyListsArePaged — MaxItems and Marker page through the
// public keys and the key groups.
func TestCloudFront_SigningKeyListsArePaged(t *testing.T) {
	t.Parallel()

	client := newCloudFrontClient(t)
	_, pubPEM := generateTestKeyPair(t)

	// Two of each, so that there is a second page.
	createSigningKeys(t, client, pubPEM)
	createSigningKeys(t, client, pubPEM)

	keys, err := client.ListPublicKeys(t.Context(), &cfapi.ListPublicKeysInput{MaxItems: aws.Int32(1)})
	if err != nil {
		t.Fatalf("ListPublicKeys: %v", err)
	}

	nextKeys, err := client.ListPublicKeys(t.Context(), &cfapi.ListPublicKeysInput{MaxItems: aws.Int32(1), Marker: keys.PublicKeyList.NextMarker})
	if err != nil {
		t.Fatalf("ListPublicKeys after the marker: %v", err)
	}

	if first, second := keys.PublicKeyList.Items, nextKeys.PublicKeyList.Items; len(first) != 1 || len(second) != 1 || aws.ToString(first[0].Id) >= aws.ToString(second[0].Id) {
		t.Errorf("public key pages = %d and %d items, want one each in order", len(first), len(second))
	}

	groups, err := client.ListKeyGroups(t.Context(), &cfapi.ListKeyGroupsInput{MaxItems: aws.Int32(1)})
	if err != nil {
		t.Fatalf("ListKeyGroups: %v", err)
	}

	nextGroups, err := client.ListKeyGroups(t.Context(), &cfapi.ListKeyGroupsInput{MaxItems: aws.Int32(1), Marker: groups.KeyGroupList.NextMarker})
	if err != nil {
		t.Fatalf("ListKeyGroups after the marker: %v", err)
	}

	if first, second := groups.KeyGroupList.Items, nextGroups.KeyGroupList.Items; len(first) != 1 || len(second) != 1 ||
		aws.ToString(first[0].KeyGroup.Id) >= aws.ToString(second[0].KeyGroup.Id) {
		t.Errorf("key group pages = %d and %d items, want one each in order", len(first), len(second))
	}
}

// TestCloudFront_UpdatePublicKeyChangesTheComment — a public key's comment is
// all that changes, under a new ETag.
func TestCloudFront_UpdatePublicKeyChangesTheComment(t *testing.T) {
	t.Parallel()

	client := newCloudFrontClient(t)
	ctx := t.Context()
	_, pubPEM := generateTestKeyPair(t)
	key, _ := createSigningKeys(t, client, pubPEM)
	config := *key.PublicKey.PublicKeyConfig
	config.Comment = aws.String("rotated")

	updated, err := client.UpdatePublicKey(ctx, &cfapi.UpdatePublicKeyInput{Id: key.PublicKey.Id, IfMatch: key.ETag, PublicKeyConfig: &config})
	if err != nil {
		t.Fatalf("UpdatePublicKey: %v", err)
	}

	got, err := client.GetPublicKey(ctx, &cfapi.GetPublicKeyInput{Id: key.PublicKey.Id})
	if err != nil {
		t.Fatalf("GetPublicKey: %v", err)
	}

	if aws.ToString(got.PublicKey.PublicKeyConfig.Comment) != "rotated" || aws.ToString(got.ETag) != aws.ToString(updated.ETag) || aws.ToString(updated.ETag) == aws.ToString(key.ETag) {
		t.Errorf("after the update: comment %q, ETag %q (was %q)", aws.ToString(got.PublicKey.PublicKeyConfig.Comment), aws.ToString(got.ETag), aws.ToString(key.ETag))
	}

	_, err = client.UpdatePublicKey(ctx, &cfapi.UpdatePublicKeyInput{Id: key.PublicKey.Id, IfMatch: key.ETag, PublicKeyConfig: &config})
	assertCloudFrontAPIError(t, err, "PreconditionFailed", http.StatusPreconditionFailed)

	config.Name = aws.String("another-name")
	_, err = client.UpdatePublicKey(ctx, &cfapi.UpdatePublicKeyInput{Id: key.PublicKey.Id, IfMatch: updated.ETag, PublicKeyConfig: &config})
	assertCloudFrontAPIError(t, err, "CannotChangeImmutablePublicKeyFields", http.StatusBadRequest)

	// Put the ETag back where the cleanup looks for it.
	key.ETag = updated.ETag
}

// TestCloudFront_UpdateKeyGroupReplacesItsKeys — an update replaces the keys
// of a group, which have to exist, under a new ETag.
func TestCloudFront_UpdateKeyGroupReplacesItsKeys(t *testing.T) {
	t.Parallel()

	client := newCloudFrontClient(t)
	ctx := t.Context()
	_, pubPEM := generateTestKeyPair(t)

	// The other key is created first, so that it outlives the group that the
	// cleanup deletes.
	other, _ := createSigningKeys(t, client, pubPEM)
	_, group := createSigningKeys(t, client, pubPEM)

	config := *group.KeyGroup.KeyGroupConfig
	config.Items = []string{aws.ToString(other.PublicKey.Id)}

	updated, err := client.UpdateKeyGroup(ctx, &cfapi.UpdateKeyGroupInput{Id: group.KeyGroup.Id, IfMatch: group.ETag, KeyGroupConfig: &config})
	if err != nil {
		t.Fatalf("UpdateKeyGroup: %v", err)
	}

	got, err := client.GetKeyGroup(ctx, &cfapi.GetKeyGroupInput{Id: group.KeyGroup.Id})
	if err != nil {
		t.Fatalf("GetKeyGroup: %v", err)
	}

	if !slices.Equal(got.KeyGroup.KeyGroupConfig.Items, config.Items) || aws.ToString(got.ETag) != aws.ToString(updated.ETag) || aws.ToString(updated.ETag) == aws.ToString(group.ETag) {
		t.Errorf("after the update: keys %v, ETag %q (was %q)", got.KeyGroup.KeyGroupConfig.Items, aws.ToString(got.ETag), aws.ToString(group.ETag))
	}

	config.Items = []string{"KDOESNOTEXIST1"}
	_, err = client.UpdateKeyGroup(ctx, &cfapi.UpdateKeyGroupInput{Id: group.KeyGroup.Id, IfMatch: updated.ETag, KeyGroupConfig: &config})
	assertCloudFrontAPIError(t, err, "InvalidArgument", http.StatusBadRequest)

	// Put the ETag back where the cleanup looks for it.
	group.ETag = updated.ETag
}

// createRestrictedDistribution creates a distribution over originURL whose
// behavior serves only the signers, and returns its id and domain name.
func createRestrictedDistribution(t *testing.T, originURL string, behavior *types.DefaultCacheBehavior) (id, domain string) {
	t.Helper()

	behavior.TargetOriginId = aws.String("origin")
	behavior.ViewerProtocolPolicy = types.ViewerProtocolPolicyAllowAll
	behavior.CachePolicyId = aws.String(cachingDisabledID)

	client := newCloudFrontClient(t)

	created, err := client.CreateDistribution(t.Context(), &cfapi.CreateDistributionInput{DistributionConfig: &types.DistributionConfig{
		CallerReference:      aws.String(uniqueName("test-cf-restricted")),
		Comment:              aws.String("restricted viewer access"),
		Enabled:              aws.Bool(true),
		Origins:              &types.Origins{Quantity: aws.Int32(1), Items: []types.Origin{localOrigin(t, "origin", originURL)}},
		DefaultCacheBehavior: behavior,
	}})
	if err != nil {
		t.Fatalf("CreateDistribution: %v", err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteDistribution(context.Background(), &cfapi.DeleteDistributionInput{Id: created.Distribution.Id, IfMatch: created.ETag})
	})

	return aws.ToString(created.Distribution.Id), aws.ToString(created.Distribution.DomainName)
}

// TestCloudFront_EdgeHoldsViewersToWhatWasSigned — a custom policy opens what
// its one statement says and no more, and a canned policy opens the URL that
// was signed, whether it travels in the URL or in cookies.
func TestCloudFront_EdgeHoldsViewersToWhatWasSigned(t *testing.T) {
	t.Parallel()

	priv, pubPEM := generateTestKeyPair(t)
	key, group := createSigningKeys(t, newCloudFrontClient(t), pubPEM)
	keyID := aws.ToString(key.PublicKey.Id)
	origin := newEdgeOrigin(t, numbered)

	distID, domain := createRestrictedDistribution(t, origin.url, &types.DefaultCacheBehavior{
		TrustedKeyGroups: &types.TrustedKeyGroups{Enabled: aws.Bool(true), Quantity: aws.Int32(1), Items: []string{aws.ToString(group.KeyGroup.Id)}},
	})
	edge := kumoEndpoint + "/kumo/cdn/" + distID

	const until = `"DateLessThan":{"AWS:EpochTime":9999999999}`

	statement := func(resource, condition string) string {
		return `{"Resource":"` + resource + `","Condition":{` + condition + `}}`
	}
	custom := func(path string, statements ...string) string {
		policy := []byte(`{"Statement":[` + strings.Join(statements, ",") + `]}`)

		return path + "?Policy=" + cfBase64(policy) + "&Signature=" + signPolicy(t, priv, policy) + "&Key-Pair-Id=" + keyID
	}
	canned := func(path string) []byte {
		return []byte(`{"Statement":[{"Resource":"` + edge + path + `","Condition":{` + until + `}}]}`)
	}

	for name, tc := range map[string]struct {
		path, cookie string
		want         int
	}{
		"resource of another object":  {path: custom("/b", statement(edge+"/a", until)), want: http.StatusForbidden},
		"wildcard resource":           {path: custom("/dir/x", statement(edge+"/dir/*", until)), want: http.StatusOK},
		"resource on the domain name": {path: custom("/dir/x", statement("https://"+domain+"/dir/*", until)), want: http.StatusOK},
		"resource elsewhere on it":    {path: custom("/b", statement("https://"+domain+"/a", until)), want: http.StatusForbidden},
		"two statements":              {path: custom("/a", statement("*", until), statement("*", until)), want: http.StatusForbidden},
		"no DateLessThan":             {path: custom("/a", statement("*", "")), want: http.StatusForbidden},
		"canned URL, query as it was": {path: "/c?b=2&a=1&Expires=9999999999&Signature=" + signPolicy(t, priv, canned("/c?b=2&a=1")) + "&Key-Pair-Id=" + keyID, want: http.StatusOK},
		"canned cookies": {
			path:   "/d",
			cookie: "CloudFront-Expires=9999999999; CloudFront-Signature=" + signPolicy(t, priv, canned("/d")) + "; CloudFront-Key-Pair-Id=" + keyID,
			want:   http.StatusOK,
		},
	} {
		if resp, body := edgeGet(t, distID, tc.path, "Cookie", tc.cookie); resp.StatusCode != tc.want {
			t.Errorf("%s: %d %q, want %d", name, resp.StatusCode, body, tc.want)
		}
	}
}

// TestCloudFront_EdgeVerifiesECDSASignatures — a key group may hold an ECDSA
// key, whose signatures open what they sign and nothing else.
func TestCloudFront_EdgeVerifiesECDSASignatures(t *testing.T) {
	t.Parallel()

	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}

	der, err := x509.MarshalPKIXPublicKey(&priv.PublicKey)
	if err != nil {
		t.Fatalf("marshal public key: %v", err)
	}

	key, group := createSigningKeys(t, newCloudFrontClient(t), string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der})))
	distID, _ := createRestrictedDistribution(t, newEdgeOrigin(t, numbered).url, &types.DefaultCacheBehavior{
		TrustedKeyGroups: &types.TrustedKeyGroups{Enabled: aws.Bool(true), Quantity: aws.Int32(1), Items: []string{aws.ToString(group.KeyGroup.Id)}},
	})

	policy := `{"Statement":[{"Resource":"` + kumoEndpoint + "/kumo/cdn/" + distID + `/a","Condition":{"DateLessThan":{"AWS:EpochTime":9999999999}}}]}`
	digest := sha256.Sum256([]byte(policy))

	signature, err := ecdsa.SignASN1(rand.Reader, priv, digest[:])
	if err != nil {
		t.Fatalf("sign: %v", err)
	}

	query := "?Expires=9999999999&Signature=" + cfBase64(signature) + "&Key-Pair-Id=" + aws.ToString(key.PublicKey.Id) + "&Hash-Algorithm=SHA256"

	for path, want := range map[string]int{"/a": http.StatusOK, "/b": http.StatusForbidden} {
		if resp, body := edgeGet(t, distID, path+query); resp.StatusCode != want {
			t.Errorf("GET %s: %d %q, want %d", path, resp.StatusCode, body, want)
		}
	}
}

// TestCloudFront_EdgeRestrictsTrustedSigners — a behavior that names AWS
// account signers is closed to unsigned viewers, like one with key groups.
func TestCloudFront_EdgeRestrictsTrustedSigners(t *testing.T) {
	t.Parallel()

	distID, _ := createRestrictedDistribution(t, newEdgeOrigin(t, numbered).url, &types.DefaultCacheBehavior{
		TrustedSigners: &types.TrustedSigners{Enabled: aws.Bool(true), Quantity: aws.Int32(1), Items: []string{"self"}},
	})

	// The answer says why no signature will open it.
	if resp, body := edgeGet(t, distID, "/a"); resp.StatusCode != http.StatusForbidden || !strings.Contains(body, "trusted key groups") {
		t.Errorf("unsigned request: %d %q, want a 403 naming trusted key groups", resp.StatusCode, body)
	}
}
