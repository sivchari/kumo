package kms

import (
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"unicode/utf8"
)

// Request limits from the AWS KMS API reference for the grant operations.
const (
	maxGrantTokens                  = 10
	maxGrantTokenLength             = 8192
	maxGrantNameLength              = 256
	maxPrincipalLength              = 256
	maxServicePrincipalLength       = 128
	maxGrantIDMemberLength          = 128
	maxKeyIDMemberLength            = 2048
	maxMarkerLength                 = 1024
	minGrantPageSize          int32 = 1
	maxGrantPageSize          int32 = 1000
)

var (
	grantNamePattern        = regexp.MustCompile(`^[a-zA-Z0-9:/_-]+$`)
	principalIDPattern      = regexp.MustCompile(`^[\w+=,.@:/-]+$`)
	servicePrincipalPattern = regexp.MustCompile(`^([A-Za-z0-9\-]+)\.([A-Za-z0-9\-]+)(\.[A-Za-z0-9\-]+)+$`)
)

// CreateGrant handles the CreateGrant API.
func (s *Service) CreateGrant(w http.ResponseWriter, r *http.Request) {
	var req CreateGrantRequest
	if !decodeKMSRequest(w, r, &req) || !requireKMSKeyID(w, nil, req.KeyID) {
		return
	}

	if !validateCreateGrantRequest(w, &req) {
		return
	}

	params := &CreateGrantParams{
		GranteePrincipal:         deref(req.GranteePrincipal),
		GranteeServicePrincipal:  deref(req.GranteeServicePrincipal),
		RetiringPrincipal:        deref(req.RetiringPrincipal),
		RetiringServicePrincipal: deref(req.RetiringServicePrincipal),
		Operations:               req.Operations,
		Constraints:              req.Constraints,
		Name:                     deref(req.Name),
		DryRun:                   deref(req.DryRun),
	}

	grant, keyOrigin, err := s.storage.CreateGrant(r.Context(), req.KeyID, params)
	if err != nil {
		handleKMSError(w, err)

		return
	}

	token, err := newGrantToken(grant.GrantID)
	if err != nil {
		handleKMSError(w, err)

		return
	}

	writeKMSResponse(w, &CreateGrantResponse{GrantToken: token, GrantID: grant.GrantID, KeyOrigin: keyOrigin})
}

// ListGrants handles the ListGrants API.
func (s *Service) ListGrants(w http.ResponseWriter, r *http.Request) {
	var req ListGrantsRequest
	if !decodeKMSRequest(w, r, &req) || !requireKMSKeyID(w, nil, req.KeyID) {
		return
	}

	if !validateListGrantsRequest(w, &req) {
		return
	}

	filter := &ListGrantsFilter{
		GrantID:                 deref(req.GrantID),
		GranteePrincipal:        deref(req.GranteePrincipal),
		GranteeServicePrincipal: deref(req.GranteeServicePrincipal),
	}

	grants, nextMarker, err := s.storage.ListGrants(r.Context(), req.KeyID, filter, newGrantPage(req.Limit, req.Marker))
	if err != nil {
		handleKMSError(w, err)

		return
	}

	writeKMSResponse(w, newGrantListing(grants, nextMarker))
}

// ListRetirableGrants handles the ListRetirableGrants API.
func (s *Service) ListRetirableGrants(w http.ResponseWriter, r *http.Request) {
	var req ListRetirableGrantsRequest
	if !decodeKMSRequest(w, r, &req) || !validateListRetirableGrantsRequest(w, &req) {
		return
	}

	grants, nextMarker, err := s.storage.ListRetirableGrants(r.Context(), deref(req.RetiringPrincipal), deref(req.RetiringServicePrincipal), newGrantPage(req.Limit, req.Marker))
	if err != nil {
		handleKMSError(w, err)

		return
	}

	writeKMSResponse(w, newGrantListing(grants, nextMarker))
}

// RetireGrant handles the RetireGrant API.
func (s *Service) RetireGrant(w http.ResponseWriter, r *http.Request) {
	var req RetireGrantRequest
	if !decodeKMSRequest(w, r, &req) || !validateRetireGrantRequest(w, &req) {
		return
	}

	params := &RetireGrantParams{
		GrantToken: deref(req.GrantToken),
		KeyID:      deref(req.KeyID),
		GrantID:    deref(req.GrantID),
		DryRun:     deref(req.DryRun),
	}

	if err := s.storage.RetireGrant(r.Context(), params); err != nil {
		handleKMSError(w, err)

		return
	}

	writeKMSResponse(w, &RetireGrantResponse{})
}

// RevokeGrant handles the RevokeGrant API.
func (s *Service) RevokeGrant(w http.ResponseWriter, r *http.Request) {
	var req RevokeGrantRequest
	if !decodeKMSRequest(w, r, &req) || !requireKMSKeyID(w, nil, req.KeyID) {
		return
	}

	if req.GrantID == "" {
		writeConstraintError(w, "grantId", "", "Member must not be null")

		return
	}

	if !validateStringMember(w, "grantId", &req.GrantID, maxGrantIDMemberLength, nil) {
		return
	}

	if !isGrantID(req.GrantID) {
		handleKMSError(w, invalidGrantIDError(req.GrantID))

		return
	}

	if err := s.storage.RevokeGrant(r.Context(), req.KeyID, req.GrantID, deref(req.DryRun)); err != nil {
		handleKMSError(w, err)

		return
	}

	writeKMSResponse(w, &RevokeGrantResponse{})
}

// deref returns the value p points to, or the zero value for nil.
func deref[T any](p *T) T {
	var zero T
	if p == nil {
		return zero
	}

	return *p
}

// invalidGrantIDError is the refusal for a value that cannot name any grant.
func invalidGrantIDError(grantID string) error {
	return &ServiceError{Code: errInvalidGrantID, Message: "The specified GrantId is not valid: " + grantID + "."}
}

// invalidPrincipalARNError is the refusal for a principal that is not an AWS principal ARN.
func invalidPrincipalARNError(principal string) error {
	return &ServiceError{Code: errInvalidArn, Message: "ARN is not valid: " + principal}
}

// newGrantPage turns the optional paging members of a request into a page,
// applying the default page size.
func newGrantPage(limit *int32, marker *string) GrantPage {
	page := GrantPage{Limit: defaultGrantPageSize, Marker: deref(marker)}
	if limit != nil {
		page.Limit = int(*limit)
	}

	return page
}

// newGrantListing builds the response of a grant listing.
func newGrantListing(grants []*Grant, nextMarker string) *ListGrantsResponse {
	entries := make([]GrantListEntry, 0, len(grants))
	for _, g := range grants {
		entries = append(entries, g.listEntry())
	}

	return &ListGrantsResponse{
		Grants:     entries,
		NextMarker: nextMarker,
		Truncated:  nextMarker != "",
		GrantCount: len(entries),
	}
}

// validateStringMember writes a ValidationException and returns false when an
// optional string member violates its length or pattern constraint. A nil
// value is omitted and always valid.
func validateStringMember(w http.ResponseWriter, field string, value *string, maxLength int, pattern *regexp.Regexp) bool {
	if value == nil {
		return true
	}

	switch {
	case *value == "":
		writeKMSError(w, errValidation, "1 validation error detected: Value '' at '"+field+"' failed to satisfy constraint: Member must have length greater than or equal to 1", http.StatusBadRequest)
	case utf8.RuneCountInString(*value) > maxLength:
		writeConstraintError(w, field, *value, fmt.Sprintf("Member must have length less than or equal to %d", maxLength))
	case pattern != nil && !pattern.MatchString(*value):
		writeConstraintError(w, field, *value, "Member must satisfy regular expression pattern: "+pattern.String())
	default:
		return true
	}

	return false
}

// validateGrantPaging writes a ValidationException and returns false when Limit
// or Marker is out of range.
func validateGrantPaging(w http.ResponseWriter, limit *int32, marker *string) bool {
	return validatePaging(w, limit, marker, maxGrantPageSize)
}

// validatePaging writes a ValidationException and returns false when Limit,
// which may be at most maxLimit, or Marker is out of range.
func validatePaging(w http.ResponseWriter, limit *int32, marker *string, maxLimit int32) bool {
	if limit != nil && *limit < minGrantPageSize {
		writeConstraintError(w, "limit", fmt.Sprint(*limit), fmt.Sprintf("Member must have value greater than or equal to %d", minGrantPageSize))

		return false
	}

	if limit != nil && *limit > maxLimit {
		writeConstraintError(w, "limit", fmt.Sprint(*limit), fmt.Sprintf("Member must have value less than or equal to %d", maxLimit))

		return false
	}

	return validateStringMember(w, "marker", marker, maxMarkerLength, nil)
}

// validateGrantOperations writes a ValidationException and returns false unless
// operations is present and lists only GrantOperation values.
func validateGrantOperations(w http.ResponseWriter, operations []string) bool {
	if operations == nil {
		writeConstraintError(w, "operations", "", "Member must not be null")

		return false
	}

	for _, operation := range operations {
		if !isGrantOperation(operation) {
			writeConstraintError(w, "operations", "["+strings.Join(operations, ", ")+"]",
				"Member must satisfy constraint: [Member must satisfy enum value set: ["+strings.Join(grantOperationOrder, ", ")+"]]")

			return false
		}
	}

	return true
}

// validateGrantMembers checks the member constraints of a CreateGrant request.
func validateGrantMembers(w http.ResponseWriter, req *CreateGrantRequest) bool {
	if len(req.GrantTokens) > maxGrantTokens {
		writeConstraintError(w, "grantTokens", "["+strings.Join(req.GrantTokens, ", ")+"]", fmt.Sprintf("Member must have length less than or equal to %d", maxGrantTokens))

		return false
	}

	return validateGrantOperations(w, req.Operations) &&
		validateStringMember(w, "name", req.Name, maxGrantNameLength, grantNamePattern) &&
		validateStringMember(w, "granteePrincipal", req.GranteePrincipal, maxPrincipalLength, principalIDPattern) &&
		validateStringMember(w, "retiringPrincipal", req.RetiringPrincipal, maxPrincipalLength, principalIDPattern) &&
		validateStringMember(w, "granteeServicePrincipal", req.GranteeServicePrincipal, maxServicePrincipalLength, servicePrincipalPattern) &&
		validateStringMember(w, "retiringServicePrincipal", req.RetiringServicePrincipal, maxServicePrincipalLength, servicePrincipalPattern)
}

// validateGrantParties checks the rules that tie the grantee and retiring
// members of a CreateGrant request together.
func validateGrantParties(w http.ResponseWriter, req *CreateGrantRequest) bool {
	hasGrantee, hasServiceGrantee := req.GranteePrincipal != nil, req.GranteeServicePrincipal != nil

	switch {
	case hasGrantee == hasServiceGrantee:
		writeKMSError(w, errValidation, "You must specify either GranteePrincipal or GranteeServicePrincipal, but not both.", http.StatusBadRequest)
	case req.RetiringPrincipal != nil && req.RetiringServicePrincipal != nil:
		writeKMSError(w, errValidation, "You can specify either RetiringPrincipal or RetiringServicePrincipal, but not both.", http.StatusBadRequest)
	case hasServiceGrantee && (req.Constraints == nil || req.Constraints.SourceArn == ""):
		writeKMSError(w, errValidation, "When you specify a GranteeServicePrincipal, you must also specify a SourceArn grant constraint.", http.StatusBadRequest)
	case hasServiceGrantee && req.RetiringPrincipal == nil && req.RetiringServicePrincipal == nil:
		writeKMSError(w, errValidation, "When you specify a GranteeServicePrincipal, you must specify either a RetiringPrincipal or a RetiringServicePrincipal.", http.StatusBadRequest)
	default:
		return true
	}

	return false
}

// validateCreateGrantRequest checks a CreateGrant request before it touches
// storage, writing the error and returning false on the first violation.
func validateCreateGrantRequest(w http.ResponseWriter, req *CreateGrantRequest) bool {
	if !validateGrantMembers(w, req) || !validateGrantParties(w, req) {
		return false
	}

	for _, principal := range []*string{req.GranteePrincipal, req.RetiringPrincipal} {
		if principal != nil && !isPrincipalARN(*principal) {
			handleKMSError(w, invalidPrincipalARNError(*principal))

			return false
		}
	}

	return true
}

// validateListGrantsRequest checks a ListGrants request before it touches storage.
func validateListGrantsRequest(w http.ResponseWriter, req *ListGrantsRequest) bool {
	if !validateGrantPaging(w, req.Limit, req.Marker) ||
		!validateStringMember(w, "grantId", req.GrantID, maxGrantIDMemberLength, nil) ||
		!validateStringMember(w, "granteePrincipal", req.GranteePrincipal, maxPrincipalLength, principalIDPattern) ||
		!validateStringMember(w, "granteeServicePrincipal", req.GranteeServicePrincipal, maxServicePrincipalLength, servicePrincipalPattern) {
		return false
	}

	if req.GranteePrincipal != nil && req.GranteeServicePrincipal != nil {
		writeKMSError(w, errValidation, "You can specify either GranteePrincipal or GranteeServicePrincipal, but not both.", http.StatusBadRequest)

		return false
	}

	if req.GrantID != nil && !isGrantID(*req.GrantID) {
		handleKMSError(w, invalidGrantIDError(*req.GrantID))

		return false
	}

	return true
}

// validateListRetirableGrantsRequest checks a ListRetirableGrants request before
// it touches storage.
func validateListRetirableGrantsRequest(w http.ResponseWriter, req *ListRetirableGrantsRequest) bool {
	if !validateGrantPaging(w, req.Limit, req.Marker) ||
		!validateStringMember(w, "retiringPrincipal", req.RetiringPrincipal, maxPrincipalLength, principalIDPattern) ||
		!validateStringMember(w, "retiringServicePrincipal", req.RetiringServicePrincipal, maxServicePrincipalLength, servicePrincipalPattern) {
		return false
	}

	switch {
	case req.RetiringPrincipal == nil && req.RetiringServicePrincipal == nil:
		writeKMSError(w, errValidation, "You must specify either RetiringPrincipal or RetiringServicePrincipal.", http.StatusBadRequest)
	case req.RetiringPrincipal != nil && req.RetiringServicePrincipal != nil:
		writeKMSError(w, errValidation, "You can specify either RetiringPrincipal or RetiringServicePrincipal, but not both.", http.StatusBadRequest)
	case req.RetiringPrincipal != nil && !isPrincipalARN(*req.RetiringPrincipal):
		handleKMSError(w, invalidPrincipalARNError(*req.RetiringPrincipal))
	default:
		return true
	}

	return false
}

// validateRetireGrantRequest checks a RetireGrant request before it touches
// storage. The grant is identified by GrantToken, or by KeyId with GrantId.
func validateRetireGrantRequest(w http.ResponseWriter, req *RetireGrantRequest) bool {
	if !validateStringMember(w, "grantToken", req.GrantToken, maxGrantTokenLength, nil) ||
		!validateStringMember(w, "keyId", req.KeyID, maxKeyIDMemberLength, nil) ||
		!validateStringMember(w, "grantId", req.GrantID, maxGrantIDMemberLength, nil) {
		return false
	}

	if req.GrantToken == nil && (req.KeyID == nil || req.GrantID == nil) {
		writeKMSError(w, errValidation, "You must specify either GrantToken, or both GrantId and KeyId, to identify the grant to retire.", http.StatusBadRequest)

		return false
	}

	return true
}
