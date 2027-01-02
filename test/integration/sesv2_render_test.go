//go:build integration

package integration

import (
	"io"
	"mime"
	"mime/multipart"
	"net/mail"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sesv2"
	"github.com/aws/aws-sdk-go-v2/service/sesv2/types"
	"github.com/sivchari/golden"
)

// readRendered returns the subject and the bodies, by media type, of the MIME
// message that TestRenderEmailTemplate answers.
func readRendered(t *testing.T, rendered string) map[string]string {
	t.Helper()

	message, err := mail.ReadMessage(strings.NewReader(rendered))
	if err != nil {
		t.Fatalf("not a MIME message: %v\n%s", err, rendered)
	}

	subject, err := new(mime.WordDecoder).DecodeHeader(message.Header.Get("Subject"))
	if err != nil {
		t.Fatal(err)
	}

	_, params, err := mime.ParseMediaType(message.Header.Get("Content-Type"))
	if err != nil {
		t.Fatal(err)
	}

	result := map[string]string{"Subject": subject}
	parts := multipart.NewReader(message.Body, params["boundary"])

	for {
		// NextPart decodes quoted-printable.
		part, err := parts.NextPart()
		if err == io.EOF {
			return result
		}

		if err != nil {
			t.Fatal(err)
		}

		body, err := io.ReadAll(part)
		if err != nil {
			t.Fatal(err)
		}

		mediaType, _, err := mime.ParseMediaType(part.Header.Get("Content-Type"))
		if err != nil {
			t.Fatal(err)
		}

		result[mediaType] = string(body)
	}
}

// A template is rendered with data into the message that sending it makes.
func TestSESv2_TestRenderEmailTemplate(t *testing.T) {
	client := newSESv2Client(t)
	ctx := t.Context()

	const name = "sesv2-render"

	createSESv2Template(t, client, name, &types.EmailTemplateContent{
		Subject: aws.String("Gr\u00fc\u00dfe, {{name}}"),
		Text:    aws.String("Hello {{name}}"),
		Html:    aws.String("<p>{{name}}</p>"),
	})

	render := func(template, data string) (*sesv2.TestRenderEmailTemplateOutput, error) {
		return client.TestRenderEmailTemplate(ctx, &sesv2.TestRenderEmailTemplateInput{
			TemplateName: aws.String(template),
			TemplateData: aws.String(data),
		})
	}

	out, err := render(name, `{"name":"Ada"}`)
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t).Assert(t.Name(), readRendered(t, aws.ToString(out.RenderedTemplate)))

	_, err = render(name, `{}`)
	assertAPIErrorCode(t, err, "BadRequestException")

	_, err = render(name+"-missing", `{}`)
	assertAPIErrorCode(t, err, "NotFoundException")
}
