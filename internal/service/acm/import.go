package acm

import (
	"bytes"
	"cmp"
	"crypto"
	"crypto/ecdsa"
	"crypto/rsa"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"fmt"
	"slices"
	"strings"
	"time"
)

// Size limits of what ImportCertificate takes, in bytes. For the private key
// the API reference allows 8192 in the parameter and "no larger than 5 KB
// (5,120 bytes)" in its guidelines; kumo holds it to the guideline.
// https://docs.aws.amazon.com/acm/latest/APIReference/API_ImportCertificate.html
const (
	maxCertificateSize = 32768
	maxPrivateKeySize  = 5120
	maxChainSize       = 2097152
	maxOCSPURLLength   = 1000
)

// PEM block types of a private key to import, and of the curve parameters
// OpenSSL writes before an EC key.
const (
	pemTypeRSAPrivateKey = "RSA PRIVATE KEY"
	pemTypeECPrivateKey  = "EC PRIVATE KEY"
	pemTypeECParameters  = "EC PARAMETERS"
)

// signatureAlgorithms holds, for the signature of an imported certificate, the
// SignatureAlgorithm kumo reports and the key algorithm of the CA that made it.
// No name is reported for those whose spelling is not documented.
var signatureAlgorithms = map[x509.SignatureAlgorithm]struct {
	name      string
	signerKey x509.PublicKeyAlgorithm
}{
	x509.MD5WithRSA:       {signerKey: x509.RSA},
	x509.SHA1WithRSA:      {name: "SHA1WITHRSA", signerKey: x509.RSA},
	x509.SHA256WithRSA:    {name: "SHA256WITHRSA", signerKey: x509.RSA},
	x509.SHA384WithRSA:    {name: "SHA384WITHRSA", signerKey: x509.RSA},
	x509.SHA512WithRSA:    {name: "SHA512WITHRSA", signerKey: x509.RSA},
	x509.SHA256WithRSAPSS: {signerKey: x509.RSA},
	x509.SHA384WithRSAPSS: {signerKey: x509.RSA},
	x509.SHA512WithRSAPSS: {signerKey: x509.RSA},
	x509.ECDSAWithSHA1:    {name: "SHA1WITHECDSA", signerKey: x509.ECDSA},
	x509.ECDSAWithSHA256:  {name: signatureAlgorithmECDSAWithSHA256, signerKey: x509.ECDSA},
	x509.ECDSAWithSHA384:  {name: "SHA384WITHECDSA", signerKey: x509.ECDSA},
	x509.ECDSAWithSHA512:  {name: "SHA512WITHECDSA", signerKey: x509.ECDSA},
}

// readImport returns the certificate of an ImportCertificate request, or the
// error ACM refuses the request's material with.
//
// The chain is held to its encoding and validity period only: the
// documentation names no other condition on it.
// https://docs.aws.amazon.com/acm/latest/userguide/import-certificate-prerequisites.html
func readImport(req *ImportCertificateInput, now time.Time) (*x509.Certificate, error) {
	if err := checkImportSizes(req); err != nil {
		return nil, err
	}

	leaf, err := readCertificate(req.Certificate)
	if err != nil {
		return nil, err
	}

	if err := checkCertificate(leaf, now); err != nil {
		return nil, err
	}

	if err := checkPrivateKey(req.PrivateKey, leaf); err != nil {
		return nil, err
	}

	if err := checkChain(req.CertificateChain, now); err != nil {
		return nil, err
	}

	return leaf, nil
}

func checkImportSizes(req *ImportCertificateInput) error {
	switch {
	case len(req.Certificate) == 0:
		return invalidImport("Certificate is required")
	case len(req.PrivateKey) == 0:
		return invalidImport("PrivateKey is required")
	case len(req.Certificate) > maxCertificateSize:
		return invalidImport(fmt.Sprintf("Certificate must be at most %d bytes", maxCertificateSize))
	case len(req.PrivateKey) > maxPrivateKeySize:
		return invalidImport(fmt.Sprintf("PrivateKey must be at most %d bytes", maxPrivateKeySize))
	case len(req.CertificateChain) > maxChainSize:
		return invalidImport(fmt.Sprintf("CertificateChain must be at most %d bytes", maxChainSize))
	default:
		return nil
	}
}

// pemBlocks returns the PEM blocks of data, and false when data holds none or
// ends in something else.
func pemBlocks(data []byte) ([]*pem.Block, bool) {
	var blocks []*pem.Block

	for {
		block, rest := pem.Decode(data)
		if block == nil {
			return blocks, len(blocks) > 0 && len(bytes.TrimSpace(data)) == 0
		}

		blocks = append(blocks, block)
		data = rest
	}
}

func readCertificate(data []byte) (*x509.Certificate, error) {
	blocks, complete := pemBlocks(data)
	if len(blocks) > 1 {
		return nil, invalidImport("The certificate field contains more than one certificate. You can specify only one certificate in this field.")
	}

	notPEM := invalidImport("The certificate is not PEM-encoded or is not valid.")
	if !complete || blocks[0].Type != pemTypeCertificate {
		return nil, notPEM
	}

	leaf, err := x509.ParseCertificate(blocks[0].Bytes)
	if err != nil {
		if strings.HasSuffix(err.Error(), unsupportedCurve) {
			return nil, unsupportedKeyType()
		}

		return nil, notPEM
	}

	return leaf, nil
}

// checkCertificate refuses a certificate that is not one ACM imports: not of
// X.509 version 3, without an issuer or a name, or not valid at now.
func checkCertificate(leaf *x509.Certificate, now time.Time) error {
	const validityOnly = " You can Import a certificate only during its validity period."

	switch {
	case leaf.Version != 3:
		return invalidImport("The certificate must be an X.509 version 3 certificate.")
	case len(leaf.Issuer.Names) == 0:
		return invalidImport("The certificate's Issuer field must not be empty.")
	case importedDomainName(leaf) == "":
		return invalidImport("The certificate must name a domain or an IP address.")
	case now.Before(leaf.NotBefore):
		return invalidImport("The certificate is valid in the future." + validityOnly)
	case now.After(leaf.NotAfter):
		return invalidImport("The certificate is expired." + validityOnly)
	case slices.ContainsFunc(leaf.OCSPServer, func(url string) bool { return len(url) > maxOCSPURLLength }):
		return invalidImport(fmt.Sprintf("The OCSP authority URL must be at most %d characters.", maxOCSPURLLength))
	default:
		return nil
	}
}

// checkPrivateKey refuses a private key that is not the unencrypted key of
// leaf, a key type ACM does not have, and a certificate whose algorithm
// differs from that of the CA that signed it.
func checkPrivateKey(data []byte, leaf *x509.Certificate) error {
	key, err := readPrivateKey(data)
	if err != nil {
		return err
	}

	if _, ok := keyAlgorithmOf(leaf.PublicKey); !ok {
		return unsupportedKeyType()
	}

	public, ok := key.Public().(interface {
		Equal(other crypto.PublicKey) bool
	})
	if !ok || !public.Equal(leaf.PublicKey) {
		return invalidImport("Key provided does not match the certificate.")
	}

	if signatureAlgorithms[leaf.SignatureAlgorithm].signerKey != leaf.PublicKeyAlgorithm {
		return invalidImport("The algorithm of the certificate must match the algorithm of the signing CA.")
	}

	return nil
}

func readPrivateKey(data []byte) (crypto.Signer, error) {
	notKey := invalidImport("Passed PEM was not a private key.")

	blocks, complete := pemBlocks(data)
	blocks = slices.DeleteFunc(blocks, func(b *pem.Block) bool { return b.Type == pemTypeECParameters })

	if !complete || len(blocks) != 1 {
		return nil, notKey
	}

	var (
		key any
		err error
	)

	switch blocks[0].Type {
	case pemTypePrivateKey:
		key, err = x509.ParsePKCS8PrivateKey(blocks[0].Bytes)
	case pemTypeRSAPrivateKey:
		key, err = x509.ParsePKCS1PrivateKey(blocks[0].Bytes)
	case pemTypeECPrivateKey:
		key, err = x509.ParseECPrivateKey(blocks[0].Bytes)
	default:
		return nil, notKey
	}

	if err != nil {
		return nil, notKey
	}

	switch key := key.(type) {
	case *rsa.PrivateKey:
		return key, nil
	case *ecdsa.PrivateKey:
		return key, nil
	default:
		return nil, invalidImport("Passed PEM was not a private key of a valid type.")
	}
}

func checkChain(data []byte, now time.Time) error {
	if len(data) == 0 {
		return nil
	}

	notPEM := invalidImport("The certificate chain is not PEM-encoded or is not valid.")

	blocks, complete := pemBlocks(data)
	if slices.ContainsFunc(blocks, func(b *pem.Block) bool { return b.Type != pemTypeCertificate }) {
		return invalidImport("Passed PEM is not a certificate chain.")
	}

	if !complete {
		return notPEM
	}

	for _, block := range blocks {
		cert, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return notPEM
		}

		if now.Before(cert.NotBefore) || now.After(cert.NotAfter) {
			return invalidImport("A certificate in the chain is expired. You can Import a certificate only during its validity period.")
		}
	}

	return nil
}

func invalidImport(message string) error {
	return &Error{Code: errInvalidParameter, Message: message}
}

func unsupportedKeyType() error {
	return invalidImport("ACM does not support this key type.")
}

// importedDomainName is the common name of the certificate, or else its first
// DNS name or IP address.
func importedDomainName(leaf *x509.Certificate) string {
	var address string
	if len(leaf.IPAddresses) > 0 {
		address = leaf.IPAddresses[0].String()
	}

	var dnsName string
	if len(leaf.DNSNames) > 0 {
		dnsName = leaf.DNSNames[0]
	}

	return cmp.Or(leaf.Subject.CommonName, dnsName, address)
}

// uniqueNames returns domainName followed by the other names, each once.
func uniqueNames(domainName string, others []string) []string {
	names := []string{domainName}
	for _, name := range others {
		if !slices.Contains(names, name) {
			names = append(names, name)
		}
	}

	return names
}

// describeImported sets what leaf says about an imported certificate, its
// names included.
func describeImported(cert *Certificate, leaf *x509.Certificate) {
	cert.DomainName = importedDomainName(leaf)
	cert.SubjectAlternativeNames = uniqueNames(cert.DomainName, leaf.DNSNames)
	describeLeaf(cert, leaf)
}

// describeLeaf sets what leaf says about a certificate besides the names it
// was made for. A key ACM has no KeyAlgorithm value for leaves KeyAlgorithm
// empty.
func describeLeaf(cert *Certificate, leaf *x509.Certificate) {
	notBefore, notAfter := leaf.NotBefore, leaf.NotAfter

	cert.Subject = leaf.Subject.String()
	cert.Issuer = cmp.Or(leaf.Issuer.CommonName, leaf.Issuer.String())
	cert.Serial = hex.EncodeToString(leaf.SerialNumber.Bytes())
	cert.SignatureAlgorithm = signatureAlgorithms[leaf.SignatureAlgorithm].name
	cert.NotBefore, cert.NotAfter = &notBefore, &notAfter
	cert.KeyAlgorithm, _ = keyAlgorithmOf(leaf.PublicKey)
	cert.KeyUsages = keyUsagesOf(leaf.KeyUsage)
	cert.ExtendedKeyUsages = extendedKeyUsagesOf(leaf.ExtKeyUsage, leaf.UnknownExtKeyUsage)
}

// describeStoredImport reads an imported certificate of a snapshot again: an
// older kumo held a placeholder domain name, a random serial number and an
// IssuedAt for it. A body that is no certificate, which could be imported
// then, is left as it is.
func describeStoredImport(cert *Certificate) {
	cert.IssuedAt = nil

	block, _ := pem.Decode([]byte(cert.CertificateBody))
	if block == nil {
		return
	}

	leaf, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		if strings.HasSuffix(err.Error(), unsupportedCurve) {
			cert.KeyAlgorithm = ""
		}

		return
	}

	describeImported(cert, leaf)
}
