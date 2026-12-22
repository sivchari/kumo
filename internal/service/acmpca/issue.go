package acmpca

import (
	"bytes"
	"context"
	"crypto"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"
)

// IssueCertificate return values.
const (
	returnValueARN         = "ARN"
	returnValueCertificate = "CERTIFICATE"
)

// maxShortLivedValidity is the longest validity of a certificate issued by a
// CA in the SHORT_LIVED_CERTIFICATE usage mode.
const maxShortLivedValidity = 7 * hoursPerDay * time.Hour

// Size limits of the arguments naming or requesting a certificate.
const (
	maxCSRBytes     = 32 * 1024
	maxSerialLength = 128
)

// certificateARNSegment separates a CA ARN from the serial in a certificate ARN.
const certificateARNSegment = "/certificate/"

// issueRequest is a validated IssueCertificate request.
type issueRequest struct {
	in          *IssueCertificateInput
	tpl         certTemplate
	templateARN string
	signing     signingSpec
	csr         *x509.CertificateRequest
}

// parseIssueRequest validates the members of an IssueCertificate request that
// do not depend on the CA.
func parseIssueRequest(in *IssueCertificateInput) (*issueRequest, error) {
	if in.ReturnValues != "" && in.ReturnValues != returnValueARN && in.ReturnValues != returnValueCertificate {
		return nil, newError(errInvalidArgs, "ReturnValues must be %s or %s", returnValueARN, returnValueCertificate)
	}

	if err := checkToken(in.IdempotencyToken); err != nil {
		return nil, err
	}

	signing, ok := signingSpecs[in.SigningAlgorithm]
	if !ok {
		return nil, newError(errInvalidArgs, "SigningAlgorithm %q is not supported", in.SigningAlgorithm)
	}

	tpl, templateARN, err := parseTemplateARN(in.TemplateArn)
	if err != nil {
		return nil, err
	}

	csr, err := parseCSR(in.Csr)
	if err != nil {
		return nil, err
	}

	return &issueRequest{in: in, tpl: tpl, templateARN: templateARN, signing: signing, csr: csr}, nil
}

// parseCSR decodes and verifies a PEM certificate signing request.
func parseCSR(data []byte) (*x509.CertificateRequest, error) {
	if len(data) > maxCSRBytes {
		return nil, newError(errMalformedCSR, "The CSR exceeds the maximum size of %d bytes", maxCSRBytes)
	}

	block, _ := pem.Decode(data)
	if block == nil || (block.Type != pemCSR && block.Type != pemLegacyCSR) {
		return nil, newError(errMalformedCSR, "The CSR is not a PEM-encoded certificate request")
	}

	csr, err := x509.ParseCertificateRequest(block.Bytes)
	if err != nil {
		return nil, newError(errMalformedCSR, "The CSR cannot be parsed: %v", err)
	}

	if _, ok := familyOfKey(csr.PublicKey); !ok {
		return nil, newError(errMalformedCSR, "The CSR public key must be an RSA or EC key")
	}

	if err := csr.CheckSignature(); err != nil {
		return nil, newError(errMalformedCSR, "The CSR signature is not valid: %v", err)
	}

	return csr, nil
}

// IssueCertificate issues a certificate from a CA.
//
// AWS issues certificates asynchronously, so GetCertificate can return
// RequestInProgressException for a while; kumo signs inline, so the
// certificate is always available when IssueCertificate returns.
func (s *MemoryStorage) IssueCertificate(_ context.Context, in *IssueCertificateInput) (*IssueCertificateOutput, error) {
	req, err := parseIssueRequest(in)
	if err != nil {
		return nil, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	a, err := s.usableLocked(in.CertificateAuthorityArn)
	if err != nil {
		return nil, err
	}

	if entry, ok := s.recentToken(a.IssueTokens, in.IdempotencyToken); ok {
		if issued, found := a.Certs[serialFromARN(entry.Arn)]; found {
			return issueOutput(a, issued, in.ReturnValues), nil
		}
	}

	issued, err := s.issueLocked(a, req)
	if err != nil {
		return nil, err
	}

	a.Certs[issued.Serial] = issued

	if in.IdempotencyToken != "" {
		a.IssueTokens[in.IdempotencyToken] = tokenEntry{Arn: issued.Arn, At: s.now()}
	}

	s.saveLocked()

	return issueOutput(a, issued, in.ReturnValues), nil
}

// issueOutput builds the IssueCertificate response.
func issueOutput(a *authority, issued *issuedCert, returnValues string) *IssueCertificateOutput {
	out := &IssueCertificateOutput{CertificateArn: issued.Arn}

	if returnValues == returnValueCertificate {
		out.Certificate = issued.Certificate
		out.CertificateChain = chainOf(a, issued)
	}

	return out
}

// chainOf returns the chain of a certificate a issued: the CA certificate and
// its own chain, or nothing for a self-signed certificate.
func chainOf(a *authority, issued *issuedCert) string {
	if issued.SelfSigned {
		return ""
	}

	return a.Certificate + a.Chain
}

// checkIssuable reports whether a may sign now. A CA that is not yet active,
// or whose certificate has expired, can only certify its own root key.
func checkIssuable(a *authority, tpl *certTemplate, selfIssued bool) error {
	if tpl.root && a.CA.Type != caTypeRoot {
		return newError(errInvalidArgs, "A root CA certificate template can only be used by a root CA")
	}

	awaitsCertificate := a.CA.Status == statusPendingCertificate || a.CA.Status == statusExpired
	if a.CA.Status == statusActive || (awaitsCertificate && selfIssued) {
		return nil
	}

	// The AWS provider retries on this exact message.
	return newError(errInvalidState, "The certificate authority is not in a valid state for issuing certificates: it is %s", a.CA.Status)
}

// issueLocked signs the certificate of req with the CA key.
func (s *MemoryStorage) issueLocked(a *authority, req *issueRequest) (*issuedCert, error) {
	key, err := parseKey(a.Key)
	if err != nil {
		return nil, fmt.Errorf("issue certificate failed: %w", err)
	}

	selfIssued := req.tpl.root && publicKeysEqual(key.Public(), req.csr.PublicKey)

	if err := checkIssuable(a, &req.tpl, selfIssued); err != nil {
		return nil, err
	}

	if family, _ := familyOfKey(key.Public()); family != req.signing.family {
		return nil, newError(errInvalidArgs, "SigningAlgorithm %s does not match the key algorithm of the certificate authority", req.in.SigningAlgorithm)
	}

	build, err := s.newBuild(a, req, key, selfIssued)
	if err != nil {
		return nil, err
	}

	der, err := build.sign()
	if err != nil {
		return nil, err
	}

	return s.recordIssued(a, der, req, key.Public())
}

// newBuild prepares the certificate of req, enforcing the limits of the CA.
func (s *MemoryStorage) newBuild(a *authority, req *issueRequest, key crypto.Signer, selfIssued bool) (*certBuild, error) {
	now := s.now()

	notBefore, notAfter, err := validityWindow(req.in.Validity, req.in.ValidityNotBefore, now)
	if err != nil {
		return nil, err
	}

	issuerKeyID, err := subjectKeyID(key.Public())
	if err != nil {
		return nil, err
	}

	build := &certBuild{
		key:           key,
		issuerSubject: a.Subject,
		issuerKeyID:   issuerKeyID,
		selfIssued:    selfIssued,
		crlURL:        crlURL(&a.CA, s.region),
		tpl:           req.tpl,
		csr:           req.csr,
		api:           req.in.APIPassthrough,
		algorithm:     req.signing.algorithm,
		notBefore:     notBefore,
		notAfter:      notAfter,
	}

	// A self-issued root certificate, the first one or a renewal, is not
	// limited by the certificate it replaces.
	if !selfIssued {
		if err := applyIssuer(a, build, now); err != nil {
			return nil, err
		}
	}

	return build, nil
}

// applyIssuer limits b to what the CA and its certificate allow, and takes
// from the certificate what b says about its issuer.
func applyIssuer(a *authority, b *certBuild, now time.Time) error {
	if a.CA.UsageMode == usageShortLived && b.notAfter.Sub(now) > maxShortLivedValidity {
		return newError(errInvalidArgs, "A short-lived certificate authority can only issue certificates valid for up to 7 days")
	}

	parent, err := parseCertificatePEM(a.Certificate)
	if err != nil {
		return fmt.Errorf("issue certificate failed: %w", err)
	}

	if err := checkParentLimits(parent, &b.tpl, b.notAfter); err != nil {
		return err
	}

	if len(parent.SubjectKeyId) > 0 {
		b.issuerKeyID = parent.SubjectKeyId
	}

	if !canSignCRL(parent) {
		b.crlURL = ""
	}

	return nil
}

// checkParentLimits enforces what the CA's own certificate allows of a
// certificate that ends at notAfter.
func checkParentLimits(parent *x509.Certificate, tpl *certTemplate, notAfter time.Time) error {
	// An end-entity certificate may end with its issuer's, a CA certificate
	// has to end before it.
	if notAfter.After(parent.NotAfter) || (tpl.isCA && notAfter.Equal(parent.NotAfter)) {
		return newError(errInvalidArgs, "The certificate validity exceeds that of the issuing certificate authority, which ends at %s",
			parent.NotAfter.UTC().Format(time.RFC3339))
	}

	if tpl.isCA && parent.BasicConstraintsValid && parent.MaxPathLen >= 0 &&
		(tpl.pathLen == noPathLen || tpl.pathLen >= parent.MaxPathLen) {
		return newError(errInvalidArgs, "The path length of the certificate exceeds what the issuing certificate authority allows")
	}

	return nil
}

// recordIssued parses the issued certificate and returns its record.
func (s *MemoryStorage) recordIssued(a *authority, der []byte, req *issueRequest, caKey crypto.PublicKey) (*issuedCert, error) {
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, fmt.Errorf("issue certificate failed: %w", err)
	}

	serial := formatSerial(cert.SerialNumber)
	selfSigned := bytes.Equal(cert.RawIssuer, cert.RawSubject) && publicKeysEqual(caKey, cert.PublicKey)

	return &issuedCert{
		Arn:         a.CA.Arn + certificateARNSegment + serial,
		Serial:      serial,
		Certificate: encodePEM(pemCertificate, der),
		Subject:     cert.Subject.String(),
		TemplateArn: req.templateARN,
		NotBefore:   cert.NotBefore.UTC(),
		NotAfter:    cert.NotAfter.UTC(),
		IssuedAt:    s.now().UTC().Truncate(time.Second),
		SelfSigned:  selfSigned,
	}, nil
}

// formatSerial returns the lowercase hexadecimal form of a serial number.
func formatSerial(n *big.Int) string {
	return fmt.Sprintf("%x", n)
}

// serialFromARN returns the serial at the end of a certificate ARN.
func serialFromARN(arn string) string {
	_, serial, _ := strings.Cut(arn, certificateARNSegment)

	return serial
}

// errStoredNotPEM is returned when a stored certificate is not PEM.
var errStoredNotPEM = errors.New("stored certificate is not PEM")

// parseCertificatePEM parses the first certificate of a PEM string.
func parseCertificatePEM(data string) (*x509.Certificate, error) {
	block, _ := pem.Decode([]byte(data))
	if block == nil {
		return nil, errStoredNotPEM
	}

	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("failed to parse stored certificate: %w", err)
	}

	return cert, nil
}

// GetCertificate returns a certificate the CA issued, with the CA's chain.
func (s *MemoryStorage) GetCertificate(_ context.Context, in *GetCertificateInput) (*GetCertificateOutput, error) {
	if err := checkARN(in.CertificateArn); err != nil {
		return nil, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	a, err := s.usableLocked(in.CertificateAuthorityArn)
	if err != nil {
		return nil, err
	}

	issued, err := lookupCertificate(a, in.CertificateArn)
	if err != nil {
		return nil, err
	}

	return &GetCertificateOutput{Certificate: issued.Certificate, CertificateChain: chainOf(a, issued)}, nil
}

// lookupCertificate finds the certificate a CA issued under an ARN.
func lookupCertificate(a *authority, certificateARN string) (*issuedCert, error) {
	serial, ok := strings.CutPrefix(certificateARN, a.CA.Arn+certificateARNSegment)

	issued, found := a.Certs[serial]
	if !ok || !found {
		return nil, newError(errResourceNotFound, "Could not find certificate with ARN: %s", certificateARN)
	}

	return issued, nil
}

// revocationReasons maps each RevocationReason to its CRL reason code
// (RFC 5280, 5.3.1).
var revocationReasons = map[string]int{
	"UNSPECIFIED":                      0,
	"KEY_COMPROMISE":                   1,
	"CERTIFICATE_AUTHORITY_COMPROMISE": 2,
	"AFFILIATION_CHANGED":              3,
	"SUPERSEDED":                       4,
	"CESSATION_OF_OPERATION":           5,
	"PRIVILEGE_WITHDRAWN":              9,
	"A_A_COMPROMISE":                   10,
}

// RevokeCertificate revokes a certificate the CA issued and rewrites the CRL.
func (s *MemoryStorage) RevokeCertificate(ctx context.Context, in *RevokeCertificateInput) (*Empty, error) {
	if _, ok := revocationReasons[in.RevocationReason]; !ok {
		return nil, newError(errInvalidArgs, "RevocationReason %q is not valid", in.RevocationReason)
	}

	serial, err := normalizeSerial(in.CertificateSerial)
	if err != nil {
		return nil, err
	}

	if err := s.revoke(in, serial); err != nil {
		return nil, err
	}

	s.publishCRL(ctx, in.CertificateAuthorityArn)

	return &Empty{}, nil
}

// revoke marks the certificate with the serial as revoked.
func (s *MemoryStorage) revoke(in *RevokeCertificateInput, serial string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	a, err := s.usableLocked(in.CertificateAuthorityArn)
	if err != nil {
		return err
	}

	if a.Certificate == "" && len(a.Certs) == 0 {
		return newError(errInvalidState, "The certificate authority %s is %s and has not issued any certificate", a.CA.Arn, a.CA.Status)
	}

	issued, ok := a.Certs[serial]
	if !ok {
		return newError(errResourceNotFound, "Could not find certificate with serial %s", in.CertificateSerial)
	}

	// The AWS provider ignores this exact message when it destroys a root
	// certificate.
	if issued.SelfSigned {
		return newError(errInvalidRequest, "Self-signed certificate can not be revoked.")
	}

	if issued.RevokedAt != nil {
		return newError(errRequestAlreadyDone, "The certificate with serial %s has already been revoked", in.CertificateSerial)
	}

	revokedAt := s.now().UTC().Truncate(time.Second)
	issued.RevokedAt = &revokedAt
	issued.RevocationReason = in.RevocationReason

	s.saveLocked()

	return nil
}

// normalizeSerial converts a hexadecimal serial, with optional colons and
// leading zeros, to the form certificates are keyed by.
func normalizeSerial(serial string) (string, error) {
	cleaned := strings.ReplaceAll(strings.TrimPrefix(strings.ToLower(serial), "0x"), ":", "")

	n, ok := new(big.Int).SetString(cleaned, 16)
	if !ok || n.Sign() < 0 || len(serial) > maxSerialLength {
		return "", newError(errInvalidArgs, "CertificateSerial %q is not a hexadecimal serial number", serial)
	}

	return formatSerial(n), nil
}
