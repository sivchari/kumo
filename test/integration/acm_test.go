//go:build integration

package integration

import (
	"context"
	"crypto/ecdsa"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awshttp "github.com/aws/aws-sdk-go-v2/aws/transport/http"
	"github.com/aws/aws-sdk-go-v2/service/acm"
	"github.com/aws/aws-sdk-go-v2/service/acm/types"
	"github.com/aws/smithy-go"
	"github.com/sivchari/golden"
)

func newACMClient(t *testing.T) *acm.Client {
	t.Helper()

	return acm.NewFromConfig(awsConfig(t), func(o *acm.Options) {
		o.BaseEndpoint = aws.String(testEndpoint())
	})
}

// requireACMError fails unless err is the ACM exception E sent with HTTP 400:
// the ACM API reference lists the operation-specific exceptions checked here,
// including ResourceNotFoundException, with HTTP 400.
func requireACMError[E error](t *testing.T, err error) {
	t.Helper()

	var target E
	if !errors.As(err, &target) {
		t.Fatalf("expected %T, got %v", target, err)
	}

	var respErr *awshttp.ResponseError
	if !errors.As(err, &respErr) {
		t.Fatalf("no HTTP response in %v", err)
	}

	if got := respErr.HTTPStatusCode(); got != http.StatusBadRequest {
		t.Errorf("HTTP status: got %d, want 400", got)
	}
}

// acmError is the error code and HTTP status of a failed ACM call, recorded
// in goldens.
type acmError struct {
	Code       string
	HTTPStatus int
}

// acmErrorOf returns the code and HTTP status of err, which must be an ACM
// API error.
func acmErrorOf(t *testing.T, err error) *acmError {
	t.Helper()

	var apiErr smithy.APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("expected an API error, got %v", err)
	}

	var respErr *awshttp.ResponseError
	if !errors.As(err, &respErr) {
		t.Fatalf("no HTTP response in %v", err)
	}

	return &acmError{Code: apiErr.ErrorCode(), HTTPStatus: respErr.HTTPStatusCode()}
}

// describePublicKey names the algorithm and size of a certificate's public
// key, such as "RSA 2048" or "ECDSA P-256".
func describePublicKey(t *testing.T, key any) string {
	t.Helper()

	switch k := key.(type) {
	case *rsa.PublicKey:
		return fmt.Sprintf("RSA %d", k.N.BitLen())
	case *ecdsa.PublicKey:
		return "ECDSA " + k.Curve.Params().Name
	default:
		t.Fatalf("unexpected public key type %T", key)

		return ""
	}
}

// acmTag returns an ACM tag with a key and a value.
func acmTag(key, value string) types.Tag {
	return types.Tag{Key: aws.String(key), Value: aws.String(value)}
}

// deleteACMCertificateOnCleanup deletes the certificate when the test ends.
func deleteACMCertificateOnCleanup(t *testing.T, client *acm.Client, arn *string) {
	t.Helper()

	t.Cleanup(func() {
		_, _ = client.DeleteCertificate(context.Background(), &acm.DeleteCertificateInput{CertificateArn: arn})
	})
}

// requestACMCertificate requests a certificate and deletes it when the test
// ends.
func requestACMCertificate(t *testing.T, client *acm.Client, input *acm.RequestCertificateInput) *string {
	t.Helper()

	requested, err := client.RequestCertificate(t.Context(), input)
	if err != nil {
		t.Fatal(err)
	}

	deleteACMCertificateOnCleanup(t, client, requested.CertificateArn)

	return requested.CertificateArn
}

// describeACM returns what DescribeCertificate says of a certificate.
func describeACM(t *testing.T, client *acm.Client, arn *string) *types.CertificateDetail {
	t.Helper()

	out, err := client.DescribeCertificate(t.Context(), &acm.DescribeCertificateInput{CertificateArn: arn})
	if err != nil {
		t.Fatal(err)
	}

	return out.Certificate
}

// getACM returns the certificate and chain GetCertificate answers with.
func getACM(t *testing.T, client *acm.Client, arn *string) (body, chain string) {
	t.Helper()

	out, err := client.GetCertificate(t.Context(), &acm.GetCertificateInput{CertificateArn: arn})
	if err != nil {
		t.Fatal(err)
	}

	return aws.ToString(out.Certificate), aws.ToString(out.CertificateChain)
}

// acmSummaryOf walks every page of the list input describes and returns the
// summary of arn, or nil when it is not listed.
func acmSummaryOf(t *testing.T, client *acm.Client, arn *string, input *acm.ListCertificatesInput) *types.CertificateSummary {
	t.Helper()

	paginator := acm.NewListCertificatesPaginator(client, input)

	for paginator.HasMorePages() {
		out, err := paginator.NextPage(t.Context())
		if err != nil {
			t.Fatal(err)
		}

		for i := range out.CertificateSummaryList {
			if aws.ToString(out.CertificateSummaryList[i].CertificateArn) == aws.ToString(arn) {
				return &out.CertificateSummaryList[i]
			}
		}
	}

	return nil
}

// requireACMTimeSince fails unless at is a time between start and now, give or
// take a minute between the clocks of the test and of the server.
func requireACMTimeSince(t *testing.T, name string, at *time.Time, start time.Time) {
	t.Helper()

	if at == nil || at.Before(start.Add(-time.Minute)) || at.After(time.Now().Add(time.Minute)) {
		t.Errorf("%s = %v, want a time since %v", name, at, start)
	}
}

// checkACMIssued fails unless the certificate body covers names, is signed by
// chain for TLS servers, and is what detail describes.
func checkACMIssued(t *testing.T, detail *types.CertificateDetail, body, chain string, names []string) {
	t.Helper()

	leaf := parsePCACertificate(t, body)
	roots := x509.NewCertPool()
	roots.AddCert(parsePCACertificate(t, chain))

	if _, err := leaf.Verify(x509.VerifyOptions{
		Roots:     roots,
		KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}); err != nil {
		t.Errorf("certificate does not verify against its chain: %v", err)
	}

	if !slices.Equal(leaf.DNSNames, names) || leaf.Subject.CommonName != names[0] {
		t.Errorf("certificate names %q with common name %q, want %q", leaf.DNSNames, leaf.Subject.CommonName, names)
	}

	// ACM writes the bytes of a serial number between colons.
	serial := strings.ReplaceAll(fmt.Sprintf("% x", leaf.SerialNumber.Bytes()), " ", ":")
	if aws.ToString(detail.Serial) != serial {
		t.Errorf("Serial = %q, certificate has %s", aws.ToString(detail.Serial), serial)
	}

	if !aws.ToTime(detail.NotBefore).Equal(leaf.NotBefore) || !aws.ToTime(detail.NotAfter).Equal(leaf.NotAfter) {
		t.Errorf("validity %v to %v, certificate has %v to %v", detail.NotBefore, detail.NotAfter, leaf.NotBefore, leaf.NotAfter)
	}

	if left := time.Until(leaf.NotAfter); left < 30*24*time.Hour {
		t.Errorf("certificate expires in %v", left)
	}
}

// TestACM_RequestedCertificate follows a DNS-validated certificate from its
// request to its deletion: what DescribeCertificate and ListCertificates say
// of it, and that both agree with the certificate GetCertificate returns.
func TestACM_RequestedCertificate(t *testing.T) {
	const domain = "requested.acm.example.com"

	client := newACMClient(t)
	ctx := t.Context()
	names := []string{domain, "*." + domain, "www." + domain}
	start := time.Now()

	arn := requestACMCertificate(t, client, &acm.RequestCertificateInput{
		DomainName:              aws.String(domain),
		SubjectAlternativeNames: names[1:],
		Options: &types.CertificateOptions{
			CertificateTransparencyLoggingPreference: types.CertificateTransparencyLoggingPreferenceEnabled,
		},
	})

	waiter := acm.NewCertificateValidatedWaiter(client)
	if err := waiter.Wait(ctx, &acm.DescribeCertificateInput{CertificateArn: arn}, 30*time.Second); err != nil {
		t.Fatalf("wait for certificate validation: %v", err)
	}

	detail := describeACM(t, client, arn)
	golden.New(t, golden.WithIgnoreFields("CertificateArn", "CreatedAt", "IssuedAt", "NotBefore", "NotAfter", "Serial")).
		Assert(t.Name()+"_describe", detail)

	requireACMTimeSince(t, "CreatedAt", detail.CreatedAt, start)
	requireACMTimeSince(t, "IssuedAt", detail.IssuedAt, start)

	body, chain := getACM(t, client, arn)
	checkACMIssued(t, detail, body, chain, names)

	if again, againChain := getACM(t, client, arn); again != body || againChain != chain {
		t.Error("the second GetCertificate returned another certificate")
	}

	summary := acmSummaryOf(t, client, arn, &acm.ListCertificatesInput{})
	if summary == nil {
		t.Fatal("the certificate is not listed")
	}

	golden.New(t, golden.WithIgnoreFields("CertificateArn", "CreatedAt", "IssuedAt", "NotBefore", "NotAfter")).
		Assert(t.Name()+"_summary", summary)

	for name, times := range map[string][2]*time.Time{
		"CreatedAt": {summary.CreatedAt, detail.CreatedAt},
		"IssuedAt":  {summary.IssuedAt, detail.IssuedAt},
		"NotBefore": {summary.NotBefore, detail.NotBefore},
		"NotAfter":  {summary.NotAfter, detail.NotAfter},
	} {
		if times[0] == nil || !times[0].Equal(aws.ToTime(times[1])) {
			t.Errorf("listed %s = %v, described %v", name, times[0], times[1])
		}
	}

	// A name given again as an alternative one is covered once, and a client
	// that trusts the chain of one certificate trusts the next one too.
	other := requestACMCertificate(t, client, &acm.RequestCertificateInput{
		DomainName:              aws.String("other." + domain),
		SubjectAlternativeNames: []string{"other." + domain},
	})
	otherBody, _ := getACM(t, client, other)
	otherDetail := describeACM(t, client, other)
	checkACMIssued(t, otherDetail, otherBody, chain, []string{"other." + domain})

	if len(otherDetail.SubjectAlternativeNames) != 1 || len(otherDetail.DomainValidationOptions) != 1 {
		t.Errorf("names %q with %d validations, want the domain once",
			otherDetail.SubjectAlternativeNames, len(otherDetail.DomainValidationOptions))
	}

	if _, err := client.DeleteCertificate(ctx, &acm.DeleteCertificateInput{CertificateArn: arn}); err != nil {
		t.Fatal(err)
	}

	_, err := client.DescribeCertificate(ctx, &acm.DescribeCertificateInput{CertificateArn: arn})
	requireACMError[*types.ResourceNotFoundException](t, err)

	if acmSummaryOf(t, client, arn, &acm.ListCertificatesInput{}) != nil {
		t.Error("the deleted certificate is still listed")
	}
}

// TestACM_PendingCertificate requests an email-validated certificate, which
// stays pending: each domain awaits validation, without a DNS record, by the
// addresses of its validation domain, and the certificate is listed by that
// status only.
func TestACM_PendingCertificate(t *testing.T) {
	client := newACMClient(t)

	arn := requestACMCertificate(t, client, &acm.RequestCertificateInput{
		DomainName:              aws.String("pending.acm.example.com"),
		SubjectAlternativeNames: []string{"www.pending.acm.example.com"},
		ValidationMethod:        types.ValidationMethodEmail,
		DomainValidationOptions: []types.DomainValidationOption{
			{DomainName: aws.String("pending.acm.example.com"), ValidationDomain: aws.String("example.com")},
		},
		ManagedBy: types.CertificateManagedByCloudfront,
	})

	if summary := acmSummaryOf(t, client, arn, &acm.ListCertificatesInput{}); summary == nil || summary.ManagedBy != types.CertificateManagedByCloudfront {
		t.Errorf("listed %+v, want it managed by CloudFront", summary)
	}

	golden.New(t, golden.WithIgnoreFields("CertificateArn", "CreatedAt", "Serial")).Assert(t.Name(), describeACM(t, client, arn))

	listedAs := func(status types.CertificateStatus) bool {
		return acmSummaryOf(t, client, arn, &acm.ListCertificatesInput{
			CertificateStatuses: []types.CertificateStatus{status},
		}) != nil
	}

	if !listedAs(types.CertificateStatusPendingValidation) || listedAs(types.CertificateStatusIssued) {
		t.Error("the pending certificate is not listed by its status only")
	}
}

// TestACM_RequestCertificateKeyAlgorithms requests a certificate with each
// KeyAlgorithm value, plus an empty and an undefined one, and records the
// algorithm and key usages DescribeCertificate reports and the key of the
// certificate GetCertificate returns, or the error.
func TestACM_RequestCertificateKeyAlgorithms(t *testing.T) {
	client := newACMClient(t)
	ctx := t.Context()

	type outcome struct {
		KeyAlgorithm string
		Described    string           `json:",omitempty"`
		KeyUsages    []types.KeyUsage `json:",omitempty"`
		PublicKey    string           `json:",omitempty"`
		Error        *acmError        `json:",omitempty"`
	}

	algorithms := []types.KeyAlgorithm{
		"", // the default
		types.KeyAlgorithmRsa2048,
		types.KeyAlgorithmEcPrime256v1,
		types.KeyAlgorithmEcSecp384r1,
		types.KeyAlgorithmRsa1024,
		types.KeyAlgorithmRsa3072,
		types.KeyAlgorithmRsa4096,
		types.KeyAlgorithmEcSecp521r1,
		"RSA_9999", // not a KeyAlgorithm value
	}

	outcomes := make([]outcome, 0, len(algorithms))

	for _, algorithm := range algorithms {
		requested, err := client.RequestCertificate(ctx, &acm.RequestCertificateInput{
			DomainName:   aws.String("key-algorithm.acm.example.com"),
			KeyAlgorithm: algorithm,
		})
		if err != nil {
			outcomes = append(outcomes, outcome{KeyAlgorithm: string(algorithm), Error: acmErrorOf(t, err)})

			continue
		}

		deleteACMCertificateOnCleanup(t, client, requested.CertificateArn)

		detail := describeACM(t, client, requested.CertificateArn)
		body, _ := getACM(t, client, requested.CertificateArn)

		outcomes = append(outcomes, outcome{
			KeyAlgorithm: string(algorithm),
			Described:    string(detail.KeyAlgorithm),
			KeyUsages:    detail.KeyUsages,
			PublicKey:    describePublicKey(t, parsePCACertificate(t, body).PublicKey),
		})
	}

	golden.New(t).Assert(t.Name(), outcomes)
}

// listACMTags returns the tags of a certificate.
func listACMTags(t *testing.T, client *acm.Client, arn *string) []types.Tag {
	t.Helper()

	listed, err := client.ListTagsForCertificate(t.Context(), &acm.ListTagsForCertificateInput{CertificateArn: arn})
	if err != nil {
		t.Fatal(err)
	}

	return listed.Tags
}

// TestACM_Tags follows the tags of a certificate through the tagging calls. A
// key given twice is stored once with its last value, a tag removed with a
// value goes only when the value matches, and a refused call changes nothing.
func TestACM_Tags(t *testing.T) {
	client := newACMClient(t)
	ctx := t.Context()

	type step struct {
		Step  string
		Error *acmError `json:",omitempty"`
		Tags  []types.Tag
	}

	var steps []step

	record := func(name string, arn *string, err error) {
		s := step{Step: name, Tags: listACMTags(t, client, arn)}
		if err != nil {
			s.Error = acmErrorOf(t, err)
		}

		steps = append(steps, s)
	}

	duplicated := []types.Tag{acmTag("env", "dev"), acmTag("team", "web"), acmTag("env", "prod")}
	arn := requestACMCertificate(t, client, &acm.RequestCertificateInput{
		DomainName: aws.String("tags.acm.example.com"),
		Tags:       duplicated,
	})
	record("1 requested", arn, nil)

	material := newACMMaterial(t, newECDSAKey(t), &x509.Certificate{})
	imported, err := client.ImportCertificate(ctx, &acm.ImportCertificateInput{
		Certificate: material.certificate,
		PrivateKey:  material.privateKey,
		Tags:        duplicated,
	})
	if err != nil {
		t.Fatal(err)
	}

	deleteACMCertificateOnCleanup(t, client, imported.CertificateArn)
	record("2 imported", imported.CertificateArn, nil)

	_, err = client.AddTagsToCertificate(ctx, &acm.AddTagsToCertificateInput{
		CertificateArn: arn,
		Tags:           []types.Tag{acmTag("env", "stage"), acmTag("owner", "alice"), acmTag("owner", "bob")},
	})
	record("3 added", arn, err)

	_, err = client.RemoveTagsFromCertificate(ctx, &acm.RemoveTagsFromCertificateInput{
		CertificateArn: arn,
		Tags:           []types.Tag{acmTag("env", "dev"), acmTag("team", "web"), {Key: aws.String("owner")}},
	})
	record("4 removed", arn, err)

	_, err = client.RemoveTagsFromCertificate(ctx, &acm.RemoveTagsFromCertificateInput{
		CertificateArn: arn,
		Tags:           []types.Tag{{Key: aws.String("env")}, acmTag("team", strings.Repeat("v", 257))},
	})
	record("5 removal with an invalid tag", arn, err)

	golden.New(t).Assert(t.Name(), steps)
}

// TestACM_TagQuotaCountsDistinctKeys requests a certificate with 50 tags
// that hold 49 distinct keys, then adds keys up to the quota of 50 tags per
// certificate, which counts distinct keys. It also adds 50 keys to another
// certificate in one call.
func TestACM_TagQuotaCountsDistinctKeys(t *testing.T) {
	client := newACMClient(t)
	ctx := t.Context()

	keys := func(n int) []types.Tag {
		tags := make([]types.Tag, 0, n)
		for i := range n {
			tags = append(tags, acmTag(fmt.Sprintf("key-%02d", i), "v"))
		}

		return tags
	}

	requested := requestACMCertificate(t, client, &acm.RequestCertificateInput{
		DomainName: aws.String("tag-quota.acm.example.com"),
		Tags:       append(keys(49), acmTag("key-00", "again")),
	})

	type step struct {
		Step  string
		Error *acmError `json:",omitempty"`
		Tags  int
	}

	var steps []step

	record := func(name string, arn *string, err error) {
		s := step{Step: name, Tags: len(listACMTags(t, client, arn))}
		if err != nil {
			s.Error = acmErrorOf(t, err)
		}

		steps = append(steps, s)
	}

	addTags := func(arn *string, tags ...types.Tag) error {
		_, err := client.AddTagsToCertificate(ctx, &acm.AddTagsToCertificateInput{CertificateArn: arn, Tags: tags})

		return err
	}

	record("1 request 50 tags with 49 keys", requested, nil)
	record("2 add a 50th key", requested, addTags(requested, acmTag("key-49", "v")))
	record("3 add a 51st key", requested, addTags(requested, acmTag("key-50", "v")))
	record("4 overwrite a key at the quota", requested, addTags(requested, acmTag("key-00", "overwritten")))

	untagged := requestACMCertificate(t, client, &acm.RequestCertificateInput{
		DomainName: aws.String("tag-quota-add.acm.example.com"),
	})
	record("5 add 50 keys in one call", untagged, addTags(untagged, keys(50)...))

	golden.New(t).Assert(t.Name(), steps)
}

// TestACM_InvalidTags sends every tagging operation tags that break the Tag
// type's length limits or use the reserved aws: prefix, and records the
// error of each call. A key and a value at the length limits, which count
// characters, are accepted.
func TestACM_InvalidTags(t *testing.T) {
	client := newACMClient(t)
	ctx := t.Context()

	arn := requestACMCertificate(t, client, &acm.RequestCertificateInput{DomainName: aws.String("invalid-tags.acm.example.com")})
	material := newACMMaterial(t, newECDSAKey(t), &x509.Certificate{})

	request := func(tags ...types.Tag) error {
		requested, err := client.RequestCertificate(ctx, &acm.RequestCertificateInput{
			DomainName: aws.String("invalid-tags.acm.example.com"),
			Tags:       tags,
		})
		if err == nil {
			deleteACMCertificateOnCleanup(t, client, requested.CertificateArn)
		}

		return err
	}

	importWith := func(tags ...types.Tag) error {
		imported, err := client.ImportCertificate(ctx, &acm.ImportCertificateInput{
			Certificate: material.certificate,
			PrivateKey:  material.privateKey,
			Tags:        tags,
		})
		if err == nil {
			deleteACMCertificateOnCleanup(t, client, imported.CertificateArn)
		}

		return err
	}

	add := func(tags ...types.Tag) error {
		_, err := client.AddTagsToCertificate(ctx, &acm.AddTagsToCertificateInput{CertificateArn: arn, Tags: tags})

		return err
	}

	remove := func(tags ...types.Tag) error {
		_, err := client.RemoveTagsFromCertificate(ctx, &acm.RemoveTagsFromCertificateInput{CertificateArn: arn, Tags: tags})

		return err
	}

	emptyKey := acmTag("", "v")
	reservedKey := acmTag("aws:reserved", "v")

	tooMany := make([]types.Tag, 0, 51)
	for i := range 51 {
		tooMany = append(tooMany, acmTag(fmt.Sprintf("key-%02d", i), "v"))
	}

	type outcome struct {
		Case  string
		Error *acmError `json:",omitempty"`
	}

	var outcomes []outcome

	record := func(name string, err error) {
		o := outcome{Case: name}
		if err != nil {
			o.Error = acmErrorOf(t, err)
		}

		outcomes = append(outcomes, o)
	}

	record("RequestCertificate empty key", request(emptyKey))
	record("ImportCertificate empty key", importWith(emptyKey))
	record("AddTagsToCertificate empty key", add(emptyKey))
	record("RemoveTagsFromCertificate empty key", remove(types.Tag{Key: aws.String("")}))
	record("AddTagsToCertificate 129 character key", add(acmTag(strings.Repeat("k", 129), "v")))
	record("AddTagsToCertificate 257 character value", add(acmTag("long-value", strings.Repeat("v", 257))))
	record("AddTagsToCertificate 128 character key and 256 character value", add(acmTag(strings.Repeat("k", 128), strings.Repeat("v", 256))))
	record("AddTagsToCertificate 128 multibyte key and 256 multibyte value", add(acmTag(strings.Repeat("鍵", 128), strings.Repeat("値", 256))))
	record("AddTagsToCertificate key with a character tags cannot have", add(acmTag("a<b>", "v")))
	record("AddTagsToCertificate value with a character tags cannot have", add(acmTag("key", "a;b")))
	record("RequestCertificate reserved key", request(reservedKey))
	record("ImportCertificate reserved key", importWith(reservedKey))
	record("AddTagsToCertificate reserved key", add(reservedKey))
	record("RemoveTagsFromCertificate reserved key", remove(types.Tag{Key: aws.String("aws:reserved")}))
	record("RequestCertificate 51 tags", request(tooMany...))
	record("AddTagsToCertificate 51 entries of one key", add(slices.Repeat([]types.Tag{acmTag("key", "v")}, 51)...))

	golden.New(t).Assert(t.Name(), outcomes)
}

// TestACM_ErrorResponses records the error of calls on a certificate that
// does not exist or is not issued yet, and of calls missing what they need.
func TestACM_ErrorResponses(t *testing.T) {
	client := newACMClient(t)
	ctx := t.Context()

	pending := requestACMCertificate(t, client, &acm.RequestCertificateInput{
		DomainName:       aws.String("pending-errors.acm.example.com"),
		ValidationMethod: types.ValidationMethodEmail,
	})

	absent := aws.String("arn:aws:acm:us-east-1:000000000000:certificate/non-existent")
	empty := aws.String("")
	tags := []types.Tag{{Key: aws.String("k")}}
	material := newACMMaterial(t, newECDSAKey(t), &x509.Certificate{})

	describe := func(arn *string) error {
		_, err := client.DescribeCertificate(ctx, &acm.DescribeCertificateInput{CertificateArn: arn})

		return err
	}
	get := func(arn *string) error {
		_, err := client.GetCertificate(ctx, &acm.GetCertificateInput{CertificateArn: arn})

		return err
	}
	remove := func(arn *string) error {
		_, err := client.DeleteCertificate(ctx, &acm.DeleteCertificateInput{CertificateArn: arn})

		return err
	}
	listTags := func(arn *string) error {
		_, err := client.ListTagsForCertificate(ctx, &acm.ListTagsForCertificateInput{CertificateArn: arn})

		return err
	}
	addTags := func(arn *string, tags []types.Tag) error {
		_, err := client.AddTagsToCertificate(ctx, &acm.AddTagsToCertificateInput{CertificateArn: arn, Tags: tags})

		return err
	}
	removeTags := func(arn *string, tags []types.Tag) error {
		_, err := client.RemoveTagsFromCertificate(ctx, &acm.RemoveTagsFromCertificateInput{CertificateArn: arn, Tags: tags})

		return err
	}
	importing := func(certificate, privateKey []byte) error {
		_, err := client.ImportCertificate(ctx, &acm.ImportCertificateInput{Certificate: certificate, PrivateKey: privateKey})

		return err
	}

	_, requestErr := client.RequestCertificate(ctx, &acm.RequestCertificateInput{DomainName: empty})
	_, statusErr := client.ListCertificates(ctx, &acm.ListCertificatesInput{CertificateStatuses: []types.CertificateStatus{"BOGUS"}})

	type outcome struct {
		Case  string
		Error *acmError
	}

	var outcomes []outcome

	for _, c := range []struct {
		name string
		err  error
	}{
		{"DescribeCertificate unknown ARN", describe(absent)},
		{"DescribeCertificate empty ARN", describe(empty)},
		{"GetCertificate unknown ARN", get(absent)},
		{"GetCertificate empty ARN", get(empty)},
		{"GetCertificate pending certificate", get(pending)},
		{"DeleteCertificate unknown ARN", remove(absent)},
		{"DeleteCertificate empty ARN", remove(empty)},
		{"ListTagsForCertificate unknown ARN", listTags(absent)},
		{"ListTagsForCertificate empty ARN", listTags(empty)},
		{"AddTagsToCertificate unknown ARN", addTags(absent, tags)},
		{"AddTagsToCertificate empty tags", addTags(pending, []types.Tag{})},
		{"RemoveTagsFromCertificate unknown ARN", removeTags(absent, tags)},
		{"RemoveTagsFromCertificate empty tags", removeTags(pending, []types.Tag{})},
		{"RequestCertificate empty DomainName", requestErr},
		{"ImportCertificate empty certificate", importing([]byte{}, material.privateKey)},
		{"ImportCertificate empty private key", importing(material.certificate, []byte{})},
		{"DescribeCertificate not an ARN", describe(aws.String("not-an-arn-of-any-resource"))},
		{"DescribeCertificate ARN of no certificate", describe(aws.String("arn:aws:acm:us-east-1:000000000000:thing/x"))},
		{"ListCertificates unknown status", statusErr},
	} {
		if c.err == nil {
			t.Fatalf("%s: expected an error", c.name)
		}

		outcomes = append(outcomes, outcome{Case: c.name, Error: acmErrorOf(t, c.err)})
	}

	golden.New(t).Assert(t.Name(), outcomes)
}

// acmPEM returns der as a PEM block of the given type.
func acmPEM(blockType string, der []byte) []byte {
	return pem.EncodeToMemory(&pem.Block{Type: blockType, Bytes: der})
}
