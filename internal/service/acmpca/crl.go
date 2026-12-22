package acmpca

import (
	"context"
	"crypto/rand"
	"crypto/x509"
	"errors"
	"fmt"
	"log/slog"
	"math/big"
	"path"
	"strings"
	"time"
)

// CRL object naming.
const (
	defaultCRLPath = "crl"
	crlExtension   = ".crl"
	crlContentType = "application/pkix-crl"
)

// crlObject is an encoded CRL and where it is stored.
type crlObject struct {
	bucket string
	key    string
	body   []byte
}

// crlEnabled returns the CRL configuration of a CA, or nil when CRLs are off.
func crlEnabled(ca *CertificateAuthority) *CrlConfiguration {
	rc := ca.RevocationConfiguration
	if rc == nil || rc.CrlConfiguration == nil || rc.CrlConfiguration.Enabled == nil || !*rc.CrlConfiguration.Enabled {
		return nil
	}

	return rc.CrlConfiguration
}

// crlKey returns the S3 key of the CRL of a CA: <path>/<CA ID>.crl.
func crlKey(caARN string, c *CrlConfiguration) string {
	_, id, _ := strings.Cut(caARN, "certificate-authority/")

	dir := defaultCRLPath
	if c.CustomPath != "" {
		dir = strings.Trim(c.CustomPath, "/")
	}

	return path.Join(dir, id+crlExtension)
}

// crlURL returns the CRL distribution point of the certificates a CA issues,
// or an empty string when they carry none.
func crlURL(ca *CertificateAuthority, region string) string {
	c := crlEnabled(ca)
	if c == nil {
		return ""
	}

	if ext := c.CrlDistributionPointExtensionConfiguration; ext != nil && ext.OmitExtension != nil && *ext.OmitExtension {
		return ""
	}

	host := c.CustomCname
	if host == "" {
		host = fmt.Sprintf("%s.s3.%s.amazonaws.com", c.S3BucketName, region)
	}

	return "http://" + host + "/" + crlKey(ca.Arn, c)
}

// publishCRL writes the current CRL of a CA to its bucket.
//
// As in AWS, where a failed CRL update is retried later, a failure does not
// fail the operation that changed the CA.
func (s *MemoryStorage) publishCRL(ctx context.Context, caARN string) {
	// Held across building and writing so that a CRL never overwrites a
	// newer one.
	s.crlMu.Lock()
	defer s.crlMu.Unlock()

	crl, objects, err := s.buildCRL(caARN)
	if err == nil && crl != nil {
		err = objects.PutObject(ctx, crl.bucket, crl.key, crlContentType, crl.body)
	}

	if err != nil {
		slog.WarnContext(ctx, "failed to publish CRL", "certificateAuthorityArn", caARN, "error", err)
	}
}

// buildCRL signs the CRL of a CA. It returns a nil CRL when the CA has none to
// publish.
func (s *MemoryStorage) buildCRL(caARN string) (*crlObject, ObjectStore, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	a, ok := s.Authorities[caARN]
	if !ok || a.Certificate == "" || s.objects == nil {
		return nil, nil, nil
	}

	// An expired CA revokes certificates but generates no CRL.
	if s.refreshLocked(a) || a.CA.Status == statusExpired {
		return nil, nil, nil
	}

	c := crlEnabled(&a.CA)
	if c == nil {
		return nil, nil, nil
	}

	body, err := signCRL(a, s.now().UTC(), time.Duration(*c.ExpirationInDays)*hoursPerDay*time.Hour)
	if err != nil {
		return nil, nil, err
	}

	return &crlObject{bucket: c.S3BucketName, key: crlKey(caARN, c), body: body}, s.objects, nil
}

// errNoCRLSign explains why a CA has no CRL.
var errNoCRLSign = errors.New("acmpca: the certificate of the certificate authority lacks the cRLSign key usage")

// canSignCRL reports whether clients accept a CRL signed with cert: a key
// usage extension, where there is one, has to include cRLSign (RFC 5280,
// 6.3.3).
//
// The API accepts a CA certificate without it and does not say what becomes of
// the CRL then. Such a CA publishes none, and the certificates it issues carry
// no distribution point for it.
func canSignCRL(cert *x509.Certificate) bool {
	return cert.KeyUsage == 0 || cert.KeyUsage&x509.KeyUsageCRLSign != 0
}

// signCRL returns the DER CRL of the unexpired certificates a CA revoked.
func signCRL(a *authority, now time.Time, lifetime time.Duration) ([]byte, error) {
	issuer, err := parseCertificatePEM(a.Certificate)
	if err != nil {
		return nil, err
	}

	key, err := parseKey(a.Key)
	if err != nil {
		return nil, err
	}

	if !canSignCRL(issuer) {
		return nil, errNoCRLSign
	}

	// CreateRevocationList demands the key usage and the key identifier even
	// of a certificate that carries neither, as an external CA may sign it.
	issuer.KeyUsage |= x509.KeyUsageCRLSign

	if len(issuer.SubjectKeyId) == 0 {
		if issuer.SubjectKeyId, err = subjectKeyID(key.Public()); err != nil {
			return nil, err
		}
	}

	list := &x509.RevocationList{
		SignatureAlgorithm: signingSpecs[a.CA.CertificateAuthorityConfiguration.SigningAlgorithm].algorithm,
		// AWS numbers CRLs with a millisecond timestamp.
		Number:     big.NewInt(now.UnixMilli()),
		ThisUpdate: now,
		NextUpdate: now.Add(lifetime),
	}

	for _, c := range a.sortedCerts() {
		if c.RevokedAt == nil || now.After(c.NotAfter) {
			continue
		}

		serial, ok := new(big.Int).SetString(c.Serial, 16)
		if !ok {
			continue
		}

		list.RevokedCertificateEntries = append(list.RevokedCertificateEntries, x509.RevocationListEntry{
			SerialNumber:   serial,
			RevocationTime: *c.RevokedAt,
			ReasonCode:     revocationReasons[c.RevocationReason],
		})
	}

	der, err := x509.CreateRevocationList(rand.Reader, list, issuer, key)
	if err != nil {
		return nil, fmt.Errorf("failed to create CRL: %w", err)
	}

	return der, nil
}
