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

func TestACM_ListCertificatesRefusals(t *testing.T) {
	client := newACMClient(t)
	refusal := func(input *acm.ListCertificatesInput) pageSizeRefusal {
		_, err := client.ListCertificates(t.Context(), input)

		return pageSizeRefusalOf(t, err)
	}

	golden.New(t).Assert(t.Name(), map[string]pageSizeRefusal{
		"1 MaxItems 0":    refusal(&acm.ListCertificatesInput{MaxItems: aws.Int32(0)}),
		"2 MaxItems 1001": refusal(&acm.ListCertificatesInput{MaxItems: aws.Int32(1001)}),
		"3 broken token":  refusal(&acm.ListCertificatesInput{NextToken: aws.String("!!!!")}),
	})
}
