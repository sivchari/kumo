package acm

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/google/uuid"

	"github.com/sivchari/kumo/internal/service"
)

// DispatchAction routes ACM requests based on the X-Amz-Target header.
func (s *Service) DispatchAction(w http.ResponseWriter, r *http.Request) {
	target := r.Header.Get("X-Amz-Target")
	if target == "" {
		writeInvalidParameter(w, "Missing X-Amz-Target header")

		return
	}

	// Extract operation from target (e.g., "CertificateManager.RequestCertificate")
	parts := strings.Split(target, ".")
	if len(parts) != 2 {
		writeInvalidParameter(w, "Invalid X-Amz-Target header")

		return
	}

	operation := parts[1]

	switch operation {
	case "RequestCertificate":
		s.RequestCertificate(w, r)
	case "DescribeCertificate":
		s.DescribeCertificate(w, r)
	case "ListCertificates":
		s.ListCertificates(w, r)
	case "DeleteCertificate":
		s.DeleteCertificate(w, r)
	case "GetCertificate":
		s.GetCertificate(w, r)
	case "ExportCertificate":
		s.ExportCertificate(w, r)
	case "RenewCertificate":
		s.RenewCertificate(w, r)
	case "ImportCertificate":
		s.ImportCertificate(w, r)
	case "ListTagsForCertificate":
		s.ListTagsForCertificate(w, r)
	case "AddTagsToCertificate":
		s.AddTagsToCertificate(w, r)
	case "RemoveTagsFromCertificate":
		s.RemoveTagsFromCertificate(w, r)
	default:
		writeInvalidParameter(w, fmt.Sprintf("Unknown operation: %s", operation))
	}
}

// RequestCertificate handles the RequestCertificate operation.
func (s *Service) RequestCertificate(w http.ResponseWriter, r *http.Request) {
	serve(w, r, s.requestCertificate)
}

func (s *Service) requestCertificate(ctx context.Context, req *RequestCertificateInput) (*RequestCertificateOutput, error) {
	cert, err := s.storage.RequestCertificate(ctx, req)
	if err != nil {
		return nil, fmt.Errorf("request-certificate failed: %w", err)
	}

	return &RequestCertificateOutput{CertificateArn: cert.CertificateArn}, nil
}

// DescribeCertificate handles the DescribeCertificate operation.
func (s *Service) DescribeCertificate(w http.ResponseWriter, r *http.Request) {
	serve(w, r, s.describeCertificate)
}

func (s *Service) describeCertificate(ctx context.Context, req *DescribeCertificateInput) (*DescribeCertificateOutput, error) {
	if err := checkCertificateARN(req.CertificateArn); err != nil {
		return nil, err
	}

	cert, err := s.storage.DescribeCertificate(ctx, req.CertificateArn)
	if err != nil {
		return nil, fmt.Errorf("describe-certificate failed: %w", err)
	}

	return &DescribeCertificateOutput{Certificate: certificateDetail(cert)}, nil
}

// certificateDetail returns what DescribeCertificate reports of the
// certificate.
func certificateDetail(cert *Certificate) *CertificateDetail {
	return &CertificateDetail{
		CertificateArn:          cert.CertificateArn,
		DomainName:              cert.DomainName,
		SubjectAlternativeNames: cert.SubjectAlternativeNames,
		DomainValidationOptions: cert.DomainValidationOptions,
		Serial:                  describedSerial(cert.Serial),
		Subject:                 cert.Subject,
		Issuer:                  cert.Issuer,
		CreatedAt:               awsTimestamp(&cert.CreatedAt),
		IssuedAt:                awsTimestamp(cert.IssuedAt),
		ImportedAt:              awsTimestamp(cert.ImportedAt),
		Status:                  cert.Status,
		NotBefore:               awsTimestamp(cert.NotBefore),
		NotAfter:                awsTimestamp(cert.NotAfter),
		KeyAlgorithm:            describedKeyAlgorithm(cert.KeyAlgorithm),
		SignatureAlgorithm:      cert.SignatureAlgorithm,
		InUseBy:                 cert.InUseBy,
		FailureReason:           cert.FailureReason,
		Type:                    cert.Type,
		KeyUsages:               cert.KeyUsages,
		ExtendedKeyUsages:       cert.ExtendedKeyUsages,
		RenewalEligibility:      cert.RenewalEligibility,
		Options:                 cert.Options,
		CertificateAuthorityArn: cert.CertificateAuthorityArn,
		ManagedBy:               cert.ManagedBy,
		RenewalSummary:          renewalSummary(cert),
	}
}

// describedKeyAlgorithm spells a KeyAlgorithm value the way DescribeCertificate
// answers with it, as in the sample response of the API reference: RSA-2048,
// not the RSA_2048 that requests and filters take.
// https://docs.aws.amazon.com/acm/latest/APIReference/API_DescribeCertificate.html
func describedKeyAlgorithm(keyAlgorithm string) string {
	return strings.Replace(keyAlgorithm, "_", "-", 1)
}

// describedSerial separates the bytes of a hexadecimal serial number with
// colons, as ACM writes one.
func describedSerial(serial string) string {
	raw, err := hex.DecodeString(serial)
	if err != nil {
		return serial
	}

	return strings.ReplaceAll(fmt.Sprintf("% x", raw), " ", ":")
}

// ListCertificates handles the ListCertificates operation.
func (s *Service) ListCertificates(w http.ResponseWriter, r *http.Request) {
	serve(w, r, s.listCertificates)
}

func (s *Service) listCertificates(ctx context.Context, req *ListCertificatesInput) (*ListCertificatesOutput, error) {
	maxItems, err := pageSize(req.MaxItems)
	if err != nil {
		return nil, err
	}

	opts, err := listOptions(req)
	if err != nil {
		return nil, err
	}

	certs, nextToken, err := s.storage.ListCertificates(ctx, req.CertificateStatuses, maxItems, req.NextToken, opts...)
	if err != nil {
		return nil, fmt.Errorf("list-certificates failed: %w", err)
	}

	summaries := make([]CertificateSummary, 0, len(certs))
	for _, cert := range certs {
		summaries = append(summaries, certificateSummary(cert))
	}

	return &ListCertificatesOutput{CertificateSummaryList: summaries, NextToken: nextToken}, nil
}

// certificateSummary returns what ListCertificates reports of the certificate.
func certificateSummary(cert *Certificate) CertificateSummary {
	keyUsages := make([]string, 0, len(cert.KeyUsages))
	for _, ku := range cert.KeyUsages {
		keyUsages = append(keyUsages, ku.Name)
	}

	extendedKeyUsages := make([]string, 0, len(cert.ExtendedKeyUsages))
	for _, eku := range cert.ExtendedKeyUsages {
		extendedKeyUsages = append(extendedKeyUsages, eku.Name)
	}

	return CertificateSummary{
		CertificateArn:          cert.CertificateArn,
		DomainName:              cert.DomainName,
		SubjectAlternativeNames: cert.SubjectAlternativeNames,
		Status:                  cert.Status,
		Type:                    cert.Type,
		KeyAlgorithm:            cert.KeyAlgorithm,
		CreatedAt:               awsTimestamp(&cert.CreatedAt),
		IssuedAt:                awsTimestamp(cert.IssuedAt),
		ImportedAt:              awsTimestamp(cert.ImportedAt),
		NotBefore:               awsTimestamp(cert.NotBefore),
		NotAfter:                awsTimestamp(cert.NotAfter),
		RenewalEligibility:      cert.RenewalEligibility,
		Exported:                cert.Exported,
		InUse:                   len(cert.InUseBy) > 0,
		KeyUsages:               keyUsages,
		ExtendedKeyUsages:       extendedKeyUsages,
		ManagedBy:               cert.ManagedBy,
	}
}

// DeleteCertificate handles the DeleteCertificate operation.
func (s *Service) DeleteCertificate(w http.ResponseWriter, r *http.Request) {
	serveEmpty(w, r, s.deleteCertificate)
}

func (s *Service) deleteCertificate(ctx context.Context, req *DeleteCertificateInput) error {
	if err := checkCertificateARN(req.CertificateArn); err != nil {
		return err
	}

	if err := s.storage.DeleteCertificate(ctx, req.CertificateArn); err != nil {
		return fmt.Errorf("delete-certificate failed: %w", err)
	}

	return nil
}

// GetCertificate handles the GetCertificate operation.
func (s *Service) GetCertificate(w http.ResponseWriter, r *http.Request) {
	serve(w, r, s.getCertificate)
}

func (s *Service) getCertificate(ctx context.Context, req *GetCertificateInput) (*GetCertificateOutput, error) {
	if err := checkCertificateARN(req.CertificateArn); err != nil {
		return nil, err
	}

	cert, err := s.storage.GetCertificate(ctx, req.CertificateArn)
	if err != nil {
		return nil, fmt.Errorf("get-certificate failed: %w", err)
	}

	return &GetCertificateOutput{Certificate: cert.CertificateBody, CertificateChain: cert.CertificateChain}, nil
}

// ExportCertificate handles the ExportCertificate operation.
func (s *Service) ExportCertificate(w http.ResponseWriter, r *http.Request) {
	serve(w, r, s.exportCertificate)
}

func (s *Service) exportCertificate(ctx context.Context, req *ExportCertificateInput) (*ExportCertificateOutput, error) {
	if err := checkCertificateARN(req.CertificateArn); err != nil {
		return nil, err
	}

	out, err := s.storage.ExportCertificate(ctx, req.CertificateArn, req.Passphrase)
	if err != nil {
		return nil, fmt.Errorf("export-certificate failed: %w", err)
	}

	return out, nil
}

// RenewCertificate handles the RenewCertificate operation.
func (s *Service) RenewCertificate(w http.ResponseWriter, r *http.Request) {
	serveEmpty(w, r, s.renewCertificate)
}

func (s *Service) renewCertificate(ctx context.Context, req *RenewCertificateInput) error {
	if err := checkCertificateARN(req.CertificateArn); err != nil {
		return err
	}

	if err := s.storage.RenewCertificate(ctx, req.CertificateArn); err != nil {
		return fmt.Errorf("renew-certificate failed: %w", err)
	}

	return nil
}

// ImportCertificate handles the ImportCertificate operation.
func (s *Service) ImportCertificate(w http.ResponseWriter, r *http.Request) {
	serve(w, r, s.importCertificate)
}

func (s *Service) importCertificate(ctx context.Context, req *ImportCertificateInput) (*ImportCertificateOutput, error) {
	// A new import names no certificate.
	if req.CertificateArn != "" {
		if err := checkCertificateARN(req.CertificateArn); err != nil {
			return nil, err
		}
	}

	cert, err := s.storage.ImportCertificate(ctx, req)
	if err != nil {
		return nil, fmt.Errorf("import-certificate failed: %w", err)
	}

	return &ImportCertificateOutput{CertificateArn: cert.CertificateArn}, nil
}

// ListTagsForCertificate handles the ListTagsForCertificate operation.
func (s *Service) ListTagsForCertificate(w http.ResponseWriter, r *http.Request) {
	serve(w, r, s.listTagsForCertificate)
}

func (s *Service) listTagsForCertificate(ctx context.Context, req *ListTagsForCertificateInput) (*ListTagsForCertificateOutput, error) {
	if err := checkCertificateARN(req.CertificateArn); err != nil {
		return nil, err
	}

	tags, err := s.storage.ListTagsForCertificate(ctx, req.CertificateArn)
	if err != nil {
		return nil, fmt.Errorf("list-tags-for-certificate failed: %w", err)
	}

	return &ListTagsForCertificateOutput{Tags: tags}, nil
}

// AddTagsToCertificate handles the AddTagsToCertificate operation.
func (s *Service) AddTagsToCertificate(w http.ResponseWriter, r *http.Request) {
	serveEmpty(w, r, s.addTagsToCertificate)
}

func (s *Service) addTagsToCertificate(ctx context.Context, req *AddTagsToCertificateInput) error {
	if err := checkTagRequest(req.CertificateArn, len(req.Tags)); err != nil {
		return err
	}

	if err := s.storage.AddTagsToCertificate(ctx, req.CertificateArn, req.Tags); err != nil {
		return fmt.Errorf("add-tags-to-certificate failed: %w", err)
	}

	return nil
}

// RemoveTagsFromCertificate handles the RemoveTagsFromCertificate operation.
func (s *Service) RemoveTagsFromCertificate(w http.ResponseWriter, r *http.Request) {
	serveEmpty(w, r, s.removeTagsFromCertificate)
}

func (s *Service) removeTagsFromCertificate(ctx context.Context, req *RemoveTagsFromCertificateInput) error {
	if err := checkTagRequest(req.CertificateArn, len(req.Tags)); err != nil {
		return err
	}

	if err := s.storage.RemoveTagsFromCertificate(ctx, req.CertificateArn, req.Tags); err != nil {
		return fmt.Errorf("remove-tags-from-certificate failed: %w", err)
	}

	return nil
}

// checkTagRequest fails a tagging request without a certificate or tags.
func checkTagRequest(arn string, tags int) error {
	if err := checkCertificateARN(arn); err != nil {
		return err
	}

	if tags == 0 {
		return invalidRequest("Tags is required")
	}

	return nil
}

// decode reads the body of r into a T, answering the request and reporting
// false when it cannot.
func decode[T any](w http.ResponseWriter, r *http.Request) (*T, bool) {
	var in T
	if err := service.ReadJSONRequest(r, &in); err != nil {
		writeInvalidParameter(w, "Invalid request body")

		return nil, false
	}

	return &in, true
}

// serve decodes the request of r into an I, runs op and writes its O.
func serve[I, O any](w http.ResponseWriter, r *http.Request, op func(context.Context, *I) (*O, error)) {
	in, ok := decode[I](w, r)
	if !ok {
		return
	}

	out, err := op(r.Context(), in)
	if err != nil {
		writeStorageError(w, err)

		return
	}

	service.WriteJSONResponse(w, service.ContentTypeJSON, out)
}

// serveEmpty is serve for an operation whose response has no body.
func serveEmpty[I any](w http.ResponseWriter, r *http.Request, op func(context.Context, *I) error) {
	in, ok := decode[I](w, r)
	if !ok {
		return
	}

	if err := op(r.Context(), in); err != nil {
		writeStorageError(w, err)

		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("x-amzn-RequestId", uuid.New().String())
	w.WriteHeader(http.StatusOK)
}

// writeInvalidParameter refuses a request that cannot be read.
func writeInvalidParameter(w http.ResponseWriter, message string) {
	service.WriteJSONError(w, service.ContentTypeJSON, errInvalidParameter, message, http.StatusBadRequest)
}

// writeStorageError writes err as an error response. The ACM API reference
// lists the operation-specific exceptions returned here, including
// ResourceNotFoundException, with HTTP 400.
func writeStorageError(w http.ResponseWriter, err error) {
	var acmErr *Error
	if errors.As(err, &acmErr) {
		service.WriteJSONError(w, service.ContentTypeJSON, acmErr.Code, acmErr.Message, http.StatusBadRequest)

		return
	}

	service.WriteJSONError(w, service.ContentTypeJSON, "InternalServiceError", "Internal server error", http.StatusInternalServerError)
}
