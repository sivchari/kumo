//go:build integration

package integration

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/acm"
	"github.com/aws/aws-sdk-go-v2/service/acm/types"
	"github.com/aws/smithy-go"
	"github.com/sivchari/golden"
)

// TestACM_RequestIdempotency requests with an IdempotencyToken: repeating the
// token returns the certificate of the first request.
func TestACM_RequestIdempotency(t *testing.T) {
	client := newACMClient(t)

	request := func(token string) string {
		t.Helper()

		return aws.ToString(requestACMCertificate(t, client, &acm.RequestCertificateInput{
			DomainName:       aws.String("idempotent.acm.example.com"),
			IdempotencyToken: aws.String(token),
		}))
	}

	// A token stands for its certificate for an hour, longer than between runs
	// against one server, but not once the certificate is deleted.
	first := request("acm_token_1")

	if again := request("acm_token_1"); again != first {
		t.Errorf("the same token requested %s, want %s", again, first)
	}

	if other := request("acm_token_2"); other == first {
		t.Error("another token returned the certificate of the first")
	}
}

// TestACM_RequestCertificateRefusals records how requests the API reference
// does not allow are refused.
func TestACM_RequestCertificateRefusals(t *testing.T) {
	client := newACMClient(t)

	const domain = "refused.acm.example.com"

	// label is a domain name label of the longest length.
	label := strings.Repeat("a", 63)

	tooManyNames := make([]string, 0, 100)
	for i := range 100 {
		tooManyNames = append(tooManyNames, fmt.Sprintf("n%d.%s", i, domain))
	}

	var refusals []acmRefusal

	for _, c := range []struct {
		name   string
		change func(in *acm.RequestCertificateInput)
	}{
		{"not a domain name", func(in *acm.RequestCertificateInput) { in.DomainName = aws.String("not a domain!") }},
		{"a single label", func(in *acm.RequestCertificateInput) { in.DomainName = aws.String("localhost") }},
		{"DomainName over 64 characters", func(in *acm.RequestCertificateInput) { in.DomainName = aws.String(label + ".com") }},
		{"alternative name over 253 characters", func(in *acm.RequestCertificateInput) {
			in.SubjectAlternativeNames = []string{strings.Repeat(label+".", 4) + "com"}
		}},
		{"empty alternative name", func(in *acm.RequestCertificateInput) { in.SubjectAlternativeNames = []string{""} }},
		{"101 names", func(in *acm.RequestCertificateInput) { in.SubjectAlternativeNames = tooManyNames }},
		{"token over 32 characters", func(in *acm.RequestCertificateInput) { in.IdempotencyToken = aws.String(strings.Repeat("t", 33)) }},
		{"token with a hyphen", func(in *acm.RequestCertificateInput) { in.IdempotencyToken = aws.String("a-b") }},
		{"unknown ValidationMethod", func(in *acm.RequestCertificateInput) { in.ValidationMethod = "BOGUS" }},
		{"unknown transparency preference", func(in *acm.RequestCertificateInput) {
			in.Options = &types.CertificateOptions{CertificateTransparencyLoggingPreference: "BOGUS"}
		}},
		{"unknown Export", func(in *acm.RequestCertificateInput) { in.Options = &types.CertificateOptions{Export: "BOGUS"} }},
		{"unknown ManagedBy", func(in *acm.RequestCertificateInput) { in.ManagedBy = "BOGUS" }},
		{"validation domain of another name", func(in *acm.RequestCertificateInput) {
			in.DomainValidationOptions = []types.DomainValidationOption{
				{DomainName: aws.String("other.example.com"), ValidationDomain: aws.String("example.com")},
			}
		}},
		{"validation domain that is no superdomain", func(in *acm.RequestCertificateInput) {
			in.DomainValidationOptions = []types.DomainValidationOption{
				{DomainName: aws.String(domain), ValidationDomain: aws.String("cm.example.com")},
			}
		}},
		{"not a certificate authority ARN", func(in *acm.RequestCertificateInput) {
			in.CertificateAuthorityArn = aws.String("arn:aws:acm:us-east-1:000000000000:certificate/x")
		}},
	} {
		input := &acm.RequestCertificateInput{DomainName: aws.String(domain)}
		c.change(input)

		requested, err := client.RequestCertificate(t.Context(), input)
		if err == nil {
			deleteACMCertificateOnCleanup(t, client, requested.CertificateArn)
			t.Errorf("%s: requested", c.name)

			continue
		}

		var apiErr smithy.APIError
		if !errors.As(err, &apiErr) {
			t.Fatalf("%s: expected an API error, got %v", c.name, err)
		}

		refusals = append(refusals, acmRefusal{c.name, apiErr.ErrorCode(), apiErr.ErrorMessage()})
	}

	golden.New(t).Assert(t.Name(), refusals)
}
