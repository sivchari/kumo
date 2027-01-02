package elbv2

import (
	"cmp"
	"context"
	"encoding/xml"
	"net/http"
	"slices"

	"github.com/google/uuid"
)

const (
	errInvalidConfiguration = "InvalidConfigurationRequest"

	ipAddressTypeIPv4      = "ipv4"
	ipAddressTypeDualstack = "dualstack"
	// An Application Load Balancer alone can go without public IPv4 addresses.
	ipAddressTypeDualstackWithoutPublicIPv4 = "dualstack-without-public-ipv4"

	lbTypeNetwork = "network"
	schemeInside  = "internal"
)

// SetSubnetsRequest represents a SetSubnets request.
type SetSubnetsRequest struct {
	LoadBalancerArn string
	Subnets         []string
	SubnetMappings  []SubnetMapping
	// Zones, by subnet ID, are what is known about the subnets.
	Zones map[string]string
	// IPAddressType and EnablePrefixForIpv6SourceNat are left as they are when
	// empty.
	IPAddressType                string
	EnablePrefixForIpv6SourceNat string
}

// XMLSetSecurityGroupsResponse is the XML response for SetSecurityGroups.
type XMLSetSecurityGroupsResponse struct {
	XMLName          xml.Name                   `xml:"SetSecurityGroupsResponse"`
	Xmlns            string                     `xml:"xmlns,attr"`
	Result           XMLSetSecurityGroupsResult `xml:"SetSecurityGroupsResult"`
	ResponseMetadata XMLResponseMetadata        `xml:"ResponseMetadata"`
}

// XMLSetSecurityGroupsResult contains the result of SetSecurityGroups.
type XMLSetSecurityGroupsResult struct {
	SecurityGroupIDs        XMLSecurityGroups `xml:"SecurityGroupIds"`
	PrivateLinkInboundRules string            `xml:"EnforceSecurityGroupInboundRulesOnPrivateLinkTraffic,omitempty"`
}

// XMLSetSubnetsResponse is the XML response for SetSubnets.
type XMLSetSubnetsResponse struct {
	XMLName          xml.Name            `xml:"SetSubnetsResponse"`
	Xmlns            string              `xml:"xmlns,attr"`
	Result           XMLSetSubnetsResult `xml:"SetSubnetsResult"`
	ResponseMetadata XMLResponseMetadata `xml:"ResponseMetadata"`
}

// XMLSetSubnetsResult contains the result of SetSubnets.
type XMLSetSubnetsResult struct {
	AvailabilityZones            XMLAvailabilityZones `xml:"AvailabilityZones"`
	IPAddressType                string               `xml:"IpAddressType"`
	EnablePrefixForIpv6SourceNat string               `xml:"EnablePrefixForIpv6SourceNat,omitempty"`
}

// XMLSetIPAddressTypeResponse is the XML response for SetIpAddressType.
type XMLSetIPAddressTypeResponse struct {
	XMLName          xml.Name                  `xml:"SetIpAddressTypeResponse"`
	Xmlns            string                    `xml:"xmlns,attr"`
	Result           XMLSetIPAddressTypeResult `xml:"SetIpAddressTypeResult"`
	ResponseMetadata XMLResponseMetadata       `xml:"ResponseMetadata"`
}

// XMLSetIPAddressTypeResult contains the result of SetIpAddressType.
type XMLSetIPAddressTypeResult struct {
	IPAddressType string `xml:"IpAddressType"`
}

// privateLinkInboundRules returns what the load balancer reports about
// PrivateLink traffic, which only a Network Load Balancer with security groups
// does.
func (lb *LoadBalancer) privateLinkInboundRules() string {
	if lb.Type != lbTypeNetwork || len(lb.SecurityGroups) == 0 {
		return ""
	}

	return cmp.Or(lb.PrivateLinkInboundRules, "on")
}

// checkSecurityGroupsChange returns why the security groups of the load
// balancer cannot be set.
func (lb *LoadBalancer) checkSecurityGroupsChange() error {
	if lb.Type == lbTypeGateway {
		return &Error{Code: errInvalidConfiguration, Message: "A Gateway Load Balancer has no security groups"}
	}

	if lb.Type == lbTypeNetwork && len(lb.SecurityGroups) == 0 {
		return &Error{
			Code:    errInvalidConfiguration,
			Message: "A Network Load Balancer created without security groups cannot be given any",
		}
	}

	return nil
}

// checkIPAddressType returns why the load balancer cannot use the address type.
func (lb *LoadBalancer) checkIPAddressType(ipAddressType string) error {
	known := []string{ipAddressTypeIPv4, ipAddressTypeDualstack, ipAddressTypeDualstackWithoutPublicIPv4}
	if !slices.Contains(known, ipAddressType) {
		return &Error{Code: errValidation, Message: "Invalid IpAddressType '" + ipAddressType + "'"}
	}

	if lb.Scheme == schemeInside && ipAddressType != ipAddressTypeIPv4 {
		return &Error{Code: errInvalidConfiguration, Message: "Internal load balancers must use ipv4"}
	}

	if lb.Type != lbTypeApplication && ipAddressType == ipAddressTypeDualstackWithoutPublicIPv4 {
		return &Error{
			Code:    errInvalidConfiguration,
			Message: "Only Application Load Balancers support " + ipAddressTypeDualstackWithoutPublicIPv4,
		}
	}

	return nil
}

// loadBalancerLocked returns the load balancer with the ARN. The caller must
// hold the lock.
func (m *MemoryStorage) loadBalancerLocked(arn string) (*LoadBalancer, error) {
	lb, ok := m.LoadBalancers[arn]
	if !ok {
		return nil, &Error{Code: errLoadBalancerNotFound, Message: "Load balancer '" + arn + "' not found"}
	}

	return lb, nil
}

// SetSecurityGroups replaces the security groups of a load balancer.
// privateLinkRules is left as it is when empty.
func (m *MemoryStorage) SetSecurityGroups(_ context.Context, arn string, groups []string, privateLinkRules string) (*LoadBalancer, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	lb, err := m.loadBalancerLocked(arn)
	if err != nil {
		return nil, err
	}

	if err := lb.checkSecurityGroupsChange(); err != nil {
		return nil, err
	}

	lb.SecurityGroups = slices.Clone(groups)
	lb.PrivateLinkInboundRules = cmp.Or(privateLinkRules, lb.PrivateLinkInboundRules)

	m.saveLocked()

	return lb.clone(), nil
}

// SetSubnets replaces the subnets of a load balancer.
func (m *MemoryStorage) SetSubnets(_ context.Context, req *SetSubnetsRequest) (*LoadBalancer, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	lb, err := m.loadBalancerLocked(req.LoadBalancerArn)
	if err != nil {
		return nil, err
	}

	if req.IPAddressType != "" {
		if err := lb.checkIPAddressType(req.IPAddressType); err != nil {
			return nil, err
		}
	}

	lb.AvailabilityZones = zonesFor(m.region, req.Subnets, req.Zones, req.SubnetMappings)
	lb.IPAddressType = cmp.Or(req.IPAddressType, lb.IPAddressType)
	lb.EnablePrefixForIpv6SourceNat = cmp.Or(req.EnablePrefixForIpv6SourceNat, lb.EnablePrefixForIpv6SourceNat)

	m.saveLocked()

	return lb.clone(), nil
}

// SetIPAddressType changes the IP address type of a load balancer.
func (m *MemoryStorage) SetIPAddressType(_ context.Context, arn, ipAddressType string) (*LoadBalancer, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	lb, err := m.loadBalancerLocked(arn)
	if err != nil {
		return nil, err
	}

	if err := lb.checkIPAddressType(ipAddressType); err != nil {
		return nil, err
	}

	lb.IPAddressType = ipAddressType

	m.saveLocked()

	return lb.clone(), nil
}

// SetSecurityGroups handles the SetSecurityGroups action.
func (s *Service) SetSecurityGroups(w http.ResponseWriter, r *http.Request) {
	arn, ok := requiredMember(w, r, "LoadBalancerArn")
	if !ok {
		return
	}

	groups := stringList(r.Form, "SecurityGroups")
	if len(groups) == 0 {
		writeELBError(w, errValidation, "SecurityGroups is required", http.StatusBadRequest)

		return
	}

	lb, err := s.storage.SetSecurityGroups(r.Context(), arn, groups,
		r.Form.Get("EnforceSecurityGroupInboundRulesOnPrivateLinkTraffic"))
	if err != nil {
		handleELBError(w, err)

		return
	}

	writeELBXMLResponse(w, XMLSetSecurityGroupsResponse{
		Xmlns: elbXMLNS,
		Result: XMLSetSecurityGroupsResult{
			SecurityGroupIDs:        XMLSecurityGroups{Members: lb.SecurityGroups},
			PrivateLinkInboundRules: lb.privateLinkInboundRules(),
		},
		ResponseMetadata: XMLResponseMetadata{RequestID: uuid.New().String()},
	})
}

// SetSubnets handles the SetSubnets action.
func (s *Service) SetSubnets(w http.ResponseWriter, r *http.Request) {
	arn, ok := requiredMember(w, r, "LoadBalancerArn")
	if !ok {
		return
	}

	subnets, mappings, err := requestedSubnets(r.Form)
	if err != nil {
		handleELBError(w, err)

		return
	}

	if len(subnets) == 0 {
		writeELBError(w, errValidation, "Subnets or SubnetMappings is required", http.StatusBadRequest)

		return
	}

	req := &SetSubnetsRequest{
		LoadBalancerArn:              arn,
		Subnets:                      subnets,
		SubnetMappings:               mappings,
		IPAddressType:                r.Form.Get("IpAddressType"),
		EnablePrefixForIpv6SourceNat: r.Form.Get("EnablePrefixForIpv6SourceNat"),
	}
	_, req.Zones = s.placeSubnets(r.Context(), subnets)

	lb, err := s.storage.SetSubnets(r.Context(), req)
	if err != nil {
		handleELBError(w, err)

		return
	}

	writeELBXMLResponse(w, XMLSetSubnetsResponse{
		Xmlns: elbXMLNS,
		Result: XMLSetSubnetsResult{
			AvailabilityZones:            convertToXMLZones(lb.AvailabilityZones),
			IPAddressType:                lb.IPAddressType,
			EnablePrefixForIpv6SourceNat: lb.EnablePrefixForIpv6SourceNat,
		},
		ResponseMetadata: XMLResponseMetadata{RequestID: uuid.New().String()},
	})
}

// SetIPAddressType handles the SetIpAddressType action.
func (s *Service) SetIPAddressType(w http.ResponseWriter, r *http.Request) {
	arn, ok := requiredMember(w, r, "LoadBalancerArn")
	if !ok {
		return
	}

	ipAddressType, ok := requiredMember(w, r, "IpAddressType")
	if !ok {
		return
	}

	lb, err := s.storage.SetIPAddressType(r.Context(), arn, ipAddressType)
	if err != nil {
		handleELBError(w, err)

		return
	}

	writeELBXMLResponse(w, XMLSetIPAddressTypeResponse{
		Xmlns:            elbXMLNS,
		Result:           XMLSetIPAddressTypeResult{IPAddressType: lb.IPAddressType},
		ResponseMetadata: XMLResponseMetadata{RequestID: uuid.New().String()},
	})
}
