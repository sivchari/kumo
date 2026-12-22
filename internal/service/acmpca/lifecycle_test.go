package acmpca

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"strconv"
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

// endDate returns a validity ending at t.
func endDate(t time.Time) *Validity {
	value, _ := strconv.ParseInt(t.UTC().Format(endDateGeneralizedLayout), 10, 64)

	return &Validity{Type: validityEndDate, Value: &value}
}

// activeRoot creates a ROOT CA with an imported certificate of the given
// validity.
func activeRoot(t *testing.T, s *MemoryStorage, validity *Validity) string {
	t.Helper()

	arn, _ := newRootCertificate(t, s)
	importIssued(t, s, arn, issueRoot(t, s, arn, csrOf(t, s, arn), validity))

	return arn
}

// newCSR returns a CSR for a new key.
func newCSR(t *testing.T, commonName string) []byte {
	t.Helper()

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}

	der, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{Subject: pkix.Name{CommonName: commonName}}, key)
	if err != nil {
		t.Fatalf("create CSR: %v", err)
	}

	return []byte(encodePEM("CERTIFICATE REQUEST", der))
}

// issueFrom issues a certificate for a new key from the CA of arn.
func issueFrom(t *testing.T, s *MemoryStorage, arn, template string, validity *Validity) error {
	t.Helper()

	_, err := s.IssueCertificate(context.Background(), &IssueCertificateInput{
		CertificateAuthorityArn: arn,
		Csr:                     newCSR(t, "child"),
		SigningAlgorithm:        testSigningAlgorithm,
		TemplateArn:             "arn:aws:acm-pca:::template/" + template + "/V1",
		Validity:                validity,
	})

	return err
}

func TestIssueCertificate_EndsWithIssuer(t *testing.T) {
	t.Parallel()

	s := NewMemoryStorage()
	end := time.Now().UTC().AddDate(1, 0, 0).Truncate(time.Second)
	arn := activeRoot(t, s, endDate(end))

	tests := []struct {
		name     string
		template string
		end      time.Time
		wantErr  bool
	}{
		{name: "end entity ending with the issuer", template: "EndEntityCertificate", end: end},
		{name: "end entity outliving the issuer", template: "EndEntityCertificate", end: end.Add(time.Second), wantErr: true},
		{name: "CA ending before the issuer", template: "SubordinateCACertificate_PathLen0", end: end.Add(-time.Second)},
		{name: "CA ending with the issuer", template: "SubordinateCACertificate_PathLen0", end: end, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			err := issueFrom(t, s, arn, tt.template, endDate(tt.end))
			if (err != nil) != tt.wantErr {
				t.Errorf("error = %v, want error %t", err, tt.wantErr)
			}
		})
	}
}

// expiredRoot returns a storage holding a ROOT CA whose certificate has
// expired, after prepare changed the still valid CA.
func expiredRoot(t *testing.T, prepare func(s *MemoryStorage, arn string)) (*MemoryStorage, string) {
	t.Helper()

	s := NewMemoryStorage()
	start := time.Now()
	clock := start
	s.now = func() time.Time { return clock }

	arn := activeRoot(t, s, days(1))
	prepare(s, arn)

	clock = start.AddDate(0, 0, 2)

	if status := describeCA(t, s, arn).Status; status != statusExpired {
		t.Fatalf("status = %s, want %s", status, statusExpired)
	}

	return s, arn
}

// disable disables the CA of arn.
func disable(t *testing.T, s *MemoryStorage, arn string) {
	t.Helper()

	if _, err := s.UpdateCertificateAuthority(context.Background(), &UpdateCertificateAuthorityInput{
		CertificateAuthorityArn: arn,
		Status:                  statusDisabled,
	}); err != nil {
		t.Fatalf("disable: %v", err)
	}
}

func TestIssueCertificate_RenewExpiredRoot(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		disabled bool
		want     string
	}{
		{name: "active before it expired", want: statusActive},
		{name: "disabled before it expired", disabled: true, want: statusDisabled},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			s, arn := expiredRoot(t, func(s *MemoryStorage, arn string) {
				if tt.disabled {
					disable(t, s, arn)
				}
			})

			requireCode(t, issueFrom(t, s, arn, "EndEntityCertificate", days(1)), errInvalidState)
			importIssued(t, s, arn, issueRoot(t, s, arn, csrOf(t, s, arn), days(30)))

			if status := describeCA(t, s, arn).Status; status != tt.want {
				t.Errorf("status after the renewal = %s, want %s", status, tt.want)
			}
		})
	}
}

func TestMemoryStorage_FarFutureCertificate(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	before := NewMemoryStorage(WithDataDir(dir))
	want := time.Date(9999, time.December, 31, 23, 59, 59, 0, time.UTC)
	arn := activeRoot(t, before, endDate(want))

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
