package sesv2

import (
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/sivchari/kumo/internal/storage"
)

// v1Snapshot is what earlier versions of kumo saved for SES v1 in a file of its
// own, before SES v1 shared the store of SES v2.
type v1Snapshot struct {
	Identities map[string]struct {
		VerifiedAt time.Time
	} `json:"identities"`
	Emails []struct {
		MessageID   string    `json:"messageId"`
		Source      string    `json:"source"`
		Subject     string    `json:"subject"`
		Body        string    `json:"body"`
		HTMLBody    string    `json:"htmlBody"`
		RawData     string    `json:"rawData"`
		Destination []string  `json:"destination"`
		SentAt      time.Time `json:"sentAt"`
	} `json:"emails"`
}

// UnmarshalJSON implements json.Unmarshaler.
func (v *v1Snapshot) UnmarshalJSON(data []byte) error {
	type alias v1Snapshot

	if err := json.Unmarshal(data, (*alias)(v)); err != nil {
		return fmt.Errorf("failed to unmarshal: %w", err)
	}

	return nil
}

// importV1 adds the identities and messages that SES v1 saved in the data
// directory. It does so once, so that what is deleted afterwards stays deleted;
// the file itself is left as it is.
func (s *MemoryStorage) importV1() {
	if !s.V1ImportedAt.IsZero() {
		return
	}

	var old v1Snapshot

	// Load logs a file that cannot be read, which is imported once it can be.
	if err := storage.Load(s.dataDir, "ses", &old); err != nil {
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	for name, identity := range old.Identities {
		if _, exists := s.EmailIdentities[name]; !exists {
			s.EmailIdentities[name] = newEmailIdentity(name, identity.VerifiedAt)
		}
	}

	// A version without V1ImportedAt may have saved the file again after an import.
	known := make(map[string]bool, len(s.SentEmails))
	for _, email := range s.SentEmails {
		known[email.MessageID] = true
	}

	for i := range old.Emails {
		email := &old.Emails[i]
		if known[email.MessageID] {
			continue
		}

		s.SentEmails = append(s.SentEmails, &SentEmail{
			MessageID:        email.MessageID,
			FromEmailAddress: email.Source,
			Destination:      &Destination{ToAddresses: email.Destination},
			Subject:          email.Subject,
			Body:             email.Body,
			HTMLBody:         email.HTMLBody,
			RawData:          []byte(email.RawData),
			SentAt:           email.SentAt,
		})
	}

	slices.SortStableFunc(s.SentEmails, func(a, b *SentEmail) int { return a.SentAt.Compare(b.SentAt) })

	s.V1ImportedAt = time.Now()

	// With nothing imported, the time is saved with the next change.
	if len(old.Identities)+len(old.Emails) > 0 {
		s.saveLocked()
	}
}
