// Package sns provides SNS service emulation for kumo.
package sns

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/sivchari/kumo/internal/service"
)

// Topic represents an SNS topic.
type Topic struct {
	ARN           string
	Name          string
	DisplayName   string
	CreatedTime   time.Time
	Attributes    map[string]string
	Subscriptions map[string]*Subscription

	// LastSequence counts the FIFO messages published with a sequence number.
	LastSequence uint64

	// SubscriptionsDeleted counts the subscriptions removed from the topic and
	// not restored since; GetTopicAttributes reports it.
	SubscriptionsDeleted int
}

// SubscriptionCounts is the census of a topic's subscriptions that
// GetTopicAttributes reports.
type SubscriptionCounts struct {
	Confirmed int
	Pending   int
	Deleted   int
}

// Subscription represents an SNS subscription.
type Subscription struct {
	ARN                          string
	TopicARN                     string
	Protocol                     string
	Endpoint                     string
	Owner                        string
	ConfirmationWasAuthenticated bool
	SubscriptionAttributes       map[string]string

	// PendingConfirmation is true for an http or https subscription whose
	// endpoint has not confirmed it yet; no message is delivered until then.
	// State persisted before this field existed reads as confirmed.
	PendingConfirmation bool
}

// CreateTopicRequest is the request for CreateTopic.
//
// Name is a flexString because the Query dispatcher turns a numeric topic name
// such as "123" into a JSON number.
type CreateTopicRequest struct {
	Name       flexString        `json:"Name"`
	Attributes map[string]string `json:"Attributes,omitempty"`
	Tags       []Tag             `json:"Tags,omitempty"`
}

// CreateTopicResponse is the response for CreateTopic.
type CreateTopicResponse struct {
	TopicARN string `json:"TopicArn"`
}

// DeleteTopicRequest is the request for DeleteTopic.
type DeleteTopicRequest struct {
	TopicARN string `json:"TopicArn"`
}

// ListTopicsRequest is the request for ListTopics.
type ListTopicsRequest struct {
	NextToken string `json:"NextToken,omitempty"`
}

// ListTopicsResponse is the response for ListTopics.
type ListTopicsResponse struct {
	Topics    []TopicEntry `json:"Topics"`
	NextToken string       `json:"NextToken,omitempty"`
}

// TopicEntry represents a topic in list response.
type TopicEntry struct {
	TopicARN string `json:"TopicArn"`
}

// SubscribeRequest is the request for Subscribe.
//
// Endpoint is a flexString because the Query dispatcher turns an endpoint made
// of digits, such as an SMS phone number without a leading plus, into a JSON
// number.
type SubscribeRequest struct {
	TopicARN              string            `json:"TopicArn"`
	Protocol              string            `json:"Protocol"`
	Endpoint              flexString        `json:"Endpoint,omitempty"`
	Attributes            map[string]string `json:"Attributes,omitempty"`
	ReturnSubscriptionArn bool              `json:"ReturnSubscriptionArn,omitempty"`
}

// SubscribeResponse is the response for Subscribe.
type SubscribeResponse struct {
	SubscriptionARN string `json:"SubscriptionArn"`
}

// UnsubscribeRequest is the request for Unsubscribe.
type UnsubscribeRequest struct {
	SubscriptionARN string `json:"SubscriptionArn"`
}

// PublishRequest is the request for Publish.
//
// The free-form string members are flexStrings because the Query dispatcher
// turns values such as "123" or "true" into JSON numbers and booleans.
type PublishRequest struct {
	TopicARN               string                      `json:"TopicArn,omitempty"`
	TargetARN              string                      `json:"TargetArn,omitempty"`
	Message                flexString                  `json:"Message"`
	Subject                flexString                  `json:"Subject,omitempty"`
	MessageStructure       flexString                  `json:"MessageStructure,omitempty"`
	MessageAttributes      map[string]MessageAttribute `json:"MessageAttributes,omitempty"`
	MessageDeduplicationID flexString                  `json:"MessageDeduplicationId,omitempty"`
	MessageGroupID         flexString                  `json:"MessageGroupId,omitempty"`
}

// PublishResponse is the response for Publish.
type PublishResponse struct {
	MessageID      string `json:"MessageId"`
	SequenceNumber string `json:"SequenceNumber,omitempty"`
}

// ListSubscriptionsRequest is the request for ListSubscriptions.
type ListSubscriptionsRequest struct {
	NextToken string `json:"NextToken,omitempty"`
}

// ListSubscriptionsResponse is the response for ListSubscriptions.
type ListSubscriptionsResponse struct {
	Subscriptions []SubscriptionEntry `json:"Subscriptions"`
	NextToken     string              `json:"NextToken,omitempty"`
}

// ListSubscriptionsByTopicRequest is the request for ListSubscriptionsByTopic.
type ListSubscriptionsByTopicRequest struct {
	TopicARN  string `json:"TopicArn"`
	NextToken string `json:"NextToken,omitempty"`
}

// ListSubscriptionsByTopicResponse is the response for ListSubscriptionsByTopic.
type ListSubscriptionsByTopicResponse struct {
	Subscriptions []SubscriptionEntry `json:"Subscriptions"`
	NextToken     string              `json:"NextToken,omitempty"`
}

// SubscriptionEntry represents a subscription in list response.
type SubscriptionEntry struct {
	SubscriptionARN string `json:"SubscriptionArn"`
	Owner           string `json:"Owner"`
	Protocol        string `json:"Protocol"`
	Endpoint        string `json:"Endpoint"`
	TopicARN        string `json:"TopicArn"`
}

// MessageAttribute represents an SNS message attribute.
type MessageAttribute struct {
	DataType    string `json:"DataType"`
	StringValue string `json:"StringValue,omitempty"`
	BinaryValue []byte `json:"BinaryValue,omitempty"`
}

// Tag represents a tag.
type Tag struct {
	Key   string `json:"Key"`
	Value string `json:"Value"`
}

// UnmarshalJSON implements json.Unmarshaler. A key or value the Query
// dispatcher turned into a JSON number or boolean, such as the tag value "1",
// is read back as the string it was sent as.
func (t *Tag) UnmarshalJSON(data []byte) error {
	var raw struct {
		Key   flexString `json:"Key"`
		Value flexString `json:"Value"`
	}

	if err := json.Unmarshal(data, &raw); err != nil {
		return fmt.Errorf("tag: %w", err)
	}

	t.Key = raw.Key.String()
	t.Value = raw.Value.String()

	return nil
}

// ErrorResponse represents an SNS error response.
type ErrorResponse struct {
	Type    string `json:"__type"`
	Message string `json:"Message"`
}

// XML response types for Query protocol.

// XMLCreateTopicResponse is the XML response for CreateTopic.
type XMLCreateTopicResponse struct {
	XMLName           struct{}             `xml:"CreateTopicResponse"`
	Xmlns             string               `xml:"xmlns,attr"`
	CreateTopicResult XMLCreateTopicResult `xml:"CreateTopicResult"`
	ResponseMetadata  ResponseMetadata     `xml:"ResponseMetadata"`
}

// XMLCreateTopicResult contains the CreateTopic result.
type XMLCreateTopicResult struct {
	TopicArn string `xml:"TopicArn"`
}

// XMLDeleteTopicResponse is the XML response for DeleteTopic.
type XMLDeleteTopicResponse struct {
	XMLName          struct{}         `xml:"DeleteTopicResponse"`
	Xmlns            string           `xml:"xmlns,attr"`
	ResponseMetadata ResponseMetadata `xml:"ResponseMetadata"`
}

// XMLListTopicsResponse is the XML response for ListTopics.
type XMLListTopicsResponse struct {
	XMLName          struct{}            `xml:"ListTopicsResponse"`
	Xmlns            string              `xml:"xmlns,attr"`
	ListTopicsResult XMLListTopicsResult `xml:"ListTopicsResult"`
	ResponseMetadata ResponseMetadata    `xml:"ResponseMetadata"`
}

// XMLListTopicsResult contains the ListTopics result.
type XMLListTopicsResult struct {
	Topics    XMLTopics `xml:"Topics"`
	NextToken string    `xml:"NextToken,omitempty"`
}

// XMLTopics is a wrapper for topic members.
type XMLTopics struct {
	Member []XMLTopicMember `xml:"member"`
}

// XMLTopicMember represents a topic in the list.
type XMLTopicMember struct {
	TopicArn string `xml:"TopicArn"`
}

// XMLSubscribeResponse is the XML response for Subscribe.
type XMLSubscribeResponse struct {
	XMLName          struct{}           `xml:"SubscribeResponse"`
	Xmlns            string             `xml:"xmlns,attr"`
	SubscribeResult  XMLSubscribeResult `xml:"SubscribeResult"`
	ResponseMetadata ResponseMetadata   `xml:"ResponseMetadata"`
}

// XMLSubscribeResult contains the Subscribe result.
type XMLSubscribeResult struct {
	SubscriptionArn string `xml:"SubscriptionArn"`
}

// XMLUnsubscribeResponse is the XML response for Unsubscribe.
type XMLUnsubscribeResponse struct {
	XMLName          struct{}         `xml:"UnsubscribeResponse"`
	Xmlns            string           `xml:"xmlns,attr"`
	ResponseMetadata ResponseMetadata `xml:"ResponseMetadata"`
}

// XMLPublishResponse is the XML response for Publish.
type XMLPublishResponse struct {
	XMLName          struct{}         `xml:"PublishResponse"`
	Xmlns            string           `xml:"xmlns,attr"`
	PublishResult    XMLPublishResult `xml:"PublishResult"`
	ResponseMetadata ResponseMetadata `xml:"ResponseMetadata"`
}

// XMLPublishResult contains the Publish result.
type XMLPublishResult struct {
	MessageID      string `xml:"MessageId"`
	SequenceNumber string `xml:"SequenceNumber,omitempty"`
}

// XMLListSubscriptionsResponse is the XML response for ListSubscriptions.
type XMLListSubscriptionsResponse struct {
	XMLName                 struct{}                   `xml:"ListSubscriptionsResponse"`
	Xmlns                   string                     `xml:"xmlns,attr"`
	ListSubscriptionsResult XMLListSubscriptionsResult `xml:"ListSubscriptionsResult"`
	ResponseMetadata        ResponseMetadata           `xml:"ResponseMetadata"`
}

// XMLListSubscriptionsResult contains the ListSubscriptions result.
type XMLListSubscriptionsResult struct {
	Subscriptions XMLSubscriptions `xml:"Subscriptions"`
	NextToken     string           `xml:"NextToken,omitempty"`
}

// XMLListSubscriptionsByTopicResponse is the XML response for ListSubscriptionsByTopic.
type XMLListSubscriptionsByTopicResponse struct {
	XMLName                        struct{}                          `xml:"ListSubscriptionsByTopicResponse"`
	Xmlns                          string                            `xml:"xmlns,attr"`
	ListSubscriptionsByTopicResult XMLListSubscriptionsByTopicResult `xml:"ListSubscriptionsByTopicResult"`
	ResponseMetadata               ResponseMetadata                  `xml:"ResponseMetadata"`
}

// XMLListSubscriptionsByTopicResult contains the ListSubscriptionsByTopic result.
type XMLListSubscriptionsByTopicResult struct {
	Subscriptions XMLSubscriptions `xml:"Subscriptions"`
	NextToken     string           `xml:"NextToken,omitempty"`
}

// XMLSubscriptions is a wrapper for subscription members.
type XMLSubscriptions struct {
	Member []XMLSubscriptionMember `xml:"member"`
}

// XMLSubscriptionMember represents a subscription in the list.
type XMLSubscriptionMember struct {
	SubscriptionArn string `xml:"SubscriptionArn"`
	Owner           string `xml:"Owner"`
	Protocol        string `xml:"Protocol"`
	Endpoint        string `xml:"Endpoint"`
	TopicArn        string `xml:"TopicArn"`
}

// ResponseMetadata contains the response metadata.
type ResponseMetadata struct {
	RequestID string `xml:"RequestId"`
}

// XMLErrorResponse is the XML error response.
type XMLErrorResponse struct {
	XMLName   struct{}       `xml:"ErrorResponse"`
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

// TopicError represents an SNS error.
type TopicError = service.CodedError

// XMLSetTopicAttributesResponse is the XML response for SetTopicAttributes.
type XMLSetTopicAttributesResponse struct {
	XMLName          struct{}         `xml:"SetTopicAttributesResponse"`
	Xmlns            string           `xml:"xmlns,attr"`
	ResponseMetadata ResponseMetadata `xml:"ResponseMetadata"`
}

// XMLGetTopicAttributesResponse is the XML response for GetTopicAttributes.
type XMLGetTopicAttributesResponse struct {
	XMLName                  struct{}                    `xml:"GetTopicAttributesResponse"`
	Xmlns                    string                      `xml:"xmlns,attr"`
	GetTopicAttributesResult XMLGetTopicAttributesResult `xml:"GetTopicAttributesResult"`
	ResponseMetadata         ResponseMetadata            `xml:"ResponseMetadata"`
}

// XMLGetTopicAttributesResult contains the attribute map.
type XMLGetTopicAttributesResult struct {
	Attributes XMLAttributesMap `xml:"Attributes"`
}

// XMLAttributesMap wraps the attribute entries as the AWS Query protocol
// expects: <Attributes><entry><key/><value/></entry>...</Attributes>.
type XMLAttributesMap struct {
	Entry []XMLAttributeEntry `xml:"entry"`
}

// XMLAttributeEntry is a single attribute key/value entry.
type XMLAttributeEntry struct {
	Key   string `xml:"key"`
	Value string `xml:"value"`
}

// XMLListTagsForResourceResponse is the XML response for ListTagsForResource.
type XMLListTagsForResourceResponse struct {
	XMLName                   struct{}                     `xml:"ListTagsForResourceResponse"`
	Xmlns                     string                       `xml:"xmlns,attr"`
	ListTagsForResourceResult XMLListTagsForResourceResult `xml:"ListTagsForResourceResult"`
	ResponseMetadata          ResponseMetadata             `xml:"ResponseMetadata"`
}

// XMLListTagsForResourceResult contains the tag list.
type XMLListTagsForResourceResult struct {
	Tags XMLTagList `xml:"Tags"`
}

// XMLTagList wraps the tag members.
type XMLTagList struct {
	Member []XMLTag `xml:"member"`
}

// XMLTag is a single tag.
type XMLTag struct {
	Key   string `xml:"Key"`
	Value string `xml:"Value"`
}

// XMLTagResourceResponse is the XML response for TagResource. SNS answers with
// an empty TagResourceResult element, which the AWS SDKs require.
type XMLTagResourceResponse struct {
	XMLName           struct{}         `xml:"TagResourceResponse"`
	Xmlns             string           `xml:"xmlns,attr"`
	TagResourceResult struct{}         `xml:"TagResourceResult"`
	ResponseMetadata  ResponseMetadata `xml:"ResponseMetadata"`
}

// XMLUntagResourceResponse is the XML response for UntagResource. SNS answers
// with an empty UntagResourceResult element, which the AWS SDKs require.
type XMLUntagResourceResponse struct {
	XMLName             struct{}         `xml:"UntagResourceResponse"`
	Xmlns               string           `xml:"xmlns,attr"`
	UntagResourceResult struct{}         `xml:"UntagResourceResult"`
	ResponseMetadata    ResponseMetadata `xml:"ResponseMetadata"`
}

// confirmSubscriptionRequest is the request for ConfirmSubscription.
//
// Token and AuthenticateOnUnsubscribe use flexString because the Query
// dispatcher turns numeric-looking and boolean-looking form values into JSON
// numbers and booleans.
type confirmSubscriptionRequest struct {
	TopicArn                  string     `json:"TopicArn"`
	Token                     flexString `json:"Token"`
	AuthenticateOnUnsubscribe flexString `json:"AuthenticateOnUnsubscribe"`
}

// XMLConfirmSubscriptionResponse is the XML response for ConfirmSubscription.
type XMLConfirmSubscriptionResponse struct {
	XMLName                   struct{}                     `xml:"ConfirmSubscriptionResponse"`
	Xmlns                     string                       `xml:"xmlns,attr"`
	ConfirmSubscriptionResult XMLConfirmSubscriptionResult `xml:"ConfirmSubscriptionResult"`
	ResponseMetadata          ResponseMetadata             `xml:"ResponseMetadata"`
}

// XMLConfirmSubscriptionResult contains the ConfirmSubscription result.
type XMLConfirmSubscriptionResult struct {
	SubscriptionArn string `xml:"SubscriptionArn"`
}

// PublishBatchEntry is one entry of a PublishBatch request.
type PublishBatchEntry struct {
	ID                     string
	Message                string
	Subject                string
	MessageStructure       string
	MessageDeduplicationID string
	MessageGroupID         string
	MessageAttributes      map[string]MessageAttribute
}

// PublishResult is the outcome of publishing one message. SequenceNumber is
// set only for FIFO topics.
type PublishResult struct {
	MessageID      string
	SequenceNumber string
}

// PublishBatchSuccess is an entry PublishBatch published.
type PublishBatchSuccess struct {
	ID             string
	MessageID      string
	SequenceNumber string
}

// PublishBatchFailure is an entry PublishBatch refused.
type PublishBatchFailure struct {
	ID          string
	Code        string
	Message     string
	SenderFault bool
}

// PublishBatchResult is the per-entry outcome of PublishBatch.
type PublishBatchResult struct {
	Successful []PublishBatchSuccess
	Failed     []PublishBatchFailure
}

// publishBatchRequest is the request for PublishBatch.
type publishBatchRequest struct {
	TopicArn string                     `json:"TopicArn"`
	Entries  publishBatchRequestEntries `json:"PublishBatchRequestEntries"`
}

// publishBatchRequestEntries is the list of entries of a PublishBatch
// request. A client that sends an empty list serializes it as an empty form
// value, which the Query dispatcher passes on as the empty string.
type publishBatchRequestEntries []publishBatchRequestEntry

// UnmarshalJSON implements json.Unmarshaler.
func (e *publishBatchRequestEntries) UnmarshalJSON(data []byte) error {
	if string(data) == `""` {
		*e = nil

		return nil
	}

	var entries []publishBatchRequestEntry
	if err := json.Unmarshal(data, &entries); err != nil {
		return fmt.Errorf("publish batch entries: %w", err)
	}

	*e = entries

	return nil
}

// publishBatchRequestEntry is one entry of publishBatchRequest. The string
// fields use flexString because the Query dispatcher turns values such as
// "1" or "true" into JSON numbers and booleans, and batch Ids are often
// plain integers.
type publishBatchRequestEntry struct {
	ID                     flexString                  `json:"Id"`
	Message                flexString                  `json:"Message"`
	Subject                flexString                  `json:"Subject"`
	MessageStructure       flexString                  `json:"MessageStructure"`
	MessageDeduplicationID flexString                  `json:"MessageDeduplicationId"`
	MessageGroupID         flexString                  `json:"MessageGroupId"`
	MessageAttributes      map[string]MessageAttribute `json:"MessageAttributes"`
}

// XMLPublishBatchResponse is the XML response for PublishBatch.
type XMLPublishBatchResponse struct {
	XMLName            struct{}              `xml:"PublishBatchResponse"`
	Xmlns              string                `xml:"xmlns,attr"`
	PublishBatchResult XMLPublishBatchResult `xml:"PublishBatchResult"`
	ResponseMetadata   ResponseMetadata      `xml:"ResponseMetadata"`
}

// XMLPublishBatchResult contains the PublishBatch result.
type XMLPublishBatchResult struct {
	Successful XMLPublishBatchSuccessList `xml:"Successful"`
	Failed     XMLPublishBatchFailureList `xml:"Failed"`
}

// XMLPublishBatchSuccessList wraps the published entries.
type XMLPublishBatchSuccessList struct {
	Member []XMLPublishBatchSuccess `xml:"member"`
}

// XMLPublishBatchSuccess is a published entry.
type XMLPublishBatchSuccess struct {
	ID             string `xml:"Id"`
	MessageID      string `xml:"MessageId"`
	SequenceNumber string `xml:"SequenceNumber,omitempty"`
}

// XMLPublishBatchFailureList wraps the refused entries.
type XMLPublishBatchFailureList struct {
	Member []XMLPublishBatchFailure `xml:"member"`
}

// XMLPublishBatchFailure is a refused entry.
type XMLPublishBatchFailure struct {
	ID          string `xml:"Id"`
	Code        string `xml:"Code"`
	Message     string `xml:"Message"`
	SenderFault bool   `xml:"SenderFault"`
}

// getSubscriptionAttributesRequest is the request for GetSubscriptionAttributes.
type getSubscriptionAttributesRequest struct {
	SubscriptionArn string `json:"SubscriptionArn"`
}

// setSubscriptionAttributesRequest is the request for SetSubscriptionAttributes.
type setSubscriptionAttributesRequest struct {
	SubscriptionArn string     `json:"SubscriptionArn"`
	AttributeName   string     `json:"AttributeName"`
	AttributeValue  flexString `json:"AttributeValue"`
}

// XMLSetSubscriptionAttributesResponse is the XML response for SetSubscriptionAttributes.
type XMLSetSubscriptionAttributesResponse struct {
	XMLName          struct{}         `xml:"SetSubscriptionAttributesResponse"`
	Xmlns            string           `xml:"xmlns,attr"`
	ResponseMetadata ResponseMetadata `xml:"ResponseMetadata"`
}

// XMLGetSubscriptionAttributesResponse is the XML response for GetSubscriptionAttributes.
type XMLGetSubscriptionAttributesResponse struct {
	XMLName                         struct{}                           `xml:"GetSubscriptionAttributesResponse"`
	Xmlns                           string                             `xml:"xmlns,attr"`
	GetSubscriptionAttributesResult XMLGetSubscriptionAttributesResult `xml:"GetSubscriptionAttributesResult"`
	ResponseMetadata                ResponseMetadata                   `xml:"ResponseMetadata"`
}

// XMLGetSubscriptionAttributesResult contains the attribute map.
type XMLGetSubscriptionAttributesResult struct {
	Attributes XMLAttributesMap `xml:"Attributes"`
}

// setTopicAttributesRequest is the wire shape after the Query dispatcher
// converts terraform's form-encoded body to JSON.
//
// AttributeValue uses the lenient flexString helper because the dispatcher's
// formToJSON heuristically promotes "0" / "1" / "true" / "false" to numeric
// or boolean JSON literals, but AWS itself sends every SetTopicAttributes
// value as a string and clients (terraform-provider-aws) produce
// numeric-looking sample-rate values that must round-trip as strings.
type setTopicAttributesRequest struct {
	TopicArn       string     `json:"TopicArn"`
	AttributeName  string     `json:"AttributeName"`
	AttributeValue flexString `json:"AttributeValue"`
}

// getTopicAttributesRequest mirrors GetTopicAttributes after the Query
// dispatcher converts the form-encoded body to JSON.
type getTopicAttributesRequest struct {
	TopicArn string `json:"TopicArn"`
}

// listTagsForResourceRequest is the request for ListTagsForResource.
type listTagsForResourceRequest struct {
	ResourceArn string `json:"ResourceArn"`
}

// tagResourceRequest is the request for TagResource.
type tagResourceRequest struct {
	ResourceArn string `json:"ResourceArn"`
	Tags        []Tag  `json:"Tags"`
}

// untagResourceRequest is the request for UntagResource.
type untagResourceRequest struct {
	ResourceArn string   `json:"ResourceArn"`
	TagKeys     []string `json:"TagKeys"`
}

// snsNotificationEnvelope is the JSON envelope AWS wraps around messages
// delivered to SQS when RawMessageDelivery is not enabled.
type snsNotificationEnvelope struct {
	Type              string                              `json:"Type"`
	MessageID         string                              `json:"MessageId"`
	TopicArn          string                              `json:"TopicArn"`
	Subject           string                              `json:"Subject,omitempty"`
	Message           string                              `json:"Message"`
	Timestamp         string                              `json:"Timestamp"`
	SignatureVersion  string                              `json:"SignatureVersion"`
	Signature         string                              `json:"Signature"`
	SigningCertURL    string                              `json:"SigningCertURL"`
	UnsubscribeURL    string                              `json:"UnsubscribeURL"`
	MessageAttributes map[string]snsNotificationAttribute `json:"MessageAttributes,omitempty"`
}

// snsConfirmationEnvelope is the body of a SubscriptionConfirmation or an
// UnsubscribeConfirmation message posted to an http or https endpoint.
// See https://docs.aws.amazon.com/sns/latest/dg/http-subscription-confirmation-json.html
type snsConfirmationEnvelope struct {
	Type             string `json:"Type"`
	MessageID        string `json:"MessageId"`
	Token            string `json:"Token"`
	TopicArn         string `json:"TopicArn"`
	Message          string `json:"Message"`
	SubscribeURL     string `json:"SubscribeURL"`
	Timestamp        string `json:"Timestamp"`
	SignatureVersion string `json:"SignatureVersion"`
	Signature        string `json:"Signature"`
	SigningCertURL   string `json:"SigningCertURL"`
}

// snsNotificationAttribute represents a single message attribute in the
// SNS notification JSON envelope.
type snsNotificationAttribute struct {
	Type  string `json:"Type"`
	Value string `json:"Value"`
}

// snsLambdaEvent is the payload SNS delivers to a lambda-protocol
// subscription. See https://docs.aws.amazon.com/lambda/latest/dg/with-sns.html
type snsLambdaEvent struct {
	Records []snsLambdaRecord `json:"Records"`
}

// snsLambdaRecord is one entry of snsLambdaEvent.Records.
type snsLambdaRecord struct {
	EventSource          string           `json:"EventSource"`
	EventVersion         string           `json:"EventVersion"`
	EventSubscriptionArn string           `json:"EventSubscriptionArn"`
	Sns                  snsLambdaMessage `json:"Sns"`
}

// snsLambdaMessage mirrors the SQS envelope with the spelling the Lambda
// event uses (SigningCertUrl / UnsubscribeUrl), an explicit null Subject
// when none was published and an always-present MessageAttributes object.
type snsLambdaMessage struct {
	Type              string                              `json:"Type"`
	MessageID         string                              `json:"MessageId"`
	TopicArn          string                              `json:"TopicArn"`
	Subject           *string                             `json:"Subject"`
	Message           string                              `json:"Message"`
	Timestamp         string                              `json:"Timestamp"`
	SignatureVersion  string                              `json:"SignatureVersion"`
	Signature         string                              `json:"Signature"`
	SigningCertURL    string                              `json:"SigningCertUrl"`
	UnsubscribeURL    string                              `json:"UnsubscribeUrl"`
	MessageAttributes map[string]snsNotificationAttribute `json:"MessageAttributes"`
}
