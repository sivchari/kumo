package server

import (
	"context"
	"crypto/ecdsa"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/sivchari/kumo/internal/service"
	"github.com/sivchari/kumo/internal/service/acm"
	"github.com/sivchari/kumo/internal/service/acmpca"
)

// privateCertificateDays is the validity of the private certificates ACM
// requests: 13 months.
const privateCertificateDays = 395

// wireACMToACMPCA lets ACM request certificates from the CAs of AWS Private
// CA, in process.
func wireACMToACMPCA(registry *service.Registry) {
	acmSvc, ok := registry.Get("acm")
	if !ok {
		return
	}

	pcaSvc, ok := registry.Get("acmpca")
	if !ok {
		return
	}

	acmTyped, ok := acmSvc.(*acm.Service)
	if !ok {
		return
	}

	pcaTyped, ok := pcaSvc.(*acmpca.Service)
	if !ok {
		return
	}

	acmTyped.SetPrivateCA(&acmPrivateCA{storage: pcaTyped.Storage()})
}

// acmPrivateCA adapts the AWS Private CA storage layer to the acm.PrivateCA
// interface.
type acmPrivateCA struct {
	storage acmpca.Storage
}

// IssueCertificate has the CA sign the request with its signing algorithm.
// A request for a key of another algorithm family than the CA's is not issued.
func (a *acmPrivateCA) IssueCertificate(ctx context.Context, caARN string, csr []byte) (string, string, error) {
	described, err := a.storage.DescribeCertificateAuthority(ctx, &acmpca.DescribeCertificateAuthorityInput{CertificateAuthorityArn: caARN})
	if err != nil {
		return "", "", privateCAError(err)
	}

	ca := described.CertificateAuthority

	days := int64(privateCertificateDays)

	if ca.NotAfter != nil && time.Now().AddDate(0, 0, privateCertificateDays).After(time.Time(*ca.NotAfter)) {
		return "", "", &acm.PrivateCAError{Reason: "PCA_INVALID_DURATION"}
	}

	signing := ca.CertificateAuthorityConfiguration.SigningAlgorithm
	if !sameKeyFamily(csr, signing) {
		return "", "", &acm.PrivateCAError{Reason: "PCA_INVALID_ARGS"}
	}

	issued, err := a.storage.IssueCertificate(ctx, &acmpca.IssueCertificateInput{
		CertificateAuthorityArn: caARN,
		Csr:                     csr,
		SigningAlgorithm:        signing,
		ReturnValues:            "CERTIFICATE",
		Validity:                &acmpca.Validity{Type: "DAYS", Value: &days},
	})
	if err != nil {
		return "", "", privateCAError(err)
	}

	return issued.Certificate, issued.CertificateChain, nil
}

// sameKeyFamily reports whether the key of the PEM certificate signing request
// is of the family the signing algorithm signs with, RSA or ECDSA.
func sameKeyFamily(csr []byte, signingAlgorithm string) bool {
	block, _ := pem.Decode(csr)
	if block == nil {
		return false
	}

	request, err := x509.ParseCertificateRequest(block.Bytes)
	if err != nil {
		return false
	}

	switch request.PublicKey.(type) {
	case *rsa.PublicKey:
		return strings.Contains(signingAlgorithm, "RSA")
	case *ecdsa.PublicKey:
		return strings.Contains(signingAlgorithm, "ECDSA")
	default:
		return false
	}
}

// privateCAError gives an AWS Private CA error the FailureReason ACM has for
// it.
func privateCAError(err error) error {
	var pcaErr *acmpca.Error
	if !errors.As(err, &pcaErr) {
		return fmt.Errorf("AWS Private CA request failed: %w", err)
	}

	reasons := map[string]string{
		"ResourceNotFoundException": "PCA_RESOURCE_NOT_FOUND",
		"InvalidStateException":     "PCA_INVALID_STATE",
		"InvalidArnException":       "PCA_INVALID_ARN",
		"InvalidArgsException":      "PCA_INVALID_ARGS",
	}

	reason, ok := reasons[pcaErr.Code]
	if !ok {
		reason = "PCA_REQUEST_FAILED"
	}

	return &acm.PrivateCAError{Reason: reason}
}
