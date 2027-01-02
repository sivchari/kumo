package ses

import (
	"slices"
	"sync"
	"testing"
)

const testSender = "sender@example.com"

func TestMemoryStorage_Restart(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	before := NewMemoryStorage(WithDataDir(dir))

	if err := before.VerifyEmailIdentity(ctx, testSender); err != nil {
		t.Fatal(err)
	}

	messageID, err := before.SendEmail(ctx, &SentEmail{Source: testSender, Subject: "Subject"})
	if err != nil {
		t.Fatal(err)
	}

	// The service is what the server closes on shutdown.
	if err := New(before).Close(); err != nil {
		t.Fatal(err)
	}

	after := NewMemoryStorage(WithDataDir(dir))

	identities, err := after.ListIdentities(ctx)
	if err != nil || !slices.Equal(identities, []string{testSender}) {
		t.Errorf("identities after restart: %v, %v", identities, err)
	}

	mails, err := after.GetMailbox(ctx, testSender)
	if err != nil || len(mails) != 1 || mails[0].MessageID != messageID || mails[0].Subject != "Subject" {
		t.Errorf("mailbox after restart: %+v, %v", mails, err)
	}
}

func TestSendEmail_Concurrent(t *testing.T) {
	s := NewMemoryStorage()

	var wg sync.WaitGroup

	for range 20 {
		wg.Go(func() {
			if _, err := s.SendEmail(t.Context(), &SentEmail{Source: testSender}); err != nil {
				t.Error(err)
			}
		})
	}

	wg.Wait()

	mails, err := s.GetMailbox(t.Context(), testSender)
	if err != nil || len(mails) != 20 {
		t.Errorf("%d messages in the mailbox, %v, want 20", len(mails), err)
	}
}
