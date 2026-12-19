package ec2

import "encoding/xml"

// XMLSecurityGroupRuleSet wraps the per-rule <item> list.
type XMLSecurityGroupRuleSet struct {
	Items []XMLSecurityGroupRule `xml:"item"`
}

// XMLSecurityGroupRule is one security group rule on the wire.
type XMLSecurityGroupRule struct {
	SecurityGroupRuleID  string                  `xml:"securityGroupRuleId"`
	GroupID              string                  `xml:"groupId"`
	GroupOwnerID         string                  `xml:"groupOwnerId"`
	IsEgress             bool                    `xml:"isEgress"`
	IPProtocol           string                  `xml:"ipProtocol"`
	FromPort             int                     `xml:"fromPort"`
	ToPort               int                     `xml:"toPort"`
	CidrIPv4             string                  `xml:"cidrIpv4,omitempty"`
	CidrIPv6             string                  `xml:"cidrIpv6,omitempty"`
	PrefixListID         string                  `xml:"prefixListId,omitempty"`
	ReferencedGroupInfo  *XMLReferencedGroupInfo `xml:"referencedGroupInfo,omitempty"`
	Description          string                  `xml:"description,omitempty"`
	TagSet               XMLTagSet               `xml:"tagSet"`
	SecurityGroupRuleArn string                  `xml:"securityGroupRuleArn"`
}

// XMLReferencedGroupInfo identifies the security group a rule references.
type XMLReferencedGroupInfo struct {
	GroupID string `xml:"groupId"`
	UserID  string `xml:"userId"`
	VpcID   string `xml:"vpcId,omitempty"`
}

// XMLRevokedSecurityGroupRuleSet wraps the per-rule <item> list.
type XMLRevokedSecurityGroupRuleSet struct {
	Items []XMLRevokedSecurityGroupRule `xml:"item"`
}

// XMLRevokedSecurityGroupRule is one revoked rule on the wire.
type XMLRevokedSecurityGroupRule struct {
	SecurityGroupRuleID string `xml:"securityGroupRuleId"`
	GroupID             string `xml:"groupId"`
	IsEgress            bool   `xml:"isEgress"`
	IPProtocol          string `xml:"ipProtocol"`
	FromPort            int    `xml:"fromPort"`
	ToPort              int    `xml:"toPort"`
	CidrIPv4            string `xml:"cidrIpv4,omitempty"`
	CidrIPv6            string `xml:"cidrIpv6,omitempty"`
	PrefixListID        string `xml:"prefixListId,omitempty"`
	ReferencedGroupID   string `xml:"referencedGroupId,omitempty"`
	Description         string `xml:"description,omitempty"`
}

// XMLDescribeSecurityGroupRulesResponse is the XML response for DescribeSecurityGroupRules.
type XMLDescribeSecurityGroupRulesResponse struct {
	XMLName              xml.Name                `xml:"DescribeSecurityGroupRulesResponse"`
	Xmlns                string                  `xml:"xmlns,attr"`
	RequestID            string                  `xml:"requestId"`
	SecurityGroupRuleSet XMLSecurityGroupRuleSet `xml:"securityGroupRuleSet"`
	NextToken            string                  `xml:"nextToken,omitempty"`
}
