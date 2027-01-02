package sesv2

import (
	"errors"
	"fmt"
	"sync"
	"testing"
)

func simpleSend(t *testing.T, s *MemoryStorage) {
	t.Helper()

	if _, err := s.SendEmail(t.Context(), &SendEmailRequest{
		Destination: &Destination{ToAddresses: []string{"to@example.com"}},
		Content:     &EmailContent{Simple: &SimpleEmail{Subject: &Content{Data: "Subject"}}},
	}); err != nil {
		t.Error(err)
	}
}

// seedStorage writes one record of each kind to s.
func seedStorage(t *testing.T, s *MemoryStorage) {
	t.Helper()

	ctx := t.Context()
	_, identityErr := s.CreateEmailIdentity(ctx, &CreateEmailIdentityRequest{EmailIdentity: "example.com"})
	_, setErr := s.CreateConfigurationSet(ctx, &CreateConfigurationSetRequest{
		ConfigurationSetName: "set",
		SendingOptions:       &SendingOptions{SendingEnabled: false},
		Tags:                 []Tag{{Key: "k", Value: "v"}},
	})
	_, templateErr := s.CreateEmailTemplate(ctx, &CreateEmailTemplateRequest{
		TemplateName:    "template",
		TemplateContent: &EmailTemplateContent{Subject: "Hi"},
	})

	if err := errors.Join(identityErr, setErr, templateErr); err != nil {
		t.Fatal(err)
	}

	simpleSend(t, s)
}

// describeStorage spells out the records that seedStorage wrote.
func describeStorage(t *testing.T, s *MemoryStorage) string {
	t.Helper()

	ctx := t.Context()
	identities, _, identityErr := s.ListEmailIdentities(ctx, "", 0)
	set, setErr := s.GetConfigurationSet(ctx, "set")
	template, templateErr := s.GetEmailTemplate(ctx, "template")
	sent, sentErr := s.GetSentEmails(ctx)

	if err := errors.Join(identityErr, setErr, templateErr, sentErr); err != nil || len(identities) != 1 || len(sent) != 1 {
		t.Fatalf("%d identities, %d sent messages, %v", len(identities), len(sent), err)
	}

	return fmt.Sprint(
		identities[0].IdentityName, identities[0].DkimAttributes.Tokens,
		*set.SendingOptions, set.Tags,
		*template.TemplateContent, template.CreatedTimestamp.UnixNano(),
		sent[0].MessageID, sent[0].Subject, sent[0].SentAt.UnixNano(),
	)
}

func TestMemoryStorage_Restart(t *testing.T) {
	dir := t.TempDir()
	before := NewMemoryStorage(WithDataDir(dir))
	seedStorage(t, before)
	want := describeStorage(t, before)

	// The service is what the server closes on shutdown.
	if err := New(before).Close(); err != nil {
		t.Fatal(err)
	}

	after := NewMemoryStorage(WithDataDir(dir))
	if got := describeStorage(t, after); got != want {
		t.Errorf("after restart:\n got %s\nwant %s", got, want)
	}

	if _, err := after.CreateEmailTemplate(t.Context(), &CreateEmailTemplateRequest{
		TemplateName:    "second",
		TemplateContent: &EmailTemplateContent{},
	}); err != nil {
		t.Error(err)
	}
}

// TestEmailTemplate_ReadWhileUpdated reads returned templates while the stored
// one is replaced, for the race detector to see.
func TestEmailTemplate_ReadWhileUpdated(t *testing.T) {
	ctx := t.Context()
	s := NewMemoryStorage()
	seedStorage(t, s)

	var wg sync.WaitGroup

	wg.Go(func() {
		update := &UpdateEmailTemplateRequest{TemplateContent: &EmailTemplateContent{Subject: "New"}}

		for range 50 {
			if _, err := s.UpdateEmailTemplate(ctx, "template", update); err != nil {
				t.Error(err)
			}
		}
	})
	wg.Go(func() {
		for range 50 {
			got, getErr := s.GetEmailTemplate(ctx, "template")
			listed, _, listErr := s.ListEmailTemplates(ctx, "", 0)

			if err := errors.Join(getErr, listErr); err != nil || got.TemplateContent == nil || listed[0].TemplateContent == nil {
				t.Errorf("template without content: %v", err)
			}
		}
	})
	wg.Wait()
}

func TestMemoryStorage_ReturnsCopies(t *testing.T) {
	ctx := t.Context()
	s := NewMemoryStorage()
	seedStorage(t, s)
	want := describeStorage(t, s)

	identity, identityErr := s.GetEmailIdentity(ctx, "example.com")
	set, setErr := s.GetConfigurationSet(ctx, "set")
	template, templateErr := s.GetEmailTemplate(ctx, "template")

	if err := errors.Join(identityErr, setErr, templateErr); err != nil {
		t.Fatal(err)
	}

	const changed = "changed"

	identity.DkimAttributes.Tokens[0] = changed
	set.SendingOptions.SendingEnabled = true
	set.Tags[0].Value = changed
	template.TemplateContent.Subject = changed

	if got := describeStorage(t, s); got != want {
		t.Errorf("a returned record reaches the stored one:\n got %s\nwant %s", got, want)
	}
}

func TestSendEmail_Concurrent(t *testing.T) {
	s := NewMemoryStorage()

	var wg sync.WaitGroup

	for range 20 {
		wg.Go(func() { simpleSend(t, s) })
	}

	wg.Wait()

	sent, err := s.GetSentEmails(t.Context())
	if err != nil || len(sent) != 20 {
		t.Errorf("%d messages listed, %v, want 20", len(sent), err)
	}
}
