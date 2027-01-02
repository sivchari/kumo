//go:build integration

package integration

import (
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ses"
	"github.com/aws/aws-sdk-go-v2/service/ses/types"
	"github.com/sivchari/golden"
)

func TestSES_SendEmail_Envelope(t *testing.T) {
	client := newSESClient(t)
	ctx := t.Context()

	const sender = "envelope@v1.ses.example.com"

	since := time.Now()
	message := &types.Message{
		Subject: &types.Content{Data: aws.String("Subject")},
		Body:    &types.Body{Text: &types.Content{Data: aws.String("Text body")}},
	}
	tags := []types.MessageTag{{Name: aws.String("campaign"), Value: aws.String("spring")}}

	simple, err := client.SendEmail(ctx, &ses.SendEmailInput{
		Source:           aws.String(sender),
		Destination:      &types.Destination{ToAddresses: []string{"to@example.com"}},
		ReplyToAddresses: []string{"reply@example.com"},
		Tags:             tags,
		Message:          message,
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t).Assert(t.Name()+"_simple", sesMailboxEmail(t, sender, simple.MessageId, since))

	raw, err := client.SendRawEmail(ctx, &ses.SendRawEmailInput{
		Source:       aws.String(sender),
		Destinations: []string{"to@example.com"},
		Tags:         tags,
		RawMessage:   &types.RawMessage{Data: []byte("Subject: Raw\r\n\r\nbody")},
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t).Assert(t.Name()+"_raw", sesMailboxEmail(t, sender, raw.MessageId, since))

	sent := len(sesMailbox(t, sender))

	_, err = client.SendEmail(ctx, &ses.SendEmailInput{
		Source:      aws.String(sender),
		Destination: &types.Destination{},
		Message:     message,
	})
	assertAPIErrorCode(t, err, "InvalidParameterValue")

	if got := len(sesMailbox(t, sender)); got != sent {
		t.Errorf("a message without recipients is in the mailbox")
	}
}
