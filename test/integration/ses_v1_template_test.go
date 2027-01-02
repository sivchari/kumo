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

// sesv2Destination returns a destination of SES v2.
func sesv2Destination(to ...string) *sesv2types.Destination {
	return &sesv2types.Destination{ToAddresses: to}
}

// The templates of SES v1 are those of SES v2, and v1 can send them.
func TestSES_Templates(t *testing.T) {
	v1 := newSESClient(t)
	v2 := newSESv2Client(t)
	ctx := t.Context()

	const name = "ses-v1-template"

	template := func(subject string) *types.Template {
		return &types.Template{
			TemplateName: aws.String(name),
			SubjectPart:  aws.String(subject),
			TextPart:     aws.String("Hello {{name}}"),
			HtmlPart:     aws.String("<p>{{name}}</p>"),
		}
	}

	if _, err := v1.CreateTemplate(ctx, &ses.CreateTemplateInput{Template: template("Hi {{name}}")}); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = v1.DeleteTemplate(context.Background(), &ses.DeleteTemplateInput{TemplateName: aws.String(name)})
	})

	_, err := v1.CreateTemplate(ctx, &ses.CreateTemplateInput{Template: template("again")})
	assertAPIErrorCode(t, err, "AlreadyExists")

	if _, err := v2.GetEmailTemplate(ctx, &sesv2.GetEmailTemplateInput{TemplateName: aws.String(name)}); err != nil {
		t.Fatalf("SES v2 does not have the template: %v", err)
	}

	if _, err := v1.UpdateTemplate(ctx, &ses.UpdateTemplateInput{Template: template("Welcome, {{name}}")}); err != nil {
		t.Fatal(err)
	}

	got, err := v1.GetTemplate(ctx, &ses.GetTemplateInput{TemplateName: aws.String(name)})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_get", got)

	listed, err := v1.ListTemplates(ctx, &ses.ListTemplatesInput{MaxItems: aws.Int32(100)})
	if err != nil {
		t.Fatal(err)
	}

	if !slices.ContainsFunc(listed.TemplatesMetadata, func(m types.TemplateMetadata) bool {
		return aws.ToString(m.Name) == name && m.CreatedTimestamp != nil
	}) {
		t.Errorf("ListTemplates does not have %q with a timestamp", name)
	}

	since := time.Now()

	sent, err := v1.SendTemplatedEmail(ctx, &ses.SendTemplatedEmailInput{
		Source:       aws.String("templates@v1-template.example.com"),
		Destination:  &types.Destination{ToAddresses: []string{"to@example.com"}},
		Template:     aws.String(name),
		TemplateData: aws.String(`{"name":"Ada"}`),
		Tags:         []types.MessageTag{{Name: aws.String("kind"), Value: aws.String("welcome")}},
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t).Assert(t.Name()+"_sent", sesv2SentEmail(t, sent.MessageId, since))

	send := func(template, data string) error {
		_, err := v1.SendTemplatedEmail(ctx, &ses.SendTemplatedEmailInput{
			Source:       aws.String("templates@v1-template.example.com"),
			Destination:  &types.Destination{ToAddresses: []string{"to@example.com"}},
			Template:     aws.String(template),
			TemplateData: aws.String(data),
		})

		return err
	}
	assertAPIErrorCode(t, send(name, `{}`), "InvalidParameterValue")
	assertAPIErrorCode(t, send(name+"-missing", `{}`), "TemplateDoesNotExist")

	if _, err := v1.DeleteTemplate(ctx, &ses.DeleteTemplateInput{TemplateName: aws.String(name)}); err != nil {
		t.Fatal(err)
	}

	_, err = v1.GetTemplate(ctx, &ses.GetTemplateInput{TemplateName: aws.String(name)})
	assertAPIErrorCode(t, err, "TemplateDoesNotExist")
}
