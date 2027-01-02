package sesv2

import (
	"context"
	"maps"
	"slices"
	"time"

	"github.com/google/uuid"
)

// The methods in this file are what SES v1 does with the store, which it shares
// with SES v2 because both APIs act on one account.

// VerifyEmailIdentity creates name as a verified identity if there is none.
func (s *MemoryStorage) VerifyEmailIdentity(_ context.Context, name string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, exists := s.EmailIdentities[name]; exists {
		return
	}

	s.EmailIdentities[name] = newEmailIdentity(name, time.Now())

	s.saveLocked()
}

// RemoveEmailIdentity deletes the identity name if there is one.
func (s *MemoryStorage) RemoveEmailIdentity(_ context.Context, name string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	delete(s.EmailIdentities, name)

	s.saveLocked()
}

// EmailIdentityNames returns the names of all identities in order.
func (s *MemoryStorage) EmailIdentityNames(_ context.Context) []string {
	s.mu.RLock()
	defer s.mu.RUnlock()

	return slices.Sorted(maps.Keys(s.EmailIdentities))
}

// RecordEmail adds a message to the sent list, giving it its message ID and
// time of sending.
func (s *MemoryStorage) RecordEmail(_ context.Context, email *SentEmail) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	recorded := *email
	recorded.MessageID = uuid.New().String()
	recorded.SentAt = time.Now()

	s.SentEmails = append(s.SentEmails, &recorded)

	s.saveLocked()

	return recorded.MessageID, nil
}
