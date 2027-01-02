//go:build integration

package integration

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sesv2"
	"github.com/aws/aws-sdk-go-v2/service/sesv2/types"
	"github.com/sivchari/golden"
)

func newSESv2Client(t *testing.T) *sesv2.Client {
	t.Helper()

	return sesv2.NewFromConfig(awsConfig(t), func(o *sesv2.Options) {
		o.BaseEndpoint = aws.String(testEndpoint())
	})
}

// encodedMessage is a message of from as a mail library writes it: non-ASCII
// headers, transfer encodings, and the bodies nested beside an attachment.
func encodedMessage(from string) string {
	return strings.Join([]string{
		"From: Sender <" + from + ">",
		// ISO-2022-JP and UTF-8 names.
		"To: =?ISO-2022-JP?B?GyRCJUYlOSVIGyhC?= <to@example.com>",
		"Cc: =?UTF-8?B?44GC?= <cc@example.com>",
		"Subject: =?ISO-2022-JP?B?GyRCJUYlOSVIGyhC?=",
		"Content-Type: multipart/mixed; boundary=outer",
		"",
		"--outer",
		"Content-Type: multipart/alternative; boundary=inner",
		"",
		"--inner",
		"Content-Type: text/plain; charset=ISO-2022-JP",
		"Content-Transfer-Encoding: 7bit",
		"",
		"\x1b$B%F%9%H\x1b(B",
		"--inner",
		"Content-Type: text/html; charset=UTF-8",
		"Content-Transfer-Encoding: quoted-printable",
		"",
		"<p>caf=C3=A9</p>",
		"--inner--",
		"--outer",
		"Content-Type: text/plain",
		"Content-Disposition: attachment; filename=note.txt",
		"Content-Transfer-Encoding: base64",
		"",
		"QVRUQUNIRUQ=",
		"--outer--",
		"",
	}, "\r\n")
}

// sesv2SentEmails returns the messages kumo lists as sent through SES v2.
func sesv2SentEmails(t *testing.T) []map[string]any {
	t.Helper()

	resp, err := http.Get(testEndpoint() + "/kumo/ses/v2/sent-emails")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	// A map, unlike a struct, holds clients to the spelling of the key.
	var result map[string][]map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		t.Fatal(err)
	}

	return result["SentEmails"]
}

// sesv2SentEmailsFrom counts the messages listed with the sender from.
func sesv2SentEmailsFrom(t *testing.T, from string) int {
	t.Helper()

	n := 0

	for _, email := range sesv2SentEmails(t) {
		if email["FromEmailAddress"] == from {
			n++
		}
	}

	return n
}

// sesv2SentEmail returns the listed message of messageID without the values
// that differ between runs, after checking that it was sent after since.
func sesv2SentEmail(t *testing.T, messageID *string, since time.Time) map[string]any {
	t.Helper()

	for _, email := range sesv2SentEmails(t) {
		if email["MessageId"] != aws.ToString(messageID) {
			continue
		}

		assertSentSince(t, email["SentAt"], since)
		delete(email, "MessageId")
		delete(email, "SentAt")

		return email
	}

	t.Fatalf("message %q is not listed", aws.ToString(messageID))

	return nil
}

// assertSentSince checks that value is an RFC 3339 time between since and now.
func assertSentSince(t *testing.T, value any, since time.Time) {
	t.Helper()

	text, _ := value.(string)

	sentAt, err := time.Parse(time.RFC3339Nano, text)
	if err != nil || sentAt.Before(since.Add(-time.Second)) || sentAt.After(time.Now().Add(time.Second)) {
		t.Errorf("sent at %v, want a time since %v", value, since)
	}
}

func createSESv2Identity(t *testing.T, client *sesv2.Client, name string) *sesv2.CreateEmailIdentityOutput {
	t.Helper()

	output, err := client.CreateEmailIdentity(t.Context(), &sesv2.CreateEmailIdentityInput{
		EmailIdentity: aws.String(name),
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteEmailIdentity(context.Background(), &sesv2.DeleteEmailIdentityInput{
			EmailIdentity: aws.String(name),
		})
	})

	return output
}

func createSESv2ConfigurationSet(t *testing.T, client *sesv2.Client, input *sesv2.CreateConfigurationSetInput) {
	t.Helper()

	if _, err := client.CreateConfigurationSet(t.Context(), input); err != nil {
		t.Fatal(err)
	}

	name := input.ConfigurationSetName

	t.Cleanup(func() {
		_, _ = client.DeleteConfigurationSet(context.Background(), &sesv2.DeleteConfigurationSetInput{
			ConfigurationSetName: name,
		})
	})
}

func createSESv2Template(t *testing.T, client *sesv2.Client, name string, content *types.EmailTemplateContent) {
	t.Helper()

	if _, err := client.CreateEmailTemplate(t.Context(), &sesv2.CreateEmailTemplateInput{
		TemplateName:    aws.String(name),
		TemplateContent: content,
	}); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteEmailTemplate(context.Background(), &sesv2.DeleteEmailTemplateInput{
			TemplateName: aws.String(name),
		})
	})
}

func TestSESv2_EmailIdentities(t *testing.T) {
	client := newSESv2Client(t)
	ctx := t.Context()

	const (
		address = "identity@sesv2.example.com"
		domain  = "identity.sesv2.example.com"
	)

	g := golden.New(t, golden.WithIgnoreFields("Tokens", "ResultMetadata"))

	for _, identity := range []struct{ label, name string }{{"address", address}, {"domain", domain}} {
		created := createSESv2Identity(t, client, identity.name)
		g.Assert(t.Name()+"_create_"+identity.label, created)

		if created.DkimAttributes == nil || len(created.DkimAttributes.Tokens) == 0 {
			t.Errorf("%s has no DKIM token", identity.name)
		}

		got, err := client.GetEmailIdentity(ctx, &sesv2.GetEmailIdentityInput{EmailIdentity: aws.String(identity.name)})
		if err != nil {
			t.Fatal(err)
		}

		g.Assert(t.Name()+"_get_"+identity.label, got)
	}

	_, err := client.CreateEmailIdentity(ctx, &sesv2.CreateEmailIdentityInput{EmailIdentity: aws.String(address)})
	assertAPIErrorCode(t, err, "AlreadyExistsException")

	if _, err := client.CreateEmailIdentity(ctx, &sesv2.CreateEmailIdentityInput{EmailIdentity: aws.String("")}); err == nil {
		t.Error("an identity without a name was created")
	}

	listed := func() map[string]types.IdentityInfo {
		output, err := client.ListEmailIdentities(ctx, &sesv2.ListEmailIdentitiesInput{})
		if err != nil {
			t.Fatal(err)
		}

		byName := map[string]types.IdentityInfo{}

		for _, info := range output.EmailIdentities {
			if name := aws.ToString(info.IdentityName); name == address || name == domain {
				byName[name] = info
			}
		}

		return byName
	}

	g.Assert(t.Name()+"_list", listed())

	if _, err := client.DeleteEmailIdentity(ctx, &sesv2.DeleteEmailIdentityInput{EmailIdentity: aws.String(address)}); err != nil {
		t.Fatal(err)
	}

	_, err = client.GetEmailIdentity(ctx, &sesv2.GetEmailIdentityInput{EmailIdentity: aws.String(address)})
	assertAPIErrorCode(t, err, "NotFoundException")
	assertHTTPStatus(t, err, http.StatusNotFound)

	_, err = client.DeleteEmailIdentity(ctx, &sesv2.DeleteEmailIdentityInput{EmailIdentity: aws.String(address)})
	assertAPIErrorCode(t, err, "NotFoundException")

	g.Assert(t.Name()+"_list_after_delete", listed())
}

func TestSESv2_ConfigurationSets(t *testing.T) {
	client := newSESv2Client(t)
	ctx := t.Context()

	const (
		full  = "sesv2-sets-full"
		plain = "sesv2-sets-plain"
	)

	createSESv2ConfigurationSet(t, client, &sesv2.CreateConfigurationSetInput{
		ConfigurationSetName: aws.String(full),
		DeliveryOptions:      &types.DeliveryOptions{SendingPoolName: aws.String("pool")},
		ReputationOptions:    &types.ReputationOptions{ReputationMetricsEnabled: true},
		SendingOptions:       &types.SendingOptions{SendingEnabled: false},
		TrackingOptions:      &types.TrackingOptions{CustomRedirectDomain: aws.String("track.example.com")},
		Tags:                 []types.Tag{{Key: aws.String("env"), Value: aws.String("test")}},
	})
	createSESv2ConfigurationSet(t, client, &sesv2.CreateConfigurationSetInput{ConfigurationSetName: aws.String(plain)})

	_, err := client.CreateConfigurationSet(ctx, &sesv2.CreateConfigurationSetInput{ConfigurationSetName: aws.String(full)})
	assertAPIErrorCode(t, err, "AlreadyExistsException")

	if _, err := client.CreateConfigurationSet(ctx, &sesv2.CreateConfigurationSetInput{ConfigurationSetName: aws.String("")}); err == nil {
		t.Error("a configuration set without a name was created")
	}

	get := func(name string) (*sesv2.GetConfigurationSetOutput, error) {
		return client.GetConfigurationSet(ctx, &sesv2.GetConfigurationSetInput{ConfigurationSetName: aws.String(name)})
	}

	for _, name := range []string{full, plain} {
		output, err := get(name)
		if err != nil {
			t.Fatal(err)
		}

		golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_get_"+name, output)
	}

	listed := func() []string {
		output, err := client.ListConfigurationSets(ctx, &sesv2.ListConfigurationSetsInput{})
		if err != nil {
			t.Fatal(err)
		}

		return output.ConfigurationSets
	}

	if names := listed(); !slices.Contains(names, full) || !slices.Contains(names, plain) {
		t.Errorf("listed %v, want %s and %s", names, full, plain)
	}

	if _, err := client.DeleteConfigurationSet(ctx, &sesv2.DeleteConfigurationSetInput{ConfigurationSetName: aws.String(full)}); err != nil {
		t.Fatal(err)
	}

	_, err = get(full)
	assertAPIErrorCode(t, err, "NotFoundException")
	assertHTTPStatus(t, err, http.StatusNotFound)

	_, err = client.DeleteConfigurationSet(ctx, &sesv2.DeleteConfigurationSetInput{ConfigurationSetName: aws.String(full)})
	assertAPIErrorCode(t, err, "NotFoundException")

	if names := listed(); slices.Contains(names, full) {
		t.Errorf("deleted set is still listed: %v", names)
	}
}

func TestSESv2_EmailTemplates(t *testing.T) {
	client := newSESv2Client(t)
	ctx := t.Context()

	const (
		name    = "sesv2-templates"
		missing = "sesv2-templates-missing"
	)

	since := time.Now()
	content := &types.EmailTemplateContent{
		Subject: aws.String("Hi"),
		Text:    aws.String("Body"),
		Html:    aws.String("<p>Body</p>"),
	}
	createSESv2Template(t, client, name, content)

	g := golden.New(t, golden.WithIgnoreFields("ResultMetadata"))
	get := func(name string) (*sesv2.GetEmailTemplateOutput, error) {
		return client.GetEmailTemplate(ctx, &sesv2.GetEmailTemplateInput{TemplateName: aws.String(name)})
	}
	assertStored := func(step string) {
		output, err := get(name)
		if err != nil {
			t.Fatal(err)
		}

		g.Assert(t.Name()+"_"+step, output)
	}

	_, err := client.CreateEmailTemplate(ctx, &sesv2.CreateEmailTemplateInput{
		TemplateName:    aws.String(name),
		TemplateContent: &types.EmailTemplateContent{Subject: aws.String("Other")},
	})
	assertAPIErrorCode(t, err, "AlreadyExistsException")
	assertStored("get")

	if _, err := client.CreateEmailTemplate(ctx, &sesv2.CreateEmailTemplateInput{
		TemplateName:    aws.String(""),
		TemplateContent: content,
	}); err == nil {
		t.Error("a template without a name was created")
	}

	list, err := client.ListEmailTemplates(ctx, &sesv2.ListEmailTemplatesInput{})
	if err != nil {
		t.Fatal(err)
	}

	index := slices.IndexFunc(list.TemplatesMetadata, func(m types.EmailTemplateMetadata) bool {
		return aws.ToString(m.TemplateName) == name
	})
	if index < 0 {
		t.Fatalf("template %s is not listed", name)
	}

	created := aws.ToTime(list.TemplatesMetadata[index].CreatedTimestamp)
	if created.Before(since.Add(-time.Second)) || created.After(time.Now().Add(time.Second)) {
		t.Errorf("created at %v, want a time since %v", created, since)
	}

	update := func(name string) error {
		_, err := client.UpdateEmailTemplate(ctx, &sesv2.UpdateEmailTemplateInput{
			TemplateName:    aws.String(name),
			TemplateContent: &types.EmailTemplateContent{Subject: aws.String("Hi v2"), Text: aws.String("Body v2")},
		})

		return err
	}

	if err := update(name); err != nil {
		t.Fatal(err)
	}

	assertStored("get_after_update")

	assertAPIErrorCode(t, update(missing), "NotFoundException")

	_, err = get(missing)
	assertAPIErrorCode(t, err, "NotFoundException")

	if _, err := client.DeleteEmailTemplate(ctx, &sesv2.DeleteEmailTemplateInput{TemplateName: aws.String(name)}); err != nil {
		t.Fatal(err)
	}

	_, err = get(name)
	assertAPIErrorCode(t, err, "NotFoundException")
	assertHTTPStatus(t, err, http.StatusNotFound)

	_, err = client.DeleteEmailTemplate(ctx, &sesv2.DeleteEmailTemplateInput{TemplateName: aws.String(name)})
	assertAPIErrorCode(t, err, "NotFoundException")
}

func TestSESv2_ListPageSize(t *testing.T) {
	client := newSESv2Client(t)
	ctx := t.Context()

	for _, suffix := range []string{"a", "b"} {
		createSESv2Identity(t, client, "page-"+suffix+"@sesv2.example.com")
		createSESv2ConfigurationSet(t, client, &sesv2.CreateConfigurationSetInput{
			ConfigurationSetName: aws.String("sesv2-page-" + suffix),
		})
		createSESv2Template(t, client, "sesv2-page-"+suffix, &types.EmailTemplateContent{Subject: aws.String("S")})
	}

	identities, err := client.ListEmailIdentities(ctx, &sesv2.ListEmailIdentitiesInput{PageSize: aws.Int32(1)})
	if err != nil {
		t.Fatal(err)
	}

	sets, err := client.ListConfigurationSets(ctx, &sesv2.ListConfigurationSetsInput{PageSize: aws.Int32(1)})
	if err != nil {
		t.Fatal(err)
	}

	templates, err := client.ListEmailTemplates(ctx, &sesv2.ListEmailTemplatesInput{PageSize: aws.Int32(1)})
	if err != nil {
		t.Fatal(err)
	}

	got := [...]int{len(identities.EmailIdentities), len(sets.ConfigurationSets), len(templates.TemplatesMetadata)}
	if got != [...]int{1, 1, 1} {
		t.Errorf("identities, configuration sets and templates on a page of size 1: %v", got)
	}
}

func TestSESv2_SendEmail(t *testing.T) {
	client := newSESv2Client(t)
	ctx := t.Context()

	const (
		from = "send@sesv2.example.com"
		set  = "sesv2-send"
	)

	since := time.Now()
	createSESv2ConfigurationSet(t, client, &sesv2.CreateConfigurationSetInput{ConfigurationSetName: aws.String(set)})

	simple := &types.EmailContent{Simple: &types.Message{
		Subject: &types.Content{Data: aws.String("Subject")},
		Body: &types.Body{
			Text: &types.Content{Data: aws.String("Text body")},
			Html: &types.Content{Data: aws.String("<p>HTML body</p>")},
		},
	}}
	send := func(destination *types.Destination, content *types.EmailContent) (*sesv2.SendEmailOutput, error) {
		return client.SendEmail(ctx, &sesv2.SendEmailInput{
			FromEmailAddress:     aws.String(from),
			Destination:          destination,
			Content:              content,
			ConfigurationSetName: aws.String(set),
		})
	}

	first, err := send(&types.Destination{
		ToAddresses:  []string{"to@example.com"},
		CcAddresses:  []string{"cc@example.com"},
		BccAddresses: []string{"bcc@example.com"},
	}, simple)
	if err != nil {
		t.Fatal(err)
	}

	second, err := send(&types.Destination{BccAddresses: []string{"bcc@example.com"}}, simple)
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t).Assert(t.Name()+"_all_recipients", sesv2SentEmail(t, first.MessageId, since))
	golden.New(t).Assert(t.Name()+"_bcc_only", sesv2SentEmail(t, second.MessageId, since))

	var order []string

	for _, email := range sesv2SentEmails(t) {
		if id, _ := email["MessageId"].(string); id == aws.ToString(first.MessageId) || id == aws.ToString(second.MessageId) {
			order = append(order, id)
		}
	}

	if want := []string{aws.ToString(first.MessageId), aws.ToString(second.MessageId)}; !slices.Equal(order, want) {
		t.Errorf("listed in the order %v, want that of sending %v", order, want)
	}

	sent := sesv2SentEmailsFrom(t, from)

	_, err = send(&types.Destination{ToAddresses: []string{"to@example.com"}}, &types.EmailContent{})
	assertAPIErrorCode(t, err, "BadRequestException")

	_, err = send(nil, simple)
	assertAPIErrorCode(t, err, "BadRequestException")

	if got := sesv2SentEmailsFrom(t, from); got != sent {
		t.Errorf("refused messages are listed: %d messages, want %d", got, sent)
	}
}

func TestSESv2_SendRawEmail(t *testing.T) {
	client := newSESv2Client(t)

	const from = "raw@sesv2.example.com"

	tests := []struct {
		name        string
		headerFrom  bool // send without FromEmailAddress
		destination *types.Destination
		message     string
	}{
		{
			name:       "encoded_and_nested",
			headerFrom: true,
			message:    encodedMessage("encoded@sesv2.example.com"),
		},
		{
			name: "recipients_of_headers",
			message: "From: " + from + "\r\n" +
				"To: To Person <to@example.com>, second@example.com\r\n" +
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
			name:        "envelope_over_headers",
			destination: &types.Destination{ToAddresses: []string{"envelope@example.com"}},
			message: "To: header@example.com\r\n" +
				"Subject: HTML only\r\n" +
				"Content-Type: text/html; charset=UTF-8\r\n" +
				"\r\n" +
				"<p>HTML body</p>",
		},
		{
			name: "plain_text",
			message: "To: to@example.com\r\n" +
				"Subject: Plain\r\n" +
				"\r\n" +
				"Plain body",
		},
	}

	for _, tt := range tests {
		since := time.Now()

		input := &sesv2.SendEmailInput{
			Destination: tt.destination,
			Content:     &types.EmailContent{Raw: &types.RawMessage{Data: []byte(tt.message)}},
		}
		if !tt.headerFrom {
			input.FromEmailAddress = aws.String(from)
		}

		output, err := client.SendEmail(t.Context(), input)
		if err != nil {
			t.Fatalf("%s: %v", tt.name, err)
		}

		golden.New(t).Assert(t.Name()+"_"+tt.name, sesv2SentEmail(t, output.MessageId, since))
	}
}
