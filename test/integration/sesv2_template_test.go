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

func createRenderingTemplate(t *testing.T, client *sesv2.Client, name string) {
	t.Helper()

	createSESv2Template(t, client, name, &types.EmailTemplateContent{
		Subject: aws.String("Hello {{contact.name}}"),
		Text:    aws.String("Welcome {{contact.name}}!"),
		Html:    aws.String("<p>{{contact.name}}</p>"),
	})
}

func TestSESv2_SendEmail_TemplateRendering(t *testing.T) {
	client := newSESv2Client(t)

	const (
		from = "rendering@sesv2.example.com"
		name = "sesv2-single-rendering"
	)

	createRenderingTemplate(t, client, name)

	since := time.Now()
	input := &sesv2.SendEmailInput{
		FromEmailAddress: aws.String(from),
		Destination:      &types.Destination{ToAddresses: []string{"recipient@example.com"}},
		Content: &types.EmailContent{Template: &types.Template{
			TemplateName: aws.String(name),
			TemplateData: aws.String(`{"contact":{"name":"Ada & Bob"}}`),
		}},
	}

	output, err := client.SendEmail(t.Context(), input)
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t).Assert(t.Name(), sesv2SentEmail(t, output.MessageId, since))

	sent := sesv2SentEmailsFrom(t, from)

	input.Content.Template.TemplateData = aws.String(`{"contact":{}}`)
	_, err = client.SendEmail(t.Context(), input)
	assertAPIErrorCode(t, err, "BadRequestException")

	input.Content.Template.TemplateName = aws.String("sesv2-no-such-template")
	_, err = client.SendEmail(t.Context(), input)
	assertAPIErrorCode(t, err, "NotFoundException")

	if got := sesv2SentEmailsFrom(t, from); got != sent {
		t.Errorf("refused messages are listed: %d messages, want %d", got, sent)
	}
}

func TestSESv2_SendBulkEmail_TemplateRendering(t *testing.T) {
	client := newSESv2Client(t)

	const (
		from = "bulk@sesv2.example.com"
		name = "sesv2-bulk-rendering"
		set  = "sesv2-bulk"
	)

	createRenderingTemplate(t, client, name)
	createSESv2ConfigurationSet(t, client, &sesv2.CreateConfigurationSetInput{ConfigurationSetName: aws.String(set)})

	entry := func(recipient, replacement string) types.BulkEmailEntry {
		e := types.BulkEmailEntry{Destination: &types.Destination{ToAddresses: []string{recipient}}}
		if replacement != "" {
			e.ReplacementEmailContent = &types.ReplacementEmailContent{
				ReplacementTemplate: &types.ReplacementTemplate{ReplacementTemplateData: aws.String(replacement)},
			}
		}

		return e
	}

	since := time.Now()
	sent := sesv2SentEmailsFrom(t, from)
	input := &sesv2.SendBulkEmailInput{
		FromEmailAddress:     aws.String(from),
		ConfigurationSetName: aws.String(set),
		DefaultContent: &types.BulkEmailContent{Template: &types.Template{
			TemplateName: aws.String(name),
			TemplateData: aws.String(`{"contact":{"name":"Default"}}`),
		}},
		BulkEmailEntries: []types.BulkEmailEntry{
			entry("replaced@example.com", `{"contact":{"name":"Ada"}}`),
			entry("broken@example.com", `{`),
			entry("default@example.com", ""),
			{Destination: &types.Destination{}},
			entry("other@example.com", `{"contact":{"name":"Bob"}}`),
			// An empty string is not the same as no replacement data.
			{
				Destination: &types.Destination{ToAddresses: []string{"empty@example.com"}},
				ReplacementEmailContent: &types.ReplacementEmailContent{
					ReplacementTemplate: &types.ReplacementTemplate{ReplacementTemplateData: aws.String("")},
				},
			},
			// An object without values takes the default data.
			entry("object@example.com", `{}`),
		},
	}

	output, err := client.SendBulkEmail(t.Context(), input)
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreOrder(false), golden.WithIgnoreFields("MessageId", "ResultMetadata")).
		Assert(t.Name()+"_results", output)

	results := output.BulkEmailEntryResults
	if len(results) != len(input.BulkEmailEntries) {
		t.Fatalf("%d results, want %d", len(results), len(input.BulkEmailEntries))
	}

	ids := map[string]bool{}

	for i, result := range results {
		id := aws.ToString(result.MessageId)
		if (id != "") != (result.Status == types.BulkEmailStatusSuccess) || ids[id] && id != "" {
			t.Errorf("entry %d: status %s with MessageId %q", i, result.Status, id)
		}

		ids[id] = true
	}

	for i, label := range map[int]string{0: "replaced", 2: "default", 4: "other", 6: "empty_object"} {
		golden.New(t).Assert(t.Name()+"_sent_"+label, sesv2SentEmail(t, results[i].MessageId, since))
	}

	if got := sesv2SentEmailsFrom(t, from); got != sent+4 {
		t.Errorf("%d messages listed, want only the 4 that succeeded", got-sent)
	}

	refused := func(change func(*sesv2.SendBulkEmailInput), code string) {
		changed := *input
		change(&changed)
		_, err := client.SendBulkEmail(t.Context(), &changed)
		assertAPIErrorCode(t, err, code)
	}

	refused(func(in *sesv2.SendBulkEmailInput) { in.BulkEmailEntries = []types.BulkEmailEntry{} }, "BadRequestException")
	refused(func(in *sesv2.SendBulkEmailInput) { in.DefaultContent = &types.BulkEmailContent{} }, "BadRequestException")
	refused(func(in *sesv2.SendBulkEmailInput) {
		in.DefaultContent = &types.BulkEmailContent{Template: &types.Template{
			TemplateName: aws.String("sesv2-no-such-template"),
		}}
	}, "NotFoundException")
}
