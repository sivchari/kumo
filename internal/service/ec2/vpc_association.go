package ec2

import (
	"context"
	"encoding/xml"
	"fmt"
	"net/http"
	"net/netip"
	"slices"

	"github.com/google/uuid"
)

const (
	vpcAssociationIDPrefix = "vpc-cidr-assoc-"

	// The states of the association of a CIDR block with a VPC.
	cidrBlockAssociating    = "associating"
	cidrBlockDisassociating = "disassociating"
	cidrBlockDisassociated  = "disassociated"

	// maxVpcBlocks is the default quota of IPv4 blocks of a VPC, the primary
	// one among them.
	maxVpcBlocks = 5

	errCodeCidrLimitExceeded               = "CidrLimitExceeded"
	errCodeInvalidCidrBlockInUse           = "InvalidCidrBlock.InUse"
	errCodeInvalidVpcAssociationIDNotFound = "InvalidVpcCidrBlockAssociationID.NotFound"
	errCodeUnsupportedOperation            = "UnsupportedOperation"
)

// The ranges that AWS restricts the blocks of one VPC by.
var (
	privateRanges = []netip.Prefix{
		netip.MustParsePrefix("10.0.0.0/8"),
		netip.MustParsePrefix("172.16.0.0/12"),
		netip.MustParsePrefix("192.168.0.0/16"),
	}
	linkLocalRange    = netip.MustParsePrefix("169.254.0.0/16")
	benchmarkingRange = netip.MustParsePrefix("198.19.0.0/16")
)

// VpcCidrBlockAssociation is an IPv4 CIDR block of a VPC. The first one of a
// VPC is its primary block, which stays as long as the VPC does.
type VpcCidrBlockAssociation struct {
	AssociationID string
	CidrBlock     string
	State         string
}

// blocks returns the blocks associated with the VPC. A block saved by an
// earlier version that does not parse is left out.
func (v *Vpc) blocks() []netip.Prefix {
	var blocks []netip.Prefix

	for _, a := range v.CidrBlockAssociations {
		if block, err := netip.ParsePrefix(a.CidrBlock); err == nil && a.State == cidrBlockAssociated {
			blocks = append(blocks, block)
		}
	}

	return blocks
}

// AssociationIDs returns the association IDs of the blocks the VPC has, without
// those it let go of.
func (v *Vpc) AssociationIDs() []string {
	ids := []string{}

	for _, a := range v.CidrBlockAssociations {
		if a.State == cidrBlockAssociated {
			ids = append(ids, a.AssociationID)
		}
	}

	return ids
}

// localRoutes returns the local routes of a route table of the VPC, one for
// each of its blocks.
func localRoutes(vpc *Vpc) []Route {
	var routes []Route

	for _, a := range vpc.CidrBlockAssociations {
		if a.State == cidrBlockAssociated {
			routes = append(routes, localRoute(a.CidrBlock))
		}
	}

	return routes
}

// AssociateVpcCidrBlock adds a secondary IPv4 block to a VPC, with a local
// route to it in every route table of the VPC. The block is returned as
// associating, and reads as associated from then on.
func (m *MemoryStorage) AssociateVpcCidrBlock(_ context.Context, vpcID, cidr string) (*VpcCidrBlockAssociation, error) {
	block, err := canonicalBlock(cidr, errCodeInvalidVpcRange)
	if err != nil {
		return nil, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	vpc, ok := m.Vpcs[vpcID]
	if !ok {
		return nil, &Error{Code: errCodeInvalidVpcIDNotFound, Message: vpcID + " is not found for user."}
	}

	if err := m.checkNewVpcBlockLocked(vpc, block); err != nil {
		return nil, err
	}

	association := VpcCidrBlockAssociation{
		AssociationID: newResourceID(vpcAssociationIDPrefix),
		CidrBlock:     block.String(),
		State:         cidrBlockAssociated,
	}
	vpc.CidrBlockAssociations = append(vpc.CidrBlockAssociations, association)

	for _, rt := range m.RouteTables {
		if rt.VpcID == vpcID {
			rt.Routes = append(rt.Routes, localRoute(association.CidrBlock))
		}
	}

	m.saveLocked()

	association.State = cidrBlockAssociating

	return &association, nil
}

// checkNewVpcBlockLocked refuses a block the VPC cannot take beside those it
// has and the routes of its route tables. The caller must hold the lock.
func (m *MemoryStorage) checkNewVpcBlockLocked(vpc *Vpc, block netip.Prefix) error {
	blocks := vpc.blocks()
	if len(blocks) >= maxVpcBlocks {
		return &Error{
			Code: errCodeCidrLimitExceeded,
			Message: fmt.Sprintf("This network %s has met its maximum number of allowed CIDRs: %d",
				vpc.VpcID, maxVpcBlocks),
		}
	}

	if len(blocks) > 0 && restrictedBlock(blocks, block) {
		return &Error{
			Code: errCodeInvalidVpcRange,
			Message: fmt.Sprintf("The CIDR '%s' is restricted. Use a CIDR from the same private address range "+
				"as the current VPC CIDR, or use a publicly-routable CIDR. For additional restrictions, see "+
				"https://docs.aws.amazon.com/vpc/latest/userguide/vpc-cidr-blocks.html", block),
		}
	}

	if slices.ContainsFunc(blocks, block.Overlaps) {
		return &Error{
			Code:    errCodeInvalidVpcRange,
			Message: fmt.Sprintf("The CIDR '%s' conflicts with another CIDR block of the VPC.", block),
		}
	}

	// A block that is or contains the destination of a route would take that
	// route's place.
	covered := func(r Route) bool {
		destination, err := netip.ParsePrefix(r.DestinationCidrBlock)

		return err == nil && block.Bits() <= destination.Bits() && block.Contains(destination.Addr())
	}

	for _, rt := range m.RouteTables {
		if rt.VpcID == vpc.VpcID && slices.ContainsFunc(rt.Routes, covered) {
			return &Error{
				Code:    errCodeInvalidVpcRange,
				Message: fmt.Sprintf("The CIDR '%s' conflicts with a route of the VPC.", block),
			}
		}
	}

	return nil
}

// restrictedBlock reports whether AWS keeps the block from joining a VPC that
// has the given blocks, the primary one first.
func restrictedBlock(blocks []netip.Prefix, block netip.Prefix) bool {
	primary := blocks[0]

	// A private or benchmarking range only extends a VPC made in that range.
	for _, r := range append(slices.Clone(privateRanges), benchmarkingRange) {
		if block.Overlaps(r) && !primary.Overlaps(r) {
			return true
		}
	}

	switch {
	case block.Overlaps(linkLocalRange):
		return true
	case primary.Overlaps(privateRanges[1]):
		// The range of default VPCs.
		return block.Overlaps(netip.MustParsePrefix("172.31.0.0/16"))
	case block.Overlaps(netip.MustParsePrefix("10.0.0.0/16")):
		return slices.ContainsFunc(blocks, netip.MustParsePrefix("10.0.0.0/15").Overlaps)
	}

	return false
}

// DisassociateVpcCidrBlock removes a secondary block from its VPC, with the
// local routes to it, and returns the VPC ID and the block as disassociating.
// The VPC goes on listing the block as disassociated. A block that holds a
// subnet stays.
func (m *MemoryStorage) DisassociateVpcCidrBlock(_ context.Context, associationID string) (string, *VpcCidrBlockAssociation, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	for _, vpc := range m.Vpcs {
		i := slices.IndexFunc(vpc.CidrBlockAssociations, func(a VpcCidrBlockAssociation) bool {
			return a.AssociationID == associationID && a.State == cidrBlockAssociated
		})
		if i < 0 {
			continue
		}

		if i == 0 {
			return "", nil, &Error{
				Code: errCodeOperationNotPermitted,
				Message: fmt.Sprintf("The vpc CIDR block with association ID %s may not be disassociated. "+
					"It is the primary IPv4 CIDR block of the VPC", associationID),
			}
		}

		association := vpc.CidrBlockAssociations[i]
		if err := m.checkNoSubnetInLocked(vpc.VpcID, association.CidrBlock); err != nil {
			return "", nil, err
		}

		vpc.CidrBlockAssociations[i].State = cidrBlockDisassociated
		m.deleteLocalRoutesLocked(vpc.VpcID, association.CidrBlock)
		m.saveLocked()

		association.State = cidrBlockDisassociating

		return vpc.VpcID, &association, nil
	}

	return "", nil, &Error{
		Code:    errCodeInvalidVpcAssociationIDNotFound,
		Message: fmt.Sprintf("The vpc CIDR block association ID '%s' does not exist", associationID),
	}
}

// checkNoSubnetInLocked refuses while a subnet of the VPC lies in the block.
// The caller must hold the lock.
func (m *MemoryStorage) checkNoSubnetInLocked(vpcID, cidr string) error {
	// A block that does not parse overlaps nothing.
	block, _ := netip.ParsePrefix(cidr)

	for _, subnet := range m.Subnets {
		taken, err := netip.ParsePrefix(subnet.CidrBlock)
		if subnet.VpcID == vpcID && err == nil && block.Overlaps(taken) {
			return &Error{
				Code:    errCodeInvalidCidrBlockInUse,
				Message: fmt.Sprintf("The vpc %s currently has a subnet within CIDR block %s", vpcID, cidr),
			}
		}
	}

	return nil
}

// deleteLocalRoutesLocked removes the local route to the block from every route
// table of the VPC. The caller must hold the lock.
func (m *MemoryStorage) deleteLocalRoutesLocked(vpcID, cidr string) {
	for _, rt := range m.RouteTables {
		if rt.VpcID == vpcID {
			rt.Routes = slices.DeleteFunc(rt.Routes, func(r Route) bool {
				return r.Origin == routeOriginCreateRouteTable && r.DestinationCidrBlock == cidr
			})
		}
	}
}

// ensureVpcAssociationsLocked gives each VPC from a snapshot of an earlier
// version the association of its primary block. The ID is derived from the VPC
// ID, so it is the same on every load. The caller must hold the lock.
func (m *MemoryStorage) ensureVpcAssociationsLocked() {
	for id, vpc := range m.Vpcs {
		if len(vpc.CidrBlockAssociations) == 0 {
			vpc.CidrBlockAssociations = []VpcCidrBlockAssociation{{
				AssociationID: derivedID(vpcAssociationIDPrefix, id),
				CidrBlock:     vpc.CidrBlock,
				State:         cidrBlockAssociated,
			}}
		}
	}
}

// XMLVpcCidrBlockAssociationSet is the list of the CIDR blocks of a VPC.
type XMLVpcCidrBlockAssociationSet struct {
	Items []XMLVpcCidrBlockAssociation `xml:"item"`
}

// XMLVpcCidrBlockAssociation represents a CIDR block of a VPC in XML format.
type XMLVpcCidrBlockAssociation struct {
	AssociationID  string               `xml:"associationId"`
	CidrBlock      string               `xml:"cidrBlock"`
	CidrBlockState XMLVpcCidrBlockState `xml:"cidrBlockState"`
}

// XMLVpcCidrBlockState is the state of a CIDR block of a VPC.
type XMLVpcCidrBlockState struct {
	State string `xml:"state"`
}

func convertToXMLVpcAssociation(a VpcCidrBlockAssociation) XMLVpcCidrBlockAssociation {
	return XMLVpcCidrBlockAssociation{
		AssociationID:  a.AssociationID,
		CidrBlock:      a.CidrBlock,
		CidrBlockState: XMLVpcCidrBlockState{State: a.State},
	}
}

// XMLAssociateVpcCidrBlockResponse is the XML response for AssociateVpcCidrBlock.
type XMLAssociateVpcCidrBlockResponse struct {
	XMLName              xml.Name                   `xml:"AssociateVpcCidrBlockResponse"`
	Xmlns                string                     `xml:"xmlns,attr"`
	RequestID            string                     `xml:"requestId"`
	VpcID                string                     `xml:"vpcId"`
	CidrBlockAssociation XMLVpcCidrBlockAssociation `xml:"cidrBlockAssociation"`
}

// XMLDisassociateVpcCidrBlockResponse is the XML response for
// DisassociateVpcCidrBlock.
type XMLDisassociateVpcCidrBlockResponse struct {
	XMLName              xml.Name                   `xml:"DisassociateVpcCidrBlockResponse"`
	Xmlns                string                     `xml:"xmlns,attr"`
	RequestID            string                     `xml:"requestId"`
	VpcID                string                     `xml:"vpcId"`
	CidrBlockAssociation XMLVpcCidrBlockAssociation `xml:"cidrBlockAssociation"`
}

// unsupportedVpcBlockParameters ask for an IPv6 block or one from an address
// pool, neither of which kumo has.
var unsupportedVpcBlockParameters = []string{
	"AmazonProvidedIpv6CidrBlock", "Ipv6CidrBlock", "Ipv6Pool", "Ipv6IpamPoolId", "Ipv4IpamPoolId",
}

// AssociateVpcCidrBlock handles the AssociateVpcCidrBlock action. It takes an
// IPv4 block only; DryRun is not supported.
func (s *Service) AssociateVpcCidrBlock(w http.ResponseWriter, r *http.Request) {
	if !decodeEC2Form(w, r) {
		return
	}

	vpcID, cidr := r.Form.Get("VpcId"), r.Form.Get("CidrBlock")
	if !requireEC2Parameter(w, vpcID == "", "VpcId") {
		return
	}

	for _, name := range unsupportedVpcBlockParameters {
		if value := r.Form.Get(name); value != "" && value != valueFalse {
			writeError(w, errCodeUnsupportedOperation, "Only IPv4 CIDR blocks can be associated, not "+name+".",
				http.StatusBadRequest)

			return
		}
	}

	if !requireEC2Parameter(w, cidr == "", "CidrBlock") {
		return
	}

	association, err := s.storage.AssociateVpcCidrBlock(r.Context(), vpcID, cidr)
	if err != nil {
		handleError(w, err)

		return
	}

	writeEC2XMLResponse(w, XMLAssociateVpcCidrBlockResponse{
		Xmlns:                ec2XMLNS,
		RequestID:            uuid.New().String(),
		VpcID:                vpcID,
		CidrBlockAssociation: convertToXMLVpcAssociation(*association),
	})
}

// DisassociateVpcCidrBlock handles the DisassociateVpcCidrBlock action. DryRun
// is not supported.
func (s *Service) DisassociateVpcCidrBlock(w http.ResponseWriter, r *http.Request) {
	if !decodeEC2Form(w, r) {
		return
	}

	id := r.Form.Get("AssociationId")
	if !requireEC2Parameter(w, id == "", "AssociationId") {
		return
	}

	vpcID, association, err := s.storage.DisassociateVpcCidrBlock(r.Context(), id)
	if err != nil {
		handleError(w, err)

		return
	}

	writeEC2XMLResponse(w, XMLDisassociateVpcCidrBlockResponse{
		Xmlns:                ec2XMLNS,
		RequestID:            uuid.New().String(),
		VpcID:                vpcID,
		CidrBlockAssociation: convertToXMLVpcAssociation(*association),
	})
}
