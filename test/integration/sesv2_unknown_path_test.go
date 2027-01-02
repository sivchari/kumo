//go:build integration

package integration

import (
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sesv2"
)

// An operation that kumo does not have is answered as SES, not by S3, whose
// XML the SDK of SES cannot read.
func TestSESv2_UnknownOperation(t *testing.T) {
	client := newSESv2Client(t)
	ctx := t.Context()

	_, err := client.ListContacts(ctx, &sesv2.ListContactsInput{ContactListName: aws.String("sesv2-unknown")})
	assertAPIErrorCode(t, err, "BadRequestException")

	_, err = client.GetDedicatedIps(ctx, &sesv2.GetDedicatedIpsInput{})
	assertAPIErrorCode(t, err, "BadRequestException")

	_, err = client.CreateEmailIdentityPolicy(ctx, &sesv2.CreateEmailIdentityPolicyInput{
		EmailIdentity: aws.String("unknown.sesv2.example.com"),
		PolicyName:    aws.String("p"),
		Policy:        aws.String("{}"),
	})
	assertAPIErrorCode(t, err, "BadRequestException")
}
