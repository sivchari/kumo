package ses

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/sivchari/kumo/internal/mailparse"
	"github.com/sivchari/kumo/internal/service/sesv2"
)

// Storage defines the interface for SES v1 storage operations.
type Storage interface {
	VerifyEmailIdentity(ctx context.Context, email string) error
	ListIdentities(ctx context.Context) ([]string, error)
	DeleteIdentity(ctx context.Context, identity string) error
	GetIdentityVerificationAttributes(ctx context.Context, identities []string) (map[string]string, error)
	SendEmail(ctx context.Context, email *SentEmail) (string, error)
	GetMailbox(ctx context.Context, email string) ([]*SentEmail, error)
	// Account returns the store of SES v2, which holds what both APIs manage.
	Account() sesv2.Storage
}

// Option is a configuration option for MemoryStorage.
type Option func(*MemoryStorage)

// WithDataDir enables persistent storage in the specified directory.
func WithDataDir(dir string) Option {
	return func(s *MemoryStorage) {
		s.dataDir = dir
	}
}

// WithAccount makes the storage a view of account, the store of SES v2.
func WithAccount(account *sesv2.MemoryStorage) Option {
	return func(s *MemoryStorage) {
		s.account = account
	}
}

// MemoryStorage is the SES v1 view of the store it shares with SES v2, as both
// APIs act on one account: identities and sent mail are the same in both.
type MemoryStorage struct {
	account *sesv2.MemoryStorage
	dataDir string
}

// NewMemoryStorage creates a new in-memory SES storage. Without WithAccount it
// has a store of its own.
func NewMemoryStorage(opts ...Option) *MemoryStorage {
	s := &MemoryStorage{}
	for _, o := range opts {
		o(s)
	}

	if s.account == nil {
		s.account = sesv2.NewMemoryStorage(sesv2.WithDataDir(s.dataDir))
	}

	return s
}

// Account returns the store of SES v2.
func (m *MemoryStorage) Account() sesv2.Storage {
	return m.account
}

// Close saves the storage state to disk if persistence is enabled.
func (m *MemoryStorage) Close() error {
	if err := m.account.Close(); err != nil {
		return fmt.Errorf("failed to close the account store: %w", err)
	}

	return nil
}

// VerifyEmailIdentity stores an email address as verified.
func (m *MemoryStorage) VerifyEmailIdentity(ctx context.Context, email string) error {
	m.account.VerifyEmailIdentity(ctx, email)

	return nil
}

// ListIdentities returns all verified identities sorted alphabetically.
func (m *MemoryStorage) ListIdentities(ctx context.Context) ([]string, error) {
	return m.account.EmailIdentityNames(ctx), nil
}

// DeleteIdentity removes a verified identity.
func (m *MemoryStorage) DeleteIdentity(ctx context.Context, identity string) error {
	m.account.RemoveEmailIdentity(ctx, identity)

	return nil
}

// GetIdentityVerificationAttributes returns verification status for the given identities.
func (m *MemoryStorage) GetIdentityVerificationAttributes(ctx context.Context, identities []string) (map[string]string, error) {
	result := make(map[string]string, len(identities))

	for _, identity := range identities {
		if _, err := m.account.GetEmailIdentity(ctx, identity); err == nil {
			result[identity] = "Success"
		}
	}

	return result, nil
}

// SendEmail stores an email and returns the message ID.
func (m *MemoryStorage) SendEmail(ctx context.Context, email *SentEmail) (string, error) {
	recipients := email.Recipients
	if recipients == nil {
		recipients = &sesv2.Destination{ToAddresses: email.Destination}
	}

	sent := &sesv2.SentEmail{
		FromEmailAddress:     email.Source,
		Destination:          recipients,
		ReplyToAddresses:     email.ReplyToAddresses,
		Subject:              email.Subject,
		Body:                 email.Body,
		HTMLBody:             email.HTMLBody,
		RawData:              []byte(email.RawData),
		EmailTags:            email.Tags,
		ConfigurationSetName: email.ConfigurationSetName,
	}

	id, err := m.account.RecordEmail(ctx, sent)
	if err != nil {
		return "", fmt.Errorf("failed to record the message: %w", err)
	}

	return id, nil
}

// GetMailbox returns the messages sent from the given address through either
// API.
func (m *MemoryStorage) GetMailbox(ctx context.Context, email string) ([]*SentEmail, error) {
	sent, err := m.account.GetSentEmails(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to read the sent messages: %w", err)
	}

	result := []*SentEmail{}

	for _, e := range sent {
		if sentBy(e.FromEmailAddress, email) {
			result = append(result, mailboxEmail(e))
		}
	}

	return result, nil
}

// mailboxEmail returns a message as the mailbox shows it.
func mailboxEmail(e *sesv2.SentEmail) *SentEmail {
	destination := []string{}
	if d := e.Destination; d != nil {
		destination = append(destination, slices.Concat(d.ToAddresses, d.CcAddresses, d.BccAddresses)...)
	}

	return &SentEmail{
		MessageID:            e.MessageID,
		Source:               e.FromEmailAddress,
		Subject:              e.Subject,
		Body:                 e.Body,
		HTMLBody:             e.HTMLBody,
		RawData:              string(e.RawData),
		Destination:          destination,
		ReplyToAddresses:     e.ReplyToAddresses,
		Tags:                 e.EmailTags,
		ConfigurationSetName: e.ConfigurationSetName,
		SentAt:               e.SentAt,
	}
}

// sentBy reports whether query names the sender, with or without display names.
// The domain of an address is not case sensitive, the part before it is.
func sentBy(sender, query string) bool {
	if sender == query {
		return true
	}

	localA, domainA, _ := strings.Cut(mailparse.Address(sender), "@")
	localB, domainB, _ := strings.Cut(mailparse.Address(query), "@")

	return localA == localB && strings.EqualFold(domainA, domainB)
}
