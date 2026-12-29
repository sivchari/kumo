//go:build integration

package integration

import (
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/acm"
	"github.com/aws/aws-sdk-go-v2/service/acm/types"
	"github.com/aws/aws-sdk-go-v2/service/acmpca"
	pcatypes "github.com/aws/aws-sdk-go-v2/service/acmpca/types"
	"github.com/sivchari/golden"
)

// TestACM_PrivateCertificate requests a certificate from a private CA, which
// issues it without validation.
func TestACM_PrivateCertificate(t *testing.T) {
	client := newACMClient(t)
	caARN, _ := newECDSARoot(t, newACMPCAClient(t), "kumo acm private root")
	names := []string{"private.acm.example.com", "www.private.acm.example.com"}

	arn := requestACMCertificate(t, client, &acm.RequestCertificateInput{
		DomainName:              aws.String(names[0]),
		SubjectAlternativeNames: names[1:],
		CertificateAuthorityArn: aws.String(caARN),
		KeyAlgorithm:            types.KeyAlgorithmEcPrime256v1,
	})

	detail := describeACM(t, client, arn)
	if got := aws.ToString(detail.CertificateAuthorityArn); got != caARN {
		t.Errorf("CertificateAuthorityArn = %q, want %q", got, caARN)
	}

	golden.New(t, golden.WithIgnoreFields(
		"CertificateArn", "CertificateAuthorityArn", "CreatedAt", "IssuedAt", "NotBefore", "NotAfter", "Serial",
	)).Assert(t.Name(), detail)

	body, chain := getACM(t, client, arn)
	checkACMIssued(t, detail, body, chain, names)
}

// TestACM_PrivateCertificateNotIssued requests certificates a private CA does
// not issue, which fail with the reason.
func TestACM_PrivateCertificateNotIssued(t *testing.T) {
	client := newACMClient(t)
	pca := newACMPCAClient(t)

	active, _ := newECDSARoot(t, pca, "kumo acm active root")
	pending := createPCA(t, pca, pcaCAInput(pcatypes.CertificateAuthorityTypeRoot,
		pcatypes.KeyAlgorithmEcPrime256v1, pcatypes.SigningAlgorithmSha256withecdsa, "kumo acm pending root"))

	// A CA whose certificate ends before the one ACM asks for would.
	short := createPCA(t, pca, pcaCAInput(pcatypes.CertificateAuthorityTypeRoot,
		pcatypes.KeyAlgorithmEcPrime256v1, pcatypes.SigningAlgorithmSha256withecdsa, "kumo acm short root"))
	_, root := issuePCA(t, pca, &acmpca.IssueCertificateInput{
		CertificateAuthorityArn: aws.String(short),
		Csr:                     pcaCSR(t, pca, short),
		SigningAlgorithm:        pcatypes.SigningAlgorithmSha256withecdsa,
		TemplateArn:             pcaTemplate("RootCACertificate"),
		Validity:                pcaValidity(pcatypes.ValidityPeriodTypeMonths, 6),
	})

	if _, err := pca.ImportCertificateAuthorityCertificate(t.Context(), &acmpca.ImportCertificateAuthorityCertificateInput{
		CertificateAuthorityArn: aws.String(short),
		Certificate:             []byte(aws.ToString(root.Certificate)),
	}); err != nil {
		t.Fatalf("import root certificate: %v", err)
	}

	type outcome struct {
		Case          string
		Status        types.CertificateStatus
		FailureReason types.FailureReason
	}

	var outcomes []outcome

	for _, c := range []struct {
		name string
		ca   string
		key  types.KeyAlgorithm
	}{
		{"unknown CA", "arn:aws:acm-pca:us-east-1:000000000000:certificate-authority/unknown", types.KeyAlgorithmEcPrime256v1},
		{"pending CA", pending, types.KeyAlgorithmEcPrime256v1},
		{"RSA key from an ECDSA CA", active, types.KeyAlgorithmRsa2048},
		{"CA ending too soon", short, types.KeyAlgorithmEcPrime256v1},
	} {
		arn := requestACMCertificate(t, client, &acm.RequestCertificateInput{
			DomainName:              aws.String("failed.acm.example.com"),
			CertificateAuthorityArn: aws.String(c.ca),
			KeyAlgorithm:            c.key,
		})

		detail := describeACM(t, client, arn)
		outcomes = append(outcomes, outcome{c.name, detail.Status, detail.FailureReason})

		if acmSummaryOf(t, client, arn, &acm.ListCertificatesInput{
			CertificateStatuses: []types.CertificateStatus{types.CertificateStatusFailed},
			Includes:            &types.Filters{KeyTypes: []types.KeyAlgorithm{c.key}},
		}) == nil {
			t.Errorf("%s: the certificate is not listed as FAILED", c.name)
		}
	}

	golden.New(t).Assert(t.Name(), outcomes)
}
