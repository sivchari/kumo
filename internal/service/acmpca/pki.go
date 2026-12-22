package acmpca

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
)

// Key algorithms the CA key can use, as named by the API.
const (
	keyAlgRSA2048 = "RSA_2048"
	keyAlgRSA3072 = "RSA_3072"
	keyAlgRSA4096 = "RSA_4096"
	keyAlgEC256   = "EC_prime256v1"
	keyAlgEC384   = "EC_secp384r1"
	keyAlgEC521   = "EC_secp521r1"
)

// keyFamily is the public-key family a signing algorithm requires.
type keyFamily int

const (
	familyRSA keyFamily = iota
	familyEC
)

// keySpec describes how to generate a CA key.
type keySpec struct {
	family  keyFamily
	rsaBits int
	curve   elliptic.Curve
}

// keySpecs maps each supported KeyAlgorithm to its key parameters. The SM2 and
// ML-DSA algorithms are not here: the Go standard library has no
// implementation of them.
var keySpecs = map[string]keySpec{
	keyAlgRSA2048: {family: familyRSA, rsaBits: 2048},
	keyAlgRSA3072: {family: familyRSA, rsaBits: 3072},
	keyAlgRSA4096: {family: familyRSA, rsaBits: 4096},
	keyAlgEC256:   {family: familyEC, curve: elliptic.P256()},
	keyAlgEC384:   {family: familyEC, curve: elliptic.P384()},
	keyAlgEC521:   {family: familyEC, curve: elliptic.P521()},
}

// signingSpec describes a certificate signing algorithm.
type signingSpec struct {
	algorithm x509.SignatureAlgorithm
	family    keyFamily
}

// signingSpecs maps each supported SigningAlgorithm to its x509 algorithm.
var signingSpecs = map[string]signingSpec{
	"SHA256WITHRSA":     {x509.SHA256WithRSA, familyRSA},
	"SHA384WITHRSA":     {x509.SHA384WithRSA, familyRSA},
	"SHA512WITHRSA":     {x509.SHA512WithRSA, familyRSA},
	"SHA256WITHRSA_PSS": {x509.SHA256WithRSAPSS, familyRSA},
	"SHA384WITHRSA_PSS": {x509.SHA384WithRSAPSS, familyRSA},
	"SHA512WITHRSA_PSS": {x509.SHA512WithRSAPSS, familyRSA},
	"SHA256WITHECDSA":   {x509.ECDSAWithSHA256, familyEC},
	"SHA384WITHECDSA":   {x509.ECDSAWithSHA384, familyEC},
	"SHA512WITHECDSA":   {x509.ECDSAWithSHA512, familyEC},
}

// PEM block types.
const (
	pemCertificate = "CERTIFICATE"
	pemCSR         = "CERTIFICATE REQUEST"
	pemLegacyCSR   = "NEW CERTIFICATE REQUEST"
	pemPrivateKey  = "PRIVATE KEY"
)

// skiLength is the length of a subject key identifier: the leftmost 160 bits
// of the SHA-256 hash of the public key (RFC 7093, method 1).
const skiLength = 20

// generateKey creates a CA key for keyAlgorithm.
func generateKey(keyAlgorithm string) (crypto.Signer, error) {
	spec, ok := keySpecs[keyAlgorithm]
	if !ok {
		return nil, fmt.Errorf("unsupported key algorithm %q", keyAlgorithm)
	}

	if spec.family == familyRSA {
		key, err := rsa.GenerateKey(rand.Reader, spec.rsaBits)
		if err != nil {
			return nil, fmt.Errorf("failed to generate RSA key: %w", err)
		}

		return key, nil
	}

	key, err := ecdsa.GenerateKey(spec.curve, rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("failed to generate EC key: %w", err)
	}

	return key, nil
}

// familyOfKey returns the family of a signing key.
func familyOfKey(pub crypto.PublicKey) (keyFamily, bool) {
	switch pub.(type) {
	case *rsa.PublicKey:
		return familyRSA, true
	case *ecdsa.PublicKey:
		return familyEC, true
	default:
		return 0, false
	}
}

// publicKeysEqual reports whether two public keys are the same key.
func publicKeysEqual(a, b crypto.PublicKey) bool {
	key, ok := a.(interface{ Equal(crypto.PublicKey) bool })

	return ok && key.Equal(b)
}

// marshalKey encodes key as a PKCS #8 PEM block.
func marshalKey(key crypto.Signer) (string, error) {
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return "", fmt.Errorf("failed to marshal private key: %w", err)
	}

	return string(pem.EncodeToMemory(&pem.Block{Type: pemPrivateKey, Bytes: der})), nil
}

// errKeyNotSigner is returned when a stored key cannot sign.
var errKeyNotSigner = errors.New("stored private key cannot sign")

// parseKey decodes a PKCS #8 PEM block.
func parseKey(data string) (crypto.Signer, error) {
	block, _ := pem.Decode([]byte(data))
	if block == nil {
		return nil, errors.New("stored private key is not PEM")
	}

	key, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("failed to parse private key: %w", err)
	}

	signer, ok := key.(crypto.Signer)
	if !ok {
		return nil, errKeyNotSigner
	}

	return signer, nil
}

// encodePEM returns a PEM block of the given type.
func encodePEM(blockType string, der []byte) string {
	return string(pem.EncodeToMemory(&pem.Block{Type: blockType, Bytes: der}))
}

// subjectKeyID derives the subject key identifier of a public key.
func subjectKeyID(pub crypto.PublicKey) ([]byte, error) {
	der, err := x509.MarshalPKIXPublicKey(pub)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal public key: %w", err)
	}

	sum := sha256.Sum256(der)

	return sum[:skiLength], nil
}

// newSerial returns a random positive 128-bit serial number whose hex form is
// always 32 digits, as the serials AWS Private CA issues.
func newSerial() (*big.Int, error) {
	var buf [16]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return nil, fmt.Errorf("failed to generate serial number: %w", err)
	}

	buf[0] = buf[0]&0x7f | 0x40

	return new(big.Int).SetBytes(buf[:]), nil
}

// Object identifiers of the extensions kumo builds itself.
var (
	oidExtBasicConstraints = asn1.ObjectIdentifier{2, 5, 29, 19}
	oidExtKeyUsage         = asn1.ObjectIdentifier{2, 5, 29, 15}
	oidExtSAN              = asn1.ObjectIdentifier{2, 5, 29, 17}
	oidExtCertPolicies     = asn1.ObjectIdentifier{2, 5, 29, 32}
	oidExtSIA              = asn1.ObjectIdentifier{1, 3, 6, 1, 5, 5, 7, 1, 11}
)

// reverseByte reverses the bits of b.
func reverseByte(b byte) byte {
	var out byte

	for range 8 {
		out = out<<1 | b&1
		b >>= 1
	}

	return out
}

// keyUsageExtension encodes ku as a critical key usage extension.
func keyUsageExtension(ku x509.KeyUsage) (pkix.Extension, error) {
	const lowByte = 0xff

	bytes := [2]byte{reverseByte(byte(ku & lowByte)), reverseByte(byte(ku >> 8 & lowByte))}
	length := 1

	if bytes[1] != 0 {
		length = 2
	}

	bitLength := length * 8

	for bitLength > 0 && bytes[(bitLength-1)/8]&(1<<(7-(bitLength-1)%8)) == 0 {
		bitLength--
	}

	value, err := asn1.Marshal(asn1.BitString{Bytes: bytes[:length], BitLength: bitLength})
	if err != nil {
		return pkix.Extension{}, fmt.Errorf("failed to marshal key usage: %w", err)
	}

	return pkix.Extension{Id: oidExtKeyUsage, Critical: true, Value: value}, nil
}

// keyUsageFrom converts the API key usage to the x509 bit set.
func keyUsageFrom(ku *KeyUsage) x509.KeyUsage {
	if ku == nil {
		return 0
	}

	var out x509.KeyUsage

	flags := []struct {
		set bool
		bit x509.KeyUsage
	}{
		{ku.DigitalSignature, x509.KeyUsageDigitalSignature},
		{ku.NonRepudiation, x509.KeyUsageContentCommitment},
		{ku.KeyEncipherment, x509.KeyUsageKeyEncipherment},
		{ku.DataEncipherment, x509.KeyUsageDataEncipherment},
		{ku.KeyAgreement, x509.KeyUsageKeyAgreement},
		{ku.KeyCertSign, x509.KeyUsageCertSign},
		{ku.CRLSign, x509.KeyUsageCRLSign},
		{ku.EncipherOnly, x509.KeyUsageEncipherOnly},
		{ku.DecipherOnly, x509.KeyUsageDecipherOnly},
	}

	for _, f := range flags {
		if f.set {
			out |= f.bit
		}
	}

	return out
}

// basicConstraintsExtension encodes a basic constraints extension; pathLen is
// ignored for a non-CA and is -1 for a CA without a path length constraint.
func basicConstraintsExtension(isCA bool, pathLen int, critical bool) (pkix.Extension, error) {
	value := struct {
		IsCA       bool `asn1:"optional"`
		MaxPathLen int  `asn1:"optional,default:-1"`
	}{IsCA: isCA, MaxPathLen: -1}

	if isCA {
		value.MaxPathLen = pathLen
	}

	der, err := asn1.Marshal(value)
	if err != nil {
		return pkix.Extension{}, fmt.Errorf("failed to marshal basic constraints: %w", err)
	}

	return pkix.Extension{Id: oidExtBasicConstraints, Critical: critical, Value: der}, nil
}

// buildCSR creates the CSR of a CA: the CA's subject, public key and CSR
// extensions, signed with its own key.
func buildCSR(key crypto.Signer, rawSubject []byte, sig x509.SignatureAlgorithm, ext *CsrExtensions) ([]byte, error) {
	template := &x509.CertificateRequest{RawSubject: rawSubject, SignatureAlgorithm: sig}

	if ext != nil {
		extra, err := csrExtensions(ext)
		if err != nil {
			return nil, err
		}

		template.ExtraExtensions = extra
	}

	der, err := x509.CreateCertificateRequest(rand.Reader, template, key)
	if err != nil {
		return nil, fmt.Errorf("failed to create CSR: %w", err)
	}

	return der, nil
}

// csrExtensions encodes the CSR extensions of a CA configuration.
func csrExtensions(ext *CsrExtensions) ([]pkix.Extension, error) {
	var out []pkix.Extension

	if ku := keyUsageFrom(ext.KeyUsage); ku != 0 {
		e, err := keyUsageExtension(ku)
		if err != nil {
			return nil, err
		}

		out = append(out, e)
	}

	if len(ext.SubjectInformationAccess) > 0 {
		e, err := siaExtension(ext.SubjectInformationAccess)
		if err != nil {
			return nil, err
		}

		out = append(out, e)
	}

	return out, nil
}

// accessDescription is the ASN.1 form of an AccessDescription.
type accessDescription struct {
	Method   asn1.ObjectIdentifier
	Location asn1.RawValue
}

// siaExtension encodes the subject information access extension.
func siaExtension(items []AccessDescription) (pkix.Extension, error) {
	descriptions := make([]accessDescription, 0, len(items))

	for i := range items {
		method, err := accessMethodOID(items[i].AccessMethod)
		if err != nil {
			return pkix.Extension{}, err
		}

		if items[i].AccessLocation == nil {
			return pkix.Extension{}, newError(errInvalidArgs, "AccessLocation is required for each SubjectInformationAccess entry")
		}

		location, err := encodeGeneralName(items[i].AccessLocation)
		if err != nil {
			return pkix.Extension{}, err
		}

		descriptions = append(descriptions, accessDescription{Method: method, Location: location})
	}

	der, err := asn1.Marshal(descriptions)
	if err != nil {
		return pkix.Extension{}, fmt.Errorf("failed to marshal subject information access: %w", err)
	}

	return pkix.Extension{Id: oidExtSIA, Value: der}, nil
}

// accessMethodOIDs maps the AccessMethodType values to their object identifiers.
var accessMethodOIDs = map[string]asn1.ObjectIdentifier{
	"CA_REPOSITORY":         {1, 3, 6, 1, 5, 5, 7, 48, 5},
	"RESOURCE_PKI_MANIFEST": {1, 3, 6, 1, 5, 5, 7, 48, 10},
	"RESOURCE_PKI_NOTIFY":   {1, 3, 6, 1, 5, 5, 7, 48, 13},
}

// accessMethodOID resolves an AccessMethod to an object identifier.
func accessMethodOID(method *AccessMethod) (asn1.ObjectIdentifier, error) {
	if method == nil {
		return nil, newError(errInvalidArgs, "AccessMethod is required for each SubjectInformationAccess entry")
	}

	if method.CustomObjectIdentifier != "" && method.AccessMethodType != "" {
		return nil, newError(errInvalidArgs, "An AccessMethod takes either CustomObjectIdentifier or AccessMethodType, not both")
	}

	if method.CustomObjectIdentifier != "" {
		return parseOID(method.CustomObjectIdentifier)
	}

	oid, ok := accessMethodOIDs[method.AccessMethodType]
	if !ok {
		return nil, newError(errInvalidArgs, "Unsupported AccessMethodType %q", method.AccessMethodType)
	}

	return oid, nil
}
