//go:build integration

package integration

import (
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cognitoidentityprovider"
	"github.com/aws/aws-sdk-go-v2/service/cognitoidentityprovider/types"
	"github.com/sivchari/golden"
)

// TestCognito_Domains checks the domains of a pool: that each is of one pool,
// that a pool with one is not deleted, and that a deleted one is described as
// nothing.
func TestCognito_Domains(t *testing.T) {
	t.Parallel()

	client := newCognitoClient(t)
	ctx := t.Context()
	poolID := createCognitoPool(t, client, &cognitoidentityprovider.CreateUserPoolInput{})
	otherID := createCognitoPool(t, client, &cognitoidentityprovider.CreateUserPoolInput{})
	prefix := strings.ToLower(strings.ReplaceAll(poolID, "_", "-"))
	custom := prefix + ".example.com"

	describe := func(domain string) *types.DomainDescriptionType {
		t.Helper()

		out, err := client.DescribeUserPoolDomain(ctx, &cognitoidentityprovider.DescribeUserPoolDomainInput{
			Domain: aws.String(domain),
		})
		if err != nil {
			t.Fatal(err)
		}

		return out.DomainDescription
	}
	create := func(pool, domain string) error {
		_, err := client.CreateUserPoolDomain(ctx, &cognitoidentityprovider.CreateUserPoolDomainInput{
			UserPoolId: aws.String(pool), Domain: aws.String(domain),
		})

		return err
	}
	remove := func(domain string) {
		t.Helper()

		if _, err := client.DeleteUserPoolDomain(ctx, &cognitoidentityprovider.DeleteUserPoolDomainInput{
			UserPoolId: aws.String(poolID), Domain: aws.String(domain),
		}); err != nil {
			t.Fatal(err)
		}
	}

	if err := create(poolID, prefix); err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("UserPoolId", "Domain", "AWSAccountId", "CloudFrontDistribution")).
		Assert(t.Name()+"_describe", describe(prefix))

	assertAPIErrorCode(t, create(otherID, prefix), "InvalidParameterException")

	_, err := client.DeleteUserPool(ctx, &cognitoidentityprovider.DeleteUserPoolInput{UserPoolId: aws.String(poolID)})
	assertAPIErrorCode(t, err, "InvalidParameterException")

	made, err := client.CreateUserPoolDomain(ctx, &cognitoidentityprovider.CreateUserPoolDomainInput{
		UserPoolId: aws.String(poolID), Domain: aws.String(custom),
		CustomDomainConfig: &types.CustomDomainConfigType{CertificateArn: aws.String("arn:first")},
	})
	if err != nil || aws.ToString(made.CloudFrontDomain) == "" {
		t.Fatalf("custom domain = %+v, %v, want a distribution to point at", made, err)
	}

	if _, err := client.UpdateUserPoolDomain(ctx, &cognitoidentityprovider.UpdateUserPoolDomainInput{
		UserPoolId: aws.String(poolID), Domain: aws.String(custom),
		CustomDomainConfig: &types.CustomDomainConfigType{CertificateArn: aws.String("arn:second")},
	}); err != nil {
		t.Fatal(err)
	}

	if got := describe(custom).CustomDomainConfig; got == nil || aws.ToString(got.CertificateArn) != "arn:second" {
		t.Errorf("certificate = %+v, want the new one", got)
	}

	pool := describeCognitoPool(t, client, poolID)
	if aws.ToString(pool.Domain) != prefix || aws.ToString(pool.CustomDomain) != custom {
		t.Errorf("pool domains = %s and %s", aws.ToString(pool.Domain), aws.ToString(pool.CustomDomain))
	}

	remove(custom)
	remove(prefix)

	if got := describe(prefix); got.UserPoolId != nil || got.Status != "" {
		t.Errorf("deleted domain = %+v, want nothing", got)
	}
}
