package sns

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"github.com/google/uuid"

	"github.com/sivchari/kumo/internal/service"
)

// flexString accepts a JSON string, number, or boolean and stores its
// canonical string form. Used for fields that are nominally strings on the
// wire but the AWS Query→JSON conversion has promoted to a typed literal.
type flexString string

// UnmarshalJSON implements json.Unmarshaler.
func (f *flexString) UnmarshalJSON(data []byte) error {
	if len(data) == 0 || string(data) == "null" {
		*f = ""

		return nil
	}

	if data[0] == '"' {
		var s string
		if err := json.Unmarshal(data, &s); err != nil {
			return fmt.Errorf("flexString: %w", err)
		}

		*f = flexString(s)

		return nil
	}

	var n json.Number
	if err := json.Unmarshal(data, &n); err == nil {
		*f = flexString(n.String())

		return nil
	}

	var b bool
	if err := json.Unmarshal(data, &b); err == nil {
		*f = flexString(strconv.FormatBool(b))

		return nil
	}

	return &json.UnsupportedTypeError{}
}

// String returns the underlying string.
func (f flexString) String() string { return string(f) }

// defaultTopicPolicy is the AWS-default access policy returned for any topic
// when none has been set explicitly. terraform-provider-aws hashes this for
// drift detection, so it must be a stable JSON document.
const defaultTopicPolicy = `{"Version":"2012-10-17","Id":"__default_policy_ID","Statement":[{"Sid":"__default_statement_ID","Effect":"Allow","Principal":{"AWS":"*"},"Action":["SNS:GetTopicAttributes","SNS:SetTopicAttributes","SNS:AddPermission","SNS:RemovePermission","SNS:DeleteTopic","SNS:Subscribe","SNS:ListSubscriptionsByTopic","SNS:Publish"],"Resource":"*"}]}`

// SetTopicAttributes accepts AttributeName + AttributeValue and writes them
// onto the topic's attribute map.
//
// terraform-provider-aws issues this once per attribute it wants to set
// after CreateTopic — and crucially, it sets *all* the optional feedback
// attributes (FirehoseSuccessFeedbackSampleRate, etc.) regardless of whether
// the resource block specifies them. Without an accepting handler, the
// first such call fails with InvalidAction and apply errors before any
// subsequent SetTopicAttributes is even tried.
func (s *Service) SetTopicAttributes(w http.ResponseWriter, r *http.Request) {
	var req setTopicAttributesRequest
	if err := service.ReadJSONRequest(r, &req); err != nil {
		writeTopicError(w, errInvalidParameter, "Failed to parse request body", http.StatusBadRequest)

		return
	}

	if req.TopicArn == "" {
		writeTopicError(w, errInvalidParameter, "TopicArn is required", http.StatusBadRequest)

		return
	}

	if req.AttributeName == "" {
		writeTopicError(w, errInvalidParameter, "AttributeName is required", http.StatusBadRequest)

		return
	}

	if err := s.storage.SetTopicAttribute(r.Context(), req.TopicArn, req.AttributeName, req.AttributeValue.String()); err != nil {
		handleTopicError(w, err)

		return
	}

	writeXMLResponse(w, XMLSetTopicAttributesResponse{
		Xmlns:            snsXMLNS,
		ResponseMetadata: ResponseMetadata{RequestID: uuid.New().String()},
	})
}

// GetTopicAttributes returns the topic's stored attributes plus the standard
// AWS-managed fields (TopicArn / Owner / Policy / SubscriptionsConfirmed /
// SubscriptionsPending / SubscriptionsDeleted) that terraform-provider-aws
// reads on every refresh.
func (s *Service) GetTopicAttributes(w http.ResponseWriter, r *http.Request) {
	var req getTopicAttributesRequest
	if err := service.ReadJSONRequest(r, &req); err != nil {
		writeTopicError(w, errInvalidParameter, "Failed to parse request body", http.StatusBadRequest)

		return
	}

	if req.TopicArn == "" {
		writeTopicError(w, errInvalidParameter, "TopicArn is required", http.StatusBadRequest)

		return
	}

	topic, err := s.storage.GetTopic(r.Context(), req.TopicArn)
	if err != nil {
		handleTopicError(w, err)

		return
	}

	counts, err := s.storage.SubscriptionCounts(r.Context(), req.TopicArn)
	if err != nil {
		handleTopicError(w, err)

		return
	}

	attrs := buildTopicAttributeView(topic, counts)

	entries := make([]XMLAttributeEntry, 0, len(attrs))
	for k, v := range attrs {
		entries = append(entries, XMLAttributeEntry{Key: k, Value: v})
	}

	writeXMLResponse(w, XMLGetTopicAttributesResponse{
		Xmlns: snsXMLNS,
		GetTopicAttributesResult: XMLGetTopicAttributesResult{
			Attributes: XMLAttributesMap{Entry: entries},
		},
		ResponseMetadata: ResponseMetadata{RequestID: uuid.New().String()},
	})
}

// ListTagsForResource returns the tags stored for the given resource ARN.
func (s *Service) ListTagsForResource(w http.ResponseWriter, r *http.Request) {
	var req listTagsForResourceRequest
	if err := service.ReadJSONRequest(r, &req); err != nil {
		writeTopicError(w, errInvalidParameter, "Failed to parse request body", http.StatusBadRequest)

		return
	}

	if req.ResourceArn == "" {
		writeTopicError(w, errInvalidParameter, "ResourceArn is required", http.StatusBadRequest)

		return
	}

	tags, err := s.storage.ListTagsForResource(r.Context(), req.ResourceArn)
	if err != nil {
		handleTopicError(w, err)

		return
	}

	members := make([]XMLTag, 0, len(tags))
	for _, t := range tags {
		members = append(members, XMLTag(t))
	}

	writeXMLResponse(w, XMLListTagsForResourceResponse{
		Xmlns: snsXMLNS,
		ListTagsForResourceResult: XMLListTagsForResourceResult{
			Tags: XMLTagList{Member: members},
		},
		ResponseMetadata: ResponseMetadata{RequestID: uuid.New().String()},
	})
}

// TagResource adds or overwrites tags on a resource ARN.
func (s *Service) TagResource(w http.ResponseWriter, r *http.Request) {
	var req tagResourceRequest
	if err := service.ReadJSONRequest(r, &req); err != nil {
		writeTopicError(w, errInvalidParameter, "Failed to parse request body", http.StatusBadRequest)

		return
	}

	if req.ResourceArn == "" {
		writeTopicError(w, errInvalidParameter, "ResourceArn is required", http.StatusBadRequest)

		return
	}

	if err := s.storage.TagResource(r.Context(), req.ResourceArn, req.Tags); err != nil {
		handleTopicError(w, err)

		return
	}

	writeXMLResponse(w, XMLTagResourceResponse{
		Xmlns:            snsXMLNS,
		ResponseMetadata: ResponseMetadata{RequestID: uuid.New().String()},
	})
}

// UntagResource removes tags from a resource ARN.
func (s *Service) UntagResource(w http.ResponseWriter, r *http.Request) {
	var req untagResourceRequest
	if err := service.ReadJSONRequest(r, &req); err != nil {
		writeTopicError(w, errInvalidParameter, "Failed to parse request body", http.StatusBadRequest)

		return
	}

	if req.ResourceArn == "" {
		writeTopicError(w, errInvalidParameter, "ResourceArn is required", http.StatusBadRequest)

		return
	}

	if err := s.storage.UntagResource(r.Context(), req.ResourceArn, req.TagKeys); err != nil {
		handleTopicError(w, err)

		return
	}

	writeXMLResponse(w, XMLUntagResourceResponse{
		Xmlns:            snsXMLNS,
		ResponseMetadata: ResponseMetadata{RequestID: uuid.New().String()},
	})
}

// handleTopicError converts a storage error into the appropriate XML error.
func handleTopicError(w http.ResponseWriter, err error) {
	var tErr *TopicError
	if errors.As(err, &tErr) {
		status := http.StatusBadRequest

		switch tErr.Code {
		case errNotFound, errResourceNotFound:
			status = http.StatusNotFound
		case errAuthorizationError:
			status = http.StatusForbidden
		}

		writeTopicError(w, tErr.Code, tErr.Message, status)

		return
	}

	writeTopicError(w, errInternalServiceError, "Internal server error", http.StatusInternalServerError)
}

// buildTopicAttributeView merges the topic's stored attributes with the
// AWS-managed defaults terraform-provider-aws expects to read after refresh.
// The subscription counts are the topic's subscriptions at the time of reading.
func buildTopicAttributeView(topic *Topic, counts SubscriptionCounts) map[string]string {
	attrs := map[string]string{
		"TopicArn":                topic.ARN,
		"Owner":                   service.AccountID(),
		attrDisplayName:           topic.DisplayName,
		attrPolicy:                defaultTopicPolicy,
		attrDeliveryPolicy:        "",
		"EffectiveDeliveryPolicy": "",
	}

	for k, v := range topic.Attributes {
		attrs[k] = v
	}

	// The canonical fields come from the topic record: a data directory of an
	// earlier version can hold attributes of the same names.
	attrs["TopicArn"] = topic.ARN
	attrs["Owner"] = service.AccountID()
	attrs["SubscriptionsConfirmed"] = strconv.Itoa(counts.Confirmed)
	attrs["SubscriptionsPending"] = strconv.Itoa(counts.Pending)
	// SubscriptionsDeleted counts deletions still in flight in AWS, so it is 0
	// once an unsubscribe has completed, which is always the case here.
	attrs["SubscriptionsDeleted"] = "0"

	if topic.DisplayName != "" {
		attrs[attrDisplayName] = topic.DisplayName
	}

	return attrs
}
