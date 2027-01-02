// Package elbv2 provides ELB v2 service emulation for kumo.
package elbv2

import (
	"encoding/xml"
	"fmt"
	"maps"
	"slices"
	"time"
)

const elbXMLNS = "http://elasticloadbalancing.amazonaws.com/doc/2015-12-01/"

// LoadBalancer represents an ELB load balancer.
type LoadBalancer struct {
	LoadBalancerArn       string
	DNSName               string
	CanonicalHostedZoneID string
	CreatedTime           time.Time
	LoadBalancerName      string
	Scheme                string // internet-facing | internal
	VpcID                 string
	State                 LoadBalancerState
	Type                  string // application | network | gateway
	AvailabilityZones     []AvailabilityZone
	SecurityGroups        []string
	IPAddressType         string
	Attributes            map[string]string
	Tags                  map[string]string
	// PrivateLinkInboundRules is whether a Network Load Balancer applies its
	// security group rules to PrivateLink traffic, "on" when it is not set.
	PrivateLinkInboundRules      string `json:",omitempty"`
	EnablePrefixForIpv6SourceNat string `json:",omitempty"`
}

// LoadBalancerState represents the state of a load balancer.
type LoadBalancerState struct {
	Code   string
	Reason string
}

// AvailabilityZone represents an availability zone.
type AvailabilityZone struct {
	ZoneName              string
	SubnetID              string
	LoadBalancerAddr      []LoadBalancerAddress
	SourceNatIpv6Prefixes []string `json:",omitempty"`
}

// LoadBalancerAddress represents a load balancer address.
type LoadBalancerAddress struct {
	IPAddress          string `xml:"IpAddress,omitempty"`
	AllocationID       string `xml:"AllocationId,omitempty"`
	PrivateIPv4Address string `json:",omitempty" xml:"PrivateIPv4Address,omitempty"`
	IPv6Address        string `json:",omitempty" xml:"IPv6Address,omitempty"`
}

// SubnetMapping is a subnet of a load balancer and the addresses it uses there.
type SubnetMapping struct {
	SubnetID            string
	Address             LoadBalancerAddress
	SourceNatIpv6Prefix string
}

// TargetGroup represents an ELB target group.
type TargetGroup struct {
	TargetGroupArn             string
	TargetGroupName            string
	Protocol                   string
	Port                       int
	VpcID                      string
	HealthCheckEnabled         bool
	HealthCheckIntervalSeconds int
	HealthCheckPath            string
	HealthCheckPort            string
	HealthCheckProtocol        string
	HealthCheckTimeoutSeconds  int
	HealthyThresholdCount      int
	UnhealthyThresholdCount    int
	Matcher                    string // HTTP codes
	GrpcCode                   string `json:",omitempty"` // matcher of a GRPC group
	ProtocolVersion            string `json:",omitempty"` // HTTP and HTTPS only
	IPAddressType              string `json:",omitempty"`
	TargetType                 string // instance | ip | lambda | alb
	// LoadBalancerArns is filled in when the target group is read, from the
	// listeners and rules that forward to it.
	LoadBalancerArns []string
	Attributes       map[string]string
	Tags             map[string]string
}

// Listener represents an ELB listener.
type Listener struct {
	ListenerArn     string
	LoadBalancerArn string
	Port            int
	Protocol        string
	DefaultActions  []Action
	Rules           []Rule
	Tags            map[string]string
	// DefaultRuleTags are the tags of the default rule, which is not in Rules.
	DefaultRuleTags map[string]string `json:",omitempty"`
	// Attributes are those that were set; the others have their defaults.
	Attributes map[string]string `json:",omitempty"`
	ListenerSecurity
	// AdditionalCertificates is the certificate list, besides the default
	// certificate.
	AdditionalCertificates []string `json:",omitempty"`
}

// ListenerSecurity is how an HTTPS or TLS listener terminates TLS.
type ListenerSecurity struct {
	Certificates         []Certificate         `json:",omitempty"`
	SslPolicy            string                `json:",omitempty"`
	AlpnPolicy           []string              `json:",omitempty"`
	MutualAuthentication *MutualAuthentication `json:",omitempty"`
}

// Certificate is a server certificate of a listener.
type Certificate struct {
	CertificateArn string `xml:"CertificateArn"`
}

// MutualAuthentication is how a listener verifies client certificates.
type MutualAuthentication struct {
	Mode                          string `xml:"Mode"`
	TrustStoreArn                 string `xml:"TrustStoreArn,omitempty"`
	IgnoreClientCertificateExpiry bool   `xml:"IgnoreClientCertificateExpiry,omitempty"`
	AdvertiseTrustStoreCaNames    string `xml:"AdvertiseTrustStoreCaNames,omitempty"`
}

// Action represents a listener action. The legacy single-target form
// (Type=forward + TargetGroupArn) and the weighted form (Type=forward +
// ForwardConfig with multiple TargetGroupTuples) are both expressible:
// AWS clients send one or the other, never both, and Describe responses
// echo back whichever was supplied.
//
// The configurations below are also the wire shape of a response.
type Action struct {
	Type           string
	TargetGroupArn string
	Order          int
	// ForwardConfig is set when the action uses weighted target groups
	// (the canary / blue-green pattern). nil means "use TargetGroupArn".
	ForwardConfig             *ForwardActionConfig
	RedirectConfig            *RedirectActionConfig            `json:",omitempty"`
	FixedResponseConfig       *FixedResponseActionConfig       `json:",omitempty"`
	AuthenticateOidcConfig    *AuthenticateOidcActionConfig    `json:",omitempty"`
	AuthenticateCognitoConfig *AuthenticateCognitoActionConfig `json:",omitempty"`
	JwtValidationConfig       *JwtValidationActionConfig       `json:",omitempty"`
}

// RedirectActionConfig is where a redirect action sends a request. A part
// written as "#{host}" and the like is taken from the request.
type RedirectActionConfig struct {
	Protocol   string `xml:"Protocol"`
	Port       string `xml:"Port"`
	Host       string `xml:"Host"`
	Path       string `xml:"Path"`
	Query      string `xml:"Query"`
	StatusCode string `xml:"StatusCode"`
}

// FixedResponseActionConfig is the response of a fixed-response action.
type FixedResponseActionConfig struct {
	StatusCode  string `xml:"StatusCode"`
	ContentType string `xml:"ContentType,omitempty"`
	MessageBody string `xml:"MessageBody,omitempty"`
}

// AuthenticateOidcActionConfig configures authentication by an OIDC provider.
// The client secret is not kept.
type AuthenticateOidcActionConfig struct {
	Issuer                           string      `xml:"Issuer"`
	AuthorizationEndpoint            string      `xml:"AuthorizationEndpoint"`
	TokenEndpoint                    string      `xml:"TokenEndpoint"`
	UserInfoEndpoint                 string      `xml:"UserInfoEndpoint"`
	ClientID                         string      `xml:"ClientId"`
	AuthenticationRequestExtraParams ExtraParams `xml:"AuthenticationRequestExtraParams,omitempty"`
	OnUnauthenticatedRequest         string      `xml:"OnUnauthenticatedRequest"`
	Scope                            string      `xml:"Scope"`
	SessionCookieName                string      `xml:"SessionCookieName"`
	SessionTimeout                   int         `xml:"SessionTimeout"`
}

// AuthenticateCognitoActionConfig configures authentication by a Cognito user
// pool.
type AuthenticateCognitoActionConfig struct {
	UserPoolArn                      string      `xml:"UserPoolArn"`
	UserPoolClientID                 string      `xml:"UserPoolClientId"`
	UserPoolDomain                   string      `xml:"UserPoolDomain"`
	AuthenticationRequestExtraParams ExtraParams `xml:"AuthenticationRequestExtraParams,omitempty"`
	OnUnauthenticatedRequest         string      `xml:"OnUnauthenticatedRequest"`
	Scope                            string      `xml:"Scope"`
	SessionCookieName                string      `xml:"SessionCookieName"`
	SessionTimeout                   int         `xml:"SessionTimeout"`
}

// JwtValidationActionConfig configures the validation of a JSON web token.
type JwtValidationActionConfig struct {
	Issuer           string     `xml:"Issuer"`
	JwksEndpoint     string     `xml:"JwksEndpoint"`
	AdditionalClaims []JwtClaim `xml:"AdditionalClaims>member,omitempty"`
}

// JwtClaim is a claim that a JSON web token must carry.
type JwtClaim struct {
	Format string   `xml:"Format"`
	Name   string   `xml:"Name"`
	Values []string `xml:"Values>member"`
}

// ExtraParams is a string map, written to XML as entries in key order.
type ExtraParams map[string]string

// MarshalXML implements xml.Marshaler.
func (p ExtraParams) MarshalXML(e *xml.Encoder, start xml.StartElement) error {
	type entry struct {
		Key   string `xml:"key"`
		Value string `xml:"value"`
	}

	out := struct {
		Entries []entry `xml:"entry"`
	}{}
	for _, key := range slices.Sorted(maps.Keys(p)) {
		out.Entries = append(out.Entries, entry{Key: key, Value: p[key]})
	}

	if err := e.EncodeElement(out, start); err != nil {
		return fmt.Errorf("failed to encode a map: %w", err)
	}

	return nil
}

// ForwardActionConfig groups multiple target groups under one forward
// action with relative weights. Used by ALB canary / blue-green
// deployments — the listener splits traffic across TargetGroups by the
// supplied Weight ratio.
type ForwardActionConfig struct {
	TargetGroups     []TargetGroupTuple
	StickinessConfig *TargetGroupStickinessConfig
}

// TargetGroupTuple is one (target group, weight) pair inside a
// ForwardActionConfig. Weight is the relative share of traffic routed
// to TargetGroupArn; the AWS console expresses the canonical 100-total
// form but real ALB normalises across whatever weights are supplied.
type TargetGroupTuple struct {
	TargetGroupArn string
	Weight         int
}

// TargetGroupStickinessConfig controls whether requests for the same
// client are pinned to the same target group during a weighted forward.
// Without it, every request is independently weight-sampled.
type TargetGroupStickinessConfig struct {
	Enabled         bool
	DurationSeconds int
}

// Rule represents a listener rule for path/host-based routing.
type Rule struct {
	RuleArn    string
	Priority   string // AWS treats priority as string ("default" or 1-50000)
	Conditions []RuleCondition
	Actions    []Action
	IsDefault  bool
	Tags       map[string]string
}

// RuleCondition represents one condition on a rule (host-header,
// path-pattern, http-header, etc.). Field + Values is the legacy form;
// modern SDKs may also send <Field>Config.Values.member.N. The handler
// accepts both and stores them in Field/Values.
type RuleCondition struct {
	Field          string
	Values         []string
	RegexValues    []string          `json:",omitempty"`
	HTTPHeaderName string            `json:",omitempty"` // http-header
	QueryStrings   []QueryStringPair `json:",omitempty"` // query-string
}

// QueryStringPair is a key and value that a query-string condition matches.
type QueryStringPair struct {
	Key   string `xml:"Key,omitempty"`
	Value string `xml:"Value"`
}

// Target represents a target in a target group.
type Target struct {
	ID               string
	Port             int
	AvailabilityZone string
}

// TargetDescription represents a target with its health status.
type TargetDescription struct {
	Target      Target
	HealthState string
	Reason      string // why the target is not healthy
	Description string
}

// Request types.

// CreateLoadBalancerRequest represents a CreateLoadBalancer request.
type CreateLoadBalancerRequest struct {
	Name           string
	Subnets        []string
	SecurityGroups []string
	Scheme         string
	Type           string
	IPAddressType  string
	Tags           map[string]string
	// SubnetMappings is given instead of Subnets.
	SubnetMappings []SubnetMapping
	// VpcID and Zones, by subnet ID, are what is known about the subnets.
	VpcID                        string
	Zones                        map[string]string
	EnablePrefixForIpv6SourceNat string
}

// CreateTargetGroupRequest represents a CreateTargetGroup request.
type CreateTargetGroupRequest struct {
	Name                       string
	Protocol                   string
	Port                       int
	VpcID                      string
	HealthCheckProtocol        string
	HealthCheckPort            string
	HealthCheckEnabled         bool
	HealthCheckPath            string
	HealthCheckIntervalSeconds int
	HealthCheckTimeoutSeconds  int
	HealthyThresholdCount      int
	UnhealthyThresholdCount    int
	Matcher                    *Matcher
	TargetType                 string
	Tags                       map[string]string
	ProtocolVersion            string
	IPAddressType              string
}

// Matcher represents target group health check matcher settings.
type Matcher struct {
	HTTPCode string
	GrpcCode string
}

// CreateListenerRequest represents a CreateListener request.
type CreateListenerRequest struct {
	LoadBalancerArn string
	Port            int
	Protocol        string
	DefaultActions  []Action
	Tags            map[string]string
	ListenerSecurity
}

// tagPair is one entry of a Tags list.
type tagPair struct {
	Key   string
	Value string
}

// XML Response types.

// XMLCreateLoadBalancerResponse is the XML response for CreateLoadBalancer.
type XMLCreateLoadBalancerResponse struct {
	XMLName          xml.Name                    `xml:"CreateLoadBalancerResponse"`
	Xmlns            string                      `xml:"xmlns,attr"`
	Result           XMLCreateLoadBalancerResult `xml:"CreateLoadBalancerResult"`
	ResponseMetadata XMLResponseMetadata         `xml:"ResponseMetadata"`
}

// XMLCreateLoadBalancerResult contains the result of CreateLoadBalancer.
type XMLCreateLoadBalancerResult struct {
	LoadBalancers XMLLoadBalancers `xml:"LoadBalancers"`
}

// XMLDeleteLoadBalancerResponse is the XML response for DeleteLoadBalancer.
type XMLDeleteLoadBalancerResponse struct {
	XMLName          xml.Name                    `xml:"DeleteLoadBalancerResponse"`
	Xmlns            string                      `xml:"xmlns,attr"`
	Result           XMLDeleteLoadBalancerResult `xml:"DeleteLoadBalancerResult"`
	ResponseMetadata XMLResponseMetadata         `xml:"ResponseMetadata"`
}

// XMLDeleteLoadBalancerResult is an empty result for DeleteLoadBalancer.
type XMLDeleteLoadBalancerResult struct{}

// XMLDescribeLoadBalancersResponse is the XML response for DescribeLoadBalancers.
type XMLDescribeLoadBalancersResponse struct {
	XMLName          xml.Name                       `xml:"DescribeLoadBalancersResponse"`
	Xmlns            string                         `xml:"xmlns,attr"`
	Result           XMLDescribeLoadBalancersResult `xml:"DescribeLoadBalancersResult"`
	ResponseMetadata XMLResponseMetadata            `xml:"ResponseMetadata"`
}

// XMLDescribeLoadBalancersResult contains the result of DescribeLoadBalancers.
type XMLDescribeLoadBalancersResult struct {
	LoadBalancers XMLLoadBalancers `xml:"LoadBalancers"`
	NextMarker    string           `xml:"NextMarker,omitempty"`
}

// XMLLoadBalancers contains a list of load balancers.
type XMLLoadBalancers struct {
	Members []XMLLoadBalancer `xml:"member"`
}

// XMLLoadBalancer represents a load balancer in XML format.
type XMLLoadBalancer struct {
	LoadBalancerArn       string               `xml:"LoadBalancerArn"`
	DNSName               string               `xml:"DNSName"`
	CanonicalHostedZoneID string               `xml:"CanonicalHostedZoneId"`
	CreatedTime           string               `xml:"CreatedTime"`
	LoadBalancerName      string               `xml:"LoadBalancerName"`
	Scheme                string               `xml:"Scheme"`
	VpcID                 string               `xml:"VpcId"`
	State                 XMLLoadBalancerState `xml:"State"`
	Type                  string               `xml:"Type"`
	AvailabilityZones     XMLAvailabilityZones `xml:"AvailabilityZones"`
	SecurityGroups        XMLSecurityGroups    `xml:"SecurityGroups"`
	IPAddressType         string               `xml:"IpAddressType"`

	PrivateLinkInboundRules      string `xml:"EnforceSecurityGroupInboundRulesOnPrivateLinkTraffic,omitempty"`
	EnablePrefixForIpv6SourceNat string `xml:"EnablePrefixForIpv6SourceNat,omitempty"`
}

// XMLLoadBalancerState represents a load balancer state in XML format.
type XMLLoadBalancerState struct {
	Code   string `xml:"Code"`
	Reason string `xml:"Reason,omitempty"`
}

// XMLAvailabilityZones contains a list of availability zones.
type XMLAvailabilityZones struct {
	Members []XMLAvailabilityZone `xml:"member"`
}

// XMLAvailabilityZone represents an availability zone in XML format.
type XMLAvailabilityZone struct {
	ZoneName              string                    `xml:"ZoneName"`
	SubnetID              string                    `xml:"SubnetId"`
	LoadBalancerAddresses *XMLLoadBalancerAddresses `xml:"LoadBalancerAddresses,omitempty"`
	SourceNatIpv6Prefixes *XMLRuleValues            `xml:"SourceNatIpv6Prefixes,omitempty"`
}

// XMLLoadBalancerAddresses contains the addresses of one zone.
type XMLLoadBalancerAddresses struct {
	Members []LoadBalancerAddress `xml:"member"`
}

// XMLSecurityGroups contains a list of security groups.
type XMLSecurityGroups struct {
	Members []string `xml:"member"`
}

// XMLCreateTargetGroupResponse is the XML response for CreateTargetGroup.
type XMLCreateTargetGroupResponse struct {
	XMLName          xml.Name                   `xml:"CreateTargetGroupResponse"`
	Xmlns            string                     `xml:"xmlns,attr"`
	Result           XMLCreateTargetGroupResult `xml:"CreateTargetGroupResult"`
	ResponseMetadata XMLResponseMetadata        `xml:"ResponseMetadata"`
}

// XMLCreateTargetGroupResult contains the result of CreateTargetGroup.
type XMLCreateTargetGroupResult struct {
	TargetGroups XMLTargetGroups `xml:"TargetGroups"`
}

// XMLDeleteTargetGroupResponse is the XML response for DeleteTargetGroup.
type XMLDeleteTargetGroupResponse struct {
	XMLName          xml.Name                   `xml:"DeleteTargetGroupResponse"`
	Xmlns            string                     `xml:"xmlns,attr"`
	Result           XMLDeleteTargetGroupResult `xml:"DeleteTargetGroupResult"`
	ResponseMetadata XMLResponseMetadata        `xml:"ResponseMetadata"`
}

// XMLDeleteTargetGroupResult is an empty result for DeleteTargetGroup.
type XMLDeleteTargetGroupResult struct{}

// XMLDescribeTargetGroupsResponse is the XML response for DescribeTargetGroups.
type XMLDescribeTargetGroupsResponse struct {
	XMLName          xml.Name                      `xml:"DescribeTargetGroupsResponse"`
	Xmlns            string                        `xml:"xmlns,attr"`
	Result           XMLDescribeTargetGroupsResult `xml:"DescribeTargetGroupsResult"`
	ResponseMetadata XMLResponseMetadata           `xml:"ResponseMetadata"`
}

// XMLDescribeTargetGroupsResult contains the result of DescribeTargetGroups.
type XMLDescribeTargetGroupsResult struct {
	TargetGroups XMLTargetGroups `xml:"TargetGroups"`
	NextMarker   string          `xml:"NextMarker,omitempty"`
}

// XMLTargetGroups contains a list of target groups.
type XMLTargetGroups struct {
	Members []XMLTargetGroup `xml:"member"`
}

// XMLTargetGroup represents a target group in XML format.
type XMLTargetGroup struct {
	TargetGroupArn             string              `xml:"TargetGroupArn"`
	TargetGroupName            string              `xml:"TargetGroupName"`
	Protocol                   string              `xml:"Protocol,omitempty"`
	Port                       int                 `xml:"Port,omitempty"`
	VpcID                      string              `xml:"VpcId,omitempty"`
	HealthCheckEnabled         bool                `xml:"HealthCheckEnabled"`
	HealthCheckIntervalSeconds int                 `xml:"HealthCheckIntervalSeconds"`
	HealthCheckPath            string              `xml:"HealthCheckPath,omitempty"`
	HealthCheckPort            string              `xml:"HealthCheckPort"`
	HealthCheckProtocol        string              `xml:"HealthCheckProtocol"`
	HealthCheckTimeoutSeconds  int                 `xml:"HealthCheckTimeoutSeconds"`
	HealthyThresholdCount      int                 `xml:"HealthyThresholdCount"`
	UnhealthyThresholdCount    int                 `xml:"UnhealthyThresholdCount"`
	Matcher                    *XMLMatcher         `xml:"Matcher,omitempty"`
	ProtocolVersion            string              `xml:"ProtocolVersion,omitempty"`
	IPAddressType              string              `xml:"IpAddressType,omitempty"`
	TargetType                 string              `xml:"TargetType"`
	LoadBalancerArns           XMLLoadBalancerArns `xml:"LoadBalancerArns"`
}

// XMLMatcher represents target group matcher settings.
type XMLMatcher struct {
	HTTPCode string `xml:"HttpCode,omitempty"`
	GrpcCode string `xml:"GrpcCode,omitempty"`
}

// XMLLoadBalancerArns contains a list of load balancer ARNs.
type XMLLoadBalancerArns struct {
	Members []string `xml:"member"`
}

// XMLRegisterTargetsResponse is the XML response for RegisterTargets.
type XMLRegisterTargetsResponse struct {
	XMLName          xml.Name                 `xml:"RegisterTargetsResponse"`
	Xmlns            string                   `xml:"xmlns,attr"`
	Result           XMLRegisterTargetsResult `xml:"RegisterTargetsResult"`
	ResponseMetadata XMLResponseMetadata      `xml:"ResponseMetadata"`
}

// XMLRegisterTargetsResult is an empty result for RegisterTargets.
type XMLRegisterTargetsResult struct{}

// XMLDeregisterTargetsResponse is the XML response for DeregisterTargets.
type XMLDeregisterTargetsResponse struct {
	XMLName          xml.Name                   `xml:"DeregisterTargetsResponse"`
	Xmlns            string                     `xml:"xmlns,attr"`
	Result           XMLDeregisterTargetsResult `xml:"DeregisterTargetsResult"`
	ResponseMetadata XMLResponseMetadata        `xml:"ResponseMetadata"`
}

// XMLDeregisterTargetsResult is an empty result for DeregisterTargets.
type XMLDeregisterTargetsResult struct{}

// XMLCreateListenerResponse is the XML response for CreateListener.
type XMLCreateListenerResponse struct {
	XMLName          xml.Name                `xml:"CreateListenerResponse"`
	Xmlns            string                  `xml:"xmlns,attr"`
	Result           XMLCreateListenerResult `xml:"CreateListenerResult"`
	ResponseMetadata XMLResponseMetadata     `xml:"ResponseMetadata"`
}

// XMLCreateListenerResult contains the result of CreateListener.
type XMLCreateListenerResult struct {
	Listeners XMLListeners `xml:"Listeners"`
}

// XMLDeleteListenerResponse is the XML response for DeleteListener.
type XMLDeleteListenerResponse struct {
	XMLName          xml.Name                `xml:"DeleteListenerResponse"`
	Xmlns            string                  `xml:"xmlns,attr"`
	Result           XMLDeleteListenerResult `xml:"DeleteListenerResult"`
	ResponseMetadata XMLResponseMetadata     `xml:"ResponseMetadata"`
}

// XMLDeleteListenerResult is an empty result for DeleteListener.
type XMLDeleteListenerResult struct{}

// XMLListeners contains a list of listeners.
type XMLListeners struct {
	Members []XMLListener `xml:"member"`
}

// XMLListener represents a listener in XML format.
type XMLListener struct {
	ListenerArn          string                `xml:"ListenerArn"`
	LoadBalancerArn      string                `xml:"LoadBalancerArn"`
	Port                 int                   `xml:"Port"`
	Protocol             string                `xml:"Protocol"`
	DefaultActions       XMLActions            `xml:"DefaultActions"`
	Certificates         *XMLCertificates      `xml:"Certificates,omitempty"`
	SslPolicy            string                `xml:"SslPolicy,omitempty"`
	AlpnPolicy           *XMLRuleValues        `xml:"AlpnPolicy,omitempty"`
	MutualAuthentication *MutualAuthentication `xml:"MutualAuthentication,omitempty"`
}

// XMLCertificates contains a list of certificates.
type XMLCertificates struct {
	Members []Certificate `xml:"member"`
}

// XMLActions contains a list of actions.
type XMLActions struct {
	Members []XMLAction `xml:"member"`
}

// XMLAction represents an action in XML format. ForwardConfig is a
// pointer so it serialises out only when an explicit weighted forward
// was supplied; clients using the legacy single-target form (just
// TargetGroupArn) get a response that matches what they sent.
type XMLAction struct {
	Type                      string                           `xml:"Type"`
	TargetGroupArn            string                           `xml:"TargetGroupArn,omitempty"`
	Order                     int                              `xml:"Order,omitempty"`
	ForwardConfig             *XMLForwardActionConfig          `xml:"ForwardConfig,omitempty"`
	RedirectConfig            *RedirectActionConfig            `xml:"RedirectConfig,omitempty"`
	FixedResponseConfig       *FixedResponseActionConfig       `xml:"FixedResponseConfig,omitempty"`
	AuthenticateOidcConfig    *AuthenticateOidcActionConfig    `xml:"AuthenticateOidcConfig,omitempty"`
	AuthenticateCognitoConfig *AuthenticateCognitoActionConfig `xml:"AuthenticateCognitoConfig,omitempty"`
	JwtValidationConfig       *JwtValidationActionConfig       `xml:"JwtValidationConfig,omitempty"`
}

// XMLForwardActionConfig is the XML wire shape for a multi-target-group
// forward (the canary / blue-green pattern). TargetGroups is required;
// TargetGroupStickinessConfig is optional.
type XMLForwardActionConfig struct {
	TargetGroups                XMLTargetGroupTuples            `xml:"TargetGroups"`
	TargetGroupStickinessConfig *XMLTargetGroupStickinessConfig `xml:"TargetGroupStickinessConfig,omitempty"`
}

// XMLTargetGroupTuples wraps the member-list shape AWS uses for arrays.
type XMLTargetGroupTuples struct {
	Members []XMLTargetGroupTuple `xml:"member"`
}

// XMLTargetGroupTuple is one (target group, weight) pair on the wire.
type XMLTargetGroupTuple struct {
	TargetGroupArn string `xml:"TargetGroupArn"`
	Weight         int    `xml:"Weight"`
}

// XMLTargetGroupStickinessConfig is the wire shape for the sticky-target
// option on a weighted forward. AWS surfaces DurationSeconds even when
// Enabled is false, but the value is only meaningful when Enabled=true.
type XMLTargetGroupStickinessConfig struct {
	Enabled         bool `xml:"Enabled"`
	DurationSeconds int  `xml:"DurationSeconds,omitempty"`
}

// XMLCreateRuleResponse is the XML response for CreateRule.
type XMLCreateRuleResponse struct {
	XMLName          xml.Name            `xml:"CreateRuleResponse"`
	Xmlns            string              `xml:"xmlns,attr"`
	Result           XMLCreateRuleResult `xml:"CreateRuleResult"`
	ResponseMetadata XMLResponseMetadata `xml:"ResponseMetadata"`
}

// XMLCreateRuleResult contains the created rules.
type XMLCreateRuleResult struct {
	Rules XMLRules `xml:"Rules"`
}

// XMLDescribeRulesResponse is the XML response for DescribeRules.
type XMLDescribeRulesResponse struct {
	XMLName          xml.Name               `xml:"DescribeRulesResponse"`
	Xmlns            string                 `xml:"xmlns,attr"`
	Result           XMLDescribeRulesResult `xml:"DescribeRulesResult"`
	ResponseMetadata XMLResponseMetadata    `xml:"ResponseMetadata"`
}

// XMLDescribeRulesResult contains the listed rules.
type XMLDescribeRulesResult struct {
	Rules      XMLRules `xml:"Rules"`
	NextMarker string   `xml:"NextMarker,omitempty"`
}

// XMLModifyRuleResponse is the XML response for ModifyRule.
type XMLModifyRuleResponse struct {
	XMLName          xml.Name            `xml:"ModifyRuleResponse"`
	Xmlns            string              `xml:"xmlns,attr"`
	Result           XMLModifyRuleResult `xml:"ModifyRuleResult"`
	ResponseMetadata XMLResponseMetadata `xml:"ResponseMetadata"`
}

// XMLModifyRuleResult contains the modified rule.
type XMLModifyRuleResult struct {
	Rules XMLRules `xml:"Rules"`
}

// XMLDeleteRuleResponse is the XML response for DeleteRule.
type XMLDeleteRuleResponse struct {
	XMLName          xml.Name            `xml:"DeleteRuleResponse"`
	Xmlns            string              `xml:"xmlns,attr"`
	Result           XMLDeleteRuleResult `xml:"DeleteRuleResult"`
	ResponseMetadata XMLResponseMetadata `xml:"ResponseMetadata"`
}

// XMLDeleteRuleResult is an empty result for DeleteRule.
type XMLDeleteRuleResult struct{}

// XMLSetRulePrioritiesResponse is the XML response for SetRulePriorities.
type XMLSetRulePrioritiesResponse struct {
	XMLName          xml.Name                   `xml:"SetRulePrioritiesResponse"`
	Xmlns            string                     `xml:"xmlns,attr"`
	Result           XMLSetRulePrioritiesResult `xml:"SetRulePrioritiesResult"`
	ResponseMetadata XMLResponseMetadata        `xml:"ResponseMetadata"`
}

// XMLSetRulePrioritiesResult contains the rules with their new priorities.
type XMLSetRulePrioritiesResult struct {
	Rules XMLRules `xml:"Rules"`
}

// XMLRules contains a list of rules.
type XMLRules struct {
	Members []XMLRule `xml:"member"`
}

// XMLRule represents a rule in XML format.
type XMLRule struct {
	RuleArn    string            `xml:"RuleArn"`
	Priority   string            `xml:"Priority"`
	Conditions XMLRuleConditions `xml:"Conditions"`
	Actions    XMLActions        `xml:"Actions"`
	IsDefault  bool              `xml:"IsDefault"`
}

// XMLRuleConditions contains a list of conditions.
type XMLRuleConditions struct {
	Members []XMLRuleCondition `xml:"member"`
}

// XMLRuleCondition represents a condition in XML format. AWS returns each
// condition with both the legacy Values element AND a typed config child
// (PathPatternConfig, HostHeaderConfig, …). The AWS provider dereferences
// the typed config without nil-checking, so we surface a non-nil pointer
// for whichever field matches the condition's Field, even when its values
// are empty.
type XMLRuleCondition struct {
	Field                   string                `xml:"Field"`
	Values                  XMLRuleValues         `xml:"Values"`
	HostHeaderConfig        *XMLRuleValuesConfig  `xml:"HostHeaderConfig,omitempty"`
	PathPatternConfig       *XMLRuleValuesConfig  `xml:"PathPatternConfig,omitempty"`
	HTTPHeaderConfig        *XMLHTTPHeaderConfig  `xml:"HttpHeaderConfig,omitempty"`
	HTTPRequestMethodConfig *XMLRuleValuesConfig  `xml:"HttpRequestMethodConfig,omitempty"`
	QueryStringConfig       *XMLQueryStringConfig `xml:"QueryStringConfig,omitempty"`
	SourceIPConfig          *XMLRuleValuesConfig  `xml:"SourceIpConfig,omitempty"`
}

// XMLRuleValues contains a list of values for a condition.
type XMLRuleValues struct {
	Members []string `xml:"member"`
}

// XMLRuleValuesConfig is the typed value-list wrapper used by the
// host-header / path-pattern / http-request-method / source-ip configs.
type XMLRuleValuesConfig struct {
	Values      XMLRuleValues  `xml:"Values"`
	RegexValues *XMLRuleValues `xml:"RegexValues,omitempty"`
}

// XMLHTTPHeaderConfig is the typed config for http-header conditions.
type XMLHTTPHeaderConfig struct {
	HTTPHeaderName string         `xml:"HttpHeaderName"`
	Values         XMLRuleValues  `xml:"Values"`
	RegexValues    *XMLRuleValues `xml:"RegexValues,omitempty"`
}

// XMLQueryStringConfig is the typed config for query-string conditions.
type XMLQueryStringConfig struct {
	Values XMLQueryStringKVPairs `xml:"Values"`
}

// XMLQueryStringKVPairs holds the key/value pairs for a query-string match.
type XMLQueryStringKVPairs struct {
	Members []QueryStringPair `xml:"member"`
}

// XMLResponseMetadata contains response metadata.
type XMLResponseMetadata struct {
	RequestID string `xml:"RequestId"`
}

// XMLErrorResponse is the XML error response.
type XMLErrorResponse struct {
	XMLName   xml.Name `xml:"ErrorResponse"`
	Error     XMLError `xml:"Error"`
	RequestID string   `xml:"RequestId"`
}

// XMLError represents an error in XML format.
type XMLError struct {
	Type    string `xml:"Type"`
	Code    string `xml:"Code"`
	Message string `xml:"Message"`
}

// Error represents an ELB error.
type Error struct {
	Code    string
	Message string
}

// Error implements the error interface.
func (e *Error) Error() string {
	return e.Code + ": " + e.Message
}

// XMLAttributePair represents a single attribute key/value entry.
type XMLAttributePair struct {
	Key   string `xml:"Key"`
	Value string `xml:"Value"`
}

// XMLAttributePairs contains a list of attribute key/value entries.
type XMLAttributePairs struct {
	Members []XMLAttributePair `xml:"member"`
}

// XMLModifyLoadBalancerAttributesResponse is the XML response.
type XMLModifyLoadBalancerAttributesResponse struct {
	XMLName          xml.Name                              `xml:"ModifyLoadBalancerAttributesResponse"`
	Xmlns            string                                `xml:"xmlns,attr"`
	Result           XMLModifyLoadBalancerAttributesResult `xml:"ModifyLoadBalancerAttributesResult"`
	ResponseMetadata XMLResponseMetadata                   `xml:"ResponseMetadata"`
}

// XMLModifyLoadBalancerAttributesResult contains the updated attributes.
type XMLModifyLoadBalancerAttributesResult struct {
	Attributes XMLAttributePairs `xml:"Attributes"`
}

// XMLDescribeLoadBalancerAttributesResponse is the XML response.
type XMLDescribeLoadBalancerAttributesResponse struct {
	XMLName          xml.Name                                `xml:"DescribeLoadBalancerAttributesResponse"`
	Xmlns            string                                  `xml:"xmlns,attr"`
	Result           XMLDescribeLoadBalancerAttributesResult `xml:"DescribeLoadBalancerAttributesResult"`
	ResponseMetadata XMLResponseMetadata                     `xml:"ResponseMetadata"`
}

// XMLDescribeLoadBalancerAttributesResult contains the requested attributes.
type XMLDescribeLoadBalancerAttributesResult struct {
	Attributes XMLAttributePairs `xml:"Attributes"`
}

// XMLModifyTargetGroupAttributesResponse is the XML response.
type XMLModifyTargetGroupAttributesResponse struct {
	XMLName          xml.Name                             `xml:"ModifyTargetGroupAttributesResponse"`
	Xmlns            string                               `xml:"xmlns,attr"`
	Result           XMLModifyTargetGroupAttributesResult `xml:"ModifyTargetGroupAttributesResult"`
	ResponseMetadata XMLResponseMetadata                  `xml:"ResponseMetadata"`
}

// XMLModifyTargetGroupAttributesResult contains the updated attributes.
type XMLModifyTargetGroupAttributesResult struct {
	Attributes XMLAttributePairs `xml:"Attributes"`
}

// XMLDescribeTargetGroupAttributesResponse is the XML response.
type XMLDescribeTargetGroupAttributesResponse struct {
	XMLName          xml.Name                               `xml:"DescribeTargetGroupAttributesResponse"`
	Xmlns            string                                 `xml:"xmlns,attr"`
	Result           XMLDescribeTargetGroupAttributesResult `xml:"DescribeTargetGroupAttributesResult"`
	ResponseMetadata XMLResponseMetadata                    `xml:"ResponseMetadata"`
}

// XMLDescribeTargetGroupAttributesResult contains the requested attributes.
type XMLDescribeTargetGroupAttributesResult struct {
	Attributes XMLAttributePairs `xml:"Attributes"`
}

// XMLDescribeTargetHealthResponse is the XML response for DescribeTargetHealth.
type XMLDescribeTargetHealthResponse struct {
	XMLName          xml.Name                      `xml:"DescribeTargetHealthResponse"`
	Xmlns            string                        `xml:"xmlns,attr"`
	Result           XMLDescribeTargetHealthResult `xml:"DescribeTargetHealthResult"`
	ResponseMetadata XMLResponseMetadata           `xml:"ResponseMetadata"`
}

// XMLDescribeTargetHealthResult contains the per-target health.
type XMLDescribeTargetHealthResult struct {
	TargetHealthDescriptions XMLTargetHealthDescriptions `xml:"TargetHealthDescriptions"`
}

// XMLTargetHealthDescriptions contains a list of target health descriptions.
type XMLTargetHealthDescriptions struct {
	Members []XMLTargetHealthDescription `xml:"member"`
}

// XMLTargetHealthDescription represents one target's health.
type XMLTargetHealthDescription struct {
	Target       XMLTargetForHealth `xml:"Target"`
	TargetHealth XMLTargetHealth    `xml:"TargetHealth"`
}

// XMLTargetForHealth is the Target as wrapped inside a health description.
type XMLTargetForHealth struct {
	ID               string `xml:"Id"`
	Port             int    `xml:"Port,omitempty"` // a Lambda function has none
	AvailabilityZone string `xml:"AvailabilityZone,omitempty"`
}

// XMLTargetHealth represents a target's health state.
type XMLTargetHealth struct {
	State       string `xml:"State"`
	Reason      string `xml:"Reason,omitempty"`
	Description string `xml:"Description,omitempty"`
}

// XMLDescribeListenersResponse is the XML response for DescribeListeners.
type XMLDescribeListenersResponse struct {
	XMLName          xml.Name                   `xml:"DescribeListenersResponse"`
	Xmlns            string                     `xml:"xmlns,attr"`
	Result           XMLDescribeListenersResult `xml:"DescribeListenersResult"`
	ResponseMetadata XMLResponseMetadata        `xml:"ResponseMetadata"`
}

// XMLDescribeListenersResult contains the listed listeners.
type XMLDescribeListenersResult struct {
	Listeners  XMLListeners `xml:"Listeners"`
	NextMarker string       `xml:"NextMarker,omitempty"`
}

// XMLModifyListenerResponse is the XML response for ModifyListener.
type XMLModifyListenerResponse struct {
	XMLName          xml.Name                `xml:"ModifyListenerResponse"`
	Xmlns            string                  `xml:"xmlns,attr"`
	Result           XMLModifyListenerResult `xml:"ModifyListenerResult"`
	ResponseMetadata XMLResponseMetadata     `xml:"ResponseMetadata"`
}

// XMLModifyListenerResult contains the modified listener.
type XMLModifyListenerResult struct {
	Listeners XMLListeners `xml:"Listeners"`
}

// XMLDescribeTagsResponse is the XML response for DescribeTags.
type XMLDescribeTagsResponse struct {
	XMLName            xml.Name              `xml:"DescribeTagsResponse"`
	Xmlns              string                `xml:"xmlns,attr"`
	DescribeTagsResult XMLDescribeTagsResult `xml:"DescribeTagsResult"`
	ResponseMetadata   XMLResponseMetadata   `xml:"ResponseMetadata"`
}

// XMLDescribeTagsResult contains tag descriptions.
type XMLDescribeTagsResult struct {
	TagDescriptions XMLTagDescriptions `xml:"TagDescriptions"`
}

// XMLTagDescriptions contains a list of tag descriptions.
type XMLTagDescriptions struct {
	Members []XMLTagDescription `xml:"member"`
}

// XMLTagDescription represents tags attached to a resource.
type XMLTagDescription struct {
	ResourceArn string     `xml:"ResourceArn"`
	Tags        XMLTagList `xml:"Tags"`
}

// XMLTagList wraps tag members.
type XMLTagList struct {
	Items []XMLTagMember `xml:"member"`
}

// XMLTagMember is a single tag.
type XMLTagMember struct {
	Key   string `xml:"Key"`
	Value string `xml:"Value"`
}

// XMLEmptyMembers represents an empty AWS Query member list.
type XMLEmptyMembers struct {
	Members []struct{} `xml:"member"`
}

// XMLDescribeCapacityReservationResponse is the XML response for DescribeCapacityReservation.
type XMLDescribeCapacityReservationResponse struct {
	XMLName                           xml.Name                     `xml:"DescribeCapacityReservationResponse"`
	Xmlns                             string                       `xml:"xmlns,attr"`
	DescribeCapacityReservationResult XMLCapacityReservationResult `xml:"DescribeCapacityReservationResult"`
	ResponseMetadata                  XMLResponseMetadata          `xml:"ResponseMetadata"`
}

// XMLCapacityReservationResult contains capacity reservation metadata.
type XMLCapacityReservationResult struct {
	LastModifiedTime          string          `xml:"LastModifiedTime,omitempty"`
	DecreaseRequestsRemaining int             `xml:"DecreaseRequestsRemaining"`
	CapacityReservationState  XMLEmptyMembers `xml:"CapacityReservationState"`
}

// XMLDescribeListenerAttributesResponse is the XML response for DescribeListenerAttributes.
type XMLDescribeListenerAttributesResponse struct {
	XMLName          xml.Name                    `xml:"DescribeListenerAttributesResponse"`
	Xmlns            string                      `xml:"xmlns,attr"`
	Result           XMLListenerAttributesResult `xml:"DescribeListenerAttributesResult"`
	ResponseMetadata XMLResponseMetadata         `xml:"ResponseMetadata"`
}

// XMLModifyListenerAttributesResponse is the XML response for
// ModifyListenerAttributes.
type XMLModifyListenerAttributesResponse struct {
	XMLName          xml.Name                    `xml:"ModifyListenerAttributesResponse"`
	Xmlns            string                      `xml:"xmlns,attr"`
	Result           XMLListenerAttributesResult `xml:"ModifyListenerAttributesResult"`
	ResponseMetadata XMLResponseMetadata         `xml:"ResponseMetadata"`
}

// XMLListenerAttributesResult contains listener attributes.
type XMLListenerAttributesResult struct {
	Attributes XMLAttributePairs `xml:"Attributes"`
}

// XMLAddTagsResponse is the XML response for AddTags.
type XMLAddTagsResponse struct {
	XMLName          xml.Name            `xml:"AddTagsResponse"`
	Xmlns            string              `xml:"xmlns,attr"`
	Result           XMLAddTagsResult    `xml:"AddTagsResult"`
	ResponseMetadata XMLResponseMetadata `xml:"ResponseMetadata"`
}

// XMLAddTagsResult is an empty result for AddTags.
type XMLAddTagsResult struct{}

// XMLRemoveTagsResponse is the XML response for RemoveTags.
type XMLRemoveTagsResponse struct {
	XMLName          xml.Name            `xml:"RemoveTagsResponse"`
	Xmlns            string              `xml:"xmlns,attr"`
	Result           XMLRemoveTagsResult `xml:"RemoveTagsResult"`
	ResponseMetadata XMLResponseMetadata `xml:"ResponseMetadata"`
}

// XMLRemoveTagsResult is an empty result for RemoveTags.
type XMLRemoveTagsResult struct{}
