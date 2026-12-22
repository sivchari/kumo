package acmpca

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// testSigningAlgorithm signs with the P-256 keys the tests use.
const testSigningAlgorithm = "SHA256WITHECDSA"

// newRootCertificate creates a ROOT CA in s and self-signs its certificate.
func newRootCertificate(t *testing.T, s *MemoryStorage) (arn, certificateARN string) {
	t.Helper()

	ctx := context.Background()

	created, err := s.CreateCertificateAuthority(ctx, &CreateCertificateAuthorityInput{
		CertificateAuthorityType: "ROOT",
		CertificateAuthorityConfiguration: &CertificateAuthorityConfiguration{
			KeyAlgorithm:     keyAlgEC256,
			SigningAlgorithm: testSigningAlgorithm,
			Subject:          &ASN1Subject{CommonName: "persisted root"},
		},
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}

	arn = created.CertificateAuthorityArn

	csr, err := s.GetCertificateAuthorityCsr(ctx, &GetCertificateAuthorityCsrInput{CertificateAuthorityArn: arn})
	if err != nil {
		t.Fatalf("get CSR: %v", err)
	}

	return arn, issueRoot(t, s, arn, []byte(csr.Csr), days(30))
}

// days returns a validity of n days.
func days(n int64) *Validity {
	return &Validity{Type: validityDays, Value: &n}
}

// issueRoot issues a root certificate for csr from the CA of arn.
func issueRoot(t *testing.T, s *MemoryStorage, arn string, csr []byte, validity *Validity) string {
	t.Helper()

	issued, err := s.IssueCertificate(context.Background(), &IssueCertificateInput{
		CertificateAuthorityArn: arn,
		Csr:                     csr,
		SigningAlgorithm:        testSigningAlgorithm,
		TemplateArn:             "arn:aws:acm-pca:::template/RootCACertificate/V1",
		Validity:                validity,
	})
	if err != nil {
		t.Fatalf("issue: %v", err)
	}

	return issued.CertificateArn
}

func TestMemoryStorage_Persistence(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	dir := t.TempDir()
	before := NewMemoryStorage(WithDataDir(dir))
	arn, certificateARN := newRootCertificate(t, before)
	get := &GetCertificateInput{CertificateAuthorityArn: arn, CertificateArn: certificateARN}

	want, err := before.GetCertificate(ctx, get)
	if err != nil {
		t.Fatalf("get certificate: %v", err)
	}

	csr, err := before.GetCertificateAuthorityCsr(ctx, &GetCertificateAuthorityCsrInput{CertificateAuthorityArn: arn})
	if err != nil {
		t.Fatalf("get CSR: %v", err)
	}

	if err := before.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	after := NewMemoryStorage(WithDataDir(dir))

	t.Cleanup(func() { _ = after.Close() })

	got, err := after.GetCertificate(ctx, get)
	if err != nil {
		t.Fatalf("get certificate after restart: %v", err)
	}

	if got.Certificate != want.Certificate {
		t.Error("the certificate changed across a restart")
	}

	// Signing again needs the private key to have been restored.
	issueRoot(t, after, arn, []byte(csr.Csr), days(30))
}

func TestMemoryStorage_ExpiredTokens(t *testing.T) {
	t.Parallel()

	s := NewMemoryStorage()
	start := time.Now()
	clock := start
	s.now = func() time.Time { return clock }

	create := func(token string) string {
		created, err := s.CreateCertificateAuthority(context.Background(), &CreateCertificateAuthorityInput{
			CertificateAuthorityType: "ROOT",
			CertificateAuthorityConfiguration: &CertificateAuthorityConfiguration{
				KeyAlgorithm:     keyAlgEC256,
				SigningAlgorithm: testSigningAlgorithm,
				Subject:          &ASN1Subject{CommonName: token},
			},
			IdempotencyToken: token,
		})
		if err != nil {
			t.Fatalf("create: %v", err)
		}

		return created.CertificateAuthorityArn
	}

	arn := create("create-token")
	if _, err := s.IssueCertificate(context.Background(), &IssueCertificateInput{
		CertificateAuthorityArn: arn,
		Csr:                     csrOf(t, s, arn),
		SigningAlgorithm:        testSigningAlgorithm,
		TemplateArn:             "arn:aws:acm-pca:::template/RootCACertificate/V1",
		Validity:                days(1),
		IdempotencyToken:        "issue-token",
	}); err != nil {
		t.Fatalf("issue: %v", err)
	}

	snapshot := func() string {
		data, err := s.MarshalJSON()
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}

		return string(data)
	}

	clock = start.Add(idempotencyWindow)

	if got := snapshot(); !strings.Contains(got, `"create-token"`) || !strings.Contains(got, `"issue-token"`) {
		t.Error("a token was forgotten within its window")
	}

	clock = start.Add(idempotencyWindow + time.Second)

	if got := snapshot(); strings.Contains(got, `"create-token":`) || strings.Contains(got, `"issue-token":`) {
		t.Error("an expired token is still in the snapshot")
	}

	if create("create-token") == arn {
		t.Error("an expired token returned the old certificate authority")
	}
}

func TestMemoryStorage_SnapshotPermissions(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	s := NewMemoryStorage(WithDataDir(dir))
	newRootCertificate(t, s)

	if err := s.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	files := 0

	err := filepath.WalkDir(dir, func(path string, entry os.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}

		info, err := os.Stat(path)
		if err != nil {
			return fmt.Errorf("stat snapshot: %w", err)
		}

		files++

		// The snapshot holds private keys.
		if perm := info.Mode().Perm(); perm&0o077 != 0 {
			t.Errorf("%s is accessible to others: %o", path, perm)
		}

		return nil
	})
	if err != nil {
		t.Fatalf("walk: %v", err)
	}

	if files == 0 {
		t.Error("no snapshot was written")
	}
}
