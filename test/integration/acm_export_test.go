//go:build integration

package integration

import (
	"crypto"
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"encoding/pem"
	"slices"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/acm"
	"github.com/aws/aws-sdk-go-v2/service/acm/types"
	"github.com/aws/aws-sdk-go-v2/service/acmpca"
	pcatypes "github.com/aws/aws-sdk-go-v2/service/acmpca/types"
	"github.com/sivchari/golden"
)

const acmPassphrase = "export-passphrase"

// TestACM_ExportAndRenewPrivateCertificate exports a private certificate,
// which makes it eligible for renewal, renews it, and renews it again once its
// CA no longer issues.
func TestACM_ExportAndRenewPrivateCertificate(t *testing.T) {
	client := newACMClient(t)
	pca := newACMPCAClient(t)
	caARN, _ := newECDSARoot(t, pca, "kumo acm export root")

	arn := requestACMCertificate(t, client, &acm.RequestCertificateInput{
		DomainName:              aws.String("export.acm.example.com"),
		CertificateAuthorityArn: aws.String(caARN),
		KeyAlgorithm:            types.KeyAlgorithmEcPrime256v1,
	})

	_, err := client.RenewCertificate(t.Context(), &acm.RenewCertificateInput{CertificateArn: arn})
	if err == nil {
		t.Fatal("renewed a certificate that was never exported")
	}

	first := exportACM(t, client, arn)

	exported := describeACM(t, client, arn)
	if exported.RenewalEligibility != types.RenewalEligibilityEligible {
		t.Errorf("RenewalEligibility = %s after the export, want ELIGIBLE", exported.RenewalEligibility)
	}

	ecCertificates := &acm.ListCertificatesInput{
		Includes: &types.Filters{KeyTypes: []types.KeyAlgorithm{types.KeyAlgorithmEcPrime256v1}},
	}
	if summary := acmSummaryOf(t, client, arn, ecCertificates); summary == nil || !aws.ToBool(summary.Exported) {
		t.Errorf("listed %+v, want it exported", summary)
	}

	renew := func() *types.CertificateDetail {
		t.Helper()

		if _, err := client.RenewCertificate(t.Context(), &acm.RenewCertificateInput{CertificateArn: arn}); err != nil {
			t.Fatal(err)
		}

		return describeACM(t, client, arn)
	}

	renewed := renew()
	golden.New(t, golden.WithIgnoreFields("UpdatedAt")).Assert(t.Name()+"_renewal", renewed.RenewalSummary)

	second := exportACM(t, client, arn)
	if aws.ToString(renewed.Serial) == aws.ToString(exported.Serial) || second == first {
		t.Error("the renewal did not issue another certificate")
	}

	_, chain := getACM(t, client, arn)
	checkACMIssued(t, renewed, second, chain, []string{"export.acm.example.com"})

	if _, err := pca.UpdateCertificateAuthority(t.Context(), &acmpca.UpdateCertificateAuthorityInput{
		CertificateAuthorityArn: aws.String(caARN),
		Status:                  pcatypes.CertificateAuthorityStatusDisabled,
	}); err != nil {
		t.Fatal(err)
	}

	refused := renew()
	golden.New(t, golden.WithIgnoreFields("UpdatedAt")).Assert(t.Name()+"_refused_renewal", refused.RenewalSummary)

	if body, _ := getACM(t, client, arn); body != second || refused.Status != types.CertificateStatusIssued {
		t.Errorf("status %s: the refused renewal changed the certificate", refused.Status)
	}
}

// TestACM_ExportPublicCertificate exports a public certificate requested with
// export enabled, which does not make it eligible for renewal.
func TestACM_ExportPublicCertificate(t *testing.T) {
	client := newACMClient(t)

	arn := requestACMCertificate(t, client, &acm.RequestCertificateInput{
		DomainName: aws.String("public-export.acm.example.com"),
		Options:    &types.CertificateOptions{Export: types.CertificateExportEnabled},
	})

	exportACM(t, client, arn)

	if detail := describeACM(t, client, arn); detail.RenewalEligibility != types.RenewalEligibilityIneligible {
		t.Errorf("RenewalEligibility = %s, want INELIGIBLE", detail.RenewalEligibility)
	}
}

// TestACM_ExportAndRenewRefusals records the certificates and passphrases
// ExportCertificate refuses and the certificates RenewCertificate refuses.
func TestACM_ExportAndRenewRefusals(t *testing.T) {
	client := newACMClient(t)

	request := func(export types.CertificateExport, method types.ValidationMethod) *string {
		t.Helper()

		return requestACMCertificate(t, client, &acm.RequestCertificateInput{
			DomainName:       aws.String("export-refusals.acm.example.com"),
			ValidationMethod: method,
			Options:          &types.CertificateOptions{Export: export},
		})
	}

	exportable := request(types.CertificateExportEnabled, types.ValidationMethodDns)
	plain := request(types.CertificateExportDisabled, types.ValidationMethodDns)
	pending := request(types.CertificateExportEnabled, types.ValidationMethodEmail)
	imported := importACMCertificate(t, client, newACMMaterial(t, newECDSAKey(t), &x509.Certificate{}))

	export := func(arn *string, passphrase string) error {
		_, err := client.ExportCertificate(t.Context(), &acm.ExportCertificateInput{
			CertificateArn: arn,
			Passphrase:     []byte(passphrase),
		})

		return err
	}

	renew := func(arn *string) error {
		_, err := client.RenewCertificate(t.Context(), &acm.RenewCertificateInput{CertificateArn: arn})

		return err
	}

	type outcome struct {
		Case  string
		Error *acmError
	}

	var outcomes []outcome

	for _, c := range []struct {
		name string
		err  error
	}{
		{"export not enabled", export(plain, acmPassphrase)},
		{"export imported", export(imported, acmPassphrase)},
		{"export pending", export(pending, acmPassphrase)},
		{"export unknown ARN", export(aws.String("arn:aws:acm:us-east-1:000000000000:certificate/non-existent"), acmPassphrase)},
		{"export short passphrase", export(exportable, "abc")},
		{"export passphrase with #", export(exportable, "pass#word")},
		{"renew public", renew(exportable)},
		{"renew imported", renew(imported)},
	} {
		if c.err == nil {
			t.Fatalf("%s: expected an error", c.name)
		}

		outcomes = append(outcomes, outcome{Case: c.name, Error: acmErrorOf(t, c.err)})
	}

	golden.New(t).Assert(t.Name(), outcomes)
}

// exportACM exports the certificate, checks that the private key decrypts with
// the passphrase into the key of the certificate, and returns the certificate.
func exportACM(t *testing.T, client *acm.Client, arn *string) string {
	t.Helper()

	out, err := client.ExportCertificate(t.Context(), &acm.ExportCertificateInput{
		CertificateArn: arn,
		Passphrase:     []byte(acmPassphrase),
	})
	if err != nil {
		t.Fatal(err)
	}

	body, chain := getACM(t, client, arn)
	if aws.ToString(out.Certificate) != body || aws.ToString(out.CertificateChain) != chain {
		t.Error("the exported certificate is not the one GetCertificate returns")
	}

	key := decryptACMKey(t, aws.ToString(out.PrivateKey), acmPassphrase)
	if public, ok := parsePCACertificate(t, body).PublicKey.(interface{ Equal(crypto.PublicKey) bool }); !ok || !public.Equal(key.Public()) {
		t.Error("the exported key is not the certificate's")
	}

	return body
}

// decryptACMKey decrypts a PEM encrypted PKCS #8 key that uses PBES2 with
// PBKDF2-HMAC-SHA-256 and AES-256-CBC.
func decryptACMKey(t *testing.T, data, passphrase string) crypto.Signer {
	t.Helper()

	block, _ := pem.Decode([]byte(data))
	if block == nil || block.Type != "ENCRYPTED PRIVATE KEY" {
		t.Fatalf("not a PEM encrypted private key: %q", data)
	}

	var info struct {
		Algorithm pkix.AlgorithmIdentifier
		Data      []byte
	}

	unmarshal := func(der []byte, into any) {
		t.Helper()

		if rest, err := asn1.Unmarshal(der, into); err != nil || len(rest) > 0 {
			t.Fatalf("parse encrypted key: %d bytes left, %v", len(rest), err)
		}
	}

	var (
		scheme struct{ KeyDerivation, Encryption pkix.AlgorithmIdentifier }
		kdf    struct {
			Salt       []byte
			Iterations int
			PRF        pkix.AlgorithmIdentifier
		}
		iv []byte
	)

	unmarshal(block.Bytes, &info)
	unmarshal(info.Algorithm.Parameters.FullBytes, &scheme)
	unmarshal(scheme.KeyDerivation.Parameters.FullBytes, &kdf)
	unmarshal(scheme.Encryption.Parameters.FullBytes, &iv)

	// PBES2, PBKDF2, HMAC with SHA-256 and AES-256-CBC (RFC 8018).
	oids := []string{
		info.Algorithm.Algorithm.String(), scheme.KeyDerivation.Algorithm.String(),
		kdf.PRF.Algorithm.String(), scheme.Encryption.Algorithm.String(),
	}
	want := []string{"1.2.840.113549.1.5.13", "1.2.840.113549.1.5.12", "1.2.840.113549.2.9", "2.16.840.1.101.3.4.1.42"}

	if !slices.Equal(oids, want) {
		t.Fatalf("encrypted with %v, want %v", oids, want)
	}

	key, err := pbkdf2.Key(sha256.New, passphrase, kdf.Salt, kdf.Iterations, 32)
	if err != nil {
		t.Fatal(err)
	}

	aesBlock, err := aes.NewCipher(key)
	if err != nil {
		t.Fatal(err)
	}

	plain := make([]byte, len(info.Data))
	cipher.NewCBCDecrypter(aesBlock, iv).CryptBlocks(plain, info.Data)

	parsed, err := x509.ParsePKCS8PrivateKey(plain[:len(plain)-int(plain[len(plain)-1])])
	if err != nil {
		t.Fatalf("parse decrypted key: %v", err)
	}

	signer, ok := parsed.(crypto.Signer)
	if !ok {
		t.Fatalf("unexpected key type %T", parsed)
	}

	return signer
}
