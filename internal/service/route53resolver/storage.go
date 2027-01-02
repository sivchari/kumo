package route53resolver

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/sivchari/kumo/internal/service"
	"github.com/sivchari/kumo/internal/storage"
)

const (
	errResourceNotFound = "ResourceNotFoundException"
	errResourceExists   = "ResourceExistsException"
	errResourceInUse    = "ResourceInUseException"
	errInvalidParameter = "InvalidParameterException"

	defaultRegion     = "us-east-1"
	statusDeleting    = "DELETING"
	statusOperational = "OPERATIONAL"
)

// Storage is the interface for Route 53 Resolver storage operations.
type Storage interface {
	// Resolver Endpoints
	CreateResolverEndpoint(ctx context.Context, req *CreateResolverEndpointRequest) (*ResolverEndpoint, error)
	GetResolverEndpoint(ctx context.Context, id string) (*ResolverEndpoint, error)
	DeleteResolverEndpoint(ctx context.Context, id string) (*ResolverEndpoint, error)
	UpdateResolverEndpoint(ctx context.Context, req *UpdateResolverEndpointRequest) (*ResolverEndpoint, error)
	ListResolverEndpoints(ctx context.Context, maxResults int, nextToken string, filters ...Filter) ([]*ResolverEndpoint, string, error)
	AssociateResolverEndpointIPAddress(ctx context.Context, endpointID string, address *IPAddressUpdate) (*ResolverEndpoint, error)
	DisassociateResolverEndpointIPAddress(ctx context.Context, endpointID string, address *IPAddressUpdate) (*ResolverEndpoint, error)

	// Resolver Rules
	CreateResolverRule(ctx context.Context, req *CreateResolverRuleRequest) (*ResolverRule, error)
	GetResolverRule(ctx context.Context, id string) (*ResolverRule, error)
	DeleteResolverRule(ctx context.Context, id string) (*ResolverRule, error)
	UpdateResolverRule(ctx context.Context, req *UpdateResolverRuleRequest) (*ResolverRule, error)
	ListResolverRules(ctx context.Context, maxResults int, nextToken string, filters ...Filter) ([]*ResolverRule, string, error)

	// Resolver Rule Associations
	AssociateResolverRule(ctx context.Context, req *AssociateResolverRuleRequest) (*ResolverRuleAssociation, error)
	DisassociateResolverRule(ctx context.Context, ruleID, vpcID string) (*ResolverRuleAssociation, error)
	ListResolverRuleAssociations(
		ctx context.Context, maxResults int, nextToken string, filters ...Filter,
	) ([]*ResolverRuleAssociation, string, error)
	GetResolverRuleAssociation(ctx context.Context, id string) (*ResolverRuleAssociation, error)

	// Tags
	ResourceTags(ctx context.Context, arn string) ([]Tag, error)
	TagResource(ctx context.Context, arn string, tags []Tag) error
	UntagResource(ctx context.Context, arn string, keys []string) error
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

// MemoryStorage implements in-memory storage for Route 53 Resolver.
type MemoryStorage struct {
	mu           sync.RWMutex                        `json:"-"`
	Endpoints    map[string]*ResolverEndpoint        `json:"endpoints"`
	Rules        map[string]*ResolverRule            `json:"rules"`
	Associations map[string]*ResolverRuleAssociation `json:"associations"`
	accountID    string
	region       string
	dataDir      string
}

// NewMemoryStorage creates a new in-memory storage.
func NewMemoryStorage(opts ...Option) *MemoryStorage {
	region := os.Getenv("AWS_DEFAULT_REGION")
	if region == "" {
		region = defaultRegion
	}

	s := &MemoryStorage{
		Endpoints:    make(map[string]*ResolverEndpoint),
		Rules:        make(map[string]*ResolverRule),
		Associations: make(map[string]*ResolverRuleAssociation),
		accountID:    service.AccountID(),
		region:       region,
	}
	for _, o := range opts {
		o(s)
	}

	if s.dataDir != "" {
		_ = storage.Load(s.dataDir, "route53resolver", s)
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

	if s.Endpoints == nil {
		s.Endpoints = make(map[string]*ResolverEndpoint)
	}

	if s.Rules == nil {
		s.Rules = make(map[string]*ResolverRule)
	}

	if s.Associations == nil {
		s.Associations = make(map[string]*ResolverRuleAssociation)
	}

	return nil
}

// saveLocked persists the current state to disk while the caller holds the lock.
func (s *MemoryStorage) saveLocked() {
	if s.dataDir == "" {
		return
	}

	storage.ScheduleSave(s.dataDir, "route53resolver", s.MarshalJSON)
}

// Close saves the storage state to disk if persistence is enabled.
func (s *MemoryStorage) Close() error {
	if s.dataDir == "" {
		return nil
	}

	if err := storage.Save(s.dataDir, "route53resolver", s); err != nil {
		return fmt.Errorf("failed to save: %w", err)
	}

	return nil
}

// attachedAddresses returns the addresses of a new endpoint, giving an IPv4
// address to each request that names none unless the endpoint is of type IPV6.
func attachedAddresses(requested []IPAddressRequest, endpointType, now string) []*IPAddressResponse {
	addresses := make([]*IPAddressResponse, 0, len(requested))

	for i, request := range requested {
		address := newAddress(request.SubnetID, request.IP, request.IPv6, now)

		if address.IP == "" && endpointType != endpointTypeIPv6 {
			address.IP = fmt.Sprintf("10.0.%d.%d", i, i+1)
		}

		addresses = append(addresses, address)
	}

	return addresses
}

// CreateResolverEndpoint creates a new resolver endpoint.
func (s *MemoryStorage) CreateResolverEndpoint(_ context.Context, req *CreateResolverEndpointRequest) (*ResolverEndpoint, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	for _, endpoint := range s.Endpoints {
		if endpoint.CreatorRequestID == req.CreatorRequestID {
			return nil, referenceUsed(req.CreatorRequestID)
		}
	}

	id := "rslvr-" + req.Direction[:2] + "-" + uuid.New().String()[:8]
	now := time.Now().UTC().Format(time.RFC3339)

	// Extract VPC ID from first subnet (simplified)
	vpcID := "vpc-" + uuid.New().String()[:8]

	ipAddresses := attachedAddresses(req.IPAddresses, req.ResolverEndpointType, now)

	endpoint := &ResolverEndpoint{
		ID:                    id,
		CreatorRequestID:      req.CreatorRequestID,
		ARN:                   fmt.Sprintf("arn:aws:route53resolver:%s:%s:resolver-endpoint/%s", s.region, s.accountID, id),
		Name:                  req.Name,
		SecurityGroupIDs:      slices.Clone(req.SecurityGroupIDs),
		Direction:             req.Direction,
		IPAddressCount:        len(ipAddresses),
		HostVPCID:             vpcID,
		Status:                statusOperational,
		CreationTime:          now,
		ModificationTime:      now,
		OutpostArn:            req.OutpostArn,
		PreferredInstanceType: req.PreferredInstanceType,
		ResolverEndpointType:  req.ResolverEndpointType,
		Protocols:             slices.Clone(req.Protocols),
		IPAddresses:           ipAddresses,
		Tags:                  slices.Clone(req.Tags),
	}

	if endpoint.ResolverEndpointType == "" {
		endpoint.ResolverEndpointType = endpointTypeIPv4
	}

	// Resolver chooses the IPv6 addresses a dual-stack or IPv6 request leaves out.
	if endpoint.ResolverEndpointType != endpointTypeIPv4 {
		endpoint.changeType(endpoint.ResolverEndpointType, nil)
	}

	if len(endpoint.Protocols) == 0 {
		endpoint.Protocols = []string{protocolDo53}
	}

	endpoint.apply(&req.EndpointSettings)

	s.Endpoints[id] = endpoint

	s.saveLocked()

	return endpoint.clone(), nil
}

// GetResolverEndpoint retrieves a resolver endpoint by ID.
func (s *MemoryStorage) GetResolverEndpoint(_ context.Context, id string) (*ResolverEndpoint, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	endpoint, exists := s.Endpoints[id]
	if !exists {
		return nil, &ResolverError{
			Code:    errResourceNotFound,
			Message: fmt.Sprintf("Resolver endpoint with ID '%s' does not exist", id),
		}
	}

	return endpoint.clone(), nil
}

// DeleteResolverEndpoint deletes a resolver endpoint.
func (s *MemoryStorage) DeleteResolverEndpoint(_ context.Context, id string) (*ResolverEndpoint, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	endpoint, exists := s.Endpoints[id]
	if !exists {
		return nil, &ResolverError{
			Code:    errResourceNotFound,
			Message: fmt.Sprintf("Resolver endpoint with ID '%s' does not exist", id),
		}
	}

	deleted := endpoint.clone()
	deleted.Status = statusDeleting

	delete(s.Endpoints, id)

	s.saveLocked()

	return deleted, nil
}

// ListResolverEndpoints lists resolver endpoints.
func (s *MemoryStorage) ListResolverEndpoints(
	_ context.Context, maxResults int, nextToken string, filters ...Filter,
) ([]*ResolverEndpoint, string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	endpoints := make([]*ResolverEndpoint, 0, len(s.Endpoints))
	for _, endpoint := range s.Endpoints {
		endpoints = append(endpoints, endpoint.clone())
	}

	return listPage(endpoints, endpointFilters, filters, func(e *ResolverEndpoint) string { return e.ID }, maxResults, nextToken)
}

// referenceUsed returns the error for a CreatorRequestId that already made a
// resource.
func referenceUsed(reference string) error {
	return &ResolverError{
		Code:    errResourceExists,
		Message: fmt.Sprintf("A resource with CreatorRequestId '%s' already exists", reference),
	}
}

// checkRuleLocked checks a new rule against the resources there are.
func (s *MemoryStorage) checkRuleLocked(req *CreateResolverRuleRequest) error {
	for _, rule := range s.Rules {
		if rule.CreatorRequestID == req.CreatorRequestID {
			return referenceUsed(req.CreatorRequestID)
		}
	}

	return s.checkOutboundLocked(req.ResolverEndpointID)
}

// checkOutboundLocked checks that the endpoint a rule names, if it names one,
// is an outbound one.
func (s *MemoryStorage) checkOutboundLocked(id string) error {
	if id == "" {
		return nil
	}

	endpoint, exists := s.Endpoints[id]
	if !exists {
		return &ResolverError{
			Code:    errResourceNotFound,
			Message: fmt.Sprintf("Resolver endpoint with ID '%s' does not exist", id),
		}
	}

	if endpoint.Direction != directionOutbound {
		return &ResolverError{Code: errInvalidRequest, Message: "A rule needs an outbound endpoint"}
	}

	return nil
}

// storedTargets returns the target addresses of a request as a rule keeps them.
func storedTargets(requested []TargetAddress) []*TargetAddress {
	targets := make([]*TargetAddress, 0, len(requested))
	for _, target := range requested {
		targets = append(targets, &target)
	}

	return targets
}

// UpdateResolverRule changes the settings of a rule that the request names.
func (s *MemoryStorage) UpdateResolverRule(_ context.Context, req *UpdateResolverRuleRequest) (*ResolverRule, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	rule, exists := s.Rules[req.ResolverRuleID]
	if !exists {
		return nil, &ResolverError{
			Code:    errResourceNotFound,
			Message: fmt.Sprintf("Resolver rule with ID '%s' does not exist", req.ResolverRuleID),
		}
	}

	config := req.Config
	if config.TargetIPs != nil && rule.RuleType != ruleTypeForward {
		return nil, &ResolverError{Code: errInvalidRequest, Message: "TargetIps is for rules of type FORWARD only"}
	}

	if err := s.checkOutboundLocked(config.ResolverEndpointID); err != nil {
		return nil, err
	}

	if config.Name != nil {
		rule.Name = *config.Name
	}

	if config.ResolverEndpointID != "" {
		rule.ResolverEndpointID = config.ResolverEndpointID
	}

	if config.TargetIPs != nil {
		rule.TargetIPs = storedTargets(config.TargetIPs)
	}

	rule.ModificationTime = time.Now().UTC().Format(time.RFC3339)

	s.saveLocked()

	return rule.clone(), nil
}

// CreateResolverRule creates a new resolver rule.
func (s *MemoryStorage) CreateResolverRule(_ context.Context, req *CreateResolverRuleRequest) (*ResolverRule, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.checkRuleLocked(req); err != nil {
		return nil, err
	}

	id := "rslvr-rr-" + uuid.New().String()[:8]
	now := time.Now().UTC().Format(time.RFC3339)

	rule := &ResolverRule{
		ID:                 id,
		CreatorRequestID:   req.CreatorRequestID,
		ARN:                fmt.Sprintf("arn:aws:route53resolver:%s:%s:resolver-rule/%s", s.region, s.accountID, id),
		DomainName:         req.DomainName,
		DelegationRecord:   req.DelegationRecord,
		Status:             "COMPLETE",
		RuleType:           req.RuleType,
		Name:               req.Name,
		TargetIPs:          storedTargets(req.TargetIPs),
		ResolverEndpointID: req.ResolverEndpointID,
		OwnerID:            s.accountID,
		ShareStatus:        "NOT_SHARED",
		CreationTime:       now,
		ModificationTime:   now,
		Tags:               slices.Clone(req.Tags),
	}

	s.Rules[id] = rule

	s.saveLocked()

	return rule.clone(), nil
}

// GetResolverRule retrieves a resolver rule by ID.
func (s *MemoryStorage) GetResolverRule(_ context.Context, id string) (*ResolverRule, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	rule, exists := s.Rules[id]
	if !exists {
		return nil, &ResolverError{
			Code:    errResourceNotFound,
			Message: fmt.Sprintf("Resolver rule with ID '%s' does not exist", id),
		}
	}

	return rule.clone(), nil
}

// DeleteResolverRule deletes a resolver rule.
func (s *MemoryStorage) DeleteResolverRule(_ context.Context, id string) (*ResolverRule, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	rule, exists := s.Rules[id]
	if !exists {
		return nil, &ResolverError{
			Code:    errResourceNotFound,
			Message: fmt.Sprintf("Resolver rule with ID '%s' does not exist", id),
		}
	}

	for _, assoc := range s.Associations {
		if assoc.ResolverRuleID == id {
			return nil, &ResolverError{
				Code:    errResourceInUse,
				Message: fmt.Sprintf("Resolver rule '%s' is still associated with VPCs", id),
			}
		}
	}

	deleted := rule.clone()
	deleted.Status = statusDeleting

	delete(s.Rules, id)

	s.saveLocked()

	return deleted, nil
}

// ListResolverRules lists resolver rules.
func (s *MemoryStorage) ListResolverRules(
	_ context.Context, maxResults int, nextToken string, filters ...Filter,
) ([]*ResolverRule, string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	rules := make([]*ResolverRule, 0, len(s.Rules))
	for _, rule := range s.Rules {
		rules = append(rules, rule.clone())
	}

	return listPage(rules, ruleFilters, filters, func(r *ResolverRule) string { return r.ID }, maxResults, nextToken)
}

// AssociateResolverRule associates a resolver rule with a VPC.
func (s *MemoryStorage) AssociateResolverRule(_ context.Context, req *AssociateResolverRuleRequest) (*ResolverRuleAssociation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, exists := s.Rules[req.ResolverRuleID]; !exists {
		return nil, &ResolverError{
			Code:    errResourceNotFound,
			Message: fmt.Sprintf("Resolver rule with ID '%s' does not exist", req.ResolverRuleID),
		}
	}

	for _, assoc := range s.Associations {
		if assoc.ResolverRuleID == req.ResolverRuleID && assoc.VPCID == req.VPCID {
			return nil, &ResolverError{
				Code:    errResourceExists,
				Message: fmt.Sprintf("Resolver rule '%s' is already associated with VPC '%s'", req.ResolverRuleID, req.VPCID),
			}
		}
	}

	id := "rslvr-rrassoc-" + uuid.New().String()[:8]

	assoc := &ResolverRuleAssociation{
		ID:             id,
		ResolverRuleID: req.ResolverRuleID,
		Name:           req.Name,
		VPCID:          req.VPCID,
		Status:         "COMPLETE",
	}

	s.Associations[id] = assoc

	s.saveLocked()

	return assoc.clone(), nil
}

// GetResolverRuleAssociation retrieves a resolver rule association by ID.
func (s *MemoryStorage) GetResolverRuleAssociation(_ context.Context, id string) (*ResolverRuleAssociation, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	assoc, exists := s.Associations[id]
	if !exists {
		return nil, &ResolverError{
			Code:    errResourceNotFound,
			Message: fmt.Sprintf("Resolver rule association with ID '%s' does not exist", id),
		}
	}

	return assoc.clone(), nil
}

// DisassociateResolverRule disassociates a resolver rule from a VPC.
func (s *MemoryStorage) DisassociateResolverRule(_ context.Context, ruleID, vpcID string) (*ResolverRuleAssociation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	for id, assoc := range s.Associations {
		if assoc.ResolverRuleID != ruleID || assoc.VPCID != vpcID {
			continue
		}

		deleted := assoc.clone()
		deleted.Status = statusDeleting

		delete(s.Associations, id)

		s.saveLocked()

		return deleted, nil
	}

	return nil, &ResolverError{
		Code:    errResourceNotFound,
		Message: fmt.Sprintf("Association between resolver rule '%s' and VPC '%s' does not exist", ruleID, vpcID),
	}
}

// ListResolverRuleAssociations lists resolver rule associations.
func (s *MemoryStorage) ListResolverRuleAssociations(
	_ context.Context, maxResults int, nextToken string, filters ...Filter,
) ([]*ResolverRuleAssociation, string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	associations := make([]*ResolverRuleAssociation, 0, len(s.Associations))
	for _, assoc := range s.Associations {
		associations = append(associations, assoc.clone())
	}

	id := func(a *ResolverRuleAssociation) string { return a.ID }

	return listPage(associations, associationFilters, filters, id, maxResults, nextToken)
}
