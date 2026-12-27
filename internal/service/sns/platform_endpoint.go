package sns

import (
	"context"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/sivchari/kumo/internal/service"
)

// Mobile push endpoints.
// See https://docs.aws.amazon.com/sns/latest/api/API_CreatePlatformEndpoint.html
const (
	attrEndpointToken          = "Token"
	attrEndpointEnabled        = "Enabled"
	attrEndpointCustomUserData = "CustomUserData"

	// ChannelId and UserId are the attributes of a Baidu endpoint.
	attrEndpointChannelID = "ChannelId"
	attrEndpointUserID    = "UserId"

	attrValueFalse = "false"

	// maxCustomUserDataBytes is the size CustomUserData must stay under: 2 KB.
	maxCustomUserDataBytes = 2048

	errEndpointDisabled = "EndpointDisabled"

	msgEndpointNotFound = "Endpoint does not exist"
)

// isEndpointARN reports whether arn has the shape of a platform endpoint ARN.
func isEndpointARN(arn string) bool {
	resource, ok := snsResource(arn)
	if !ok {
		return false
	}

	parts := strings.Split(resource, "/")
	if len(parts) != 4 || parts[0] != "endpoint" {
		return false
	}

	return parts[1] != "" && parts[2] != "" && parts[3] != ""
}

// platformOfEndpointARN returns the platform segment of an endpoint ARN.
func platformOfEndpointARN(arn string) string {
	resource, _ := snsResource(arn)
	parts := strings.Split(resource, "/")

	return parts[1]
}

// endpointARN builds the ARN of a new endpoint of the application.
func endpointARN(application *PlatformApplication) string {
	return fmt.Sprintf("arn:aws:sns:%s:%s:endpoint/%s/%s/%s",
		defaultRegion, service.AccountID(), application.Platform, application.Name, uuid.New().String())
}

// snapshot returns a copy of the endpoint that shares no map with it. The
// caller must hold the lock that guards the endpoint.
func (e *PlatformEndpoint) snapshot() *PlatformEndpoint {
	clone := *e
	clone.Attributes = maps.Clone(e.Attributes)

	return &clone
}

// enabled reports whether SNS delivers to the endpoint. Endpoints are enabled
// unless Enabled is set to false.
func (e *PlatformEndpoint) enabled() bool {
	return e.Attributes[attrEndpointEnabled] != attrValueFalse
}

// publicAttributes returns the attributes of the endpoint that SNS reads back.
// CustomUserData is returned only when the endpoint has any.
func (e *PlatformEndpoint) publicAttributes() map[string]string {
	attrs := map[string]string{
		attrEndpointToken:   e.Attributes[attrEndpointToken],
		attrEndpointEnabled: strconvBool(e.enabled()),
	}

	for _, name := range []string{attrEndpointCustomUserData, attrEndpointChannelID, attrEndpointUserID} {
		if value := e.Attributes[name]; value != "" {
			attrs[name] = value
		}
	}

	return attrs
}

// strconvBool renders a bool as the lowercase text SNS uses for Enabled.
func strconvBool(v bool) string {
	if v {
		return attrValueTrue
	}

	return attrValueFalse
}

// normalizeEndpointAttributes checks the attributes of an endpoint and returns
// them in the form they are stored: Enabled in lowercase. ChannelId and UserId
// belong to Baidu endpoints only.
func normalizeEndpointAttributes(platform string, attrs map[string]string) (map[string]string, *TopicError) {
	normalized := make(map[string]string, len(attrs))

	for _, name := range slices.Sorted(maps.Keys(attrs)) {
		value := attrs[name]

		switch name {
		case attrEndpointCustomUserData:
			if len(value) >= maxCustomUserDataBytes {
				return nil, invalidParameter("Attributes Reason: %s must be less than 2KB", name)
			}
		case attrEndpointEnabled:
			value = strings.ToLower(value)
			if value != attrValueTrue && value != attrValueFalse {
				return nil, invalidParameter("Attributes Reason: Invalid value for attribute: %s", name)
			}
		case attrEndpointToken:
			if value == "" {
				return nil, invalidParameter("Attributes Reason: %s must not be empty", name)
			}
		case attrEndpointChannelID, attrEndpointUserID:
			if platform != platformBaidu {
				return nil, invalidParameter("Attributes Reason: Invalid attribute name: %s", name)
			}

			if value == "" {
				return nil, invalidParameter("Attributes Reason: %s must not be empty", name)
			}
		default:
			return nil, invalidParameter("Attributes Reason: Invalid attribute name: %s", name)
		}

		normalized[name] = value
	}

	return normalized, nil
}

// normalizeToken returns the token as SNS stores it: the device token of an
// iOS platform is returned in lowercase.
func normalizeToken(platform, token string) string {
	if isAPNSPlatform(platform) {
		return strings.ToLower(token)
	}

	return token
}

// sameEndpointSettings reports whether two attribute maps configure an endpoint
// alike, with an absent Enabled meaning true.
func sameEndpointSettings(a, b map[string]string) bool {
	return a[attrEndpointCustomUserData] == b[attrEndpointCustomUserData] &&
		a[attrEndpointChannelID] == b[attrEndpointChannelID] &&
		a[attrEndpointUserID] == b[attrEndpointUserID] &&
		(a[attrEndpointEnabled] != attrValueFalse) == (b[attrEndpointEnabled] != attrValueFalse)
}

// validateBaiduEndpoint checks what a Baidu endpoint needs on top of the rest:
// ChannelId and UserId, and a token that holds the ChannelId.
func validateBaiduEndpoint(token string, attrs map[string]string) *TopicError {
	for _, name := range []string{attrEndpointChannelID, attrEndpointUserID} {
		if attrs[name] == "" {
			return invalidParameter("Attributes Reason: %s is required for a Baidu endpoint", name)
		}
	}

	if !strings.Contains(token, attrs[attrEndpointChannelID]) {
		return invalidParameter("Token Reason: The token of a Baidu endpoint must contain the %s", attrEndpointChannelID)
	}

	return nil
}

// endpointWithTokenLocked returns the endpoint of the application that holds
// token, other than the one named skipARN. The caller must hold the lock.
func (m *MemoryStorage) endpointWithTokenLocked(applicationARN, token, skipARN string) *PlatformEndpoint {
	for arn, endpoint := range m.PlatformEndpoints {
		if arn != skipARN && endpoint.ApplicationARN == applicationARN && endpoint.Attributes[attrEndpointToken] == token {
			return endpoint
		}
	}

	return nil
}

// CreatePlatformEndpoint creates an endpoint of a platform application.
//
// The call is idempotent: when the application already has an endpoint for the
// token, its ARN is returned if the attributes are the same, and the call is
// refused if they are not.
func (m *MemoryStorage) CreatePlatformEndpoint(_ context.Context, applicationARN, token string, attributes map[string]string) (*PlatformEndpoint, error) {
	if !isPlatformApplicationARN(applicationARN) {
		return nil, invalidParameter("PlatformApplicationArn Reason: %s is not a platform application ARN", applicationARN)
	}

	if token == "" {
		return nil, invalidParameter("Token Reason: Token must not be empty")
	}

	platform := platformOfApplicationARN(applicationARN)

	attrs, fault := normalizeEndpointAttributes(platform, attributes)
	if fault != nil {
		return nil, fault
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	application, exists := m.PlatformApplications[applicationARN]
	if !exists {
		return nil, &TopicError{Code: errNotFound, Message: msgPlatformApplicationNotFound}
	}

	attrs[attrEndpointToken] = normalizeToken(application.Platform, token)

	if application.Platform == platformBaidu {
		if fault := validateBaiduEndpoint(attrs[attrEndpointToken], attrs); fault != nil {
			return nil, fault
		}
	}

	if existing := m.endpointWithTokenLocked(applicationARN, attrs[attrEndpointToken], ""); existing != nil {
		if !sameEndpointSettings(existing.Attributes, attrs) {
			return nil, invalidParameter("Token Reason: Endpoint %s already exists with the same Token, but different attributes.", existing.ARN)
		}

		return existing.snapshot(), nil
	}

	if _, set := attrs[attrEndpointEnabled]; !set {
		attrs[attrEndpointEnabled] = attrValueTrue
	}

	endpoint := &PlatformEndpoint{
		ARN:            endpointARN(application),
		ApplicationARN: applicationARN,
		Attributes:     attrs,
	}

	m.PlatformEndpoints[endpoint.ARN] = endpoint

	m.saveLocked()

	return endpoint.snapshot(), nil
}

// DeleteEndpoint deletes an endpoint. Like SNS, it succeeds when the endpoint
// does not exist. Subscriptions of the endpoint are left in place.
func (m *MemoryStorage) DeleteEndpoint(_ context.Context, endpointARN string) error {
	if !isEndpointARN(endpointARN) {
		return invalidParameter("EndpointArn Reason: %s is not an endpoint ARN", endpointARN)
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if _, exists := m.PlatformEndpoints[endpointARN]; !exists {
		return nil
	}

	delete(m.PlatformEndpoints, endpointARN)

	m.saveLocked()

	return nil
}

// GetEndpoint returns a snapshot of the endpoint, or NotFound.
func (m *MemoryStorage) GetEndpoint(_ context.Context, endpointARN string) (*PlatformEndpoint, error) {
	if !isEndpointARN(endpointARN) {
		return nil, invalidParameter("EndpointArn Reason: %s is not an endpoint ARN", endpointARN)
	}

	m.mu.RLock()
	defer m.mu.RUnlock()

	endpoint, exists := m.PlatformEndpoints[endpointARN]
	if !exists {
		return nil, &TopicError{Code: errNotFound, Message: msgEndpointNotFound}
	}

	return endpoint.snapshot(), nil
}

// SetEndpointAttributes writes the given attributes onto an endpoint. Two
// endpoints of an application never hold the same token.
func (m *MemoryStorage) SetEndpointAttributes(_ context.Context, endpointARN string, attributes map[string]string) error {
	if !isEndpointARN(endpointARN) {
		return invalidParameter("EndpointArn Reason: %s is not an endpoint ARN", endpointARN)
	}

	if len(attributes) == 0 {
		return invalidParameter("Attributes Reason: at least one attribute is required")
	}

	attrs, fault := normalizeEndpointAttributes(platformOfEndpointARN(endpointARN), attributes)
	if fault != nil {
		return fault
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	endpoint, exists := m.PlatformEndpoints[endpointARN]
	if !exists {
		return &TopicError{Code: errNotFound, Message: msgEndpointNotFound}
	}

	if token, set := attrs[attrEndpointToken]; set {
		token = normalizeToken(platformOfApplicationARN(endpoint.ApplicationARN), token)
		attrs[attrEndpointToken] = token

		if other := m.endpointWithTokenLocked(endpoint.ApplicationARN, token, endpointARN); other != nil {
			return invalidParameter("Token Reason: Endpoint %s already exists with the same Token.", other.ARN)
		}
	}

	maps.Copy(endpoint.Attributes, attrs)

	m.saveLocked()

	return nil
}

// ListEndpointsByPlatformApplication returns one page of the endpoints of a platform application.
func (m *MemoryStorage) ListEndpointsByPlatformApplication(_ context.Context, applicationARN, nextToken string) ([]*PlatformEndpoint, string, error) {
	if !isPlatformApplicationARN(applicationARN) {
		return nil, "", invalidParameter("PlatformApplicationArn Reason: %s is not a platform application ARN", applicationARN)
	}

	// An endpoint ARN repeats the platform and name of its application.
	prefix := strings.Replace(applicationARN, ":app/", ":endpoint/", 1) + "/"
	ofApplication := func(token string) bool { return strings.HasPrefix(token, prefix) }

	if err := checkNextToken(nextToken, ofApplication); err != nil {
		return nil, "", err
	}

	m.mu.RLock()
	defer m.mu.RUnlock()

	if _, exists := m.PlatformApplications[applicationARN]; !exists {
		return nil, "", &TopicError{Code: errNotFound, Message: msgPlatformApplicationNotFound}
	}

	arns := make([]string, 0, len(m.PlatformEndpoints))

	for arn, endpoint := range m.PlatformEndpoints {
		if endpoint.ApplicationARN == applicationARN {
			arns = append(arns, arn)
		}
	}

	slices.Sort(arns)

	page, next := pageOfSorted(arns, nextToken)

	endpoints := make([]*PlatformEndpoint, 0, len(page))
	for _, arn := range page {
		endpoints = append(endpoints, m.PlatformEndpoints[arn].snapshot())
	}

	return endpoints, next, nil
}

// publishToEndpoint accepts a message published to a mobile push endpoint.
//
// kumo cannot reach APNs, FCM or ADM, so the message is checked like any other
// and then dropped, as a message for any protocol kumo does not deliver is.
// Like SNS, it refuses the message of a disabled endpoint.
func (m *MemoryStorage) publishToEndpoint(endpointARN string, message *PublishBatchEntry) (*PublishResult, error) {
	if _, err := messagesForStructure(message.Message, message.MessageStructure); err != nil {
		return nil, err
	}

	if fault := messageFault(message); fault != nil {
		return nil, fault
	}

	if err := validateEntryAttributes(message.MessageAttributes); err != nil {
		return nil, err
	}

	m.mu.RLock()
	endpoint, exists := m.PlatformEndpoints[endpointARN]
	enabled := exists && endpoint.enabled()
	m.mu.RUnlock()

	if !exists {
		return nil, &TopicError{Code: errNotFound, Message: msgEndpointNotFound}
	}

	if !enabled {
		return nil, &TopicError{Code: errEndpointDisabled, Message: "Endpoint is disabled"}
	}

	if fault := topicFault(message, topicRules{maxBytes: defaultMaxMessageBytes}); fault != nil {
		return nil, fault
	}

	return &PublishResult{MessageID: uuid.New().String()}, nil
}

// CreatePlatformEndpoint handles the CreatePlatformEndpoint action.
func (s *Service) CreatePlatformEndpoint(w http.ResponseWriter, r *http.Request) {
	var req createPlatformEndpointRequest
	if err := service.ReadJSONRequest(r, &req); err != nil {
		writeTopicError(w, errInvalidParameter, "Failed to parse request body", http.StatusBadRequest)

		return
	}

	if req.PlatformApplicationArn == "" {
		writeTopicError(w, errInvalidParameter, "PlatformApplicationArn is required", http.StatusBadRequest)

		return
	}

	if req.Token == "" {
		writeTopicError(w, errInvalidParameter, "Token is required", http.StatusBadRequest)

		return
	}

	attributes := maps.Clone(req.Attributes)
	if attributes == nil {
		attributes = make(map[string]string)
	}

	// The Token parameter is the token; it is not an attribute of the call.
	delete(attributes, attrEndpointToken)

	if req.CustomUserData != "" {
		attributes[attrEndpointCustomUserData] = req.CustomUserData.String()
	}

	endpoint, err := s.storage.CreatePlatformEndpoint(r.Context(), req.PlatformApplicationArn, req.Token.String(), attributes)
	if err != nil {
		handleTopicError(w, err)

		return
	}

	writeXMLResponse(w, XMLCreatePlatformEndpointResponse{
		Xmlns:                        snsXMLNS,
		CreatePlatformEndpointResult: XMLCreatePlatformEndpointResult{EndpointArn: endpoint.ARN},
		ResponseMetadata:             ResponseMetadata{RequestID: uuid.New().String()},
	})
}

// DeleteEndpoint handles the DeleteEndpoint action.
func (s *Service) DeleteEndpoint(w http.ResponseWriter, r *http.Request) {
	var req endpointARNRequest
	if err := service.ReadJSONRequest(r, &req); err != nil {
		writeTopicError(w, errInvalidParameter, "Failed to parse request body", http.StatusBadRequest)

		return
	}

	if req.EndpointArn == "" {
		writeTopicError(w, errInvalidParameter, "EndpointArn is required", http.StatusBadRequest)

		return
	}

	if err := s.storage.DeleteEndpoint(r.Context(), req.EndpointArn); err != nil {
		handleTopicError(w, err)

		return
	}

	writeXMLResponse(w, XMLDeleteEndpointResponse{
		Xmlns:            snsXMLNS,
		ResponseMetadata: ResponseMetadata{RequestID: uuid.New().String()},
	})
}

// GetEndpointAttributes handles the GetEndpointAttributes action.
func (s *Service) GetEndpointAttributes(w http.ResponseWriter, r *http.Request) {
	var req endpointARNRequest
	if err := service.ReadJSONRequest(r, &req); err != nil {
		writeTopicError(w, errInvalidParameter, "Failed to parse request body", http.StatusBadRequest)

		return
	}

	if req.EndpointArn == "" {
		writeTopicError(w, errInvalidParameter, "EndpointArn is required", http.StatusBadRequest)

		return
	}

	endpoint, err := s.storage.GetEndpoint(r.Context(), req.EndpointArn)
	if err != nil {
		handleTopicError(w, err)

		return
	}

	writeXMLResponse(w, XMLGetEndpointAttributesResponse{
		Xmlns: snsXMLNS,
		GetEndpointAttributesResult: XMLGetEndpointAttributesResult{
			Attributes: attributesMap(endpoint.publicAttributes()),
		},
		ResponseMetadata: ResponseMetadata{RequestID: uuid.New().String()},
	})
}

// SetEndpointAttributes handles the SetEndpointAttributes action.
func (s *Service) SetEndpointAttributes(w http.ResponseWriter, r *http.Request) {
	var req setEndpointAttributesRequest
	if err := service.ReadJSONRequest(r, &req); err != nil {
		writeTopicError(w, errInvalidParameter, "Failed to parse request body", http.StatusBadRequest)

		return
	}

	if req.EndpointArn == "" {
		writeTopicError(w, errInvalidParameter, "EndpointArn is required", http.StatusBadRequest)

		return
	}

	if err := s.storage.SetEndpointAttributes(r.Context(), req.EndpointArn, req.Attributes); err != nil {
		handleTopicError(w, err)

		return
	}

	writeXMLResponse(w, XMLSetEndpointAttributesResponse{
		Xmlns:            snsXMLNS,
		ResponseMetadata: ResponseMetadata{RequestID: uuid.New().String()},
	})
}

// ListEndpointsByPlatformApplication handles the ListEndpointsByPlatformApplication action.
func (s *Service) ListEndpointsByPlatformApplication(w http.ResponseWriter, r *http.Request) {
	var req listEndpointsByPlatformApplicationRequest
	if err := service.ReadJSONRequest(r, &req); err != nil {
		writeTopicError(w, errInvalidParameter, "Failed to parse request body", http.StatusBadRequest)

		return
	}

	if req.PlatformApplicationArn == "" {
		writeTopicError(w, errInvalidParameter, "PlatformApplicationArn is required", http.StatusBadRequest)

		return
	}

	endpoints, nextToken, err := s.storage.ListEndpointsByPlatformApplication(r.Context(), req.PlatformApplicationArn, req.NextToken.String())
	if err != nil {
		handleTopicError(w, err)

		return
	}

	members := make([]XMLEndpointMember, 0, len(endpoints))
	for _, endpoint := range endpoints {
		members = append(members, XMLEndpointMember{
			EndpointArn: endpoint.ARN,
			Attributes:  attributesMap(endpoint.publicAttributes()),
		})
	}

	writeXMLResponse(w, XMLListEndpointsByPlatformApplicationResponse{
		Xmlns: snsXMLNS,
		ListEndpointsByPlatformApplicationResult: XMLListEndpointsByPlatformApplicationResult{
			Endpoints: XMLEndpoints{Member: members},
			NextToken: nextToken,
		},
		ResponseMetadata: ResponseMetadata{RequestID: uuid.New().String()},
	})
}
