package sesv2

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// The files as earlier versions saved them.
const (
	savedByV1 = `{
  "identities": {"old@example.com": {"Email": "old@example.com", "VerifiedAt": "2026-01-01T00:00:00Z"}},
  "emails": [{"messageId": "v1-mail", "source": "old@example.com", "subject": "S", "body": "B",
    "rawData": "raw", "destination": ["to@example.com"], "sentAt": "2026-01-02T00:00:00Z"}]
}`
	savedByV2 = `{
  "emailIdentities": {"v2.example.com": {"IdentityName": "v2.example.com", "IdentityType": "DOMAIN",
    "VerifiedForSendingStatus": true, "CreatedAt": "2026-01-01T00:00:00Z"}},
  "configurationSets": {}, "emailTemplates": {},
  "sentEmails": [{"MessageId": "v2-mail", "FromEmailAddress": "a@v2.example.com", "SentAt": "2026-01-03T00:00:00Z"}]
}`
)

// accountRecords returns the identities and message IDs of s.
func accountRecords(t *testing.T, s *MemoryStorage) (identities, messages []string) {
	t.Helper()

	listed, _, err := s.ListEmailIdentities(t.Context(), "", 0)
	if err != nil {
		t.Fatal(err)
	}

	for _, identity := range listed {
		identities = append(identities, identity.IdentityName)
	}

	slices.Sort(identities)

	sent, err := s.GetSentEmails(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	for _, email := range sent {
		messages = append(messages, email.MessageID)
	}

	return identities, messages
}

func TestMemoryStorage_ImportsV1Data(t *testing.T) {
	dir := t.TempDir()

	for name, content := range map[string]string{"ses.json": savedByV1, "sesv2.json": savedByV2} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	check := func(s *MemoryStorage, wantIdentities []string) {
		t.Helper()

		identities, messages := accountRecords(t, s)
		// Messages are in the order of sending, whichever file they were in.
		if !slices.Equal(identities, wantIdentities) || !slices.Equal(messages, []string{"v1-mail", "v2-mail"}) {
			t.Errorf("identities %v, messages %v", identities, messages)
		}
	}

	first := NewMemoryStorage(WithDataDir(dir))
	check(first, []string{"old@example.com", "v2.example.com"})

	if err := first.DeleteEmailIdentity(t.Context(), "old@example.com"); err != nil {
		t.Fatal(err)
	}

	if err := first.Close(); err != nil {
		t.Fatal(err)
	}

	// What was deleted stays deleted, although the file of SES v1 is still there.
	check(NewMemoryStorage(WithDataDir(dir)), []string{"v2.example.com"})
}

// An earlier version that saves the shared file again does not know that the
// import has happened, and keeps the imported messages.
func TestMemoryStorage_ImportsV1DataOnce(t *testing.T) {
	dir := t.TempDir()
	saved := `{"sentEmails": [{"MessageId": "v1-mail", "SentAt": "2026-01-02T00:00:00Z"}]}`

	for name, content := range map[string]string{"ses.json": savedByV1, "sesv2.json": saved} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	if _, messages := accountRecords(t, NewMemoryStorage(WithDataDir(dir))); !slices.Equal(messages, []string{"v1-mail"}) {
		t.Errorf("messages %v", messages)
	}
}
