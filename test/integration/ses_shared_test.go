//go:build integration

package integration

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ses"
	"github.com/aws/aws-sdk-go-v2/service/ses/types"
	"github.com/aws/aws-sdk-go-v2/service/sesv2"
	sesv2types "github.com/aws/aws-sdk-go-v2/service/sesv2/types"
	"github.com/sivchari/golden"
)

// SES v1 and v2 act on one account: what one API writes the other reads.
func TestSES_SharedIdentities(t *testing.T) {
	v1 := newSESClient(t)
	v2 := newSESv2Client(t)
	ctx := t.Context()

	const (
		fromV1 = "identity-v1@shared.ses.example.com"
		fromV2 = "identity-v2@shared.ses.example.com"
	)

	if _, err := v1.VerifyEmailIdentity(ctx, &ses.VerifyEmailIdentityInput{EmailAddress: aws.String(fromV1)}); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = v1.DeleteIdentity(context.Background(), &ses.DeleteIdentityInput{Identity: aws.String(fromV1)})
	})
	createSESv2Identity(t, v2, fromV2)

	got, err := v2.GetEmailIdentity(ctx, &sesv2.GetEmailIdentityInput{EmailIdentity: aws.String(fromV1)})
	if err != nil || !got.VerifiedForSendingStatus {
		t.Errorf("SES v2 does not read the identity verified by v1 as verified: %v", err)
	}

	_, err = v2.CreateEmailIdentity(ctx, &sesv2.CreateEmailIdentityInput{EmailIdentity: aws.String(fromV1)})
	assertAPIErrorCode(t, err, "AlreadyExistsException")

	list, err := v1.ListIdentities(ctx, &ses.ListIdentitiesInput{})
	if err != nil {
		t.Fatal(err)
	}

	if !slices.Contains(list.Identities, fromV2) {
		t.Errorf("SES v1 does not list the identity created by v2: %v", list.Identities)
	}

	attributes, err := v1.GetIdentityVerificationAttributes(ctx, &ses.GetIdentityVerificationAttributesInput{
		Identities: []string{fromV2},
	})
	if err != nil {
		t.Fatal(err)
	}

	if got := attributes.VerificationAttributes[fromV2].VerificationStatus; got != types.VerificationStatusSuccess {
		t.Errorf("SES v1 reads the identity created by v2 as %q", got)
	}

	if _, err := v1.DeleteIdentity(ctx, &ses.DeleteIdentityInput{Identity: aws.String(fromV2)}); err != nil {
		t.Fatal(err)
	}

	_, err = v2.GetEmailIdentity(ctx, &sesv2.GetEmailIdentityInput{EmailIdentity: aws.String(fromV2)})
	assertAPIErrorCode(t, err, "NotFoundException")
}

func TestSES_SharedMail(t *testing.T) {
	v1 := newSESClient(t)
	v2 := newSESv2Client(t)
	ctx := t.Context()

	const (
		named  = "named@shared.ses.example.com"
		fromV2 = "mail-v2@shared.ses.example.com"
	)

	since := time.Now()

	sentByV1, err := v1.SendEmail(ctx, &ses.SendEmailInput{
		Source:      aws.String("Named Sender <" + named + ">"),
		Destination: &types.Destination{ToAddresses: []string{"to@example.com"}, BccAddresses: []string{"bcc@example.com"}},
		Message: &types.Message{
			Subject: &types.Content{Data: aws.String("From v1")},
			Body:    &types.Body{Text: &types.Content{Data: aws.String("v1 body")}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	sentByV2, err := v2.SendEmail(ctx, &sesv2.SendEmailInput{
		FromEmailAddress: aws.String(fromV2),
		Destination:      &sesv2types.Destination{ToAddresses: []string{"to@example.com"}, CcAddresses: []string{"cc@example.com"}},
		Content: &sesv2types.EmailContent{Simple: &sesv2types.Message{
			Subject: &sesv2types.Content{Data: aws.String("From v2")},
			Body:    &sesv2types.Body{Html: &sesv2types.Content{Data: aws.String("<p>v2</p>")}},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t).Assert(t.Name()+"_v1_in_v2", sesv2SentEmail(t, sentByV1.MessageId, since))
	golden.New(t).Assert(t.Name()+"_v2_in_v1", sesMailboxEmail(t, fromV2, sentByV2.MessageId, since))

	holds := func(query string) bool {
		return slices.ContainsFunc(sesMailbox(t, query), func(email map[string]any) bool {
			return email["messageId"] == aws.ToString(sentByV1.MessageId)
		})
	}

	// The mailbox is searched by address, however the sender was written. The
	// case of a domain does not matter, that of the part before it does.
	for query, want := range map[string]bool{
		named:                           true,
		"Named Sender <" + named + ">":  true,
		"named@SHARED.ses.example.com":  true,
		"Named@shared.ses.example.com":  false,
		"named@other.ses.example.com":   false,
		"Named Sender <" + fromV2 + ">": false,
	} {
		if got := holds(query); got != want {
			t.Errorf("mailbox of %q holds the message: %t, want %t", query, got, want)
		}
	}

	// An empty mailbox is an empty list, not null.
	if emails := sesMailbox(t, "nobody@shared.ses.example.com"); emails == nil || len(emails) != 0 {
		t.Errorf("empty mailbox: %#v", emails)
	}
}
