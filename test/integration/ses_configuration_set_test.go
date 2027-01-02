//go:build integration

package integration

import (
	"net/http"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ses"
	"github.com/aws/aws-sdk-go-v2/service/ses/types"
	"github.com/aws/aws-sdk-go-v2/service/sesv2"
	sesv2types "github.com/aws/aws-sdk-go-v2/service/sesv2/types"
)

// A message that names a configuration set is refused, and not recorded, if the
// set does not exist or does not send.
func TestSES_ConfigurationSetOfMessage(t *testing.T) {
	v1 := newSESClient(t)
	v2 := newSESv2Client(t)
	ctx := t.Context()

	const (
		from    = "sets@configuration.ses.example.com"
		paused  = "ses-paused"
		enabled = "ses-enabled"
		missing = "ses-no-such-set"
		name    = "ses-configuration-template"
	)

	createSESv2ConfigurationSet(t, v2, &sesv2.CreateConfigurationSetInput{
		ConfigurationSetName: aws.String(paused),
		SendingOptions:       &sesv2types.SendingOptions{SendingEnabled: false},
	})
	createSESv2ConfigurationSet(t, v2, &sesv2.CreateConfigurationSetInput{
		ConfigurationSetName: aws.String(enabled),
		SendingOptions:       &sesv2types.SendingOptions{SendingEnabled: true},
	})
	createRenderingTemplate(t, v2, name)

	recipient := []string{"to@example.com"}
	single := func(set string) error {
		_, err := v2.SendEmail(ctx, &sesv2.SendEmailInput{
			FromEmailAddress:     aws.String(from),
			ConfigurationSetName: aws.String(set),
			Destination:          &sesv2types.Destination{ToAddresses: recipient},
			Content:              &sesv2types.EmailContent{Raw: &sesv2types.RawMessage{Data: []byte("Subject: s\r\n\r\nb")}},
		})

		return err
	}
	bulk := func(set string) error {
		_, err := v2.SendBulkEmail(ctx, &sesv2.SendBulkEmailInput{
			FromEmailAddress:     aws.String(from),
			ConfigurationSetName: aws.String(set),
			DefaultContent: &sesv2types.BulkEmailContent{Template: &sesv2types.Template{
				TemplateName: aws.String(name),
				TemplateData: aws.String(`{"contact":{"name":"Ada"}}`),
			}},
			BulkEmailEntries: []sesv2types.BulkEmailEntry{{Destination: &sesv2types.Destination{ToAddresses: recipient}}},
		})

		return err
	}
	queryAPI := func(set string) error {
		_, err := v1.SendEmail(ctx, &ses.SendEmailInput{
			Source:               aws.String(from),
			ConfigurationSetName: aws.String(set),
			Destination:          &types.Destination{ToAddresses: recipient},
			Message: &types.Message{
				Subject: &types.Content{Data: aws.String("s")},
				Body:    &types.Body{Text: &types.Content{Data: aws.String("b")}},
			},
		})

		return err
	}
	queryAPIRaw := func(set string) error {
		_, err := v1.SendRawEmail(ctx, &ses.SendRawEmailInput{
			Source:               aws.String(from),
			ConfigurationSetName: aws.String(set),
			Destinations:         recipient,
			RawMessage:           &types.RawMessage{Data: []byte("Subject: s\r\n\r\nb")},
		})

		return err
	}

	for _, send := range []func(string) error{single, bulk, queryAPI, queryAPIRaw} {
		if err := send(enabled); err != nil {
			t.Fatal(err)
		}
	}

	sent := len(sesMailbox(t, from))

	for _, send := range []func(string) error{single, bulk} {
		err := send(missing)
		assertAPIErrorCode(t, err, "NotFoundException")
		assertHTTPStatus(t, err, http.StatusNotFound)

		err = send(paused)
		assertAPIErrorCode(t, err, "SendingPausedException")
		assertHTTPStatus(t, err, http.StatusBadRequest)
	}

	for _, send := range []func(string) error{queryAPI, queryAPIRaw} {
		assertAPIErrorCode(t, send(missing), "ConfigurationSetDoesNotExist")
		assertAPIErrorCode(t, send(paused), "ConfigurationSetSendingPausedException")
	}

	if got := len(sesMailbox(t, from)); got != sent {
		t.Errorf("%d refused messages are in the mailbox", got-sent)
	}
}
