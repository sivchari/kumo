package acm

import (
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
		writeError(w, errInvalidParameter, "Missing X-Amz-Target header", http.StatusBadRequest)

		return
	}

	// Extract operation from target (e.g., "CertificateManager.RequestCertificate")
	parts := strings.Split(target, ".")
	if len(parts) != 2 {
		writeError(w, errInvalidParameter, "Invalid X-Amz-Target header", http.StatusBadRequest)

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
	case "ImportCertificate":
		s.ImportCertificate(w, r)
	case "ListTagsForCertificate":
		s.ListTagsForCertificate(w, r)
	case "AddTagsToCertificate":
		s.AddTagsToCertificate(w, r)
	case "RemoveTagsFromCertificate":
		s.RemoveTagsFromCertificate(w, r)
	default:
		writeError(w, errInvalidParameter, fmt.Sprintf("Unknown operation: %s", operation), http.StatusBadRequest)
	}
}

// RequestCertificate handles the RequestCertificate operation.
func (s *Service) RequestCertificate(w http.ResponseWriter, r *http.Request) {
	var req RequestCertificateInput
	if err := service.ReadJSONRequest(r, &req); err != nil {
		writeError(w, errInvalidParameter, "Invalid request body", http.StatusBadRequest)

		return
	}

	cert, err := s.storage.RequestCertificate(r.Context(), &req)
	if err != nil {
		handleStorageError(w, err)

		return
	}

	writeJSONResponse(w, RequestCertificateOutput{
		CertificateArn: cert.CertificateArn,
	})
}

// DescribeCertificate handles the DescribeCertificate operation.
func (s *Service) DescribeCertificate(w http.ResponseWriter, r *http.Request) {
	var req DescribeCertificateInput
	if err := service.ReadJSONRequest(r, &req); err != nil {
		writeError(w, errInvalidParameter, "Invalid request body", http.StatusBadRequest)

		return
	}

	if err := checkCertificateARN(req.CertificateArn); err != nil {
		handleStorageError(w, err)

		return
	}

	cert, err := s.storage.DescribeCertificate(r.Context(), req.CertificateArn)
	if err != nil {
		handleStorageError(w, err)

		return
	}

	detail := &CertificateDetail{
		CertificateArn:          cert.CertificateArn,
		DomainName:              cert.DomainName,
		SubjectAlternativeNames: cert.SubjectAlternativeNames,
		DomainValidationOptions: cert.DomainValidationOptions,
		Serial:                  describedSerial(cert.Serial),
		Subject:                 cert.Subject,
		Issuer:                  cert.Issuer,
		CreatedAt:               ToAWSTimestamp(cert.CreatedAt).Ptr(),
		IssuedAt:                ToAWSTimestampPtr(cert.IssuedAt),
		ImportedAt:              ToAWSTimestampPtr(cert.ImportedAt),
		Status:                  cert.Status,
		NotBefore:               ToAWSTimestampPtr(cert.NotBefore),
		NotAfter:                ToAWSTimestampPtr(cert.NotAfter),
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
	}

	writeJSONResponse(w, DescribeCertificateOutput{
		Certificate: detail,
	})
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
	var req ListCertificatesInput
	if err := service.ReadJSONRequest(r, &req); err != nil {
		writeError(w, errInvalidParameter, "Invalid request body", http.StatusBadRequest)

		return
	}

	maxItems, err := pageSize(req.MaxItems)
	if err != nil {
		handleStorageError(w, err)

		return
	}

	opts, err := listOptions(&req)
	if err != nil {
		handleStorageError(w, err)

		return
	}

	certs, nextToken, err := s.storage.ListCertificates(r.Context(), req.CertificateStatuses, maxItems, req.NextToken, opts...)
	if err != nil {
		handleStorageError(w, err)

		return
	}

	summaries := make([]CertificateSummary, 0, len(certs))
	for _, cert := range certs {
		summaries = append(summaries, certificateSummary(cert))
	}

	writeJSONResponse(w, ListCertificatesOutput{
		CertificateSummaryList: summaries,
		NextToken:              nextToken,
	})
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
		CreatedAt:               ToAWSTimestamp(cert.CreatedAt).Ptr(),
		IssuedAt:                ToAWSTimestampPtr(cert.IssuedAt),
		ImportedAt:              ToAWSTimestampPtr(cert.ImportedAt),
		NotBefore:               ToAWSTimestampPtr(cert.NotBefore),
		NotAfter:                ToAWSTimestampPtr(cert.NotAfter),
		RenewalEligibility:      cert.RenewalEligibility,
		InUse:                   len(cert.InUseBy) > 0,
		KeyUsages:               keyUsages,
		ExtendedKeyUsages:       extendedKeyUsages,
		ManagedBy:               cert.ManagedBy,
	}
}

// DeleteCertificate handles the DeleteCertificate operation.
func (s *Service) DeleteCertificate(w http.ResponseWriter, r *http.Request) {
	var req DeleteCertificateInput
	if err := service.ReadJSONRequest(r, &req); err != nil {
		writeError(w, errInvalidParameter, "Invalid request body", http.StatusBadRequest)

		return
	}

	if err := checkCertificateARN(req.CertificateArn); err != nil {
		handleStorageError(w, err)

		return
	}

	if err := s.storage.DeleteCertificate(r.Context(), req.CertificateArn); err != nil {
		handleStorageError(w, err)

		return
	}

	writeEmptyResponse(w)
}

// GetCertificate handles the GetCertificate operation.
func (s *Service) GetCertificate(w http.ResponseWriter, r *http.Request) {
	var req GetCertificateInput
	if err := service.ReadJSONRequest(r, &req); err != nil {
		writeError(w, errInvalidParameter, "Invalid request body", http.StatusBadRequest)

		return
	}

	if err := checkCertificateARN(req.CertificateArn); err != nil {
		handleStorageError(w, err)

		return
	}

	cert, err := s.storage.GetCertificate(r.Context(), req.CertificateArn)
	if err != nil {
		handleStorageError(w, err)

		return
	}

	writeJSONResponse(w, GetCertificateOutput{
		Certificate:      cert.CertificateBody,
		CertificateChain: cert.CertificateChain,
	})
}

// ImportCertificate handles the ImportCertificate operation.
func (s *Service) ImportCertificate(w http.ResponseWriter, r *http.Request) {
	var req ImportCertificateInput
	if err := service.ReadJSONRequest(r, &req); err != nil {
		writeError(w, errInvalidParameter, "Invalid request body", http.StatusBadRequest)

		return
	}

	// A new import names no certificate.
	if req.CertificateArn != "" {
		if err := checkCertificateARN(req.CertificateArn); err != nil {
			handleStorageError(w, err)

			return
		}
	}

	cert, err := s.storage.ImportCertificate(r.Context(), &req)
	if err != nil {
		handleStorageError(w, err)

		return
	}

	writeJSONResponse(w, ImportCertificateOutput{
		CertificateArn: cert.CertificateArn,
	})
}

// ListTagsForCertificate handles the ListTagsForCertificate operation.
func (s *Service) ListTagsForCertificate(w http.ResponseWriter, r *http.Request) {
	var req ListTagsForCertificateInput
	if err := service.ReadJSONRequest(r, &req); err != nil {
		writeError(w, errInvalidParameter, "Invalid request body", http.StatusBadRequest)

		return
	}

	if err := checkCertificateARN(req.CertificateArn); err != nil {
		handleStorageError(w, err)

		return
	}

	tags, err := s.storage.ListTagsForCertificate(r.Context(), req.CertificateArn)
	if err != nil {
		handleStorageError(w, err)

		return
	}

	writeJSONResponse(w, ListTagsForCertificateOutput{
		Tags: tags,
	})
}

// AddTagsToCertificate handles the AddTagsToCertificate operation.
func (s *Service) AddTagsToCertificate(w http.ResponseWriter, r *http.Request) {
	var req AddTagsToCertificateInput
	if err := service.ReadJSONRequest(r, &req); err != nil {
		writeError(w, errInvalidParameter, "Invalid request body", http.StatusBadRequest)

		return
	}

	if err := checkCertificateARN(req.CertificateArn); err != nil {
		handleStorageError(w, err)

		return
	}

	if len(req.Tags) == 0 {
		writeError(w, errInvalidParameter, "Tags is required", http.StatusBadRequest)

		return
	}

	if err := s.storage.AddTagsToCertificate(r.Context(), req.CertificateArn, req.Tags); err != nil {
		handleStorageError(w, err)

		return
	}

	writeEmptyResponse(w)
}

// RemoveTagsFromCertificate handles the RemoveTagsFromCertificate operation.
func (s *Service) RemoveTagsFromCertificate(w http.ResponseWriter, r *http.Request) {
	var req RemoveTagsFromCertificateInput
	if err := service.ReadJSONRequest(r, &req); err != nil {
		writeError(w, errInvalidParameter, "Invalid request body", http.StatusBadRequest)

		return
	}

	if err := checkCertificateARN(req.CertificateArn); err != nil {
		handleStorageError(w, err)

		return
	}

	if len(req.Tags) == 0 {
		writeError(w, errInvalidParameter, "Tags is required", http.StatusBadRequest)

		return
	}

	if err := s.storage.RemoveTagsFromCertificate(r.Context(), req.CertificateArn, req.Tags); err != nil {
		handleStorageError(w, err)

		return
	}

	writeEmptyResponse(w)
}

// Helper functions.

// writeEmptyResponse writes an HTTP 200 OK response with an empty body.
func writeEmptyResponse(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("x-amzn-RequestId", uuid.New().String())
	w.WriteHeader(http.StatusOK)
}

// writeJSONResponse writes a JSON response with HTTP 200 OK.
func writeJSONResponse(w http.ResponseWriter, v any) {
	service.WriteJSONResponse(w, service.ContentTypeJSON, v)
}

// writeError writes an error response.
func writeError(w http.ResponseWriter, code, message string, status int) {
	service.WriteJSONError(w, service.ContentTypeJSON, code, message, status)
}

// handleStorageError handles storage errors and writes appropriate response.
// The ACM API reference lists the operation-specific exceptions returned
// here, including ResourceNotFoundException, with HTTP 400.
func handleStorageError(w http.ResponseWriter, err error) {
	var acmErr *Error
	if errors.As(err, &acmErr) {
		writeError(w, acmErr.Code, acmErr.Message, http.StatusBadRequest)

		return
	}

	writeError(w, "InternalServiceError", "Internal server error", http.StatusInternalServerError)
}
