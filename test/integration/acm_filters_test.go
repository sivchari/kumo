//go:build integration

package integration

import (
	"crypto/x509"
	"slices"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/acm"
	"github.com/aws/aws-sdk-go-v2/service/acm/types"
	"github.com/sivchari/golden"
)

// acmListed walks every page of the list input describes and returns the names
// of the certificates in names, which maps ARNs to them, in the order of the
// list. Certificates other tests left are skipped.
func acmListed(t *testing.T, client *acm.Client, names map[string]string, input *acm.ListCertificatesInput) []string {
	t.Helper()

	listed := []string{}
	paginator := acm.NewListCertificatesPaginator(client, input)

	for paginator.HasMorePages() {
		out, err := paginator.NextPage(t.Context())
		if err != nil {
			t.Fatal(err)
		}

		for _, cert := range out.CertificateSummaryList {
			if name, ok := names[aws.ToString(cert.CertificateArn)]; ok {
				listed = append(listed, name)
			}
		}
	}

	return listed
}

func TestACM_ListCertificatesKeyTypesAndOrder(t *testing.T) {
	client := newACMClient(t)
	names := map[string]string{}

	request := func(name string, algorithm types.KeyAlgorithm) {
		arn := requestACMCertificate(t, client, &acm.RequestCertificateInput{
			DomainName:       aws.String("key-types.acm.example.com"),
			KeyAlgorithm:     algorithm,
			ValidationMethod: types.ValidationMethodEmail,
		})
		names[aws.ToString(arn)] = name
	}

	request("1 RSA_2048", types.KeyAlgorithmRsa2048)
	request("2 EC_prime256v1", types.KeyAlgorithmEcPrime256v1)

	imported := func(name string, bits int) {
		material := newACMMaterial(t, acmRSAKey(t, bits), &x509.Certificate{})
		names[aws.ToString(importACMCertificate(t, client, material))] = name
	}

	imported("3 RSA_1024", 1024)
	imported("4 RSA_3072", 3072)

	keyTypes := func(algorithms ...types.KeyAlgorithm) *types.Filters {
		return &types.Filters{KeyTypes: algorithms}
	}
	listed := func(input *acm.ListCertificatesInput) []string {
		return acmListed(t, client, names, input)
	}
	sorted := func(order types.SortOrder) []string {
		return listed(&acm.ListCertificatesInput{
			Includes: keyTypes(types.KeyAlgorithmRsa2048, types.KeyAlgorithmEcPrime256v1),
			SortBy:   types.SortByCreatedAt, SortOrder: order,
		})
	}
	unordered := func(values []string) []string {
		slices.Sort(values)

		return values
	}

	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name(), map[string][]string{
		"1 no key types": unordered(listed(&acm.ListCertificatesInput{Includes: &types.Filters{}})),
		"2 RSA_3072":     listed(&acm.ListCertificatesInput{Includes: keyTypes(types.KeyAlgorithmRsa3072)}),
		"3 ascending":    sorted(types.SortOrderAscending),
		"4 descending":   sorted(types.SortOrderDescending),
		"5 no sort": listed(&acm.ListCertificatesInput{
			Includes: keyTypes(types.KeyAlgorithmRsa2048, types.KeyAlgorithmEcPrime256v1),
		}),
	})
}

func TestACM_ListCertificatesUsages(t *testing.T) {
	client := newACMClient(t)
	key := newECDSAKey(t)
	names := map[string]string{}

	imported := func(name string, material acmMaterial) {
		names[aws.ToString(importACMCertificate(t, client, material))] = name
	}

	signing := acmSigningTemplate()
	custom := &x509.Certificate{UnknownExtKeyUsage: signing.UnknownExtKeyUsage}
	signing.UnknownExtKeyUsage = nil

	imported("signing", newACMMaterial(t, key, signing))
	imported("custom", newACMMaterial(t, key, custom))
	imported("bare", newACMMaterial(t, key, &x509.Certificate{}))

	requested := requestACMCertificate(t, client, &acm.RequestCertificateInput{
		DomainName:   aws.String("usages.acm.example.com"),
		KeyAlgorithm: types.KeyAlgorithmEcPrime256v1,
	})
	names[aws.ToString(requested)] = "requested"

	listed := map[string][]string{}

	for name, filters := range map[string]types.Filters{
		"no usage named":        {},
		"key usage":             {KeyUsage: []types.KeyUsageName{types.KeyUsageNameNonRepudation}},
		"either key usage":      {KeyUsage: []types.KeyUsageName{types.KeyUsageNameDigitalSignature, types.KeyUsageNameCrlSigning}},
		"custom key usage":      {KeyUsage: []types.KeyUsageName{types.KeyUsageNameCustom}},
		"server authentication": {ExtendedKeyUsage: []types.ExtendedKeyUsageName{types.ExtendedKeyUsageNameTlsWebServerAuthentication}},
		"no extended key usage": {ExtendedKeyUsage: []types.ExtendedKeyUsageName{types.ExtendedKeyUsageNameNone}},
		"custom usage":          {ExtendedKeyUsage: []types.ExtendedKeyUsageName{types.ExtendedKeyUsageNameCustom}},
		"both fields": {
			KeyUsage:         []types.KeyUsageName{types.KeyUsageNameDigitalSignature},
			ExtendedKeyUsage: []types.ExtendedKeyUsageName{types.ExtendedKeyUsageNameCodeSigning},
		},
		"any key usage": {KeyUsage: []types.KeyUsageName{types.KeyUsageNameAny}},
		"any extended key usage": {ExtendedKeyUsage: []types.ExtendedKeyUsageName{
			types.ExtendedKeyUsageNameCodeSigning, types.ExtendedKeyUsageNameAny,
		}},
		"any of one field only": {
			KeyUsage:         []types.KeyUsageName{types.KeyUsageNameAny},
			ExtendedKeyUsage: []types.ExtendedKeyUsageName{types.ExtendedKeyUsageNameCodeSigning},
		},
	} {
		filters.KeyTypes = []types.KeyAlgorithm{types.KeyAlgorithmEcPrime256v1}
		listed[name] = acmListed(t, client, names, &acm.ListCertificatesInput{Includes: &filters})
	}

	golden.New(t).Assert(t.Name(), listed)
}
