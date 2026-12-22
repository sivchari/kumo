package acmpca

import (
	"bytes"
	"context"
	"crypto/x509"
	"encoding/asn1"
	"encoding/pem"
	"strings"
	"time"
)

// Size limits of an imported certificate and chain.
const (
	maxCertificateBytes = 32 * 1024
	maxChainBytes       = 2 * 1024 * 1024
)

// allowedCriticalExtensions are the extensions an imported CA certificate may
// mark critical; any other critical extension is rejected.
var allowedCriticalExtensions = map[string]bool{
	oidExtAuthorityKeyID.String():                true,
	oidExtBasicConstraints.String():              true,
	oidExtCertPolicies.String():                  true,
	oidExtExtKeyUsage.String():                   true,
	asn1.ObjectIdentifier{2, 5, 29, 54}.String(): true, // inhibit anyPolicy
	asn1.ObjectIdentifier{2, 5, 29, 18}.String(): true, // issuer alternative name
	oidExtKeyUsage.String():                      true,
	asn1.ObjectIdentifier{2, 5, 29, 30}.String(): true, // name constraints
	asn1.ObjectIdentifier{2, 5, 29, 33}.String(): true, // policy mappings
	oidExtSAN.String():                           true,
	asn1.ObjectIdentifier{2, 5, 29, 9}.String():  true, // subject directory attributes
	oidExtSubjectKeyID.String():                  true,
	oidExtSIA.String():                           true,
}

// importedCertificate is a validated CA certificate and chain.
type importedCertificate struct {
	cert  *x509.Certificate
	chain []*x509.Certificate
}

// ImportCertificateAuthorityCertificate installs the signed certificate of a
// CA, moving a CA in the PENDING_CERTIFICATE state to ACTIVE.
func (s *MemoryStorage) ImportCertificateAuthorityCertificate(ctx context.Context, in *ImportCertificateAuthorityCertificateInput) (*Empty, error) {
	if err := s.installCertificate(in); err != nil {
		return nil, err
	}

	s.publishCRL(ctx, in.CertificateAuthorityArn)

	return &Empty{}, nil
}

// installCertificate verifies an imported certificate and makes it the CA's.
func (s *MemoryStorage) installCertificate(in *ImportCertificateAuthorityCertificateInput) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	a, err := s.usableLocked(in.CertificateAuthorityArn)
	if err != nil {
		return err
	}

	if a.CA.Status == statusDisabled {
		return newError(errInvalidState, "The certificate of a %s certificate authority cannot be updated", statusDisabled)
	}

	now := s.now()

	imported, err := verifyImport(a, in, now)
	if err != nil {
		return err
	}

	a.Certificate = encodePEM(pemCertificate, imported.cert.Raw)
	a.Chain = encodeChain(imported.chain)
	a.Subject = imported.cert.RawSubject

	a.CA.Serial = formatSerial(imported.cert.SerialNumber)
	a.CA.NotBefore = timestampOf(imported.cert.NotBefore)
	a.CA.NotAfter = timestampOf(imported.cert.NotAfter)

	if a.CA.Status == statusPendingCertificate || a.CA.Status == statusExpired {
		status := statusActive
		if a.CA.Status == statusExpired && a.DisabledBeforeExpiry {
			status = statusDisabled
		}

		a.setStatus(status, now.UTC().Truncate(time.Second))
	}

	s.saveLocked()

	return nil
}

// encodeChain returns the PEM encoding of certs, in order.
func encodeChain(certs []*x509.Certificate) string {
	var b strings.Builder

	for _, c := range certs {
		b.WriteString(encodePEM(pemCertificate, c.Raw))
	}

	return b.String()
}

// verifyImport validates the certificate and chain of an import request
// against the rules the API documents.
func verifyImport(a *authority, in *ImportCertificateAuthorityCertificateInput, now time.Time) (*importedCertificate, error) {
	if len(in.Certificate) > maxCertificateBytes || len(in.CertificateChain) > maxChainBytes {
		return nil, newError(errMalformedCertificate, "The certificate or certificate chain exceeds the maximum size")
	}

	certs, err := parsePEMCertificates(in.Certificate)
	if err != nil {
		return nil, err
	}

	if len(certs) != 1 {
		return nil, newError(errMalformedCertificate, "Certificate must contain exactly one PEM-encoded certificate")
	}

	chain, err := parsePEMCertificates(in.CertificateChain)
	if err != nil {
		return nil, err
	}

	imported := &importedCertificate{cert: certs[0], chain: chain}

	if err := checkImportedCertificate(a, imported, now); err != nil {
		return nil, err
	}

	if err := checkImportType(a.CA.Type, imported); err != nil {
		return nil, err
	}

	if err := checkChain(imported); err != nil {
		return nil, err
	}

	return imported, nil
}

// parsePEMCertificates decodes every certificate of a PEM bundle.
func parsePEMCertificates(data []byte) ([]*x509.Certificate, error) {
	var certs []*x509.Certificate

	rest := data

	for {
		var block *pem.Block

		block, rest = pem.Decode(rest)
		if block == nil {
			break
		}

		if block.Type != pemCertificate {
			return nil, newError(errMalformedCertificate, "Unexpected PEM block %q; only certificates are accepted", block.Type)
		}

		cert, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return nil, newError(errMalformedCertificate, "A certificate cannot be parsed: %v", err)
		}

		certs = append(certs, cert)
	}

	if len(bytes.TrimSpace(rest)) > 0 {
		return nil, newError(errMalformedCertificate, "The PEM data contains content that is not a certificate")
	}

	return certs, nil
}

// checkImportedCertificate validates the certificate being imported itself:
// it is a CA, current, uses only allowed critical extensions, and carries the
// public key of the CA.
func checkImportedCertificate(a *authority, imported *importedCertificate, now time.Time) error {
	cert := imported.cert

	if !cert.BasicConstraintsValid || !cert.IsCA {
		return newError(errMalformedCertificate, "The certificate is not a CA certificate")
	}

	for _, c := range append([]*x509.Certificate{cert}, imported.chain...) {
		if err := checkCriticalExtensions(c); err != nil {
			return err
		}

		if now.Before(c.NotBefore) || now.After(c.NotAfter) {
			return newError(errMalformedCertificate, "The certificate %q is not valid at this time", c.Subject.String())
		}
	}

	key, err := parseKey(a.Key)
	if err != nil {
		return newError(errRequestFailed, "The certificate authority key cannot be read")
	}

	if !publicKeysEqual(key.Public(), cert.PublicKey) {
		return newError(errMalformedCertificate, "The public key of the certificate does not match the certificate authority's key")
	}

	return nil
}

// checkCriticalExtensions rejects an extension marked critical that the API
// does not allow to be.
func checkCriticalExtensions(cert *x509.Certificate) error {
	for _, ext := range cert.Extensions {
		if ext.Critical && !allowedCriticalExtensions[ext.Id.String()] {
			return newError(errMalformedCertificate, "The certificate %q marks the extension %s critical, which is not allowed",
				cert.Subject.String(), ext.Id)
		}

		if ext.Id.Equal(oidExtBasicConstraints) && !ext.Critical {
			return newError(errMalformedCertificate, "The basic constraints of the certificate %q must be critical", cert.Subject.String())
		}
	}

	return nil
}

// isSelfSigned reports whether cert is signed by its own key.
func isSelfSigned(cert *x509.Certificate) bool {
	return bytes.Equal(cert.RawIssuer, cert.RawSubject) &&
		cert.CheckSignature(cert.SignatureAlgorithm, cert.RawTBSCertificate, cert.Signature) == nil
}

// checkImportType applies the rules that depend on the type of the CA: a
// root CA takes a self-signed certificate and no chain, a subordinate CA a
// certificate signed by another CA and the chain up to its root.
func checkImportType(caType string, imported *importedCertificate) error {
	selfSigned := isSelfSigned(imported.cert)

	if caType == caTypeRoot {
		if !selfSigned {
			return newError(errInvalidRequest, "Only a self-signed certificate can be imported as a root CA")
		}

		if len(imported.chain) > 0 {
			return newError(errInvalidRequest, "A root CA certificate has no certificate chain")
		}

		return nil
	}

	if selfSigned {
		return newError(errInvalidRequest, "A self-signed certificate cannot be imported as a subordinate CA")
	}

	if len(imported.chain) == 0 {
		return newError(errInvalidRequest, "A certificate chain is required to import a subordinate CA certificate")
	}

	for _, c := range imported.chain {
		if bytes.Equal(c.Raw, imported.cert.Raw) {
			return newError(errInvalidRequest, "The certificate chain must not include the certificate being imported")
		}
	}

	return nil
}

// checkChain verifies that each certificate is signed by the next one, that
// the chain ends in a self-signed root, and that no CA in it has a path
// length constraint the imported certificate would exceed.
func checkChain(imported *importedCertificate) error {
	child := imported.cert

	for i, parent := range imported.chain {
		// CheckSignatureFrom verifies the signature only, so the names that
		// link the path are compared apart (RFC 5280, 6.1.3).
		if !bytes.Equal(child.RawIssuer, parent.RawSubject) {
			return newError(errCertificateMismatch, "The issuer %q of the certificate %q is not the subject %q of the next certificate in the chain",
				child.Issuer.String(), child.Subject.String(), parent.Subject.String())
		}

		if err := child.CheckSignatureFrom(parent); err != nil {
			return newError(errCertificateMismatch, "The certificate %q is not signed by %q in the chain: %v",
				child.Subject.String(), parent.Subject.String(), err)
		}

		if parent.BasicConstraintsValid && parent.MaxPathLen >= 0 && i >= parent.MaxPathLen {
			return newError(errCertificateMismatch, "The path length constraint of %q does not allow the certificate %q below it",
				parent.Subject.String(), imported.cert.Subject.String())
		}

		child = parent
	}

	if len(imported.chain) > 0 && !isSelfSigned(child) {
		return newError(errCertificateMismatch, "The certificate chain must end with a self-signed root certificate")
	}

	return nil
}
