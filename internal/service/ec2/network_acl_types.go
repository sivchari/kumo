package ec2

import (
	"encoding/xml"
	"slices"
)

// NetworkACL is a network ACL of a VPC. kumo keeps its rules and the subnets
// associated with it, and filters no traffic.
type NetworkACL struct {
	NetworkACLID string
	VpcID        string
	IsDefault    bool
	Entries      []NetworkACLEntry
	Associations []NetworkACLAssociation
	Tags         []Tag
	// ClientToken is the token of the creation, and RequestDigest identifies
	// its parameters.
	ClientToken   string
	RequestDigest string
}

// NetworkACLOption sets an optional attribute of a network ACL to create.
type NetworkACLOption func(*NetworkACL)

// WithNetworkACLClientToken makes a repeat of the creation return the network
// ACL of the first one.
func WithNetworkACLClientToken(token string) NetworkACLOption {
	return func(a *NetworkACL) { a.ClientToken = token }
}

// clone returns a copy of the network ACL. The port ranges and ICMP types of
// the entries are shared, as they are never changed in place.
func (a *NetworkACL) clone() *NetworkACL {
	out := *a
	out.Entries = slices.Clone(a.Entries)
	out.Associations = slices.Clone(a.Associations)
	out.Tags = slices.Clone(a.Tags)

	return &out
}

// NetworkACLEntry is a rule of a network ACL, identified by its number and
// direction.
type NetworkACLEntry struct {
	RuleNumber int
	Egress     bool
	// Protocol is a protocol number, or "-1" for all protocols.
	Protocol      string
	RuleAction    string
	CidrBlock     string
	IPv6CidrBlock string
	PortRange     *NetworkACLPortRange
	ICMPTypeCode  *NetworkACLICMPTypeCode
}

// NetworkACLPortRange is the ports a TCP or UDP rule applies to.
type NetworkACLPortRange struct {
	From int `xml:"from"`
	To   int `xml:"to"`
}

// NetworkACLICMPTypeCode is the ICMP type and code an ICMP rule applies to.
type NetworkACLICMPTypeCode struct {
	Code int `xml:"code"`
	Type int `xml:"type"`
}

// NetworkACLAssociation is the association of a subnet with a network ACL.
type NetworkACLAssociation struct {
	NetworkACLAssociationID string
	NetworkACLID            string
	SubnetID                string
}

// XMLNetworkACL represents a network ACL in XML format.
type XMLNetworkACL struct {
	NetworkACLID   string                      `xml:"networkAclId"`
	VpcID          string                      `xml:"vpcId"`
	IsDefault      bool                        `xml:"default"`
	EntrySet       XMLNetworkACLEntrySet       `xml:"entrySet"`
	AssociationSet XMLNetworkACLAssociationSet `xml:"associationSet"`
	TagSet         XMLTagSet                   `xml:"tagSet"`
	OwnerID        string                      `xml:"ownerId"`
}

// XMLNetworkACLEntrySet contains a list of network ACL entries.
type XMLNetworkACLEntrySet struct {
	Items []XMLNetworkACLEntry `xml:"item"`
}

// XMLNetworkACLEntry represents a network ACL entry in XML format.
type XMLNetworkACLEntry struct {
	RuleNumber    int                     `xml:"ruleNumber"`
	Protocol      string                  `xml:"protocol"`
	RuleAction    string                  `xml:"ruleAction"`
	Egress        bool                    `xml:"egress"`
	CidrBlock     string                  `xml:"cidrBlock,omitempty"`
	IPv6CidrBlock string                  `xml:"ipv6CidrBlock,omitempty"`
	ICMPTypeCode  *NetworkACLICMPTypeCode `xml:"icmpTypeCode,omitempty"`
	PortRange     *NetworkACLPortRange    `xml:"portRange,omitempty"`
}

// XMLNetworkACLAssociationSet contains a list of network ACL associations.
type XMLNetworkACLAssociationSet struct {
	Items []XMLNetworkACLAssociation `xml:"item"`
}

// XMLNetworkACLAssociation represents a network ACL association in XML format.
type XMLNetworkACLAssociation struct {
	NetworkACLAssociationID string `xml:"networkAclAssociationId"`
	NetworkACLID            string `xml:"networkAclId"`
	SubnetID                string `xml:"subnetId"`
}

// XMLCreateNetworkACLResponse is the XML response for CreateNetworkAcl.
type XMLCreateNetworkACLResponse struct {
	XMLName     xml.Name      `xml:"CreateNetworkAclResponse"`
	Xmlns       string        `xml:"xmlns,attr"`
	RequestID   string        `xml:"requestId"`
	NetworkACL  XMLNetworkACL `xml:"networkAcl"`
	ClientToken string        `xml:"clientToken,omitempty"`
}

// XMLDescribeNetworkACLsResponse is the XML response for DescribeNetworkAcls.
type XMLDescribeNetworkACLsResponse struct {
	XMLName       xml.Name         `xml:"DescribeNetworkAclsResponse"`
	Xmlns         string           `xml:"xmlns,attr"`
	RequestID     string           `xml:"requestId"`
	NetworkACLSet XMLNetworkACLSet `xml:"networkAclSet"`
	NextToken     string           `xml:"nextToken,omitempty"`
}

// XMLNetworkACLSet contains a list of network ACLs.
type XMLNetworkACLSet struct {
	Items []XMLNetworkACL `xml:"item"`
}

// XMLReplaceNetworkACLAssociationResponse is the XML response for
// ReplaceNetworkAclAssociation.
type XMLReplaceNetworkACLAssociationResponse struct {
	XMLName          xml.Name `xml:"ReplaceNetworkAclAssociationResponse"`
	Xmlns            string   `xml:"xmlns,attr"`
	RequestID        string   `xml:"requestId"`
	NewAssociationID string   `xml:"newAssociationId"`
}
