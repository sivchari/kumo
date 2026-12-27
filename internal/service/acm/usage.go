package acm

import (
	"crypto/ecdsa"
	"crypto/rsa"
	"crypto/x509"
	"encoding/asn1"
	"encoding/pem"
	"strings"
)

const (
	// usageCustom is the usage of an extension the API has no value for.
	usageCustom = "CUSTOM"
	// usageAny and usageNone are values only a filter names.
	usageAny  = "ANY"
	usageNone = "NONE"
)

// keyUsageNames are the KeyUsage values of the bits a certificate can set.
var keyUsageNames = []struct {
	bit  x509.KeyUsage
	name string
}{
	{x509.KeyUsageDigitalSignature, "DIGITAL_SIGNATURE"},
	{x509.KeyUsageContentCommitment, "NON_REPUDIATION"},
	{x509.KeyUsageKeyEncipherment, "KEY_ENCIPHERMENT"},
	{x509.KeyUsageDataEncipherment, "DATA_ENCIPHERMENT"},
	{x509.KeyUsageKeyAgreement, "KEY_AGREEMENT"},
	{x509.KeyUsageCertSign, "CERTIFICATE_SIGNING"},
	{x509.KeyUsageCRLSign, "CRL_SIGNING"},
	{x509.KeyUsageEncipherOnly, "ENCIPHER_ONLY"},
	{x509.KeyUsageDecipherOnly, "DECIPHER_ONLY"},
}

// extendedKeyUsageValues are the ExtendedKeyUsage values of the extensions, with
// their object identifiers.
var extendedKeyUsageValues = map[x509.ExtKeyUsage]ExtendedKeyUsage{
	x509.ExtKeyUsageAny:             {Name: usageAny, OID: "2.5.29.37.0"},
	x509.ExtKeyUsageServerAuth:      {Name: "TLS_WEB_SERVER_AUTHENTICATION", OID: "1.3.6.1.5.5.7.3.1"},
	x509.ExtKeyUsageClientAuth:      {Name: "TLS_WEB_CLIENT_AUTHENTICATION", OID: "1.3.6.1.5.5.7.3.2"},
	x509.ExtKeyUsageCodeSigning:     {Name: "CODE_SIGNING", OID: "1.3.6.1.5.5.7.3.3"},
	x509.ExtKeyUsageEmailProtection: {Name: "EMAIL_PROTECTION", OID: "1.3.6.1.5.5.7.3.4"},
	x509.ExtKeyUsageIPSECEndSystem:  {Name: "IPSEC_END_SYSTEM", OID: "1.3.6.1.5.5.7.3.5"},
	x509.ExtKeyUsageIPSECTunnel:     {Name: "IPSEC_TUNNEL", OID: "1.3.6.1.5.5.7.3.6"},
	x509.ExtKeyUsageIPSECUser:       {Name: "IPSEC_USER", OID: "1.3.6.1.5.5.7.3.7"},
	x509.ExtKeyUsageTimeStamping:    {Name: "TIME_STAMPING", OID: "1.3.6.1.5.5.7.3.8"},
	x509.ExtKeyUsageOCSPSigning:     {Name: "OCSP_SIGNING", OID: "1.3.6.1.5.5.7.3.9"},
}

// isKeyUsage reports whether a filter can name the KeyUsage value.
func isKeyUsage(value string) bool {
	if value == usageAny || value == usageCustom {
		return true
	}

	for _, usage := range keyUsageNames {
		if usage.name == value {
			return true
		}
	}

	return false
}

// isExtendedKeyUsage reports whether a filter can name the ExtendedKeyUsage value.
func isExtendedKeyUsage(value string) bool {
	if value == usageNone || value == usageCustom {
		return true
	}

	for _, usage := range extendedKeyUsageValues {
		if usage.Name == value {
			return true
		}
	}

	return false
}

func keyUsagesOf(bits x509.KeyUsage) []KeyUsage {
	var usages []KeyUsage

	for _, usage := range keyUsageNames {
		if bits&usage.bit != 0 {
			usages = append(usages, KeyUsage{Name: usage.name})
		}
	}

	return usages
}

func extendedKeyUsagesOf(known []x509.ExtKeyUsage, unknown []asn1.ObjectIdentifier) []ExtendedKeyUsage {
	usages := make([]ExtendedKeyUsage, 0, len(known)+len(unknown))

	for _, extension := range known {
		usage, ok := extendedKeyUsageValues[extension]
		if !ok {
			usage = ExtendedKeyUsage{Name: usageCustom}
		}

		usages = append(usages, usage)
	}

	for _, oid := range unknown {
		usages = append(usages, ExtendedKeyUsage{Name: usageCustom, OID: oid.String()})
	}

	return usages
}

// leafKeyUsage returns the key usage of the certificates kumo issues.
func leafKeyUsage(isRSA bool) x509.KeyUsage {
	if isRSA {
		return x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment
	}

	return x509.KeyUsageDigitalSignature
}

// leafExtKeyUsages returns the extended key usages of the certificates kumo
// issues.
func leafExtKeyUsages() []x509.ExtKeyUsage {
	return []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}
}

// describeIssued sets the usages of a certificate kumo issues.
func describeIssued(cert *Certificate) {
	cert.KeyUsages = keyUsagesOf(leafKeyUsage(keySpecs[cert.KeyAlgorithm].rsaBits > 0))
	cert.ExtendedKeyUsages = extendedKeyUsagesOf(leafExtKeyUsages(), nil)
}

// keyAlgorithmOf returns the KeyAlgorithm value of the public key, and false
// for a key that has none.
func keyAlgorithmOf(publicKey any) (string, bool) {
	var matches func(keySpec) bool

	switch key := publicKey.(type) {
	case *rsa.PublicKey:
		matches = func(spec keySpec) bool { return spec.rsaBits == key.N.BitLen() }
	case *ecdsa.PublicKey:
		matches = func(spec keySpec) bool { return spec.curve == key.Curve }
	default:
		return "", false
	}

	for name, spec := range keySpecs {
		if matches(spec) {
			return name, true
		}
	}

	return "", false
}

// unsupportedCurve ends the error x509 returns for a certificate whose curve it
// does not know.
const unsupportedCurve = "unsupported elliptic curve"

// describeImported sets what the certificate body of an imported certificate
// says about it: its key algorithm and usages. It reports false for a key ACM
// cannot import, leaving KeyAlgorithm empty as no value of it names that key. A
// body that is no PEM certificate x509 reads is left as it is.
// https://docs.aws.amazon.com/acm/latest/userguide/import-certificate-prerequisites.html
func describeImported(cert *Certificate) bool {
	block, _ := pem.Decode([]byte(cert.CertificateBody))
	if block == nil {
		return true
	}

	parsed, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		if !strings.HasSuffix(err.Error(), unsupportedCurve) {
			return true
		}

		cert.KeyAlgorithm = ""

		return false
	}

	algorithm, ok := keyAlgorithmOf(parsed.PublicKey)
	cert.KeyAlgorithm = algorithm
	cert.KeyUsages = keyUsagesOf(parsed.KeyUsage)
	cert.ExtendedKeyUsages = extendedKeyUsagesOf(parsed.ExtKeyUsage, parsed.UnknownExtKeyUsage)

	return ok
}

// describeStored sets the algorithm and usages of a loaded certificate that has
// no usages, as none of a snapshot written before has: an imported one is held
// there as RSA_2048 whatever its key is. A certificate with usages is left as it
// was saved.
func describeStored(cert *Certificate) {
	switch {
	case len(cert.KeyUsages) > 0 || len(cert.ExtendedKeyUsages) > 0:
	case cert.Type == certificateTypeImported:
		describeImported(cert)
	case cert.IssuedAt != nil:
		describeIssued(cert)
	}
}
