package cloudfront

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/rsa"
	"crypto/sha1" //nolint:gosec // CloudFront uses RSA-SHA1 for legacy signed URL/cookie verification.
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	schemeHTTPS = "https"
	schemeHTTP  = "http"

	// hashAlgorithmSHA256 is the value AWS CloudFront sends in the
	// CloudFront-Hash-Algorithm cookie / Hash-Algorithm query parameter
	// when a request is signed with RSA-SHA256. CloudFront added SHA256
	// signing on 2026-04-01; an empty or "SHA1" value means legacy
	// RSA-SHA1.
	hashAlgorithmSHA256 = "SHA256"

	cookieCloudFrontPolicy    = "CloudFront-Policy"
	cookieCloudFrontSignature = "CloudFront-Signature"
	cookieCloudFrontKeyPairID = "CloudFront-Key-Pair-Id"
	cookieCloudFrontExpires   = "CloudFront-Expires"
)

// signedCredentials holds the three components needed to verify a
// CloudFront signed request (cookie or URL).
type signedCredentials struct {
	Policy        string // CF-Base64-encoded custom policy JSON, or "" for canned
	Signature     string // CF-Base64-encoded RSA-SHA1 or RSA-SHA256 signature
	KeyPairID     string // ID of the public key to use for verification
	Expires       int64  // Unix epoch for canned policy (from Expires param or cookie)
	HashAlgorithm string // "SHA256" selects RSA-SHA256; empty or "SHA1" means legacy RSA-SHA1
	FromURL       bool   // a signed URL, whose signing parameters are not part of the resource
}

// cfPolicy is the JSON structure of a CloudFront access policy.
//
//nolint:tagliatelle // AWS CloudFront policy JSON uses PascalCase keys.
type cfPolicy struct {
	Statement []cfStatement `json:"Statement"`
}

//nolint:tagliatelle // AWS CloudFront policy JSON uses PascalCase keys.
type cfStatement struct {
	Resource  string      `json:"Resource"`
	Condition cfCondition `json:"Condition"`
}

//nolint:tagliatelle // AWS CloudFront policy JSON uses PascalCase keys.
type cfCondition struct {
	DateLessThan    *cfEpoch  `json:"DateLessThan,omitempty"`
	DateGreaterThan *cfEpoch  `json:"DateGreaterThan,omitempty"`
	IPAddress       *cfIPAddr `json:"IpAddress,omitempty"`
}

//nolint:tagliatelle // AWS CloudFront policy JSON uses PascalCase keys.
type cfEpoch struct {
	EpochTime int64 `json:"AWS:EpochTime"`
}

//nolint:tagliatelle // AWS CloudFront policy JSON uses PascalCase keys.
type cfIPAddr struct {
	SourceIP string `json:"AWS:SourceIp"`
}

// extractSignedCredentials tries to find signed credentials first in
// cookies, then in query parameters. Returns nil if no credentials
// are present.
func extractSignedCredentials(r *http.Request) *signedCredentials {
	if creds := extractFromCookies(r); creds != nil {
		return creds
	}

	return extractFromQuery(r)
}

func extractFromCookies(r *http.Request) *signedCredentials {
	sig := cookieValue(r, cookieCloudFrontSignature)
	kid := cookieValue(r, cookieCloudFrontKeyPairID)

	if sig == "" || kid == "" {
		return nil
	}

	return &signedCredentials{
		Policy:        cookieValue(r, cookieCloudFrontPolicy),
		Signature:     sig,
		KeyPairID:     kid,
		Expires:       parseExpires(cookieValue(r, cookieCloudFrontExpires)),
		HashAlgorithm: cookieValue(r, "CloudFront-Hash-Algorithm"),
	}
}

// parseExpires reads the expiry of a canned policy, 0 for none.
func parseExpires(value string) int64 {
	expires, err := strconv.ParseInt(value, 10, 64)
	if err != nil {
		return 0
	}

	return expires
}

func extractFromQuery(r *http.Request) *signedCredentials {
	q := r.URL.Query()
	sig := q.Get("Signature")
	kid := q.Get("Key-Pair-Id")

	if sig == "" || kid == "" {
		return nil
	}

	return &signedCredentials{
		Policy:        q.Get("Policy"),
		Signature:     sig,
		KeyPairID:     kid,
		Expires:       parseExpires(q.Get("Expires")),
		HashAlgorithm: q.Get("Hash-Algorithm"),
		FromURL:       true,
	}
}

func cookieValue(r *http.Request, name string) string {
	c, err := r.Cookie(name)
	if err != nil {
		return ""
	}

	return c.Value
}

// checkEdgeSigning enforces signed cookie / signed URL verification
// when the matched cache behaviour names signers. Returns true when the
// request may proceed (either because signing is not required or the
// credentials are valid), false when an error response has already been
// written to w.
func (s *Service) checkEdgeSigning(w http.ResponseWriter, r *http.Request, dist *Distribution, behavior *DefaultCacheBehavior) bool {
	if !requiresSigning(behavior) {
		return true
	}

	// kumo holds no key pairs of AWS accounts, so nothing verifies a
	// TrustedSigners signature.
	if behavior.TrustedKeyGroups == nil || !behavior.TrustedKeyGroups.Enabled {
		http.Error(w, "access denied: kumo verifies signatures of trusted key groups only, so TrustedSigners admits no request", http.StatusForbidden)

		return false
	}

	creds := extractSignedCredentials(r)
	if creds == nil {
		http.Error(w, "missing CloudFront signed credentials", http.StatusForbidden)

		return false
	}

	if err := s.verifySigned(r, dist, behavior, creds, time.Now()); err != nil {
		http.Error(w, "access denied: "+err.Error(), http.StatusForbidden)

		return false
	}

	return true
}

// verifySigned checks the signed credentials against the behaviour's
// trusted key groups. Returns nil on success, or an error describing
// the failure.
func (s *Service) verifySigned(r *http.Request, dist *Distribution, behavior *DefaultCacheBehavior, creds *signedCredentials, now time.Time) error {
	pubKey, err := s.resolvePublicKey(r, behavior, creds.KeyPairID)
	if err != nil {
		return err
	}

	if creds.Policy == "" {
		return verifyCannedPolicy(r, dist, pubKey, creds, now)
	}

	return verifyCustomPolicy(r, dist, pubKey, creds, now)
}

// verifyCannedPolicy checks a signature over the canned policy of the
// requested object. The policy is not sent, so it is rebuilt for each URL that
// names the object.
func verifyCannedPolicy(r *http.Request, dist *Distribution, pubKey crypto.PublicKey, creds *signedCredentials, now time.Time) error {
	if creds.Expires == 0 {
		return fmt.Errorf("no policy or expires provided")
	}

	err := fmt.Errorf("no URL to verify")

	for _, u := range viewerURLs(r, dist, creds.FromURL) {
		// The signer signed this exact layout.
		policy := `{"Statement":[{"Resource":"` + u.String() + `","Condition":{"DateLessThan":{"AWS:EpochTime":` +
			strconv.FormatInt(creds.Expires, 10) + `}}}]}`

		if err = verifySignature(pubKey, []byte(policy), creds.Signature, creds.HashAlgorithm); err == nil {
			return evaluateCondition(&cfCondition{DateLessThan: &cfEpoch{EpochTime: creds.Expires}}, r, now)
		}
	}

	return fmt.Errorf("signature verification failed: %w", err)
}

// verifyCustomPolicy checks a custom policy: its signature, its one statement,
// the resource it names, if any, and its conditions.
func verifyCustomPolicy(r *http.Request, dist *Distribution, pubKey crypto.PublicKey, creds *signedCredentials, now time.Time) error {
	document, err := cfBase64Decode(creds.Policy)
	if err != nil {
		return fmt.Errorf("invalid policy: %w", err)
	}

	if err := verifySignature(pubKey, document, creds.Signature, creds.HashAlgorithm); err != nil {
		return fmt.Errorf("signature verification failed: %w", err)
	}

	var policy cfPolicy
	if err := json.Unmarshal(document, &policy); err != nil {
		return fmt.Errorf("policy parse failed: %w", err)
	}

	if len(policy.Statement) != 1 {
		return fmt.Errorf("policy must hold one statement, not %d", len(policy.Statement))
	}

	statement := policy.Statement[0]
	covers := func(u viewerURL) bool { return resourceMatches(statement.Resource, u) }

	if statement.Resource != "" && !slices.ContainsFunc(viewerURLs(r, dist, creds.FromURL), covers) {
		return fmt.Errorf("policy resource %s does not cover the request", statement.Resource)
	}

	return evaluateCondition(&statement.Condition, r, now)
}

// resolvePublicKey finds the PEM-encoded public key matching keyPairID
// through the behaviour's TrustedKeyGroups.
func (s *Service) resolvePublicKey(r *http.Request, behavior *DefaultCacheBehavior, keyPairID string) (crypto.PublicKey, error) {
	for _, kgID := range behavior.TrustedKeyGroups.Items {
		kg, err := s.storage.GetKeyGroup(r.Context(), kgID)
		if err != nil {
			continue
		}

		for _, pkID := range kg.KeyGroupConfig.Items {
			if pkID != keyPairID {
				continue
			}

			pk, err := s.storage.GetPublicKey(r.Context(), pkID)
			if err != nil {
				continue
			}

			return parsePublicKey(pk.PublicKeyConfig.EncodedKey)
		}
	}

	return nil, fmt.Errorf("key pair %s not found in trusted key groups", keyPairID)
}

// cfBase64Decode decodes CloudFront's modified Base64 encoding.
// CloudFront replaces: + -> -, = -> _, / -> ~.
func cfBase64Decode(s string) ([]byte, error) {
	s = strings.ReplaceAll(s, "-", "+")
	s = strings.ReplaceAll(s, "_", "=")
	s = strings.ReplaceAll(s, "~", "/")

	decoded, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		return nil, fmt.Errorf("base64 decode: %w", err)
	}

	return decoded, nil
}

// verifySignature verifies a CloudFront-Base64 signature over message: PKCS #1
// v1.5 of an RSA key, ASN.1 of an ECDSA one. hashAlg comes from the
// CloudFront-Hash-Algorithm cookie or the Hash-Algorithm query parameter; an
// empty or "SHA1" value selects SHA-1, so earlier signatures keep working.
func verifySignature(pub crypto.PublicKey, message []byte, sig, hashAlg string) error {
	sigBytes, err := cfBase64Decode(sig)
	if err != nil {
		return fmt.Errorf("decode signature: %w", err)
	}

	h := sha1.Sum(message) //nolint:gosec // CloudFront legacy signatures use SHA1.
	hash, digest := crypto.SHA1, h[:]

	if strings.EqualFold(hashAlg, hashAlgorithmSHA256) {
		sum := sha256.Sum256(message)
		hash, digest = crypto.SHA256, sum[:]
	}

	switch key := pub.(type) {
	case *rsa.PublicKey:
		if err := rsa.VerifyPKCS1v15(key, hash, digest, sigBytes); err != nil {
			return fmt.Errorf("rsa verify: %w", err)
		}
	case *ecdsa.PublicKey:
		if !ecdsa.VerifyASN1(key, digest, sigBytes) {
			return fmt.Errorf("ecdsa verify: signature does not match")
		}
	default:
		return fmt.Errorf("unsupported public key type %T", pub)
	}

	return nil
}

// evaluateCondition checks a policy's conditions against the current request
// context (time, IP). DateLessThan is required, so that no signature grants
// access for ever.
func evaluateCondition(cond *cfCondition, r *http.Request, now time.Time) error {
	if cond.DateLessThan == nil {
		return fmt.Errorf("policy has no DateLessThan")
	}

	if now.Unix() > cond.DateLessThan.EpochTime {
		return fmt.Errorf("access expired at %d", cond.DateLessThan.EpochTime)
	}

	if cond.DateGreaterThan != nil {
		if now.Unix() < cond.DateGreaterThan.EpochTime {
			return fmt.Errorf("access not yet valid until %d", cond.DateGreaterThan.EpochTime)
		}
	}

	if cond.IPAddress != nil && cond.IPAddress.SourceIP != "" {
		if err := checkIPCondition(r, cond.IPAddress.SourceIP); err != nil {
			return err
		}
	}

	return nil
}

// checkIPCondition verifies the client IP is within the allowed range.
func checkIPCondition(r *http.Request, allowedCIDR string) error {
	clientIP := extractClientIP(r)
	if clientIP == "" {
		return fmt.Errorf("cannot determine client IP")
	}

	_, ipNet, err := net.ParseCIDR(allowedCIDR)
	if err != nil {
		// Not a CIDR — try as bare IP (append /32 or /128).
		ip := net.ParseIP(allowedCIDR)
		if ip == nil {
			return fmt.Errorf("invalid IP condition: %s", allowedCIDR)
		}

		if clientIP != ip.String() {
			return fmt.Errorf("client IP %s not allowed", clientIP)
		}

		return nil
	}

	client := net.ParseIP(clientIP)
	if client == nil || !ipNet.Contains(client) {
		return fmt.Errorf("client IP %s not in allowed range %s", clientIP, allowedCIDR)
	}

	return nil
}

// extractClientIP returns the client's IP from RemoteAddr, stripping
// the port if present.
func extractClientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}

	return host
}

// requiresSigning reports whether the behaviour restricts viewer access to
// signers, through TrustedKeyGroups or TrustedSigners.
func requiresSigning(behavior *DefaultCacheBehavior) bool {
	if behavior == nil {
		return false
	}

	return behavior.TrustedKeyGroups != nil && behavior.TrustedKeyGroups.Enabled ||
		behavior.TrustedSigners != nil && behavior.TrustedSigners.Enabled
}
