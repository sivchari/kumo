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

	s.EmailIdentities[name] = newEmailIdentity(name)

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

// Codes of the errors of the store, for SES v1 to answer with its own.
const (
	CodeNotFound      = errNotFound
	CodeAlreadyExists = errAlreadyExists
	CodeBadRequest    = errBadRequest
	CodeSendingPaused = "SendingPausedException"
)

// RecordEmail adds a message to the sent list, giving it its message ID and
// time of sending. It refuses one that names a configuration set which does not
// exist or does not send.
func (s *MemoryStorage) RecordEmail(ctx context.Context, email *SentEmail) (string, error) {
	recorded, err := s.addSentEmail(email)
	if err != nil {
		return "", err
	}

	s.publishSendEvents(ctx, recorded)

	return recorded.MessageID, nil
}

// addSentEmail adds a copy of email to the sent list and returns it.
func (s *MemoryStorage) addSentEmail(email *SentEmail) (*SentEmail, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	recorded := *email
	recorded.ConfigurationSetName = s.configurationSetFor(email.ConfigurationSetName, email.FromEmailAddress)

	if err := s.checkConfigurationSet(recorded.ConfigurationSetName); err != nil {
		return nil, err
	}

	recorded.MessageID = uuid.New().String()
	recorded.SentAt = time.Now()

	s.SentEmails = append(s.SentEmails, &recorded)

	s.saveLocked()

	return &recorded, nil
}

// checkConfigurationSet returns an error unless name is empty or names a set
// that sends. It must be called with s.mu held.
func (s *MemoryStorage) checkConfigurationSet(name string) error {
	if name == "" {
		return nil
	}

	set, exists := s.ConfigurationSets[name]

	switch {
	case !exists:
		return &IdentityError{Code: CodeNotFound, Message: "Configuration set " + name + " does not exist"}
	case set.SendingOptions != nil && !set.SendingOptions.SendingEnabled:
		return &IdentityError{Code: CodeSendingPaused, Message: "Sending is paused for configuration set " + name}
	}

	return nil
}
