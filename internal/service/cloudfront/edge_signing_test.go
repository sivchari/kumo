package cloudfront

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha1" //nolint:gosec // Test helper for CloudFront RSA-SHA1 signatures.
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
)

// testKeyPair generates a fresh RSA key pair and returns the private
// key plus the PEM-encoded public key string suitable for
// PublicKeyConfig.EncodedKey.
func testKeyPair(t *testing.T) (*rsa.PrivateKey, string) {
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

// cfSign produces a CloudFront-Base64-encoded RSA-SHA1 signature.
func cfSign(t *testing.T, priv *rsa.PrivateKey, message []byte) string {
	t.Helper()

	//nolint:gosec // CloudFront protocol mandates SHA1.
	h := sha1.Sum(message)

	sig, err := rsa.SignPKCS1v15(rand.Reader, priv, crypto.SHA1, h[:])
	if err != nil {
		t.Fatalf("sign: %v", err)
	}

	return cfBase64Encode(sig)
}

// cfSignSHA256 produces a CloudFront-Base64-encoded RSA-SHA256
// signature, matching the format AWS CloudFront uses for SHA256-signed
// cookies/URLs (and the only format a KMS-backed signer can produce).
func cfSignSHA256(t *testing.T, priv *rsa.PrivateKey, message []byte) string {
	t.Helper()

	h := sha256.Sum256(message)

	sig, err := rsa.SignPKCS1v15(rand.Reader, priv, crypto.SHA256, h[:])
	if err != nil {
		t.Fatalf("sign: %v", err)
	}

	return cfBase64Encode(sig)
}

// cfBase64Encode encodes to CloudFront's modified Base64.
func cfBase64Encode(data []byte) string {
	s := base64.StdEncoding.EncodeToString(data)
	s = strings.ReplaceAll(s, "+", "-")
	s = strings.ReplaceAll(s, "=", "_")
	s = strings.ReplaceAll(s, "/", "~")

	return s
}

// signedViewer is one viewer request to a protected behaviour: who signed it,
// with which policy, and how the credentials travel.
type signedViewer struct {
	name      string
	key       int
	expires   int64  // canned policy when set
	condition string // otherwise a custom policy with this Condition
	sha256    bool
	cookie    bool
	forged    bool // the signature covers another document
	forwarded string
	want      int
}

const (
	neverExpires   = `"DateLessThan":{"AWS:EpochTime":9999999999}`
	farFutureEpoch = 9999999999
)

// request builds the viewer request for path, signed with priv and keyID.
func (v *signedViewer) request(t *testing.T, path string, priv *rsa.PrivateKey, keyID string) *http.Request {
	t.Helper()

	target := "http://cdn.example.test" + path
	query := url.Values{"color": {"red"}}
	creds := map[string]string{"Key-Pair-Id": keyID}

	var policy string

	if v.expires != 0 {
		// %q and JSON quote this URL alike.
		policy = fmt.Sprintf(`{"Statement":[{"Resource":%q,"Condition":{"DateLessThan":{"AWS:EpochTime":%d}}}]}`, target+"?color=red", v.expires)
		creds["Expires"] = strconv.FormatInt(v.expires, 10)
	} else {
		policy = `{"Statement":[{"Resource":"*","Condition":{` + v.condition + `}}]}`
		creds["Policy"] = cfBase64Encode([]byte(policy))
	}

	if v.forged {
		policy += " "
	}

	if v.sha256 {
		creds["Signature"] = cfSignSHA256(t, priv, []byte(policy))
		creds["Hash-Algorithm"] = hashAlgorithmSHA256
	} else {
		creds["Signature"] = cfSign(t, priv, []byte(policy))
	}

	if !v.cookie {
		for name, value := range creds {
			query.Set(name, value)
		}
	}

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, target+"?"+query.Encode(), http.NoBody)
	req.RemoteAddr = "192.0.2.10:12345"

	if v.forwarded != "" {
		req.Header.Set("X-Forwarded-For", v.forwarded)
	}

	if v.cookie {
		for name, value := range creds {
			req.AddCookie(&http.Cookie{Name: "CloudFront-" + name, Value: value, Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode})
		}
	}

	return req
}

const (
	originDefault = "default-origin"
	originAPI     = "api-origin"
)

// newTwoOriginDistribution creates a distribution with a default origin and
// an `/api/*` behaviour pointing at a second origin.
func newTwoOriginDistribution(t *testing.T, svc *Service, defaultURL, apiURL string, defaultBehavior, apiBehavior *DefaultCacheBehaviorXML) {
	t.Helper()

	defaultHost, defaultPort := splitHostPort(strings.TrimPrefix(defaultURL, "http://"))
	apiHost, apiPort := splitHostPort(strings.TrimPrefix(apiURL, "http://"))

	defaultBehavior.TargetOriginID = originDefault
	apiBehavior.TargetOriginID = originAPI

	if _, err := svc.storage.CreateDistribution(t.Context(), &CreateDistributionRequest{
		CallerReference: "two-behaviours",
		Enabled:         true,
		Origins: &OriginsXML{Quantity: 2, Items: &OriginList{Origin: []OriginXML{
			{ID: originDefault, DomainName: defaultHost, CustomOriginConfig: &CustomOriginConfigXML{HTTPPort: defaultPort, OriginProtocolPolicy: originPolicyHTTP}},
			{ID: originAPI, DomainName: apiHost, CustomOriginConfig: &CustomOriginConfigXML{HTTPPort: apiPort, OriginProtocolPolicy: originPolicyHTTP}},
		}}},
		DefaultCacheBehavior: defaultBehavior,
		CacheBehaviors: &CacheBehaviorsXML{Quantity: 1, Items: []CacheBehaviorXML{
			{PathPattern: apiPattern, DefaultCacheBehaviorXML: *apiBehavior},
		}},
	}); err != nil {
		t.Fatalf("CreateDistribution: %v", err)
	}
}

func newNamedOrigin(t *testing.T, name string) *httptest.Server {
	t.Helper()

	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(name))
	}))
	t.Cleanup(origin.Close)

	return origin
}

// newSigningKeys creates four public keys. The first three are trusted through
// two key groups, whose ids are returned; the last belongs to neither.
func newSigningKeys(t *testing.T, svc *Service) (privs [4]*rsa.PrivateKey, keys [4]string, groups []string) {
	t.Helper()

	for i := range privs {
		priv, pubPEM := testKeyPair(t)

		key, err := svc.storage.CreatePublicKey(t.Context(), &PublicKeyConfig{CallerReference: strconv.Itoa(i), Name: "key-" + strconv.Itoa(i), EncodedKey: pubPEM})
		if err != nil {
			t.Fatalf("CreatePublicKey: %v", err)
		}

		privs[i], keys[i] = priv, key.ID
	}

	for i, items := range [][]string{{keys[0], keys[1]}, {keys[2]}} {
		group, err := svc.storage.CreateKeyGroup(t.Context(), &KeyGroupConfig{Name: "group-" + strconv.Itoa(i), Items: items})
		if err != nil {
			t.Fatalf("CreateKeyGroup: %v", err)
		}

		groups = append(groups, group.ID)
	}

	return privs, keys, groups
}

// TestEdge_SignedRequests — a behaviour with trusted key groups serves a
// request only when a key of one of those groups signed it and its policy
// holds; the distribution's other behaviours stay open.
func TestEdge_SignedRequests(t *testing.T) {
	svc := New(NewMemoryStorage())
	privs, keys, trusted := newSigningKeys(t, svc)

	newTwoOriginDistribution(t, svc, newNamedOrigin(t, originDefault).URL, newNamedOrigin(t, originAPI).URL,
		&DefaultCacheBehaviorXML{TrustedKeyGroups: &TrustedKeyGroupsXML{Enabled: true, Quantity: len(trusted), Items: trusted}},
		&DefaultCacheBehaviorXML{})

	distID := onlyDistribution(t, svc).ID

	if w := callEdge(t, svc, http.MethodGet, "/api/public", nil); w.Code != http.StatusOK {
		t.Errorf("unsigned request to the open behaviour: got %d %q", w.Code, w.Body.String())
	}

	for _, v := range []signedViewer{
		{name: "canned URL with SHA256 and a query of its own", expires: farFutureEpoch, sha256: true, want: http.StatusOK},
		{name: "expired canned URL", expires: 1, want: http.StatusForbidden},
		{name: "SHA256 cookie from a key of the second group", key: 2, condition: neverExpires, sha256: true, cookie: true, want: http.StatusOK},
		{name: "SHA1 cookie from the second key of a group", key: 1, condition: neverExpires, cookie: true, want: http.StatusOK},
		{name: "key outside the trusted groups", key: 3, condition: neverExpires, want: http.StatusForbidden},
		{name: "signature of another document", condition: neverExpires, forged: true, want: http.StatusForbidden},
		{name: "not valid yet", condition: neverExpires + `,"DateGreaterThan":{"AWS:EpochTime":9999999998}`, want: http.StatusForbidden},
		{name: "single allowed address", condition: neverExpires + `,"IpAddress":{"AWS:SourceIp":"192.0.2.10"}`, want: http.StatusOK},
		{name: "address outside the range, whatever X-Forwarded-For says", condition: neverExpires + `,"IpAddress":{"AWS:SourceIp":"10.0.0.0/8"}`, forwarded: "10.1.2.3", want: http.StatusForbidden},
	} {
		req := v.request(t, "/kumo/cdn/"+distID+"/file.txt", privs[v.key], keys[v.key])
		req.SetPathValue("distributionId", distID)
		req.SetPathValue("path", "file.txt")

		w := httptest.NewRecorder()
		svc.Edge(w, req)

		if w.Code != v.want {
			t.Errorf("%s: got %d %q, want %d", v.name, w.Code, strings.TrimSpace(w.Body.String()), v.want)
		}
	}
}
