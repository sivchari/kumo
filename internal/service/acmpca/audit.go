package acmpca

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/sivchari/kumo/internal/service"
)

// Audit report formats and statuses.
const (
	auditFormatJSON     = "JSON"
	auditFormatCSV      = "CSV"
	auditStatusSuccess  = "SUCCESS"
	auditKeyPrefix      = "audit-report/"
	auditContentTypeCSV = "text/csv"
	auditContentJSON    = "application/json"
	auditTimeLayout     = "2006-01-02T15:04:05-0700"
)

// Bounds of an S3 bucket name.
const (
	minBucketNameLength = 3
	maxBucketNameLength = 63
)

// ObjectStore is the object storage audit reports and CRLs are written to. The
// server wires it to the S3 service, in process.
type ObjectStore interface {
	// BucketExists reports whether the bucket exists.
	BucketExists(ctx context.Context, bucket string) (bool, error)
	// PutObject stores body at key in bucket.
	PutObject(ctx context.Context, bucket, key, contentType string, body []byte) error
}

// auditCertificate is one certificate in an audit report.
type auditCertificate struct {
	AwsAccountID     string `json:"awsAccountId"`
	CertificateArn   string `json:"certificateArn"`
	Serial           string `json:"serial"`
	Subject          string `json:"subject"`
	NotBefore        string `json:"notBefore"`
	NotAfter         string `json:"notAfter"`
	IssuedAt         string `json:"issuedAt"`
	RevokedAt        string `json:"revokedAt,omitempty"`
	RevocationReason string `json:"revocationReason,omitempty"`
	TemplateArn      string `json:"templateArn"`
}

// CreateCertificateAuthorityAuditReport writes an audit report of the
// certificates a CA issued and revoked to an S3 bucket.
//
// AWS generates the report asynchronously, with status CREATING; kumo writes
// it inline, so it is SUCCESS when the call returns. kumo does not enforce
// the limit of one report per CA every 30 minutes.
func (s *MemoryStorage) CreateCertificateAuthorityAuditReport(ctx context.Context, in *CreateCertificateAuthorityAuditReportInput) (*CreateCertificateAuthorityAuditReportOutput, error) {
	if in.AuditReportResponseFormat != auditFormatJSON && in.AuditReportResponseFormat != auditFormatCSV {
		return nil, newError(errInvalidArgs, "AuditReportResponseFormat must be %s or %s", auditFormatJSON, auditFormatCSV)
	}

	if len(in.S3BucketName) < minBucketNameLength || len(in.S3BucketName) > maxBucketNameLength {
		return nil, newError(errInvalidArgs, "S3BucketName must be between %d and %d characters", minBucketNameLength, maxBucketNameLength)
	}

	report, certs, objects, err := s.planAuditReport(in)
	if err != nil {
		return nil, err
	}

	// The object store is called without the lock held.
	if err := writeAuditReport(ctx, objects, report, certs, in.AuditReportResponseFormat); err != nil {
		return nil, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	a, err := s.usableLocked(in.CertificateAuthorityArn)
	if err != nil {
		return nil, err
	}

	a.Reports[report.ID] = report

	s.saveLocked()

	return &CreateCertificateAuthorityAuditReportOutput{AuditReportID: report.ID, S3Key: report.Key}, nil
}

// planAuditReport returns the record of a new report and the entries it lists.
func (s *MemoryStorage) planAuditReport(in *CreateCertificateAuthorityAuditReportInput) (*auditReport, []auditCertificate, ObjectStore, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	a, err := s.usableLocked(in.CertificateAuthorityArn)
	if err != nil {
		return nil, nil, nil, err
	}

	if a.CA.Status == statusPendingCertificate {
		return nil, nil, nil, newError(errInvalidState, "A %s certificate authority has no audit report", statusPendingCertificate)
	}

	if s.objects == nil {
		return nil, nil, nil, newError(errRequestFailed, "Audit reports need an S3 service, which is not available")
	}

	certs := make([]auditCertificate, 0, len(a.Certs))
	for _, c := range a.sortedCerts() {
		certs = append(certs, newAuditCertificate(c))
	}

	id := uuid.New().String()
	report := &auditReport{
		ID:        id,
		Bucket:    in.S3BucketName,
		Key:       auditKey(a.CA.Arn, id, in.AuditReportResponseFormat),
		Status:    auditStatusSuccess,
		CreatedAt: s.now().UTC().Truncate(time.Second),
	}

	return report, certs, s.objects, nil
}

// writeAuditReport renders a report and stores it in its bucket.
func writeAuditReport(ctx context.Context, objects ObjectStore, report *auditReport, certs []auditCertificate, format string) error {
	exists, err := objects.BucketExists(ctx, report.Bucket)
	if err != nil {
		return newError(errRequestFailed, "The S3 bucket %s cannot be checked: %v", report.Bucket, err)
	}

	if !exists {
		return newError(errResourceNotFound, "The S3 bucket %s cannot be found", report.Bucket)
	}

	body, contentType, err := renderAuditReport(certs, format)
	if err != nil {
		return err
	}

	if err := objects.PutObject(ctx, report.Bucket, report.Key, contentType, body); err != nil {
		return newError(errRequestFailed, "The audit report could not be written to bucket %s: %v", report.Bucket, err)
	}

	return nil
}

// auditKey returns the S3 key of an audit report:
// audit-report/<CA ID>/<report ID>.<json|csv>.
func auditKey(caARN, reportID, format string) string {
	_, id, _ := strings.Cut(caARN, "certificate-authority/")

	return auditKeyPrefix + id + "/" + reportID + "." + strings.ToLower(format)
}

// sortedCerts returns the certificates a CA issued, oldest first.
func (a *authority) sortedCerts() []*issuedCert {
	certs := make([]*issuedCert, 0, len(a.Certs))
	for _, c := range a.Certs {
		certs = append(certs, c)
	}

	slices.SortFunc(certs, func(x, y *issuedCert) int {
		if c := x.IssuedAt.Compare(y.IssuedAt); c != 0 {
			return c
		}

		return strings.Compare(x.Serial, y.Serial)
	})

	return certs
}

// newAuditCertificate converts an issued certificate to its report entry.
func newAuditCertificate(c *issuedCert) auditCertificate {
	entry := auditCertificate{
		AwsAccountID:   service.AccountID(),
		CertificateArn: c.Arn,
		Serial:         colonSerial(c.Serial),
		Subject:        c.Subject,
		NotBefore:      c.NotBefore.Format(auditTimeLayout),
		NotAfter:       c.NotAfter.Format(auditTimeLayout),
		IssuedAt:       c.IssuedAt.Format(auditTimeLayout),
		TemplateArn:    c.TemplateArn,
	}

	if c.RevokedAt != nil {
		entry.RevokedAt = c.RevokedAt.Format(auditTimeLayout)
		entry.RevocationReason = c.RevocationReason
	}

	return entry
}

// colonSerial separates the octets of a hexadecimal serial with colons.
func colonSerial(serial string) string {
	if len(serial)%2 != 0 {
		serial = "0" + serial
	}

	octets := make([]string, 0, len(serial)/2)
	for i := 0; i < len(serial); i += 2 {
		octets = append(octets, serial[i:i+2])
	}

	return strings.Join(octets, ":")
}

// renderAuditReport renders the report in the requested format and returns it
// with its content type.
func renderAuditReport(certs []auditCertificate, format string) ([]byte, string, error) {
	if format == auditFormatCSV {
		body, err := renderAuditCSV(certs)

		return body, auditContentTypeCSV, err
	}

	body, err := json.MarshalIndent(certs, "", "  ")
	if err != nil {
		return nil, "", fmt.Errorf("failed to render audit report: %w", err)
	}

	return body, auditContentJSON, nil
}

// renderAuditCSV renders the certificates as the CSV audit report.
func renderAuditCSV(certs []auditCertificate) ([]byte, error) {
	var buf bytes.Buffer

	w := csv.NewWriter(&buf)

	rows := make([][]string, 0, len(certs)+1)
	rows = append(rows, []string{
		"awsAccountId", "requestedByServicePrincipal", "certificateArn", "serial", "subject",
		"notBefore", "notAfter", "issuedAt", "revokedAt", "revocationReason", "templateArn",
	})

	for i := range certs {
		e := &certs[i]
		// No request reaches kumo through a service principal, so that
		// column is always empty.
		rows = append(rows, []string{
			e.AwsAccountID, "", e.CertificateArn, e.Serial, e.Subject,
			e.NotBefore, e.NotAfter, e.IssuedAt, e.RevokedAt, e.RevocationReason, e.TemplateArn,
		})
	}

	if err := w.WriteAll(rows); err != nil {
		return nil, fmt.Errorf("failed to render audit report: %w", err)
	}

	return buf.Bytes(), nil
}

// DescribeCertificateAuthorityAuditReport returns the status of an audit report.
func (s *MemoryStorage) DescribeCertificateAuthorityAuditReport(_ context.Context, in *DescribeCertificateAuthorityAuditReportInput) (*DescribeCertificateAuthorityAuditReportOutput, error) {
	if _, err := uuid.Parse(in.AuditReportID); err != nil {
		return nil, newError(errInvalidArgs, "AuditReportId %q is not valid", in.AuditReportID)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	a, err := s.authorityLocked(in.CertificateAuthorityArn)
	if err != nil {
		return nil, err
	}

	report, ok := a.Reports[in.AuditReportID]
	if !ok {
		return nil, newError(errResourceNotFound, "Could not find audit report %s", in.AuditReportID)
	}

	return &DescribeCertificateAuthorityAuditReportOutput{
		AuditReportStatus: report.Status,
		CreatedAt:         timestampOf(report.CreatedAt),
		S3BucketName:      report.Bucket,
		S3Key:             report.Key,
	}, nil
}
