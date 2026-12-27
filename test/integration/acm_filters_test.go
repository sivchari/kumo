//go:build integration

package integration

import (
	"context"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/acm"
	"github.com/aws/aws-sdk-go-v2/service/acm/types"
	"github.com/sivchari/golden"
)

// acmNamesOf walks every page of the list input describes and returns the
// domain names ending in suffix, without it, in the order of the list.
func acmNamesOf(t *testing.T, client *acm.Client, suffix string, input *acm.ListCertificatesInput) []string {
	t.Helper()

	names := []string{}
	paginator := acm.NewListCertificatesPaginator(client, input)

	for paginator.HasMorePages() {
		out, err := paginator.NextPage(t.Context())
		if err != nil {
			t.Fatal(err)
		}

		for _, cert := range out.CertificateSummaryList {
			if name, ok := strings.CutSuffix(aws.ToString(cert.DomainName), suffix); ok {
				names = append(names, name)
			}
		}
	}

	return names
}

func TestACM_ListCertificatesKeyTypesAndOrder(t *testing.T) {
	client := newACMClient(t)
	suffix := "." + uniqueName("zz-filter") + ".example.com"

	for _, certificate := range []struct {
		name      string
		algorithm types.KeyAlgorithm
	}{{"rsa", types.KeyAlgorithmRsa2048}, {"ec", types.KeyAlgorithmEcPrime256v1}} {
		out, err := client.RequestCertificate(t.Context(), &acm.RequestCertificateInput{
			DomainName:       aws.String(certificate.name + suffix),
			KeyAlgorithm:     certificate.algorithm,
			ValidationMethod: types.ValidationMethodEmail,
		})
		if err != nil {
			t.Fatal(err)
		}

		t.Cleanup(func() {
			_, _ = client.DeleteCertificate(context.Background(), &acm.DeleteCertificateInput{CertificateArn: out.CertificateArn})
		})
	}

	both := &types.Filters{KeyTypes: []types.KeyAlgorithm{types.KeyAlgorithmRsa2048, types.KeyAlgorithmEcPrime256v1}}
	sorted := func(order types.SortOrder) []string {
		return acmNamesOf(t, client, suffix, &acm.ListCertificatesInput{
			Includes: both, SortBy: types.SortByCreatedAt, SortOrder: order,
		})
	}

	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name(), map[string][]string{
		"1 no key types":   acmNamesOf(t, client, suffix, &acm.ListCertificatesInput{}),
		"2 both key types": acmNamesOf(t, client, suffix, &acm.ListCertificatesInput{Includes: both}),
		"3 ascending":      sorted(types.SortOrderAscending),
		"4 descending":     sorted(types.SortOrderDescending),
	})

	_, err := client.ListCertificates(t.Context(), &acm.ListCertificatesInput{SortBy: types.SortByCreatedAt})
	assertAPIErrorCode(t, err, "InvalidArgsException")
}
