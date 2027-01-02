//go:build integration

package integration

import (
	"context"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sesv2"
	"github.com/aws/aws-sdk-go-v2/service/sesv2/types"
	"github.com/sivchari/golden"
)

// GetAccount tells the quota and counts what was sent against it.
func TestSESv2_GetAccount(t *testing.T) {
	client := newSESv2Client(t)
	ctx := t.Context()

	before, err := client.GetAccount(ctx, &sesv2.GetAccountInput{})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := client.SendEmail(ctx, &sesv2.SendEmailInput{
		FromEmailAddress: aws.String("quota@account.sesv2.example.com"),
		Destination:      &types.Destination{ToAddresses: []string{"a@example.com", "b@example.com"}},
		Content:          &types.EmailContent{Simple: &types.Message{Subject: &types.Content{Data: aws.String("s")}, Body: &types.Body{}}},
	}); err != nil {
		t.Fatal(err)
	}

	after, err := client.GetAccount(ctx, &sesv2.GetAccountInput{})
	if err != nil {
		t.Fatal(err)
	}

	// Other tests send at the same time.
	if sent := after.SendQuota.SentLast24Hours - before.SendQuota.SentLast24Hours; sent < 2 {
		t.Errorf("SentLast24Hours grew by %v, want the 2 recipients", sent)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata", "SentLast24Hours", "SuppressionAttributes")).Assert(t.Name(), after)
}

// The reasons for which the account suppresses addresses can be replaced, by
// none as well.
func TestSESv2_PutAccountSuppressionAttributes(t *testing.T) {
	client := newSESv2Client(t)
	ctx := t.Context()

	reasons := func() []types.SuppressionListReason {
		account, err := client.GetAccount(ctx, &sesv2.GetAccountInput{})
		if err != nil {
			t.Fatal(err)
		}

		return account.SuppressionAttributes.SuppressedReasons
	}

	for _, want := range [][]types.SuppressionListReason{
		{types.SuppressionListReasonBounce},
		{},
		{types.SuppressionListReasonBounce, types.SuppressionListReasonComplaint},
	} {
		if _, err := client.PutAccountSuppressionAttributes(ctx, &sesv2.PutAccountSuppressionAttributesInput{
			SuppressedReasons: want,
		}); err != nil {
			t.Fatal(err)
		}

		if got := reasons(); len(got) != len(want) {
			t.Errorf("SuppressedReasons = %v, want %v", got, want)
		}
	}
}

// Addresses can be put on the suppression list, read and taken off.
func TestSESv2_SuppressedDestinations(t *testing.T) {
	client := newSESv2Client(t)
	ctx := t.Context()

	const (
		bounced   = "bounced@suppression.sesv2.example.com"
		complaint = "complaint@suppression.sesv2.example.com"
	)

	for address, reason := range map[string]types.SuppressionListReason{
		bounced:   types.SuppressionListReasonBounce,
		complaint: types.SuppressionListReasonComplaint,
	} {
		if _, err := client.PutSuppressedDestination(ctx, &sesv2.PutSuppressedDestinationInput{
			EmailAddress: aws.String(address), Reason: reason,
		}); err != nil {
			t.Fatal(err)
		}

		t.Cleanup(func() {
			_, _ = client.DeleteSuppressedDestination(context.Background(), &sesv2.DeleteSuppressedDestinationInput{
				EmailAddress: aws.String(address),
			})
		})
	}

	got, err := client.GetSuppressedDestination(ctx, &sesv2.GetSuppressedDestinationInput{EmailAddress: aws.String(bounced)})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata", "LastUpdateTime")).Assert(t.Name()+"_get", got)

	listed, err := client.ListSuppressedDestinations(ctx, &sesv2.ListSuppressedDestinationsInput{
		Reasons: []types.SuppressionListReason{types.SuppressionListReasonComplaint},
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata", "LastUpdateTime")).Assert(t.Name()+"_list", listed)

	if _, err := client.DeleteSuppressedDestination(ctx, &sesv2.DeleteSuppressedDestinationInput{
		EmailAddress: aws.String(bounced),
	}); err != nil {
		t.Fatal(err)
	}

	_, err = client.GetSuppressedDestination(ctx, &sesv2.GetSuppressedDestinationInput{EmailAddress: aws.String(bounced)})
	assertAPIErrorCode(t, err, "NotFoundException")
}
