package elbv2

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/sivchari/kumo/internal/service"
	"github.com/sivchari/kumo/internal/storage"
)

const (
	defaultRegion = "us-east-1"
)

const (
	lbTypeApplication = "application"
	protocolHTTP      = "HTTP"
	protocolHTTPS     = "HTTPS"
)

// Error codes.
const (
	errLoadBalancerNotFound  = "LoadBalancerNotFound"
	errTargetGroupNotFound   = "TargetGroupNotFound"
	errListenerNotFound      = "ListenerNotFound"
	errRuleNotFound          = "RuleNotFound"
	errTooManyTags           = "TooManyTags"
	errResourceInUse         = "ResourceInUse"
	errOperationNotPermitted = "OperationNotPermitted"
	errPriorityInUse         = "PriorityInUse"
	errDuplicateListener     = "DuplicateListener"
)

// Stringly-typed boolean attribute values, as ELBv2's attribute maps
// (LoadBalancerAttributes/TargetGroupAttributes) represent every value as a
// string regardless of its underlying type.
const (
	attrValueTrue  = "true"
	attrValueFalse = "false"
)

// Storage defines the storage interface for ELB v2 service.
//
// The resources it returns are copies, so that reading them does not race with
// later updates.
type Storage interface {
	CreateLoadBalancer(ctx context.Context, req *CreateLoadBalancerRequest) (*LoadBalancer, error)
	DeleteLoadBalancer(ctx context.Context, loadBalancerArn string) error
	DescribeLoadBalancers(ctx context.Context, arns, names []string) ([]*LoadBalancer, error)

	CreateTargetGroup(ctx context.Context, req *CreateTargetGroupRequest) (*TargetGroup, error)
	DeleteTargetGroup(ctx context.Context, targetGroupArn string) error
	DescribeTargetGroups(ctx context.Context, arns, names []string, lbArn string) ([]*TargetGroup, error)

	RegisterTargets(ctx context.Context, targetGroupArn string, targets []Target) error
	DeregisterTargets(ctx context.Context, targetGroupArn string, targets []Target) error

	CreateListener(ctx context.Context, req *CreateListenerRequest) (*Listener, error)
	DeleteListener(ctx context.Context, listenerArn string) error

	CreateRule(ctx context.Context, listenerArn, priority string, conditions []RuleCondition, actions []Action) (*Rule, error)
	DescribeRules(ctx context.Context, listenerArn string, ruleArns []string) ([]Rule, error)
	ModifyRule(ctx context.Context, ruleArn string, conditions []RuleCondition, actions []Action) (*Rule, error)
	DeleteRule(ctx context.Context, ruleArn string) error
	SetRulePriorities(ctx context.Context, priorities map[string]string) ([]Rule, error)

	ModifyLoadBalancerAttributes(ctx context.Context, lbArn string, attrs map[string]string) (map[string]string, error)
	DescribeLoadBalancerAttributes(ctx context.Context, lbArn string) (map[string]string, error)
	ModifyTargetGroupAttributes(ctx context.Context, tgArn string, attrs map[string]string) (map[string]string, error)
	DescribeTargetGroupAttributes(ctx context.Context, tgArn string) (map[string]string, error)
	DescribeTags(ctx context.Context, arns []string) (map[string]map[string]string, error)
	AddTags(ctx context.Context, arns []string, tags map[string]string) error
	RemoveTags(ctx context.Context, arns, keys []string) error

	DescribeListeners(ctx context.Context, listenerArns []string, lbArn string) ([]*Listener, error)
	ModifyListener(ctx context.Context, listenerArn string, port int, protocol string, defaultActions []Action) (*Listener, error)
	ModifyListenerSecurity(ctx context.Context, listenerArn string, security ListenerSecurity) (*Listener, error)
	DescribeListenerAttributes(ctx context.Context, listenerArn string) (map[string]string, error)
	ModifyListenerAttributes(ctx context.Context, listenerArn string, attrs map[string]string) (map[string]string, error)
	DescribeTargetHealth(ctx context.Context, targetGroupArn string, targets []Target) ([]TargetDescription, error)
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

// MemoryStorage is an in-memory implementation of Storage.
type MemoryStorage struct {
	mu            sync.RWMutex             `json:"-"`
	LoadBalancers map[string]*LoadBalancer `json:"loadBalancers"` // keyed by ARN
	TargetGroups  map[string]*TargetGroup  `json:"targetGroups"`  // keyed by ARN
	Listeners     map[string]*Listener     `json:"listeners"`     // keyed by ARN
	Targets       map[string][]Target      `json:"targets"`       // keyed by targetGroupArn
	region        string
	dataDir       string
}

// NewMemoryStorage creates a new MemoryStorage.
func NewMemoryStorage(opts ...Option) *MemoryStorage {
	region := os.Getenv("AWS_DEFAULT_REGION")
	if region == "" {
		region = defaultRegion
	}

	s := &MemoryStorage{
		LoadBalancers: make(map[string]*LoadBalancer),
		TargetGroups:  make(map[string]*TargetGroup),
		Listeners:     make(map[string]*Listener),
		Targets:       make(map[string][]Target),
		region:        region,
	}
	for _, o := range opts {
		o(s)
	}

	if s.dataDir != "" {
		_ = storage.Load(s.dataDir, "elbv2", s)
	}

	return s
}

// MarshalJSON serializes the storage state to JSON.
func (m *MemoryStorage) MarshalJSON() ([]byte, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	type Alias MemoryStorage

	data, err := json.Marshal(&struct{ *Alias }{Alias: (*Alias)(m)})
	if err != nil {
		return nil, fmt.Errorf("failed to marshal: %w", err)
	}

	return data, nil
}

// UnmarshalJSON restores the storage state from JSON.
func (m *MemoryStorage) UnmarshalJSON(data []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	type Alias MemoryStorage

	aux := &struct{ *Alias }{Alias: (*Alias)(m)}

	if err := json.Unmarshal(data, aux); err != nil {
		return fmt.Errorf("failed to unmarshal: %w", err)
	}

	if m.LoadBalancers == nil {
		m.LoadBalancers = make(map[string]*LoadBalancer)
	}

	if m.TargetGroups == nil {
		m.TargetGroups = make(map[string]*TargetGroup)
	}

	if m.Listeners == nil {
		m.Listeners = make(map[string]*Listener)
	}

	if m.Targets == nil {
		m.Targets = make(map[string][]Target)
	}

	m.upgradeLocked()

	return nil
}

// upgradeLocked completes state that an earlier version saved.
func (m *MemoryStorage) upgradeLocked() {
	for _, group := range m.TargetGroups {
		group.completeSettings()
	}

	// Targets registered without a port were stored without one.
	for arn, targets := range m.Targets {
		if group, ok := m.TargetGroups[arn]; ok {
			m.Targets[arn] = withDefaultPort(targets, group.Port)
		}
	}
}

// saveLocked persists the current state to disk while the caller holds the lock.
func (m *MemoryStorage) saveLocked() {
	if m.dataDir == "" {
		return
	}

	storage.ScheduleSave(m.dataDir, "elbv2", m.MarshalJSON)
}

// Close saves the storage state to disk if persistence is enabled.
func (m *MemoryStorage) Close() error {
	if m.dataDir == "" {
		return nil
	}

	if err := storage.Save(m.dataDir, "elbv2", m); err != nil {
		return fmt.Errorf("failed to save: %w", err)
	}

	return nil
}

// loadBalancerDefaults holds default values for load balancer creation.
type loadBalancerDefaults struct {
	lbType        string
	scheme        string
	ipAddressType string
}

// getLoadBalancerDefaults returns default values for load balancer fields.
func getLoadBalancerDefaults(req *CreateLoadBalancerRequest) loadBalancerDefaults {
	defaults := loadBalancerDefaults{
		lbType:        req.Type,
		scheme:        req.Scheme,
		ipAddressType: req.IPAddressType,
	}

	if defaults.lbType == "" {
		defaults.lbType = lbTypeApplication
	}

	if defaults.scheme == "" {
		defaults.scheme = "internet-facing"
	}

	if defaults.ipAddressType == "" {
		defaults.ipAddressType = "ipv4"
	}

	return defaults
}

// CreateLoadBalancer creates a new load balancer.
func (m *MemoryStorage) CreateLoadBalancer(_ context.Context, req *CreateLoadBalancerRequest) (*LoadBalancer, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	defaults := getLoadBalancerDefaults(req)
	lb := m.buildLoadBalancer(req, defaults)

	// Creating again with the same settings returns what exists.
	for _, existing := range m.LoadBalancers {
		if existing.LoadBalancerName != req.Name {
			continue
		}

		if !sameLoadBalancer(existing, lb) {
			return nil, &Error{
				Code:    "DuplicateLoadBalancerName",
				Message: fmt.Sprintf("A load balancer with the name '%s' already exists", req.Name),
			}
		}

		return existing.clone(), nil
	}

	m.LoadBalancers[lb.LoadBalancerArn] = lb

	m.saveLocked()

	return lb.clone(), nil
}

// clone returns a copy that no later update changes.
func (lb *LoadBalancer) clone() *LoadBalancer {
	out := *lb
	out.AvailabilityZones = slices.Clone(lb.AvailabilityZones)
	out.SecurityGroups = slices.Clone(lb.SecurityGroups)
	out.Attributes = maps.Clone(lb.Attributes)
	out.Tags = maps.Clone(lb.Tags)

	return &out
}

// clone returns a copy that no later update changes.
func (tg *TargetGroup) clone() *TargetGroup {
	out := *tg
	out.LoadBalancerArns = slices.Clone(tg.LoadBalancerArns)
	out.Attributes = maps.Clone(tg.Attributes)
	out.Tags = maps.Clone(tg.Tags)

	return &out
}

// clone returns a copy that no later update changes. What an action holds
// behind a pointer is shared, because updates replace whole actions.
func (l *Listener) clone() *Listener {
	out := *l
	out.DefaultActions = slices.Clone(l.DefaultActions)
	out.Tags = maps.Clone(l.Tags)
	out.DefaultRuleTags = maps.Clone(l.DefaultRuleTags)
	out.Attributes = maps.Clone(l.Attributes)
	out.Rules = slices.Clone(l.Rules)

	for i := range out.Rules {
		out.Rules[i] = out.Rules[i].clone()
	}

	return &out
}

// clone returns a copy that no later update changes. What a condition or an
// action holds behind a pointer or slice is shared, because updates replace
// whole conditions and actions.
func (r *Rule) clone() Rule {
	out := *r
	out.Conditions = slices.Clone(r.Conditions)
	out.Actions = slices.Clone(r.Actions)
	out.Tags = maps.Clone(r.Tags)

	return out
}

// sameLoadBalancer reports whether two load balancers of one name have the
// settings a request can give.
func sameLoadBalancer(a, b *LoadBalancer) bool {
	subnets := func(lb *LoadBalancer) []string {
		out := make([]string, 0, len(lb.AvailabilityZones))
		for _, az := range lb.AvailabilityZones {
			out = append(out, fmt.Sprintf("%s %v %v", az.SubnetID, az.LoadBalancerAddr, az.SourceNatIpv6Prefixes))
		}

		return slices.Sorted(slices.Values(out))
	}

	return a.Type == b.Type && a.Scheme == b.Scheme && a.IPAddressType == b.IPAddressType &&
		slices.Equal(subnets(a), subnets(b)) &&
		slices.Equal(slices.Sorted(slices.Values(a.SecurityGroups)), slices.Sorted(slices.Values(b.SecurityGroups))) &&
		maps.Equal(a.Tags, b.Tags)
}

// sameTargetGroup reports whether two target groups have the settings a request
// can give.
func sameTargetGroup(a, b *TargetGroup) bool {
	if !maps.Equal(a.Tags, b.Tags) {
		return false
	}

	x, y := *a, *b
	for _, group := range []*TargetGroup{&x, &y} {
		group.TargetGroupArn, group.LoadBalancerArns, group.Attributes, group.Tags = "", nil, nil, nil
	}

	return reflect.DeepEqual(x, y)
}

// sameListener reports whether two listeners of one port do the same.
func sameListener(a, b *Listener) bool {
	return a.LoadBalancerArn == b.LoadBalancerArn && a.Protocol == b.Protocol && maps.Equal(a.Tags, b.Tags) &&
		reflect.DeepEqual(a.DefaultActions, b.DefaultActions) && reflect.DeepEqual(a.ListenerSecurity, b.ListenerSecurity)
}

// listenersOnPortLocked returns the listeners of the load balancer on port,
// except that of the ARN.
func (m *MemoryStorage) listenersOnPortLocked(lbArn string, port int, except string) []*Listener {
	var out []*Listener

	for arn, listener := range m.Listeners {
		if listener.LoadBalancerArn == lbArn && listener.Port == port && arn != except {
			out = append(out, listener)
		}
	}

	return out
}

func duplicateListener(port int) *Error {
	return &Error{Code: errDuplicateListener, Message: fmt.Sprintf("A listener already exists on port %d", port)}
}

// buildLoadBalancer constructs a LoadBalancer from request and defaults.
func (m *MemoryStorage) buildLoadBalancer(req *CreateLoadBalancerRequest, defaults loadBalancerDefaults) *LoadBalancer {
	lbID := uuid.New().String()[:17]
	arn := fmt.Sprintf("arn:aws:elasticloadbalancing:%s:%s:loadbalancer/%s/%s/%s",
		m.region, service.AccountID(), defaults.lbType[:3], req.Name, lbID)
	dnsName := fmt.Sprintf("%s-%s.%s.elb.amazonaws.com", req.Name, lbID[:8], m.region)

	azs := make([]AvailabilityZone, 0, len(req.Subnets))

	for i, subnet := range req.Subnets {
		zone := AvailabilityZone{
			ZoneName: fmt.Sprintf("%s%c", m.region, 'a'+byte(i%3)),
			SubnetID: subnet,
		}
		zone.applyMapping(req.SubnetMappings)
		azs = append(azs, zone)
	}

	return &LoadBalancer{
		LoadBalancerArn:       arn,
		DNSName:               dnsName,
		CanonicalHostedZoneID: "Z35SXDOTRQ7X7K",
		CreatedTime:           time.Now(),
		LoadBalancerName:      req.Name,
		Scheme:                defaults.scheme,
		VpcID:                 "vpc-" + uuid.New().String()[:8],
		State:                 LoadBalancerState{Code: "active"},
		Type:                  defaults.lbType,
		AvailabilityZones:     azs,
		SecurityGroups:        req.SecurityGroups,
		IPAddressType:         defaults.ipAddressType,
		Tags:                  cloneAttributes(req.Tags),
	}
}

// applyMapping gives the zone the addresses that the mapping of its subnet asks
// for.
func (z *AvailabilityZone) applyMapping(mappings []SubnetMapping) {
	for i := range mappings {
		if mappings[i].SubnetID != z.SubnetID {
			continue
		}

		if mappings[i].Address != (LoadBalancerAddress{}) {
			z.LoadBalancerAddr = []LoadBalancerAddress{mappings[i].Address}
		}

		if prefix := mappings[i].SourceNatIpv6Prefix; prefix != "" {
			z.SourceNatIpv6Prefixes = []string{prefix}
		}
	}
}

// DeleteLoadBalancer deletes a load balancer.
func (m *MemoryStorage) DeleteLoadBalancer(_ context.Context, loadBalancerArn string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	// A load balancer that does not exist is already deleted.
	lb, ok := m.LoadBalancers[loadBalancerArn]
	if !ok {
		return nil
	}

	if lb.Attributes["deletion_protection.enabled"] == attrValueTrue {
		return &Error{
			Code:    errOperationNotPermitted,
			Message: fmt.Sprintf("Load balancer '%s' cannot be deleted because deletion protection is enabled", loadBalancerArn),
		}
	}

	for arn, listener := range m.Listeners {
		if listener.LoadBalancerArn == loadBalancerArn {
			delete(m.Listeners, arn)
		}
	}

	delete(m.LoadBalancers, loadBalancerArn)

	m.saveLocked()

	return nil
}

// DescribeLoadBalancers describes load balancers.
func (m *MemoryStorage) DescribeLoadBalancers(_ context.Context, arns, names []string) ([]*LoadBalancer, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	result := make([]*LoadBalancer, 0)

	if len(arns) == 0 && len(names) == 0 {
		for _, lb := range m.LoadBalancers {
			result = append(result, lb.clone())
		}

		return result, nil
	}

	arnSet := make(map[string]bool)
	for _, arn := range arns {
		arnSet[arn] = true
	}

	nameSet := make(map[string]bool)
	for _, name := range names {
		nameSet[name] = true
	}

	for _, lb := range m.LoadBalancers {
		if len(arns) > 0 && arnSet[lb.LoadBalancerArn] {
			result = append(result, lb.clone())

			continue
		}

		if len(names) > 0 && nameSet[lb.LoadBalancerName] {
			result = append(result, lb.clone())
		}
	}

	return result, nil
}

// targetGroupDefaults holds default values for target group creation.
type targetGroupDefaults struct {
	targetType          string
	healthCheckPort     string
	healthCheckProtocol string
	healthCheckPath     string
	healthCheckInterval int
	healthCheckTimeout  int
	healthyThreshold    int
	unhealthyThreshold  int
}

// getTargetGroupDefaults returns default values for target group fields.
func getTargetGroupDefaults(req *CreateTargetGroupRequest) targetGroupDefaults {
	defaults := targetGroupDefaults{
		targetType:          req.TargetType,
		healthCheckPort:     req.HealthCheckPort,
		healthCheckProtocol: req.HealthCheckProtocol,
		healthCheckPath:     req.HealthCheckPath,
		healthCheckInterval: req.HealthCheckIntervalSeconds,
		healthCheckTimeout:  req.HealthCheckTimeoutSeconds,
		healthyThreshold:    req.HealthyThresholdCount,
		unhealthyThreshold:  req.UnhealthyThresholdCount,
	}

	if defaults.targetType == "" {
		defaults.targetType = "instance"
	}

	if defaults.healthCheckPort == "" {
		defaults.healthCheckPort = "traffic-port"
	}

	if defaults.healthCheckProtocol == "" {
		defaults.healthCheckProtocol = req.Protocol
		if defaults.healthCheckProtocol == "" {
			defaults.healthCheckProtocol = protocolHTTP
		}
	}

	if defaults.healthCheckPath == "" && (defaults.healthCheckProtocol == protocolHTTP || defaults.healthCheckProtocol == protocolHTTPS) {
		defaults.healthCheckPath = "/"
		if req.ProtocolVersion == protocolVersionGRPC {
			defaults.healthCheckPath = "/AWS.ALB/healthcheck"
		}
	}

	if defaults.healthCheckInterval == 0 {
		defaults.healthCheckInterval = 30
	}

	if defaults.healthCheckTimeout == 0 {
		defaults.healthCheckTimeout = 5
	}

	if defaults.healthyThreshold == 0 {
		defaults.healthyThreshold = 5
	}

	if defaults.unhealthyThreshold == 0 {
		defaults.unhealthyThreshold = 2
	}

	return defaults
}

// CreateTargetGroup creates a new target group.
func (m *MemoryStorage) CreateTargetGroup(_ context.Context, req *CreateTargetGroupRequest) (*TargetGroup, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	defaults := getTargetGroupDefaults(req)
	tg := m.buildTargetGroup(req, &defaults)

	// Creating again with the same settings returns what exists.
	for _, existing := range m.TargetGroups {
		if existing.TargetGroupName != req.Name {
			continue
		}

		if !sameTargetGroup(existing, tg) {
			return nil, &Error{
				Code:    "DuplicateTargetGroupName",
				Message: fmt.Sprintf("A target group with the name '%s' already exists", req.Name),
			}
		}

		return describedTargetGroup(existing, m.loadBalancersByTargetGroupLocked()), nil
	}

	m.TargetGroups[tg.TargetGroupArn] = tg
	m.Targets[tg.TargetGroupArn] = []Target{}

	m.saveLocked()

	return tg.clone(), nil
}

// buildTargetGroup constructs a TargetGroup from request and defaults.
func (m *MemoryStorage) buildTargetGroup(req *CreateTargetGroupRequest, defaults *targetGroupDefaults) *TargetGroup {
	tgID := uuid.New().String()[:17]
	arn := fmt.Sprintf("arn:aws:elasticloadbalancing:%s:%s:targetgroup/%s/%s",
		m.region, service.AccountID(), req.Name, tgID)

	group := &TargetGroup{
		TargetGroupArn:             arn,
		TargetGroupName:            req.Name,
		Protocol:                   req.Protocol,
		Port:                       req.Port,
		VpcID:                      req.VpcID,
		HealthCheckEnabled:         healthCheckEnabled(req, defaults.targetType),
		HealthCheckIntervalSeconds: defaults.healthCheckInterval,
		HealthCheckPath:            defaults.healthCheckPath,
		HealthCheckPort:            defaults.healthCheckPort,
		HealthCheckProtocol:        defaults.healthCheckProtocol,
		HealthCheckTimeoutSeconds:  defaults.healthCheckTimeout,
		HealthyThresholdCount:      defaults.healthyThreshold,
		UnhealthyThresholdCount:    defaults.unhealthyThreshold,
		TargetType:                 defaults.targetType,
		ProtocolVersion:            req.ProtocolVersion,
		IPAddressType:              req.IPAddressType,
		LoadBalancerArns:           []string{},
		Tags:                       cloneAttributes(req.Tags),
	}
	group.completeSettings()
	group.applyMatcher(req.Matcher)

	return group
}

const (
	protocolVersionHTTP1 = "HTTP1"
	protocolVersionGRPC  = "GRPC"
	targetTypeLambda     = "lambda"
)

// completeSettings gives the group the protocol version and address type it
// lacks, where its protocol and target type have one.
func (tg *TargetGroup) completeSettings() {
	if tg.TargetType == targetTypeLambda {
		return
	}

	tg.IPAddressType = cmp.Or(tg.IPAddressType, "ipv4")

	if tg.Protocol == protocolHTTP || tg.Protocol == protocolHTTPS {
		tg.ProtocolVersion = cmp.Or(tg.ProtocolVersion, protocolVersionHTTP1)
	}
}

// applyMatcher sets the success codes that given asks for, and the defaults of
// an HTTP, HTTPS or GRPC group.
func (tg *TargetGroup) applyMatcher(given *Matcher) {
	var wanted Matcher
	if given != nil {
		wanted = *given
	}

	switch {
	case tg.ProtocolVersion == protocolVersionGRPC:
		tg.GrpcCode = cmp.Or(wanted.GrpcCode, "12")
	case tg.Protocol == protocolHTTP || tg.Protocol == protocolHTTPS:
		tg.Matcher = cmp.Or(wanted.HTTPCode, "200")
	default:
		tg.Matcher = wanted.HTTPCode
	}
}

// healthCheckEnabled applies the AWS defaults: lambda target groups start
// with health checks disabled, every other target type always has them on.
func healthCheckEnabled(req *CreateTargetGroupRequest, targetType string) bool {
	if targetType == "lambda" {
		return req.HealthCheckEnabled
	}

	return true
}

// DeleteTargetGroup deletes a target group.
func (m *MemoryStorage) DeleteTargetGroup(_ context.Context, targetGroupArn string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	// Deleting a target group that does not exist succeeds.
	if _, used := m.loadBalancersByTargetGroupLocked()[targetGroupArn]; used {
		return &Error{
			Code:    errResourceInUse,
			Message: fmt.Sprintf("Target group '%s' is currently in use by a listener or a rule", targetGroupArn),
		}
	}

	delete(m.TargetGroups, targetGroupArn)
	delete(m.Targets, targetGroupArn)

	m.saveLocked()

	return nil
}

// loadBalancersByTargetGroupLocked returns, for each target group that a
// default action or a rule forwards to, the load balancers of those listeners.
// The caller must hold the lock.
func (m *MemoryStorage) loadBalancersByTargetGroupLocked() map[string][]string {
	users := make(map[string][]string)

	for _, listener := range m.Listeners {
		for _, arn := range listener.targetGroupArns() {
			users[arn] = append(users[arn], listener.LoadBalancerArn)
		}
	}

	for arn, loadBalancers := range users {
		slices.Sort(loadBalancers)
		users[arn] = slices.Compact(loadBalancers)
	}

	return users
}

// targetGroupArns returns the target groups that the default actions and the
// rules of the listener forward to, weighted ones included.
func (l *Listener) targetGroupArns() []string {
	actions := slices.Clone(l.DefaultActions)
	for i := range l.Rules {
		actions = append(actions, l.Rules[i].Actions...)
	}

	return forwardedTargetGroupArns(actions)
}

// forwardedTargetGroupArns returns the target groups the actions forward to,
// weighted ones included.
func forwardedTargetGroupArns(actions []Action) []string {
	var arns []string

	for _, action := range actions {
		if action.TargetGroupArn != "" {
			arns = append(arns, action.TargetGroupArn)
		}

		if action.ForwardConfig == nil {
			continue
		}

		for _, tuple := range action.ForwardConfig.TargetGroups {
			arns = append(arns, tuple.TargetGroupArn)
		}
	}

	return arns
}

// checkTargetGroupsLocked fails if an action forwards to a target group that
// does not exist. The caller must hold the lock.
func (m *MemoryStorage) checkTargetGroupsLocked(actions []Action) error {
	for _, arn := range forwardedTargetGroupArns(actions) {
		// A weighted tuple that names no group is not an unknown group.
		if arn == "" {
			continue
		}

		if _, ok := m.TargetGroups[arn]; !ok {
			return &Error{Code: errTargetGroupNotFound, Message: fmt.Sprintf("Target group '%s' not found", arn)}
		}
	}

	return nil
}

// describedTargetGroup returns a copy of tg that names the load balancers
// using it, out of users.
func describedTargetGroup(tg *TargetGroup, users map[string][]string) *TargetGroup {
	out := tg.clone()
	out.LoadBalancerArns = append([]string{}, users[tg.TargetGroupArn]...)

	return out
}

// DescribeTargetGroups describes target groups.
func (m *MemoryStorage) DescribeTargetGroups(_ context.Context, arns, names []string, lbArn string) ([]*TargetGroup, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	result := make([]*TargetGroup, 0)
	users := m.loadBalancersByTargetGroupLocked()

	if len(arns) == 0 && len(names) == 0 && lbArn == "" {
		for _, tg := range m.TargetGroups {
			result = append(result, describedTargetGroup(tg, users))
		}

		return result, nil
	}

	arnSet := make(map[string]bool)
	for _, arn := range arns {
		arnSet[arn] = true
	}

	nameSet := make(map[string]bool)
	for _, name := range names {
		nameSet[name] = true
	}

	for _, tg := range m.TargetGroups {
		if len(arns) > 0 && arnSet[tg.TargetGroupArn] {
			result = append(result, describedTargetGroup(tg, users))

			continue
		}

		if len(names) > 0 && nameSet[tg.TargetGroupName] {
			result = append(result, describedTargetGroup(tg, users))

			continue
		}

		if lbArn != "" && slices.Contains(users[tg.TargetGroupArn], lbArn) {
			result = append(result, describedTargetGroup(tg, users))
		}
	}

	return result, nil
}

// RegisterTargets registers targets with a target group. A target is an ID and
// a port, which is that of the group when the request names none.
func (m *MemoryStorage) RegisterTargets(_ context.Context, targetGroupArn string, targets []Target) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	group, ok := m.TargetGroups[targetGroupArn]
	if !ok {
		return &Error{
			Code:    errTargetGroupNotFound,
			Message: fmt.Sprintf("Target group '%s' not found", targetGroupArn),
		}
	}

	registered := m.Targets[targetGroupArn]

	for _, t := range withDefaultPort(targets, group.Port) {
		if !containsTarget(registered, t) {
			registered = append(registered, t)
		}
	}

	m.Targets[targetGroupArn] = registered

	m.saveLocked()

	return nil
}

// DeregisterTargets deregisters targets from a target group, each identified as
// in RegisterTargets.
func (m *MemoryStorage) DeregisterTargets(_ context.Context, targetGroupArn string, targets []Target) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	group, ok := m.TargetGroups[targetGroupArn]
	if !ok {
		return &Error{
			Code:    errTargetGroupNotFound,
			Message: fmt.Sprintf("Target group '%s' not found", targetGroupArn),
		}
	}

	gone := withDefaultPort(targets, group.Port)
	m.Targets[targetGroupArn] = slices.DeleteFunc(slices.Clone(m.Targets[targetGroupArn]), func(t Target) bool {
		return containsTarget(gone, t)
	})

	m.saveLocked()

	return nil
}

// withDefaultPort returns targets with port given to those that name none.
func withDefaultPort(targets []Target, port int) []Target {
	out := slices.Clone(targets)
	for i := range out {
		out[i].Port = cmp.Or(out[i].Port, port)
	}

	return out
}

func containsTarget(targets []Target, want Target) bool {
	return slices.ContainsFunc(targets, func(t Target) bool { return t.ID == want.ID && t.Port == want.Port })
}

// CreateListener creates a new listener.
func (m *MemoryStorage) CreateListener(_ context.Context, req *CreateListenerRequest) (*Listener, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	lb, ok := m.LoadBalancers[req.LoadBalancerArn]
	if !ok {
		return nil, &Error{
			Code:    errLoadBalancerNotFound,
			Message: fmt.Sprintf("Load balancer '%s' not found", req.LoadBalancerArn),
		}
	}

	if err := m.checkTargetGroupsLocked(req.DefaultActions); err != nil {
		return nil, err
	}

	listenerID := uuid.New().String()[:17]

	lbIDStart := len(req.LoadBalancerArn) - 17
	lbID := req.LoadBalancerArn[lbIDStart:]

	lbType := lb.Type[:3]

	arn := fmt.Sprintf("arn:aws:elasticloadbalancing:%s:%s:listener/%s/%s/%s/%s",
		m.region, service.AccountID(), lbType, lb.LoadBalancerName, lbID, listenerID)

	listener := &Listener{
		ListenerArn:      arn,
		LoadBalancerArn:  req.LoadBalancerArn,
		Port:             req.Port,
		Protocol:         req.Protocol,
		DefaultActions:   req.DefaultActions,
		Tags:             cloneAttributes(req.Tags),
		ListenerSecurity: req.ListenerSecurity,
	}
	listener.completeSecurity()

	// Creating again with the same settings returns what exists.
	if others := m.listenersOnPortLocked(req.LoadBalancerArn, req.Port, ""); len(others) > 0 {
		for _, existing := range others {
			if sameListener(existing, listener) {
				return existing.clone(), nil
			}
		}

		return nil, duplicateListener(req.Port)
	}

	m.Listeners[arn] = listener

	m.saveLocked()

	return listener.clone(), nil
}

// DeleteListener deletes a listener.
func (m *MemoryStorage) DeleteListener(_ context.Context, listenerArn string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if _, ok := m.Listeners[listenerArn]; !ok {
		return &Error{
			Code:    errListenerNotFound,
			Message: fmt.Sprintf("Listener '%s' not found", listenerArn),
		}
	}

	delete(m.Listeners, listenerArn)

	m.saveLocked()

	return nil
}

// CreateRule attaches a new rule to a listener.
func (m *MemoryStorage) CreateRule(_ context.Context, listenerArn, priority string, conditions []RuleCondition, actions []Action) (*Rule, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	listener, ok := m.Listeners[listenerArn]
	if !ok {
		return nil, &Error{Code: errListenerNotFound, Message: "Listener '" + listenerArn + "' not found"}
	}

	if err := m.checkTargetGroupsLocked(actions); err != nil {
		return nil, err
	}

	priority, err := parsePriority(priority)
	if err != nil {
		return nil, err
	}

	if slices.ContainsFunc(listener.Rules, func(r Rule) bool { return r.Priority == priority }) {
		return nil, priorityInUse(priority)
	}

	// AWS rule ARNs replace ":listener/" with ":listener-rule/" and append
	// a unique rule id; reproducing that format keeps the AWS provider's
	// ARN parser from mis-routing the parent listener ARN.
	rule := Rule{
		RuleArn:    ruleArnFromListenerArn(listenerArn) + "/" + newRuleID(),
		Priority:   priority,
		Conditions: append([]RuleCondition(nil), conditions...),
		Actions:    append([]Action(nil), actions...),
		IsDefault:  false,
	}
	listener.Rules = append(listener.Rules, rule)

	m.saveLocked()

	created := rule.clone()

	return &created, nil
}

// DescribeRules returns rules for a listener (or specific rule ARNs across
// all listeners).
func (m *MemoryStorage) DescribeRules(_ context.Context, listenerArn string, ruleArns []string) ([]Rule, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	out := make([]Rule, 0)

	if listenerArn != "" {
		listener, ok := m.Listeners[listenerArn]
		if !ok {
			return nil, &Error{Code: errListenerNotFound, Message: "Listener '" + listenerArn + "' not found"}
		}

		out = append(out, defaultRuleFor(listener))
		out = append(out, listener.clone().Rules...)

		return out, nil
	}

	if len(ruleArns) == 0 {
		return out, nil
	}

	for _, listener := range m.Listeners {
		for _, rule := range append([]Rule{defaultRuleFor(listener)}, listener.Rules...) {
			if slices.Contains(ruleArns, rule.RuleArn) {
				out = append(out, rule.clone())
			}
		}
	}

	return out, nil
}

// defaultRuleFor synthesizes the implicit default rule that AWS surfaces
// alongside explicitly-created rules.
func defaultRuleFor(listener *Listener) Rule {
	return Rule{
		RuleArn:   defaultRuleArn(listener),
		Priority:  "default",
		Actions:   append([]Action(nil), listener.DefaultActions...),
		IsDefault: true,
		Tags:      maps.Clone(listener.DefaultRuleTags),
	}
}

func defaultRuleArn(listener *Listener) string {
	return ruleArnFromListenerArn(listener.ListenerArn) + "/default"
}

// changeableRuleLocked returns the rule of ruleArn and its listener. The default
// rule follows its listener and cannot be changed as a rule. The caller must
// hold the lock, and the rule is good until the rules of the listener change.
func (m *MemoryStorage) changeableRuleLocked(ruleArn string) (*Listener, *Rule, error) {
	for _, listener := range m.Listeners {
		if ruleArn == defaultRuleArn(listener) {
			return nil, nil, &Error{
				Code:    errOperationNotPermitted,
				Message: "The default rule cannot be changed; modify the listener instead",
			}
		}

		for i := range listener.Rules {
			if listener.Rules[i].RuleArn == ruleArn {
				return listener, &listener.Rules[i], nil
			}
		}
	}

	return nil, nil, &Error{Code: errRuleNotFound, Message: "Rule '" + ruleArn + "' not found"}
}

const maxRulePriority = 50000

// parsePriority returns priority in its canonical form.
func parsePriority(priority string) (string, error) {
	n, err := strconv.Atoi(priority)
	if err != nil || n < 1 || n > maxRulePriority {
		return "", &Error{
			Code:    errValidation,
			Message: fmt.Sprintf("Priority '%s' must be an integer from 1 to %d", priority, maxRulePriority),
		}
	}

	return strconv.Itoa(n), nil
}

func priorityInUse(priority string) *Error {
	return &Error{Code: errPriorityInUse, Message: "Priority '" + priority + "' is currently in use"}
}

// ModifyRule replaces the conditions and/or actions on a rule. nil slices
// leave the corresponding field as-is, matching AWS one-field-per-call
// semantics.
func (m *MemoryStorage) ModifyRule(_ context.Context, ruleArn string, conditions []RuleCondition, actions []Action) (*Rule, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	_, rule, err := m.changeableRuleLocked(ruleArn)
	if err != nil {
		return nil, err
	}

	if err := m.checkTargetGroupsLocked(actions); err != nil {
		return nil, err
	}

	if conditions != nil {
		rule.Conditions = append([]RuleCondition(nil), conditions...)
	}

	if actions != nil {
		rule.Actions = append([]Action(nil), actions...)
	}

	m.saveLocked()

	modified := rule.clone()

	return &modified, nil
}

// DeleteRule removes a rule by ARN.
func (m *MemoryStorage) DeleteRule(_ context.Context, ruleArn string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	listener, _, err := m.changeableRuleLocked(ruleArn)
	if err != nil {
		return err
	}

	listener.Rules = slices.DeleteFunc(listener.Rules, func(r Rule) bool { return r.RuleArn == ruleArn })

	m.saveLocked()

	return nil
}

// SetRulePriorities changes the priorities of one or more rules, all or none of
// them. The rules may swap priorities among themselves.
func (m *MemoryStorage) SetRulePriorities(_ context.Context, priorities map[string]string) ([]Rule, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	// In ARN order, so that a request with two faults always reports the same.
	arns := slices.Sorted(maps.Keys(priorities))
	listeners := make([]*Listener, len(arns))
	rules := make([]*Rule, len(arns))
	changed := make(map[*Rule]string, len(arns))

	for i, arn := range arns {
		listener, rule, err := m.changeableRuleLocked(arn)
		if err != nil {
			return nil, err
		}

		priority, err := parsePriority(priorities[arn])
		if err != nil {
			return nil, err
		}

		listeners[i], rules[i], changed[rule] = listener, rule, priority
	}

	for i, rule := range rules {
		for j := range listeners[i].Rules {
			other := &listeners[i].Rules[j]
			if other != rule && cmp.Or(changed[other], other.Priority) == changed[rule] {
				return nil, priorityInUse(changed[rule])
			}
		}
	}

	updated := make([]Rule, 0, len(rules))

	for _, rule := range rules {
		rule.Priority = changed[rule]
		updated = append(updated, rule.clone())
	}

	slices.SortFunc(updated, func(a, b Rule) int { return cmp.Compare(ruleKey(&a), ruleKey(&b)) })
	m.saveLocked()

	return updated, nil
}

func newRuleID() string {
	return strings.ReplaceAll(uuid.NewString(), "-", "")[:16]
}

// defaultLoadBalancerAttributes returns the AWS-default attribute set
// surfaced on a freshly-created load balancer.
func defaultLoadBalancerAttributes() map[string]string {
	return map[string]string{
		"access_logs.s3.enabled":                          attrValueFalse,
		"access_logs.s3.bucket":                           "",
		"access_logs.s3.prefix":                           "",
		"deletion_protection.enabled":                     attrValueFalse,
		"idle_timeout.timeout_seconds":                    "60",
		"routing.http2.enabled":                           attrValueTrue,
		"routing.http.drop_invalid_header_fields.enabled": attrValueFalse,
		"load_balancing.cross_zone.enabled":               attrValueTrue,
	}
}

// defaultTargetGroupAttributes returns the AWS-default attribute set for a
// freshly-created target group.
func defaultTargetGroupAttributes() map[string]string {
	return map[string]string{
		"deregistration_delay.timeout_seconds":  "300",
		"stickiness.enabled":                    attrValueFalse,
		"stickiness.type":                       "lb_cookie",
		"stickiness.lb_cookie.duration_seconds": "86400",
		"slow_start.duration_seconds":           "0",
		"load_balancing.algorithm.type":         "round_robin",
		"proxy_protocol_v2.enabled":             attrValueFalse,
	}
}

// ModifyLoadBalancerAttributes upserts attributes on a load balancer.
func (m *MemoryStorage) ModifyLoadBalancerAttributes(_ context.Context, lbArn string, attrs map[string]string) (map[string]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	lb, ok := m.LoadBalancers[lbArn]
	if !ok {
		return nil, &Error{Code: errLoadBalancerNotFound, Message: "Load balancer '" + lbArn + "' not found"}
	}

	if lb.Attributes == nil {
		lb.Attributes = defaultLoadBalancerAttributes()
	}

	for k, v := range attrs {
		lb.Attributes[k] = v
	}

	m.saveLocked()

	return cloneAttributes(lb.Attributes), nil
}

// DescribeLoadBalancerAttributes returns the attribute set, lazy-initializing
// to the AWS defaults if Modify has never been called.
func (m *MemoryStorage) DescribeLoadBalancerAttributes(_ context.Context, lbArn string) (map[string]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	lb, ok := m.LoadBalancers[lbArn]
	if !ok {
		return nil, &Error{Code: errLoadBalancerNotFound, Message: "Load balancer '" + lbArn + "' not found"}
	}

	if lb.Attributes == nil {
		lb.Attributes = defaultLoadBalancerAttributes()
	}

	m.saveLocked()

	return cloneAttributes(lb.Attributes), nil
}

// ModifyTargetGroupAttributes upserts attributes on a target group.
func (m *MemoryStorage) ModifyTargetGroupAttributes(_ context.Context, tgArn string, attrs map[string]string) (map[string]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	tg, ok := m.TargetGroups[tgArn]
	if !ok {
		return nil, &Error{Code: errTargetGroupNotFound, Message: "Target group '" + tgArn + "' not found"}
	}

	if tg.Attributes == nil {
		tg.Attributes = defaultTargetGroupAttributes()
	}

	for k, v := range attrs {
		tg.Attributes[k] = v
	}

	m.saveLocked()

	return cloneAttributes(tg.Attributes), nil
}

// DescribeTargetGroupAttributes returns the attribute set with AWS defaults.
func (m *MemoryStorage) DescribeTargetGroupAttributes(_ context.Context, tgArn string) (map[string]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	tg, ok := m.TargetGroups[tgArn]
	if !ok {
		return nil, &Error{Code: errTargetGroupNotFound, Message: "Target group '" + tgArn + "' not found"}
	}

	if tg.Attributes == nil {
		tg.Attributes = defaultTargetGroupAttributes()
	}

	m.saveLocked()

	return cloneAttributes(tg.Attributes), nil
}

func cloneAttributes(in map[string]string) map[string]string {
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}

	return out
}

// maxTagsPerResource is the ELBv2 limit on tags attached to one resource.
const maxTagsPerResource = 50

// DescribeTags returns tags for the requested ELBv2 resources.
func (m *MemoryStorage) DescribeTags(_ context.Context, arns []string) (map[string]map[string]string, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	out := make(map[string]map[string]string, len(arns))

	for _, arn := range arns {
		tags, err := m.tagMapLocked(arn, false)
		if err != nil {
			return nil, err
		}

		out[arn] = cloneAttributes(tags)
	}

	return out, nil
}

// AddTags adds or updates tags for the requested ELBv2 resources.
// Nothing is modified unless every resource exists and stays within the tag limit.
func (m *MemoryStorage) AddTags(_ context.Context, arns []string, tags map[string]string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	targets, err := m.tagMapsLocked(arns)
	if err != nil {
		return err
	}

	for arn, current := range targets {
		if countTagsAfterAdd(current, tags) > maxTagsPerResource {
			return &Error{
				Code:    errTooManyTags,
				Message: fmt.Sprintf("Cannot exceed %d tags per resource: '%s'", maxTagsPerResource, arn),
			}
		}
	}

	for _, current := range targets {
		for key, value := range tags {
			current[key] = value
		}
	}

	m.saveLocked()

	return nil
}

// RemoveTags removes tags from the requested ELBv2 resources.
func (m *MemoryStorage) RemoveTags(_ context.Context, arns, keys []string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	targets, err := m.tagMapsLocked(arns)
	if err != nil {
		return err
	}

	for _, current := range targets {
		for _, key := range keys {
			delete(current, key)
		}
	}

	m.saveLocked()

	return nil
}

func countTagsAfterAdd(current, added map[string]string) int {
	total := len(current)

	for key := range added {
		if _, exists := current[key]; !exists {
			total++
		}
	}

	return total
}

// tagMapsLocked resolves every ARN before any is modified. The caller must
// hold the write lock.
func (m *MemoryStorage) tagMapsLocked(arns []string) (map[string]map[string]string, error) {
	targets := make(map[string]map[string]string, len(arns))

	for _, arn := range arns {
		current, err := m.tagMapLocked(arn, true)
		if err != nil {
			return nil, err
		}

		targets[arn] = current
	}

	return targets, nil
}

// tagMapLocked returns the tag map of the load balancer, target group,
// listener or rule identified by arn. With allocate set it creates a missing
// map, which requires the write lock.
func (m *MemoryStorage) tagMapLocked(arn string, allocate bool) (map[string]string, error) {
	if lb, ok := m.LoadBalancers[arn]; ok {
		if allocate {
			lb.Tags = tagsOrNew(lb.Tags)
		}

		return lb.Tags, nil
	}

	if tg, ok := m.TargetGroups[arn]; ok {
		if allocate {
			tg.Tags = tagsOrNew(tg.Tags)
		}

		return tg.Tags, nil
	}

	if listener, ok := m.Listeners[arn]; ok {
		if allocate {
			listener.Tags = tagsOrNew(listener.Tags)
		}

		return listener.Tags, nil
	}

	if rule := m.findRuleLocked(arn); rule != nil {
		if allocate {
			rule.Tags = tagsOrNew(rule.Tags)
		}

		return rule.Tags, nil
	}

	for _, listener := range m.Listeners {
		if arn == defaultRuleArn(listener) {
			if allocate {
				listener.DefaultRuleTags = tagsOrNew(listener.DefaultRuleTags)
			}

			return listener.DefaultRuleTags, nil
		}
	}

	return nil, taggedResourceNotFound(arn)
}

func tagsOrNew(tags map[string]string) map[string]string {
	if tags == nil {
		return make(map[string]string)
	}

	return tags
}

func (m *MemoryStorage) findRuleLocked(ruleArn string) *Rule {
	for _, listener := range m.Listeners {
		for i := range listener.Rules {
			if listener.Rules[i].RuleArn == ruleArn {
				return &listener.Rules[i]
			}
		}
	}

	return nil
}

// taggedResourceNotFound builds the resource-specific not-found error for an
// ARN, as AddTags, RemoveTags and DescribeTags document one per resource type.
func taggedResourceNotFound(arn string) *Error {
	switch {
	case strings.Contains(arn, ":loadbalancer/"):
		return &Error{Code: errLoadBalancerNotFound, Message: "Load balancer '" + arn + "' not found"}
	case strings.Contains(arn, ":targetgroup/"):
		return &Error{Code: errTargetGroupNotFound, Message: "Target group '" + arn + "' not found"}
	case strings.Contains(arn, ":listener-rule/"):
		return &Error{Code: errRuleNotFound, Message: "Rule '" + arn + "' not found"}
	case strings.Contains(arn, ":listener/"):
		return &Error{Code: errListenerNotFound, Message: "Listener '" + arn + "' not found"}
	default:
		return &Error{Code: errInvalidParameter, Message: "'" + arn + "' is not a valid ELBv2 resource ARN"}
	}
}

// DescribeListeners returns listeners by ARN list or by parent load balancer.
func (m *MemoryStorage) DescribeListeners(_ context.Context, listenerArns []string, lbArn string) ([]*Listener, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	out := make([]*Listener, 0)

	if len(listenerArns) > 0 {
		for _, arn := range listenerArns {
			listener, ok := m.Listeners[arn]
			if !ok {
				return nil, &Error{Code: errListenerNotFound, Message: "Listener '" + arn + "' not found"}
			}

			out = append(out, listener.clone())
		}

		return out, nil
	}

	for _, listener := range m.Listeners {
		if lbArn == "" || listener.LoadBalancerArn == lbArn {
			out = append(out, listener.clone())
		}
	}

	return out, nil
}

// ModifyListener replaces port / protocol / default actions on a listener.
// A zero port means "do not change"; an empty protocol or nil DefaultActions
// likewise.
func (m *MemoryStorage) ModifyListener(_ context.Context, listenerArn string, port int, protocol string, defaultActions []Action) (*Listener, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	listener, ok := m.Listeners[listenerArn]
	if !ok {
		return nil, &Error{Code: errListenerNotFound, Message: "Listener '" + listenerArn + "' not found"}
	}

	if err := m.checkTargetGroupsLocked(defaultActions); err != nil {
		return nil, err
	}

	if port != 0 {
		if len(m.listenersOnPortLocked(listener.LoadBalancerArn, port, listenerArn)) > 0 {
			return nil, duplicateListener(port)
		}

		listener.Port = port
	}

	if protocol != "" {
		listener.Protocol = protocol
	}

	if defaultActions != nil {
		listener.DefaultActions = append([]Action(nil), defaultActions...)
	}

	listener.completeSecurity()
	m.saveLocked()

	return listener.clone(), nil
}

// ModifyListenerSecurity replaces the TLS settings that security gives.
func (m *MemoryStorage) ModifyListenerSecurity(_ context.Context, listenerArn string, security ListenerSecurity) (*Listener, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	listener, ok := m.Listeners[listenerArn]
	if !ok {
		return nil, &Error{Code: errListenerNotFound, Message: "Listener '" + listenerArn + "' not found"}
	}

	if security.Certificates != nil {
		listener.Certificates = slices.Clone(security.Certificates)
	}

	if security.AlpnPolicy != nil {
		listener.AlpnPolicy = slices.Clone(security.AlpnPolicy)
	}

	if security.MutualAuthentication != nil {
		listener.MutualAuthentication = security.MutualAuthentication
	}

	listener.SslPolicy = cmp.Or(security.SslPolicy, listener.SslPolicy)
	listener.completeSecurity()
	m.saveLocked()

	return listener.clone(), nil
}

// Settings that AWS gives a secure listener that names none.
const (
	defaultSslPolicy  = "ELBSecurityPolicy-2016-08"
	defaultMutualMode = "off"
)

// completeSecurity drops the TLS settings of a listener that does not use TLS,
// and gives one that does the defaults of what it lacks.
func (l *Listener) completeSecurity() {
	if l.Protocol != protocolHTTPS && l.Protocol != "TLS" {
		l.ListenerSecurity = ListenerSecurity{}

		return
	}

	l.SslPolicy = cmp.Or(l.SslPolicy, defaultSslPolicy)

	if l.Protocol == protocolHTTPS && l.MutualAuthentication == nil {
		l.MutualAuthentication = &MutualAuthentication{Mode: defaultMutualMode}
	}
}

// DescribeTargetHealth returns the health of the targets asked for, and of the
// registered ones when targets is empty. kumo runs no health checks: a target is
// healthy when it is registered in a group that a load balancer uses, and
// unused otherwise.
func (m *MemoryStorage) DescribeTargetHealth(_ context.Context, targetGroupArn string, targets []Target) ([]TargetDescription, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	group, ok := m.TargetGroups[targetGroupArn]
	if !ok {
		return nil, &Error{Code: errTargetGroupNotFound, Message: "Target group '" + targetGroupArn + "' not found"}
	}

	registered := m.Targets[targetGroupArn]
	inUse := len(m.loadBalancersByTargetGroupLocked()[targetGroupArn]) > 0

	wanted := withDefaultPort(targets, group.Port)
	if len(wanted) == 0 {
		wanted = registered
	}

	out := make([]TargetDescription, 0, len(wanted))

	for _, t := range wanted {
		d := TargetDescription{Target: t, HealthState: "healthy"}

		switch {
		case !containsTarget(registered, t):
			d.HealthState, d.Reason = "unused", "Target.NotRegistered"
			d.Description = "The target is not registered with the target group."
		case !inUse:
			d.HealthState, d.Reason = "unused", "Target.NotInUse"
			d.Description = "The target group is not used by any load balancer."
		}

		out = append(out, d)
	}

	return out, nil
}

// ruleArnFromListenerArn rewrites ":listener/" to ":listener-rule/" so the
// generated rule ARN matches the AWS-published wire format. Any input that
// doesn't contain that segment is returned unchanged.
func ruleArnFromListenerArn(listenerArn string) string {
	const segment = ":listener/"

	idx := strings.Index(listenerArn, segment)
	if idx < 0 {
		return listenerArn
	}

	return listenerArn[:idx] + ":listener-rule/" + listenerArn[idx+len(segment):]
}
