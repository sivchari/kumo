//go:build integration

package integration

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/acm"
	"github.com/aws/aws-sdk-go-v2/service/acm/types"
	"github.com/sivchari/golden"
)

// acmPageCertificates requests a certificate per name, in order, and returns
// their ARNs by name.
func acmPageCertificates(t *testing.T, client *acm.Client, suffix string, names ...string) map[string]*string {
	t.Helper()

	arns := make(map[string]*string, len(names))

	for _, name := range names {
		out, err := client.RequestCertificate(t.Context(), &acm.RequestCertificateInput{
			DomainName:       aws.String(name + suffix),
			ValidationMethod: types.ValidationMethodEmail,
		})
		if err != nil {
			t.Fatal(err)
		}

		arns[name] = out.CertificateArn

		t.Cleanup(func() {
			_, _ = client.DeleteCertificate(context.Background(), &acm.DeleteCertificateInput{CertificateArn: out.CertificateArn})
		})
	}

	return arns
}

// acmPage returns the names ending in suffix on a page of two certificates, and
// the next token.
func acmPage(t *testing.T, client *acm.Client, suffix string, token *string) ([]string, *string) {
	t.Helper()

	out, err := client.ListCertificates(t.Context(), &acm.ListCertificatesInput{
		CertificateStatuses: []types.CertificateStatus{types.CertificateStatusPendingValidation},
		MaxItems:            aws.Int32(2),
		NextToken:           token,
	})
	if err != nil {
		t.Fatal(err)
	}

	names := []string{}

	for _, cert := range out.CertificateSummaryList {
		if name, ok := strings.CutSuffix(aws.ToString(cert.DomainName), suffix); ok {
			names = append(names, name)
		}
	}

	return names, out.NextToken
}

func TestACM_PageCertificates(t *testing.T) {
	client := newACMClient(t)
	ctx := t.Context()
	suffix := "." + uniqueName("zz-page") + ".example.com"

	// The list is newest first, so these five lead it.
	arns := acmPageCertificates(t, client, suffix, "a", "b", "c", "d", "e")

	got := map[string][]string{}

	first, token := acmPage(t, client, suffix, nil)
	got["1 first page"] = first

	// The page the token names starts after "c" goes away, and a newer
	// certificate comes before it.
	if _, err := client.DeleteCertificate(ctx, &acm.DeleteCertificateInput{CertificateArn: arns["c"]}); err != nil {
		t.Fatal(err)
	}

	acmPageCertificates(t, client, suffix, "f")

	got["2 second page after a delete"], _ = acmPage(t, client, suffix, token)

	walked := []string{}

	for next := (*string)(nil); ; {
		var names []string

		names, next = acmPage(t, client, suffix, next)
		walked = append(walked, names...)

		if next == nil {
			break
		}
	}

	got["3 every page"] = slices.Clip(walked)

	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name(), got)
}

// TestACM_ListCertificatesRefusals records the refusal of each argument
// ListCertificates does not take, among them the token of another list: the
// statuses, filters and order belong to a token.
func TestACM_ListCertificatesRefusals(t *testing.T) {
	client := newACMClient(t)

	// Two issued certificates give every list below a second page.
	for range 2 {
		requestACMCertificate(t, client, &acm.RequestCertificateInput{DomainName: aws.String("refusals.acm.example.com")})
	}

	refusal := func(input *acm.ListCertificatesInput) pageSizeRefusal {
		_, err := client.ListCertificates(t.Context(), input)

		return pageSizeRefusalOf(t, err)
	}
	tokenOf := func(input acm.ListCertificatesInput) *string {
		input.MaxItems = aws.Int32(1)

		out, err := client.ListCertificates(t.Context(), &input)
		if err != nil {
			t.Fatal(err)
		}

		if out.NextToken == nil {
			t.Fatalf("no second page of %+v", input)
		}

		return out.NextToken
	}
	withTokenOf := func(input acm.ListCertificatesInput) pageSizeRefusal {
		return refusal(&acm.ListCertificatesInput{NextToken: tokenOf(input)})
	}

	// The order statuses are named in does not make another list.
	issuedOrPending := []types.CertificateStatus{types.CertificateStatusIssued, types.CertificateStatusPendingValidation}
	reordered := []types.CertificateStatus{types.CertificateStatusPendingValidation, types.CertificateStatusIssued}

	if _, err := client.ListCertificates(t.Context(), &acm.ListCertificatesInput{
		CertificateStatuses: reordered,
		NextToken:           tokenOf(acm.ListCertificatesInput{CertificateStatuses: issuedOrPending}),
	}); err != nil {
		t.Errorf("token with its statuses reordered: %v", err)
	}

	includes := func(filters types.Filters) acm.ListCertificatesInput {
		return acm.ListCertificatesInput{Includes: &filters}
	}
	refused := func(input acm.ListCertificatesInput) pageSizeRefusal {
		return refusal(&input)
	}

	golden.New(t).Assert(t.Name(), map[string]pageSizeRefusal{
		"MaxItems 0":                 refusal(&acm.ListCertificatesInput{MaxItems: aws.Int32(0)}),
		"MaxItems 1001":              refusal(&acm.ListCertificatesInput{MaxItems: aws.Int32(1001)}),
		"broken token":               refusal(&acm.ListCertificatesInput{NextToken: aws.String("!!!!")}),
		"SortBy alone":               refusal(&acm.ListCertificatesInput{SortBy: types.SortByCreatedAt}),
		"unknown SortBy":             refusal(&acm.ListCertificatesInput{SortBy: "DOMAIN_NAME", SortOrder: types.SortOrderAscending}),
		"unknown SortOrder":          refusal(&acm.ListCertificatesInput{SortBy: types.SortByCreatedAt, SortOrder: "UP"}),
		"unknown key type":           refused(includes(types.Filters{KeyTypes: []types.KeyAlgorithm{"RSA-2048"}})),
		"unknown key usage":          refused(includes(types.Filters{KeyUsage: []types.KeyUsageName{"SIGNING"}})),
		"unknown extended key usage": refused(includes(types.Filters{ExtendedKeyUsage: []types.ExtendedKeyUsageName{"SIGNING"}})),
		"token of other statuses":    withTokenOf(acm.ListCertificatesInput{CertificateStatuses: issuedOrPending}),
		"token of another order":     withTokenOf(acm.ListCertificatesInput{SortBy: types.SortByCreatedAt, SortOrder: types.SortOrderAscending}),
		"token of other key types":   withTokenOf(includes(types.Filters{KeyTypes: []types.KeyAlgorithm{types.KeyAlgorithmRsa2048}})),
		"token of another key usage": withTokenOf(includes(types.Filters{
			KeyUsage: []types.KeyUsageName{types.KeyUsageNameDigitalSignature},
		})),
		"token of another extended key usage": withTokenOf(includes(types.Filters{
			ExtendedKeyUsage: []types.ExtendedKeyUsageName{types.ExtendedKeyUsageNameTlsWebServerAuthentication},
		})),
	})
}
