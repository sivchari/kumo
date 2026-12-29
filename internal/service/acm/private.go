package acm

import (
	"context"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
)

// certificateTypePrivate is the type of a certificate a private CA issued.
const certificateTypePrivate = "PRIVATE"

// pemTypeCSR is the PEM block type of a certificate signing request.
const pemTypeCSR = "CERTIFICATE REQUEST"

// PrivateCA issues the certificates RequestCertificate asks of the private CAs
// of AWS Private CA.
type PrivateCA interface {
	// IssueCertificate has the CA of caARN sign the PEM certificate signing
	// request and returns the certificate and its chain as PEM. It returns a
	// *PrivateCAError when the CA does not issue it.
	IssueCertificate(ctx context.Context, caARN string, csr []byte) (certificate, chain string, err error)
}

// PrivateCAError is why a private CA did not issue a certificate. Reason is a
// FailureReason value of CertificateDetail.
type PrivateCAError struct {
	Reason string
}

func (e *PrivateCAError) Error() string {
	return "private CA did not issue the certificate: " + e.Reason
}

// SetPrivateCA gives RequestCertificate the private CAs it can request
// certificates from.
func (s *MemoryStorage) SetPrivateCA(ca PrivateCA) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.privateCA = ca
}

// issueByPrivateCA has the CA of cert issue it for names, with a new key. A
// refusal of the CA leaves cert FAILED, with its reason.
func (s *MemoryStorage) issueByPrivateCA(ctx context.Context, cert *Certificate, names []string) error {
	s.mu.RLock()
	ca := s.privateCA
	s.mu.RUnlock()

	if ca == nil {
		return invalidRequest("CertificateAuthorityArn is not supported without AWS Private CA")
	}

	key, err := s.newKey(cert.KeyAlgorithm)
	if err != nil {
		return err
	}

	der, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{
		Subject:  pkix.Name{CommonName: cert.DomainName},
		DNSNames: names,
	}, key)
	if err != nil {
		return fmt.Errorf("failed to create certificate signing request: %w", err)
	}

	certificate, chain, err := ca.IssueCertificate(ctx, cert.CertificateAuthorityArn, []byte(encodePEM(pemTypeCSR, der)))

	var refused *PrivateCAError
	if errors.As(err, &refused) {
		cert.Status, cert.FailureReason = statusFailed, refused.Reason

		return nil
	}

	if err != nil {
		return fmt.Errorf("failed to issue from the private CA: %w", err)
	}

	block, _ := pem.Decode([]byte(certificate))
	if block == nil {
		return errors.New("the private CA returned no PEM certificate")
	}

	leaf, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return fmt.Errorf("failed to parse the certificate of the private CA: %w", err)
	}

	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return fmt.Errorf("failed to marshal private key: %w", err)
	}

	issuedAt := cert.CreatedAt
	describeLeaf(cert, leaf)
	cert.Status = statusIssued
	cert.IssuedAt = &issuedAt
	cert.CertificateBody, cert.CertificateChain = certificate, chain
	cert.PrivateKey = encodePEM(pemTypePrivateKey, keyDER)

	return nil
}
