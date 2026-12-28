package ec2

import "encoding/xml"

// NetworkInterface is an elastic network interface.
type NetworkInterface struct {
	NetworkInterfaceID string
	SubnetID           string
	VpcID              string
	AvailabilityZone   string
	Description        string
	OwnerID            string
	Status             string
	MacAddress         string
	PrivateIPAddress   string
	InterfaceType      string
	SourceDestCheck    bool
	Groups             []GroupIdentifier
	Tags               []Tag
	// VpcEndpointID names the VPC endpoint that owns the interface, and only
	// that endpoint deletes it.
	VpcEndpointID string
	// NatGatewayID names the NAT gateway that owns the interface, and only
	// deleting that gateway deletes it.
	NatGatewayID string

	// Association is the Elastic IP address bound to the interface. It is
	// derived from the stored addresses when the interface is read and is not
	// persisted.
	Association *Address `json:"-"`
}

// CreateNetworkInterfaceRequest is the parsed CreateNetworkInterface request.
type CreateNetworkInterfaceRequest struct {
	SubnetID         string
	Description      string
	PrivateIPAddress string
	InterfaceType    string
	SecurityGroupIDs []string
	Tags             []Tag
}

// XMLCreateNetworkInterfaceResponse is the XML response for CreateNetworkInterface.
type XMLCreateNetworkInterfaceResponse struct {
	XMLName          xml.Name            `xml:"CreateNetworkInterfaceResponse"`
	Xmlns            string              `xml:"xmlns,attr"`
	RequestID        string              `xml:"requestId"`
	NetworkInterface XMLNetworkInterface `xml:"networkInterface"`
}

// XMLDeleteNetworkInterfaceResponse is the XML response for DeleteNetworkInterface.
type XMLDeleteNetworkInterfaceResponse struct {
	XMLName   xml.Name `xml:"DeleteNetworkInterfaceResponse"`
	Xmlns     string   `xml:"xmlns,attr"`
	RequestID string   `xml:"requestId"`
	Return    bool     `xml:"return"`
}

// XMLNetworkInterfacePrivateIPSet wraps the private IP address members.
type XMLNetworkInterfacePrivateIPSet struct {
	Items []XMLNetworkInterfacePrivateIP `xml:"item"`
}

// XMLNetworkInterfacePrivateIP is a private IPv4 address of an interface.
type XMLNetworkInterfacePrivateIP struct {
	PrivateIPAddress string                          `xml:"privateIpAddress"`
	PrivateDNSName   string                          `xml:"privateDnsName"`
	Primary          bool                            `xml:"primary"`
	Association      *XMLNetworkInterfaceAssociation `xml:"association,omitempty"`
}

// XMLNetworkInterfaceAssociation describes the Elastic IP address of an interface.
type XMLNetworkInterfaceAssociation struct {
	PublicIP      string `xml:"publicIp"`
	IPOwnerID     string `xml:"ipOwnerId"`
	AllocationID  string `xml:"allocationId"`
	AssociationID string `xml:"associationId"`
}
