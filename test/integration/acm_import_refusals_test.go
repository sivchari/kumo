//go:build integration

package integration

import (
	"bytes"
	"crypto"
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"errors"
	"math/big"
	"net"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/acm"
	"github.com/aws/smithy-go"
	"github.com/sivchari/golden"
)

// acmRefusal is why ImportCertificate refused a request, recorded in goldens.
type acmRefusal struct {
	Case    string
	Code    string
	Message string
}

// acmSelfSignedMaterial returns the material of a self-signed certificate,
// changed by change from one ACM imports.
func acmSelfSignedMaterial(t *testing.T, change func(leaf *x509.Certificate)) acmMaterial {
	t.Helper()

	key := newECDSAKey(t)
	now := time.Now()
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: acmImportedName},
		NotBefore:    now.Add(-time.Hour),
		NotAfter:     now.Add(time.Hour),
	}
	change(template)

	privateKey, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatalf("marshal key: %v", err)
	}

	return acmMaterial{
		certificate: acmCertificatePEM(t, template, template, key.Public(), key),
		privateKey:  acmPEM("PRIVATE KEY", privateKey),
	}
}

// acmVersion1Certificate returns a self-signed X.509 version 1 certificate of
// key, which crypto/x509 reads but does not create.
func acmVersion1Certificate(t *testing.T, key *ecdsa.PrivateKey) []byte {
	t.Helper()

	marshal := func(value any) []byte {
		der, err := asn1.Marshal(value)
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}

		return der
	}

	name := asn1.RawValue{FullBytes: marshal(pkix.Name{CommonName: acmImportedName}.ToRDNSequence())}
	ecdsaWithSHA256 := pkix.AlgorithmIdentifier{Algorithm: asn1.ObjectIdentifier{1, 2, 840, 10045, 4, 3, 2}}

	publicKey, err := x509.MarshalPKIXPublicKey(key.Public())
	if err != nil {
		t.Fatalf("marshal public key: %v", err)
	}

	tbs := marshal(struct {
		Serial             *big.Int
		SignatureAlgorithm pkix.AlgorithmIdentifier
		Issuer             asn1.RawValue
		Validity           struct{ NotBefore, NotAfter time.Time }
		Subject            asn1.RawValue
		PublicKey          asn1.RawValue
	}{
		big.NewInt(1), ecdsaWithSHA256, name,
		struct{ NotBefore, NotAfter time.Time }{time.Now().Add(-time.Hour), time.Now().Add(time.Hour)},
		name, asn1.RawValue{FullBytes: publicKey},
	})

	digest := sha256.Sum256(tbs)

	signature, err := key.Sign(rand.Reader, digest[:], crypto.SHA256)
	if err != nil {
		t.Fatalf("sign: %v", err)
	}

	return acmPEM("CERTIFICATE", marshal(struct {
		TBS                asn1.RawValue
		SignatureAlgorithm pkix.AlgorithmIdentifier
		Signature          asn1.BitString
	}{asn1.RawValue{FullBytes: tbs}, ecdsaWithSHA256, asn1.BitString{Bytes: signature, BitLength: 8 * len(signature)}}))
}

// TestACM_ImportCertificateRefusals imports material ACM documents it does not
// take, and records how each request is refused.
func TestACM_ImportCertificateRefusals(t *testing.T) {
	client := newACMClient(t)

	valid := newACMMaterial(t, newECDSAKey(t), &x509.Certificate{})
	other := newACMMaterial(t, newECDSAKey(t), &x509.Certificate{})
	expired := acmSelfSignedMaterial(t, func(c *x509.Certificate) { c.NotAfter = time.Now().Add(-time.Minute) })

	with := func(change func(m *acmMaterial)) acmMaterial {
		m := valid
		change(&m)

		return m
	}
	// padded is valid but for its length, as space after a PEM block is ignored.
	padded := func(pem []byte, length int) []byte {
		return append(slices.Clone(pem), bytes.Repeat([]byte(" "), length-len(pem))...)
	}

	mixedKey := newECDSAKey(t)
	mixed := newACMMaterial(t, acmRSAKey(t, 2048), &x509.Certificate{})
	mixedPrivate, err := x509.MarshalPKCS8PrivateKey(mixedKey)
	if err != nil {
		t.Fatalf("marshal key: %v", err)
	}

	rsaCA := acmRSAKey(t, 2048)
	caTemplate := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "rsa CA"}}
	leafTemplate := &x509.Certificate{
		SerialNumber: big.NewInt(2),
		Subject:      pkix.Name{CommonName: acmImportedName},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
	}
	mixed.certificate = acmCertificatePEM(t, leafTemplate, caTemplate, mixedKey.Public(), rsaCA)
	mixed.privateKey = acmPEM("PRIVATE KEY", mixedPrivate)

	versionKey := newECDSAKey(t)
	versionPrivate, err := x509.MarshalPKCS8PrivateKey(versionKey)
	if err != nil {
		t.Fatalf("marshal key: %v", err)
	}

	noIssuer := acmSelfSignedMaterial(t, func(c *x509.Certificate) {
		c.Subject, c.DNSNames = pkix.Name{}, []string{acmImportedName}
	})

	var refusals []acmRefusal

	for _, c := range []struct {
		name     string
		material acmMaterial
	}{
		{"certificate is not PEM", with(func(m *acmMaterial) { m.certificate = []byte("certificate") })},
		{"certificate block is not a certificate", with(func(m *acmMaterial) { m.certificate = acmPEM("CERTIFICATE", []byte("x")) })},
		{"two certificates", with(func(m *acmMaterial) { m.certificate = slices.Concat(valid.certificate, valid.chain) })},
		{"certificate too long", with(func(m *acmMaterial) { m.certificate = padded(valid.certificate, 32769) })},
		{"private key is not PEM", with(func(m *acmMaterial) { m.privateKey = []byte("key") })},
		{"private key is encrypted", with(func(m *acmMaterial) { m.privateKey = acmPEM("ENCRYPTED PRIVATE KEY", []byte("x")) })},
		{"private key of another certificate", with(func(m *acmMaterial) { m.privateKey = other.privateKey })},
		{"private key too long", with(func(m *acmMaterial) { m.privateKey = padded(valid.privateKey, 5121) })},
		{"expired", expired},
		{"not yet valid", acmSelfSignedMaterial(t, func(c *x509.Certificate) { c.NotBefore = time.Now().Add(time.Minute) })},
		{"no issuer", noIssuer},
		{"no domain name", acmSelfSignedMaterial(t, func(c *x509.Certificate) {
			c.Subject = pkix.Name{Organization: []string{"acme"}}
		})},
		{"OCSP URL too long", acmSelfSignedMaterial(t, func(c *x509.Certificate) {
			c.OCSPServer = []string{"http://" + strings.Repeat("o", 1000)}
		})},
		{"version 1", acmMaterial{
			certificate: acmVersion1Certificate(t, versionKey),
			privateKey:  acmPEM("PRIVATE KEY", versionPrivate),
		}},
		{"algorithm differs from the CA's", mixed},
		{"chain is not PEM", with(func(m *acmMaterial) { m.chain = []byte("chain") })},
		{"chain holds a key", with(func(m *acmMaterial) { m.chain = valid.privateKey })},
		{"chain has expired", with(func(m *acmMaterial) { m.chain = expired.certificate })},
		{"chain too long", with(func(m *acmMaterial) { m.chain = padded(valid.chain, 2097153) })},
	} {
		imported, err := client.ImportCertificate(t.Context(), &acm.ImportCertificateInput{
			Certificate:      c.material.certificate,
			PrivateKey:       c.material.privateKey,
			CertificateChain: c.material.chain,
		})
		if err == nil {
			deleteACMCertificateOnCleanup(t, client, imported.CertificateArn)
			t.Errorf("%s: imported", c.name)

			continue
		}

		var apiErr smithy.APIError
		if !errors.As(err, &apiErr) {
			t.Fatalf("%s: expected an API error, got %v", c.name, err)
		}

		refusals = append(refusals, acmRefusal{c.name, apiErr.ErrorCode(), apiErr.ErrorMessage()})
	}

	golden.New(t).Assert(t.Name(), refusals)

	// An IP address names a certificate without a domain name.
	address := acmSelfSignedMaterial(t, func(c *x509.Certificate) {
		c.Subject, c.IPAddresses = pkix.Name{Organization: []string{"acme"}}, []net.IP{net.IPv4(192, 0, 2, 1)}
	})

	imported, err := client.ImportCertificate(t.Context(), &acm.ImportCertificateInput{
		Certificate: address.certificate,
		PrivateKey:  address.privateKey,
	})
	if err != nil {
		t.Fatal(err)
	}

	deleteACMCertificateOnCleanup(t, client, imported.CertificateArn)

	if got := aws.ToString(describeACM(t, client, imported.CertificateArn).DomainName); got != "192.0.2.1" {
		t.Errorf("DomainName %q, want the IP address", got)
	}
}
