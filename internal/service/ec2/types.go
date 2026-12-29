package ec2

import (
	"encoding/xml"
	"time"
)

// Instance represents an EC2 instance.
type Instance struct {
	InstanceID       string
	ImageID          string
	InstanceType     string
	State            InstanceState
	PrivateIPAddress string
	PublicIPAddress  string
	// AutoAssignPublicIP records that EC2 assigns the instance a public IPv4
	// address while it runs, so that a start after a stop assigns a new one.
	AutoAssignPublicIP bool
	SecurityGroups     []GroupIdentifier
	KeyName            string
	LaunchTime         time.Time
	Tags               []Tag
	// AvailabilityZone is empty for an instance stored before kumo tracked
	// placement; such an instance is placed in the default zone.
	AvailabilityZone string

	// The attributes ModifyInstanceAttribute sets. SourceDestCheckDisabled is
	// negated so that an instance stored before kumo tracked it keeps AWS's
	// default of checking.
	DisableAPITermination   bool
	DisableAPIStop          bool
	SourceDestCheckDisabled bool
	EbsOptimized            bool
	// UserData is the base64 text the caller supplied, kept as given.
	UserData string
	// ShutdownBehavior is stop or terminate; an instance stored before kumo
	// tracked it stops.
	ShutdownBehavior string

	// The settings RunInstances takes. A zero CPUCoreCount or CPUThreadsPerCore
	// keeps the default of the instance type; an empty CPUCredits keeps the
	// default of the instance family.
	SubnetID              string
	VpcID                 string
	MonitoringEnabled     bool
	CPUCredits            string
	CPUCoreCount          int
	CPUThreadsPerCore     int
	HibernationConfigured bool
	EnclaveEnabled        bool
	Tenancy               string
	IamInstanceProfileARN string
	Metadata              InstanceMetadata
	// RootDeviceName is the device the root volume attaches as, which the image
	// decides.
	RootDeviceName string
	// Lifecycle is "spot" for a Spot Instance and empty for an On-Demand one.
	Lifecycle string

	// ClientToken is the token of the launch, and LaunchDigest identifies its
	// parameters.
	ClientToken  string
	LaunchDigest string

	// The fields below are derived when the instance is read and not persisted.
	// BlockDeviceMappings are the volumes attached to the instance.
	BlockDeviceMappings []InstanceBlockDeviceMapping `json:"-"`
	// Architecture, PrivateDNSName and PublicDNSName come from the image, the
	// instance type and the addresses.
	Architecture   string `json:"-"`
	PrivateDNSName string `json:"-"`
	PublicDNSName  string `json:"-"`
	// LaunchIndex is the position of the instance in its reservation.
	LaunchIndex int `json:"-"`
}

// InstanceState represents the state of an instance.
type InstanceState struct {
	Code int
	Name string
}

// GroupIdentifier represents a security group.
type GroupIdentifier struct {
	GroupID   string
	GroupName string
}

// Tag represents a resource tag.
type Tag struct {
	Key   string
	Value string
	// AnyValue makes a tag named by DeleteTags match its key whatever the value.
	AnyValue bool `json:"-"`
}

// SecurityGroup represents an EC2 security group.
type SecurityGroup struct {
	GroupID      string
	GroupName    string
	Description  string
	VpcID        string
	IngressRules []IPPermission
	EgressRules  []IPPermission
	Tags         []Tag
}

// IPPermission represents an ingress or egress rule set: one protocol and
// port range granted to any number of sources. AWS stores and addresses each
// source as its own security group rule (see RuleMeta).
type IPPermission struct {
	IPProtocol       string
	FromPort         int
	ToPort           int
	IPRanges         []IPRange
	IPv6Ranges       []IPv6Range
	PrefixListIDs    []PrefixListRef
	UserIDGroupPairs []UserIDGroupPair

	// The fields below describe how the request spelled the ports. They are set
	// by request parsing, not persisted, and a zero value means the ports were
	// given as they appear in FromPort and ToPort.
	omitFromPort bool
	omitToPort   bool
	// portErr is the error for a port that was not an integer.
	portErr error
}

// RuleMeta is the identity AWS gives every source of a permission: the
// security group rule ID and the tags that hang off it. Clients never supply
// it; storage assigns it when the rule is authorized.
type RuleMeta struct {
	RuleID string `json:"ruleId,omitempty"`
	Tags   []Tag  `json:"ruleTags,omitempty"`
}

// IPRange represents an IPv4 CIDR source.
type IPRange struct {
	CidrIP      string
	Description string
	RuleMeta
}

// IPv6Range represents an IPv6 CIDR source.
type IPv6Range struct {
	CidrIPv6    string
	Description string
	RuleMeta
}

// PrefixListRef represents a managed prefix list source.
type PrefixListRef struct {
	PrefixListID string
	Description  string
	RuleMeta
}

// UserIDGroupPair represents a referenced security group source.
type UserIDGroupPair struct {
	GroupID     string
	GroupName   string
	UserID      string
	VpcID       string
	Description string
	RuleMeta
}

// SecurityGroupRule is the per-source view of a security group rule that
// DescribeSecurityGroupRules reports.
type SecurityGroupRule struct {
	RuleID       string
	ARN          string
	GroupID      string
	GroupOwnerID string
	IsEgress     bool
	IPProtocol   string
	FromPort     int
	ToPort       int
	CidrIPv4     string
	CidrIPv6     string
	PrefixListID string
	// ReferencedGroup is non-nil when the source is a security group.
	ReferencedGroup *UserIDGroupPair
	Description     string
	Tags            []Tag
}

// KeyPair represents an EC2 key pair.
type KeyPair struct {
	KeyName        string
	KeyFingerprint string
	KeyPairID      string
	KeyMaterial    string
	CreateTime     time.Time
	Tags           []Tag
	// KeyType and PublicKey are empty for a key pair stored before kumo
	// tracked them.
	KeyType   string
	PublicKey string
}

// RunInstancesRequest represents a RunInstances request.
type RunInstancesRequest struct {
	ImageID          string   `json:"ImageId"`
	InstanceType     string   `json:"InstanceType"`
	MinCount         int      `json:"MinCount"`
	MaxCount         int      `json:"MaxCount"`
	KeyName          string   `json:"KeyName,omitempty"`
	SecurityGroupIDs []string `json:"SecurityGroupIds,omitempty"`
	SecurityGroups   []string `json:"SecurityGroups,omitempty"`
	SubnetID         string   `json:"SubnetId,omitempty"`
	// PlacementAZ is Placement.AvailabilityZone.
	PlacementAZ      string `json:"Placement.AvailabilityZone,omitempty"`
	PrivateIPAddress string `json:"PrivateIpAddress,omitempty"`
	// Launch carries the parameters the JSON conversion of the form does not;
	// the handler reads them from the form.
	Launch LaunchSettings `json:"-"`
}

// TerminateInstancesRequest represents a TerminateInstances request.
type TerminateInstancesRequest struct {
	InstanceIDs []string `json:"InstanceIds"`
}

// DescribeInstancesRequest represents a DescribeInstances request.
type DescribeInstancesRequest struct {
	InstanceIDs []string `json:"InstanceIds,omitempty"`
}

// StartInstancesRequest represents a StartInstances request.
type StartInstancesRequest struct {
	InstanceIDs []string `json:"InstanceIds"`
}

// StopInstancesRequest represents a StopInstances request.
type StopInstancesRequest struct {
	InstanceIDs []string `json:"InstanceIds"`
}

// CreateSecurityGroupRequest represents a CreateSecurityGroup request.
type CreateSecurityGroupRequest struct {
	GroupName        string `json:"GroupName"`
	GroupDescription string `json:"GroupDescription"`
	VpcID            string `json:"VpcId,omitempty"`
}

// DeleteSecurityGroupRequest represents a DeleteSecurityGroup request.
type DeleteSecurityGroupRequest struct {
	GroupID   string `json:"GroupId,omitempty"`
	GroupName string `json:"GroupName,omitempty"`
}

// AuthorizeSecurityGroupIngressRequest represents an AuthorizeSecurityGroupIngress request.
type AuthorizeSecurityGroupIngressRequest struct {
	GroupID       string         `json:"GroupId,omitempty"`
	GroupName     string         `json:"GroupName,omitempty"`
	IPPermissions []IPPermission `json:"IPPermissions"`
}

// AuthorizeSecurityGroupEgressRequest represents an AuthorizeSecurityGroupEgress request.
type AuthorizeSecurityGroupEgressRequest struct {
	GroupID       string         `json:"GroupId"`
	IPPermissions []IPPermission `json:"IPPermissions"`
}

// CreateKeyPairRequest represents a CreateKeyPair request.
type CreateKeyPairRequest struct {
	KeyName string `json:"KeyName"`
	KeyType string `json:"KeyType,omitempty"`
}

// DeleteKeyPairRequest represents a DeleteKeyPair request.
type DeleteKeyPairRequest struct {
	KeyName   string `json:"KeyName,omitempty"`
	KeyPairID string `json:"KeyPairId,omitempty"`
}

// DescribeKeyPairsRequest represents a DescribeKeyPairs request.
type DescribeKeyPairsRequest struct {
	KeyNames         []string `json:"KeyNames,omitempty"`
	KeyPairIDs       []string `json:"KeyPairIds,omitempty"`
	IncludePublicKey bool     `json:"IncludePublicKey,omitempty"`
}

// XML Response types for EC2.

// XMLRunInstancesResponse is the XML response for RunInstances.
type XMLRunInstancesResponse struct {
	XMLName       xml.Name        `xml:"RunInstancesResponse"`
	Xmlns         string          `xml:"xmlns,attr"`
	RequestID     string          `xml:"requestId"`
	ReservationID string          `xml:"reservationId"`
	OwnerID       string          `xml:"ownerId"`
	InstancesSet  XMLInstancesSet `xml:"instancesSet"`
}

// XMLInstancesSet contains a list of instances.
type XMLInstancesSet struct {
	Items []XMLInstance `xml:"item"`
}

// XMLInstance represents an instance in XML format.
type XMLInstance struct {
	InstanceID       string           `xml:"instanceId"`
	ImageID          string           `xml:"imageId"`
	AmiLaunchIndex   int              `xml:"amiLaunchIndex"`
	InstanceType     string           `xml:"instanceType"`
	Lifecycle        string           `xml:"instanceLifecycle,omitempty"`
	InstanceState    XMLInstanceState `xml:"instanceState"`
	PrivateIPAddress string           `xml:"privateIpAddress,omitempty"`
	IPAddress        string           `xml:"ipAddress,omitempty"`
	KeyName          string           `xml:"keyName,omitempty"`
	LaunchTime       string           `xml:"launchTime"`
	Placement        XMLPlacement     `xml:"placement"`
	SourceDestCheck  bool             `xml:"sourceDestCheck"`
	EbsOptimized     bool             `xml:"ebsOptimized"`
	GroupSet         XMLGroupSet      `xml:"groupSet"`
	// BlockDeviceMapping is omitted while no volume is attached.
	BlockDeviceMapping *XMLInstanceBlockDeviceSet `xml:"blockDeviceMapping,omitempty"`

	PrivateDNSName     string     `xml:"privateDnsName"`
	DNSName            string     `xml:"dnsName"`
	Architecture       string     `xml:"architecture"`
	RootDeviceType     string     `xml:"rootDeviceType"`
	RootDeviceName     string     `xml:"rootDeviceName"`
	VirtualizationType string     `xml:"virtualizationType"`
	Hypervisor         string     `xml:"hypervisor"`
	EnaSupport         bool       `xml:"enaSupport"`
	SriovNetSupport    string     `xml:"sriovNetSupport,omitempty"`
	SubnetID           string     `xml:"subnetId,omitempty"`
	VpcID              string     `xml:"vpcId,omitempty"`
	TagSet             XMLTagSet  `xml:"tagSet"`
	Monitoring         XMLMonitor `xml:"monitoring"`

	IamInstanceProfile    *XMLIamInstanceProfile   `xml:"iamInstanceProfile,omitempty"`
	CPUOptions            *XMLCPUOptions           `xml:"cpuOptions,omitempty"`
	HibernationOptions    XMLConfigured            `xml:"hibernationOptions"`
	EnclaveOptions        XMLEnabled               `xml:"enclaveOptions"`
	MetadataOptions       XMLMetadataOptions       `xml:"metadataOptions"`
	MaintenanceOptions    XMLMaintenanceOptions    `xml:"maintenanceOptions"`
	PrivateDNSNameOptions XMLPrivateDNSNameOptions `xml:"privateDnsNameOptions"`
	CapacityReservation   XMLCapacityReservation   `xml:"capacityReservationSpecification"`
}

// XMLPlacement is the placement of an instance.
type XMLPlacement struct {
	AvailabilityZone string `xml:"availabilityZone"`
	GroupName        string `xml:"groupName"`
	Tenancy          string `xml:"tenancy"`
}

// XMLMonitor is the monitoring state of an instance.
type XMLMonitor struct {
	State string `xml:"state"`
}

// XMLIamInstanceProfile is the instance profile an instance runs with.
type XMLIamInstanceProfile struct {
	Arn string `xml:"arn"`
	ID  string `xml:"id"`
}

// XMLCPUOptions are the CPU options of an instance.
type XMLCPUOptions struct {
	CoreCount      int `xml:"coreCount"`
	ThreadsPerCore int `xml:"threadsPerCore"`
}

// XMLConfigured is a feature that is configured or not.
type XMLConfigured struct {
	Configured bool `xml:"configured"`
}

// XMLEnabled is a feature that is enabled or not.
type XMLEnabled struct {
	Enabled bool `xml:"enabled"`
}

// XMLMetadataOptions are the instance metadata options of an instance.
type XMLMetadataOptions struct {
	State                   string `xml:"state"`
	HTTPTokens              string `xml:"httpTokens"`
	HTTPPutResponseHopLimit int    `xml:"httpPutResponseHopLimit"`
	HTTPEndpoint            string `xml:"httpEndpoint"`
	HTTPProtocolIPv6        string `xml:"httpProtocolIpv6"`
	InstanceMetadataTags    string `xml:"instanceMetadataTags"`
}

// XMLMaintenanceOptions are the maintenance options of an instance.
type XMLMaintenanceOptions struct {
	AutoRecovery string `xml:"autoRecovery"`
}

// XMLPrivateDNSNameOptions are the private DNS name options of an instance.
type XMLPrivateDNSNameOptions struct {
	HostnameType                    string `xml:"hostnameType"`
	EnableResourceNameDNSARecord    bool   `xml:"enableResourceNameDnsARecord"`
	EnableResourceNameDNSAAAARecord bool   `xml:"enableResourceNameDnsAAAARecord"`
}

// XMLCapacityReservation is the capacity reservation an instance targets.
type XMLCapacityReservation struct {
	CapacityReservationPreference string `xml:"capacityReservationPreference"`
}

// XMLInstanceState represents the state of an instance in XML format.
type XMLInstanceState struct {
	Code int    `xml:"code"`
	Name string `xml:"name"`
}

// XMLGroupSet contains a list of security groups.
type XMLGroupSet struct {
	Items []XMLGroupIdentifier `xml:"item"`
}

// XMLGroupIdentifier represents a security group in XML format.
type XMLGroupIdentifier struct {
	GroupID   string `xml:"groupId"`
	GroupName string `xml:"groupName"`
}

// XMLTerminateInstancesResponse is the XML response for TerminateInstances.
type XMLTerminateInstancesResponse struct {
	XMLName      xml.Name                  `xml:"TerminateInstancesResponse"`
	Xmlns        string                    `xml:"xmlns,attr"`
	RequestID    string                    `xml:"requestId"`
	InstancesSet XMLInstanceStateChangeSet `xml:"instancesSet"`
}

// XMLInstanceStateChangeSet contains a list of instance state changes.
type XMLInstanceStateChangeSet struct {
	Items []XMLInstanceStateChange `xml:"item"`
}

// XMLInstanceStateChange represents an instance state change in XML format.
type XMLInstanceStateChange struct {
	InstanceID    string           `xml:"instanceId"`
	CurrentState  XMLInstanceState `xml:"currentState"`
	PreviousState XMLInstanceState `xml:"previousState"`
}

// XMLDescribeInstancesResponse is the XML response for DescribeInstances.
type XMLDescribeInstancesResponse struct {
	XMLName        xml.Name          `xml:"DescribeInstancesResponse"`
	Xmlns          string            `xml:"xmlns,attr"`
	RequestID      string            `xml:"requestId"`
	ReservationSet XMLReservationSet `xml:"reservationSet"`
	NextToken      string            `xml:"nextToken,omitempty"`
}

// XMLReservationSet contains a list of reservations.
type XMLReservationSet struct {
	Items []XMLReservation `xml:"item"`
}

// XMLReservation represents a reservation in XML format.
type XMLReservation struct {
	ReservationID string          `xml:"reservationId"`
	OwnerID       string          `xml:"ownerId"`
	InstancesSet  XMLInstancesSet `xml:"instancesSet"`
}

// XMLStartInstancesResponse is the XML response for StartInstances.
type XMLStartInstancesResponse struct {
	XMLName      xml.Name                  `xml:"StartInstancesResponse"`
	Xmlns        string                    `xml:"xmlns,attr"`
	RequestID    string                    `xml:"requestId"`
	InstancesSet XMLInstanceStateChangeSet `xml:"instancesSet"`
}

// XMLStopInstancesResponse is the XML response for StopInstances.
type XMLStopInstancesResponse struct {
	XMLName      xml.Name                  `xml:"StopInstancesResponse"`
	Xmlns        string                    `xml:"xmlns,attr"`
	RequestID    string                    `xml:"requestId"`
	InstancesSet XMLInstanceStateChangeSet `xml:"instancesSet"`
}

// XMLCreateSecurityGroupResponse is the XML response for CreateSecurityGroup.
type XMLCreateSecurityGroupResponse struct {
	XMLName   xml.Name   `xml:"CreateSecurityGroupResponse"`
	Xmlns     string     `xml:"xmlns,attr"`
	RequestID string     `xml:"requestId"`
	Return    bool       `xml:"return"`
	GroupID   string     `xml:"groupId"`
	TagSet    *XMLTagSet `xml:"tagSet,omitempty"`
}

// XMLDeleteSecurityGroupResponse is the XML response for DeleteSecurityGroup.
type XMLDeleteSecurityGroupResponse struct {
	XMLName   xml.Name `xml:"DeleteSecurityGroupResponse"`
	Xmlns     string   `xml:"xmlns,attr"`
	RequestID string   `xml:"requestId"`
	Return    bool     `xml:"return"`
}

// XMLAuthorizeSecurityGroupIngressResponse is the XML response for AuthorizeSecurityGroupIngress.
type XMLAuthorizeSecurityGroupIngressResponse struct {
	XMLName              xml.Name                `xml:"AuthorizeSecurityGroupIngressResponse"`
	Xmlns                string                  `xml:"xmlns,attr"`
	RequestID            string                  `xml:"requestId"`
	Return               bool                    `xml:"return"`
	SecurityGroupRuleSet XMLSecurityGroupRuleSet `xml:"securityGroupRuleSet"`
}

// XMLRevokeSecurityGroupIngressResponse is the XML response for RevokeSecurityGroupIngress.
type XMLRevokeSecurityGroupIngressResponse struct {
	XMLName                     xml.Name                       `xml:"RevokeSecurityGroupIngressResponse"`
	Xmlns                       string                         `xml:"xmlns,attr"`
	RequestID                   string                         `xml:"requestId"`
	Return                      bool                           `xml:"return"`
	UnknownIPPermissionSet      *XMLIPPermissionSet            `xml:"unknownIpPermissionSet,omitempty"`
	RevokedSecurityGroupRuleSet XMLRevokedSecurityGroupRuleSet `xml:"revokedSecurityGroupRuleSet"`
}

// XMLAuthorizeSecurityGroupEgressResponse is the XML response for AuthorizeSecurityGroupEgress.
type XMLAuthorizeSecurityGroupEgressResponse struct {
	XMLName              xml.Name                `xml:"AuthorizeSecurityGroupEgressResponse"`
	Xmlns                string                  `xml:"xmlns,attr"`
	RequestID            string                  `xml:"requestId"`
	Return               bool                    `xml:"return"`
	SecurityGroupRuleSet XMLSecurityGroupRuleSet `xml:"securityGroupRuleSet"`
}

// XMLRevokeSecurityGroupEgressResponse is the XML response for RevokeSecurityGroupEgress.
type XMLRevokeSecurityGroupEgressResponse struct {
	XMLName                     xml.Name                       `xml:"RevokeSecurityGroupEgressResponse"`
	Xmlns                       string                         `xml:"xmlns,attr"`
	RequestID                   string                         `xml:"requestId"`
	Return                      bool                           `xml:"return"`
	UnknownIPPermissionSet      *XMLIPPermissionSet            `xml:"unknownIpPermissionSet,omitempty"`
	RevokedSecurityGroupRuleSet XMLRevokedSecurityGroupRuleSet `xml:"revokedSecurityGroupRuleSet"`
}

// DescribeSecurityGroupsRequest carries the optional GroupId / GroupName
// filters; an empty pair returns every SG.
type DescribeSecurityGroupsRequest struct {
	GroupIDs   []string `json:"GroupIds,omitempty"`
	GroupNames []string `json:"GroupNames,omitempty"`
}

// XMLDescribeSecurityGroupsResponse is the AWS Query wire shape: a
// securityGroupInfo container of <item> elements.
type XMLDescribeSecurityGroupsResponse struct {
	XMLName           xml.Name             `xml:"DescribeSecurityGroupsResponse"`
	Xmlns             string               `xml:"xmlns,attr"`
	RequestID         string               `xml:"requestId"`
	SecurityGroupInfo XMLSecurityGroupInfo `xml:"securityGroupInfo"`
	NextToken         string               `xml:"nextToken,omitempty"`
}

// XMLSecurityGroupInfo wraps the per-SG <item> list.
type XMLSecurityGroupInfo struct {
	Items []XMLSecurityGroup `xml:"item"`
}

// XMLSecurityGroup is one SG on the wire. Field names use the
// lowercase-camel form AWS publishes for the legacy EC2 XML protocol.
type XMLSecurityGroup struct {
	OwnerID             string             `xml:"ownerId"`
	GroupID             string             `xml:"groupId"`
	GroupName           string             `xml:"groupName"`
	GroupDescription    string             `xml:"groupDescription"`
	VpcID               string             `xml:"vpcId,omitempty"`
	IPPermissions       XMLIPPermissionSet `xml:"ipPermissions"`
	IPPermissionsEgress XMLIPPermissionSet `xml:"ipPermissionsEgress"`
	TagSet              XMLTagSet          `xml:"tagSet"`
}

// XMLIPPermissionSet is a list of IP permissions.
type XMLIPPermissionSet struct {
	Items []XMLIPPermission `xml:"item"`
}

// XMLIPPermission is one ingress / egress rule on the wire.
type XMLIPPermission struct {
	IPProtocol string `xml:"ipProtocol"`
	// FromPort and ToPort are omitted for the all-traffic protocol, as AWS does.
	FromPort      *int                `xml:"fromPort,omitempty"`
	ToPort        *int                `xml:"toPort,omitempty"`
	IPRanges      XMLIPRanges         `xml:"ipRanges"`
	IPv6Ranges    XMLIPv6Ranges       `xml:"ipv6Ranges"`
	PrefixListIDs XMLPrefixListIDs    `xml:"prefixListIds"`
	Groups        XMLUserIDGroupPairs `xml:"groups"`
}

// XMLIPv6Ranges wraps the per-IPv6-CIDR <item> list.
type XMLIPv6Ranges struct {
	Items []XMLIPv6Range `xml:"item"`
}

// XMLIPv6Range is one IPv6 CIDR entry.
type XMLIPv6Range struct {
	CidrIPv6    string `xml:"cidrIpv6"`
	Description string `xml:"description,omitempty"`
}

// XMLPrefixListIDs wraps the per-prefix-list <item> list.
type XMLPrefixListIDs struct {
	Items []XMLPrefixListID `xml:"item"`
}

// XMLPrefixListID is one prefix list entry.
type XMLPrefixListID struct {
	PrefixListID string `xml:"prefixListId"`
	Description  string `xml:"description,omitempty"`
}

// XMLUserIDGroupPairs wraps the per-referenced-group <item> list.
type XMLUserIDGroupPairs struct {
	Items []XMLUserIDGroupPair `xml:"item"`
}

// XMLUserIDGroupPair is one referenced security group entry.
type XMLUserIDGroupPair struct {
	GroupID     string `xml:"groupId"`
	UserID      string `xml:"userId"`
	VpcID       string `xml:"vpcId,omitempty"`
	Description string `xml:"description,omitempty"`
}

// XMLIPRanges wraps the per-CIDR <item> list.
type XMLIPRanges struct {
	Items []XMLIPRange `xml:"item"`
}

// XMLIPRange is one CIDR entry.
type XMLIPRange struct {
	CidrIP      string `xml:"cidrIp"`
	Description string `xml:"description,omitempty"`
}

// XMLCreateKeyPairResponse is the XML response for CreateKeyPair.
type XMLCreateKeyPairResponse struct {
	XMLName        xml.Name `xml:"CreateKeyPairResponse"`
	Xmlns          string   `xml:"xmlns,attr"`
	RequestID      string   `xml:"requestId"`
	KeyName        string   `xml:"keyName"`
	KeyFingerprint string   `xml:"keyFingerprint"`
	KeyMaterial    string   `xml:"keyMaterial"`
	KeyPairID      string   `xml:"keyPairId"`
	// TagSet is omitted while the key pair has no tags.
	TagSet *XMLTagSet `xml:"tagSet,omitempty"`
}

// XMLDeleteKeyPairResponse is the XML response for DeleteKeyPair.
type XMLDeleteKeyPairResponse struct {
	XMLName   xml.Name `xml:"DeleteKeyPairResponse"`
	Xmlns     string   `xml:"xmlns,attr"`
	RequestID string   `xml:"requestId"`
	Return    bool     `xml:"return"`
}

// XMLDescribeKeyPairsResponse is the XML response for DescribeKeyPairs.
type XMLDescribeKeyPairsResponse struct {
	XMLName   xml.Name      `xml:"DescribeKeyPairsResponse"`
	Xmlns     string        `xml:"xmlns,attr"`
	RequestID string        `xml:"requestId"`
	KeySet    XMLKeyPairSet `xml:"keySet"`
}

// XMLKeyPairSet contains a list of key pairs.
type XMLKeyPairSet struct {
	Items []XMLKeyPairInfo `xml:"item"`
}

// XMLKeyPairInfo represents a key pair in XML format.
type XMLKeyPairInfo struct {
	KeyName        string `xml:"keyName"`
	KeyFingerprint string `xml:"keyFingerprint"`
	KeyPairID      string `xml:"keyPairId"`
	KeyType        string `xml:"keyType,omitempty"`
	// TagSet is omitted while the key pair has no tags.
	TagSet     *XMLTagSet `xml:"tagSet,omitempty"`
	PublicKey  string     `xml:"publicKey,omitempty"`
	CreateTime string     `xml:"createTime,omitempty"`
}

// XMLErrorResponse is the XML error response for EC2.
type XMLErrorResponse struct {
	XMLName   xml.Name  `xml:"Response"`
	Errors    XMLErrors `xml:"Errors"`
	RequestID string    `xml:"RequestID"`
}

// XMLErrors contains a list of errors.
type XMLErrors struct {
	Error XMLError `xml:"Error"`
}

// XMLError represents an error in XML format.
type XMLError struct {
	Code    string `xml:"Code"`
	Message string `xml:"Message"`
}

// Error represents an EC2 error.
type Error struct {
	Code    string
	Message string
}

// Error implements the error interface.
func (e *Error) Error() string {
	return e.Code + ": " + e.Message
}

// VPC Domain Types

// Vpc represents a VPC.
type Vpc struct {
	VpcID              string
	CidrBlock          string
	State              string
	IsDefault          bool
	InstanceTenancy    string
	EnableDNSHostnames bool
	EnableDNSSupport   bool
	Tags               []Tag
	// CidrBlockAssociations are the IPv4 blocks of the VPC, CidrBlock first.
	CidrBlockAssociations []VpcCidrBlockAssociation
}

// VpcAttributeUpdates carries optional VPC attribute changes. nil pointers
// mean "leave as-is" since AWS modifies one attribute per call.
type VpcAttributeUpdates struct {
	EnableDNSHostnames *bool
	EnableDNSSupport   *bool
}

// SubnetAttributeUpdates is the subnet equivalent.
type SubnetAttributeUpdates struct {
	MapPublicIPOnLaunch         *bool
	AssignIPv6AddressOnCreation *bool
}

// Subnet represents a subnet.
type Subnet struct {
	SubnetID                string
	VpcID                   string
	CidrBlock               string
	AvailabilityZone        string
	AvailableIPAddressCount int
	State                   string
	MapPublicIPOnLaunch     bool
	// AssignIPv6AddressOnCreation is stored and reported only: kumo gives
	// no IPv6 addresses.
	AssignIPv6AddressOnCreation bool
	Tags                        []Tag
}

// AvailabilityZoneID is the ID of the zone the subnet is in.
func (s *Subnet) AvailabilityZoneID() string {
	ids := zoneIDValues(s.AvailabilityZone)
	if len(ids) == 0 {
		return ""
	}

	return ids[0]
}

// InternetGateway represents an internet gateway.
type InternetGateway struct {
	InternetGatewayID string
	Attachments       []InternetGatewayAttachment
	Tags              []Tag
}

// InternetGatewayAttachment represents an attachment of an internet gateway to a VPC.
type InternetGatewayAttachment struct {
	VpcID string
	State string
}

// RouteTable represents a route table.
type RouteTable struct {
	RouteTableID string
	VpcID        string
	Routes       []Route
	Associations []RouteTableAssociation
	Tags         []Tag
}

// Route represents a route in a route table.
type Route struct {
	// A route has one of DestinationCidrBlock, DestinationIPv6CidrBlock and
	// DestinationPrefixListID.
	DestinationCidrBlock     string
	DestinationIPv6CidrBlock string
	RouteTarget
	State  string
	Origin string
	// DestinationPrefixListID is the destination of the routes of gateway
	// endpoints and of routes created with a prefix list.
	DestinationPrefixListID string
}

// RouteTarget is where a route sends traffic, named by the ID of one resource.
// kumo keeps the ID it is given without looking the resource up.
type RouteTarget struct {
	GatewayID                   string `json:"GatewayId,omitempty"                   xml:"gatewayId,omitempty"`
	NatGatewayID                string `json:"NatGatewayId,omitempty"                xml:"natGatewayId,omitempty"`
	InstanceID                  string `json:"InstanceId,omitempty"                  xml:"instanceId,omitempty"`
	NetworkInterfaceID          string `json:"NetworkInterfaceId,omitempty"          xml:"networkInterfaceId,omitempty"`
	TransitGatewayID            string `json:"TransitGatewayId,omitempty"            xml:"transitGatewayId,omitempty"`
	VpcPeeringConnectionID      string `json:"VpcPeeringConnectionId,omitempty"      xml:"vpcPeeringConnectionId,omitempty"`
	EgressOnlyInternetGatewayID string `json:"EgressOnlyInternetGatewayId,omitempty" xml:"egressOnlyInternetGatewayId,omitempty"`
	LocalGatewayID              string `json:"LocalGatewayId,omitempty"              xml:"localGatewayId,omitempty"`
	CarrierGatewayID            string `json:"CarrierGatewayId,omitempty"            xml:"carrierGatewayId,omitempty"`
	CoreNetworkARN              string `json:"CoreNetworkArn,omitempty"              xml:"coreNetworkArn,omitempty"`
	OdbNetworkARN               string `json:"OdbNetworkArn,omitempty"               xml:"odbNetworkArn,omitempty"`
}

// RouteTableAssociation represents an association between a route table and a subnet.
type RouteTableAssociation struct {
	RouteTableAssociationID string
	RouteTableID            string
	SubnetID                string
	Main                    bool
}

// NatGateway represents a NAT gateway.
type NatGateway struct {
	NatGatewayID     string
	SubnetID         string
	VpcID            string
	State            string
	ConnectivityType string
	AllocationID     string
	Tags             []Tag
	// DeleteTime is the zero time until the gateway is deleted.
	DeleteTime time.Time
	// NetworkInterfaceID and PrivateIPAddress are those of the gateway's
	// interface in its subnet. A deleted gateway keeps them.
	NetworkInterfaceID string
	PrivateIPAddress   string
	// PublicIP and AssociationID describe the Elastic IP address of a public
	// gateway. Only a described gateway has them.
	PublicIP      string `json:"-"`
	AssociationID string `json:"-"`
}

// VPC Request Types

// CreateVpcRequest represents a CreateVpc request.
type CreateVpcRequest struct {
	CidrBlock       string `json:"CidrBlock"`
	InstanceTenancy string `json:"InstanceTenancy,omitempty"`
}

// DeleteVpcRequest represents a DeleteVpc request.
type DeleteVpcRequest struct {
	VpcID string `json:"VpcId"`
}

// DescribeVpcsRequest represents a DescribeVpcs request.
type DescribeVpcsRequest struct {
	VpcIDs []string `json:"VpcIds,omitempty"`
}

// CreateSubnetRequest represents a CreateSubnet request.
type CreateSubnetRequest struct {
	VpcID              string `json:"VpcId"`
	CidrBlock          string `json:"CidrBlock"`
	AvailabilityZone   string `json:"AvailabilityZone,omitempty"`
	AvailabilityZoneID string `json:"AvailabilityZoneId,omitempty"`
	// Region is the region of the request, and the server's when empty.
	Region string `json:"-"`
}

// DeleteSubnetRequest represents a DeleteSubnet request.
type DeleteSubnetRequest struct {
	SubnetID string `json:"SubnetId"`
}

// DescribeSubnetsRequest represents a DescribeSubnets request.
type DescribeSubnetsRequest struct {
	SubnetIDs []string `json:"SubnetIds,omitempty"`
}

// CreateInternetGatewayRequest represents a CreateInternetGateway request.
type CreateInternetGatewayRequest struct{}

// AttachInternetGatewayRequest represents an AttachInternetGateway request.
type AttachInternetGatewayRequest struct {
	InternetGatewayID string `json:"InternetGatewayId"`
	VpcID             string `json:"VpcId"`
}

// CreateRouteTableRequest represents a CreateRouteTable request.
type CreateRouteTableRequest struct {
	VpcID string `json:"VpcId"`
}

// CreateRouteRequest represents a CreateRoute request.
type CreateRouteRequest struct {
	RouteTableID             string `json:"RouteTableId"`
	DestinationCidrBlock     string `json:"DestinationCidrBlock"`
	DestinationIPv6CidrBlock string `json:"DestinationIpv6CidrBlock,omitempty"`
	// DestinationPrefixListID may name a prefix list that kumo does not hold,
	// as it does not emulate those that customers manage.
	DestinationPrefixListID string `json:"DestinationPrefixListId,omitempty"`
	RouteTargetParameters
}

// RouteTargetParameters is the target parameters of CreateRoute and
// ReplaceRoute.
type RouteTargetParameters struct {
	RouteTarget
	// VpcEndpointID is reported as the gateway of the route.
	VpcEndpointID string `json:"VpcEndpointId,omitempty"`
}

// AssociateRouteTableRequest represents an AssociateRouteTable request.
type AssociateRouteTableRequest struct {
	RouteTableID string `json:"RouteTableId"`
	SubnetID     string `json:"SubnetId"`
}

// CreateNatGatewayRequest represents a CreateNatGateway request.
type CreateNatGatewayRequest struct {
	SubnetID         string `json:"SubnetId"`
	AllocationID     string `json:"AllocationId,omitempty"`
	ConnectivityType string `json:"ConnectivityType,omitempty"`
	PrivateIPAddress string `json:"PrivateIpAddress,omitempty"`
}

// VPC XML Response Types

// XMLCreateVpcResponse is the XML response for CreateVpc.
type XMLCreateVpcResponse struct {
	XMLName   xml.Name `xml:"CreateVpcResponse"`
	Xmlns     string   `xml:"xmlns,attr"`
	RequestID string   `xml:"requestId"`
	Vpc       XMLVpc   `xml:"vpc"`
}

// XMLVpc represents a VPC in XML format.
type XMLVpc struct {
	VpcID           string    `xml:"vpcId"`
	CidrBlock       string    `xml:"cidrBlock"`
	State           string    `xml:"state"`
	IsDefault       bool      `xml:"isDefault"`
	InstanceTenancy string    `xml:"instanceTenancy"`
	TagSet          XMLTagSet `xml:"tagSet"`

	CidrBlockAssociationSet XMLVpcCidrBlockAssociationSet `xml:"cidrBlockAssociationSet"`
}

// XMLTagSet contains a list of tags.
type XMLTagSet struct {
	Items []XMLTag `xml:"item"`
}

// XMLTag represents a tag in XML format.
type XMLTag struct {
	Key   string `xml:"key"`
	Value string `xml:"value"`
}

// XMLDeleteVpcResponse is the XML response for DeleteVpc.
type XMLDeleteVpcResponse struct {
	XMLName   xml.Name `xml:"DeleteVpcResponse"`
	Xmlns     string   `xml:"xmlns,attr"`
	RequestID string   `xml:"requestId"`
	Return    bool     `xml:"return"`
}

// XMLDescribeVpcsResponse is the XML response for DescribeVpcs.
type XMLDescribeVpcsResponse struct {
	XMLName   xml.Name  `xml:"DescribeVpcsResponse"`
	Xmlns     string    `xml:"xmlns,attr"`
	RequestID string    `xml:"requestId"`
	VpcSet    XMLVpcSet `xml:"vpcSet"`
	NextToken string    `xml:"nextToken,omitempty"`
}

// XMLVpcSet contains a list of VPCs.
type XMLVpcSet struct {
	Items []XMLVpc `xml:"item"`
}

// XMLCreateSubnetResponse is the XML response for CreateSubnet.
type XMLCreateSubnetResponse struct {
	XMLName   xml.Name  `xml:"CreateSubnetResponse"`
	Xmlns     string    `xml:"xmlns,attr"`
	RequestID string    `xml:"requestId"`
	Subnet    XMLSubnet `xml:"subnet"`
}

// XMLSubnet represents a subnet in XML format.
type XMLSubnet struct {
	SubnetID                    string    `xml:"subnetId"`
	VpcID                       string    `xml:"vpcId"`
	CidrBlock                   string    `xml:"cidrBlock"`
	AvailabilityZone            string    `xml:"availabilityZone"`
	AvailabilityZoneID          string    `xml:"availabilityZoneId"`
	AvailableIPAddressCount     int       `xml:"availableIpAddressCount"`
	State                       string    `xml:"state"`
	MapPublicIPOnLaunch         bool      `xml:"mapPublicIpOnLaunch"`
	AssignIPv6AddressOnCreation bool      `xml:"assignIpv6AddressOnCreation"`
	TagSet                      XMLTagSet `xml:"tagSet"`
}

// XMLDeleteSubnetResponse is the XML response for DeleteSubnet.
type XMLDeleteSubnetResponse struct {
	XMLName   xml.Name `xml:"DeleteSubnetResponse"`
	Xmlns     string   `xml:"xmlns,attr"`
	RequestID string   `xml:"requestId"`
	Return    bool     `xml:"return"`
}

// XMLDescribeSubnetsResponse is the XML response for DescribeSubnets.
type XMLDescribeSubnetsResponse struct {
	XMLName   xml.Name     `xml:"DescribeSubnetsResponse"`
	Xmlns     string       `xml:"xmlns,attr"`
	RequestID string       `xml:"requestId"`
	SubnetSet XMLSubnetSet `xml:"subnetSet"`
	NextToken string       `xml:"nextToken,omitempty"`
}

// XMLSubnetSet contains a list of subnets.
type XMLSubnetSet struct {
	Items []XMLSubnet `xml:"item"`
}

// XMLCreateInternetGatewayResponse is the XML response for CreateInternetGateway.
type XMLCreateInternetGatewayResponse struct {
	XMLName         xml.Name           `xml:"CreateInternetGatewayResponse"`
	Xmlns           string             `xml:"xmlns,attr"`
	RequestID       string             `xml:"requestId"`
	InternetGateway XMLInternetGateway `xml:"internetGateway"`
}

// XMLInternetGateway represents an internet gateway in XML format.
type XMLInternetGateway struct {
	InternetGatewayID string                          `xml:"internetGatewayId"`
	AttachmentSet     XMLInternetGatewayAttachmentSet `xml:"attachmentSet"`
	TagSet            XMLTagSet                       `xml:"tagSet"`
}

// XMLInternetGatewayAttachmentSet contains a list of internet gateway attachments.
type XMLInternetGatewayAttachmentSet struct {
	Items []XMLInternetGatewayAttachment `xml:"item"`
}

// XMLInternetGatewayAttachment represents an internet gateway attachment in XML format.
type XMLInternetGatewayAttachment struct {
	VpcID string `xml:"vpcId"`
	State string `xml:"state"`
}

// XMLAttachInternetGatewayResponse is the XML response for AttachInternetGateway.
type XMLAttachInternetGatewayResponse struct {
	XMLName   xml.Name `xml:"AttachInternetGatewayResponse"`
	Xmlns     string   `xml:"xmlns,attr"`
	RequestID string   `xml:"requestId"`
	Return    bool     `xml:"return"`
}

// XMLCreateRouteTableResponse is the XML response for CreateRouteTable.
type XMLCreateRouteTableResponse struct {
	XMLName    xml.Name      `xml:"CreateRouteTableResponse"`
	Xmlns      string        `xml:"xmlns,attr"`
	RequestID  string        `xml:"requestId"`
	RouteTable XMLRouteTable `xml:"routeTable"`
}

// XMLRouteTable represents a route table in XML format.
type XMLRouteTable struct {
	RouteTableID   string                      `xml:"routeTableId"`
	VpcID          string                      `xml:"vpcId"`
	RouteSet       XMLRouteSet                 `xml:"routeSet"`
	AssociationSet XMLRouteTableAssociationSet `xml:"associationSet"`
	TagSet         XMLTagSet                   `xml:"tagSet"`
}

// XMLRouteSet contains a list of routes.
type XMLRouteSet struct {
	Items []XMLRoute `xml:"item"`
}

// XMLRoute represents a route in XML format.
type XMLRoute struct {
	DestinationCidrBlock     string `xml:"destinationCidrBlock,omitempty"`
	DestinationIPv6CidrBlock string `xml:"destinationIpv6CidrBlock,omitempty"`
	RouteTarget
	State                   string `xml:"state"`
	Origin                  string `xml:"origin"`
	DestinationPrefixListID string `xml:"destinationPrefixListId,omitempty"`
}

// XMLRouteTableAssociationSet contains a list of route table associations.
type XMLRouteTableAssociationSet struct {
	Items []XMLRouteTableAssociation `xml:"item"`
}

// XMLRouteTableAssociation represents a route table association in XML format.
type XMLRouteTableAssociation struct {
	RouteTableAssociationID string `xml:"routeTableAssociationId"`
	RouteTableID            string `xml:"routeTableId"`
	SubnetID                string `xml:"subnetId,omitempty"`
	Main                    bool   `xml:"main"`

	AssociationState XMLRouteTableAssociationState `xml:"associationState"`
}

// XMLCreateRouteResponse is the XML response for CreateRoute.
type XMLCreateRouteResponse struct {
	XMLName   xml.Name `xml:"CreateRouteResponse"`
	Xmlns     string   `xml:"xmlns,attr"`
	RequestID string   `xml:"requestId"`
	Return    bool     `xml:"return"`
}

// XMLAssociateRouteTableResponse is the XML response for AssociateRouteTable.
type XMLAssociateRouteTableResponse struct {
	XMLName       xml.Name `xml:"AssociateRouteTableResponse"`
	Xmlns         string   `xml:"xmlns,attr"`
	RequestID     string   `xml:"requestId"`
	AssociationID string   `xml:"associationId"`

	AssociationState XMLRouteTableAssociationState `xml:"associationState"`
}

// XMLCreateNatGatewayResponse is the XML response for CreateNatGateway.
type XMLCreateNatGatewayResponse struct {
	XMLName    xml.Name      `xml:"CreateNatGatewayResponse"`
	Xmlns      string        `xml:"xmlns,attr"`
	RequestID  string        `xml:"requestId"`
	NatGateway XMLNatGateway `xml:"natGateway"`
}

// XMLNatGateway represents a NAT gateway in XML format.
type XMLNatGateway struct {
	NatGatewayID     string    `xml:"natGatewayId"`
	SubnetID         string    `xml:"subnetId"`
	VpcID            string    `xml:"vpcId"`
	State            string    `xml:"state"`
	ConnectivityType string    `xml:"connectivityType"`
	DeleteTime       string    `xml:"deleteTime,omitempty"`
	TagSet           XMLTagSet `xml:"tagSet"`

	NatGatewayAddressSet XMLNatGatewayAddressSet `xml:"natGatewayAddressSet"`
}

// XMLNatGatewayAddressSet is the list of addresses of a NAT gateway.
type XMLNatGatewayAddressSet struct {
	Items []XMLNatGatewayAddress `xml:"item"`
}

// XMLNatGatewayAddress represents an address of a NAT gateway in XML format.
type XMLNatGatewayAddress struct {
	AllocationID       string `xml:"allocationId,omitempty"`
	AssociationID      string `xml:"associationId,omitempty"`
	IsPrimary          bool   `xml:"isPrimary"`
	NetworkInterfaceID string `xml:"networkInterfaceId"`
	PrivateIP          string `xml:"privateIp"`
	PublicIP           string `xml:"publicIp,omitempty"`
	Status             string `xml:"status"`
}

// DescribeInternetGatewaysRequest represents a DescribeInternetGateways request.
type DescribeInternetGatewaysRequest struct {
	InternetGatewayIDs []string `json:"InternetGatewayIds,omitempty"`
}

// DescribeRouteTablesRequest represents a DescribeRouteTables request.
type DescribeRouteTablesRequest struct {
	RouteTableIDs []string `json:"RouteTableIds,omitempty"`
}

// DescribeNatGatewaysRequest represents a DescribeNatGateways request.
type DescribeNatGatewaysRequest struct {
	NatGatewayIDs []string `json:"NatGatewayIds,omitempty"`
}

// XMLDescribeInternetGatewaysResponse is the XML response for DescribeInternetGateways.
type XMLDescribeInternetGatewaysResponse struct {
	XMLName            xml.Name              `xml:"DescribeInternetGatewaysResponse"`
	Xmlns              string                `xml:"xmlns,attr"`
	RequestID          string                `xml:"requestId"`
	InternetGatewaySet XMLInternetGatewaySet `xml:"internetGatewaySet"`
	NextToken          string                `xml:"nextToken,omitempty"`
}

// XMLInternetGatewaySet contains a list of internet gateways.
type XMLInternetGatewaySet struct {
	Items []XMLInternetGateway `xml:"item"`
}

// XMLDescribeRouteTablesResponse is the XML response for DescribeRouteTables.
type XMLDescribeRouteTablesResponse struct {
	XMLName       xml.Name         `xml:"DescribeRouteTablesResponse"`
	Xmlns         string           `xml:"xmlns,attr"`
	RequestID     string           `xml:"requestId"`
	RouteTableSet XMLRouteTableSet `xml:"routeTableSet"`
	NextToken     string           `xml:"nextToken,omitempty"`
}

// XMLRouteTableSet contains a list of route tables.
type XMLRouteTableSet struct {
	Items []XMLRouteTable `xml:"item"`
}

// XMLDescribeNatGatewaysResponse is the XML response for DescribeNatGateways.
type XMLDescribeNatGatewaysResponse struct {
	XMLName       xml.Name         `xml:"DescribeNatGatewaysResponse"`
	Xmlns         string           `xml:"xmlns,attr"`
	RequestID     string           `xml:"requestId"`
	NatGatewaySet XMLNatGatewaySet `xml:"natGatewaySet"`
	NextToken     string           `xml:"nextToken,omitempty"`
}

// XMLNatGatewaySet contains a list of NAT gateways.
type XMLNatGatewaySet struct {
	Items []XMLNatGateway `xml:"item"`
}

// TagDescription represents a tag association with a resource.
type TagDescription struct {
	ResourceID   string
	ResourceType string
	Key          string
	Value        string
}

// CreateTagsRequest represents a CreateTags request.
type CreateTagsRequest struct {
	Resources []string
	Tags      []Tag
}

// DeleteTagsRequest represents a DeleteTags request.
type DeleteTagsRequest struct {
	Resources []string
	// Tags lists the tags to remove. An empty slice removes all tags from the
	// listed resources. A tag with an empty Value removes the tag for any value.
	Tags []Tag
}

// DescribeTagsRequest represents a DescribeTags request.
type DescribeTagsRequest struct {
	// Filters are the EC2 tag filters: resource-id, resource-type, key, value,
	// tag:<key>, tag-key and tag-value.
	Filters map[string][]string
}

// XMLCreateTagsResponse is the XML response for CreateTags.
type XMLCreateTagsResponse struct {
	XMLName   xml.Name `xml:"CreateTagsResponse"`
	Xmlns     string   `xml:"xmlns,attr"`
	RequestID string   `xml:"requestId"`
	Return    bool     `xml:"return"`
}

// XMLDeleteTagsResponse is the XML response for DeleteTags.
type XMLDeleteTagsResponse struct {
	XMLName   xml.Name `xml:"DeleteTagsResponse"`
	Xmlns     string   `xml:"xmlns,attr"`
	RequestID string   `xml:"requestId"`
	Return    bool     `xml:"return"`
}

// XMLDescribeTagsResponse is the XML response for DescribeTags.
type XMLDescribeTagsResponse struct {
	XMLName   xml.Name             `xml:"DescribeTagsResponse"`
	Xmlns     string               `xml:"xmlns,attr"`
	RequestID string               `xml:"requestId"`
	TagSet    XMLTagDescriptionSet `xml:"tagSet"`
	NextToken string               `xml:"nextToken,omitempty"`
}

// XMLTagDescriptionSet contains a list of tag descriptions.
type XMLTagDescriptionSet struct {
	Items []XMLTagDescription `xml:"item"`
}

// XMLTagDescription represents a tag description in XML format.
type XMLTagDescription struct {
	ResourceID   string `xml:"resourceId"`
	ResourceType string `xml:"resourceType"`
	Key          string `xml:"key"`
	Value        string `xml:"value"`
}

// DeleteInternetGatewayRequest represents a DeleteInternetGateway request.
type DeleteInternetGatewayRequest struct {
	InternetGatewayID string `json:"InternetGatewayId"`
}

// XMLDetachInternetGatewayResponse is the XML response for DetachInternetGateway.
type XMLDetachInternetGatewayResponse struct {
	XMLName   xml.Name `xml:"DetachInternetGatewayResponse"`
	Xmlns     string   `xml:"xmlns,attr"`
	RequestID string   `xml:"requestId"`
	Return    bool     `xml:"return"`
}

// XMLDeleteInternetGatewayResponse is the XML response for DeleteInternetGateway.
type XMLDeleteInternetGatewayResponse struct {
	XMLName   xml.Name `xml:"DeleteInternetGatewayResponse"`
	Xmlns     string   `xml:"xmlns,attr"`
	RequestID string   `xml:"requestId"`
	Return    bool     `xml:"return"`
}

// XMLDescribeNetworkInterfacesResponse is the XML response for DescribeNetworkInterfaces.
type XMLDescribeNetworkInterfacesResponse struct {
	XMLName             xml.Name               `xml:"DescribeNetworkInterfacesResponse"`
	Xmlns               string                 `xml:"xmlns,attr"`
	RequestID           string                 `xml:"requestId"`
	NetworkInterfaceSet XMLNetworkInterfaceSet `xml:"networkInterfaceSet"`
	NextToken           string                 `xml:"nextToken,omitempty"`
}

// XMLNetworkInterfaceSet wraps the network interface members.
type XMLNetworkInterfaceSet struct {
	Items []XMLNetworkInterface `xml:"item"`
}

// XMLNetworkInterface is a single network interface description.
type XMLNetworkInterface struct {
	NetworkInterfaceID    string                          `xml:"networkInterfaceId"`
	SubnetID              string                          `xml:"subnetId,omitempty"`
	VpcID                 string                          `xml:"vpcId,omitempty"`
	AvailabilityZone      string                          `xml:"availabilityZone,omitempty"`
	Description           string                          `xml:"description,omitempty"`
	OwnerID               string                          `xml:"ownerId,omitempty"`
	RequesterManaged      bool                            `xml:"requesterManaged"`
	Status                string                          `xml:"status,omitempty"`
	MacAddress            string                          `xml:"macAddress,omitempty"`
	PrivateIPAddress      string                          `xml:"privateIpAddress,omitempty"`
	PrivateDNSName        string                          `xml:"privateDnsName,omitempty"`
	SourceDestCheck       bool                            `xml:"sourceDestCheck"`
	GroupSet              XMLGroupSet                     `xml:"groupSet"`
	Association           *XMLNetworkInterfaceAssociation `xml:"association,omitempty"`
	TagSet                XMLTagSet                       `xml:"tagSet"`
	PrivateIPAddressesSet XMLNetworkInterfacePrivateIPSet `xml:"privateIpAddressesSet"`
	InterfaceType         string                          `xml:"interfaceType,omitempty"`
}

// XMLDescribeRegionsResponse is the XML response for DescribeRegions.
type XMLDescribeRegionsResponse struct {
	XMLName    xml.Name     `xml:"DescribeRegionsResponse"`
	Xmlns      string       `xml:"xmlns,attr"`
	RequestID  string       `xml:"requestId"`
	RegionInfo XMLRegionSet `xml:"regionInfo"`
}

// XMLRegionSet wraps the region members.
type XMLRegionSet struct {
	Items []XMLRegion `xml:"item"`
}

// XMLRegion is a single region description.
type XMLRegion struct {
	OptInStatus    string `xml:"optInStatus"`
	RegionName     string `xml:"regionName"`
	RegionEndpoint string `xml:"regionEndpoint"`
}

// XMLDescribeAvailabilityZonesResponse is the XML response for DescribeAvailabilityZones.
type XMLDescribeAvailabilityZonesResponse struct {
	XMLName              xml.Name                `xml:"DescribeAvailabilityZonesResponse"`
	Xmlns                string                  `xml:"xmlns,attr"`
	RequestID            string                  `xml:"requestId"`
	AvailabilityZoneInfo XMLAvailabilityZoneInfo `xml:"availabilityZoneInfo"`
}

// XMLAvailabilityZoneInfo wraps the availability zone members.
type XMLAvailabilityZoneInfo struct {
	Items []XMLAvailabilityZone `xml:"item"`
}

// XMLAvailabilityZone is a single availability zone description.
type XMLAvailabilityZone struct {
	ZoneName           string                    `xml:"zoneName"`
	ZoneState          string                    `xml:"zoneState"`
	OptInStatus        string                    `xml:"optInStatus"`
	MessageSet         XMLAvailabilityZoneMsgSet `xml:"messageSet"`
	RegionName         string                    `xml:"regionName"`
	ZoneID             string                    `xml:"zoneId"`
	GroupName          string                    `xml:"groupName"`
	NetworkBorderGroup string                    `xml:"networkBorderGroup"`
	ZoneType           string                    `xml:"zoneType"`
}

// XMLAvailabilityZoneMsgSet wraps the availability zone messages. kumo never
// reports any, so it always serializes empty.
type XMLAvailabilityZoneMsgSet struct {
	Items []XMLAvailabilityZoneMessage `xml:"item"`
}

// XMLAvailabilityZoneMessage is a single availability zone message.
type XMLAvailabilityZoneMessage struct {
	Message string `xml:"message"`
}
