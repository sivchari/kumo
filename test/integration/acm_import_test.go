//go:build integration

package integration

import (
	"bytes"
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"encoding/pem"
	"math/big"
	"slices"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/acm"
	"github.com/aws/aws-sdk-go-v2/service/acm/types"
	"github.com/sivchari/golden"
)

// acmMaterial is what ImportCertificate takes: a certificate, its private key
// and the certificate of the CA that signed it.
type acmMaterial struct {
	certificate, privateKey, chain []byte
}

// acmImportedName is the name of the certificates newACMMaterial makes.
const acmImportedName = "imported.acm.example.com"

// newACMMaterial signs a certificate of key with a new CA, with the usages of
// leaf. The material meets ACM's import prerequisites: valid now, matching its
// key and signed by its chain with a key of the same algorithm.
func newACMMaterial(t *testing.T, key crypto.Signer, leaf *x509.Certificate) acmMaterial {
	t.Helper()

	var caKey crypto.Signer
	if _, ok := key.(*rsa.PrivateKey); ok {
		caKey = acmRSAKey(t, 2048)
	} else {
		caKey = newECDSAKey(t)
	}

	now := time.Now()
	ca := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "acm import CA"},
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.Add(48 * time.Hour),
		KeyUsage:              x509.KeyUsageCertSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
	}

	leaf.SerialNumber = big.NewInt(0x0a0b0c)
	leaf.Subject = pkix.Name{CommonName: acmImportedName}
	leaf.DNSNames = []string{acmImportedName, "www." + acmImportedName}
	leaf.NotBefore, leaf.NotAfter = now.Add(-time.Hour), now.Add(24*time.Hour)

	privateKey, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatalf("marshal key: %v", err)
	}

	return acmMaterial{
		certificate: acmCertificatePEM(t, leaf, ca, key.Public(), caKey),
		privateKey:  acmPEM("PRIVATE KEY", privateKey),
		chain:       acmCertificatePEM(t, ca, ca, caKey.Public(), caKey),
	}
}

// acmCertificatePEM returns the certificate of template for public, signed by
// signer as parent.
func acmCertificatePEM(t *testing.T, template, parent *x509.Certificate, public crypto.PublicKey, signer crypto.Signer) []byte {
	t.Helper()

	der, err := x509.CreateCertificate(rand.Reader, template, parent, public, signer)
	if err != nil {
		t.Fatalf("create certificate: %v", err)
	}

	return acmPEM("CERTIFICATE", der)
}

// importACMCertificate imports material and deletes the certificate when the
// test ends.
func importACMCertificate(t *testing.T, client *acm.Client, material acmMaterial) *string {
	t.Helper()

	imported, err := client.ImportCertificate(t.Context(), &acm.ImportCertificateInput{
		Certificate:      material.certificate,
		PrivateKey:       material.privateKey,
		CertificateChain: material.chain,
	})
	if err != nil {
		t.Fatal(err)
	}

	deleteACMCertificateOnCleanup(t, client, imported.CertificateArn)

	return imported.CertificateArn
}

// acmECDSAKey returns a new key on curve.
func acmECDSAKey(t *testing.T, curve elliptic.Curve) *ecdsa.PrivateKey {
	t.Helper()

	key, err := ecdsa.GenerateKey(curve, rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}

	return key
}

// acmRSAKey returns a new RSA key of bits bits.
func acmRSAKey(t *testing.T, bits int) *rsa.PrivateKey {
	t.Helper()

	key, err := rsa.GenerateKey(rand.Reader, bits)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}

	return key
}

// acmSigningTemplate asks for the usages of a code signing certificate, one of
// them without a name in ACM.
func acmSigningTemplate() *x509.Certificate {
	return &x509.Certificate{
		KeyUsage:           x509.KeyUsageDigitalSignature | x509.KeyUsageContentCommitment,
		ExtKeyUsage:        []x509.ExtKeyUsage{x509.ExtKeyUsageCodeSigning},
		UnknownExtKeyUsage: []asn1.ObjectIdentifier{{1, 2, 3, 4}},
	}
}

// TestACM_ImportedCertificate imports a certificate and imports over it: what
// is returned and described is the material of the last import, under the same
// ARN and with the same tags, and a refused import changes nothing.
func TestACM_ImportedCertificate(t *testing.T) {
	client := newACMClient(t)
	ctx := t.Context()
	start := time.Now()

	first := newACMMaterial(t, newECDSAKey(t), acmSigningTemplate())

	imported, err := client.ImportCertificate(ctx, &acm.ImportCertificateInput{
		Certificate:      first.certificate,
		PrivateKey:       first.privateKey,
		CertificateChain: first.chain,
		Tags:             []types.Tag{acmTag("env", "prod")},
	})
	if err != nil {
		t.Fatal(err)
	}

	arn := imported.CertificateArn
	deleteACMCertificateOnCleanup(t, client, arn)

	requireMaterial := func(want acmMaterial) {
		t.Helper()

		body, chain := getACM(t, client, arn)
		if body != string(want.certificate) || chain != string(want.chain) {
			t.Errorf("GetCertificate returned\n%s%s\nwant what was imported\n%s%s", body, chain, want.certificate, want.chain)
		}
	}
	requireMaterial(first)

	// The times and the ARN differ by run: they are checked against the
	// certificate and left out of the goldens.
	describe := func(material acmMaterial) (*types.CertificateDetail, types.CertificateDetail) {
		t.Helper()

		detail := describeACM(t, client, arn)

		block, _ := pem.Decode(material.certificate)
		leaf, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			t.Fatalf("parse certificate: %v", err)
		}

		if !aws.ToTime(detail.NotBefore).Equal(leaf.NotBefore) || !aws.ToTime(detail.NotAfter).Equal(leaf.NotAfter) {
			t.Errorf("validity %v to %v, want that of the certificate, %v to %v",
				detail.NotBefore, detail.NotAfter, leaf.NotBefore, leaf.NotAfter)
		}

		shape := *detail
		shape.CertificateArn, shape.CreatedAt, shape.ImportedAt, shape.NotBefore, shape.NotAfter = nil, nil, nil, nil, nil

		return detail, shape
	}

	detail, shape := describe(first)
	golden.New(t).Assert(t.Name()+"_imported", shape)
	requireACMTimeSince(t, "CreatedAt", detail.CreatedAt, start)
	requireACMTimeSince(t, "ImportedAt", detail.ImportedAt, start)

	summary := acmSummaryOf(t, client, arn, &acm.ListCertificatesInput{
		Includes: &types.Filters{KeyTypes: []types.KeyAlgorithm{types.KeyAlgorithmEcPrime256v1}},
	})
	if summary == nil {
		t.Fatal("the certificate is not listed")
	}

	golden.New(t).Assert(t.Name()+"_summary", map[string]any{
		"Type": summary.Type, "Status": summary.Status, "KeyAlgorithm": summary.KeyAlgorithm,
		"KeyUsages": summary.KeyUsages, "ExtendedKeyUsages": summary.ExtendedKeyUsages,
		"InUse": summary.InUse, "RenewalEligibility": summary.RenewalEligibility,
		"DomainName": summary.DomainName, "SubjectAlternativeNames": summary.SubjectAlternativeNameSummaries,
		"Exported": aws.ToBool(summary.Exported),
	})

	if summary.ImportedAt == nil || !summary.ImportedAt.Equal(aws.ToTime(detail.ImportedAt)) {
		t.Errorf("listed ImportedAt = %v, described %v", summary.ImportedAt, detail.ImportedAt)
	}

	if !aws.ToTime(summary.NotAfter).Equal(aws.ToTime(detail.NotAfter)) {
		t.Errorf("listed NotAfter = %v, described %v", summary.NotAfter, detail.NotAfter)
	}

	// ACM keeps the usages of a certificate across a re-import.
	second := newACMMaterial(t, acmECDSAKey(t, elliptic.P384()), acmSigningTemplate())
	reimport := func(target *string, tags ...types.Tag) (*acm.ImportCertificateOutput, error) {
		return client.ImportCertificate(ctx, &acm.ImportCertificateInput{
			CertificateArn:   target,
			Certificate:      second.certificate,
			PrivateKey:       second.privateKey,
			CertificateChain: second.chain,
			Tags:             tags,
		})
	}

	again, err := reimport(arn)
	if err != nil {
		t.Fatal(err)
	}

	if aws.ToString(again.CertificateArn) != aws.ToString(arn) {
		t.Fatalf("re-import returned %s, want %s", aws.ToString(again.CertificateArn), aws.ToString(arn))
	}

	requireMaterial(second)

	reimported, shape := describe(second)
	golden.New(t).Assert(t.Name()+"_reimported", shape)

	if !aws.ToTime(reimported.CreatedAt).Equal(aws.ToTime(detail.CreatedAt)) {
		t.Errorf("re-import changed CreatedAt from %v to %v", detail.CreatedAt, reimported.CreatedAt)
	}

	golden.New(t).Assert(t.Name()+"_tags", listACMTags(t, client, arn))

	failures := map[string]*acmError{}
	refuse := func(name string, target *string, tags ...types.Tag) {
		_, err := reimport(target, tags...)
		if err == nil {
			t.Fatalf("%s: expected an error", name)
		}

		failures[name] = acmErrorOf(t, err)
	}

	second, first = first, second
	refuse("with tags", arn, acmTag("team", "web"))
	requireMaterial(first)

	absent := aws.String("arn:aws:acm:us-east-1:000000000000:certificate/never-imported")
	refuse("over an unknown ARN", absent)

	_, err = client.DescribeCertificate(ctx, &acm.DescribeCertificateInput{CertificateArn: absent})
	requireACMError[*types.ResourceNotFoundException](t, err)

	requested := requestACMCertificate(t, client, &acm.RequestCertificateInput{DomainName: aws.String("not-imported.acm.example.com")})
	refuse("over a requested certificate", requested)

	if got := describeACM(t, client, requested).Type; got != types.CertificateTypeAmazonIssued {
		t.Errorf("requested certificate is %s after a refused import", got)
	}

	golden.New(t).Assert(t.Name()+"_refused", failures)
}

// acmPKCS1Material returns material whose RSA key is in PKCS #1 form, and
// acmSEC1Material one whose ECDSA key is in SEC 1 form after its curve
// parameters, as OpenSSL writes them.
func acmPKCS1Material(t *testing.T) acmMaterial {
	t.Helper()

	key := acmRSAKey(t, 2048)
	material := newACMMaterial(t, key, &x509.Certificate{})
	material.privateKey = acmPEM("RSA PRIVATE KEY", x509.MarshalPKCS1PrivateKey(key))

	return material
}

func acmSEC1Material(t *testing.T) acmMaterial {
	t.Helper()

	key := newECDSAKey(t)
	material := newACMMaterial(t, key, &x509.Certificate{})

	der, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatalf("marshal key: %v", err)
	}

	p256 := []byte{0x06, 0x08, 0x2a, 0x86, 0x48, 0xce, 0x3d, 0x03, 0x01, 0x07}
	material.privateKey = append(acmPEM("EC PARAMETERS", p256), acmPEM("EC PRIVATE KEY", der)...)

	return material
}

// unknownCurve returns material whose certificate names a curve x509 does not
// know, which x509 cannot create: the object identifier of P-256 is turned
// into that of another curve.
func unknownCurve(t *testing.T) acmMaterial {
	t.Helper()

	material := newACMMaterial(t, newECDSAKey(t), &x509.Certificate{})
	block, _ := pem.Decode(material.certificate)
	p256 := []byte{0x06, 0x08, 0x2a, 0x86, 0x48, 0xce, 0x3d, 0x03, 0x01, 0x07}
	other := append(slices.Clone(p256[:len(p256)-1]), 0x06)
	material.certificate = acmPEM("CERTIFICATE", bytes.Replace(block.Bytes, p256, other, 1))

	return material
}

// TestACM_ImportCertificateKeyAlgorithms imports certificates of key types
// ACM has and has not, and records the KeyAlgorithm each is described with or
// the error. The larger RSA keys are slow to generate and differ only in size.
func TestACM_ImportCertificateKeyAlgorithms(t *testing.T) {
	client := newACMClient(t)
	ctx := t.Context()

	_, edwards, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}

	material := func(key crypto.Signer) acmMaterial {
		return newACMMaterial(t, key, &x509.Certificate{})
	}

	type outcome struct {
		Key       string
		Described types.KeyAlgorithm `json:",omitempty"`
		Error     *acmError          `json:",omitempty"`
	}

	var outcomes []outcome

	for _, c := range []struct {
		key      string
		material acmMaterial
	}{
		{"RSA 1024", material(acmRSAKey(t, 1024))},
		{"RSA 2048", material(acmRSAKey(t, 2048))},
		{"ECDSA P-256", material(newECDSAKey(t))},
		{"ECDSA P-384", material(acmECDSAKey(t, elliptic.P384()))},
		{"ECDSA P-521", material(acmECDSAKey(t, elliptic.P521()))},
		{"ECDSA P-224", material(acmECDSAKey(t, elliptic.P224()))},
		{"Ed25519", material(edwards)},
		{"unknown curve", unknownCurve(t)},
		{"RSA 2048, PKCS #1 key", acmPKCS1Material(t)},
		{"ECDSA P-256, SEC 1 key", acmSEC1Material(t)},
	} {
		imported, err := client.ImportCertificate(ctx, &acm.ImportCertificateInput{
			Certificate: c.material.certificate,
			PrivateKey:  c.material.privateKey,
		})
		if err != nil {
			outcomes = append(outcomes, outcome{Key: c.key, Error: acmErrorOf(t, err)})

			continue
		}

		deleteACMCertificateOnCleanup(t, client, imported.CertificateArn)
		outcomes = append(outcomes, outcome{Key: c.key, Described: describeACM(t, client, imported.CertificateArn).KeyAlgorithm})
	}

	golden.New(t).Assert(t.Name(), outcomes)
}
