package sns

import (
	"context"
	"fmt"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"github.com/sivchari/kumo/internal/service"
)

// Mobile push platform applications.
// See https://docs.aws.amazon.com/sns/latest/api/API_CreatePlatformApplication.html
const (
	platformADM             = "ADM"
	platformAPNS            = "APNS"
	platformAPNSSandbox     = "APNS_SANDBOX"
	platformAPNSVoIP        = "APNS_VOIP"
	platformAPNSVoIPSandbox = "APNS_VOIP_SANDBOX"
	platformMacOS           = "MACOS"
	platformMacOSSandbox    = "MACOS_SANDBOX"
	platformBaidu           = "BAIDU"
	platformGCM             = "GCM"
	platformMPNS            = "MPNS"
	platformWNS             = "WNS"

	attrPlatformCredential        = "PlatformCredential"
	attrPlatformPrincipal         = "PlatformPrincipal"
	attrApplePlatformTeamID       = "ApplePlatformTeamID"
	attrApplePlatformBundleID     = "ApplePlatformBundleID"
	attrSuccessFeedbackSampleRate = "SuccessFeedbackSampleRate"

	maxPlatformApplicationNameLen = 256

	// listPageSize is the most items a paginated SNS list returns.
	listPageSize = 100

	maxSampleRate = 100

	msgPlatformApplicationNotFound = "PlatformApplication does not exist"
)

var (
	// platformApplicationNamePattern is the grammar of a platform application name.
	platformApplicationNamePattern = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,256}$`)

	// platformApplicationAttributes are the attributes SetPlatformApplicationAttributes accepts.
	platformApplicationAttributes = map[string]struct{}{
		attrPlatformCredential:        {},
		attrPlatformPrincipal:         {},
		"EventEndpointCreated":        {},
		"EventEndpointDeleted":        {},
		"EventEndpointUpdated":        {},
		"EventDeliveryFailure":        {},
		"SuccessFeedbackRoleArn":      {},
		"FailureFeedbackRoleArn":      {},
		attrSuccessFeedbackSampleRate: {},
		attrApplePlatformTeamID:       {},
		attrApplePlatformBundleID:     {},
	}

	// secretPlatformApplicationAttributes are the attributes that are kept but never read back.
	secretPlatformApplicationAttributes = []string{attrPlatformCredential, attrPlatformPrincipal}
)

// invalidParameter builds the InvalidParameter fault.
func invalidParameter(format string, args ...any) *TopicError {
	return &TopicError{Code: errInvalidParameter, Message: "Invalid parameter: " + fmt.Sprintf(format, args...)}
}

// isSupportedPlatform reports whether platform is one CreatePlatformApplication accepts.
//
// The CreatePlatformApplication reference lists ADM, APNS, APNS_SANDBOX and GCM
// as the platforms and gives credentials for Baidu, MPNS and WNS; the Apple
// VoIP and macOS variants are what the SNS console offers. kumo accepts all of
// them, as refusing a platform SNS accepts is the worse divergence.
func isSupportedPlatform(platform string) bool {
	switch platform {
	case platformADM, platformBaidu, platformGCM, platformMPNS, platformWNS:
		return true
	default:
		return isAPNSPlatform(platform)
	}
}

// isAPNSPlatform reports whether platform is one of the Apple platforms: APNS
// and its sandbox, VoIP and macOS variants.
func isAPNSPlatform(platform string) bool {
	switch platform {
	case platformAPNS, platformAPNSSandbox, platformAPNSVoIP, platformAPNSVoIPSandbox, platformMacOS, platformMacOSSandbox:
		return true
	default:
		return false
	}
}

// principalRequired reports whether a platform application of platform needs a
// PlatformPrincipal. The CreatePlatformApplication reference requires it on
// every platform except GCM.
func principalRequired(platform string) bool {
	return platform != platformGCM
}

// validatePlatformApplicationAttributes checks the attributes of a platform
// application. On creation the credential, and for every platform that has
// one the principal, must be given.
func validatePlatformApplicationAttributes(platform string, attrs map[string]string, creating bool) *TopicError {
	for _, name := range slices.Sorted(maps.Keys(attrs)) {
		if _, known := platformApplicationAttributes[name]; !known {
			return invalidParameter("Attributes Reason: Invalid attribute name: %s", name)
		}

		if fault := validatePlatformApplicationAttribute(platform, name, attrs[name]); fault != nil {
			return fault
		}
	}

	if !creating {
		return nil
	}

	if attrs[attrPlatformCredential] == "" {
		return invalidParameter("Attributes Reason: %s is required", attrPlatformCredential)
	}

	if principalRequired(platform) && attrs[attrPlatformPrincipal] == "" {
		return invalidParameter("Attributes Reason: %s is required for platform %s", attrPlatformPrincipal, platform)
	}

	return nil
}

// validatePlatformApplicationAttribute checks one attribute value.
func validatePlatformApplicationAttribute(platform, name, value string) *TopicError {
	switch name {
	case attrPlatformCredential:
		if value == "" {
			return invalidParameter("Attributes Reason: %s must not be empty", name)
		}
	case attrPlatformPrincipal:
		if value == "" && principalRequired(platform) {
			return invalidParameter("Attributes Reason: %s must not be empty", name)
		}
	case attrApplePlatformTeamID, attrApplePlatformBundleID:
		if !isAPNSPlatform(platform) {
			return invalidParameter("Attributes Reason: %s applies to token-based APNS only", name)
		}
	case attrSuccessFeedbackSampleRate:
		if rate, err := strconv.Atoi(value); err != nil || rate < 0 || rate > maxSampleRate {
			return invalidParameter("Attributes Reason: %s must be an integer between 0 and %d", name, maxSampleRate)
		}
	}

	return nil
}

// platformApplicationARN builds the ARN of a platform application.
func platformApplicationARN(platform, name string) string {
	return fmt.Sprintf("arn:aws:sns:%s:%s:app/%s/%s", defaultRegion, service.AccountID(), platform, name)
}

// snsResource returns the resource part of an SNS ARN, or false when arn is not one.
func snsResource(arn string) (string, bool) {
	return arnResourceOf(arn, serviceName)
}

// arnResourceOf returns the resource part of an ARN of service, or false when
// arn is not one.
func arnResourceOf(arn, service string) (string, bool) {
	parts := strings.SplitN(arn, ":", arnFields)
	if len(parts) != arnFields || parts[0] != "arn" || parts[arnServiceField] != service {
		return "", false
	}

	return parts[arnResourceField], true
}

// isPlatformApplicationARN reports whether arn has the shape of a platform application ARN.
func isPlatformApplicationARN(arn string) bool {
	resource, ok := snsResource(arn)
	if !ok {
		return false
	}

	parts := strings.Split(resource, "/")

	return len(parts) == 3 && parts[0] == "app" && parts[1] != "" && parts[2] != ""
}

// platformOfApplicationARN returns the platform segment of a platform application ARN.
func platformOfApplicationARN(arn string) string {
	resource, _ := snsResource(arn)
	parts := strings.Split(resource, "/")

	return parts[1]
}

// snapshot returns a copy of the platform application that shares no map with it.
// The caller must hold the lock that guards the application.
func (a *PlatformApplication) snapshot() *PlatformApplication {
	clone := *a
	clone.Attributes = maps.Clone(a.Attributes)

	return &clone
}

// publicAttributes returns the attributes of the application that SNS reads
// back: the credential and the principal are kept but never returned.
func (a *PlatformApplication) publicAttributes() map[string]string {
	attrs := maps.Clone(a.Attributes)
	if attrs == nil {
		attrs = make(map[string]string)
	}

	for _, name := range secretPlatformApplicationAttributes {
		delete(attrs, name)
	}

	return attrs
}

// pageOfSorted returns the page of keys that starts at nextToken, and the
// token of the page after it. keys must be sorted. The token is the first key
// of the next page, so it stays usable if that key is deleted in between.
func pageOfSorted(keys []string, nextToken string) (page []string, next string) {
	start := 0
	if nextToken != "" {
		start = sort.SearchStrings(keys, nextToken)
	}

	end := min(start+listPageSize, len(keys))
	if end < len(keys) {
		next = keys[end]
	}

	return keys[start:end], next
}

// CreatePlatformApplication creates a platform application.
//
// The call is idempotent for an application of the same name and platform:
// with the same attributes the existing ARN is returned, with different ones
// the call is refused. The credential is stored and never returned.
func (m *MemoryStorage) CreatePlatformApplication(_ context.Context, name, platform string, attributes map[string]string) (*PlatformApplication, error) {
	if !platformApplicationNamePattern.MatchString(name) {
		return nil, invalidParameter("Name Reason: Application names must be made up of only uppercase and lowercase ASCII letters, numbers, underscores, hyphens, and periods, and must be between 1 and %d characters long.", maxPlatformApplicationNameLen)
	}

	if !isSupportedPlatform(platform) {
		return nil, invalidParameter("Platform Reason: %s is not supported", platform)
	}

	if fault := validatePlatformApplicationAttributes(platform, attributes, true); fault != nil {
		return nil, fault
	}

	arn := platformApplicationARN(platform, name)

	m.mu.Lock()
	defer m.mu.Unlock()

	if existing, exists := m.PlatformApplications[arn]; exists {
		if !maps.Equal(existing.Attributes, attributes) {
			return nil, invalidParameter("Name Reason: Platform application already exists with the same name, but different attributes.")
		}

		return existing.snapshot(), nil
	}

	application := &PlatformApplication{
		ARN:        arn,
		Name:       name,
		Platform:   platform,
		Attributes: maps.Clone(attributes),
	}

	m.PlatformApplications[arn] = application

	m.saveLocked()

	return application.snapshot(), nil
}

// DeletePlatformApplication deletes a platform application and its endpoints.
// Like SNS, it succeeds when the application does not exist.
func (m *MemoryStorage) DeletePlatformApplication(_ context.Context, applicationARN string) error {
	if !isPlatformApplicationARN(applicationARN) {
		return invalidParameter("PlatformApplicationArn Reason: %s is not a platform application ARN", applicationARN)
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if _, exists := m.PlatformApplications[applicationARN]; !exists {
		return nil
	}

	for endpointARN, endpoint := range m.PlatformEndpoints {
		if endpoint.ApplicationARN == applicationARN {
			delete(m.PlatformEndpoints, endpointARN)
		}
	}

	delete(m.PlatformApplications, applicationARN)

	m.saveLocked()

	return nil
}

// GetPlatformApplication returns a snapshot of the platform application, or NotFound.
func (m *MemoryStorage) GetPlatformApplication(_ context.Context, applicationARN string) (*PlatformApplication, error) {
	if !isPlatformApplicationARN(applicationARN) {
		return nil, invalidParameter("PlatformApplicationArn Reason: %s is not a platform application ARN", applicationARN)
	}

	m.mu.RLock()
	defer m.mu.RUnlock()

	application, exists := m.PlatformApplications[applicationARN]
	if !exists {
		return nil, &TopicError{Code: errNotFound, Message: msgPlatformApplicationNotFound}
	}

	return application.snapshot(), nil
}

// SetPlatformApplicationAttributes writes the given attributes onto a platform application.
func (m *MemoryStorage) SetPlatformApplicationAttributes(_ context.Context, applicationARN string, attributes map[string]string) error {
	if !isPlatformApplicationARN(applicationARN) {
		return invalidParameter("PlatformApplicationArn Reason: %s is not a platform application ARN", applicationARN)
	}

	if len(attributes) == 0 {
		return invalidParameter("Attributes Reason: at least one attribute is required")
	}

	if fault := validatePlatformApplicationAttributes(platformOfApplicationARN(applicationARN), attributes, false); fault != nil {
		return fault
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	application, exists := m.PlatformApplications[applicationARN]
	if !exists {
		return &TopicError{Code: errNotFound, Message: msgPlatformApplicationNotFound}
	}

	if application.Attributes == nil {
		application.Attributes = make(map[string]string, len(attributes))
	}

	maps.Copy(application.Attributes, attributes)

	m.saveLocked()

	return nil
}

// ListPlatformApplications returns one page of the platform applications.
func (m *MemoryStorage) ListPlatformApplications(_ context.Context, nextToken string) ([]*PlatformApplication, string, error) {
	if err := checkNextToken(nextToken, isPlatformApplicationARN); err != nil {
		return nil, "", err
	}

	m.mu.RLock()
	defer m.mu.RUnlock()

	page, next := pageOfSorted(slices.Sorted(maps.Keys(m.PlatformApplications)), nextToken)

	applications := make([]*PlatformApplication, 0, len(page))
	for _, arn := range page {
		applications = append(applications, m.PlatformApplications[arn].snapshot())
	}

	return applications, next, nil
}

// CreatePlatformApplication handles the CreatePlatformApplication action.
func (s *Service) CreatePlatformApplication(w http.ResponseWriter, r *http.Request) {
	var req createPlatformApplicationRequest
	if err := service.ReadJSONRequest(r, &req); err != nil {
		writeTopicError(w, errInvalidParameter, "Failed to parse request body", http.StatusBadRequest)

		return
	}

	if req.Name == "" {
		writeTopicError(w, errInvalidParameter, "Name is required", http.StatusBadRequest)

		return
	}

	if req.Platform == "" {
		writeTopicError(w, errInvalidParameter, "Platform is required", http.StatusBadRequest)

		return
	}

	application, err := s.storage.CreatePlatformApplication(r.Context(), req.Name.String(), req.Platform, req.Attributes)
	if err != nil {
		handleTopicError(w, err)

		return
	}

	writeXMLResponse(w, XMLCreatePlatformApplicationResponse{
		Xmlns: snsXMLNS,
		CreatePlatformApplicationResult: XMLCreatePlatformApplicationResult{
			PlatformApplicationArn: application.ARN,
		},
		ResponseMetadata: ResponseMetadata{RequestID: uuid.New().String()},
	})
}

// DeletePlatformApplication handles the DeletePlatformApplication action.
func (s *Service) DeletePlatformApplication(w http.ResponseWriter, r *http.Request) {
	var req platformApplicationARNRequest
	if err := service.ReadJSONRequest(r, &req); err != nil {
		writeTopicError(w, errInvalidParameter, "Failed to parse request body", http.StatusBadRequest)

		return
	}

	if req.PlatformApplicationArn == "" {
		writeTopicError(w, errInvalidParameter, "PlatformApplicationArn is required", http.StatusBadRequest)

		return
	}

	if err := s.storage.DeletePlatformApplication(r.Context(), req.PlatformApplicationArn); err != nil {
		handleTopicError(w, err)

		return
	}

	writeXMLResponse(w, XMLDeletePlatformApplicationResponse{
		Xmlns:            snsXMLNS,
		ResponseMetadata: ResponseMetadata{RequestID: uuid.New().String()},
	})
}

// GetPlatformApplicationAttributes handles the GetPlatformApplicationAttributes action.
// The credential and the principal of the application are not returned.
func (s *Service) GetPlatformApplicationAttributes(w http.ResponseWriter, r *http.Request) {
	var req platformApplicationARNRequest
	if err := service.ReadJSONRequest(r, &req); err != nil {
		writeTopicError(w, errInvalidParameter, "Failed to parse request body", http.StatusBadRequest)

		return
	}

	if req.PlatformApplicationArn == "" {
		writeTopicError(w, errInvalidParameter, "PlatformApplicationArn is required", http.StatusBadRequest)

		return
	}

	application, err := s.storage.GetPlatformApplication(r.Context(), req.PlatformApplicationArn)
	if err != nil {
		handleTopicError(w, err)

		return
	}

	writeXMLResponse(w, XMLGetPlatformApplicationAttributesResponse{
		Xmlns: snsXMLNS,
		GetPlatformApplicationAttributesResult: XMLGetPlatformApplicationAttributesResult{
			Attributes: attributesMap(application.publicAttributes()),
		},
		ResponseMetadata: ResponseMetadata{RequestID: uuid.New().String()},
	})
}

// SetPlatformApplicationAttributes handles the SetPlatformApplicationAttributes action.
func (s *Service) SetPlatformApplicationAttributes(w http.ResponseWriter, r *http.Request) {
	var req setPlatformApplicationAttributesRequest
	if err := service.ReadJSONRequest(r, &req); err != nil {
		writeTopicError(w, errInvalidParameter, "Failed to parse request body", http.StatusBadRequest)

		return
	}

	if req.PlatformApplicationArn == "" {
		writeTopicError(w, errInvalidParameter, "PlatformApplicationArn is required", http.StatusBadRequest)

		return
	}

	if err := s.storage.SetPlatformApplicationAttributes(r.Context(), req.PlatformApplicationArn, req.Attributes); err != nil {
		handleTopicError(w, err)

		return
	}

	writeXMLResponse(w, XMLSetPlatformApplicationAttributesResponse{
		Xmlns:            snsXMLNS,
		ResponseMetadata: ResponseMetadata{RequestID: uuid.New().String()},
	})
}

// ListPlatformApplications handles the ListPlatformApplications action.
func (s *Service) ListPlatformApplications(w http.ResponseWriter, r *http.Request) {
	var req listPlatformApplicationsRequest
	if err := service.ReadJSONRequest(r, &req); err != nil {
		writeTopicError(w, errInvalidParameter, "Failed to parse request body", http.StatusBadRequest)

		return
	}

	applications, nextToken, err := s.storage.ListPlatformApplications(r.Context(), req.NextToken.String())
	if err != nil {
		handleTopicError(w, err)

		return
	}

	members := make([]XMLPlatformApplicationMember, 0, len(applications))
	for _, application := range applications {
		members = append(members, XMLPlatformApplicationMember{
			PlatformApplicationArn: application.ARN,
			Attributes:             attributesMap(application.publicAttributes()),
		})
	}

	writeXMLResponse(w, XMLListPlatformApplicationsResponse{
		Xmlns: snsXMLNS,
		ListPlatformApplicationsResult: XMLListPlatformApplicationsResult{
			PlatformApplications: XMLPlatformApplications{Member: members},
			NextToken:            nextToken,
		},
		ResponseMetadata: ResponseMetadata{RequestID: uuid.New().String()},
	})
}

// attributesMap renders an attribute map as the Query protocol entries, in
// key order so the response does not depend on map order.
func attributesMap(attrs map[string]string) XMLAttributesMap {
	entries := make([]XMLAttributeEntry, 0, len(attrs))
	for _, name := range slices.Sorted(maps.Keys(attrs)) {
		entries = append(entries, XMLAttributeEntry{Key: name, Value: attrs[name]})
	}

	return XMLAttributesMap{Entry: entries}
}
