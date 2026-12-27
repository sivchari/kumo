package ec2

import (
	"encoding/xml"
	"slices"
	"time"
)

// VpcEndpoint is a gateway or interface endpoint of a VPC. A gateway endpoint
// is a route in each of its route tables; an interface endpoint is a network
// interface in each of its subnets.
type VpcEndpoint struct {
	VpcEndpointID   string
	VpcID           string
	ServiceName     string
	ServiceRegion   string
	VpcEndpointType string
	PolicyDocument  string
	RouteTableIDs   []string
	SubnetIDs       []string
	Groups          []GroupIdentifier
	PrivateDNS      bool
	IPAddressType   string
	DNSRecordIPType string
	CreateTime      time.Time
	// ClientToken is the token of the creation, and RequestDigest identifies
	// its parameters.
	ClientToken   string
	RequestDigest string
	Tags          []Tag

	// NetworkInterfaceIDs are derived from the stored interfaces when the
	// endpoint is read and are not persisted.
	NetworkInterfaceIDs []string `json:"-"`
}

// clone returns a deep copy of the endpoint.
func (e *VpcEndpoint) clone() *VpcEndpoint {
	out := *e
	out.RouteTableIDs = slices.Clone(e.RouteTableIDs)
	out.SubnetIDs = slices.Clone(e.SubnetIDs)
	out.Groups = slices.Clone(e.Groups)
	out.Tags = slices.Clone(e.Tags)
	out.NetworkInterfaceIDs = slices.Clone(e.NetworkInterfaceIDs)

	return &out
}

// VpcEndpointChange is what a creation or modification asks an endpoint to
// gain, lose or set. A zero member leaves the endpoint as it is.
type VpcEndpointChange struct {
	AddRouteTableIDs       []string
	RemoveRouteTableIDs    []string
	AddSubnetIDs           []string
	RemoveSubnetIDs        []string
	AddSecurityGroupIDs    []string
	RemoveSecurityGroupIDs []string
	// SubnetIPv4 is the address asked for the interface in a subnet, by
	// subnet ID.
	SubnetIPv4      map[string]string
	PolicyDocument  string
	ResetPolicy     bool
	PrivateDNS      *bool
	IPAddressType   string
	DNSRecordIPType string
}

// CreateVpcEndpointRequest is the parsed CreateVpcEndpoint request.
type CreateVpcEndpointRequest struct {
	// Region is the region of the request, and the server's when empty.
	Region      string
	VpcID       string
	ServiceName string
	// ServiceRegion is the region hosting the service, and Region when empty.
	ServiceRegion   string
	VpcEndpointType string
	Tags            []Tag
	Change          VpcEndpointChange
	// ClientToken makes a repeat of the request return the same endpoint.
	ClientToken string `json:"-"`
}

// ModifyVpcEndpointRequest is the parsed ModifyVpcEndpoint request.
type ModifyVpcEndpointRequest struct {
	VpcEndpointID string
	Change        VpcEndpointChange
}

// PrefixList is a prefix list AWS manages for a gateway endpoint service.
type PrefixList struct {
	PrefixListID   string
	PrefixListName string
	Cidrs          []string
}

// XMLVpcEndpoint represents a VPC endpoint in XML format.
type XMLVpcEndpoint struct {
	VpcEndpointID       string                    `xml:"vpcEndpointId"`
	VpcEndpointType     string                    `xml:"vpcEndpointType"`
	VpcID               string                    `xml:"vpcId"`
	ServiceName         string                    `xml:"serviceName"`
	ServiceRegion       string                    `xml:"serviceRegion"`
	State               string                    `xml:"state"`
	PolicyDocument      string                    `xml:"policyDocument"`
	RouteTableIDs       []string                  `xml:"routeTableIdSet>item"`
	SubnetIDs           []string                  `xml:"subnetIdSet>item"`
	Groups              []XMLGroupIdentifier      `xml:"groupSet>item"`
	IPAddressType       string                    `xml:"ipAddressType,omitempty"`
	DNSOptions          *XMLVpcEndpointDNSOptions `xml:"dnsOptions,omitempty"`
	PrivateDNSEnabled   bool                      `xml:"privateDnsEnabled"`
	RequesterManaged    bool                      `xml:"requesterManaged"`
	NetworkInterfaceIDs []string                  `xml:"networkInterfaceIdSet>item"`
	DNSEntries          []XMLVpcEndpointDNSEntry  `xml:"dnsEntrySet>item"`
	CreationTimestamp   string                    `xml:"creationTimestamp"`
	TagSet              XMLTagSet                 `xml:"tagSet"`
	OwnerID             string                    `xml:"ownerId"`
}

// XMLVpcEndpointDNSOptions represents the DNS options of an endpoint.
type XMLVpcEndpointDNSOptions struct {
	DNSRecordIPType string `xml:"dnsRecordIpType"`
}

// XMLVpcEndpointDNSEntry represents a DNS name of an interface endpoint.
type XMLVpcEndpointDNSEntry struct {
	DNSName      string `xml:"dnsName"`
	HostedZoneID string `xml:"hostedZoneId"`
}

// XMLCreateVpcEndpointResponse is the XML response for CreateVpcEndpoint.
type XMLCreateVpcEndpointResponse struct {
	XMLName     xml.Name       `xml:"CreateVpcEndpointResponse"`
	Xmlns       string         `xml:"xmlns,attr"`
	RequestID   string         `xml:"requestId"`
	VpcEndpoint XMLVpcEndpoint `xml:"vpcEndpoint"`
	ClientToken string         `xml:"clientToken,omitempty"`
}

// XMLDescribeVpcEndpointsResponse is the XML response for
// DescribeVpcEndpoints.
type XMLDescribeVpcEndpointsResponse struct {
	XMLName      xml.Name         `xml:"DescribeVpcEndpointsResponse"`
	Xmlns        string           `xml:"xmlns,attr"`
	RequestID    string           `xml:"requestId"`
	VpcEndpoints []XMLVpcEndpoint `xml:"vpcEndpointSet>item"`
	NextToken    string           `xml:"nextToken,omitempty"`
}

// XMLDeleteVpcEndpointsResponse is the XML response for DeleteVpcEndpoints.
type XMLDeleteVpcEndpointsResponse struct {
	XMLName      xml.Name              `xml:"DeleteVpcEndpointsResponse"`
	Xmlns        string                `xml:"xmlns,attr"`
	RequestID    string                `xml:"requestId"`
	Unsuccessful []XMLUnsuccessfulItem `xml:"unsuccessful>item"`
}

// XMLUnsuccessfulItem names a resource a bulk request could not act on.
type XMLUnsuccessfulItem struct {
	ResourceID string               `xml:"resourceId"`
	Error      XMLUnsuccessfulError `xml:"error"`
}

// XMLUnsuccessfulError is why a bulk request could not act on a resource.
type XMLUnsuccessfulError struct {
	Code    string `xml:"code"`
	Message string `xml:"message"`
}

// XMLDescribeVpcEndpointServicesResponse is the XML response for
// DescribeVpcEndpointServices.
type XMLDescribeVpcEndpointServicesResponse struct {
	XMLName        xml.Name           `xml:"DescribeVpcEndpointServicesResponse"`
	Xmlns          string             `xml:"xmlns,attr"`
	RequestID      string             `xml:"requestId"`
	ServiceNames   []string           `xml:"serviceNameSet>item"`
	ServiceDetails []XMLServiceDetail `xml:"serviceDetailSet>item"`
	NextToken      string             `xml:"nextToken,omitempty"`
}

// XMLServiceDetail describes an endpoint service in XML format.
type XMLServiceDetail struct {
	ServiceName                     string                 `xml:"serviceName"`
	ServiceID                       string                 `xml:"serviceId"`
	ServiceType                     []XMLServiceTypeDetail `xml:"serviceType>item"`
	ServiceRegion                   string                 `xml:"serviceRegion"`
	AvailabilityZones               []string               `xml:"availabilityZoneSet>item"`
	AvailabilityZoneIDs             []string               `xml:"availabilityZoneIdSet>item"`
	Owner                           string                 `xml:"owner"`
	BaseEndpointDNSNames            []string               `xml:"baseEndpointDnsNameSet>item"`
	PrivateDNSName                  string                 `xml:"privateDnsName,omitempty"`
	PrivateDNSNames                 []XMLPrivateDNSDetails `xml:"privateDnsNameSet>item"`
	PrivateDNSNameVerificationState string                 `xml:"privateDnsNameVerificationState,omitempty"`
	VpcEndpointPolicySupported      bool                   `xml:"vpcEndpointPolicySupported"`
	AcceptanceRequired              bool                   `xml:"acceptanceRequired"`
	ManagesVpcEndpoints             bool                   `xml:"managesVpcEndpoints"`
	SupportedIPAddressTypes         []string               `xml:"supportedIpAddressTypeSet>item"`
}

// XMLServiceTypeDetail is the type of the endpoints a service takes.
type XMLServiceTypeDetail struct {
	ServiceType string `xml:"serviceType"`
}

// XMLPrivateDNSDetails is one private DNS name of an endpoint service.
type XMLPrivateDNSDetails struct {
	PrivateDNSName string `xml:"privateDnsName"`
}

// XMLDescribePrefixListsResponse is the XML response for DescribePrefixLists.
type XMLDescribePrefixListsResponse struct {
	XMLName     xml.Name        `xml:"DescribePrefixListsResponse"`
	Xmlns       string          `xml:"xmlns,attr"`
	RequestID   string          `xml:"requestId"`
	PrefixLists []XMLPrefixList `xml:"prefixListSet>item"`
	NextToken   string          `xml:"nextToken,omitempty"`
}

// XMLPrefixList represents a prefix list in XML format.
type XMLPrefixList struct {
	PrefixListID   string   `xml:"prefixListId"`
	PrefixListName string   `xml:"prefixListName"`
	Cidrs          []string `xml:"cidrSet>item"`
}
