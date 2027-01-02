//go:build integration

package integration

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ses"
	"github.com/aws/aws-sdk-go-v2/service/ses/types"
	"github.com/aws/aws-sdk-go-v2/service/sesv2"
	"github.com/sivchari/golden"
)

// A domain is verified, and gets a verification token and three DKIM tokens
// that stay the same.
func TestSES_VerifyDomain(t *testing.T) {
	client := newSESClient(t)
	ctx := t.Context()

	const (
		domain  = "domain.v1-identity.example.com"
		dkim    = "dkim.v1-identity.example.com"
		address = "someone@v1-identity.example.com"
	)

	t.Cleanup(func() {
		for _, name := range []string{domain, dkim, address} {
			_, _ = client.DeleteIdentity(context.Background(), &ses.DeleteIdentityInput{Identity: aws.String(name)})
		}
	})

	verified, err := client.VerifyDomainIdentity(ctx, &ses.VerifyDomainIdentityInput{Domain: aws.String(domain)})
	if err != nil {
		t.Fatal(err)
	}

	// VerifyDomainDkim adds a domain that is not yet an identity.
	signed, err := client.VerifyDomainDkim(ctx, &ses.VerifyDomainDkimInput{Domain: aws.String(dkim)})
	if err != nil {
		t.Fatal(err)
	}

	if len(signed.DkimTokens) != 3 {
		t.Fatalf("DKIM tokens = %v, want 3", signed.DkimTokens)
	}

	if _, err := client.VerifyEmailIdentity(ctx, &ses.VerifyEmailIdentityInput{EmailAddress: aws.String(address)}); err != nil {
		t.Fatal(err)
	}

	names := []string{domain, dkim, address, "missing.v1-identity.example.com"}

	attributes, err := client.GetIdentityVerificationAttributes(ctx, &ses.GetIdentityVerificationAttributesInput{Identities: names})
	if err != nil {
		t.Fatal(err)
	}

	if got := aws.ToString(attributes.VerificationAttributes[domain].VerificationToken); got == "" || got != aws.ToString(verified.VerificationToken) {
		t.Errorf("verification token = %q, want that of VerifyDomainIdentity %q", got, aws.ToString(verified.VerificationToken))
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata", "VerificationToken")).Assert(t.Name()+"_verification", attributes)

	dkimAttributes, err := client.GetIdentityDkimAttributes(ctx, &ses.GetIdentityDkimAttributesInput{Identities: names})
	if err != nil {
		t.Fatal(err)
	}

	if got := dkimAttributes.DkimAttributes[dkim].DkimTokens; !slices.Equal(got, signed.DkimTokens) {
		t.Errorf("DKIM tokens = %v, want %v", got, signed.DkimTokens)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata", "DkimTokens")).Assert(t.Name()+"_dkim", dkimAttributes)
}

// ListIdentities lists the identities of one type, in name order, a page at a
// time.
func TestSES_ListIdentitiesByType(t *testing.T) {
	client := newSESClient(t)
	ctx := t.Context()

	const suffix = ".v1-list.example.com"

	for _, domain := range []string{"b" + suffix, "a" + suffix} {
		if _, err := client.VerifyDomainIdentity(ctx, &ses.VerifyDomainIdentityInput{Domain: aws.String(domain)}); err != nil {
			t.Fatal(err)
		}
	}

	address := "person@c" + suffix
	if _, err := client.VerifyEmailIdentity(ctx, &ses.VerifyEmailIdentityInput{EmailAddress: aws.String(address)}); err != nil {
		t.Fatal(err)
	}

	for kind, want := range map[types.IdentityType][]string{
		types.IdentityTypeDomain:       {"a" + suffix, "b" + suffix},
		types.IdentityTypeEmailAddress: {address},
	} {
		var (
			got   []string
			token *string
		)

		for {
			out, err := client.ListIdentities(ctx, &ses.ListIdentitiesInput{IdentityType: kind, MaxItems: aws.Int32(1), NextToken: token})
			if err != nil {
				t.Fatal(err)
			}

			if len(out.Identities) > 1 {
				t.Fatalf("a page of one holds %d identities", len(out.Identities))
			}

			for _, identity := range out.Identities {
				if strings.HasSuffix(identity, suffix) {
					got = append(got, identity)
				}
			}

			if token = out.NextToken; token == nil {
				break
			}
		}

		if !slices.Equal(got, want) {
			t.Errorf("%s: %v, want %v", kind, got, want)
		}
	}
}

// The quota and the statistics count the recipients that mail was sent to.
func TestSES_SendQuotaAndStatistics(t *testing.T) {
	client := newSESClient(t)
	ctx := t.Context()

	quota := func() *ses.GetSendQuotaOutput {
		out, err := client.GetSendQuota(ctx, &ses.GetSendQuotaInput{})
		if err != nil {
			t.Fatal(err)
		}

		return out
	}
	attempts := func() int64 {
		out, err := client.GetSendStatistics(ctx, &ses.GetSendStatisticsInput{})
		if err != nil {
			t.Fatal(err)
		}

		var total int64
		for _, point := range out.SendDataPoints {
			total += point.DeliveryAttempts
		}

		return total
	}

	before, attemptsBefore := quota(), attempts()

	if _, err := newSESv2Client(t).SendEmail(ctx, &sesv2.SendEmailInput{
		FromEmailAddress: aws.String("quota@v1-quota.example.com"),
		Destination:      sesv2Destination("a@example.com", "b@example.com"),
		Content:          sesv2SimpleContent("s"),
	}); err != nil {
		t.Fatal(err)
	}

	after := quota()

	// Other tests send at the same time.
	if sent := after.SentLast24Hours - before.SentLast24Hours; sent < 2 {
		t.Errorf("SentLast24Hours grew by %v, want the 2 recipients", sent)
	}

	if grown := attempts() - attemptsBefore; grown < 2 {
		t.Errorf("DeliveryAttempts grew by %d, want the 2 recipients", grown)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata", "SentLast24Hours")).Assert(t.Name(), after)
}
