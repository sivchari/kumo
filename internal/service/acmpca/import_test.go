package acmpca

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"math/big"
	"testing"
	"time"
)

// externalCA is a CA hosted outside the storage under test.
type externalCA struct {
	cert *x509.Certificate
	key  crypto.Signer
}

// newExternalCA self-signs a CA certificate for key.
func newExternalCA(t *testing.T, commonName string, key crypto.Signer) *externalCA {
	t.Helper()

	template := caTemplate(commonName, x509.KeyUsageCertSign|x509.KeyUsageCRLSign)

	der, err := x509.CreateCertificate(rand.Reader, template, template, key.Public(), key)
	if err != nil {
		t.Fatalf("self-sign %s: %v", commonName, err)
	}

	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatalf("parse %s: %v", commonName, err)
	}

	return &externalCA{cert: cert, key: key}
}

// caTemplate returns a CA certificate valid for a year.
func caTemplate(commonName string, usage x509.KeyUsage) *x509.Certificate {
	return &x509.Certificate{
		SerialNumber:          big.NewInt(time.Now().UnixNano()),
		Subject:               pkix.Name{CommonName: commonName},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().AddDate(1, 0, 0),
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              usage,
	}
}

// sign certifies the key of csr as a CA with the given key usage, returning
// the certificate in PEM.
func (ca *externalCA) sign(t *testing.T, csr []byte, usage x509.KeyUsage) []byte {
	t.Helper()

	request, err := parseCSR(csr)
	if err != nil {
		t.Fatalf("parse CSR: %v", err)
	}

	template := caTemplate(request.Subject.CommonName, usage)
	template.RawSubject = request.RawSubject

	der, err := x509.CreateCertificate(rand.Reader, template, ca.cert, request.PublicKey, ca.key)
	if err != nil {
		t.Fatalf("sign: %v", err)
	}

	return []byte(encodePEM(pemCertificate, der))
}

// pem returns the certificate of ca in PEM.
func (ca *externalCA) pem() []byte {
	return []byte(encodePEM(pemCertificate, ca.cert.Raw))
}

func newP256Key(t *testing.T) *ecdsa.PrivateKey {
	t.Helper()

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}

	return key
}

// newSubordinate creates a SUBORDINATE CA awaiting its certificate.
func newSubordinate(t *testing.T, s *MemoryStorage, crl *CrlConfiguration) string {
	t.Helper()

	in := &CreateCertificateAuthorityInput{
		CertificateAuthorityType: "SUBORDINATE",
		CertificateAuthorityConfiguration: &CertificateAuthorityConfiguration{
			KeyAlgorithm:     "EC_prime256v1",
			SigningAlgorithm: testSigningAlgorithm,
			Subject:          &ASN1Subject{CommonName: "subordinate"},
		},
	}
	if crl != nil {
		in.RevocationConfiguration = &RevocationConfiguration{CrlConfiguration: crl}
	}

	created, err := s.CreateCertificateAuthority(context.Background(), in)
	if err != nil {
		t.Fatalf("create: %v", err)
	}

	return created.CertificateAuthorityArn
}

// requireCode fails unless err is the API error with the given code.
func requireCode(t *testing.T, err error, code string) {
	t.Helper()

	var apiErr *Error
	if !errors.As(err, &apiErr) || apiErr.Code != code {
		t.Errorf("error = %v, want %s", err, code)
	}
}

// recordingStore is an object store that remembers the keys written to it.
type recordingStore struct{ keys []string }

func (*recordingStore) BucketExists(context.Context, string) (bool, error) { return true, nil }

func (r *recordingStore) PutObject(_ context.Context, _, key, _ string, _ []byte) error {
	r.keys = append(r.keys, key)

	return nil
}

func TestImportCertificateAuthorityCertificate_CRLSign(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		usage   x509.KeyUsage
		wantCRL bool
	}{
		{name: "cRLSign", usage: x509.KeyUsageCertSign | x509.KeyUsageCRLSign, wantCRL: true},
		{name: "no key usage extension", wantCRL: true},
		{name: "key usage without cRLSign", usage: x509.KeyUsageCertSign},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			s := NewMemoryStorage()
			store := &recordingStore{}
			s.SetObjectStore(store)

			enabled, expiration := true, int32(7)
			arn := newSubordinate(t, s, &CrlConfiguration{Enabled: &enabled, ExpirationInDays: &expiration, S3BucketName: "crl-bucket"})
			root := newExternalCA(t, "external root", newP256Key(t))

			if _, err := s.ImportCertificateAuthorityCertificate(context.Background(), &ImportCertificateAuthorityCertificateInput{
				CertificateAuthorityArn: arn,
				Certificate:             root.sign(t, csrOf(t, s, arn), tt.usage),
				CertificateChain:        root.pem(),
			}); err != nil {
				t.Fatalf("import: %v", err)
			}

			if got := len(store.keys) > 0; got != tt.wantCRL {
				t.Errorf("CRL published = %t, want %t", got, tt.wantCRL)
			}

			issued, err := s.IssueCertificate(context.Background(), &IssueCertificateInput{
				CertificateAuthorityArn: arn,
				Csr:                     newCSR(t, "leaf"),
				SigningAlgorithm:        testSigningAlgorithm,
				Validity:                days(1),
				ReturnValues:            returnValueCertificate,
			})
			if err != nil {
				t.Fatalf("issue: %v", err)
			}

			leaf, err := parseCertificatePEM(issued.Certificate)
			if err != nil {
				t.Fatalf("parse: %v", err)
			}

			if got := len(leaf.CRLDistributionPoints) > 0; got != tt.wantCRL {
				t.Errorf("distribution points = %v, want some %t", leaf.CRLDistributionPoints, tt.wantCRL)
			}
		})
	}
}

func TestImportCertificateAuthorityCertificate_IssuerName(t *testing.T) {
	t.Parallel()

	s := NewMemoryStorage()
	arn := newSubordinate(t, s, nil)
	root := newExternalCA(t, "external root", newP256Key(t))
	// The same key under another name verifies the signature, but does not
	// link the path.
	renamed := newExternalCA(t, "renamed root", root.key)
	certificate := root.sign(t, csrOf(t, s, arn), x509.KeyUsageCertSign|x509.KeyUsageCRLSign)
	in := &ImportCertificateAuthorityCertificateInput{
		CertificateAuthorityArn: arn,
		Certificate:             certificate,
		CertificateChain:        renamed.pem(),
	}

	_, err := s.ImportCertificateAuthorityCertificate(context.Background(), in)
	requireCode(t, err, errCertificateMismatch)

	in.CertificateChain = root.pem()
	if _, err := s.ImportCertificateAuthorityCertificate(context.Background(), in); err != nil {
		t.Errorf("import with the issuer's certificate: %v", err)
	}
}
