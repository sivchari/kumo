package acmpca

import (
	"crypto/x509"
	"encoding/asn1"
	"strconv"
	"strings"
)

// Extended key usage object identifiers.
var (
	oidEKUServerAuth      = asn1.ObjectIdentifier{1, 3, 6, 1, 5, 5, 7, 3, 1}
	oidEKUClientAuth      = asn1.ObjectIdentifier{1, 3, 6, 1, 5, 5, 7, 3, 2}
	oidEKUCodeSigning     = asn1.ObjectIdentifier{1, 3, 6, 1, 5, 5, 7, 3, 3}
	oidEKUEmailProtection = asn1.ObjectIdentifier{1, 3, 6, 1, 5, 5, 7, 3, 4}
	oidEKUTimeStamping    = asn1.ObjectIdentifier{1, 3, 6, 1, 5, 5, 7, 3, 8}
	oidEKUOCSPSigning     = asn1.ObjectIdentifier{1, 3, 6, 1, 5, 5, 7, 3, 9}
	oidEKUSmartCardLogin  = asn1.ObjectIdentifier{1, 3, 6, 1, 4, 1, 311, 20, 2, 2}
	oidEKUDocumentSigning = asn1.ObjectIdentifier{1, 3, 6, 1, 4, 1, 311, 10, 3, 12}
	oidEKUCertTransparent = asn1.ObjectIdentifier{1, 3, 6, 1, 4, 1, 11129, 2, 4, 4}
)

// ekuOIDs maps the ExtendedKeyUsageType values to their object identifiers.
var ekuOIDs = map[string]asn1.ObjectIdentifier{
	"SERVER_AUTH":              oidEKUServerAuth,
	"CLIENT_AUTH":              oidEKUClientAuth,
	"CODE_SIGNING":             oidEKUCodeSigning,
	"EMAIL_PROTECTION":         oidEKUEmailProtection,
	"TIME_STAMPING":            oidEKUTimeStamping,
	"OCSP_SIGNING":             oidEKUOCSPSigning,
	"SMART_CARD_LOGIN":         oidEKUSmartCardLogin,
	"DOCUMENT_SIGNING":         oidEKUDocumentSigning,
	"CERTIFICATE_TRANSPARENCY": oidEKUCertTransparent,
}

// Template ARN pieces: arn:aws:acm-pca:::template/<Name>/V1, where <Name> is a
// base template optionally followed by a passthrough suffix.
const (
	templateARNPrefix  = "arn:aws:acm-pca:::template/"
	templateARNVersion = "/V1"
	defaultTemplate    = "EndEntityCertificate"
	maxTemplatePathLen = 3
	noPathLen          = -1
)

// Passthrough suffixes of a template name.
const (
	suffixNone   = ""
	suffixAPI    = "_APIPassthrough"
	suffixCSR    = "_CSRPassthrough"
	suffixAPICSR = "_APICSRPassthrough"
)

// caKeyUsage is the key usage of the non-blank CA templates.
const caKeyUsage = x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign | x509.KeyUsageCRLSign

// certTemplate is what one certificate template defines.
type certTemplate struct {
	// isCA, pathLen and criticalBC are the basic constraints. pathLen is
	// noPathLen when the template sets no path length constraint.
	isCA       bool
	pathLen    int
	criticalBC bool
	// root is set for the templates of self-signed root CA certificates,
	// which carry neither an authority key identifier nor a CRL distribution
	// point of their own.
	root bool
	// keyUsage and extKeyUsage are what the template itself defines; a zero
	// value leaves the extension to passthrough.
	keyUsage    x509.KeyUsage
	extKeyUsage []asn1.ObjectIdentifier
	// keyUsageByKeyType adds the key usage that depends on the algorithm of
	// the certified public key.
	keyUsageByKeyType bool
	criticalEKU       bool
	// apiPassthrough and csrPassthrough say where the values the template does
	// not define may come from.
	apiPassthrough bool
	csrPassthrough bool
}

// certTemplates maps a template name, including its passthrough suffix, to its
// definition.
var certTemplates = buildTemplates()

// templateSet collects the variants of the templates.
type templateSet map[string]certTemplate

// add registers the variant of a template for each suffix.
func (s templateSet) add(name string, def *certTemplate, suffixes ...string) {
	for _, suffix := range suffixes {
		t := *def
		t.apiPassthrough = suffix == suffixAPI || suffix == suffixAPICSR
		t.csrPassthrough = suffix == suffixCSR || suffix == suffixAPICSR
		s[name+suffix] = t
	}
}

// buildTemplates lists the templates AWS Private CA documents.
func buildTemplates() templateSet {
	s := templateSet{}
	s.addEndEntity()
	s.addCA()

	return s
}

// addEndEntity registers the end-entity, code signing and OCSP templates.
func (s templateSet) addEndEntity() {
	variants := []string{suffixNone, suffixCSR, suffixAPI, suffixAPICSR}
	blankVariants := []string{suffixCSR, suffixAPI, suffixAPICSR}

	tls := map[string][]asn1.ObjectIdentifier{
		defaultTemplate:                  {oidEKUServerAuth, oidEKUClientAuth},
		"EndEntityClientAuthCertificate": {oidEKUClientAuth},
		"EndEntityServerAuthCertificate": {oidEKUServerAuth},
	}
	for name, eku := range tls {
		s.add(name, &certTemplate{pathLen: noPathLen, keyUsageByKeyType: true, extKeyUsage: eku}, variants...)
	}

	signing := map[string]asn1.ObjectIdentifier{
		"CodeSigningCertificate": oidEKUCodeSigning,
		"OCSPSigningCertificate": oidEKUOCSPSigning,
	}
	for name, eku := range signing {
		s.add(name, &certTemplate{
			pathLen: noPathLen, keyUsage: x509.KeyUsageDigitalSignature,
			extKeyUsage: []asn1.ObjectIdentifier{eku}, criticalEKU: true,
		}, variants...)
	}

	s.add("BlankEndEntityCertificate", &certTemplate{pathLen: noPathLen}, blankVariants...)
	s.add("BlankEndEntityCertificate_CriticalBasicConstraints",
		&certTemplate{pathLen: noPathLen, criticalBC: true}, blankVariants...)
}

// addCA registers the root and subordinate CA templates.
func (s templateSet) addCA() {
	root := certTemplate{isCA: true, pathLen: noPathLen, criticalBC: true, root: true}
	s.add("BlankRootCACertificate", &root, suffixAPI)

	root.keyUsage = caKeyUsage
	s.add("RootCACertificate", &root, suffixNone, suffixAPI)

	for n := range maxTemplatePathLen + 1 {
		pathLen := "_PathLen" + strconv.Itoa(n)
		ca := certTemplate{isCA: true, pathLen: n, criticalBC: true}

		s.add("BlankSubordinateCACertificate"+pathLen, &ca, suffixCSR, suffixAPI, suffixAPICSR)

		blankRoot := ca
		blankRoot.root = true
		s.add("BlankRootCACertificate"+pathLen, &blankRoot, suffixAPI)

		ca.keyUsage = caKeyUsage
		s.add("SubordinateCACertificate"+pathLen, &ca, suffixNone, suffixCSR, suffixAPI, suffixAPICSR)
	}
}

// parseTemplateARN resolves a TemplateArn; an empty ARN selects the default
// end-entity template. It returns the effective ARN with the definition.
func parseTemplateARN(arn string) (certTemplate, string, error) {
	if arn == "" {
		arn = templateARNPrefix + defaultTemplate + templateARNVersion
	}

	name, hasPrefix := strings.CutPrefix(arn, templateARNPrefix)
	name, hasVersion := strings.CutSuffix(name, templateARNVersion)

	tpl, ok := certTemplates[name]
	if !hasPrefix || !hasVersion || !ok {
		return certTemplate{}, "", newError(errInvalidArgs, "Unsupported certificate template %q", arn)
	}

	return tpl, arn, nil
}
