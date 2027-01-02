//go:build integration

package integration

import (
	"bytes"
	"context"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ses"
	"github.com/aws/aws-sdk-go-v2/service/sesv2"
	"github.com/sivchari/golden"
)

// The configuration set commands and delete-email-identity of SES v2.
func TestCLI_SESv2_ConfigurationSetCommands(t *testing.T) {
	const (
		set      = "sesv2-cli-set"
		identity = "delete@cli.sesv2.example.com"
	)

	client := newSESv2Client(t)
	t.Cleanup(func() {
		_, _ = client.DeleteConfigurationSet(context.Background(), &sesv2.DeleteConfigurationSetInput{
			ConfigurationSetName: aws.String(set),
		})
	})

	runCLI(t, "sesv2", "create-configuration-set", "--configuration-set-name", set,
		"--sending-options", `{"SendingEnabled":true}`,
		"--delivery-options", `{"TlsPolicy":"REQUIRE"}`)

	g := golden.New(t, golden.WithIgnoreFields("ResultMetadata"))
	g.Assert(t.Name()+"_get", runCLI(t, "sesv2", "get-configuration-set", "--configuration-set-name", set))

	if list := runCLI(t, "sesv2", "list-configuration-sets"); !bytes.Contains(list, []byte(`"`+set+`"`)) {
		t.Errorf("list-configuration-sets does not list %s: %s", set, list)
	}

	runCLI(t, "sesv2", "delete-configuration-set", "--configuration-set-name", set)

	_, err := client.GetConfigurationSet(t.Context(), &sesv2.GetConfigurationSetInput{ConfigurationSetName: aws.String(set)})
	assertAPIErrorCode(t, err, "NotFoundException")

	createSESv2Identity(t, client, identity)
	runCLI(t, "sesv2", "delete-email-identity", "--email-identity", identity)

	_, err = client.GetEmailIdentity(t.Context(), &sesv2.GetEmailIdentityInput{EmailIdentity: aws.String(identity)})
	assertAPIErrorCode(t, err, "NotFoundException")
}

// update-email-template, send-bulk-email and the optional flags of send-email.
func TestCLI_SESv2_SendingCommands(t *testing.T) {
	const (
		set      = "sesv2-cli-sending"
		template = "sesv2-cli-bulk"
		from     = "bulk@cli.sesv2.example.com"
	)

	client := newSESv2Client(t)
	t.Cleanup(func() {
		_, _ = client.DeleteConfigurationSet(context.Background(), &sesv2.DeleteConfigurationSetInput{
			ConfigurationSetName: aws.String(set),
		})
		_, _ = client.DeleteEmailTemplate(context.Background(), &sesv2.DeleteEmailTemplateInput{
			TemplateName: aws.String(template),
		})
	})

	runCLI(t, "sesv2", "create-configuration-set", "--configuration-set-name", set)
	runCLI(t, "sesv2", "create-email-template", "--template-name", template, "--template-content", `{"Subject":"old"}`)
	runCLI(t, "sesv2", "update-email-template", "--template-name", template,
		"--template-content", `{"Subject":"Hello {{name}}","Text":"Hi"}`)

	g := golden.New(t, golden.WithIgnoreFields("MessageId", "ResultMetadata"))
	g.Assert(t.Name()+"_template", runCLI(t, "sesv2", "get-email-template", "--template-name", template))

	since := time.Now()
	sent := runCLI(t, "sesv2", "send-email",
		"--from-email-address", from,
		"--destination", `{"ToAddresses":["to@example.com"]}`,
		"--content", `{"Simple":{"Subject":{"Data":"s"},"Body":{"Text":{"Data":"b"}}}}`,
		"--configuration-set-name", set,
		"--reply-to-addresses", "reply@example.com",
		"--email-tags", `[{"Name":"kind","Value":"cli"}]`,
	)
	messageID, _ := decodeCLIJSON(t, sent)["MessageId"].(string)
	golden.New(t).Assert(t.Name()+"_sent", sesv2SentEmail(t, &messageID, since))

	bulk := runCLI(t, "sesv2", "send-bulk-email",
		"--from-email-address", from,
		"--default-content", `{"Template":{"TemplateName":"`+template+`","TemplateData":"{\"name\":\"Ada\"}"}}`,
		"--bulk-email-entries", `[{"Destination":{"ToAddresses":["to@example.com"]}}]`,
		"--configuration-set-name", set,
	)
	g.Assert(t.Name()+"_bulk", bulk)
}

// SES v1 has the commands that are generated from its operations.
func TestCLI_SES_Commands(t *testing.T) {
	const (
		set    = "ses-cli-set"
		domain = "v1.cli.sesv2.example.com"
	)

	client := newSESClient(t)
	t.Cleanup(func() {
		_, _ = client.DeleteConfigurationSet(context.Background(), &ses.DeleteConfigurationSetInput{
			ConfigurationSetName: aws.String(set),
		})
		_, _ = client.DeleteIdentity(context.Background(), &ses.DeleteIdentityInput{Identity: aws.String(domain)})
	})

	// SentLast24Hours counts what every test has sent to the server.
	g := golden.New(t, golden.WithIgnoreFields("VerificationToken", "SentLast24Hours", "ResultMetadata"))

	runCLI(t, "ses", "create-configuration-set", "--configuration-set", "Name="+set)
	g.Assert(t.Name()+"_describe", runCLI(t, "ses", "describe-configuration-set", "--configuration-set-name", set))
	g.Assert(t.Name()+"_verify", runCLI(t, "ses", "verify-domain-identity", "--domain", domain))

	if list := runCLI(t, "ses", "list-identities", "--identity-type", "Domain"); !bytes.Contains(list, []byte(`"`+domain+`"`)) {
		t.Errorf("list-identities does not list %s: %s", domain, list)
	}

	g.Assert(t.Name()+"_quota", runCLI(t, "ses", "get-send-quota"))
}
