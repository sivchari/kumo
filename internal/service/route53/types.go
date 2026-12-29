package route53

import "encoding/xml"

const xmlns = "https://route53.amazonaws.com/doc/2013-04-01/"

// HostedZone represents a Route 53 hosted zone.
type HostedZone struct {
	ID              string `xml:"Id"`
	Name            string `xml:"Name"`
	CallerReference string `xml:"CallerReference"`
	// Config is always returned: the Terraform AWS provider's data source
	// reads it without checking that it is there.
	Config                 HostedZoneConfig `xml:"Config"`
	ResourceRecordSetCount int64            `xml:"ResourceRecordSetCount"`
	// VPCs are the VPCs of a private zone. Responses carry them outside the
	// zone.
	VPCs []VPC `xml:"-"`
}

// HostedZoneConfig represents the configuration for a hosted zone.
type HostedZoneConfig struct {
	Comment     string `xml:"Comment,omitempty"`
	PrivateZone bool   `xml:"PrivateZone"`
}

// ResourceRecordSet represents a DNS record set.
type ResourceRecordSet struct {
	Name                 string                `xml:"Name"`
	Type                 string                `xml:"Type"`
	TTL                  *int64                `xml:"TTL,omitempty"`
	ResourceRecords      []ResourceRecord      `xml:"ResourceRecords>ResourceRecord,omitempty"`
	AliasTarget          *AliasTarget          `xml:"AliasTarget,omitempty"`
	SetIdentifier        string                `xml:"SetIdentifier,omitempty"`
	Weight               *int64                `xml:"Weight,omitempty"`
	Region               string                `xml:"Region,omitempty"`
	Failover             string                `xml:"Failover,omitempty"`
	HealthCheckID        string                `xml:"HealthCheckId,omitempty"`
	MultiValueAnswer     *bool                 `xml:"MultiValueAnswer,omitempty"`
	GeoLocation          *GeoLocation          `xml:"GeoLocation,omitempty"`
	GeoProximityLocation *GeoProximityLocation `xml:"GeoProximityLocation,omitempty"`
	CidrRoutingConfig    *CidrRoutingConfig    `xml:"CidrRoutingConfig,omitempty"`
	AZAffinity           *AZAffinity           `xml:"AZAffinity,omitempty"`
}

// GeoLocation is the location a geolocation record set answers for.
type GeoLocation struct {
	ContinentCode   string `xml:"ContinentCode,omitempty"`
	CountryCode     string `xml:"CountryCode,omitempty"`
	SubdivisionCode string `xml:"SubdivisionCode,omitempty"`
}

// GeoProximityLocation is where the resource of a geoproximity record set is.
type GeoProximityLocation struct {
	AWSRegion      string       `xml:"AWSRegion,omitempty"`
	Bias           *int64       `xml:"Bias,omitempty"`
	Coordinates    *Coordinates `xml:"Coordinates,omitempty"`
	LocalZoneGroup string       `xml:"LocalZoneGroup,omitempty"`
}

// Coordinates is a position of a geoproximity record set.
type Coordinates struct {
	Latitude  string `xml:"Latitude"`
	Longitude string `xml:"Longitude"`
}

// CidrRoutingConfig links a record set to a location of a CIDR collection.
type CidrRoutingConfig struct {
	CollectionID string `xml:"CollectionId"`
	LocationName string `xml:"LocationName"`
}

// AZAffinity is the location an AZ-affinity record set answers for.
type AZAffinity struct {
	LocationID   string `xml:"LocationId"`
	LocationType string `xml:"LocationType"`
}

// ResourceRecord represents a single resource record value.
type ResourceRecord struct {
	Value string `xml:"Value"`
}

// AliasTarget represents an alias target for a record set.
type AliasTarget struct {
	HostedZoneID         string `xml:"HostedZoneId"`
	DNSName              string `xml:"DNSName"`
	EvaluateTargetHealth bool   `xml:"EvaluateTargetHealth"`
}

// The actions of a change.
const (
	actionCreate = "CREATE"
	actionDelete = "DELETE"
	actionUpsert = "UPSERT"
)

// Change represents a change to a resource record set.
type Change struct {
	Action            string            `xml:"Action"`
	ResourceRecordSet ResourceRecordSet `xml:"ResourceRecordSet"`
}

// ChangeBatch represents a batch of changes.
type ChangeBatch struct {
	Comment string   `xml:"Comment,omitempty"`
	Changes []Change `xml:"Changes>Change"`
}

// ChangeInfo represents information about a change.
type ChangeInfo struct {
	ID          string `xml:"Id"`
	Status      string `xml:"Status"`
	SubmittedAt string `xml:"SubmittedAt"`
	Comment     string `xml:"Comment,omitempty"`
}

// DelegationSet represents the name servers for a hosted zone.
type DelegationSet struct {
	NameServers []string `xml:"NameServers>NameServer"`
}

// CreateHostedZoneRequest represents a request to create a hosted zone.
type CreateHostedZoneRequest struct {
	XMLName          xml.Name          `xml:"CreateHostedZoneRequest"`
	Name             string            `xml:"Name"`
	CallerReference  string            `xml:"CallerReference"`
	HostedZoneConfig *HostedZoneConfig `xml:"HostedZoneConfig,omitempty"`
	// VPC is named only for a private hosted zone.
	VPC *VPC `xml:"VPC,omitempty"`
	// DelegationSetID names a reusable delegation set, none of which exists.
	DelegationSetID string `xml:"DelegationSetId,omitempty"`
}

// VPC names the VPC of a private hosted zone.
type VPC struct {
	VPCID     string `xml:"VPCId"`
	VPCRegion string `xml:"VPCRegion"`
}

// config returns the configuration of the zone the request creates, which is
// private when the request names a VPC.
func (r *CreateHostedZoneRequest) config() HostedZoneConfig {
	var config HostedZoneConfig
	if r.HostedZoneConfig != nil {
		config = *r.HostedZoneConfig
	}

	config.PrivateZone = config.PrivateZone || r.VPC != nil

	return config
}

// CreateHostedZoneResponse represents a response to create hosted zone. A
// private zone has no delegation set.
type CreateHostedZoneResponse struct {
	XMLName       xml.Name       `xml:"CreateHostedZoneResponse"`
	XMLNS         string         `xml:"xmlns,attr"`
	HostedZone    HostedZone     `xml:"HostedZone"`
	ChangeInfo    ChangeInfo     `xml:"ChangeInfo"`
	DelegationSet *DelegationSet `xml:"DelegationSet,omitempty"`
	VPC           *VPC           `xml:"VPC,omitempty"`
	Location      string         `xml:"Location,omitempty"`
}

// UpdateHostedZoneCommentRequest is the body of UpdateHostedZoneComment.
type UpdateHostedZoneCommentRequest struct {
	XMLName xml.Name `xml:"UpdateHostedZoneCommentRequest"`
	Comment string   `xml:"Comment,omitempty"`
}

// UpdateHostedZoneCommentResponse is the response to UpdateHostedZoneComment.
type UpdateHostedZoneCommentResponse struct {
	XMLName    xml.Name   `xml:"UpdateHostedZoneCommentResponse"`
	XMLNS      string     `xml:"xmlns,attr"`
	HostedZone HostedZone `xml:"HostedZone"`
}

// GetHostedZoneResponse represents a response to get hosted zone.
type GetHostedZoneResponse struct {
	XMLName       xml.Name       `xml:"GetHostedZoneResponse"`
	XMLNS         string         `xml:"xmlns,attr"`
	HostedZone    HostedZone     `xml:"HostedZone"`
	DelegationSet *DelegationSet `xml:"DelegationSet,omitempty"`
	VPCs          *VPCList       `xml:"VPCs,omitempty"`
}

// VPCList is the VPCs element of GetHostedZone.
type VPCList struct {
	VPC []VPC `xml:"VPC"`
}

// HostedZoneVPCRequest is the body of AssociateVPCWithHostedZone and
// DisassociateVPCFromHostedZone, whose elements differ only in name.
type HostedZoneVPCRequest struct {
	Comment string `xml:"Comment,omitempty"`
	VPC     *VPC   `xml:"VPC"`
}

// AssociateVPCResponse is the response of AssociateVPCWithHostedZone.
type AssociateVPCResponse struct {
	XMLName    xml.Name   `xml:"AssociateVPCWithHostedZoneResponse"`
	XMLNS      string     `xml:"xmlns,attr"`
	ChangeInfo ChangeInfo `xml:"ChangeInfo"`
}

// DisassociateVPCResponse is the response of DisassociateVPCFromHostedZone.
type DisassociateVPCResponse struct {
	XMLName    xml.Name   `xml:"DisassociateVPCFromHostedZoneResponse"`
	XMLNS      string     `xml:"xmlns,attr"`
	ChangeInfo ChangeInfo `xml:"ChangeInfo"`
}

// ListHostedZonesByVPCResponse is the response of ListHostedZonesByVPC.
type ListHostedZonesByVPCResponse struct {
	XMLName             xml.Name            `xml:"ListHostedZonesByVPCResponse"`
	XMLNS               string              `xml:"xmlns,attr"`
	HostedZoneSummaries []HostedZoneSummary `xml:"HostedZoneSummaries>HostedZoneSummary"`
	MaxItems            string              `xml:"MaxItems"`
	NextToken           string              `xml:"NextToken,omitempty"`
}

// HostedZoneSummary is a zone as ListHostedZonesByVPC lists it.
type HostedZoneSummary struct {
	HostedZoneID string          `xml:"HostedZoneId"`
	Name         string          `xml:"Name"`
	Owner        HostedZoneOwner `xml:"Owner"`
}

// HostedZoneOwner names the account that owns a zone.
type HostedZoneOwner struct {
	OwningAccount string `xml:"OwningAccount"`
}

// ListHostedZonesResponse represents a response to list hosted zones.
type ListHostedZonesResponse struct {
	XMLName     xml.Name     `xml:"ListHostedZonesResponse"`
	XMLNS       string       `xml:"xmlns,attr"`
	HostedZones []HostedZone `xml:"HostedZones>HostedZone"`
	Marker      string       `xml:"Marker,omitempty"`
	IsTruncated bool         `xml:"IsTruncated"`
	NextMarker  string       `xml:"NextMarker,omitempty"`
	MaxItems    string       `xml:"MaxItems"`
}

// GetHostedZoneCountResponse is the response of GetHostedZoneCount.
type GetHostedZoneCountResponse struct {
	XMLName         xml.Name `xml:"GetHostedZoneCountResponse"`
	XMLNS           string   `xml:"xmlns,attr"`
	HostedZoneCount int      `xml:"HostedZoneCount"`
}

// ListHostedZonesByNameResponse represents a response to list hosted zones
// by name (used by the AWS data source aws_route53_zone among others).
type ListHostedZonesByNameResponse struct {
	XMLName          xml.Name     `xml:"ListHostedZonesByNameResponse"`
	XMLNS            string       `xml:"xmlns,attr"`
	HostedZones      []HostedZone `xml:"HostedZones>HostedZone"`
	DNSName          string       `xml:"DNSName,omitempty"`
	HostedZoneID     string       `xml:"HostedZoneId,omitempty"`
	IsTruncated      bool         `xml:"IsTruncated"`
	NextDNSName      string       `xml:"NextDNSName,omitempty"`
	NextHostedZoneID string       `xml:"NextHostedZoneId,omitempty"`
	MaxItems         string       `xml:"MaxItems"`
}

// DeleteHostedZoneResponse represents a response to delete hosted zone.
type DeleteHostedZoneResponse struct {
	XMLName    xml.Name   `xml:"DeleteHostedZoneResponse"`
	XMLNS      string     `xml:"xmlns,attr"`
	ChangeInfo ChangeInfo `xml:"ChangeInfo"`
}

// ChangeResourceRecordSetsRequest represents a request to change record sets.
type ChangeResourceRecordSetsRequest struct {
	XMLName     xml.Name    `xml:"ChangeResourceRecordSetsRequest"`
	ChangeBatch ChangeBatch `xml:"ChangeBatch"`
}

// ChangeResourceRecordSetsResponse represents a response to change record sets.
type ChangeResourceRecordSetsResponse struct {
	XMLName    xml.Name   `xml:"ChangeResourceRecordSetsResponse"`
	XMLNS      string     `xml:"xmlns,attr"`
	ChangeInfo ChangeInfo `xml:"ChangeInfo"`
}

// GetChangeResponse represents a response to get change.
type GetChangeResponse struct {
	XMLName    xml.Name   `xml:"GetChangeResponse"`
	XMLNS      string     `xml:"xmlns,attr"`
	ChangeInfo ChangeInfo `xml:"ChangeInfo"`
}

// ListResourceRecordSetsResponse represents a response to list record sets.
type ListResourceRecordSetsResponse struct {
	XMLName              xml.Name            `xml:"ListResourceRecordSetsResponse"`
	XMLNS                string              `xml:"xmlns,attr"`
	ResourceRecordSets   []ResourceRecordSet `xml:"ResourceRecordSets>ResourceRecordSet"`
	IsTruncated          bool                `xml:"IsTruncated"`
	MaxItems             string              `xml:"MaxItems"`
	NextRecordName       string              `xml:"NextRecordName,omitempty"`
	NextRecordType       string              `xml:"NextRecordType,omitempty"`
	NextRecordIdentifier string              `xml:"NextRecordIdentifier,omitempty"`
}

// ErrorResponse represents an error response.
type ErrorResponse struct {
	XMLName   xml.Name `xml:"ErrorResponse"`
	XMLNS     string   `xml:"xmlns,attr"`
	Error     Error    `xml:"Error"`
	RequestID string   `xml:"RequestId"`
}

// Error represents an error detail.
type Error struct {
	Type    string `xml:"Type"`
	Code    string `xml:"Code"`
	Message string `xml:"Message"`
}

// ListTagsForResourceXMLResponse is the XML response for ListTagsForResource.
type ListTagsForResourceXMLResponse struct {
	XMLName        struct{}       `xml:"ListTagsForResourceResponse"`
	XMLNS          string         `xml:"xmlns,attr"`
	ResourceTagSet ResourceTagSet `xml:"ResourceTagSet"`
}

// ChangeTagsForResourceXMLResponse is the XML response for ChangeTagsForResource.
type ChangeTagsForResourceXMLResponse struct {
	XMLName struct{} `xml:"ChangeTagsForResourceResponse"`
	XMLNS   string   `xml:"xmlns,attr"`
}

// ChangeTagsForResourceRequest is the XML request for ChangeTagsForResource.
type ChangeTagsForResourceRequest struct {
	XMLName       xml.Name `xml:"ChangeTagsForResourceRequest"`
	AddTags       *AddTags `xml:"AddTags,omitempty"`
	RemoveTagKeys []string `xml:"RemoveTagKeys>Key,omitempty"`
}

// AddTags wraps the list of tags to add.
type AddTags struct {
	Tags []Tag `xml:"Tag"`
}

// ResourceTagSet is the tag set for a Route53 resource.
type ResourceTagSet struct {
	ResourceType string  `xml:"ResourceType"`
	ResourceID   string  `xml:"ResourceId"`
	Tags         TagList `xml:"Tags"`
}

// TagList wraps tag members.
type TagList struct {
	Tag []Tag `xml:"Tag"`
}

// Tag is a single Route53 tag.
type Tag struct {
	Key   string `xml:"Key"`
	Value string `xml:"Value"`
}
