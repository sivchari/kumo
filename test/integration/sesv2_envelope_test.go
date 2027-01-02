//go:build integration

package integration

import (
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sesv2"
	"github.com/aws/aws-sdk-go-v2/service/sesv2/types"
	"github.com/sivchari/golden"
)

func sesv2Headers(pairs ...string) []types.MessageHeader {
	headers := make([]types.MessageHeader, 0, len(pairs)/2)
	for i := 0; i+1 < len(pairs); i += 2 {
		headers = append(headers, types.MessageHeader{Name: aws.String(pairs[i]), Value: aws.String(pairs[i+1])})
	}

	return headers
}

func sesv2Tags(pairs ...string) []types.MessageTag {
	tags := make([]types.MessageTag, 0, len(pairs)/2)
	for i := 0; i+1 < len(pairs); i += 2 {
		tags = append(tags, types.MessageTag{Name: aws.String(pairs[i]), Value: aws.String(pairs[i+1])})
	}

	return tags
}

// Everything a request says about a message can be read from the sent list.
func TestSESv2_SendEmail_Envelope(t *testing.T) {
	client := newSESv2Client(t)

	since := time.Now()
	output, err := client.SendEmail(t.Context(), &sesv2.SendEmailInput{
		FromEmailAddress:               aws.String("envelope@sesv2.example.com"),
		FromEmailAddressIdentityArn:    aws.String("arn:aws:ses:us-east-1:000000000000:identity/example.com"),
		FeedbackForwardingEmailAddress: aws.String("bounce@example.com"),
		Destination:                    &types.Destination{ToAddresses: []string{"to@example.com"}},
		ReplyToAddresses:               []string{"reply@example.com", "reply2@example.com"},
		EmailTags:                      sesv2Tags("campaign", "spring"),
		ListManagementOptions: &types.ListManagementOptions{
			ContactListName: aws.String("list"),
			TopicName:       aws.String("news"),
		},
		Content: &types.EmailContent{Simple: &types.Message{
			Subject: &types.Content{Data: aws.String("Subject")},
			Body:    &types.Body{Text: &types.Content{Data: aws.String("Text body")}},
			Headers: sesv2Headers("List-Unsubscribe", "<https://example.com/u>", "X-Trace", "abc"),
			Attachments: []types.Attachment{{
				FileName:                aws.String("note.txt"),
				RawContent:              []byte("attached"),
				ContentType:             aws.String("text/plain"),
				ContentDisposition:      types.AttachmentContentDispositionAttachment,
				ContentDescription:      aws.String("a note"),
				ContentId:               aws.String("note-1"),
				ContentTransferEncoding: types.AttachmentContentTransferEncodingBase64,
			}},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t).Assert(t.Name(), sesv2SentEmail(t, output.MessageId, since))
}

// The tags and headers of a bulk entry take precedence over the default ones of
// the same name.
func TestSESv2_SendBulkEmail_Envelope(t *testing.T) {
	client := newSESv2Client(t)

	const name = "sesv2-bulk-envelope"

	createRenderingTemplate(t, client, name)

	since := time.Now()
	output, err := client.SendBulkEmail(t.Context(), &sesv2.SendBulkEmailInput{
		FromEmailAddress: aws.String("bulk-envelope@sesv2.example.com"),
		ReplyToAddresses: []string{"reply@example.com"},
		DefaultEmailTags: sesv2Tags("kept", "default", "replaced", "default"),
		DefaultContent: &types.BulkEmailContent{Template: &types.Template{
			TemplateName: aws.String(name),
			TemplateData: aws.String(`{"contact":{"name":"Default"}}`),
			Headers:      sesv2Headers("X-Kept", "default", "X-Replaced", "default"),
			Attachments: []types.Attachment{{
				FileName:   aws.String("terms.txt"),
				RawContent: []byte("terms"),
			}},
		}},
		BulkEmailEntries: []types.BulkEmailEntry{
			{
				Destination:        &types.Destination{ToAddresses: []string{"own@example.com"}},
				ReplacementTags:    sesv2Tags("replaced", "entry", "added", "entry"),
				ReplacementHeaders: sesv2Headers("x-replaced", "entry", "X-Added", "entry"),
			},
			{Destination: &types.Destination{ToAddresses: []string{"default@example.com"}}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	for i, label := range []string{"own", "default"} {
		golden.New(t, golden.WithIgnoreOrder(false)).
			Assert(t.Name()+"_"+label, sesv2SentEmail(t, output.BulkEmailEntryResults[i].MessageId, since))
	}
}
