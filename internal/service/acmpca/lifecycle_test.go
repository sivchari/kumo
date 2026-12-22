package acmpca

import (
	"context"
	"testing"
	"time"
)

// importIssued imports a certificate the CA of arn issued as its own.
func importIssued(t *testing.T, s *MemoryStorage, arn, certificateARN string) {
	t.Helper()

	ctx := context.Background()

	got, err := s.GetCertificate(ctx, &GetCertificateInput{CertificateAuthorityArn: arn, CertificateArn: certificateARN})
	if err != nil {
		t.Fatalf("get certificate: %v", err)
	}

	if _, err := s.ImportCertificateAuthorityCertificate(ctx, &ImportCertificateAuthorityCertificateInput{
		CertificateAuthorityArn: arn,
		Certificate:             []byte(got.Certificate),
	}); err != nil {
		t.Fatalf("import: %v", err)
	}
}

// describeCA returns the CA of arn.
func describeCA(t *testing.T, s *MemoryStorage, arn string) *CertificateAuthority {
	t.Helper()

	out, err := s.DescribeCertificateAuthority(context.Background(), &DescribeCertificateAuthorityInput{CertificateAuthorityArn: arn})
	if err != nil {
		t.Fatalf("describe: %v", err)
	}

	return out.CertificateAuthority
}

// csrOf returns the CSR of the CA of arn.
func csrOf(t *testing.T, s *MemoryStorage, arn string) []byte {
	t.Helper()

	out, err := s.GetCertificateAuthorityCsr(context.Background(), &GetCertificateAuthorityCsrInput{CertificateAuthorityArn: arn})
	if err != nil {
		t.Fatalf("get CSR: %v", err)
	}

	return []byte(out.Csr)
}

func TestMemoryStorage_FarFutureCertificate(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	before := NewMemoryStorage(WithDataDir(dir))
	arn, _ := newRootCertificate(t, before)
	endDate := int64(99991231235959)
	importIssued(t, before, arn, issueRoot(t, before, arn, csrOf(t, before, arn), &Validity{Type: validityEndDate, Value: &endDate}))

	want := time.Date(9999, time.December, 31, 23, 59, 59, 0, time.UTC)

	if got := time.Time(*describeCA(t, before, arn).NotAfter); !got.Equal(want) {
		t.Fatalf("NotAfter = %s", got)
	}

	if err := before.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	after := NewMemoryStorage(WithDataDir(dir))

	t.Cleanup(func() { _ = after.Close() })

	ca := describeCA(t, after, arn)
	if got := time.Time(*ca.NotAfter); ca.Status != statusActive || !got.Equal(want) {
		t.Errorf("after a restart: status %s, NotAfter %s", ca.Status, got.UTC())
	}
}
