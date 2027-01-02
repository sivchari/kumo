//go:build integration

package integration

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ses"
	"github.com/aws/aws-sdk-go-v2/service/ses/types"
	"github.com/sivchari/golden"
)

func newSESClient(t *testing.T) *ses.Client {
	t.Helper()

	return ses.NewFromConfig(awsConfig(t), func(o *ses.Options) {
		o.BaseEndpoint = aws.String(testEndpoint())
	})
}

// sesMailbox returns the messages kumo lists for the SES v1 sender.
func sesMailbox(t *testing.T, sender string) []map[string]any {
	t.Helper()

	resp, err := http.Get(testEndpoint() + "/_aws/ses?email=" + url.QueryEscape(sender))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("mailbox answered %d", resp.StatusCode)
	}

	var emails []map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&emails); err != nil {
		t.Fatal(err)
	}

	return emails
}

// sesMailboxEmail returns the message of messageID in the mailbox of sender
// without the values that differ between runs, after checking that it was sent
// after since.
func sesMailboxEmail(t *testing.T, sender string, messageID *string, since time.Time) map[string]any {
	t.Helper()

	for _, email := range sesMailbox(t, sender) {
		if email["messageId"] != aws.ToString(messageID) {
			continue
		}

		assertSentSince(t, email["sentAt"], since)
		delete(email, "messageId")
		delete(email, "sentAt")

		return email
	}

	t.Fatalf("message %q is not in the mailbox of %s", aws.ToString(messageID), sender)

	return nil
}

func TestSES_Identities(t *testing.T) {
	client := newSESClient(t)
	ctx := t.Context()

	const (
		first   = "a-identity@ses.example.com"
		second  = "b-identity@ses.example.com"
		unknown = "unknown@ses.example.com"
	)

	for _, address := range []string{second, first} {
		if _, err := client.VerifyEmailIdentity(ctx, &ses.VerifyEmailIdentityInput{EmailAddress: aws.String(address)}); err != nil {
			t.Fatal(err)
		}

		t.Cleanup(func() {
			_, _ = client.DeleteIdentity(context.Background(), &ses.DeleteIdentityInput{Identity: aws.String(address)})
		})
	}

	_, err := client.VerifyEmailIdentity(ctx, &ses.VerifyEmailIdentityInput{EmailAddress: aws.String("")})
	assertAPIErrorCode(t, err, "InvalidParameterValue")

	// state returns which of the two are listed, in the listed order, and how
	// each address is said to be verified.
	state := func() map[string]any {
		list, err := client.ListIdentities(ctx, &ses.ListIdentitiesInput{})
		if err != nil {
			t.Fatal(err)
		}

		listed := slices.DeleteFunc(list.Identities, func(id string) bool { return id != first && id != second })

		attributes, err := client.GetIdentityVerificationAttributes(ctx, &ses.GetIdentityVerificationAttributesInput{
			Identities: []string{first, second, unknown},
		})
		if err != nil {
			t.Fatal(err)
		}

		return map[string]any{"listed": listed, "attributes": attributes.VerificationAttributes}
	}

	g := golden.New(t, golden.WithIgnoreOrder(false))
	g.Assert(t.Name()+"_verified", state())

	if _, err := client.DeleteIdentity(ctx, &ses.DeleteIdentityInput{Identity: aws.String(first)}); err != nil {
		t.Fatal(err)
	}

	g.Assert(t.Name()+"_after_delete", state())
}

func TestSES_SendEmail(t *testing.T) {
	client := newSESClient(t)

	const (
		sender = "send@ses.example.com"
		other  = "other@ses.example.com"
	)

	since := time.Now()
	send := func(source string) *ses.SendEmailOutput {
		output, err := client.SendEmail(t.Context(), &ses.SendEmailInput{
			Source: aws.String(source),
			Destination: &types.Destination{
				ToAddresses:  []string{"to@example.com", "second@example.com"},
				CcAddresses:  []string{"cc@example.com"},
				BccAddresses: []string{"bcc@example.com"},
			},
			Message: &types.Message{
				Subject: &types.Content{Data: aws.String("Subject")},
				Body: &types.Body{
					Text: &types.Content{Data: aws.String("Text body")},
					Html: &types.Content{Data: aws.String("<p>HTML body</p>")},
				},
			},
		})
		if err != nil {
			t.Fatal(err)
		}

		return output
	}

	output := send(sender)
	send(other)

	golden.New(t).Assert(t.Name(), sesMailboxEmail(t, sender, output.MessageId, since))

	for _, email := range sesMailbox(t, sender) {
		if email["source"] != sender {
			t.Errorf("mailbox of %s holds a message of %v", sender, email["source"])
		}
	}

	resp, err := http.Get(testEndpoint() + "/_aws/ses")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("mailbox without a sender answered %d, want 400", resp.StatusCode)
	}
}

func TestSES_SendRawEmail(t *testing.T) {
	client := newSESClient(t)

	tests := []struct {
		name         string
		source       string
		destinations []string
		sender       string
		message      string
	}{
		{
			name:   "headers",
			sender: "header@ses.example.com",
			message: "From: Sender <header@ses.example.com>\r\n" +
				"To: To Person <to@example.com>\r\n" +
				"Cc: cc@example.com\r\n" +
				"Bcc: bcc@example.com\r\n" +
				"Subject: Alternative\r\n" +
				"Content-Type: multipart/alternative; boundary=sep\r\n" +
				"\r\n" +
				"--sep\r\nContent-Type: text/plain\r\n\r\nText part\r\n" +
				"--sep\r\nContent-Type: text/html\r\n\r\n<p>HTML part</p>\r\n" +
				"--sep--\r\n",
		},
		{
			name:    "encoded_and_nested",
			sender:  "encoded@ses.example.com",
			message: encodedMessage("encoded@ses.example.com"),
		},
		{
			name:         "envelope_over_headers",
			source:       "envelope@ses.example.com",
			destinations: []string{"recipient@example.com"},
			sender:       "envelope@ses.example.com",
			message: "From: header@ses.example.com\r\n" +
				"To: header@example.com\r\n" +
				"Subject: Plain\r\n" +
				"\r\n" +
				"Plain body",
		},
	}

	for _, tt := range tests {
		since := time.Now()
		input := &ses.SendRawEmailInput{
			Destinations: tt.destinations,
			RawMessage:   &types.RawMessage{Data: []byte(tt.message)},
		}

		if tt.source != "" {
			input.Source = aws.String(tt.source)
		}

		output, err := client.SendRawEmail(t.Context(), input)
		if err != nil {
			t.Fatalf("%s: %v", tt.name, err)
		}

		golden.New(t).Assert(t.Name()+"_"+tt.name, sesMailboxEmail(t, tt.sender, output.MessageId, since))
	}
}
