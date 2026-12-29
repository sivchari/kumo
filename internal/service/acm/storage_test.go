package acm

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"errors"
	"math/big"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// validationEmail is the EMAIL validation method, which keeps a requested
// certificate pending.
const validationEmail = "EMAIL"

func requireCode(t *testing.T, err error, want string) {
	t.Helper()

	var acmErr *Error
	if !errors.As(err, &acmErr) {
		t.Fatalf("error: got %v, want code %s", err, want)
	}

	if acmErr.Code != want {
		t.Fatalf("error code: got %s, want %s", acmErr.Code, want)
	}
}

// fakeClock is a settable clock for MemoryStorage.now.
type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *fakeClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()

	return c.t
}

func (c *fakeClock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.t = c.t.Add(d)
}

// newClockedStorage returns a storage whose clock starts at a fixed time
// and that keeps DNS-validated certificates pending for delay.
func newClockedStorage(delay time.Duration) (*MemoryStorage, *fakeClock) {
	clock := &fakeClock{t: time.Date(2026, 11, 1, 9, 0, 0, 0, time.UTC)}
	store := NewMemoryStorage(WithDNSValidationDelay(delay))
	store.now = clock.now

	return store, clock
}

// selfSignedPEM returns a certificate of the key as PEM, with the usages of
// template, valid for an hour before and after at.
func selfSignedPEM(t *testing.T, key crypto.Signer, template *x509.Certificate, at time.Time) []byte {
	t.Helper()

	template.SerialNumber = big.NewInt(1)
	template.Subject = pkix.Name{CommonName: "unit.example.com"}
	template.NotBefore = at.Add(-time.Hour)
	template.NotAfter = at.Add(time.Hour)

	der, err := x509.CreateCertificate(rand.Reader, template, template, key.Public(), key)
	if err != nil {
		t.Fatal(err)
	}

	return []byte(encodePEM(pemTypeCertificate, der))
}

// importSelfSigned imports a self-signed certificate of a new ECDSA key that
// is valid at at.
func importSelfSigned(t *testing.T, store *MemoryStorage, at time.Time) *Certificate {
	t.Helper()

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}

	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}

	cert, err := store.ImportCertificate(t.Context(), &ImportCertificateInput{
		Certificate: selfSignedPEM(t, key, &x509.Certificate{KeyUsage: x509.KeyUsageDigitalSignature}, at),
		PrivateKey:  []byte(encodePEM(pemTypePrivateKey, keyDER)),
	})
	if err != nil {
		t.Fatal(err)
	}

	return cert
}

// TestImportCertificate_Clock imports at the time of the storage's clock: a
// certificate valid then is taken and dated then.
func TestImportCertificate_Clock(t *testing.T) {
	t.Parallel()

	store, clock := newClockedStorage(0)
	clock.advance(-30 * 24 * time.Hour)

	cert := importSelfSigned(t, store, clock.now())

	if !cert.CreatedAt.Equal(clock.now()) || cert.ImportedAt == nil || !cert.ImportedAt.Equal(clock.now()) {
		t.Errorf("CreatedAt %v ImportedAt %v, want %v", cert.CreatedAt, cert.ImportedAt, clock.now())
	}
}

// TestMemoryStorage_Restart closes a service with a data directory and opens
// the directory again a day later: certificates keep their material and tags,
// and one whose material was not generated yet gets one its chain verifies.
func TestMemoryStorage_Restart(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	dir := t.TempDir()
	store := NewMemoryStorage(WithDataDir(dir))

	request := func(tags ...Tag) string {
		cert, err := store.RequestCertificate(ctx, &RequestCertificateInput{
			DomainName: "restart.example.com", KeyAlgorithm: keyAlgorithmECPrime256v1, Tags: tags,
		})
		if err != nil {
			t.Fatalf("RequestCertificate: %v", err)
		}

		return cert.CertificateArn
	}

	generated := request(Tag{Key: "env", Value: "restart"})
	ungenerated := request()

	want, err := store.GetCertificate(ctx, generated)
	if err != nil {
		t.Fatalf("GetCertificate: %v", err)
	}

	if err := New(store).Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	restarted := NewMemoryStorage(WithDataDir(dir))
	restarted.now = func() time.Time { return time.Now().Add(24 * time.Hour) }

	t.Cleanup(func() { _ = restarted.Close() })

	got, err := restarted.GetCertificate(ctx, generated)
	if err != nil {
		t.Fatalf("GetCertificate after the restart: %v", err)
	}

	if got.CertificateBody != want.CertificateBody || got.CertificateChain != want.CertificateChain {
		t.Error("certificate material changed across the restart")
	}

	if !slices.Equal(got.Tags, want.Tags) {
		t.Errorf("tags after the restart %v, want %v", got.Tags, want.Tags)
	}

	later, err := restarted.GetCertificate(ctx, ungenerated)
	if err != nil {
		t.Fatalf("GetCertificate of a certificate without material: %v", err)
	}

	leaf := parsePEMCertificate(t, later.CertificateBody)
	roots := x509.NewCertPool()
	roots.AddCert(parsePEMCertificate(t, later.CertificateChain))

	// The certificate was issued before the CA of this run existed.
	if _, err := leaf.Verify(x509.VerifyOptions{Roots: roots, CurrentTime: leaf.NotBefore}); err != nil {
		t.Errorf("verify against the chain: %v", err)
	}
}

// duplicateTagSnapshot is a snapshot saved before kumo checked tags: the
// certificate holds the key env twice.
const duplicateTagSnapshot = `{"certificates":{
"arn:aws:acm:us-east-1:000000000000:certificate/dup":{
  "CertificateArn":"arn:aws:acm:us-east-1:000000000000:certificate/dup",
  "DomainName":"dup.example.com","Status":"PENDING_VALIDATION","Type":"AMAZON_ISSUED",
  "Tags":[{"Key":"env","Value":"dev"},{"Key":"team","Value":"web"},{"Key":"env","Value":"prod"}]}
}}`

// TestTags_DuplicateKeysFromSnapshot loads a certificate holding a tag key
// twice: the key is listed once, with its last value, and a later tagging
// call updates that one entry.
func TestTags_DuplicateKeysFromSnapshot(t *testing.T) {
	t.Parallel()

	const (
		arn    = "arn:aws:acm:us-east-1:000000000000:certificate/dup"
		envKey = "env"
	)

	store := NewMemoryStorage()
	if err := json.Unmarshal([]byte(duplicateTagSnapshot), store); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	ctx := t.Context()
	team := Tag{Key: "team", Value: "web"}

	loaded, err := store.ListTagsForCertificate(ctx, arn)
	if err != nil {
		t.Fatalf("ListTagsForCertificate: %v", err)
	}

	if want := []Tag{{envKey, "prod"}, team}; !slices.Equal(loaded, want) {
		t.Errorf("loaded tags %v, want %v", loaded, want)
	}

	// A certificate stored with a key twice, as before the load normalized
	// it, is updated in one entry too.
	store.Certificates[arn].Tags = []Tag{{envKey, "dev"}, team, {envKey, "prod"}}

	if err := store.AddTagsToCertificate(ctx, arn, []Tag{{envKey, "stage"}, {"owner", "alice"}}); err != nil {
		t.Fatalf("AddTagsToCertificate: %v", err)
	}

	added, err := store.ListTagsForCertificate(ctx, arn)
	if err != nil {
		t.Fatalf("ListTagsForCertificate: %v", err)
	}

	if want := []Tag{{envKey, "stage"}, team, {"owner", "alice"}}; !slices.Equal(added, want) {
		t.Errorf("tags after AddTagsToCertificate %v, want %v", added, want)
	}
}

// olderSnapshot returns a snapshot as a kumo saved it before it described
// certificates by their material: every one RSA_2048, without usages, under a
// placeholder name and with an IssuedAt.
func olderSnapshot(t *testing.T, store *MemoryStorage) []byte {
	t.Helper()

	for _, cert := range store.Certificates {
		cert.KeyAlgorithm = keyAlgorithmRSA2048
		cert.KeyUsages, cert.ExtendedKeyUsages = nil, nil
		cert.DomainName, cert.Subject = "imported.example.com", "CN=imported.example.com"
		cert.IssuedAt = cert.ImportedAt
	}

	data, err := store.MarshalJSON()
	if err != nil {
		t.Fatal(err)
	}

	return data
}

// TestUnmarshalJSON_DescribesImportedCertificates loads certificates imported
// before kumo read them: they are described from their certificate. One of a
// key type ACM does not have, which could be imported then, has no
// KeyAlgorithm and is listed only when no key type is named.
func TestUnmarshalJSON_DescribesImportedCertificates(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	written := NewMemoryStorage()

	_, edKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}

	ec := importSelfSigned(t, written, time.Now()).CertificateArn
	edwards := importSelfSigned(t, written, time.Now()).CertificateArn
	written.Certificates[edwards].CertificateBody = string(selfSignedPEM(t, edKey, &x509.Certificate{}, time.Now()))

	loaded := NewMemoryStorage()
	if err := loaded.UnmarshalJSON(olderSnapshot(t, written)); err != nil {
		t.Fatal(err)
	}

	got, err := loaded.DescribeCertificate(ctx, ec)
	if err != nil {
		t.Fatal(err)
	}

	if want := []KeyUsage{{Name: "DIGITAL_SIGNATURE"}}; got.KeyAlgorithm != keyAlgorithmECPrime256v1 || !slices.Equal(got.KeyUsages, want) {
		t.Errorf("loaded KeyAlgorithm %s and usages %v, want %s and %v", got.KeyAlgorithm, got.KeyUsages, keyAlgorithmECPrime256v1, want)
	}

	if got.DomainName != "unit.example.com" || got.Subject != "CN=unit.example.com" || got.IssuedAt != nil {
		t.Errorf("loaded DomainName %s Subject %s IssuedAt %v, want those of the certificate and none",
			got.DomainName, got.Subject, got.IssuedAt)
	}

	if got := listedARNs(t, loaded); !slices.Equal(got, []string{edwards}) {
		t.Errorf("listed by default %v, want the certificate without a KeyAlgorithm", got)
	}

	if got := listedARNs(t, loaded, WithKeyTypes([]string{keyAlgorithmRSA2048})); len(got) != 0 {
		t.Errorf("RSA_2048 certificates %v, want none", got)
	}
}

// listedARNs returns the ARNs ListCertificates answers with.
func listedARNs(t *testing.T, store *MemoryStorage, opts ...ListOption) []string {
	t.Helper()

	certs, _, err := store.ListCertificates(t.Context(), nil, 0, "", opts...)
	if err != nil {
		t.Fatal(err)
	}

	arns := make([]string, 0, len(certs))
	for _, cert := range certs {
		arns = append(arns, cert.CertificateArn)
	}

	return arns
}

// TestNewMemoryStorage_RegionFromEnv checks that certificate ARNs carry the
// region from AWS_DEFAULT_REGION, and us-east-1 when it is empty.
func TestNewMemoryStorage_RegionFromEnv(t *testing.T) {
	for _, tc := range []struct{ env, wantRegion string }{
		{"eu-west-1", "eu-west-1"},
		{"", "us-east-1"},
	} {
		t.Setenv("AWS_DEFAULT_REGION", tc.env)

		requested, err := NewMemoryStorage().RequestCertificate(t.Context(), &RequestCertificateInput{
			DomainName:       "region.example.com",
			ValidationMethod: validationEmail,
		})
		if err != nil {
			t.Fatalf("RequestCertificate: %v", err)
		}

		if want := "arn:aws:acm:" + tc.wantRegion + ":"; !strings.HasPrefix(requested.CertificateArn, want) {
			t.Errorf("ARN %s, want prefix %s", requested.CertificateArn, want)
		}
	}
}

// assertPendingDNS checks that the certificate under arn is
// PENDING_VALIDATION with a validation record per domain, and that
// GetCertificate refuses it.
func assertPendingDNS(t *testing.T, store *MemoryStorage, arn, when string) {
	t.Helper()

	got, err := store.DescribeCertificate(t.Context(), arn)
	if err != nil {
		t.Fatalf("DescribeCertificate: %v", err)
	}

	if got.Status != statusPendingValidation || got.IssuedAt != nil {
		t.Errorf("%s: Status %s IssuedAt %v, want PENDING_VALIDATION and no IssuedAt", when, got.Status, got.IssuedAt)
	}

	for _, dv := range got.DomainValidationOptions {
		if dv.ValidationStatus != statusPendingValidation || dv.ResourceRecord == nil {
			t.Errorf("%s: %s ValidationStatus %s record %v, want PENDING_VALIDATION with a record",
				when, dv.DomainName, dv.ValidationStatus, dv.ResourceRecord)
		}
	}

	_, err = store.GetCertificate(t.Context(), arn)
	requireCode(t, err, errRequestPending)
}

// assertIssuedAt checks that cert is ISSUED as of issuedAt, with every
// domain's validation succeeded.
func assertIssuedAt(t *testing.T, cert *Certificate, issuedAt time.Time) {
	t.Helper()

	if cert.Status != statusIssued || cert.IssuedAt == nil || !cert.IssuedAt.Equal(issuedAt) {
		t.Errorf("Status %s IssuedAt %v, want ISSUED at %v", cert.Status, cert.IssuedAt, issuedAt)
	}

	for _, dv := range cert.DomainValidationOptions {
		if dv.ValidationStatus != validationStatusSuccess {
			t.Errorf("%s ValidationStatus %s, want SUCCESS", dv.DomainName, dv.ValidationStatus)
		}
	}
}

// TestDNSValidationDelay checks that with a delay a DNS-validated
// certificate stays PENDING_VALIDATION, with its validation records, until
// the delay passes, and is then ISSUED to whichever operation reads it first.
func TestDNSValidationDelay(t *testing.T) {
	t.Parallel()

	const delay = 10 * time.Minute

	store, clock := newClockedStorage(delay)
	ctx := t.Context()

	request := func() *Certificate {
		requested, err := store.RequestCertificate(ctx, &RequestCertificateInput{
			DomainName:              "delayed.example.com",
			SubjectAlternativeNames: []string{"*.delayed.example.com"},
		})
		if err != nil {
			t.Fatalf("RequestCertificate: %v", err)
		}

		return requested
	}

	described, got := request(), request()

	assertPendingDNS(t, store, described.CertificateArn, "on request")

	clock.advance(delay - time.Second)
	assertPendingDNS(t, store, described.CertificateArn, "just before the delay passes")

	clock.advance(time.Second)

	first, err := store.DescribeCertificate(ctx, described.CertificateArn)
	if err != nil {
		t.Fatalf("DescribeCertificate: %v", err)
	}

	assertIssuedAt(t, first, described.CreatedAt.Add(delay))

	if _, err := store.GetCertificate(ctx, got.CertificateArn); err != nil {
		t.Errorf("GetCertificate as the first read after the delay: %v", err)
	}

	listed := request()

	clock.advance(delay)

	certs, _, err := store.ListCertificates(ctx, []string{statusPendingValidation}, 0, "")
	if err != nil || len(certs) != 0 {
		t.Errorf("ListCertificates PENDING_VALIDATION after the delay of %s: %d certificates, %v", listed.CertificateArn, len(certs), err)
	}

	if described.Status != statusPendingValidation || described.DomainValidationOptions[0].ValidationStatus != statusPendingValidation {
		t.Error("issuing the certificate changed the copy RequestCertificate returned")
	}
}

// preIssuingSnapshot is a snapshot saved by a kumo that left every
// requested certificate PENDING_VALIDATION: one DNS-validated, with a
// KeyAlgorithm RequestCertificate no longer takes, and one email-validated.
const preIssuingSnapshot = `{"certificates":{
"arn:aws:acm:us-east-1:000000000000:certificate/dns":{
  "CertificateArn":"arn:aws:acm:us-east-1:000000000000:certificate/dns",
  "DomainName":"old-dns.example.com","Status":"PENDING_VALIDATION","Type":"AMAZON_ISSUED",
  "KeyAlgorithm":"EC_secp521r1","Serial":"00112233445566778899aabbccddeeff","CreatedAt":"2026-10-01T00:00:00Z",
  "DomainValidationOptions":[{"DomainName":"old-dns.example.com","ValidationDomain":"old-dns.example.com",
    "ValidationStatus":"PENDING_VALIDATION","ValidationMethod":"DNS",
    "ResourceRecord":{"Name":"_acme-challenge.old-dns.example.com","Type":"CNAME","Value":"_0a1b2c3d.acm-validations.aws."}}]},
"arn:aws:acm:us-east-1:000000000000:certificate/email":{
  "CertificateArn":"arn:aws:acm:us-east-1:000000000000:certificate/email",
  "DomainName":"old-email.example.com","Status":"PENDING_VALIDATION","Type":"AMAZON_ISSUED",
  "KeyAlgorithm":"RSA_2048","CreatedAt":"2026-10-01T00:00:00Z",
  "DomainValidationOptions":[{"DomainName":"old-email.example.com","ValidationDomain":"old-email.example.com",
    "ValidationStatus":"PENDING_VALIDATION","ValidationMethod":"EMAIL"}]}
}}`

// TestUnmarshalJSON_IssuesPendingDNSCertificates loads a snapshot saved
// before DNS-validated certificates were issued: its DNS-validated
// certificate is issued on load, as if it had been requested with the
// current delay, and its email-validated one stays pending.
func TestUnmarshalJSON_IssuesPendingDNSCertificates(t *testing.T) {
	t.Parallel()

	const (
		dnsARN   = "arn:aws:acm:us-east-1:000000000000:certificate/dns"
		emailARN = "arn:aws:acm:us-east-1:000000000000:certificate/email"
	)

	createdAt := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)

	cases := []struct {
		name       string
		delay      time.Duration
		wantIssued bool
	}{
		{"delay passed since the request", time.Hour, true},
		{"delay not passed yet", 90 * 24 * time.Hour, false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			store, _ := newClockedStorage(tc.delay)
			if err := json.Unmarshal([]byte(preIssuingSnapshot), store); err != nil {
				t.Fatalf("unmarshal: %v", err)
			}

			// Inspect the stored certificates directly, so only the load
			// itself can have issued them.
			dns := store.Certificates[dnsARN]

			if got := dns.Status == statusIssued; got != tc.wantIssued {
				t.Fatalf("DNS certificate Status %s, want issued=%v", dns.Status, tc.wantIssued)
			}

			if email := store.Certificates[emailARN]; email.Status != statusPendingValidation {
				t.Errorf("email certificate Status %s, want PENDING_VALIDATION", email.Status)
			}

			// The snapshot holds no alternative names, which the domain is one of.
			if want := []string{"old-dns.example.com"}; !slices.Equal(dns.SubjectAlternativeNames, want) {
				t.Errorf("SubjectAlternativeNames %q, want %q", dns.SubjectAlternativeNames, want)
			}

			if !tc.wantIssued {
				return
			}

			assertIssuedAt(t, dns, createdAt.Add(tc.delay))

			got, err := store.GetCertificate(t.Context(), dnsARN)
			if err != nil {
				t.Fatalf("GetCertificate: %v", err)
			}

			leaf := parsePEMCertificate(t, got.CertificateBody)
			if key, ok := leaf.PublicKey.(*ecdsa.PublicKey); !ok || key.Curve != elliptic.P521() {
				t.Errorf("public key %T, want an ECDSA key on P-521", leaf.PublicKey)
			}
		})
	}
}

// TestRequestCertificate_TokenExpires repeats an IdempotencyToken: it stands
// for its certificate for an hour.
func TestRequestCertificate_TokenExpires(t *testing.T) {
	t.Parallel()

	store, clock := newClockedStorage(0)

	request := func() string {
		cert, err := store.RequestCertificate(t.Context(), &RequestCertificateInput{
			DomainName: "token.example.com", IdempotencyToken: "token",
		})
		if err != nil {
			t.Fatalf("RequestCertificate: %v", err)
		}

		return cert.CertificateArn
	}

	first := request()

	clock.advance(time.Hour)

	if got := request(); got != first {
		t.Errorf("after an hour the token requested %s, want %s", got, first)
	}

	clock.advance(time.Second)

	if got := request(); got == first {
		t.Error("past its hour the token still returned its certificate")
	}
}

func TestDNSValidationDelayFromEnv(t *testing.T) {
	t.Parallel()

	cases := []struct {
		value  string
		want   time.Duration
		wantOK bool
	}{
		{"", 0, false},
		{"30s", 30 * time.Second, true},
		{"0", 0, true},
		{"soon", 0, false},
		{"-5s", 0, false},
	}

	for _, tc := range cases {
		got, ok := dnsValidationDelay(tc.value)
		if got != tc.want || ok != tc.wantOK {
			t.Errorf("dnsValidationDelay(%q) = %v, %v; want %v, %v", tc.value, got, ok, tc.want, tc.wantOK)
		}
	}
}
