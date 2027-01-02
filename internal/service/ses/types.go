// Package ses provides SES v1 service emulation for kumo.
package ses

import (
	"encoding/xml"
	"time"

	"github.com/sivchari/kumo/internal/service"
	"github.com/sivchari/kumo/internal/service/sesv2"
)

// SentEmail represents a sent email stored in the local mailbox.
type SentEmail struct {
	MessageID            string             `json:"messageId"`
	Source               string             `json:"source"`
	Subject              string             `json:"subject"`
	Body                 string             `json:"body"`
	HTMLBody             string             `json:"htmlBody,omitempty"`
	RawData              string             `json:"rawData,omitempty"`
	Destination          []string           `json:"destination"`
	ReplyToAddresses     []string           `json:"replyToAddresses,omitempty"`
	Tags                 []sesv2.MessageTag `json:"tags,omitempty"`
	ConfigurationSetName string             `json:"configurationSetName,omitempty"`
	SentAt               time.Time          `json:"sentAt"`

	// Recipients tells To, Cc and Bcc apart when a message is recorded.
	Recipients *sesv2.Destination `json:"-"`
}

// VerifyEmailIdentityRequest is the request for VerifyEmailIdentity.
//
//nolint:tagliatelle // AWS Query protocol uses PascalCase
type VerifyEmailIdentityRequest struct {
	EmailAddress string `json:"EmailAddress"`
}

// SendEmailRequest is the request for SendEmail.
// After formToJSON, nested Query keys become flat dot-separated keys:
//
//	"Destination.ToAddresses.member.1" -> "Destination.ToAddresses": [...]
//	"Message.Subject.Data" -> "Message.Subject.Data": "..."
//
//nolint:tagliatelle // AWS SES uses PascalCase JSON
type SendEmailRequest struct {
	Source                  string             `json:"Source"`
	DestinationToAddresses  []string           `json:"Destination.ToAddresses"`
	DestinationCcAddresses  []string           `json:"Destination.CcAddresses"`
	DestinationBccAddresses []string           `json:"Destination.BccAddresses"`
	MessageSubjectData      string             `json:"Message.Subject.Data"`
	MessageSubjectCharset   string             `json:"Message.Subject.Charset,omitempty"`
	MessageBodyTextData     string             `json:"Message.Body.Text.Data,omitempty"`
	MessageBodyTextCharset  string             `json:"Message.Body.Text.Charset,omitempty"`
	MessageBodyHTMLData     string             `json:"Message.Body.Html.Data,omitempty"`
	MessageBodyHTMLCharset  string             `json:"Message.Body.Html.Charset,omitempty"`
	ReplyToAddresses        []string           `json:"ReplyToAddresses,omitempty"`
	Tags                    []sesv2.MessageTag `json:"Tags,omitempty"`
	ConfigurationSetName    string             `json:"ConfigurationSetName,omitempty"`
}

// SendRawEmailRequest is the request for SendRawEmail.
// After formToJSON, "RawMessage.Data" stays flat and "Destinations.member.N" -> "Destinations".
//
//nolint:tagliatelle // AWS SES uses PascalCase JSON
type SendRawEmailRequest struct {
	Source               string             `json:"Source"`
	Destinations         []string           `json:"Destinations"`
	RawMessageData       string             `json:"RawMessage.Data"`
	Tags                 []sesv2.MessageTag `json:"Tags,omitempty"`
	ConfigurationSetName string             `json:"ConfigurationSetName,omitempty"`
}

// DeleteIdentityRequest is the request for DeleteIdentity.
//
//nolint:tagliatelle // AWS Query protocol uses PascalCase
type DeleteIdentityRequest struct {
	Identity string `json:"Identity"`
}

// XML response types for Query protocol.

// xmlResponse is the envelope of the response of an action.
type xmlResponse struct {
	XMLName          xml.Name
	Xmlns            string `xml:"xmlns,attr"`
	Result           any
	ResponseMetadata ResponseMetadata `xml:"ResponseMetadata"`
}

// xmlEmptyResult is a result without fields.
type xmlEmptyResult struct {
	XMLName xml.Name
}

// XMLConfigurationSet names a configuration set.
type XMLConfigurationSet struct {
	Name string `xml:"Name"`
}

// XMLListConfigurationSetsResult is the result of ListConfigurationSets.
type XMLListConfigurationSetsResult struct {
	XMLName           xml.Name             `xml:"ListConfigurationSetsResult"`
	ConfigurationSets XMLConfigurationSets `xml:"ConfigurationSets"`
	NextToken         string               `xml:"NextToken,omitempty"`
}

// XMLConfigurationSets is a wrapper for configuration set members.
type XMLConfigurationSets struct {
	Member []XMLConfigurationSet `xml:"member"`
}

// XMLEventDestinations is the list of the event destinations of a
// configuration set.
type XMLEventDestinations struct {
	Member []XMLEventDestination `xml:"member"`
}

// XMLEventDestination is an event destination.
type XMLEventDestination struct {
	Name                       string                    `xml:"Name"`
	Enabled                    bool                      `xml:"Enabled"`
	MatchingEventTypes         XMLEventTypes             `xml:"MatchingEventTypes"`
	KinesisFirehoseDestination *XMLFirehoseDestination   `xml:"KinesisFirehoseDestination,omitempty"`
	CloudWatchDestination      *XMLCloudWatchDestination `xml:"CloudWatchDestination,omitempty"`
	SNSDestination             *XMLSNSDestination        `xml:"SNSDestination,omitempty"`
}

// XMLEventTypes is a list of types of events.
type XMLEventTypes struct {
	Member []string `xml:"member"`
}

// XMLFirehoseDestination is the delivery stream of an event destination.
type XMLFirehoseDestination struct {
	IAMRoleARN        string `xml:"IAMRoleARN"`
	DeliveryStreamARN string `xml:"DeliveryStreamARN"`
}

// XMLCloudWatchDestination is the metrics of an event destination.
type XMLCloudWatchDestination struct {
	DimensionConfigurations XMLDimensionConfigurations `xml:"DimensionConfigurations"`
}

// XMLDimensionConfigurations is a list of dimensions.
type XMLDimensionConfigurations struct {
	Member []XMLDimensionConfiguration `xml:"member"`
}

// XMLDimensionConfiguration is a dimension of the metrics of events.
type XMLDimensionConfiguration struct {
	DimensionName         string `xml:"DimensionName"`
	DimensionValueSource  string `xml:"DimensionValueSource"`
	DefaultDimensionValue string `xml:"DefaultDimensionValue"`
}

// XMLSNSDestination is the topic of an event destination.
type XMLSNSDestination struct {
	TopicARN string `xml:"TopicARN"`
}

// XMLDescribeConfigurationSetResult is the result of DescribeConfigurationSet.
type XMLDescribeConfigurationSetResult struct {
	XMLName           xml.Name              `xml:"DescribeConfigurationSetResult"`
	ConfigurationSet  XMLConfigurationSet   `xml:"ConfigurationSet"`
	DeliveryOptions   *XMLDeliveryOptions   `xml:"DeliveryOptions,omitempty"`
	TrackingOptions   *XMLTrackingOptions   `xml:"TrackingOptions,omitempty"`
	ReputationOptions *XMLReputationOptions `xml:"ReputationOptions,omitempty"`
	EventDestinations *XMLEventDestinations `xml:"EventDestinations,omitempty"`
}

// XMLDeliveryOptions is the delivery options of a configuration set.
type XMLDeliveryOptions struct {
	TLSPolicy string `xml:"TlsPolicy"`
}

// XMLTrackingOptions is the tracking options of a configuration set.
type XMLTrackingOptions struct {
	CustomRedirectDomain string `xml:"CustomRedirectDomain,omitempty"`
}

// XMLReputationOptions is the reputation options of a configuration set.
type XMLReputationOptions struct {
	SendingEnabled           bool   `xml:"SendingEnabled"`
	ReputationMetricsEnabled bool   `xml:"ReputationMetricsEnabled"`
	LastFreshStart           string `xml:"LastFreshStart,omitempty"`
}

// XMLVerifyEmailIdentityResponse is the XML response for VerifyEmailIdentity.
type XMLVerifyEmailIdentityResponse struct {
	XMLName                   xml.Name         `xml:"VerifyEmailIdentityResponse"`
	Xmlns                     string           `xml:"xmlns,attr"`
	VerifyEmailIdentityResult struct{}         `xml:"VerifyEmailIdentityResult"`
	ResponseMetadata          ResponseMetadata `xml:"ResponseMetadata"`
}

// XMLSendEmailResponse is the XML response for SendEmail.
type XMLSendEmailResponse struct {
	XMLName          xml.Name           `xml:"SendEmailResponse"`
	Xmlns            string             `xml:"xmlns,attr"`
	SendEmailResult  XMLSendEmailResult `xml:"SendEmailResult"`
	ResponseMetadata ResponseMetadata   `xml:"ResponseMetadata"`
}

// XMLSendEmailResult contains the SendEmail result.
type XMLSendEmailResult struct {
	MessageID string `xml:"MessageId"`
}

// XMLSendRawEmailResponse is the XML response for SendRawEmail.
type XMLSendRawEmailResponse struct {
	XMLName            xml.Name              `xml:"SendRawEmailResponse"`
	Xmlns              string                `xml:"xmlns,attr"`
	SendRawEmailResult XMLSendRawEmailResult `xml:"SendRawEmailResult"`
	ResponseMetadata   ResponseMetadata      `xml:"ResponseMetadata"`
}

// XMLSendRawEmailResult contains the SendRawEmail result.
type XMLSendRawEmailResult struct {
	MessageID string `xml:"MessageId"`
}

// XMLStringList is a list of strings.
type XMLStringList struct {
	Member []string `xml:"member"`
}

// XMLListIdentitiesResult is the result of ListIdentities.
type XMLListIdentitiesResult struct {
	XMLName    xml.Name      `xml:"ListIdentitiesResult"`
	Identities XMLStringList `xml:"Identities"`
	NextToken  string        `xml:"NextToken,omitempty"`
}

// XMLDeleteIdentityResponse is the XML response for DeleteIdentity.
type XMLDeleteIdentityResponse struct {
	XMLName              xml.Name         `xml:"DeleteIdentityResponse"`
	Xmlns                string           `xml:"xmlns,attr"`
	DeleteIdentityResult struct{}         `xml:"DeleteIdentityResult"`
	ResponseMetadata     ResponseMetadata `xml:"ResponseMetadata"`
}

// XMLGetIdentityVerificationAttributesResult is the result of
// GetIdentityVerificationAttributes.
type XMLGetIdentityVerificationAttributesResult struct {
	XMLName                xml.Name                  `xml:"GetIdentityVerificationAttributesResult"`
	VerificationAttributes XMLVerificationAttributes `xml:"VerificationAttributes"`
}

// XMLVerificationAttributes wraps the verification attribute entries.
type XMLVerificationAttributes struct {
	Entry []XMLVerificationEntry `xml:"entry"`
}

// XMLVerificationEntry is a single identity verification entry.
type XMLVerificationEntry struct {
	Key   string                        `xml:"key"`
	Value XMLVerificationAttributeValue `xml:"value"`
}

// XMLVerificationAttributeValue contains the verification status.
type XMLVerificationAttributeValue struct {
	VerificationStatus string `xml:"VerificationStatus"`
	VerificationToken  string `xml:"VerificationToken,omitempty"`
}

// XMLVerifyDomainIdentityResult is the result of VerifyDomainIdentity.
type XMLVerifyDomainIdentityResult struct {
	XMLName           xml.Name `xml:"VerifyDomainIdentityResult"`
	VerificationToken string   `xml:"VerificationToken"`
}

// XMLVerifyDomainDkimResult is the result of VerifyDomainDkim.
type XMLVerifyDomainDkimResult struct {
	XMLName    xml.Name      `xml:"VerifyDomainDkimResult"`
	DkimTokens XMLStringList `xml:"DkimTokens"`
}

// XMLGetIdentityDkimAttributesResult is the result of
// GetIdentityDkimAttributes.
type XMLGetIdentityDkimAttributesResult struct {
	XMLName        xml.Name          `xml:"GetIdentityDkimAttributesResult"`
	DkimAttributes XMLDkimAttributes `xml:"DkimAttributes"`
}

// XMLDkimAttributes wraps the DKIM attributes of identities.
type XMLDkimAttributes struct {
	Entry []XMLDkimEntry `xml:"entry"`
}

// XMLDkimEntry is the DKIM attributes of one identity.
type XMLDkimEntry struct {
	Key   string                `xml:"key"`
	Value XMLDkimAttributeValue `xml:"value"`
}

// XMLDkimAttributeValue describes the DKIM signing of an identity.
type XMLDkimAttributeValue struct {
	DkimEnabled            bool           `xml:"DkimEnabled"`
	DkimVerificationStatus string         `xml:"DkimVerificationStatus"`
	DkimTokens             *XMLStringList `xml:"DkimTokens,omitempty"`
}

// XMLGetSendQuotaResult is the result of GetSendQuota.
type XMLGetSendQuotaResult struct {
	XMLName         xml.Name `xml:"GetSendQuotaResult"`
	Max24HourSend   float64  `xml:"Max24HourSend"`
	MaxSendRate     float64  `xml:"MaxSendRate"`
	SentLast24Hours float64  `xml:"SentLast24Hours"`
}

// XMLGetSendStatisticsResult is the result of GetSendStatistics.
type XMLGetSendStatisticsResult struct {
	XMLName        xml.Name          `xml:"GetSendStatisticsResult"`
	SendDataPoints XMLSendDataPoints `xml:"SendDataPoints"`
}

// XMLSendDataPoints is a list of statistics.
type XMLSendDataPoints struct {
	Member []XMLSendDataPoint `xml:"member"`
}

// XMLSendDataPoint is what was sent in a quarter of an hour.
type XMLSendDataPoint struct {
	Timestamp        string `xml:"Timestamp"`
	DeliveryAttempts int    `xml:"DeliveryAttempts"`
	Bounces          int    `xml:"Bounces"`
	Complaints       int    `xml:"Complaints"`
	Rejects          int    `xml:"Rejects"`
}

// XMLTemplate is an email template.
type XMLTemplate struct {
	TemplateName string `xml:"TemplateName"`
	SubjectPart  string `xml:"SubjectPart,omitempty"`
	TextPart     string `xml:"TextPart,omitempty"`
	HTMLPart     string `xml:"HtmlPart,omitempty"`
}

// XMLGetTemplateResult is the result of GetTemplate.
type XMLGetTemplateResult struct {
	XMLName  xml.Name    `xml:"GetTemplateResult"`
	Template XMLTemplate `xml:"Template"`
}

// XMLListTemplatesResult is the result of ListTemplates.
type XMLListTemplatesResult struct {
	XMLName           xml.Name             `xml:"ListTemplatesResult"`
	TemplatesMetadata XMLTemplatesMetadata `xml:"TemplatesMetadata"`
	NextToken         string               `xml:"NextToken,omitempty"`
}

// XMLTemplatesMetadata is a list of templates without their content.
type XMLTemplatesMetadata struct {
	Member []XMLTemplateMetadata `xml:"member"`
}

// XMLTemplateMetadata is the name of a template and when it was created.
type XMLTemplateMetadata struct {
	Name             string `xml:"Name"`
	CreatedTimestamp string `xml:"CreatedTimestamp"`
}

// XMLSendTemplatedEmailResult is the result of SendTemplatedEmail.
type XMLSendTemplatedEmailResult struct {
	XMLName   xml.Name `xml:"SendTemplatedEmailResult"`
	MessageID string   `xml:"MessageId"`
}

// ResponseMetadata contains the response metadata.
type ResponseMetadata struct {
	RequestID string `xml:"RequestId"`
}

// XMLErrorResponse is the XML error response for SES.
type XMLErrorResponse struct {
	XMLName   xml.Name       `xml:"ErrorResponse"`
	Xmlns     string         `xml:"xmlns,attr"`
	Error     XMLErrorDetail `xml:"Error"`
	RequestID string         `xml:"RequestId"`
}

// XMLErrorDetail contains error details.
type XMLErrorDetail struct {
	Type    string `xml:"Type"`
	Code    string `xml:"Code"`
	Message string `xml:"Message"`
}

// Error represents an SES error.
type Error = service.CodedError
