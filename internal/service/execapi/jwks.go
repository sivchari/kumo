package execapi

import (
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/sivchari/kumo/internal/service"
)

// jwksTimeout bounds a request for the keys of an issuer on this machine.
const jwksTimeout = 2 * time.Second

// jwksLimit bounds the size of a discovery document or key set.
const jwksLimit = 1 << 20

// signingKey is a public key that verifies tokens, and its key id.
type signingKey struct {
	id  string
	key *rsa.PublicKey
}

// SignatureAccepted reports whether the token is accepted as signed by issuer.
//
// The signature is checked against the issuer's keys when they are within
// reach: those of a user pool of kumo, named by the last segment of the issuer,
// or those published on this machine. No request leaves the machine, so a token
// of any other issuer is accepted unchecked.
func (t *JWT) SignatureAccepted(ctx context.Context, issuer string) bool {
	keys := poolKeys(ctx, path.Base(issuer))
	if len(keys) == 0 {
		keys = publishedKeys(ctx, issuer)
	}

	return len(keys) == 0 || slices.ContainsFunc(keys, t.signedBy)
}

// signedBy reports whether the token carries an RSA signature key made.
func (t *JWT) signedBy(key signingKey) bool {
	if t.keyID != "" && key.id != "" && t.keyID != key.id {
		return false
	}

	var (
		hash crypto.Hash
		sum  []byte
	)

	switch t.alg {
	case "RS256":
		digest := sha256.Sum256([]byte(t.signed))
		hash, sum = crypto.SHA256, digest[:]
	case "RS384":
		digest := sha512.Sum384([]byte(t.signed))
		hash, sum = crypto.SHA384, digest[:]
	case "RS512":
		digest := sha512.Sum512([]byte(t.signed))
		hash, sum = crypto.SHA512, digest[:]
	default:
		return false
	}

	return rsa.VerifyPKCS1v15(key.key, hash, sum, t.signature) == nil
}

// poolKeys returns the key of a kumo user pool, none when there is no such pool.
func poolKeys(ctx context.Context, userPoolID string) []signingKey {
	for _, svc := range service.Services() {
		provider, ok := svc.(service.TokenKeyProvider)
		if !ok {
			continue
		}

		if key, keyID, ok := provider.TokenKey(ctx, userPoolID); ok {
			return []signingKey{{id: keyID, key: key}}
		}
	}

	return nil
}

// publishedKeys returns the keys an issuer on this machine publishes, where its
// discovery document says or else at /.well-known/jwks.json. It returns none for
// an issuer elsewhere and when no keys can be read.
func publishedKeys(ctx context.Context, issuer string) []signingKey {
	base := strings.TrimSuffix(issuer, "/") + "/.well-known/"

	var discovery map[string]any
	if getLocalJSON(ctx, base+"openid-configuration", &discovery) {
		if uri, ok := discovery["jwks_uri"].(string); ok {
			if keys := keysAt(ctx, uri); len(keys) > 0 {
				return keys
			}
		}
	}

	return keysAt(ctx, base+"jwks.json")
}

// keysAt returns the RSA keys of the key set at uri.
func keysAt(ctx context.Context, uri string) []signingKey {
	var set struct {
		Keys []struct {
			Kty string `json:"kty"`
			Kid string `json:"kid"`
			N   string `json:"n"`
			E   string `json:"e"`
		} `json:"keys"`
	}

	if !getLocalJSON(ctx, uri, &set) {
		return nil
	}

	var keys []signingKey

	for _, jwk := range set.Keys {
		n, nErr := base64.RawURLEncoding.DecodeString(jwk.N)
		e, eErr := base64.RawURLEncoding.DecodeString(jwk.E)

		if jwk.Kty != "RSA" || nErr != nil || eErr != nil || len(n) == 0 || len(e) == 0 {
			continue
		}

		keys = append(keys, signingKey{id: jwk.Kid, key: &rsa.PublicKey{
			N: new(big.Int).SetBytes(n), E: int(new(big.Int).SetBytes(e).Int64()),
		}})
	}

	return keys
}

// getLocalJSON decodes the document at uri into v, and reports false when uri is
// not on this machine or does not answer with one. It uses no proxy, follows no
// redirect and connects to loopback addresses only.
func getLocalJSON(ctx context.Context, uri string, v any) bool {
	parsed, err := url.Parse(uri)
	if err != nil || !onThisMachine(parsed) {
		return false
	}

	client := &http.Client{
		Timeout: jwksTimeout,
		Transport: &http.Transport{
			DialContext:       (&net.Dialer{Control: loopbackOnly}).DialContext,
			DisableKeepAlives: true,
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, uri, http.NoBody)
	if err != nil {
		return false
	}

	resp, err := client.Do(req)
	if err != nil {
		return false
	}

	defer func() { _ = resp.Body.Close() }()

	return resp.StatusCode == http.StatusOK &&
		json.NewDecoder(io.LimitReader(resp.Body, jwksLimit)).Decode(v) == nil
}

// onThisMachine reports whether uri is an HTTP URL of localhost or a loopback
// address.
func onThisMachine(uri *url.URL) bool {
	if uri.Scheme != "http" && uri.Scheme != "https" {
		return false
	}

	host := uri.Hostname()

	return host == "localhost" || net.ParseIP(host).IsLoopback()
}

// loopbackOnly is a net.Dialer control function that refuses any address but a
// loopback one, whatever the name dialed resolved to.
func loopbackOnly(_, address string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return fmt.Errorf("execapi: dial %s: %w", address, err)
	}

	if !net.ParseIP(host).IsLoopback() {
		return fmt.Errorf("execapi: %s is not on this machine", address)
	}

	return nil
}
