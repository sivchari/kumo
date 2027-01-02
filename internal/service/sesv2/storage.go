package sesv2

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/sivchari/kumo/internal/mailparse"
	"github.com/sivchari/kumo/internal/storage"
)

// Error codes.
const (
	errNotFound      = "NotFoundException"
	errAlreadyExists = "AlreadyExistsException"
	errBadRequest    = "BadRequestException"

	msgEmailTemplateNotExist    = "The email template does not exist"
	msgConfigurationSetNotExist = "The configuration set does not exist"
	msgIdentityNotExist         = "The email identity does not exist"

	identityTypeAddress = "EMAIL_ADDRESS"
	identityTypeDomain  = "DOMAIN"

	msgTemplateNameRequired = "TemplateName is required"
	msgDestinationRequired  = "Destination is required"

	statusFailed  = "FAILED"
	statusSuccess = "SUCCESS"
)

// Storage defines the interface for SES v2 storage operations.
type Storage interface {
	// Email Identity operations.
	CreateEmailIdentity(ctx context.Context, req *CreateEmailIdentityRequest) (*EmailIdentity, error)
	GetEmailIdentity(ctx context.Context, emailIdentity string) (*EmailIdentity, error)
	ListEmailIdentities(ctx context.Context, nextToken string, pageSize int32) ([]*EmailIdentity, string, error)
	DeleteEmailIdentity(ctx context.Context, emailIdentity string) error
	UpdateEmailIdentity(ctx context.Context, emailIdentity string, change func(*EmailIdentity) error) error

	// Account operations.
	GetAccount(ctx context.Context) (*GetAccountResponse, error)
	PutSuppressionSettings(ctx context.Context, settings *SuppressionSettings) error

	// Tag operations.
	ListTags(ctx context.Context, arn string) ([]Tag, error)
	UpdateTags(ctx context.Context, arn string, change func([]Tag) []Tag) error

	// Suppression list operations.
	PutSuppressedDestination(ctx context.Context, address, reason string) error
	GetSuppressedDestination(ctx context.Context, address string) (*SuppressedDestination, error)
	DeleteSuppressedDestination(ctx context.Context, address string) error
	ListSuppressedDestinations(ctx context.Context) ([]*SuppressedDestination, error)

	// Contact list operations.
	CreateContactList(ctx context.Context, list *ContactList) error
	GetContactList(ctx context.Context, name string) (*ContactList, error)
	ListContactLists(ctx context.Context) ([]*ContactList, error)
	UpdateContactList(ctx context.Context, list *ContactList) error
	DeleteContactList(ctx context.Context, name string) error

	// Configuration Set operations.
	CreateConfigurationSet(ctx context.Context, req *CreateConfigurationSetRequest) (*ConfigurationSet, error)
	GetConfigurationSet(ctx context.Context, name string) (*ConfigurationSet, error)
	ListConfigurationSets(ctx context.Context, nextToken string, pageSize int32) ([]string, string, error)
	DeleteConfigurationSet(ctx context.Context, name string) error
	UpdateConfigurationSet(ctx context.Context, name string, change func(*ConfigurationSet) error) error

	// Email Template operations.
	CreateEmailTemplate(ctx context.Context, req *CreateEmailTemplateRequest) (*EmailTemplate, error)
	GetEmailTemplate(ctx context.Context, name string) (*EmailTemplate, error)
	UpdateEmailTemplate(ctx context.Context, name string, req *UpdateEmailTemplateRequest) (*EmailTemplate, error)
	DeleteEmailTemplate(ctx context.Context, name string) error
	ListEmailTemplates(ctx context.Context, nextToken string, pageSize int32) ([]*EmailTemplate, string, error)
	// SetEventPublisher sets what delivers the events of messages.
	SetEventPublisher(publisher EventPublisher)

	// Send operations.
	SendEmail(ctx context.Context, req *SendEmailRequest) (string, error)

	SendBulkEmail(ctx context.Context, req *SendBulkEmailRequest) (*SendBulkEmailResponse, error)

	// Get sent emails (for testing purposes).
	GetSentEmails(ctx context.Context) ([]*SentEmail, error)
}

// Option is a configuration option for MemoryStorage.
type Option func(*MemoryStorage)

// WithDataDir enables persistent storage in the specified directory.
func WithDataDir(dir string) Option {
	return func(s *MemoryStorage) {
		s.dataDir = dir
	}
}

// Compile-time interface checks.
var (
	_ json.Marshaler   = (*MemoryStorage)(nil)
	_ json.Unmarshaler = (*MemoryStorage)(nil)
)

// MemoryStorage implements Storage with in-memory data structures.
type MemoryStorage struct {
	mu                sync.RWMutex                 `json:"-"`
	EmailIdentities   map[string]*EmailIdentity    `json:"emailIdentities"`
	ConfigurationSets map[string]*ConfigurationSet `json:"configurationSets"`
	EmailTemplates    map[string]*EmailTemplate    `json:"emailTemplates"`
	SentEmails        []*SentEmail                 `json:"sentEmails"`
	// Suppression is nil while the account has the settings of a new one.
	Suppression            *SuppressionSettings              `json:"suppression,omitempty"`
	SuppressedDestinations map[string]*SuppressedDestination `json:"suppressedDestinations"`
	ContactLists           map[string]*ContactList           `json:"contactLists"`
	// V1ImportedAt records when the file of SES v1 was imported.
	V1ImportedAt time.Time `json:"v1ImportedAt,omitzero"`
	dataDir      string
	// publisher delivers events; undelivered logs once what it cannot.
	publisher   EventPublisher
	undelivered sync.Once
}

// NewMemoryStorage creates a new in-memory storage.
func NewMemoryStorage(opts ...Option) *MemoryStorage {
	s := &MemoryStorage{SentEmails: make([]*SentEmail, 0)}
	s.makeMissingMaps()

	for _, o := range opts {
		o(s)
	}

	if s.dataDir != "" {
		_ = storage.Load(s.dataDir, "sesv2", s)
		s.importV1()
	}

	return s
}

// MarshalJSON serializes the storage state to JSON.
func (s *MemoryStorage) MarshalJSON() ([]byte, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	type Alias MemoryStorage

	data, err := json.Marshal(&struct{ *Alias }{Alias: (*Alias)(s)})
	if err != nil {
		return nil, fmt.Errorf("failed to marshal: %w", err)
	}

	return data, nil
}

// UnmarshalJSON restores the storage state from JSON.
func (s *MemoryStorage) UnmarshalJSON(data []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	type Alias MemoryStorage

	aux := &struct{ *Alias }{Alias: (*Alias)(s)}

	if err := json.Unmarshal(data, aux); err != nil {
		return fmt.Errorf("failed to unmarshal: %w", err)
	}

	s.makeMissingMaps()
	completeDkimTokens(s.EmailIdentities)

	return nil
}

// makeMissingMaps makes the maps that are nil.
func (s *MemoryStorage) makeMissingMaps() {
	if s.EmailIdentities == nil {
		s.EmailIdentities = make(map[string]*EmailIdentity)
	}

	if s.ConfigurationSets == nil {
		s.ConfigurationSets = make(map[string]*ConfigurationSet)
	}

	if s.EmailTemplates == nil {
		s.EmailTemplates = make(map[string]*EmailTemplate)
	}

	if s.SuppressedDestinations == nil {
		s.SuppressedDestinations = make(map[string]*SuppressedDestination)
	}

	if s.ContactLists == nil {
		s.ContactLists = make(map[string]*ContactList)
	}
}

// saveLocked persists the current state to disk while the caller holds the lock.
func (s *MemoryStorage) saveLocked() {
	if s.dataDir == "" {
		return
	}

	storage.ScheduleSave(s.dataDir, "sesv2", s.MarshalJSON)
}

// Close saves the storage state to disk if persistence is enabled.
func (s *MemoryStorage) Close() error {
	if s.dataDir == "" {
		return nil
	}

	if err := storage.Save(s.dataDir, "sesv2", s); err != nil {
		return fmt.Errorf("failed to save: %w", err)
	}

	return nil
}

// CreateEmailIdentity creates a new email identity.
func (s *MemoryStorage) CreateEmailIdentity(_ context.Context, req *CreateEmailIdentityRequest) (*EmailIdentity, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if req.EmailIdentity == "" {
		return nil, &IdentityError{
			Code:    errBadRequest,
			Message: "EmailIdentity is required",
		}
	}

	if _, exists := s.EmailIdentities[req.EmailIdentity]; exists {
		return nil, &IdentityError{
			Code:    errAlreadyExists,
			Message: "The email identity already exists",
		}
	}

	if name := req.ConfigurationSetName; name != "" {
		if _, exists := s.ConfigurationSets[name]; !exists {
			return nil, &IdentityError{Code: errNotFound, Message: msgConfigurationSetNotExist}
		}
	}

	identity := newEmailIdentity(req.EmailIdentity)
	identity.ConfigurationSetName = req.ConfigurationSetName
	identity.Tags = slices.Clone(req.Tags)
	identity.DkimAttributes = dkimFor(req.EmailIdentity, req.DkimSigningAttributes)
	s.EmailIdentities[req.EmailIdentity] = identity

	s.saveLocked()

	return identity.clone(), nil
}

// newEmailIdentity returns a verified identity: kumo has no mail or DNS to
// verify it with.
func newEmailIdentity(name string) *EmailIdentity {
	identityType := identityTypeAddress
	if !strings.Contains(name, "@") {
		identityType = identityTypeDomain
	}

	return &EmailIdentity{
		IdentityName:             name,
		IdentityType:             identityType,
		VerifiedForSendingStatus: true,
		DkimAttributes:           dkimFor(name, nil),
	}
}

// GetEmailIdentity retrieves an email identity.
func (s *MemoryStorage) GetEmailIdentity(_ context.Context, emailIdentity string) (*EmailIdentity, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	identity, exists := s.EmailIdentities[emailIdentity]
	if !exists {
		return nil, &IdentityError{Code: errNotFound, Message: msgIdentityNotExist}
	}

	return identity.clone(), nil
}

// ListEmailIdentities lists all email identities.
func (s *MemoryStorage) ListEmailIdentities(_ context.Context, nextToken string, pageSize int32) ([]*EmailIdentity, string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	identities := make([]*EmailIdentity, 0, len(s.EmailIdentities))
	for _, identity := range s.EmailIdentities {
		identities = append(identities, identity.clone())
	}

	return Paginate(identities, func(i *EmailIdentity) string { return i.IdentityName }, nextToken, int(pageSize))
}

// DeleteEmailIdentity deletes an email identity.
func (s *MemoryStorage) DeleteEmailIdentity(_ context.Context, emailIdentity string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, exists := s.EmailIdentities[emailIdentity]; !exists {
		return &IdentityError{Code: errNotFound, Message: msgIdentityNotExist}
	}

	delete(s.EmailIdentities, emailIdentity)

	s.saveLocked()

	return nil
}

// CreateConfigurationSet creates a new configuration set.
func (s *MemoryStorage) CreateConfigurationSet(_ context.Context, req *CreateConfigurationSetRequest) (*ConfigurationSet, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if req.ConfigurationSetName == "" {
		return nil, &IdentityError{
			Code:    errBadRequest,
			Message: "ConfigurationSetName is required",
		}
	}

	if _, exists := s.ConfigurationSets[req.ConfigurationSetName]; exists {
		return nil, &IdentityError{
			Code:    errAlreadyExists,
			Message: "The configuration set already exists",
		}
	}

	configSet := &ConfigurationSet{
		Name:               req.ConfigurationSetName,
		DeliveryOptions:    req.DeliveryOptions,
		ReputationOptions:  req.ReputationOptions,
		SendingOptions:     req.SendingOptions,
		TrackingOptions:    req.TrackingOptions,
		SuppressionOptions: req.SuppressionOptions,
		VdmOptions:         req.VdmOptions,
		ArchivingOptions:   req.ArchivingOptions,
		Tags:               req.Tags,
	}

	if configSet.SendingOptions == nil {
		configSet.SendingOptions = &SendingOptions{SendingEnabled: true}
	}

	s.ConfigurationSets[req.ConfigurationSetName] = configSet

	s.saveLocked()

	return configSet.clone(), nil
}

// GetConfigurationSet retrieves a configuration set.
func (s *MemoryStorage) GetConfigurationSet(_ context.Context, name string) (*ConfigurationSet, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	configSet, exists := s.ConfigurationSets[name]
	if !exists {
		return nil, &IdentityError{Code: errNotFound, Message: msgConfigurationSetNotExist}
	}

	return configSet.clone(), nil
}

// ListConfigurationSets lists all configuration sets.
func (s *MemoryStorage) ListConfigurationSets(_ context.Context, nextToken string, pageSize int32) ([]string, string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	names := slices.Collect(maps.Keys(s.ConfigurationSets))

	return Paginate(names, func(name string) string { return name }, nextToken, int(pageSize))
}

// UpdateConfigurationSet applies change to the set name. The set stays as it
// was if change returns an error.
func (s *MemoryStorage) UpdateConfigurationSet(_ context.Context, name string, change func(*ConfigurationSet) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	set, exists := s.ConfigurationSets[name]
	if !exists {
		return &IdentityError{Code: errNotFound, Message: msgConfigurationSetNotExist}
	}

	changed := set.clone()
	if err := change(changed); err != nil {
		return err
	}

	s.ConfigurationSets[name] = changed

	s.saveLocked()

	return nil
}

// DeleteConfigurationSet deletes a configuration set.
func (s *MemoryStorage) DeleteConfigurationSet(_ context.Context, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, exists := s.ConfigurationSets[name]; !exists {
		return &IdentityError{Code: errNotFound, Message: msgConfigurationSetNotExist}
	}

	delete(s.ConfigurationSets, name)

	s.saveLocked()

	return nil
}

// CreateEmailTemplate creates a new email template.
func (s *MemoryStorage) CreateEmailTemplate(_ context.Context, req *CreateEmailTemplateRequest) (*EmailTemplate, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if req.TemplateName == "" {
		return nil, &IdentityError{
			Code:    errBadRequest,
			Message: msgTemplateNameRequired,
		}
	}

	if req.TemplateContent == nil {
		return nil, &IdentityError{
			Code:    errBadRequest,
			Message: "TemplateContent is required",
		}
	}

	if _, exists := s.EmailTemplates[req.TemplateName]; exists {
		return nil, &IdentityError{
			Code:    errAlreadyExists,
			Message: "The email template already exists",
		}
	}

	tmpl := &EmailTemplate{
		Name:             req.TemplateName,
		TemplateContent:  clonePointer(req.TemplateContent),
		CreatedTimestamp: time.Now(),
	}

	s.EmailTemplates[req.TemplateName] = tmpl

	s.saveLocked()

	return tmpl.clone(), nil
}

// GetEmailTemplate retrieves an email template.
func (s *MemoryStorage) GetEmailTemplate(_ context.Context, name string) (*EmailTemplate, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	tmpl, exists := s.EmailTemplates[name]
	if !exists {
		return nil, &IdentityError{
			Code:    errNotFound,
			Message: msgEmailTemplateNotExist,
		}
	}

	return tmpl.clone(), nil
}

// UpdateEmailTemplate replaces the content of an existing email template.
func (s *MemoryStorage) UpdateEmailTemplate(_ context.Context, name string, req *UpdateEmailTemplateRequest) (*EmailTemplate, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if req.TemplateContent == nil {
		return nil, &IdentityError{
			Code:    errBadRequest,
			Message: "TemplateContent is required",
		}
	}

	tmpl, exists := s.EmailTemplates[name]
	if !exists {
		return nil, &IdentityError{
			Code:    errNotFound,
			Message: msgEmailTemplateNotExist,
		}
	}

	tmpl.TemplateContent = clonePointer(req.TemplateContent)

	s.saveLocked()

	return tmpl.clone(), nil
}

// DeleteEmailTemplate deletes an email template.
func (s *MemoryStorage) DeleteEmailTemplate(_ context.Context, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, exists := s.EmailTemplates[name]; !exists {
		return &IdentityError{
			Code:    errNotFound,
			Message: msgEmailTemplateNotExist,
		}
	}

	delete(s.EmailTemplates, name)

	s.saveLocked()

	return nil
}

// ListEmailTemplates lists all email templates.
func (s *MemoryStorage) ListEmailTemplates(_ context.Context, nextToken string, pageSize int32) ([]*EmailTemplate, string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	templates := make([]*EmailTemplate, 0, len(s.EmailTemplates))
	for _, tmpl := range s.EmailTemplates {
		templates = append(templates, tmpl.clone())
	}

	return Paginate(templates, func(t *EmailTemplate) string { return t.Name }, nextToken, int(pageSize))
}

// SendEmail sends an email (stores it for testing).
//
// A sender that is not verified is accepted, unlike AWS, as many setups send
// without verifying one first.
func (s *MemoryStorage) SendEmail(ctx context.Context, req *SendEmailRequest) (string, error) {
	sent, err := s.recordSendRequest(req)
	if err != nil {
		return "", err
	}

	s.publishSendEvents(ctx, sent)

	return sent.MessageID, nil
}

// recordSendRequest adds the message of req to the sent list.
func (s *MemoryStorage) recordSendRequest(req *SendEmailRequest) (*SentEmail, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if req.Content == nil {
		return nil, &IdentityError{
			Code:    errBadRequest,
			Message: "Content is required",
		}
	}

	if req.Content.Raw == nil && req.Content.Simple == nil && req.Content.Template == nil {
		return nil, &IdentityError{
			Code:    errBadRequest,
			Message: "Content must contain one of Simple, Raw, or Template",
		}
	}

	// Destination is not required when Content.Raw is set,
	// because recipients can be extracted from MIME headers.
	hasDestination := req.Destination != nil &&
		(len(req.Destination.ToAddresses) > 0 ||
			len(req.Destination.CcAddresses) > 0 ||
			len(req.Destination.BccAddresses) > 0)

	if !hasDestination && req.Content.Raw == nil {
		return nil, &IdentityError{
			Code:    errBadRequest,
			Message: msgDestinationRequired,
		}
	}

	sentEmail := envelopeOf(req)
	if err := s.populateSentEmailContent(req.Content, sentEmail, hasDestination); err != nil {
		return nil, err
	}

	// Checked after the content, as a raw message may be what names the set.
	sentEmail.ConfigurationSetName = s.configurationSetFor(sentEmail.ConfigurationSetName, sentEmail.FromEmailAddress)
	if err := s.checkConfigurationSet(sentEmail.ConfigurationSetName); err != nil {
		return nil, err
	}

	s.SentEmails = append(s.SentEmails, sentEmail)

	s.saveLocked()

	return sentEmail, nil
}

// envelopeOf returns the record of a message with what the request says about
// it apart from its content.
func envelopeOf(req *SendEmailRequest) *SentEmail {
	return &SentEmail{
		MessageID:                      uuid.New().String(),
		FromEmailAddress:               req.FromEmailAddress,
		FromEmailAddressIdentityArn:    req.FromEmailAddressIdentityArn,
		Destination:                    cloneDestination(req.Destination),
		ReplyToAddresses:               req.ReplyToAddresses,
		FeedbackForwardingEmailAddress: req.FeedbackForwardingEmailAddress,
		EmailTags:                      req.EmailTags,
		ListManagementOptions:          req.ListManagementOptions,
		ConfigurationSetName:           req.ConfigurationSetName,
		SentAt:                         time.Now(),
	}
}

// bulkEnvelopeOf returns the record of a bulk entry apart from its content. The
// tags and headers of the entry take the place of the default ones of the same
// name.
func bulkEnvelopeOf(req *SendBulkEmailRequest, entry *BulkEmailEntry, defaultTemplate *Template) *SentEmail {
	return &SentEmail{
		MessageID:                      uuid.New().String(),
		FromEmailAddress:               req.FromEmailAddress,
		FromEmailAddressIdentityArn:    req.FromEmailAddressIdentityArn,
		Destination:                    cloneDestination(entry.Destination),
		ReplyToAddresses:               req.ReplyToAddresses,
		FeedbackForwardingEmailAddress: req.FeedbackForwardingEmailAddress,
		Headers: overrideByName(defaultTemplate.Headers, entry.ReplacementHeaders,
			func(h MessageHeader) string { return strings.ToLower(h.Name) }),
		Attachments: defaultTemplate.Attachments,
		EmailTags: overrideByName(req.DefaultEmailTags, entry.ReplacementTags,
			func(t MessageTag) string { return t.Name }),
		ConfigurationSetName: req.ConfigurationSetName,
		SentAt:               time.Now(),
	}
}

// overrideByName returns the defaults that no replacement has the name of,
// followed by the replacements.
func overrideByName[T any](defaults, replacements []T, name func(T) string) []T {
	replaced := make(map[string]bool, len(replacements))
	for _, r := range replacements {
		replaced[name(r)] = true
	}

	kept := slices.DeleteFunc(slices.Clone(defaults), func(d T) bool { return replaced[name(d)] })

	return append(kept, replacements...)
}

// populateSentEmailContent must be called with s.mu held.
func (s *MemoryStorage) populateSentEmailContent(content *EmailContent, sent *SentEmail, hasDestination bool) error {
	switch {
	case content.Raw != nil:
		populateRawEmail(sent, content.Raw.Data, hasDestination)
	case content.Simple != nil:
		sent.Subject, sent.Body, sent.HTMLBody = extractSimpleEmailContent(content.Simple)
		sent.Headers, sent.Attachments = content.Simple.Headers, content.Simple.Attachments
	case content.Template != nil:
		tmpl, err := s.resolveSendTemplate(content.Template)
		if err != nil {
			return err
		}

		sent.Headers, sent.Attachments = content.Template.Headers, content.Template.Attachments

		if err := populateTemplatedEmail(sent, tmpl, content.Template.TemplateName, content.Template.TemplateData); err != nil {
			return &IdentityError{Code: errBadRequest, Message: err.Error()}
		}
	}

	return nil
}

// SendBulkEmail sends one email per BulkEmailEntry, recording each as a SentEmail.
//
// AWS SES v2 returns HTTP 200 with per-entry status even when individual entries
// fail validation. Errors at the request level (missing entries, missing template,
// unknown template) result in HTTP 400.
func (s *MemoryStorage) SendBulkEmail(ctx context.Context, req *SendBulkEmailRequest) (*SendBulkEmailResponse, error) {
	sent, response, err := s.recordBulkRequest(req)
	if err != nil {
		return nil, err
	}

	s.publishSendEvents(ctx, sent...)

	return response, nil
}

// recordBulkRequest adds the messages of req to the sent list and returns them
// with the results of the entries.
func (s *MemoryStorage) recordBulkRequest(req *SendBulkEmailRequest) ([]*SentEmail, *SendBulkEmailResponse, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	tmpl, defaultTemplate, err := s.validateBulkEmailRequest(req)
	if err != nil {
		return nil, nil, err
	}

	var messages []*SentEmail

	results := make([]BulkEmailEntryResult, 0, len(req.BulkEmailEntries))

	for _, entry := range req.BulkEmailEntries {
		sent, result := buildBulkEmailEntry(req, &entry, defaultTemplate, tmpl)
		if sent != nil {
			messages = append(messages, sent)
		}

		results = append(results, result)
	}

	s.SentEmails = append(s.SentEmails, messages...)

	s.saveLocked()

	return messages, &SendBulkEmailResponse{BulkEmailEntryResults: results}, nil
}

// validateBulkEmailRequest checks the top-level request and resolves the template.
// Must be called with s.mu held.
func (s *MemoryStorage) validateBulkEmailRequest(req *SendBulkEmailRequest) (*EmailTemplate, *Template, error) {
	if len(req.BulkEmailEntries) == 0 {
		return nil, nil, &IdentityError{
			Code:    errBadRequest,
			Message: "BulkEmailEntries is required",
		}
	}

	if req.DefaultContent == nil || req.DefaultContent.Template == nil {
		return nil, nil, &IdentityError{
			Code:    errBadRequest,
			Message: "DefaultContent.Template is required",
		}
	}

	req.ConfigurationSetName = s.configurationSetFor(req.ConfigurationSetName, req.FromEmailAddress)
	if err := s.checkConfigurationSet(req.ConfigurationSetName); err != nil {
		return nil, nil, err
	}

	defaultTemplate := req.DefaultContent.Template

	tmpl, err := s.resolveSendTemplate(defaultTemplate)
	if err != nil {
		return nil, nil, err
	}

	return tmpl, defaultTemplate, nil
}

// buildBulkEmailEntry computes the recorded SentEmail (nil on per-entry failure)
// and the per-entry result for a single BulkEmailEntry.
func buildBulkEmailEntry(req *SendBulkEmailRequest, entry *BulkEmailEntry, defaultTemplate *Template, tmpl *EmailTemplate) (*SentEmail, BulkEmailEntryResult) {
	hasDestination := entry.Destination != nil &&
		(len(entry.Destination.ToAddresses) > 0 ||
			len(entry.Destination.CcAddresses) > 0 ||
			len(entry.Destination.BccAddresses) > 0)

	if !hasDestination {
		return nil, BulkEmailEntryResult{
			Status: statusFailed,
			Error:  msgDestinationRequired,
		}
	}

	templateData, err := bulkTemplateData(entry, defaultTemplate)
	if err != nil {
		return nil, BulkEmailEntryResult{Status: statusFailed, Error: err.Error()}
	}

	sent := bulkEnvelopeOf(req, entry, defaultTemplate)
	if err := populateTemplatedEmail(sent, tmpl, defaultTemplate.TemplateName, templateData); err != nil {
		return nil, BulkEmailEntryResult{Status: statusFailed, Error: err.Error()}
	}

	return sent, BulkEmailEntryResult{
		Status:    statusSuccess,
		MessageID: sent.MessageID,
	}
}

// bulkTemplateData returns the template data for a bulk entry. Replacement data
// with values replaces the default data entirely, an object without any leaves
// it, and an empty string is invalid JSON and fails the entry.
func bulkTemplateData(entry *BulkEmailEntry, defaultTemplate *Template) (string, error) {
	if entry.ReplacementEmailContent == nil || entry.ReplacementEmailContent.ReplacementTemplate == nil {
		return defaultTemplate.TemplateData, nil
	}

	replacement := entry.ReplacementEmailContent.ReplacementTemplate.ReplacementTemplateData
	if replacement == nil {
		return defaultTemplate.TemplateData, nil
	}

	if *replacement == "" {
		return "", fmt.Errorf("ReplacementTemplateData must be a JSON object")
	}

	var values map[string]any
	if json.Unmarshal([]byte(*replacement), &values) == nil && values != nil && len(values) == 0 {
		return defaultTemplate.TemplateData, nil
	}

	return *replacement, nil
}

// cloneDestination returns a deep copy of a destination to avoid aliasing.
func cloneDestination(src *Destination) *Destination {
	if src == nil {
		return nil
	}

	clone := &Destination{}

	if len(src.ToAddresses) > 0 {
		clone.ToAddresses = append([]string{}, src.ToAddresses...)
	}

	if len(src.CcAddresses) > 0 {
		clone.CcAddresses = append([]string{}, src.CcAddresses...)
	}

	if len(src.BccAddresses) > 0 {
		clone.BccAddresses = append([]string{}, src.BccAddresses...)
	}

	return clone
}

// GetSentEmails returns all sent emails (for testing).
func (s *MemoryStorage) GetSentEmails(_ context.Context) ([]*SentEmail, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	// Recorded messages are never changed, so the list alone is copied.
	return slices.Clone(s.SentEmails), nil
}

// populateRawEmail fills sent with what the raw message data shows. The sender,
// the recipients and the configuration set of the request take precedence over
// those of the headers.
func populateRawEmail(sent *SentEmail, data []byte, hasDestination bool) {
	message := mailparse.Parse(data)

	sent.RawData = data
	sent.Subject, sent.Body, sent.HTMLBody = message.Subject, message.Text, message.HTML
	sent.ConfigurationSetName = cmp.Or(sent.ConfigurationSetName, message.ConfigurationSet)

	if sent.FromEmailAddress == "" {
		sent.FromEmailAddress = message.From
	}

	if !hasDestination {
		sent.Destination = &Destination{ToAddresses: message.To, CcAddresses: message.Cc, BccAddresses: message.Bcc}
	}
}

// extractSimpleEmailContent extracts subject, text body, and HTML body from a SimpleEmail.
func extractSimpleEmailContent(simple *SimpleEmail) (subject, textBody, htmlBody string) {
	if simple == nil {
		return "", "", ""
	}

	if simple.Subject != nil {
		subject = simple.Subject.Data
	}

	if simple.Body == nil {
		return subject, "", ""
	}

	if simple.Body.Text != nil {
		textBody = simple.Body.Text.Data
	}

	if simple.Body.HTML != nil {
		htmlBody = simple.Body.HTML.Data
	}

	return subject, textBody, htmlBody
}
