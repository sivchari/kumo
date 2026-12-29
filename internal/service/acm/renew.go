package acm

import (
	"context"
	"fmt"
	"time"
)

// RenewalStatus values of a renewal.
const (
	renewalSuccess = "SUCCESS"
	renewalFailed  = "FAILED"
)

// Renewal is the outcome of the last renewal of a certificate.
type Renewal struct {
	Status        string
	FailureReason string
	UpdatedAt     time.Time
}

// RenewCertificate has the private CA of an exported private certificate issue
// it again, for a new key. It completes before it returns: the outcome is the
// RenewalSummary of the certificate, and a renewal the CA refuses leaves the
// certificate as it was.
// https://docs.aws.amazon.com/acm/latest/APIReference/API_RenewCertificate.html
func (s *MemoryStorage) RenewCertificate(ctx context.Context, arn string) error {
	cert, err := s.DescribeCertificate(ctx, arn)
	if err != nil {
		return err
	}

	switch {
	case cert.Type != certificateTypePrivate:
		return invalidRequest(fmt.Sprintf(
			"Certificate ARN %s is for a public or imported certificate and not eligible for the Renew Certificate API", arn))
	case !cert.Exported:
		return invalidRequest(fmt.Sprintf(
			"Certificate ARN %s has not been exported so it is not eligible for the Renew Certificate API.", arn))
	}

	// issueByPrivateCA works on the copy, which starts from the time of the
	// renewal.
	renewed := cert.clone()
	renewed.CreatedAt = s.now()

	if err := s.issueByPrivateCA(ctx, renewed, renewed.SubjectAlternativeNames); err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	stored, ok := s.Certificates[arn]
	if !ok {
		return certificateNotFound(arn)
	}

	stored.Renewal = &Renewal{Status: renewalSuccess, UpdatedAt: s.now()}

	if renewed.Status == statusFailed {
		stored.Renewal.Status, stored.Renewal.FailureReason = renewalFailed, renewed.FailureReason
	} else {
		stored.takeIssued(renewed)
	}

	s.saveLocked()

	return nil
}

// takeIssued replaces what c holds of its issued certificate with that of from.
func (c *Certificate) takeIssued(from *Certificate) {
	c.Serial, c.Subject, c.Issuer, c.SignatureAlgorithm = from.Serial, from.Subject, from.Issuer, from.SignatureAlgorithm
	c.NotBefore, c.NotAfter, c.IssuedAt = from.NotBefore, from.NotAfter, from.IssuedAt
	c.KeyUsages, c.ExtendedKeyUsages = from.KeyUsages, from.ExtendedKeyUsages
	c.CertificateBody, c.CertificateChain, c.PrivateKey = from.CertificateBody, from.CertificateChain, from.PrivateKey
}

// renewalSummary returns what DescribeCertificate reports of the last renewal
// of cert, or nil when it was never renewed.
func renewalSummary(cert *Certificate) *RenewalSummary {
	if cert.Renewal == nil {
		return nil
	}

	validations := make([]DomainValidation, 0, len(cert.SubjectAlternativeNames))
	for _, name := range cert.SubjectAlternativeNames {
		validations = append(validations, DomainValidation{DomainName: name, ValidationStatus: validationStatusSuccess})
	}

	return &RenewalSummary{
		RenewalStatus:           cert.Renewal.Status,
		RenewalStatusReason:     cert.Renewal.FailureReason,
		DomainValidationOptions: validations,
		UpdatedAt:               awsTimestamp(&cert.Renewal.UpdatedAt),
	}
}
