package acmpca

import (
	"bytes"
	"crypto"
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"encoding/base64"
	"slices"
	"time"
)

// Object identifiers of extensions that are derived rather than passed through.
var (
	oidExtSubjectKeyID          = asn1.ObjectIdentifier{2, 5, 29, 14}
	oidExtAuthorityKeyID        = asn1.ObjectIdentifier{2, 5, 29, 35}
	oidExtExtKeyUsage           = asn1.ObjectIdentifier{2, 5, 29, 37}
	oidExtCRLDistributionPoints = asn1.ObjectIdentifier{2, 5, 29, 31}
	oidPolicyQualifierCP        = asn1.ObjectIdentifier{1, 3, 6, 1, 5, 5, 7, 2, 1}
)

// emptyRDNSequence is the DER encoding of an empty distinguished name.
var emptyRDNSequence = []byte{0x30, 0x00}

// extensionSet collects the extensions of a certificate. The first extension
// added for an object identifier wins, so callers add them in the order of
// precedence the API documents: template, then API passthrough, then CSR
// passthrough.
type extensionSet struct {
	list []pkix.Extension
}

// add appends ext unless an extension with its object identifier is present.
func (e *extensionSet) add(ext pkix.Extension) {
	if e.index(ext.Id) < 0 {
		e.list = append(e.list, ext)
	}
}

// index returns the position of the extension with the identifier, or -1.
func (e *extensionSet) index(oid asn1.ObjectIdentifier) int {
	return slices.IndexFunc(e.list, func(ext pkix.Extension) bool { return ext.Id.Equal(oid) })
}

// certBuild holds what is needed to build and sign one certificate.
type certBuild struct {
	key           crypto.Signer
	issuerSubject []byte
	issuerKeyID   []byte
	// selfIssued is set when a root CA certifies its own key, which makes the
	// issuer name equal to the subject name.
	selfIssued bool
	// crlURL is the CRL distribution point of the CA, or empty.
	crlURL    string
	tpl       certTemplate
	csr       *x509.CertificateRequest
	api       *APIPassthrough
	algorithm x509.SignatureAlgorithm
	notBefore time.Time
	notAfter  time.Time
}

// apiExtensions returns the extensions supplied through the API, or nil when
// the template does not take them.
func (b *certBuild) apiExtensions() *Extensions {
	if !b.tpl.apiPassthrough || b.api == nil {
		return nil
	}

	return b.api.Extensions
}

// subject returns the DER distinguished name of the certificate: the one
// supplied through the API when the template takes it, else the CSR's.
func (b *certBuild) subject() ([]byte, error) {
	if b.tpl.apiPassthrough && b.api != nil && b.api.Subject != nil {
		if isEmptySubject(b.api.Subject) {
			return nil, newError(errInvalidArgs, "The ApiPassthrough Subject must set at least one attribute")
		}

		return subjectDER(b.api.Subject)
	}

	return b.csr.RawSubject, nil
}

// extensions assembles the extensions of the certificate.
func (b *certBuild) extensions() (*extensionSet, error) {
	set := &extensionSet{}

	if err := b.templateExtensions(set); err != nil {
		return nil, err
	}

	if api := b.apiExtensions(); api != nil {
		if err := b.apiPassthroughExtensions(set, api); err != nil {
			return nil, err
		}
	}

	b.csrExtensions(set)

	return set, nil
}

// templateKeyUsage returns the key usage the template defines for the CSR key.
func (b *certBuild) templateKeyUsage() x509.KeyUsage {
	if !b.tpl.keyUsageByKeyType {
		return b.tpl.keyUsage
	}

	if _, ok := b.csr.PublicKey.(*ecdsa.PublicKey); ok {
		return x509.KeyUsageDigitalSignature | x509.KeyUsageKeyAgreement
	}

	return x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment
}

// templateExtensions adds what the template and the CA configuration define.
func (b *certBuild) templateExtensions(set *extensionSet) error {
	bc, err := basicConstraintsExtension(b.tpl.isCA, b.tpl.pathLen, b.tpl.criticalBC)
	if err != nil {
		return err
	}

	set.add(bc)

	if usage := b.templateKeyUsage(); usage != 0 {
		ku, err := keyUsageExtension(usage)
		if err != nil {
			return err
		}

		set.add(ku)
	}

	if len(b.tpl.extKeyUsage) > 0 {
		eku, err := extKeyUsageExtension(b.tpl.extKeyUsage)
		if err != nil {
			return err
		}

		eku.Critical = b.tpl.criticalEKU
		set.add(eku)
	}

	if b.crlURL != "" && !b.tpl.root {
		cdp, err := crlDistributionPointsExtension(b.crlURL)
		if err != nil {
			return err
		}

		set.add(cdp)
	}

	return nil
}

// apiPassthroughExtensions adds the extensions supplied through the API.
func (b *certBuild) apiPassthroughExtensions(set *extensionSet, api *Extensions) error {
	if err := checkExtensionLimits(api); err != nil {
		return err
	}

	for _, build := range []func(*extensionSet, *Extensions) error{
		apiKeyUsage, apiExtKeyUsage, apiAlternativeNames, apiPolicies, b.apiCustomExtensions,
	} {
		if err := build(set, api); err != nil {
			return err
		}
	}

	return nil
}

// Limits of the ApiPassthrough extension lists.
const (
	maxPolicies             = 20
	maxExtKeyUsages         = 20
	maxAlternativeNames     = 150
	maxCustomExtensions     = 150
	maxCustomExtensionValue = 4096
)

// checkExtensionLimits enforces the list sizes of ApiPassthrough.
func checkExtensionLimits(api *Extensions) error {
	if len(api.CertificatePolicies) > maxPolicies || len(api.ExtendedKeyUsage) > maxExtKeyUsages ||
		len(api.SubjectAlternativeNames) > maxAlternativeNames || len(api.CustomExtensions) > maxCustomExtensions {
		return newError(errInvalidArgs, "An ApiPassthrough extension list has too many entries")
	}

	return nil
}

// apiKeyUsage adds the key usage supplied through the API.
func apiKeyUsage(set *extensionSet, api *Extensions) error {
	usage := keyUsageFrom(api.KeyUsage)
	if usage == 0 {
		return nil
	}

	ext, err := keyUsageExtension(usage)
	if err != nil {
		return err
	}

	set.add(ext)

	return nil
}

// apiExtKeyUsage adds the extended key usage supplied through the API.
func apiExtKeyUsage(set *extensionSet, api *Extensions) error {
	if len(api.ExtendedKeyUsage) == 0 {
		return nil
	}

	oids, err := ekuOIDsOf(api.ExtendedKeyUsage)
	if err != nil {
		return err
	}

	ext, err := extKeyUsageExtension(oids)
	if err != nil {
		return err
	}

	set.add(ext)

	return nil
}

// apiAlternativeNames adds the subject alternative names supplied through the API.
func apiAlternativeNames(set *extensionSet, api *Extensions) error {
	if len(api.SubjectAlternativeNames) == 0 {
		return nil
	}

	ext, err := sanExtension(api.SubjectAlternativeNames)
	if err != nil {
		return err
	}

	set.add(ext)

	return nil
}

// apiPolicies adds the certificate policies supplied through the API.
func apiPolicies(set *extensionSet, api *Extensions) error {
	if len(api.CertificatePolicies) == 0 {
		return nil
	}

	ext, err := policiesExtension(api.CertificatePolicies)
	if err != nil {
		return err
	}

	set.add(ext)

	return nil
}

// apiCustomExtensions adds the custom extensions supplied through the API. The
// subject key identifier always comes from the CSR, and the authority key
// identifier from the CA except on root templates.
func (b *certBuild) apiCustomExtensions(set *extensionSet, api *Extensions) error {
	for _, custom := range api.CustomExtensions {
		oid, err := parseOID(custom.ObjectIdentifier)
		if err != nil {
			return err
		}

		value, err := base64.StdEncoding.DecodeString(custom.Value)
		if err != nil || custom.Value == "" || len(custom.Value) > maxCustomExtensionValue {
			return newError(errInvalidArgs, "The value of custom extension %s is not valid base64", custom.ObjectIdentifier)
		}

		if oid.Equal(oidExtSubjectKeyID) || (oid.Equal(oidExtAuthorityKeyID) && !b.tpl.root) {
			continue
		}

		set.add(pkix.Extension{Id: oid, Critical: custom.Critical != nil && *custom.Critical, Value: value})
	}

	return nil
}

// csrExtensions adds the CSR's subject alternative names, which every
// non-blank template copies, and the rest of its extensions for CSR
// passthrough templates.
func (b *certBuild) csrExtensions(set *extensionSet) {
	for _, ext := range b.csr.Extensions {
		derived := ext.Id.Equal(oidExtSubjectKeyID) || ext.Id.Equal(oidExtAuthorityKeyID)
		if ext.Id.Equal(oidExtSAN) || (b.tpl.csrPassthrough && !derived) {
			set.add(ext)
		}
	}
}

// distributionPoint is the ASN.1 form of a CRL distribution point.
type distributionPoint struct {
	Name distributionPointName `asn1:"optional,tag:0"`
}

// distributionPointName is the ASN.1 form of a full distribution point name.
type distributionPointName struct {
	FullName []asn1.RawValue `asn1:"optional,tag:0"`
}

// crlDistributionPointsExtension encodes a CRL distribution points extension.
func crlDistributionPointsExtension(url string) (pkix.Extension, error) {
	point := distributionPoint{Name: distributionPointName{FullName: []asn1.RawValue{contextValue(tagURI, false, []byte(url))}}}

	der, err := asn1.Marshal([]distributionPoint{point})
	if err != nil {
		return pkix.Extension{}, newError(errInvalidArgs, "The CRL distribution point cannot be encoded: %v", err)
	}

	return pkix.Extension{Id: oidExtCRLDistributionPoints, Value: der}, nil
}

// extKeyUsageExtension encodes an extended key usage extension.
func extKeyUsageExtension(oids []asn1.ObjectIdentifier) (pkix.Extension, error) {
	der, err := asn1.Marshal(oids)
	if err != nil {
		return pkix.Extension{}, newError(errInvalidArgs, "ExtendedKeyUsage cannot be encoded: %v", err)
	}

	return pkix.Extension{Id: oidExtExtKeyUsage, Value: der}, nil
}

// ekuOIDsOf resolves API extended key usages to object identifiers.
func ekuOIDsOf(usages []ExtendedKeyUsage) ([]asn1.ObjectIdentifier, error) {
	oids := make([]asn1.ObjectIdentifier, 0, len(usages))

	for _, u := range usages {
		if u.ExtendedKeyUsageObjectIdentifier != "" {
			oid, err := parseOID(u.ExtendedKeyUsageObjectIdentifier)
			if err != nil {
				return nil, err
			}

			oids = append(oids, oid)

			continue
		}

		oid, ok := ekuOIDs[u.ExtendedKeyUsageType]
		if !ok {
			return nil, newError(errInvalidArgs, "Unsupported ExtendedKeyUsageType %q", u.ExtendedKeyUsageType)
		}

		oids = append(oids, oid)
	}

	return oids, nil
}

// policyInformation is the ASN.1 form of a certificate policy.
type policyInformation struct {
	ID         asn1.ObjectIdentifier
	Qualifiers []policyQualifier `asn1:"optional"`
}

// policyQualifier is the ASN.1 form of a CPS qualifier.
type policyQualifier struct {
	ID  asn1.ObjectIdentifier
	CPS string `asn1:"ia5"`
}

// policiesExtension encodes a certificate policies extension.
func policiesExtension(policies []PolicyInformation) (pkix.Extension, error) {
	infos := make([]policyInformation, 0, len(policies))

	for _, p := range policies {
		oid, err := parseOID(p.CertPolicyID)
		if err != nil {
			return pkix.Extension{}, err
		}

		info := policyInformation{ID: oid}

		for _, q := range p.PolicyQualifiers {
			if q.Qualifier == nil || q.PolicyQualifierID != "CPS" {
				return pkix.Extension{}, newError(errInvalidArgs, "Only CPS policy qualifiers with a CpsUri are supported")
			}

			info.Qualifiers = append(info.Qualifiers, policyQualifier{ID: oidPolicyQualifierCP, CPS: q.Qualifier.CPSURI})
		}

		infos = append(infos, info)
	}

	der, err := asn1.Marshal(infos)
	if err != nil {
		return pkix.Extension{}, newError(errInvalidArgs, "CertificatePolicies cannot be encoded: %v", err)
	}

	return pkix.Extension{Id: oidExtCertPolicies, Value: der}, nil
}

// sign builds the certificate and signs it with the CA key. It returns the
// DER certificate.
func (b *certBuild) sign() ([]byte, error) {
	subject, err := b.subject()
	if err != nil {
		return nil, err
	}

	set, err := b.extensions()
	if err != nil {
		return nil, err
	}

	if bytes.Equal(subject, emptyRDNSequence) {
		i := set.index(oidExtSAN)
		if i < 0 {
			return nil, newError(errMalformedCSR, "The CSR must provide a subject name or a subject alternative name")
		}

		// RFC 5280, 4.2.1.6: it is the only name, so it must be critical.
		set.list[i].Critical = true
	}

	template, err := b.template(subject, set.list)
	if err != nil {
		return nil, err
	}

	issuerSubject := b.issuerSubject
	if b.selfIssued {
		issuerSubject = subject
	}

	issuer := &x509.Certificate{RawSubject: issuerSubject, SubjectKeyId: b.issuerKeyID, PublicKey: b.key.Public()}

	der, err := x509.CreateCertificate(rand.Reader, template, issuer, b.csr.PublicKey, b.key)
	if err != nil {
		return nil, newError(errMalformedCSR, "The certificate cannot be issued for this request: %v", err)
	}

	return der, nil
}

// template returns the x509 template of the certificate.
func (b *certBuild) template(subject []byte, extensions []pkix.Extension) (*x509.Certificate, error) {
	serial, err := newSerial()
	if err != nil {
		return nil, err
	}

	ski, err := subjectKeyID(b.csr.PublicKey)
	if err != nil {
		return nil, err
	}

	template := &x509.Certificate{
		SerialNumber:       serial,
		RawSubject:         subject,
		NotBefore:          b.notBefore,
		NotAfter:           b.notAfter,
		SignatureAlgorithm: b.algorithm,
		SubjectKeyId:       ski,
		ExtraExtensions:    extensions,
	}
	if !b.tpl.root {
		template.AuthorityKeyId = b.issuerKeyID
	}

	return template, nil
}
