package route53resolver

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/google/uuid"

	"github.com/sivchari/kumo/internal/service"
)

const (
	errInternalServiceError = "InternalServiceErrorException"
	errInvalidAction        = "InvalidAction"
)

// CreateResolverEndpoint handles the CreateResolverEndpoint action.
func (s *Service) CreateResolverEndpoint(w http.ResponseWriter, r *http.Request) {
	var req CreateResolverEndpointRequest
	if err := service.ReadJSONRequest(r, &req); err != nil {
		writeResolverError(w, errInvalidParameter, "Failed to parse request body")

		return
	}

	if err := checkEndpointRequest(&req); err != nil {
		handleResolverError(w, err)

		return
	}

	endpoint, err := s.storage.CreateResolverEndpoint(r.Context(), &req)
	if err != nil {
		handleResolverError(w, err)

		return
	}

	writeJSONResponse(w, CreateResolverEndpointResponse{
		ResolverEndpoint: toResolverEndpointOutput(endpoint),
	})
}

// GetResolverEndpoint handles the GetResolverEndpoint action.
func (s *Service) GetResolverEndpoint(w http.ResponseWriter, r *http.Request) {
	var req GetResolverEndpointRequest
	if err := service.ReadJSONRequest(r, &req); err != nil {
		writeResolverError(w, errInvalidParameter, "Failed to parse request body")

		return
	}

	if req.ResolverEndpointID == "" {
		writeResolverError(w, errInvalidParameter, "ResolverEndpointId is required")

		return
	}

	endpoint, err := s.storage.GetResolverEndpoint(r.Context(), req.ResolverEndpointID)
	if err != nil {
		handleResolverError(w, err)

		return
	}

	writeJSONResponse(w, GetResolverEndpointResponse{
		ResolverEndpoint: toResolverEndpointOutput(endpoint),
	})
}

// DeleteResolverEndpoint handles the DeleteResolverEndpoint action.
func (s *Service) DeleteResolverEndpoint(w http.ResponseWriter, r *http.Request) {
	var req DeleteResolverEndpointRequest
	if err := service.ReadJSONRequest(r, &req); err != nil {
		writeResolverError(w, errInvalidParameter, "Failed to parse request body")

		return
	}

	if req.ResolverEndpointID == "" {
		writeResolverError(w, errInvalidParameter, "ResolverEndpointId is required")

		return
	}

	endpoint, err := s.storage.DeleteResolverEndpoint(r.Context(), req.ResolverEndpointID)
	if err != nil {
		handleResolverError(w, err)

		return
	}

	writeJSONResponse(w, DeleteResolverEndpointResponse{
		ResolverEndpoint: toResolverEndpointOutput(endpoint),
	})
}

// ListResolverEndpoints handles the ListResolverEndpoints action.
func (s *Service) ListResolverEndpoints(w http.ResponseWriter, r *http.Request) {
	var req ListResolverEndpointsRequest
	if err := service.ReadJSONRequest(r, &req); err != nil {
		writeResolverError(w, errInvalidParameter, "Failed to parse request body")

		return
	}

	limit, err := listLimit(req.MaxResults)
	if err != nil {
		handleResolverError(w, err)

		return
	}

	endpoints, nextToken, err := s.storage.ListResolverEndpoints(r.Context(), limit, req.NextToken, req.Filters...)
	if err != nil {
		handleResolverError(w, err)

		return
	}

	outputs := make([]*ResolverEndpointOutput, 0, len(endpoints))
	for _, e := range endpoints {
		outputs = append(outputs, toResolverEndpointOutput(e))
	}

	writeJSONResponse(w, ListResolverEndpointsResponse{
		ResolverEndpoints: outputs,
		MaxResults:        limit,
		NextToken:         nextToken,
	})
}

// CreateResolverRule handles the CreateResolverRule action.
func (s *Service) CreateResolverRule(w http.ResponseWriter, r *http.Request) {
	var req CreateResolverRuleRequest
	if err := service.ReadJSONRequest(r, &req); err != nil {
		writeResolverError(w, errInvalidParameter, "Failed to parse request body")

		return
	}

	if err := checkRuleRequest(&req); err != nil {
		handleResolverError(w, err)

		return
	}

	rule, err := s.storage.CreateResolverRule(r.Context(), &req)
	if err != nil {
		handleResolverError(w, err)

		return
	}

	writeJSONResponse(w, CreateResolverRuleResponse{
		ResolverRule: toResolverRuleOutput(rule),
	})
}

// GetResolverRule handles the GetResolverRule action.
func (s *Service) GetResolverRule(w http.ResponseWriter, r *http.Request) {
	var req GetResolverRuleRequest
	if err := service.ReadJSONRequest(r, &req); err != nil {
		writeResolverError(w, errInvalidParameter, "Failed to parse request body")

		return
	}

	if req.ResolverRuleID == "" {
		writeResolverError(w, errInvalidParameter, "ResolverRuleId is required")

		return
	}

	rule, err := s.storage.GetResolverRule(r.Context(), req.ResolverRuleID)
	if err != nil {
		handleResolverError(w, err)

		return
	}

	writeJSONResponse(w, GetResolverRuleResponse{
		ResolverRule: toResolverRuleOutput(rule),
	})
}

// DeleteResolverRule handles the DeleteResolverRule action.
func (s *Service) DeleteResolverRule(w http.ResponseWriter, r *http.Request) {
	var req DeleteResolverRuleRequest
	if err := service.ReadJSONRequest(r, &req); err != nil {
		writeResolverError(w, errInvalidParameter, "Failed to parse request body")

		return
	}

	if req.ResolverRuleID == "" {
		writeResolverError(w, errInvalidParameter, "ResolverRuleId is required")

		return
	}

	rule, err := s.storage.DeleteResolverRule(r.Context(), req.ResolverRuleID)
	if err != nil {
		handleResolverError(w, err)

		return
	}

	writeJSONResponse(w, DeleteResolverRuleResponse{
		ResolverRule: toResolverRuleOutput(rule),
	})
}

// ListResolverRules handles the ListResolverRules action.
func (s *Service) ListResolverRules(w http.ResponseWriter, r *http.Request) {
	var req ListResolverRulesRequest
	if err := service.ReadJSONRequest(r, &req); err != nil {
		writeResolverError(w, errInvalidParameter, "Failed to parse request body")

		return
	}

	limit, err := listLimit(req.MaxResults)
	if err != nil {
		handleResolverError(w, err)

		return
	}

	rules, nextToken, err := s.storage.ListResolverRules(r.Context(), limit, req.NextToken, req.Filters...)
	if err != nil {
		handleResolverError(w, err)

		return
	}

	outputs := make([]*ResolverRuleOutput, 0, len(rules))
	for _, rule := range rules {
		outputs = append(outputs, toResolverRuleOutput(rule))
	}

	writeJSONResponse(w, ListResolverRulesResponse{
		ResolverRules: outputs,
		MaxResults:    limit,
		NextToken:     nextToken,
	})
}

// AssociateResolverRule handles the AssociateResolverRule action.
func (s *Service) AssociateResolverRule(w http.ResponseWriter, r *http.Request) {
	var req AssociateResolverRuleRequest
	if err := service.ReadJSONRequest(r, &req); err != nil {
		writeResolverError(w, errInvalidParameter, "Failed to parse request body")

		return
	}

	if req.ResolverRuleID == "" {
		writeResolverError(w, errInvalidParameter, "ResolverRuleId is required")

		return
	}

	if req.VPCID == "" {
		writeResolverError(w, errInvalidParameter, "VPCId is required")

		return
	}

	assoc, err := s.storage.AssociateResolverRule(r.Context(), &req)
	if err != nil {
		handleResolverError(w, err)

		return
	}

	writeJSONResponse(w, AssociateResolverRuleResponse{
		ResolverRuleAssociation: toResolverRuleAssociationOutput(assoc),
	})
}

// DisassociateResolverRule handles the DisassociateResolverRule action.
func (s *Service) DisassociateResolverRule(w http.ResponseWriter, r *http.Request) {
	var req DisassociateResolverRuleRequest
	if err := service.ReadJSONRequest(r, &req); err != nil {
		writeResolverError(w, errInvalidParameter, "Failed to parse request body")

		return
	}

	if req.ResolverRuleID == "" {
		writeResolverError(w, errInvalidParameter, "ResolverRuleId is required")

		return
	}

	if req.VPCID == "" {
		writeResolverError(w, errInvalidParameter, "VPCId is required")

		return
	}

	assoc, err := s.storage.DisassociateResolverRule(r.Context(), req.ResolverRuleID, req.VPCID)
	if err != nil {
		handleResolverError(w, err)

		return
	}

	writeJSONResponse(w, DisassociateResolverRuleResponse{
		ResolverRuleAssociation: toResolverRuleAssociationOutput(assoc),
	})
}

// ListResolverRuleAssociations handles the ListResolverRuleAssociations action.
func (s *Service) ListResolverRuleAssociations(w http.ResponseWriter, r *http.Request) {
	var req ListResolverRuleAssociationsRequest
	if err := service.ReadJSONRequest(r, &req); err != nil {
		writeResolverError(w, errInvalidParameter, "Failed to parse request body")

		return
	}

	limit, err := listLimit(req.MaxResults)
	if err != nil {
		handleResolverError(w, err)

		return
	}

	associations, nextToken, err := s.storage.ListResolverRuleAssociations(r.Context(), limit, req.NextToken, req.Filters...)
	if err != nil {
		handleResolverError(w, err)

		return
	}

	outputs := make([]*ResolverRuleAssociationOutput, 0, len(associations))
	for _, assoc := range associations {
		outputs = append(outputs, toResolverRuleAssociationOutput(assoc))
	}

	writeJSONResponse(w, ListResolverRuleAssociationsResponse{
		ResolverRuleAssociations: outputs,
		MaxResults:               limit,
		NextToken:                nextToken,
	})
}

// GetResolverRuleAssociation handles the GetResolverRuleAssociation action.
func (s *Service) GetResolverRuleAssociation(w http.ResponseWriter, r *http.Request) {
	var req GetResolverRuleAssociationRequest
	if err := service.ReadJSONRequest(r, &req); err != nil {
		writeResolverError(w, errInvalidParameter, "Failed to parse request body")

		return
	}

	if req.ResolverRuleAssociationID == "" {
		writeResolverError(w, errInvalidParameter, "ResolverRuleAssociationId is required")

		return
	}

	assoc, err := s.storage.GetResolverRuleAssociation(r.Context(), req.ResolverRuleAssociationID)
	if err != nil {
		handleResolverError(w, err)

		return
	}

	writeJSONResponse(w, GetResolverRuleAssociationResponse{
		ResolverRuleAssociation: toResolverRuleAssociationOutput(assoc),
	})
}

// ListResolverEndpointIPAddresses handles the ListResolverEndpointIpAddresses
// action.
func (s *Service) ListResolverEndpointIPAddresses(w http.ResponseWriter, r *http.Request) {
	var req ListResolverEndpointIPAddressesRequest
	if err := service.ReadJSONRequest(r, &req); err != nil {
		writeResolverError(w, errInvalidParameter, "Failed to parse request body")

		return
	}

	if req.ResolverEndpointID == "" {
		writeResolverError(w, errInvalidParameter, "ResolverEndpointId is required")

		return
	}

	limit, err := listLimit(req.MaxResults)
	if err != nil {
		handleResolverError(w, err)

		return
	}

	endpoint, err := s.storage.GetResolverEndpoint(r.Context(), req.ResolverEndpointID)
	if err != nil {
		handleResolverError(w, err)

		return
	}

	id := func(a *IPAddressResponse) string { return a.IPAddressID }

	addresses, nextToken, err := pageItems(endpoint.IPAddresses, id, limit, req.NextToken)
	if err != nil {
		handleResolverError(w, err)

		return
	}

	writeJSONResponse(w, ListResolverEndpointIPAddressesResponse{
		IPAddresses: addresses,
		MaxResults:  limit,
		NextToken:   nextToken,
	})
}

// ListTagsForResource handles the ListTagsForResource action.
func (s *Service) ListTagsForResource(w http.ResponseWriter, r *http.Request) {
	var req ListTagsForResourceRequest
	if err := service.ReadJSONRequest(r, &req); err != nil {
		writeResolverError(w, errInvalidParameter, "Failed to parse request body")

		return
	}

	if req.ResourceARN == "" {
		writeResolverError(w, errInvalidParameter, "ResourceArn is required")

		return
	}

	limit, err := listLimit(req.MaxResults)
	if err != nil {
		handleResolverError(w, err)

		return
	}

	tags, err := s.storage.ResourceTags(r.Context(), req.ResourceARN)
	if err != nil {
		handleResolverError(w, err)

		return
	}

	tags, nextToken, err := pageItems(tags, func(t Tag) string { return t.Key }, limit, req.NextToken)
	if err != nil {
		handleResolverError(w, err)

		return
	}

	// A resource without tags answers an empty list.
	writeJSONResponse(w, ListTagsForResourceResponse{
		Tags:      append([]Tag{}, tags...),
		NextToken: nextToken,
	})
}

// TagResource handles the TagResource action.
func (s *Service) TagResource(w http.ResponseWriter, r *http.Request) {
	serveAction(w, r, checkTagRequest, func(ctx context.Context, req *TagResourceRequest) (any, error) {
		return TagResourceResponse{}, s.storage.TagResource(ctx, req.ResourceARN, req.Tags)
	})
}

// UntagResource handles the UntagResource action.
func (s *Service) UntagResource(w http.ResponseWriter, r *http.Request) {
	serveAction(w, r, checkUntagRequest, func(ctx context.Context, req *UntagResourceRequest) (any, error) {
		return UntagResourceResponse{}, s.storage.UntagResource(ctx, req.ResourceARN, req.TagKeys)
	})
}

// UpdateResolverRule handles the UpdateResolverRule action.
func (s *Service) UpdateResolverRule(w http.ResponseWriter, r *http.Request) {
	serveAction(w, r, checkRuleUpdate, func(ctx context.Context, req *UpdateResolverRuleRequest) (any, error) {
		rule, err := s.storage.UpdateResolverRule(ctx, req)
		if err != nil {
			return nil, fmt.Errorf("update-resolver-rule failed: %w", err)
		}

		return UpdateResolverRuleResponse{ResolverRule: toResolverRuleOutput(rule)}, nil
	})
}

// UpdateResolverEndpoint handles the UpdateResolverEndpoint action.
func (s *Service) UpdateResolverEndpoint(w http.ResponseWriter, r *http.Request) {
	serveAction(w, r, checkEndpointUpdateRequest, func(ctx context.Context, req *UpdateResolverEndpointRequest) (any, error) {
		endpoint, err := s.storage.UpdateResolverEndpoint(ctx, req)
		if err != nil {
			return nil, fmt.Errorf("update-resolver-endpoint failed: %w", err)
		}

		return UpdateResolverEndpointResponse{ResolverEndpoint: toResolverEndpointOutput(endpoint)}, nil
	})
}

// AssociateResolverEndpointIPAddress handles the
// AssociateResolverEndpointIpAddress action.
func (s *Service) AssociateResolverEndpointIPAddress(w http.ResponseWriter, r *http.Request) {
	serveAction(w, r, checkAssociateAddress,
		func(ctx context.Context, req *AssociateResolverEndpointIPAddressRequest) (any, error) {
			return endpointResponse(s.storage.AssociateResolverEndpointIPAddress(ctx, req.ResolverEndpointID, req.IPAddress))
		})
}

// DisassociateResolverEndpointIPAddress handles the
// DisassociateResolverEndpointIpAddress action.
func (s *Service) DisassociateResolverEndpointIPAddress(w http.ResponseWriter, r *http.Request) {
	serveAction(w, r, checkDisassociateAddress,
		func(ctx context.Context, req *DisassociateResolverEndpointIPAddressRequest) (any, error) {
			return endpointResponse(s.storage.DisassociateResolverEndpointIPAddress(ctx, req.ResolverEndpointID, req.IPAddress))
		})
}

// endpointResponse returns the response of an address operation.
func endpointResponse(endpoint *ResolverEndpoint, err error) (any, error) {
	if err != nil {
		return nil, err
	}

	return EndpointIPAddressResponse{ResolverEndpoint: toResolverEndpointOutput(endpoint)}, nil
}

// serveAction reads the request of an action, checks it and writes what do
// answers.
func serveAction[Req any](
	w http.ResponseWriter, r *http.Request, check func(*Req) error, do func(context.Context, *Req) (any, error),
) {
	var req Req
	if err := service.ReadJSONRequest(r, &req); err != nil {
		writeResolverError(w, errInvalidParameter, "Failed to parse request body")

		return
	}

	if err := check(&req); err != nil {
		handleResolverError(w, err)

		return
	}

	response, err := do(r.Context(), &req)
	if err != nil {
		handleResolverError(w, err)

		return
	}

	writeJSONResponse(w, response)
}

// actionHandlers maps each action name to its handler.
var actionHandlers = map[string]func(*Service, http.ResponseWriter, *http.Request){
	"CreateResolverEndpoint":          (*Service).CreateResolverEndpoint,
	"GetResolverEndpoint":             (*Service).GetResolverEndpoint,
	"DeleteResolverEndpoint":          (*Service).DeleteResolverEndpoint,
	"ListResolverEndpoints":           (*Service).ListResolverEndpoints,
	"ListResolverEndpointIpAddresses": (*Service).ListResolverEndpointIPAddresses,
	"CreateResolverRule":              (*Service).CreateResolverRule,
	"GetResolverRule":                 (*Service).GetResolverRule,
	"DeleteResolverRule":              (*Service).DeleteResolverRule,
	"ListResolverRules":               (*Service).ListResolverRules,
	"AssociateResolverRule":           (*Service).AssociateResolverRule,
	"GetResolverRuleAssociation":      (*Service).GetResolverRuleAssociation,
	"DisassociateResolverRule":        (*Service).DisassociateResolverRule,
	"ListResolverRuleAssociations":    (*Service).ListResolverRuleAssociations,
	"ListTagsForResource":             (*Service).ListTagsForResource,
	"TagResource":                     (*Service).TagResource,
	"UntagResource":                   (*Service).UntagResource,
	"UpdateResolverRule":              (*Service).UpdateResolverRule,
	"UpdateResolverEndpoint":          (*Service).UpdateResolverEndpoint,

	"AssociateResolverEndpointIpAddress":    (*Service).AssociateResolverEndpointIPAddress,
	"DisassociateResolverEndpointIpAddress": (*Service).DisassociateResolverEndpointIPAddress,
}

// DispatchAction routes the request to the appropriate handler based on X-Amz-Target header.
func (s *Service) DispatchAction(w http.ResponseWriter, r *http.Request) {
	action := strings.TrimPrefix(r.Header.Get("X-Amz-Target"), "Route53Resolver.")

	handle, ok := actionHandlers[action]
	if !ok {
		writeResolverError(w, errInvalidAction, "The action "+action+" is not valid")

		return
	}

	handle(s, w, r)
}

// toResolverEndpointOutput converts a ResolverEndpoint to ResolverEndpointOutput.
func toResolverEndpointOutput(e *ResolverEndpoint) *ResolverEndpointOutput {
	return &ResolverEndpointOutput{
		ID:                    e.ID,
		CreatorRequestID:      e.CreatorRequestID,
		ARN:                   e.ARN,
		Name:                  e.Name,
		SecurityGroupIDs:      e.SecurityGroupIDs,
		Direction:             e.Direction,
		IPAddressCount:        e.IPAddressCount,
		HostVPCID:             e.HostVPCID,
		Status:                e.Status,
		StatusMessage:         e.StatusMessage,
		CreationTime:          e.CreationTime,
		ModificationTime:      e.ModificationTime,
		OutpostArn:            e.OutpostArn,
		PreferredInstanceType: e.PreferredInstanceType,
		ResolverEndpointType:  e.ResolverEndpointType,
		Protocols:             e.Protocols,

		DNS64Enabled:                   e.DNS64Enabled,
		Ipv6InternetAccessEnabled:      e.Ipv6InternetAccessEnabled,
		RniEnhancedMetricsEnabled:      e.RniEnhancedMetricsEnabled,
		TargetNameServerMetricsEnabled: e.TargetNameServerMetricsEnabled,
	}
}

// toResolverRuleOutput converts a ResolverRule to ResolverRuleOutput.
func toResolverRuleOutput(r *ResolverRule) *ResolverRuleOutput {
	// The defaults are filled in here, so that targets stored without them
	// answer them too.
	targetIPs := make([]TargetAddress, 0, len(r.TargetIPs))

	for _, t := range r.TargetIPs {
		target := *t
		target.Port = cmp.Or(target.Port, defaultTargetPort)
		target.Protocol = cmp.Or(target.Protocol, protocolDo53)
		targetIPs = append(targetIPs, target)
	}

	return &ResolverRuleOutput{
		ID:                 r.ID,
		CreatorRequestID:   r.CreatorRequestID,
		ARN:                r.ARN,
		DomainName:         r.DomainName,
		DelegationRecord:   r.DelegationRecord,
		Status:             r.Status,
		StatusMessage:      r.StatusMessage,
		RuleType:           r.RuleType,
		Name:               r.Name,
		TargetIPs:          targetIPs,
		ResolverEndpointID: r.ResolverEndpointID,
		OwnerID:            r.OwnerID,
		ShareStatus:        r.ShareStatus,
		CreationTime:       r.CreationTime,
		ModificationTime:   r.ModificationTime,
	}
}

// toResolverRuleAssociationOutput converts a ResolverRuleAssociation to ResolverRuleAssociationOutput.
func toResolverRuleAssociationOutput(a *ResolverRuleAssociation) *ResolverRuleAssociationOutput {
	return &ResolverRuleAssociationOutput{
		ID:             a.ID,
		ResolverRuleID: a.ResolverRuleID,
		Name:           a.Name,
		VPCID:          a.VPCID,
		Status:         a.Status,
		StatusMessage:  a.StatusMessage,
	}
}

// handleResolverError handles errors and writes appropriate response. The API
// reference has every error of Resolver answer 400, a missing resource and an
// internal error included.
func handleResolverError(w http.ResponseWriter, err error) {
	var resolverErr *ResolverError
	if errors.As(err, &resolverErr) {
		writeResolverError(w, resolverErr.Code, resolverErr.Message)

		return
	}

	writeResolverError(w, errInternalServiceError, "Internal server error")
}

// writeJSONResponse writes a JSON response with HTTP 200 OK.
func writeJSONResponse(w http.ResponseWriter, v any) {
	service.WriteJSONResponse(w, service.ContentTypeAmzJSON11, v)
}

// writeResolverError writes a Route 53 Resolver error response in JSON format,
// with the one status Resolver errors have.
func writeResolverError(w http.ResponseWriter, code, message string) {
	w.Header().Set("Content-Type", "application/x-amz-json-1.1")
	w.Header().Set("x-amzn-RequestId", uuid.New().String())
	w.WriteHeader(http.StatusBadRequest)
	_ = json.NewEncoder(w).Encode(ErrorResponse{
		Type:    code,
		Message: message,
	})
}
