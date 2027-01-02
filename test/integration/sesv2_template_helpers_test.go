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

// A stored template may use the helpers of SES personalization; a template
// written into the request only substitutes values.
func TestSESv2_SendEmail_TemplateHelpers(t *testing.T) {
	client := newSESv2Client(t)
	ctx := t.Context()

	const name = "sesv2-template-helpers"

	createSESv2Template(t, client, name, &types.EmailTemplateContent{
		Subject: aws.String("{{{greeting}}}"),
		Text: aws.String("{{#if subscription}}\n{{#each subscription}}\n- {{interest}}\n{{/each}}\n" +
			"{{else}}\nno subscriptions\n{{/if}}\n"),
		Html: aws.String("{{#* inline \"fullName\"}}{{firstName}}{{#if lastName}} {{lastName}}{{/if}}{{/inline}}\n" +
			"<ul>{{#each friends}}<li>{{> fullName}}</li>{{/each}}</ul>"),
	})

	send := func(content *types.Template) (*sesv2.SendEmailOutput, error) {
		return client.SendEmail(ctx, &sesv2.SendEmailInput{
			FromEmailAddress: aws.String("helpers@sesv2.example.com"),
			Destination:      &types.Destination{ToAddresses: []string{"to@example.com"}},
			Content:          &types.EmailContent{Template: content},
		})
	}

	inline := &types.EmailTemplateContent{
		Subject: aws.String("Hi {{name}}"),
		Text:    aws.String("{{{name}}}"),
		Html:    aws.String("<p>{{name}}</p>"),
	}

	since := time.Now()

	for _, tt := range []struct {
		label   string
		content *types.Template
	}{
		{"stored", &types.Template{
			TemplateName: aws.String(name),
			TemplateData: aws.String(`{"greeting":"<Hi>",` +
				`"subscription":[{"interest":"Sports"},{"interest":"Travel"}],` +
				`"friends":[{"firstName":"Ada","lastName":"Lovelace"},{"firstName":"Bob","lastName":""}]}`),
		}},
		{"stored_else", &types.Template{
			TemplateName: aws.String(name),
			TemplateData: aws.String(`{"greeting":"Hi","friends":[]}`),
		}},
		{"inline", &types.Template{
			TemplateContent: inline,
			TemplateData:    aws.String(`{"name":"Ada"}`),
		}},
	} {
		output, err := send(tt.content)
		if err != nil {
			t.Fatalf("%s: %v", tt.label, err)
		}

		golden.New(t).Assert(t.Name()+"_"+tt.label, sesv2SentEmail(t, output.MessageId, since))
	}

	_, err := send(&types.Template{
		TemplateContent: &types.EmailTemplateContent{Subject: aws.String("{{#if name}}x{{/if}}")},
		TemplateData:    aws.String(`{"name":"Ada"}`),
	})
	assertAPIErrorCode(t, err, "BadRequestException")

	// Bulk sending takes inline content as well.
	bulk, err := client.SendBulkEmail(ctx, &sesv2.SendBulkEmailInput{
		FromEmailAddress: aws.String("helpers@sesv2.example.com"),
		DefaultContent: &types.BulkEmailContent{Template: &types.Template{
			TemplateContent: inline,
			TemplateData:    aws.String(`{"name":"Bulk"}`),
		}},
		BulkEmailEntries: []types.BulkEmailEntry{{Destination: &types.Destination{ToAddresses: []string{"to@example.com"}}}},
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t).Assert(t.Name()+"_bulk_inline", sesv2SentEmail(t, bulk.BulkEmailEntryResults[0].MessageId, since))
}
