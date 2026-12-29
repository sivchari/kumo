//go:build integration

package integration

import (
	"bytes"
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"encoding/base64"
	"encoding/csv"
	"encoding/json"
	"encoding/pem"
	"io"
	"net"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/acmpca"
	"github.com/aws/aws-sdk-go-v2/service/acmpca/types"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/sivchari/golden"
)

const pcaTemplatePrefix = "arn:aws:acm-pca:::template/"

func newACMPCAClient(t *testing.T) *acmpca.Client {
	t.Helper()

	return acmpca.NewFromConfig(awsConfig(t), func(o *acmpca.Options) {
		o.BaseEndpoint = aws.String(testEndpoint())
	})
}

// assertACMPCAGolden compares v with its golden, ignoring the values that
// differ between runs.
func assertACMPCAGolden(t *testing.T, name string, v any) {
	t.Helper()

	golden.New(t, golden.WithIgnoreFields(
		"Arn", "CertificateAuthorityArn", "CertificateArn", "CreatedAt", "LastStateChangeAt",
		"NotBefore", "NotAfter", "RestorableUntil", "Serial", "Certificate", "CertificateChain",
		"Csr", "AuditReportId", "S3Key", "NextToken", "ResultMetadata",
	)).Assert(t.Name()+"_"+name, v)
}

func pcaTemplate(name string) *string {
	return aws.String(pcaTemplatePrefix + name + "/V1")
}

func pcaValidity(kind types.ValidityPeriodType, value int64) *types.Validity {
	return &types.Validity{Type: kind, Value: aws.Int64(value)}
}

func pcaCAInput(caType types.CertificateAuthorityType, key types.KeyAlgorithm, signing types.SigningAlgorithm, commonName string) *acmpca.CreateCertificateAuthorityInput {
	return &acmpca.CreateCertificateAuthorityInput{
		CertificateAuthorityType: caType,
		CertificateAuthorityConfiguration: &types.CertificateAuthorityConfiguration{
			KeyAlgorithm:     key,
			SigningAlgorithm: signing,
			Subject: &types.ASN1Subject{
				Country:      aws.String("JP"),
				Organization: aws.String("kumo"),
				CommonName:   aws.String(commonName),
			},
		},
	}
}

// createPCA creates a CA and deletes it when the test ends.
func createPCA(t *testing.T, client *acmpca.Client, input *acmpca.CreateCertificateAuthorityInput) string {
	t.Helper()

	out, err := client.CreateCertificateAuthority(t.Context(), input)
	if err != nil {
		t.Fatalf("create certificate authority: %v", err)
	}

	arn := aws.ToString(out.CertificateAuthorityArn)

	t.Cleanup(func() {
		ctx := context.Background()
		_, _ = client.UpdateCertificateAuthority(ctx, &acmpca.UpdateCertificateAuthorityInput{
			CertificateAuthorityArn: aws.String(arn),
			Status:                  types.CertificateAuthorityStatusDisabled,
		})
		_, _ = client.DeleteCertificateAuthority(ctx, &acmpca.DeleteCertificateAuthorityInput{
			CertificateAuthorityArn: aws.String(arn),
		})
	})

	return arn
}

func pcaCSR(t *testing.T, client *acmpca.Client, caARN string) []byte {
	t.Helper()

	out, err := client.GetCertificateAuthorityCsr(t.Context(), &acmpca.GetCertificateAuthorityCsrInput{
		CertificateAuthorityArn: aws.String(caARN),
	})
	if err != nil {
		t.Fatalf("get CSR: %v", err)
	}

	return []byte(aws.ToString(out.Csr))
}

// issuePCA issues a certificate and reads it back.
func issuePCA(t *testing.T, client *acmpca.Client, input *acmpca.IssueCertificateInput) (string, *acmpca.GetCertificateOutput) {
	t.Helper()

	issued, err := client.IssueCertificate(t.Context(), input)
	if err != nil {
		t.Fatalf("issue certificate: %v", err)
	}

	got, err := client.GetCertificate(t.Context(), &acmpca.GetCertificateInput{
		CertificateAuthorityArn: input.CertificateAuthorityArn,
		CertificateArn:          issued.CertificateArn,
	})
	if err != nil {
		t.Fatalf("get certificate: %v", err)
	}

	return aws.ToString(issued.CertificateArn), got
}

// activatePCARoot issues the root certificate of a root CA and imports it.
func activatePCARoot(t *testing.T, client *acmpca.Client, caARN string, signing types.SigningAlgorithm) *x509.Certificate {
	t.Helper()

	_, got := issuePCA(t, client, &acmpca.IssueCertificateInput{
		CertificateAuthorityArn: aws.String(caARN),
		Csr:                     pcaCSR(t, client, caARN),
		SigningAlgorithm:        signing,
		TemplateArn:             pcaTemplate("RootCACertificate"),
		Validity:                pcaValidity(types.ValidityPeriodTypeYears, 10),
	})

	if _, err := client.ImportCertificateAuthorityCertificate(t.Context(), &acmpca.ImportCertificateAuthorityCertificateInput{
		CertificateAuthorityArn: aws.String(caARN),
		Certificate:             []byte(aws.ToString(got.Certificate)),
	}); err != nil {
		t.Fatalf("import root certificate: %v", err)
	}

	return parsePCACertificate(t, aws.ToString(got.Certificate))
}

// newECDSARoot creates an active EC root CA.
func newECDSARoot(t *testing.T, client *acmpca.Client, commonName string) (string, *x509.Certificate) {
	t.Helper()

	arn := createPCA(t, client, pcaCAInput(types.CertificateAuthorityTypeRoot,
		types.KeyAlgorithmEcPrime256v1, types.SigningAlgorithmSha256withecdsa, commonName))

	return arn, activatePCARoot(t, client, arn, types.SigningAlgorithmSha256withecdsa)
}

func parsePCACertificate(t *testing.T, data string) *x509.Certificate {
	t.Helper()

	block, _ := pem.Decode([]byte(data))
	if block == nil {
		t.Fatalf("not a PEM certificate: %q", data)
	}

	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatalf("parse certificate: %v", err)
	}

	return cert
}

func newECDSAKey(t *testing.T) *ecdsa.PrivateKey {
	t.Helper()

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}

	return key
}

func newPCARequest(t *testing.T, key crypto.Signer, template *x509.CertificateRequest) []byte {
	t.Helper()

	der, err := x509.CreateCertificateRequest(rand.Reader, template, key)
	if err != nil {
		t.Fatalf("create CSR: %v", err)
	}

	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE REQUEST", Bytes: der})
}

// requireAbout fails unless got is within a day of want.
func requireAbout(t *testing.T, got, want time.Time) {
	t.Helper()

	if d := got.Sub(want); d < -24*time.Hour || d > 24*time.Hour {
		t.Errorf("time %s is not about %s", got, want)
	}
}

func TestACMPCA_CertificateAuthorityLifecycle(t *testing.T) {
	client := newACMPCAClient(t)
	ctx := t.Context()

	input := pcaCAInput(types.CertificateAuthorityTypeRoot,
		types.KeyAlgorithmEcPrime256v1, types.SigningAlgorithmSha256withecdsa, "kumo lifecycle root")
	// The token is remembered for five minutes, so each run needs its own.
	input.IdempotencyToken = aws.String(uniqueName("acmpca"))
	input.Tags = []types.Tag{{Key: aws.String("env"), Value: aws.String("test")}}

	arn := createPCA(t, client, input)

	again, err := client.CreateCertificateAuthority(ctx, input)
	if err != nil {
		t.Fatalf("repeat create: %v", err)
	}

	if got := aws.ToString(again.CertificateAuthorityArn); got != arn {
		t.Errorf("idempotent create returned %s, want %s", got, arn)
	}

	setStatus := func(status types.CertificateAuthorityStatus) error {
		_, err := client.UpdateCertificateAuthority(ctx, &acmpca.UpdateCertificateAuthorityInput{
			CertificateAuthorityArn: aws.String(arn),
			Status:                  status,
		})

		return err
	}
	deleteCA := func(days int32) error {
		_, err := client.DeleteCertificateAuthority(ctx, &acmpca.DeleteCertificateAuthorityInput{
			CertificateAuthorityArn:     aws.String(arn),
			PermanentDeletionTimeInDays: aws.Int32(days),
		})

		return err
	}
	restoreCA := func() error {
		_, err := client.RestoreCertificateAuthority(ctx, &acmpca.RestoreCertificateAuthorityInput{
			CertificateAuthorityArn: aws.String(arn),
		})

		return err
	}

	describePCA(t, client, arn, "pending")
	checkPCARequest(t, pcaCSR(t, client, arn), "kumo lifecycle root")

	tags, err := client.ListTags(ctx, &acmpca.ListTagsInput{CertificateAuthorityArn: aws.String(arn)})
	if err != nil {
		t.Fatalf("list tags: %v", err)
	}

	assertACMPCAGolden(t, "tags", tags)

	failures := map[string]*acmError{}

	_, err = client.GetCertificateAuthorityCertificate(ctx, &acmpca.GetCertificateAuthorityCertificateInput{
		CertificateAuthorityArn: aws.String(arn),
	})
	requireACMError[*types.InvalidStateException](t, err)
	failures["get_certificate_while_pending"] = acmErrorOf(t, err)

	// The AWS provider matches these two messages.
	err = setStatus(types.CertificateAuthorityStatusDisabled)
	requireACMError[*types.InvalidStateException](t, err)
	requireMessage(t, err, "The certificate authority must be in the ACTIVE or DISABLED state to be updated")
	failures["disable_while_pending"] = acmErrorOf(t, err)

	_, err = client.IssueCertificate(ctx, &acmpca.IssueCertificateInput{
		CertificateAuthorityArn: aws.String(arn),
		Csr:                     newPCARequest(t, newECDSAKey(t), &x509.CertificateRequest{Subject: pkix.Name{CommonName: "early"}}),
		SigningAlgorithm:        types.SigningAlgorithmSha256withecdsa,
		Validity:                pcaValidity(types.ValidityPeriodTypeDays, 1),
	})
	requireACMError[*types.InvalidStateException](t, err)
	requireMessage(t, err, "The certificate authority is not in a valid state for issuing certificates")
	failures["issue_while_pending"] = acmErrorOf(t, err)

	err = restoreCA()
	requireACMError[*types.InvalidStateException](t, err)
	failures["restore_not_deleted"] = acmErrorOf(t, err)

	root := activatePCARoot(t, client, arn, types.SigningAlgorithmSha256withecdsa)
	checkPCARoot(t, root, "kumo lifecycle root")

	active := describePCA(t, client, arn, "active")
	if got, want := aws.ToString(active.Serial), root.SerialNumber.Text(16); got != want {
		t.Errorf("serial: got %s, want %s", got, want)
	}

	certificate, err := client.GetCertificateAuthorityCertificate(ctx, &acmpca.GetCertificateAuthorityCertificateInput{
		CertificateAuthorityArn: aws.String(arn),
	})
	if err != nil {
		t.Fatalf("get CA certificate: %v", err)
	}

	assertACMPCAGolden(t, "ca_certificate", certificate)

	if !parsePCACertificate(t, aws.ToString(certificate.Certificate)).Equal(root) {
		t.Error("the CA certificate is not the imported one")
	}

	if chain := aws.ToString(certificate.CertificateChain); chain != "" {
		t.Errorf("a root CA has no chain, got %q", chain)
	}

	err = deleteCA(7)
	requireACMError[*types.InvalidStateException](t, err)
	failures["delete_while_active"] = acmErrorOf(t, err)

	if err := setStatus(types.CertificateAuthorityStatusDisabled); err != nil {
		t.Fatalf("disable: %v", err)
	}

	describePCA(t, client, arn, "disabled")

	err = deleteCA(6)
	requireACMError[*types.InvalidArgsException](t, err)
	failures["delete_window_too_short"] = acmErrorOf(t, err)

	if err := deleteCA(7); err != nil {
		t.Fatalf("delete: %v", err)
	}

	deleted := describePCA(t, client, arn, "deleted")
	requireAbout(t, aws.ToTime(deleted.RestorableUntil), time.Now().AddDate(0, 0, 7))

	_, err = client.GetCertificateAuthorityCsr(ctx, &acmpca.GetCertificateAuthorityCsrInput{
		CertificateAuthorityArn: aws.String(arn),
	})
	requireACMError[*types.InvalidStateException](t, err)
	failures["get_csr_while_deleted"] = acmErrorOf(t, err)

	if err := restoreCA(); err != nil {
		t.Fatalf("restore: %v", err)
	}

	describePCA(t, client, arn, "restored")

	if err := setStatus(types.CertificateAuthorityStatusActive); err != nil {
		t.Fatalf("enable: %v", err)
	}

	describePCA(t, client, arn, "enabled")

	// The newer CA is on a later page than the first, whatever ran before.
	newer := createPCA(t, client, pcaCAInput(types.CertificateAuthorityTypeRoot,
		types.KeyAlgorithmEcPrime256v1, types.SigningAlgorithmSha256withecdsa, "kumo lifecycle newer"))
	listedPCA(t, client, newer)

	assertACMPCAGolden(t, "list", listedPCA(t, client, arn))

	others, err := client.ListCertificateAuthorities(ctx, &acmpca.ListCertificateAuthoritiesInput{
		ResourceOwner: types.ResourceOwnerOtherAccounts,
	})
	if err != nil {
		t.Fatalf("list other accounts: %v", err)
	}

	assertACMPCAGolden(t, "list_other_accounts", others)
	assertACMPCAGolden(t, "errors", failures)
}

// describePCA describes the CA of arn and compares it with the golden of stage.
func describePCA(t *testing.T, client *acmpca.Client, arn, stage string) *types.CertificateAuthority {
	t.Helper()

	out, err := client.DescribeCertificateAuthority(t.Context(), &acmpca.DescribeCertificateAuthorityInput{
		CertificateAuthorityArn: aws.String(arn),
	})
	if err != nil {
		t.Fatalf("describe %s: %v", stage, err)
	}

	assertACMPCAGolden(t, stage, out)

	return out.CertificateAuthority
}

func requireMessage(t *testing.T, err error, substring string) {
	t.Helper()

	if !strings.Contains(err.Error(), substring) {
		t.Errorf("error %q does not contain %q", err, substring)
	}
}

// listedPCA pages through the CA list and returns the entry of arn.
func listedPCA(t *testing.T, client *acmpca.Client, arn string) types.CertificateAuthority {
	t.Helper()

	pages := acmpca.NewListCertificateAuthoritiesPaginator(client,
		&acmpca.ListCertificateAuthoritiesInput{MaxResults: aws.Int32(1)})
	for pages.HasMorePages() {
		page, err := pages.NextPage(t.Context())
		if err != nil {
			t.Fatalf("list certificate authorities: %v", err)
		}

		for _, ca := range page.CertificateAuthorities {
			if aws.ToString(ca.Arn) == arn {
				return ca
			}
		}
	}

	t.Fatalf("%s is not listed", arn)

	return types.CertificateAuthority{}
}

func checkPCARequest(t *testing.T, data []byte, commonName string) {
	t.Helper()

	block, _ := pem.Decode(data)
	if block == nil {
		t.Fatalf("not a PEM request: %q", data)
	}

	csr, err := x509.ParseCertificateRequest(block.Bytes)
	if err != nil {
		t.Fatalf("parse CSR: %v", err)
	}

	if err := csr.CheckSignature(); err != nil {
		t.Errorf("CSR signature: %v", err)
	}

	if csr.Subject.CommonName != commonName || csr.SignatureAlgorithm != x509.ECDSAWithSHA256 {
		t.Errorf("CSR subject %q signed with %s", csr.Subject, csr.SignatureAlgorithm)
	}
}

func checkPCARoot(t *testing.T, root *x509.Certificate, commonName string) {
	t.Helper()

	if err := root.CheckSignatureFrom(root); err != nil {
		t.Errorf("root signature: %v", err)
	}

	if root.Subject.CommonName != commonName || !bytes.Equal(root.RawSubject, root.RawIssuer) {
		t.Errorf("root subject %q, issuer %q", root.Subject, root.Issuer)
	}

	if !root.IsCA || !root.BasicConstraintsValid || root.MaxPathLen != -1 {
		t.Errorf("root basic constraints: CA=%t pathlen=%d", root.IsCA, root.MaxPathLen)
	}

	if want := x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign | x509.KeyUsageCRLSign; root.KeyUsage != want {
		t.Errorf("root key usage: got %b, want %b", root.KeyUsage, want)
	}

	if len(root.AuthorityKeyId) != 0 || len(root.SubjectKeyId) == 0 {
		t.Errorf("root key identifiers: authority %x, subject %x", root.AuthorityKeyId, root.SubjectKeyId)
	}

	requireAbout(t, root.NotAfter, time.Now().AddDate(10, 0, 0))
	requireAbout(t, root.NotBefore, time.Now().Add(-time.Hour))
}

func TestACMPCA_SubordinateChain(t *testing.T) {
	client := newACMPCAClient(t)
	ctx := t.Context()

	rootARN := createPCA(t, client, pcaCAInput(types.CertificateAuthorityTypeRoot,
		types.KeyAlgorithmRsa2048, types.SigningAlgorithmSha256withrsa, "kumo chain root"))
	root := activatePCARoot(t, client, rootARN, types.SigningAlgorithmSha256withrsa)

	subInput := pcaCAInput(types.CertificateAuthorityTypeSubordinate,
		types.KeyAlgorithmEcSecp384r1, types.SigningAlgorithmSha384withecdsa, "kumo chain subordinate")
	subARN := createPCA(t, client, subInput)
	otherARN := createPCA(t, client, subInput)

	sign := func(csr []byte) *acmpca.GetCertificateOutput {
		_, got := issuePCA(t, client, &acmpca.IssueCertificateInput{
			CertificateAuthorityArn: aws.String(rootARN),
			Csr:                     csr,
			SigningAlgorithm:        types.SigningAlgorithmSha256withrsaPss,
			TemplateArn:             pcaTemplate("SubordinateCACertificate_PathLen0"),
			Validity:                pcaValidity(types.ValidityPeriodTypeYears, 2),
		})

		return got
	}

	signed := sign(pcaCSR(t, client, subARN))
	subCert := []byte(aws.ToString(signed.Certificate))
	rootPEM := []byte(aws.ToString(signed.CertificateChain))
	sub := parsePCACertificate(t, string(subCert))

	if err := sub.CheckSignatureFrom(root); err != nil || sub.SignatureAlgorithm != x509.SHA256WithRSAPSS {
		t.Errorf("subordinate signed with %s: %v", sub.SignatureAlgorithm, err)
	}

	if !sub.IsCA || sub.MaxPathLen != 0 || !sub.MaxPathLenZero || !bytes.Equal(sub.AuthorityKeyId, root.SubjectKeyId) {
		t.Errorf("subordinate: CA=%t pathlen=%d akid=%x", sub.IsCA, sub.MaxPathLen, sub.AuthorityKeyId)
	}

	_, unrelated := newECDSARoot(t, client, "kumo unrelated root")
	unrelatedPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: unrelated.Raw})
	otherCert := []byte(aws.ToString(sign(pcaCSR(t, client, otherARN)).Certificate))

	importCert := func(cert, chain []byte) error {
		_, err := client.ImportCertificateAuthorityCertificate(ctx, &acmpca.ImportCertificateAuthorityCertificateInput{
			CertificateAuthorityArn: aws.String(subARN),
			Certificate:             cert,
			CertificateChain:        chain,
		})

		return err
	}

	failures := map[string]*acmError{}
	for name, attempt := range map[string]struct{ cert, chain []byte }{
		"no_chain":        {subCert, nil},
		"self_signed":     {rootPEM, nil},
		"chain_has_self":  {subCert, slices.Concat(subCert, rootPEM)},
		"unrelated_chain": {subCert, unrelatedPEM},
		"other_key":       {otherCert, rootPEM},
		"not_pem":         {[]byte("not a certificate"), rootPEM},
	} {
		err := importCert(attempt.cert, attempt.chain)
		if err == nil {
			t.Fatalf("import %s succeeded", name)
		}

		failures[name] = acmErrorOf(t, err)
	}

	// A root CA takes its own certificate only, not one another CA signed.
	pendingRootARN := createPCA(t, client, pcaCAInput(types.CertificateAuthorityTypeRoot,
		types.KeyAlgorithmEcPrime256v1, types.SigningAlgorithmSha256withecdsa, "kumo chain pending root"))

	_, err := client.ImportCertificateAuthorityCertificate(ctx, &acmpca.ImportCertificateAuthorityCertificateInput{
		CertificateAuthorityArn: aws.String(pendingRootARN),
		Certificate:             []byte(aws.ToString(sign(pcaCSR(t, client, pendingRootARN)).Certificate)),
		CertificateChain:        rootPEM,
	})
	if err == nil {
		t.Fatal("a root CA accepted a certificate signed by another CA")
	}

	failures["root_signed_by_another"] = acmErrorOf(t, err)

	assertACMPCAGolden(t, "import_errors", failures)

	if err := importCert(subCert, rootPEM); err != nil {
		t.Fatalf("import subordinate: %v", err)
	}

	held, err := client.GetCertificateAuthorityCertificate(ctx, &acmpca.GetCertificateAuthorityCertificateInput{
		CertificateAuthorityArn: aws.String(subARN),
	})
	if err != nil {
		t.Fatalf("get subordinate certificate: %v", err)
	}

	if !parsePCACertificate(t, aws.ToString(held.Certificate)).Equal(sub) ||
		!parsePCACertificate(t, aws.ToString(held.CertificateChain)).Equal(root) {
		t.Errorf("subordinate CA holds\n%s\nwith chain\n%s", aws.ToString(held.Certificate), aws.ToString(held.CertificateChain))
	}

	checkPCAEndEntity(t, client, subARN, root, sub)
}

// checkPCAEndEntity issues an end-entity certificate from a subordinate CA and
// verifies it against the hierarchy.
func checkPCAEndEntity(t *testing.T, client *acmpca.Client, subARN string, root, sub *x509.Certificate) {
	t.Helper()

	ctx := t.Context()
	key := newECDSAKey(t)
	input := &acmpca.IssueCertificateInput{
		CertificateAuthorityArn: aws.String(subARN),
		Csr:                     newPCARequest(t, key, &x509.CertificateRequest{Subject: pkix.Name{CommonName: "from-csr"}}),
		SigningAlgorithm:        types.SigningAlgorithmSha512withecdsa,
		TemplateArn:             pcaTemplate("EndEntityServerAuthCertificate_APIPassthrough"),
		Validity:                pcaValidity(types.ValidityPeriodTypeDays, 90),
		IdempotencyToken:        aws.String("acmpca-end-entity"),
		ReturnValues:            types.IssueCertificateReturnValueCertificate,
		ApiPassthrough: &types.ApiPassthrough{
			Subject: &types.ASN1Subject{CommonName: aws.String("app.kumo.test")},
			Extensions: &types.Extensions{SubjectAlternativeNames: []types.GeneralName{
				{DnsName: aws.String("app.kumo.test")},
				{IpAddress: aws.String("192.0.2.1")},
			}},
		},
	}

	issued, err := client.IssueCertificate(ctx, input)
	if err != nil {
		t.Fatalf("issue end entity: %v", err)
	}

	assertACMPCAGolden(t, "issue", issued)

	again, err := client.IssueCertificate(ctx, input)
	if err != nil || aws.ToString(again.CertificateArn) != aws.ToString(issued.CertificateArn) {
		t.Errorf("idempotent issue: %v, %v", aws.ToString(again.CertificateArn), err)
	}

	leaf := parsePCACertificate(t, aws.ToString(issued.Certificate))
	roots, intermediates := x509.NewCertPool(), x509.NewCertPool()
	roots.AddCert(root)
	intermediates.AddCert(sub)

	if _, err := leaf.Verify(x509.VerifyOptions{
		DNSName:       "app.kumo.test",
		Roots:         roots,
		Intermediates: intermediates,
		KeyUsages:     []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}); err != nil {
		t.Errorf("verify chain: %v", err)
	}

	if leaf.Subject.CommonName != "app.kumo.test" || leaf.Issuer.CommonName != "kumo chain subordinate" || leaf.IsCA {
		t.Errorf("leaf subject %q issuer %q CA=%t", leaf.Subject, leaf.Issuer, leaf.IsCA)
	}

	if !leaf.BasicConstraintsValid || !slices.ContainsFunc(leaf.IPAddresses, net.ParseIP("192.0.2.1").Equal) ||
		!key.PublicKey.Equal(leaf.PublicKey) || leaf.SignatureAlgorithm != x509.ECDSAWithSHA512 {
		t.Errorf("leaf: addresses %v, signed with %s", leaf.IPAddresses, leaf.SignatureAlgorithm)
	}

	requireAbout(t, leaf.NotAfter, time.Now().AddDate(0, 0, 90))

	chain := aws.ToString(issued.CertificateChain)
	if !parsePCACertificate(t, chain).Equal(sub) || strings.Count(chain, "BEGIN CERTIFICATE") != 2 {
		t.Errorf("chain does not hold the subordinate and the root: %s", chain)
	}

	failures := map[string]*acmError{}
	fail := func(name string, mutate func(*acmpca.IssueCertificateInput)) {
		bad := *input
		bad.IdempotencyToken = nil
		mutate(&bad)

		_, err := client.IssueCertificate(ctx, &bad)
		requireACMError[*types.InvalidArgsException](t, err)
		failures[name] = acmErrorOf(t, err)
	}
	fail("path_length", func(in *acmpca.IssueCertificateInput) {
		in.TemplateArn = pcaTemplate("SubordinateCACertificate_PathLen0")
	})
	fail("outlives_issuer", func(in *acmpca.IssueCertificateInput) {
		in.Validity = pcaValidity(types.ValidityPeriodTypeYears, 3)
	})
	fail("root_template_on_subordinate", func(in *acmpca.IssueCertificateInput) {
		in.TemplateArn = pcaTemplate("RootCACertificate")
	})
	assertACMPCAGolden(t, "issue_errors", failures)
}

func TestACMPCA_RevocationAndAuditReport(t *testing.T) {
	client := newACMPCAClient(t)
	s3Client := newS3Client(t)
	ctx := t.Context()
	bucket := "test-acmpca-revocation"

	if _, err := s3Client.CreateBucket(ctx, &s3.CreateBucketInput{Bucket: aws.String(bucket)}); err != nil {
		t.Logf("create bucket: %v", err)
	}

	input := pcaCAInput(types.CertificateAuthorityTypeRoot,
		types.KeyAlgorithmEcPrime256v1, types.SigningAlgorithmSha256withecdsa, "kumo revocation root")
	input.RevocationConfiguration = &types.RevocationConfiguration{
		CrlConfiguration: &types.CrlConfiguration{
			Enabled:          aws.Bool(true),
			S3BucketName:     aws.String(bucket),
			ExpirationInDays: aws.Int32(3),
		},
	}
	arn := createPCA(t, client, input)
	root := activatePCARoot(t, client, arn, types.SigningAlgorithmSha256withecdsa)
	_, caID, _ := strings.Cut(arn, "certificate-authority/")

	certARN, got := issuePCA(t, client, &acmpca.IssueCertificateInput{
		CertificateAuthorityArn: aws.String(arn),
		Csr:                     newPCARequest(t, newECDSAKey(t), &x509.CertificateRequest{Subject: pkix.Name{CommonName: "revoked"}}),
		SigningAlgorithm:        types.SigningAlgorithmSha256withecdsa,
		Validity:                pcaValidity(types.ValidityPeriodTypeDays, 30),
	})
	leaf := parsePCACertificate(t, aws.ToString(got.Certificate))

	wantCDP := []string{"http://" + bucket + ".s3." + testRegion() + ".amazonaws.com/crl/" + caID + ".crl"}
	if !slices.Equal(leaf.CRLDistributionPoints, wantCDP) || len(root.CRLDistributionPoints) != 0 {
		t.Errorf("CRL distribution points: leaf %v, root %v", leaf.CRLDistributionPoints, root.CRLDistributionPoints)
	}

	revoke := func(serial string) error {
		_, err := client.RevokeCertificate(ctx, &acmpca.RevokeCertificateInput{
			CertificateAuthorityArn: aws.String(arn),
			CertificateSerial:       aws.String(serial),
			RevocationReason:        types.RevocationReasonKeyCompromise,
		})

		return err
	}

	serial := leaf.SerialNumber.Text(16)
	if !strings.HasSuffix(certARN, "/certificate/"+serial) {
		t.Errorf("certificate ARN %s does not end with serial %s", certARN, serial)
	}

	if err := revoke(serial); err != nil {
		t.Fatalf("revoke: %v", err)
	}

	failures := map[string]*acmError{}

	err := revoke(serial)
	requireACMError[*types.RequestAlreadyProcessedException](t, err)
	failures["revoke_twice"] = acmErrorOf(t, err)

	err = revoke(root.SerialNumber.Text(16))
	requireACMError[*types.InvalidRequestException](t, err)
	requireMessage(t, err, "Self-signed certificate can not be revoked")
	failures["revoke_self_signed"] = acmErrorOf(t, err)

	err = revoke("abc123")
	requireACMError[*types.ResourceNotFoundException](t, err)
	failures["revoke_unknown_serial"] = acmErrorOf(t, err)

	checkPCACRL(t, readS3Object(t, s3Client, bucket, "crl/"+caID+".crl"), root, leaf)
	checkPCAAuditReports(t, client, s3Client, arn, bucket, failures)

	input.RevocationConfiguration.CrlConfiguration.ExpirationInDays = aws.Int32(10)
	if _, err := client.UpdateCertificateAuthority(ctx, &acmpca.UpdateCertificateAuthorityInput{
		CertificateAuthorityArn: aws.String(arn),
		RevocationConfiguration: input.RevocationConfiguration,
	}); err != nil {
		t.Fatalf("update revocation: %v", err)
	}

	updated, err := client.DescribeCertificateAuthority(ctx, &acmpca.DescribeCertificateAuthorityInput{
		CertificateAuthorityArn: aws.String(arn),
	})
	if err != nil {
		t.Fatalf("describe: %v", err)
	}

	assertACMPCAGolden(t, "updated_revocation", updated.CertificateAuthority.RevocationConfiguration)
}

func readS3Object(t *testing.T, client *s3.Client, bucket, key string) []byte {
	t.Helper()

	out, err := client.GetObject(t.Context(), &s3.GetObjectInput{Bucket: aws.String(bucket), Key: aws.String(key)})
	if err != nil {
		t.Fatalf("get %s: %v", key, err)
	}

	defer func() { _ = out.Body.Close() }()

	body, err := io.ReadAll(out.Body)
	if err != nil {
		t.Fatalf("read %s: %v", key, err)
	}

	return body
}

func checkPCACRL(t *testing.T, der []byte, root, leaf *x509.Certificate) {
	t.Helper()

	crl, err := x509.ParseRevocationList(der)
	if err != nil {
		t.Fatalf("parse CRL: %v", err)
	}

	if err := crl.CheckSignatureFrom(root); err != nil {
		t.Errorf("CRL signature: %v", err)
	}

	entries := crl.RevokedCertificateEntries
	if len(entries) != 1 || entries[0].SerialNumber.Cmp(leaf.SerialNumber) != 0 || entries[0].ReasonCode != 1 {
		t.Errorf("CRL entries: %+v", entries)
	}

	requireAbout(t, crl.NextUpdate, time.Now().AddDate(0, 0, 3))
}

func checkPCAAuditReports(t *testing.T, client *acmpca.Client, s3Client *s3.Client, arn, bucket string, failures map[string]*acmError) {
	t.Helper()

	ctx := t.Context()
	create := func(bucket string, format types.AuditReportResponseFormat) (*acmpca.CreateCertificateAuthorityAuditReportOutput, error) {
		return client.CreateCertificateAuthorityAuditReport(ctx, &acmpca.CreateCertificateAuthorityAuditReportInput{
			CertificateAuthorityArn:   aws.String(arn),
			S3BucketName:              aws.String(bucket),
			AuditReportResponseFormat: format,
		})
	}

	report, err := create(bucket, types.AuditReportResponseFormatJson)
	if err != nil {
		t.Fatalf("create audit report: %v", err)
	}

	assertACMPCAGolden(t, "audit_report", report)

	described, err := client.DescribeCertificateAuthorityAuditReport(ctx, &acmpca.DescribeCertificateAuthorityAuditReportInput{
		CertificateAuthorityArn: aws.String(arn),
		AuditReportId:           report.AuditReportId,
	})
	if err != nil {
		t.Fatalf("describe audit report: %v", err)
	}

	assertACMPCAGolden(t, "described_audit_report", described)

	var entries []map[string]string
	if err := json.Unmarshal(readS3Object(t, s3Client, bucket, aws.ToString(report.S3Key)), &entries); err != nil {
		t.Fatalf("decode audit report: %v", err)
	}

	reasons := []string{}
	for _, entry := range entries {
		reasons = append(reasons, entry["subject"]+" "+entry["revocationReason"]+" "+entry["templateArn"])
	}

	slices.Sort(reasons)
	assertACMPCAGolden(t, "audit_entries", reasons)

	csvReport, err := create(bucket, types.AuditReportResponseFormatCsv)
	if err != nil {
		t.Fatalf("create CSV audit report: %v", err)
	}

	rows, err := csv.NewReader(bytes.NewReader(readS3Object(t, s3Client, bucket, aws.ToString(csvReport.S3Key)))).ReadAll()
	if err != nil || len(rows) != 3 {
		t.Fatalf("CSV audit report: %d rows, %v", len(rows), err)
	}

	assertACMPCAGolden(t, "audit_csv_header", rows[0])

	_, err = create("test-acmpca-no-such-bucket", types.AuditReportResponseFormatJson)
	requireACMError[*types.ResourceNotFoundException](t, err)
	failures["report_missing_bucket"] = acmErrorOf(t, err)

	_, err = create(bucket, "XML")
	requireACMError[*types.InvalidArgsException](t, err)
	failures["report_bad_format"] = acmErrorOf(t, err)

	_, err = client.DescribeCertificateAuthorityAuditReport(ctx, &acmpca.DescribeCertificateAuthorityAuditReportInput{
		CertificateAuthorityArn: aws.String(arn),
		AuditReportId:           aws.String("11111111-2222-3333-4444-555555555555"),
	})
	requireACMError[*types.ResourceNotFoundException](t, err)
	failures["unknown_report"] = acmErrorOf(t, err)

	assertACMPCAGolden(t, "errors", failures)
}

// pcaCertificateShape is what a template determines about a certificate.
type pcaCertificateShape struct {
	Subject          string
	IsCA             bool
	CriticalBasic    bool
	KeyUsage         x509.KeyUsage
	ExtKeyUsage      []x509.ExtKeyUsage
	CriticalEKU      bool
	DNSNames         []string
	CustomExtensions []string
	Policies         []string
}

func pcaShapeOf(cert *x509.Certificate) pcaCertificateShape {
	shape := pcaCertificateShape{
		Subject:     cert.Subject.String(),
		IsCA:        cert.IsCA,
		KeyUsage:    cert.KeyUsage,
		ExtKeyUsage: cert.ExtKeyUsage,
		DNSNames:    cert.DNSNames,
	}

	for _, ext := range cert.Extensions {
		switch {
		case ext.Id.Equal(asn1.ObjectIdentifier{2, 5, 29, 19}):
			shape.CriticalBasic = ext.Critical
		case ext.Id.Equal(asn1.ObjectIdentifier{2, 5, 29, 37}):
			shape.CriticalEKU = ext.Critical
		case strings.HasPrefix(ext.Id.String(), "1.2.3."):
			shape.CustomExtensions = append(shape.CustomExtensions, ext.Id.String())
		}
	}

	for _, policy := range cert.PolicyIdentifiers {
		shape.Policies = append(shape.Policies, policy.String())
	}

	return shape
}

func TestACMPCA_Templates(t *testing.T) {
	client := newACMPCAClient(t)
	ctx := t.Context()
	arn, root := newECDSARoot(t, client, "kumo template root")

	request := &x509.CertificateRequest{
		Subject:         pkix.Name{CommonName: "template.kumo.test"},
		DNSNames:        []string{"template.kumo.test"},
		ExtraExtensions: []pkix.Extension{{Id: asn1.ObjectIdentifier{1, 2, 3, 4}, Value: []byte{0x05, 0x00}}},
	}
	ecCSR := newPCARequest(t, newECDSAKey(t), request)

	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate RSA key: %v", err)
	}

	rsaCSR := newPCARequest(t, rsaKey, request)
	passthrough := &types.ApiPassthrough{
		Subject: &types.ASN1Subject{CommonName: aws.String("api.kumo.test")},
		Extensions: &types.Extensions{
			KeyUsage:         &types.KeyUsage{NonRepudiation: true},
			ExtendedKeyUsage: []types.ExtendedKeyUsage{{ExtendedKeyUsageType: types.ExtendedKeyUsageTypeEmailProtection}},
			CertificatePolicies: []types.PolicyInformation{{
				CertPolicyId: aws.String("1.2.3.9"),
				PolicyQualifiers: []types.PolicyQualifierInfo{{
					PolicyQualifierId: types.PolicyQualifierIdCps,
					Qualifier:         &types.Qualifier{CpsUri: aws.String("https://kumo.test/cps")},
				}},
			}},
			CustomExtensions: []types.CustomExtension{{
				ObjectIdentifier: aws.String("1.2.3.5"),
				Value:            aws.String(base64.StdEncoding.EncodeToString([]byte{0x05, 0x00})),
			}},
		},
	}

	for _, tc := range []struct {
		name     string
		template string
		csr      []byte
	}{
		{"rsa_end_entity", "EndEntityCertificate", rsaCSR},
		{"ec_end_entity", "EndEntityCertificate", ecCSR},
		{"client_auth_api_passthrough", "EndEntityClientAuthCertificate_APIPassthrough", ecCSR},
		{"code_signing", "CodeSigningCertificate", ecCSR},
		{"ocsp_signing_csr_passthrough", "OCSPSigningCertificate_CSRPassthrough", ecCSR},
		{"blank_api_passthrough", "BlankEndEntityCertificate_APIPassthrough", ecCSR},
		{"blank_critical_csr_passthrough", "BlankEndEntityCertificate_CriticalBasicConstraints_CSRPassthrough", ecCSR},
		{"blank_subordinate", "BlankSubordinateCACertificate_PathLen1_APICSRPassthrough", ecCSR},
		{"blank_root", "BlankRootCACertificate_PathLen0_APIPassthrough", ecCSR},
	} {
		_, got := issuePCA(t, client, &acmpca.IssueCertificateInput{
			CertificateAuthorityArn: aws.String(arn),
			Csr:                     tc.csr,
			SigningAlgorithm:        types.SigningAlgorithmSha256withecdsa,
			TemplateArn:             pcaTemplate(tc.template),
			Validity:                pcaValidity(types.ValidityPeriodTypeMonths, 1),
			ApiPassthrough:          passthrough,
		})

		cert := parsePCACertificate(t, aws.ToString(got.Certificate))
		if err := cert.CheckSignatureFrom(root); err != nil {
			t.Errorf("%s: signature: %v", tc.name, err)
		}

		assertACMPCAGolden(t, tc.name, pcaShapeOf(cert))
	}

	failures := map[string]*acmError{}
	fail := func(name string, mutate func(*acmpca.IssueCertificateInput)) {
		in := &acmpca.IssueCertificateInput{
			CertificateAuthorityArn: aws.String(arn),
			Csr:                     ecCSR,
			SigningAlgorithm:        types.SigningAlgorithmSha256withecdsa,
			Validity:                pcaValidity(types.ValidityPeriodTypeDays, 1),
		}
		mutate(in)

		_, err := client.IssueCertificate(ctx, in)
		if err == nil {
			t.Fatalf("%s succeeded", name)
		}

		failures[name] = acmErrorOf(t, err)
	}
	fail("blank_without_passthrough", func(in *acmpca.IssueCertificateInput) {
		in.TemplateArn = pcaTemplate("BlankEndEntityCertificate")
	})
	fail("root_csr_passthrough", func(in *acmpca.IssueCertificateInput) {
		in.TemplateArn = pcaTemplate("RootCACertificate_CSRPassthrough")
	})
	fail("sm2", func(in *acmpca.IssueCertificateInput) { in.SigningAlgorithm = types.SigningAlgorithmSm3withsm2 })
	fail("key_family", func(in *acmpca.IssueCertificateInput) {
		in.SigningAlgorithm = types.SigningAlgorithmSha256withrsa
	})
	fail("malformed_csr", func(in *acmpca.IssueCertificateInput) { in.Csr = []byte("not a CSR") })
	fail("expired", func(in *acmpca.IssueCertificateInput) {
		in.Validity = pcaValidity(types.ValidityPeriodTypeAbsolute, 1)
	})
	assertACMPCAGolden(t, "errors", failures)
}

func TestACMPCA_PermissionsPolicyAndTags(t *testing.T) {
	client := newACMPCAClient(t)
	ctx := t.Context()
	arn, _ := newECDSARoot(t, client, "kumo access root")
	caARN := aws.String(arn)
	failures := map[string]*acmError{}

	grant := &acmpca.CreatePermissionInput{
		CertificateAuthorityArn: caARN,
		Principal:               aws.String("acm.amazonaws.com"),
		Actions: []types.ActionType{
			types.ActionTypeIssueCertificate, types.ActionTypeGetCertificate, types.ActionTypeListPermissions,
		},
	}
	if _, err := client.CreatePermission(ctx, grant); err != nil {
		t.Fatalf("create permission: %v", err)
	}

	_, err := client.CreatePermission(ctx, grant)
	requireACMError[*types.PermissionAlreadyExistsException](t, err)
	failures["permission_exists"] = acmErrorOf(t, err)

	listPCAPermissions(t, client, arn, "permissions")

	revoke := &acmpca.DeletePermissionInput{CertificateAuthorityArn: caARN, Principal: grant.Principal}
	if _, err := client.DeletePermission(ctx, revoke); err != nil {
		t.Fatalf("delete permission: %v", err)
	}

	listPCAPermissions(t, client, arn, "permissions_after_delete")

	_, err = client.DeletePermission(ctx, revoke)
	requireACMError[*types.ResourceNotFoundException](t, err)
	failures["permission_missing"] = acmErrorOf(t, err)

	grant.Principal = aws.String("ec2.amazonaws.com")
	_, err = client.CreatePermission(ctx, grant)
	requireACMError[*types.InvalidRequestException](t, err)
	failures["permission_principal"] = acmErrorOf(t, err)

	checkPCAPolicy(t, client, arn, failures)
	checkPCATags(t, client, arn, failures)
	assertACMPCAGolden(t, "errors", failures)
}

// listPCAPermissions compares the permissions of arn with the golden of stage.
func listPCAPermissions(t *testing.T, client *acmpca.Client, arn, stage string) {
	t.Helper()

	out, err := client.ListPermissions(t.Context(), &acmpca.ListPermissionsInput{CertificateAuthorityArn: aws.String(arn)})
	if err != nil {
		t.Fatalf("list permissions: %v", err)
	}

	assertACMPCAGolden(t, stage, out)
}

func checkPCAPolicy(t *testing.T, client *acmpca.Client, arn string, failures map[string]*acmError) {
	t.Helper()

	ctx := t.Context()
	policy := `{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Principal":{"AWS":"123456789012"},` +
		`"Action":"acm-pca:DescribeCertificateAuthority","Resource":"` + arn + `"}]}`
	get := &acmpca.GetPolicyInput{ResourceArn: aws.String(arn)}

	_, err := client.GetPolicy(ctx, get)
	requireACMError[*types.ResourceNotFoundException](t, err)
	failures["no_policy"] = acmErrorOf(t, err)

	_, err = client.PutPolicy(ctx, &acmpca.PutPolicyInput{ResourceArn: aws.String(arn), Policy: aws.String("{}")})
	requireACMError[*types.InvalidPolicyException](t, err)
	failures["invalid_policy"] = acmErrorOf(t, err)

	put, err := client.PutPolicy(ctx, &acmpca.PutPolicyInput{ResourceArn: aws.String(arn), Policy: aws.String(policy)})
	if err != nil {
		t.Fatalf("put policy: %v", err)
	}

	assertACMPCAGolden(t, "put_policy", put)

	got, err := client.GetPolicy(ctx, get)
	if err != nil || aws.ToString(got.Policy) != policy {
		t.Fatalf("get policy: %q, %v", aws.ToString(got.Policy), err)
	}

	deleted, err := client.DeletePolicy(ctx, &acmpca.DeletePolicyInput{ResourceArn: aws.String(arn)})
	if err != nil {
		t.Fatalf("delete policy: %v", err)
	}

	assertACMPCAGolden(t, "delete_policy", deleted)

	_, err = client.DeletePolicy(ctx, &acmpca.DeletePolicyInput{ResourceArn: aws.String(arn)})
	requireACMError[*types.ResourceNotFoundException](t, err)
	failures["delete_missing_policy"] = acmErrorOf(t, err)
}

func checkPCATags(t *testing.T, client *acmpca.Client, arn string, failures map[string]*acmError) {
	t.Helper()

	ctx := t.Context()
	caARN := aws.String(arn)
	tag := func(tags ...types.Tag) error {
		_, err := client.TagCertificateAuthority(ctx, &acmpca.TagCertificateAuthorityInput{
			CertificateAuthorityArn: caARN, Tags: tags,
		})

		return err
	}
	list := func(name string) {
		out, err := client.ListTags(ctx, &acmpca.ListTagsInput{CertificateAuthorityArn: caARN})
		if err != nil {
			t.Fatalf("list tags: %v", err)
		}

		assertACMPCAGolden(t, name, out)
	}

	if err := tag(types.Tag{Key: aws.String("env"), Value: aws.String("dev")}, types.Tag{Key: aws.String("team")}); err != nil {
		t.Fatalf("tag: %v", err)
	}

	if err := tag(types.Tag{Key: aws.String("env"), Value: aws.String("prod")}); err != nil {
		t.Fatalf("retag: %v", err)
	}

	list("tags")

	// A value that does not match leaves the tag in place.
	if _, err := client.UntagCertificateAuthority(ctx, &acmpca.UntagCertificateAuthorityInput{
		CertificateAuthorityArn: caARN,
		Tags:                    []types.Tag{{Key: aws.String("env"), Value: aws.String("dev")}, {Key: aws.String("team")}},
	}); err != nil {
		t.Fatalf("untag: %v", err)
	}

	list("tags_after_untag")

	err := tag(types.Tag{Key: aws.String("aws:reserved")})
	requireACMError[*types.InvalidTagException](t, err)
	failures["reserved_tag"] = acmErrorOf(t, err)
}

func TestACMPCA_InvalidRequests(t *testing.T) {
	client := newACMPCAClient(t)
	ctx := t.Context()
	failures := map[string]*acmError{}
	record := func(name string, err error) {
		if err == nil {
			t.Fatalf("%s succeeded", name)
		}

		failures[name] = acmErrorOf(t, err)
	}

	describe := func(arn string) error {
		_, err := client.DescribeCertificateAuthority(ctx, &acmpca.DescribeCertificateAuthorityInput{
			CertificateAuthorityArn: aws.String(arn),
		})

		return err
	}
	record("invalid_arn", describe("not-an-arn"))
	record("unknown_arn", describe("arn:aws:acm-pca:us-east-1:000000000000:certificate-authority/11111111-2222-3333-4444-555555555555"))
	record("arn_of_another_service", describe("arn:aws:acm:us-east-1:000000000000:certificate-authority/11111111-2222-3333-4444-555555555555"))

	create := func(mutate func(*acmpca.CreateCertificateAuthorityInput)) error {
		input := pcaCAInput(types.CertificateAuthorityTypeRoot,
			types.KeyAlgorithmEcPrime256v1, types.SigningAlgorithmSha256withecdsa, "kumo invalid")
		mutate(input)

		_, err := client.CreateCertificateAuthority(ctx, input)

		return err
	}
	record("sm2_key", create(func(in *acmpca.CreateCertificateAuthorityInput) {
		in.CertificateAuthorityConfiguration.KeyAlgorithm = types.KeyAlgorithmSm2
	}))
	record("algorithm_mismatch", create(func(in *acmpca.CreateCertificateAuthorityInput) {
		in.CertificateAuthorityConfiguration.SigningAlgorithm = types.SigningAlgorithmSha256withrsa
	}))
	record("empty_subject", create(func(in *acmpca.CreateCertificateAuthorityInput) {
		in.CertificateAuthorityConfiguration.Subject = &types.ASN1Subject{}
	}))
	record("custom_and_standard_subject", create(func(in *acmpca.CreateCertificateAuthorityInput) {
		in.CertificateAuthorityConfiguration.Subject.CustomAttributes = []types.CustomAttribute{
			{ObjectIdentifier: aws.String("1.2.3.4"), Value: aws.String("custom")},
		}
	}))
	record("disabled_crl_with_bucket", create(func(in *acmpca.CreateCertificateAuthorityInput) {
		in.RevocationConfiguration = &types.RevocationConfiguration{CrlConfiguration: &types.CrlConfiguration{
			Enabled: aws.Bool(false), S3BucketName: aws.String("test-acmpca-unused"),
		}}
	}))

	_, err := client.ListCertificateAuthorities(ctx, &acmpca.ListCertificateAuthoritiesInput{NextToken: aws.String("!")})
	record("next_token", err)

	_, err = client.ListCertificateAuthorities(ctx, &acmpca.ListCertificateAuthoritiesInput{MaxResults: aws.Int32(1001)})
	record("max_results", err)

	// A CA that is deleted while pending, and one that never existed.
	arn := createPCA(t, client, pcaCAInput(types.CertificateAuthorityTypeRoot,
		types.KeyAlgorithmEcPrime256v1, types.SigningAlgorithmSha256withecdsa, "kumo invalid requests"))
	unknown := "arn:aws:acm-pca:us-east-1:000000000000:certificate-authority/11111111-2222-3333-4444-555555555555"

	getCertificate := func(certificateARN string) error {
		_, err := client.GetCertificate(ctx, &acmpca.GetCertificateInput{
			CertificateAuthorityArn: aws.String(arn), CertificateArn: aws.String(certificateARN),
		})

		return err
	}
	record("get_unknown_certificate", getCertificate(arn+"/certificate/00000000000000000000000000000001"))
	record("get_certificate_invalid_arn", getCertificate("not-an-arn"))

	listTags := func(arn string) error {
		_, err := client.ListTags(ctx, &acmpca.ListTagsInput{CertificateAuthorityArn: aws.String(arn)})

		return err
	}
	untag := func(arn, key string) error {
		_, err := client.UntagCertificateAuthority(ctx, &acmpca.UntagCertificateAuthorityInput{
			CertificateAuthorityArn: aws.String(arn), Tags: []types.Tag{{Key: aws.String(key)}},
		})

		return err
	}
	record("list_tags_unknown_ca", listTags(unknown))
	record("untag_unknown_ca", untag(unknown, "env"))
	record("untag_empty_key", untag(arn, ""))

	if _, err := client.DeleteCertificateAuthority(ctx, &acmpca.DeleteCertificateAuthorityInput{
		CertificateAuthorityArn: aws.String(arn),
	}); err != nil {
		t.Fatalf("delete: %v", err)
	}

	record("list_tags_deleted_ca", listTags(arn))
	record("untag_deleted_ca", untag(arn, "env"))

	assertACMPCAGolden(t, "errors", failures)
}

// postPCA calls an operation over AWS JSON 1.1, which the SDK client no longer
// uses but older clients do.
func postPCA(t *testing.T, operation string, request map[string]any) (int, map[string]any) {
	t.Helper()

	body, err := json.Marshal(request)
	if err != nil {
		t.Fatalf("encode %s: %v", operation, err)
	}

	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, testEndpoint()+"/", bytes.NewReader(body))
	if err != nil {
		t.Fatalf("build %s: %v", operation, err)
	}

	req.Header.Set("Content-Type", "application/x-amz-json-1.1")
	req.Header.Set("X-Amz-Target", "ACMPrivateCA."+operation)

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("send %s: %v", operation, err)
	}

	defer func() { _ = resp.Body.Close() }()

	out := map[string]any{}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("decode %s: %v", operation, err)
	}

	return resp.StatusCode, out
}

func TestACMPCA_JSONProtocol(t *testing.T) {
	call := func(operation string, request map[string]any) map[string]any {
		status, out := postPCA(t, operation, request)
		if status != http.StatusOK {
			t.Fatalf("%s: status %d: %v", operation, status, out)
		}

		return out
	}

	created := call("CreateCertificateAuthority", map[string]any{
		"CertificateAuthorityType": "ROOT",
		"CertificateAuthorityConfiguration": map[string]any{
			"KeyAlgorithm":     "EC_prime256v1",
			"SigningAlgorithm": "SHA256WITHECDSA",
			"Subject":          map[string]any{"CommonName": "kumo json root"},
		},
	})
	arn, _ := created["CertificateAuthorityArn"].(string)
	target := map[string]any{"CertificateAuthorityArn": arn}
	csr, _ := call("GetCertificateAuthorityCsr", target)["Csr"].(string)

	issued := call("IssueCertificate", map[string]any{
		"CertificateAuthorityArn": arn,
		"Csr":                     base64.StdEncoding.EncodeToString([]byte(csr)),
		"SigningAlgorithm":        "SHA256WITHECDSA",
		"TemplateArn":             pcaTemplatePrefix + "RootCACertificate/V1",
		"Validity":                map[string]any{"Type": "DAYS", "Value": 30},
		"ReturnValues":            "CERTIFICATE",
	})
	certificate, _ := issued["Certificate"].(string)

	call("ImportCertificateAuthorityCertificate", map[string]any{
		"CertificateAuthorityArn": arn,
		"Certificate":             base64.StdEncoding.EncodeToString([]byte(certificate)),
	})

	ca, _ := call("DescribeCertificateAuthority", target)["CertificateAuthority"].(map[string]any)
	if _, ok := ca["CreatedAt"].(float64); !ok || ca["Status"] != "ACTIVE" {
		t.Errorf("described over JSON: %v", ca)
	}

	status, failure := postPCA(t, "DeleteCertificateAuthority", target)
	assertACMPCAGolden(t, "error", map[string]any{"status": status, "type": failure["__type"]})

	call("UpdateCertificateAuthority", map[string]any{"CertificateAuthorityArn": arn, "Status": "DISABLED"})
	call("DeleteCertificateAuthority", target)
}

// callPCA is postPCA for an operation that must succeed.
func callPCA(t *testing.T, operation string, request map[string]any) map[string]any {
	t.Helper()

	status, out := postPCA(t, operation, request)
	if status != http.StatusOK {
		t.Fatalf("%s: status %d: %v", operation, status, out)
	}

	return out
}

// A certificate valid until the end of year 9999 is far past what a time in
// nanoseconds can hold.
func TestACMPCA_FarFutureValidity(t *testing.T) {
	client := newACMPCAClient(t)
	arn := createPCA(t, client, pcaCAInput(types.CertificateAuthorityTypeRoot,
		types.KeyAlgorithmEcPrime256v1, types.SigningAlgorithmSha256withecdsa, "kumo far future root"))

	_, got := issuePCA(t, client, &acmpca.IssueCertificateInput{
		CertificateAuthorityArn: aws.String(arn),
		Csr:                     pcaCSR(t, client, arn),
		SigningAlgorithm:        types.SigningAlgorithmSha256withecdsa,
		TemplateArn:             pcaTemplate("RootCACertificate"),
		Validity:                pcaValidity(types.ValidityPeriodTypeEndDate, 99991231235959),
	})

	if _, err := client.ImportCertificateAuthorityCertificate(t.Context(), &acmpca.ImportCertificateAuthorityCertificateInput{
		CertificateAuthorityArn: aws.String(arn),
		Certificate:             []byte(aws.ToString(got.Certificate)),
	}); err != nil {
		t.Fatalf("import: %v", err)
	}

	want := time.Date(9999, time.December, 31, 23, 59, 59, 0, time.UTC)
	if notAfter := parsePCACertificate(t, aws.ToString(got.Certificate)).NotAfter; !notAfter.Equal(want) {
		t.Errorf("certificate ends at %s", notAfter)
	}

	described, err := client.DescribeCertificateAuthority(t.Context(), &acmpca.DescribeCertificateAuthorityInput{
		CertificateAuthorityArn: aws.String(arn),
	})
	if err != nil {
		t.Fatalf("describe: %v", err)
	}

	if notAfter := aws.ToTime(described.CertificateAuthority.NotAfter); !notAfter.Equal(want) {
		t.Errorf("described NotAfter = %s", notAfter.UTC())
	}

	// The same over JSON 1.1.
	ca, _ := callPCA(t, "DescribeCertificateAuthority",
		map[string]any{"CertificateAuthorityArn": arn})["CertificateAuthority"].(map[string]any)
	if ca["NotAfter"] != float64(want.Unix()) || ca["Status"] != "ACTIVE" {
		t.Errorf("NotAfter = %v, status %v", ca["NotAfter"], ca["Status"])
	}
}

func TestACMPCA_JSONProtocolErrorsAndTimestamps(t *testing.T) {
	client := newACMPCAClient(t)
	arn, _ := newECDSARoot(t, client, "kumo json errors root")
	target := map[string]any{"CertificateAuthorityArn": arn}

	callPCA(t, "CreatePermission", map[string]any{
		"CertificateAuthorityArn": arn,
		"Principal":               "acm.amazonaws.com",
		"Actions":                 []string{"IssueCertificate", "GetCertificate", "ListPermissions"},
	})

	permissions, _ := callPCA(t, "ListPermissions", target)["Permissions"].([]any)
	if len(permissions) != 1 {
		t.Fatalf("permissions: %v", permissions)
	}

	permission, _ := permissions[0].(map[string]any)
	if seconds, ok := permission["CreatedAt"].(float64); !ok || time.Since(time.Unix(int64(seconds), 0)).Abs() > time.Hour {
		t.Errorf("CreatedAt = %v", permission["CreatedAt"])
	}

	failures := map[string]any{}

	for name, attempt := range map[string]struct {
		operation string
		request   map[string]any
	}{
		"invalid_arn": {"DescribeCertificateAuthority", map[string]any{"CertificateAuthorityArn": "not-an-arn"}},
		"unknown_certificate": {"GetCertificate", map[string]any{
			"CertificateAuthorityArn": arn, "CertificateArn": arn + "/certificate/01",
		}},
		"blob_not_base64": {"IssueCertificate", map[string]any{"CertificateAuthorityArn": arn, "Csr": "not base64!"}},
		"blob_not_a_string": {"ImportCertificateAuthorityCertificate", map[string]any{
			"CertificateAuthorityArn": arn, "Certificate": 1,
		}},
		"blob_not_a_certificate": {"ImportCertificateAuthorityCertificate", map[string]any{
			"CertificateAuthorityArn": arn, "Certificate": base64.StdEncoding.EncodeToString([]byte("text")),
		}},
		"unknown_operation": {"RotateCertificateAuthority", target},
	} {
		status, failure := postPCA(t, attempt.operation, attempt.request)
		failures[name] = map[string]any{"status": status, "type": failure["__type"]}
	}

	assertACMPCAGolden(t, "errors", failures)
}
