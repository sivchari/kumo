package ec2

import "encoding/xml"

// Address is an Elastic IP address allocated to the account.
type Address struct {
	AllocationID       string
	PublicIP           string
	Domain             string
	PublicIPv4Pool     string
	NetworkBorderGroup string
	// AssociationID is empty while the address is not associated.
	AssociationID           string
	InstanceID              string
	NetworkInterfaceID      string
	NetworkInterfaceOwnerID string
	PrivateIPAddress        string
	Tags                    []Tag
}

// AllocateAddressRequest is the parsed AllocateAddress request.
type AllocateAddressRequest struct {
	Domain             string
	PublicIPv4Pool     string
	NetworkBorderGroup string
	Tags               []Tag
}

// AssociateAddressRequest is the parsed AssociateAddress request.
type AssociateAddressRequest struct {
	AllocationID       string
	PublicIP           string
	InstanceID         string
	NetworkInterfaceID string
	PrivateIPAddress   string
	// AllowReassociation is nil when the request did not set it.
	AllowReassociation *bool
}

// XMLAllocateAddressResponse is the XML response for AllocateAddress.
type XMLAllocateAddressResponse struct {
	XMLName            xml.Name `xml:"AllocateAddressResponse"`
	Xmlns              string   `xml:"xmlns,attr"`
	RequestID          string   `xml:"requestId"`
	PublicIP           string   `xml:"publicIp"`
	AllocationID       string   `xml:"allocationId"`
	PublicIPv4Pool     string   `xml:"publicIpv4Pool"`
	NetworkBorderGroup string   `xml:"networkBorderGroup"`
	Domain             string   `xml:"domain"`
}

// XMLReleaseAddressResponse is the XML response for ReleaseAddress.
type XMLReleaseAddressResponse struct {
	XMLName   xml.Name `xml:"ReleaseAddressResponse"`
	Xmlns     string   `xml:"xmlns,attr"`
	RequestID string   `xml:"requestId"`
	Return    bool     `xml:"return"`
}

// XMLAssociateAddressResponse is the XML response for AssociateAddress.
type XMLAssociateAddressResponse struct {
	XMLName       xml.Name `xml:"AssociateAddressResponse"`
	Xmlns         string   `xml:"xmlns,attr"`
	RequestID     string   `xml:"requestId"`
	Return        bool     `xml:"return"`
	AssociationID string   `xml:"associationId"`
}

// XMLDisassociateAddressResponse is the XML response for DisassociateAddress.
type XMLDisassociateAddressResponse struct {
	XMLName   xml.Name `xml:"DisassociateAddressResponse"`
	Xmlns     string   `xml:"xmlns,attr"`
	RequestID string   `xml:"requestId"`
	Return    bool     `xml:"return"`
}

// XMLDescribeAddressesResponse is the XML response for DescribeAddresses.
type XMLDescribeAddressesResponse struct {
	XMLName      xml.Name        `xml:"DescribeAddressesResponse"`
	Xmlns        string          `xml:"xmlns,attr"`
	RequestID    string          `xml:"requestId"`
	AddressesSet XMLAddressesSet `xml:"addressesSet"`
}

// XMLDescribeAddressesAttributeResponse is the XML response for DescribeAddressesAttribute.
type XMLDescribeAddressesAttributeResponse struct {
	XMLName    xml.Name               `xml:"DescribeAddressesAttributeResponse"`
	Xmlns      string                 `xml:"xmlns,attr"`
	RequestID  string                 `xml:"requestId"`
	AddressSet XMLAddressAttributeSet `xml:"addressSet"`
	NextToken  string                 `xml:"nextToken,omitempty"`
}

// XMLAddressAttributeSet wraps the address attribute members.
type XMLAddressAttributeSet struct {
	Items []XMLAddressAttribute `xml:"item"`
}

// XMLAddressAttribute is the attributes of one Elastic IP address. kumo has no
// reverse DNS records, so the pointer record members never appear.
type XMLAddressAttribute struct {
	PublicIP     string `xml:"publicIp"`
	AllocationID string `xml:"allocationId"`
}

// XMLAddressesSet wraps the address members.
type XMLAddressesSet struct {
	Items []XMLAddress `xml:"item"`
}

// XMLAddress is a single Elastic IP address description.
type XMLAddress struct {
	InstanceID              string    `xml:"instanceId,omitempty"`
	PublicIP                string    `xml:"publicIp"`
	AllocationID            string    `xml:"allocationId"`
	AssociationID           string    `xml:"associationId,omitempty"`
	Domain                  string    `xml:"domain"`
	NetworkInterfaceID      string    `xml:"networkInterfaceId,omitempty"`
	NetworkInterfaceOwnerID string    `xml:"networkInterfaceOwnerId,omitempty"`
	PrivateIPAddress        string    `xml:"privateIpAddress,omitempty"`
	TagSet                  XMLTagSet `xml:"tagSet"`
	PublicIPv4Pool          string    `xml:"publicIpv4Pool"`
	NetworkBorderGroup      string    `xml:"networkBorderGroup"`
}
