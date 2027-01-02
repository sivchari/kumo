// Package sesv2 provides SES v2 service emulation for kumo.
package sesv2

import (
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	"github.com/sivchari/kumo/internal/service"
)

// epochSeconds is a time.Time-compatible value that JSON-marshals as a
// Unix-epoch number (with optional fractional seconds). The AWS SES v2
// rest-json protocol uses this representation for Timestamp shapes; the
// SDK's deserializer rejects ISO 8601 strings with
// "expected Timestamp to be a JSON Number, got string instead".
type epochSeconds time.Time

// MarshalJSON implements json.Marshaler.
func (t epochSeconds) MarshalJSON() ([]byte, error) {
	secs := float64(time.Time(t).UnixNano()) / 1e9

	return []byte(strconv.FormatFloat(secs, 'f', -1, 64)), nil
}

// EmailIdentity represents an email identity (email address or domain).
type EmailIdentity struct {
	IdentityName             string
	IdentityType             string // EMAIL_ADDRESS or DOMAIN
	VerifiedForSendingStatus bool
	DkimAttributes           *DkimAttributes
	ConfigurationSetName     string
	Tags                     []Tag
	// Feedback is forwarded unless turned off, as the zero value of the
	// identities saved before it was a setting has to say.
	FeedbackForwardingDisabled bool
	MailFromDomain             string
	BehaviorOnMxFailure        string
}

// DkimAttributes represents DKIM configuration for an identity.
type DkimAttributes struct {
	SigningEnabled          bool
	Status                  string // PENDING, SUCCESS, FAILED, NOT_STARTED, TEMPORARY_FAILURE
	SigningAttributesOrigin string
	Tokens                  []string
}

// requestTime reads the epoch seconds of a request as well as the RFC 3339
// text that is saved.
type requestTime struct{ time.Time }

// UnmarshalJSON implements json.Unmarshaler.
func (t *requestTime) UnmarshalJSON(data []byte) error {
	var seconds float64
	if err := json.Unmarshal(data, &seconds); err == nil {
		t.Time = time.Unix(0, int64(seconds*float64(time.Second))).UTC()

		return nil
	}

	if err := t.Time.UnmarshalJSON(data); err != nil {
		return fmt.Errorf("invalid time: %w", err)
	}

	return nil
}

// ConfigurationSet represents an SES configuration set.
type ConfigurationSet struct {
	Name               string
	DeliveryOptions    *DeliveryOptions
	ReputationOptions  *ReputationOptions
	SendingOptions     *SendingOptions
	TrackingOptions    *TrackingOptions
	SuppressionOptions *SuppressionOptions
	VdmOptions         *VdmOptions
	ArchivingOptions   *ArchivingOptions
	Tags               []Tag
	EventDestinations  []*EventDestination
}

// EventDestination is where the events of the messages of a configuration set
// go.
type EventDestination struct {
	Name                       string                      `json:"Name"`
	Enabled                    bool                        `json:"Enabled"`
	MatchingEventTypes         []string                    `json:"MatchingEventTypes"`
	SnsDestination             *SnsDestination             `json:"SnsDestination,omitempty"`
	EventBridgeDestination     *EventBridgeDestination     `json:"EventBridgeDestination,omitempty"`
	KinesisFirehoseDestination *KinesisFirehoseDestination `json:"KinesisFirehoseDestination,omitempty"`
	CloudWatchDestination      *CloudWatchDestination      `json:"CloudWatchDestination,omitempty"`
	PinpointDestination        *PinpointDestination        `json:"PinpointDestination,omitempty"`
}

// SnsDestination names the topic that receives events.
type SnsDestination struct {
	TopicArn string `json:"TopicArn"`
}

// EventBridgeDestination names the event bus that receives events.
type EventBridgeDestination struct {
	EventBusArn string `json:"EventBusArn"`
}

// KinesisFirehoseDestination names the delivery stream that receives events.
type KinesisFirehoseDestination struct {
	DeliveryStreamArn string `json:"DeliveryStreamArn"`
	IamRoleArn        string `json:"IamRoleArn"`
}

// CloudWatchDestination counts events in metrics.
type CloudWatchDestination struct {
	DimensionConfigurations []DimensionConfiguration `json:"DimensionConfigurations"`
}

// DimensionConfiguration is a dimension of the metrics of events.
type DimensionConfiguration struct {
	DimensionName         string `json:"DimensionName"`
	DimensionValueSource  string `json:"DimensionValueSource"`
	DefaultDimensionValue string `json:"DefaultDimensionValue"`
}

// PinpointDestination names the Pinpoint project that receives events.
type PinpointDestination struct {
	ApplicationArn string `json:"ApplicationArn"`
}

// EventDestinationRequest is the request for creating and updating an event
// destination.
type EventDestinationRequest struct {
	EventDestinationName string            `json:"EventDestinationName,omitempty"`
	EventDestination     *EventDestination `json:"EventDestination,omitempty"`
}

// destination returns the destination of the request under name.
func (r *EventDestinationRequest) destination(name string) *EventDestination {
	destination := &EventDestination{}
	if r.EventDestination != nil {
		destination = r.EventDestination
	}

	destination.Name = name

	return destination
}

// GetEventDestinationsResponse is the response for
// GetConfigurationSetEventDestinations.
type GetEventDestinationsResponse struct {
	EventDestinations []*EventDestination `json:"EventDestinations"`
}

// MessageEvent is what SES tells event destinations about a message.
type MessageEvent struct {
	EventType string    `json:"eventType"`
	Mail      EventMail `json:"mail"`
	Send      struct{}  `json:"send"`
}

// EventMail describes the message of an event.
type EventMail struct {
	Timestamp        string              `json:"timestamp"`
	MessageID        string              `json:"messageId"`
	Source           string              `json:"source"`
	SourceArn        string              `json:"sourceArn"`
	SendingAccountID string              `json:"sendingAccountId"`
	Destination      []string            `json:"destination"`
	HeadersTruncated bool                `json:"headersTruncated"`
	Headers          []EventHeader       `json:"headers"`
	CommonHeaders    EventCommonHeaders  `json:"commonHeaders"`
	Tags             map[string][]string `json:"tags"`
}

// EventHeader is a header of the message of an event.
type EventHeader struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// EventCommonHeaders are the usual headers of the message of an event.
type EventCommonHeaders struct {
	From      []string `json:"from"`
	To        []string `json:"to,omitempty"`
	Cc        []string `json:"cc,omitempty"`
	Subject   string   `json:"subject"`
	MessageID string   `json:"messageId"`
}

// DeliveryOptions represents delivery options for a configuration set.
type DeliveryOptions struct {
	TLSPolicy          string `json:"TlsPolicy,omitempty"`
	SendingPoolName    string `json:"SendingPoolName,omitempty"`
	MaxDeliverySeconds *int64 `json:"MaxDeliverySeconds,omitempty"`
}

// ReputationOptions represents reputation options for a configuration set.
type ReputationOptions struct {
	ReputationMetricsEnabled bool
	LastFreshStart           *requestTime `json:"LastFreshStart,omitempty"`
}

// reputationOptionsResponse is ReputationOptions as a response gives it.
type reputationOptionsResponse struct {
	ReputationMetricsEnabled bool          `json:"ReputationMetricsEnabled"`
	LastFreshStart           *epochSeconds `json:"LastFreshStart,omitempty"`
}

// SuppressionOptions represents the suppression list preferences of a
// configuration set.
type SuppressionOptions struct {
	SuppressedReasons []string               `json:"SuppressedReasons,omitempty"`
	SuppressionScope  string                 `json:"SuppressionScope,omitempty"`
	ValidationOptions *SuppressionValidation `json:"ValidationOptions,omitempty"`
}

// SuppressionValidation represents the validation of addresses before sending.
type SuppressionValidation struct {
	ConditionThreshold *SuppressionConditionThreshold `json:"ConditionThreshold,omitempty"`
}

// SuppressionConditionThreshold represents when validation holds a message back.
type SuppressionConditionThreshold struct {
	ConditionThresholdEnabled  string                          `json:"ConditionThresholdEnabled,omitempty"`
	OverallConfidenceThreshold *SuppressionConfidenceThreshold `json:"OverallConfidenceThreshold,omitempty"`
}

// SuppressionConfidenceThreshold represents the confidence a verdict needs.
type SuppressionConfidenceThreshold struct {
	ConfidenceVerdictThreshold string `json:"ConfidenceVerdictThreshold,omitempty"`
}

// VdmOptions represents the Virtual Deliverability Manager preferences of a
// configuration set.
type VdmOptions struct {
	DashboardOptions *DashboardOptions `json:"DashboardOptions,omitempty"`
	GuardianOptions  *GuardianOptions  `json:"GuardianOptions,omitempty"`
}

// DashboardOptions turns the engagement metrics of a set on or off.
type DashboardOptions struct {
	EngagementMetrics string `json:"EngagementMetrics,omitempty"`
}

// GuardianOptions turns the optimized shared delivery of a set on or off.
type GuardianOptions struct {
	OptimizedSharedDelivery string `json:"OptimizedSharedDelivery,omitempty"`
}

// ArchivingOptions names the archive of the messages of a set.
type ArchivingOptions struct {
	ArchiveArn string `json:"ArchiveArn,omitempty"`
}

// SendingOptions represents sending options for a configuration set.
type SendingOptions struct {
	SendingEnabled bool
}

// TrackingOptions represents tracking options for a configuration set.
type TrackingOptions struct {
	CustomRedirectDomain string `json:"CustomRedirectDomain,omitempty"`
	HTTPSPolicy          string `json:"HttpsPolicy,omitempty"`
}

// SentEmail represents a sent email for debugging purposes.
type SentEmail struct {
	MessageID                      string                 `json:"MessageId"`
	FromEmailAddress               string                 `json:"FromEmailAddress"`
	FromEmailAddressIdentityArn    string                 `json:"FromEmailAddressIdentityArn,omitempty"`
	Destination                    *Destination           `json:"Destination,omitempty"`
	ReplyToAddresses               []string               `json:"ReplyToAddresses,omitempty"`
	FeedbackForwardingEmailAddress string                 `json:"FeedbackForwardingEmailAddress,omitempty"`
	Subject                        string                 `json:"Subject,omitempty"`
	Body                           string                 `json:"Body,omitempty"`
	HTMLBody                       string                 `json:"HTMLBody,omitempty"`
	RawData                        []byte                 `json:"RawData,omitempty"`
	Headers                        []MessageHeader        `json:"Headers,omitempty"`
	Attachments                    []Attachment           `json:"Attachments,omitempty"`
	TemplateName                   string                 `json:"TemplateName,omitempty"`
	TemplateData                   string                 `json:"TemplateData,omitempty"`
	EmailTags                      []MessageTag           `json:"EmailTags,omitempty"`
	ListManagementOptions          *ListManagementOptions `json:"ListManagementOptions,omitempty"`
	ConfigurationSetName           string                 `json:"ConfigurationSetName,omitempty"`
	SentAt                         time.Time              `json:"SentAt"`
}

// MessageHeader is a header that a request adds to a message.
type MessageHeader struct {
	Name  string `json:"Name"`
	Value string `json:"Value"`
}

// Attachment is a file that a request attaches to a message.
type Attachment struct {
	FileName                string `json:"FileName,omitempty"`
	RawContent              []byte `json:"RawContent,omitempty"`
	ContentType             string `json:"ContentType,omitempty"`
	ContentDisposition      string `json:"ContentDisposition,omitempty"`
	ContentDescription      string `json:"ContentDescription,omitempty"`
	ContentID               string `json:"ContentId,omitempty"`
	ContentTransferEncoding string `json:"ContentTransferEncoding,omitempty"`
}

// ListManagementOptions names the contact list and topic of a message.
type ListManagementOptions struct {
	ContactListName string `json:"ContactListName,omitempty"`
	TopicName       string `json:"TopicName,omitempty"`
}

// EmailTemplate represents an SES v2 email template.
type EmailTemplate struct {
	Name             string
	TemplateContent  *EmailTemplateContent
	CreatedTimestamp time.Time
}

// EmailTemplateContent represents the renderable parts of an email template.
type EmailTemplateContent struct {
	Subject string `json:"Subject,omitempty"`
	Text    string `json:"Text,omitempty"`
	HTML    string `json:"Html,omitempty"`
}

// EmailTemplateMetadata describes a template entry returned by ListEmailTemplates.
type EmailTemplateMetadata struct {
	TemplateName     string       `json:"TemplateName,omitempty"`
	CreatedTimestamp epochSeconds `json:"CreatedTimestamp,omitempty"`
}

// Destination represents email destinations.
type Destination struct {
	ToAddresses  []string `json:"ToAddresses,omitempty"`
	CcAddresses  []string `json:"CcAddresses,omitempty"`
	BccAddresses []string `json:"BccAddresses,omitempty"`
}

// Tag represents a tag.
type Tag struct {
	Key   string `json:"Key"`
	Value string `json:"Value"`
}

// CreateEmailIdentityRequest is the request for CreateEmailIdentity.
type CreateEmailIdentityRequest struct {
	EmailIdentity         string            `json:"EmailIdentity"`
	ConfigurationSetName  string            `json:"ConfigurationSetName,omitempty"`
	DkimSigningAttributes *DkimSigningAttrs `json:"DkimSigningAttributes,omitempty"`
	Tags                  []Tag             `json:"Tags,omitempty"`
}

// DkimSigningAttrs represents DKIM signing attributes in request.
type DkimSigningAttrs struct {
	DomainSigningPrivateKey string `json:"DomainSigningPrivateKey,omitempty"`
	DomainSigningSelector   string `json:"DomainSigningSelector,omitempty"`
	NextSigningKeyLength    string `json:"NextSigningKeyLength,omitempty"`
}

// CreateEmailIdentityResponse is the response for CreateEmailIdentity.
type CreateEmailIdentityResponse struct {
	IdentityType             string          `json:"IdentityType,omitempty"`
	VerifiedForSendingStatus bool            `json:"VerifiedForSendingStatus"`
	DkimAttributes           *DkimAttributes `json:"DkimAttributes,omitempty"`
}

// GetEmailIdentityResponse is the response for GetEmailIdentity.
type GetEmailIdentityResponse struct {
	IdentityType             string              `json:"IdentityType,omitempty"`
	FeedbackForwardingStatus bool                `json:"FeedbackForwardingStatus"`
	VerifiedForSendingStatus bool                `json:"VerifiedForSendingStatus"`
	VerificationStatus       string              `json:"VerificationStatus,omitempty"`
	DkimAttributes           *DkimAttributes     `json:"DkimAttributes,omitempty"`
	MailFromAttributes       *MailFromAttributes `json:"MailFromAttributes,omitempty"`
	ConfigurationSetName     string              `json:"ConfigurationSetName,omitempty"`
	Tags                     []Tag               `json:"Tags,omitempty"`
}

// MailFromAttributes represents the MAIL FROM domain of an identity.
type MailFromAttributes struct {
	MailFromDomain       string `json:"MailFromDomain,omitempty"`
	MailFromDomainStatus string `json:"MailFromDomainStatus,omitempty"`
	BehaviorOnMxFailure  string `json:"BehaviorOnMxFailure,omitempty"`
}

// PutMailFromAttributesRequest is the request for
// PutEmailIdentityMailFromAttributes.
type PutMailFromAttributesRequest struct {
	MailFromDomain      string `json:"MailFromDomain,omitempty"`
	BehaviorOnMxFailure string `json:"BehaviorOnMxFailure,omitempty"`
}

// PutFeedbackAttributesRequest is the request for
// PutEmailIdentityFeedbackAttributes.
type PutFeedbackAttributesRequest struct {
	EmailForwardingEnabled bool `json:"EmailForwardingEnabled,omitempty"`
}

// PutDkimAttributesRequest is the request for PutEmailIdentityDkimAttributes.
type PutDkimAttributesRequest struct {
	SigningEnabled bool `json:"SigningEnabled,omitempty"`
}

// PutIdentityConfigurationSetRequest is the request for
// PutEmailIdentityConfigurationSetAttributes.
type PutIdentityConfigurationSetRequest struct {
	ConfigurationSetName string `json:"ConfigurationSetName,omitempty"`
}

// PutDkimSigningAttributesRequest is the request for
// PutEmailIdentityDkimSigningAttributes.
type PutDkimSigningAttributesRequest struct {
	SigningAttributesOrigin string            `json:"SigningAttributesOrigin,omitempty"`
	SigningAttributes       *DkimSigningAttrs `json:"SigningAttributes,omitempty"`
}

// PutDkimSigningAttributesResponse is the response for
// PutEmailIdentityDkimSigningAttributes.
type PutDkimSigningAttributesResponse struct {
	DkimStatus string   `json:"DkimStatus,omitempty"`
	DkimTokens []string `json:"DkimTokens,omitempty"`
}

// TagResourceRequest is the request for TagResource.
type TagResourceRequest struct {
	ResourceArn string `json:"ResourceArn"`
	Tags        []Tag  `json:"Tags"`
}

// ListTagsResponse is the response for ListTagsForResource.
type ListTagsResponse struct {
	Tags []Tag `json:"Tags"`
}

// GetAccountResponse is the response for GetAccount.
type GetAccountResponse struct {
	DedicatedIPAutoWarmupEnabled bool                `json:"DedicatedIpAutoWarmupEnabled"`
	EnforcementStatus            string              `json:"EnforcementStatus"`
	ProductionAccessEnabled      bool                `json:"ProductionAccessEnabled"`
	SendingEnabled               bool                `json:"SendingEnabled"`
	SendQuota                    SendQuota           `json:"SendQuota"`
	SuppressionAttributes        SuppressionSettings `json:"SuppressionAttributes"`
}

// SendQuota represents how much an account may send.
type SendQuota struct {
	Max24HourSend   float64 `json:"Max24HourSend"`
	MaxSendRate     float64 `json:"MaxSendRate"`
	SentLast24Hours float64 `json:"SentLast24Hours"`
}

// SuppressionSettings represents when the account suppresses an address.
type SuppressionSettings struct {
	SuppressedReasons    []string               `json:"SuppressedReasons"`
	ValidationAttributes *SuppressionValidation `json:"ValidationAttributes,omitempty"`
}

// SuppressedDestination represents an address of the suppression list.
type SuppressedDestination struct {
	EmailAddress   string
	Reason         string
	LastUpdateTime time.Time
}

// PutSuppressedDestinationRequest is the request for PutSuppressedDestination.
type PutSuppressedDestinationRequest struct {
	EmailAddress string `json:"EmailAddress"`
	Reason       string `json:"Reason"`
}

// suppressedDestinationResponse is SuppressedDestination as a response gives it.
type suppressedDestinationResponse struct {
	EmailAddress   string       `json:"EmailAddress"`
	Reason         string       `json:"Reason"`
	LastUpdateTime epochSeconds `json:"LastUpdateTime"`
}

// GetSuppressedDestinationResponse is the response for
// GetSuppressedDestination.
type GetSuppressedDestinationResponse struct {
	SuppressedDestination suppressedDestinationResponse `json:"SuppressedDestination"`
}

// ListSuppressedDestinationsResponse is the response for
// ListSuppressedDestinations.
type ListSuppressedDestinationsResponse struct {
	SuppressedDestinationSummaries []suppressedDestinationResponse `json:"SuppressedDestinationSummaries"`
	NextToken                      string                          `json:"NextToken,omitempty"`
}

// ContactList represents a contact list.
type ContactList struct {
	Name                 string    `json:"ContactListName"`
	Description          string    `json:"Description,omitempty"`
	Topics               []Topic   `json:"Topics,omitempty"`
	Tags                 []Tag     `json:"Tags,omitempty"`
	CreatedTimestamp     time.Time `json:"CreatedAt,omitzero"`
	LastUpdatedTimestamp time.Time `json:"UpdatedAt,omitzero"`
}

// Topic represents a subject that the contacts of a list can subscribe to.
type Topic struct {
	TopicName                 string `json:"TopicName"`
	DisplayName               string `json:"DisplayName"`
	Description               string `json:"Description,omitempty"`
	DefaultSubscriptionStatus string `json:"DefaultSubscriptionStatus"`
}

// GetContactListResponse is the response for GetContactList.
type GetContactListResponse struct {
	ContactListName      string       `json:"ContactListName"`
	Description          string       `json:"Description,omitempty"`
	Topics               []Topic      `json:"Topics,omitempty"`
	Tags                 []Tag        `json:"Tags,omitempty"`
	CreatedTimestamp     epochSeconds `json:"CreatedTimestamp"`
	LastUpdatedTimestamp epochSeconds `json:"LastUpdatedTimestamp"`
}

// ContactListSummary is an entry of ListContactLists.
type ContactListSummary struct {
	ContactListName      string       `json:"ContactListName"`
	LastUpdatedTimestamp epochSeconds `json:"LastUpdatedTimestamp"`
}

// ListContactListsResponse is the response for ListContactLists.
type ListContactListsResponse struct {
	ContactLists []ContactListSummary `json:"ContactLists"`
}

// TestRenderEmailTemplateRequest is the request for TestRenderEmailTemplate.
type TestRenderEmailTemplateRequest struct {
	TemplateData string `json:"TemplateData"`
}

// TestRenderEmailTemplateResponse is the response for TestRenderEmailTemplate.
type TestRenderEmailTemplateResponse struct {
	RenderedTemplate string `json:"RenderedTemplate"`
}

// ListEmailIdentitiesResponse is the response for ListEmailIdentities.
type ListEmailIdentitiesResponse struct {
	EmailIdentities []EmailIdentitySummary `json:"EmailIdentities,omitempty"`
	NextToken       string                 `json:"NextToken,omitempty"`
}

// EmailIdentitySummary represents an email identity summary.
type EmailIdentitySummary struct {
	IdentityName   string `json:"IdentityName,omitempty"`
	IdentityType   string `json:"IdentityType,omitempty"`
	SendingEnabled bool   `json:"SendingEnabled"`
}

// CreateConfigurationSetRequest is the request for CreateConfigurationSet.
type CreateConfigurationSetRequest struct {
	ConfigurationSetName string              `json:"ConfigurationSetName"`
	DeliveryOptions      *DeliveryOptions    `json:"DeliveryOptions,omitempty"`
	ReputationOptions    *ReputationOptions  `json:"ReputationOptions,omitempty"`
	SendingOptions       *SendingOptions     `json:"SendingOptions,omitempty"`
	TrackingOptions      *TrackingOptions    `json:"TrackingOptions,omitempty"`
	SuppressionOptions   *SuppressionOptions `json:"SuppressionOptions,omitempty"`
	VdmOptions           *VdmOptions         `json:"VdmOptions,omitempty"`
	ArchivingOptions     *ArchivingOptions   `json:"ArchivingOptions,omitempty"`
	Tags                 []Tag               `json:"Tags,omitempty"`
}

// GetConfigurationSetResponse is the response for GetConfigurationSet.
type GetConfigurationSetResponse struct {
	ConfigurationSetName string                     `json:"ConfigurationSetName,omitempty"`
	DeliveryOptions      *DeliveryOptions           `json:"DeliveryOptions,omitempty"`
	ReputationOptions    *reputationOptionsResponse `json:"ReputationOptions,omitempty"`
	SendingOptions       *SendingOptions            `json:"SendingOptions,omitempty"`
	TrackingOptions      *TrackingOptions           `json:"TrackingOptions,omitempty"`
	SuppressionOptions   *SuppressionOptions        `json:"SuppressionOptions,omitempty"`
	VdmOptions           *VdmOptions                `json:"VdmOptions,omitempty"`
	ArchivingOptions     *ArchivingOptions          `json:"ArchivingOptions,omitempty"`
	Tags                 []Tag                      `json:"Tags,omitempty"`
}

// PutVdmOptionsRequest is the request for PutConfigurationSetVdmOptions.
type PutVdmOptionsRequest struct {
	VdmOptions *VdmOptions `json:"VdmOptions,omitempty"`
}

// ListConfigurationSetsResponse is the response for ListConfigurationSets.
type ListConfigurationSetsResponse struct {
	ConfigurationSets []string `json:"ConfigurationSets,omitempty"`
	NextToken         string   `json:"NextToken,omitempty"`
}

// SendEmailRequest is the request for SendEmail.
type SendEmailRequest struct {
	FromEmailAddress               string                 `json:"FromEmailAddress,omitempty"`
	FromEmailAddressIdentityArn    string                 `json:"FromEmailAddressIdentityArn,omitempty"`
	Destination                    *Destination           `json:"Destination,omitempty"`
	ReplyToAddresses               []string               `json:"ReplyToAddresses,omitempty"`
	FeedbackForwardingEmailAddress string                 `json:"FeedbackForwardingEmailAddress,omitempty"`
	Content                        *EmailContent          `json:"Content,omitempty"`
	EmailTags                      []MessageTag           `json:"EmailTags,omitempty"`
	ListManagementOptions          *ListManagementOptions `json:"ListManagementOptions,omitempty"`
	ConfigurationSetName           string                 `json:"ConfigurationSetName,omitempty"`
}

// EmailContent represents the content of an email.
type EmailContent struct {
	Simple   *SimpleEmail `json:"Simple,omitempty"`
	Raw      *RawEmail    `json:"Raw,omitempty"`
	Template *Template    `json:"Template,omitempty"`
}

// SimpleEmail represents a simple email.
type SimpleEmail struct {
	Subject     *Content        `json:"Subject,omitempty"`
	Body        *Body           `json:"Body,omitempty"`
	Headers     []MessageHeader `json:"Headers,omitempty"`
	Attachments []Attachment    `json:"Attachments,omitempty"`
}

// RawEmail represents a raw email.
type RawEmail struct {
	Data []byte `json:"Data,omitempty"`
}

// Template represents a template email.
type Template struct {
	TemplateName    string                `json:"TemplateName,omitempty"`
	TemplateArn     string                `json:"TemplateArn,omitempty"`
	TemplateContent *EmailTemplateContent `json:"TemplateContent,omitempty"`
	TemplateData    string                `json:"TemplateData,omitempty"`
	Headers         []MessageHeader       `json:"Headers,omitempty"`
	Attachments     []Attachment          `json:"Attachments,omitempty"`
}

// Body represents the body of an email.
type Body struct {
	Text *Content `json:"Text,omitempty"`
	HTML *Content `json:"Html,omitempty"`
}

// Content represents text content.
type Content struct {
	Data    string `json:"Data,omitempty"`
	Charset string `json:"Charset,omitempty"`
}

// MessageTag represents a message tag.
type MessageTag struct {
	Name  string `json:"Name"`
	Value string `json:"Value"`
}

// SendEmailResponse is the response for SendEmail.
type SendEmailResponse struct {
	MessageID string `json:"MessageId,omitempty"`
}

// CreateEmailTemplateRequest is the request for CreateEmailTemplate.
type CreateEmailTemplateRequest struct {
	TemplateName    string                `json:"TemplateName"`
	TemplateContent *EmailTemplateContent `json:"TemplateContent,omitempty"`
}

// UpdateEmailTemplateRequest is the request for UpdateEmailTemplate.
type UpdateEmailTemplateRequest struct {
	TemplateContent *EmailTemplateContent `json:"TemplateContent,omitempty"`
}

// GetEmailTemplateResponse is the response for GetEmailTemplate.
type GetEmailTemplateResponse struct {
	TemplateName    string                `json:"TemplateName,omitempty"`
	TemplateContent *EmailTemplateContent `json:"TemplateContent,omitempty"`
}

// ListEmailTemplatesResponse is the response for ListEmailTemplates.
type ListEmailTemplatesResponse struct {
	TemplatesMetadata []EmailTemplateMetadata `json:"TemplatesMetadata,omitempty"`
	NextToken         string                  `json:"NextToken,omitempty"`
}

// SendBulkEmailRequest is the request for SendBulkEmail.
type SendBulkEmailRequest struct {
	FromEmailAddress               string            `json:"FromEmailAddress,omitempty"`
	FromEmailAddressIdentityArn    string            `json:"FromEmailAddressIdentityArn,omitempty"`
	ReplyToAddresses               []string          `json:"ReplyToAddresses,omitempty"`
	FeedbackForwardingEmailAddress string            `json:"FeedbackForwardingEmailAddress,omitempty"`
	DefaultContent                 *BulkEmailContent `json:"DefaultContent,omitempty"`
	BulkEmailEntries               []BulkEmailEntry  `json:"BulkEmailEntries,omitempty"`
	DefaultEmailTags               []MessageTag      `json:"DefaultEmailTags,omitempty"`
	ConfigurationSetName           string            `json:"ConfigurationSetName,omitempty"`
}

// BulkEmailContent represents the default content shared across all bulk entries.
type BulkEmailContent struct {
	Template *Template `json:"Template,omitempty"`
}

// BulkEmailEntry represents a single bulk-email destination entry.
type BulkEmailEntry struct {
	Destination             *Destination             `json:"Destination,omitempty"`
	ReplacementEmailContent *ReplacementEmailContent `json:"ReplacementEmailContent,omitempty"`
	ReplacementHeaders      []MessageHeader          `json:"ReplacementHeaders,omitempty"`
	ReplacementTags         []MessageTag             `json:"ReplacementTags,omitempty"`
}

// ReplacementEmailContent carries per-entry template overrides.
type ReplacementEmailContent struct {
	ReplacementTemplate *ReplacementTemplate `json:"ReplacementTemplate,omitempty"`
}

// ReplacementTemplate carries per-entry replacement template data.
type ReplacementTemplate struct {
	// ReplacementTemplateData is a pointer so an absent value (use the default
	// data) is distinguishable from an explicit one, including "{}" and "".
	ReplacementTemplateData *string `json:"ReplacementTemplateData,omitempty"`
}

// SendBulkEmailResponse is the response for SendBulkEmail.
type SendBulkEmailResponse struct {
	BulkEmailEntryResults []BulkEmailEntryResult `json:"BulkEmailEntryResults,omitempty"`
}

// BulkEmailEntryResult represents the result of a single bulk-email entry.
type BulkEmailEntryResult struct {
	Status    string `json:"Status,omitempty"`
	Error     string `json:"Error,omitempty"`
	MessageID string `json:"MessageId,omitempty"`
}

// GetSentEmailsResponse is the response for GetSentEmails.
type GetSentEmailsResponse struct {
	SentEmails []*SentEmail `json:"SentEmails"`
}

// ErrorResponse represents an SES error response.
type ErrorResponse struct {
	Type    string `json:"__type"`
	Message string `json:"message"`
}

// IdentityError represents an SES error.
type IdentityError = service.CodedError
