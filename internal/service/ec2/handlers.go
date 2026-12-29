// Package ec2 provides EC2 service emulation for kumo.
package ec2

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"sort"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"github.com/sivchari/kumo/internal/service"
)

const ec2XMLNS = "http://ec2.amazonaws.com/doc/2016-11-15/"

// Error codes for EC2.
const (
	errInvalidParameter = "InvalidParameterValue"
	errInternalError    = "InternalError"
	errInvalidAction    = "InvalidAction"
)

// RunInstances handles the RunInstances action.
func (s *Service) RunInstances(w http.ResponseWriter, r *http.Request) {
	var req RunInstancesRequest
	if !decodeEC2Request(w, r, &req) {
		return
	}

	if !decodeEC2Form(w, r) {
		return
	}

	if err := s.prepareLaunch(r.Context(), &req, r.Form); err != nil {
		handleError(w, err)

		return
	}

	instances, reservationID, err := s.storage.RunInstances(r.Context(), &req)
	if err != nil {
		handleError(w, err)

		return
	}

	xmlInstances := make([]XMLInstance, 0, len(instances))
	for _, inst := range instances {
		xmlInstances = append(xmlInstances, convertToXMLInstance(inst))
	}

	writeEC2XMLResponse(w, XMLRunInstancesResponse{
		Xmlns:         ec2XMLNS,
		RequestID:     uuid.New().String(),
		ReservationID: reservationID,
		OwnerID:       service.AccountID(),
		InstancesSet:  XMLInstancesSet{Items: xmlInstances},
	})
}

// prepareLaunch completes a RunInstances request, from a launch template when
// it names one, and resolves its image alias.
func (s *Service) prepareLaunch(ctx context.Context, req *RunInstancesRequest, form url.Values) error {
	if err := s.completeRequest(ctx, req, form); err != nil {
		return err
	}

	return s.ResolveImageAlias(ctx, req)
}

// completeRequest reads the parameters of a RunInstances request, overlaid on
// those of its launch template when it names one.
func (s *Service) completeRequest(ctx context.Context, req *RunInstancesRequest, form url.Values) error {
	if !hasParam(form, launchTemplateParam) {
		return completeLaunch(req, form)
	}

	ref := launchTemplateRefFromForm(form, launchTemplateParam+".")
	ref.Version = form.Get(launchTemplateParam + ".Version")

	t, err := s.storage.ResolveLaunchTemplate(ctx, ref)
	if err != nil {
		return fmt.Errorf("resolve launch template failed: %w", err)
	}

	return t.apply(req, form)
}

// TerminateInstances handles the TerminateInstances action.
func (s *Service) TerminateInstances(w http.ResponseWriter, r *http.Request) {
	var req TerminateInstancesRequest
	if !decodeEC2Request(w, r, &req) {
		return
	}

	if !requireEC2Parameter(w, len(req.InstanceIDs) == 0, "InstanceIds") {
		return
	}

	changes, err := s.storage.TerminateInstances(r.Context(), req.InstanceIDs)
	// A refused request can still have terminated instances of another zone.
	s.instanceStateChanged(r.Context(), req.InstanceIDs)

	if err != nil {
		handleError(w, err)

		return
	}

	writeEC2XMLResponse(w, XMLTerminateInstancesResponse{
		Xmlns:        ec2XMLNS,
		RequestID:    uuid.New().String(),
		InstancesSet: convertToXMLInstanceStateChangeSet(changes),
	})
}

// DescribeInstances handles the DescribeInstances action. It honours
// InstanceId.N, Filter.N, MaxResults and NextToken; IncludeManagedResources is
// not supported.
func (s *Service) DescribeInstances(w http.ResponseWriter, r *http.Request) {
	var req DescribeInstancesRequest
	if !decodeEC2Request(w, r, &req) || !decodeEC2Form(w, r) {
		return
	}

	selection, err := parseInstanceSelection(r.Form, req.InstanceIDs)
	if err != nil {
		handleError(w, err)

		return
	}

	reservations, err := s.storage.DescribeInstances(r.Context(), req.InstanceIDs)
	if err != nil {
		handleError(w, err)

		return
	}

	addresses, err := s.storage.DescribeAddresses(r.Context(), nil, nil)
	if err != nil {
		handleError(w, err)

		return
	}

	reservations, next, err := selection.apply(reservations, addresses)
	if err != nil {
		handleError(w, err)

		return
	}

	xmlReservations := make([]XMLReservation, 0, len(reservations))

	for _, res := range reservations {
		xmlInstances := make([]XMLInstance, 0, len(res.Instances))
		for _, inst := range res.Instances {
			xmlInstances = append(xmlInstances, convertToXMLInstance(inst))
		}

		xmlReservations = append(xmlReservations, XMLReservation{
			ReservationID: res.ReservationID,
			OwnerID:       res.OwnerID,
			InstancesSet:  XMLInstancesSet{Items: xmlInstances},
		})
	}

	writeEC2XMLResponse(w, XMLDescribeInstancesResponse{
		Xmlns:          ec2XMLNS,
		RequestID:      uuid.New().String(),
		ReservationSet: XMLReservationSet{Items: xmlReservations},
		NextToken:      next,
	})
}

// StartInstances handles the StartInstances action.
func (s *Service) StartInstances(w http.ResponseWriter, r *http.Request) {
	var req StartInstancesRequest
	if !decodeEC2Request(w, r, &req) {
		return
	}

	if !requireEC2Parameter(w, len(req.InstanceIDs) == 0, "InstanceIds") {
		return
	}

	changes, err := s.storage.StartInstances(r.Context(), req.InstanceIDs)
	if err != nil {
		handleError(w, err)

		return
	}

	writeEC2XMLResponse(w, XMLStartInstancesResponse{
		Xmlns:        ec2XMLNS,
		RequestID:    uuid.New().String(),
		InstancesSet: convertToXMLInstanceStateChangeSet(changes),
	})
}

// StopInstances handles the StopInstances action.
func (s *Service) StopInstances(w http.ResponseWriter, r *http.Request) {
	var req StopInstancesRequest
	if !decodeEC2Request(w, r, &req) {
		return
	}

	if !requireEC2Parameter(w, len(req.InstanceIDs) == 0, "InstanceIds") {
		return
	}

	changes, err := s.storage.StopInstances(r.Context(), req.InstanceIDs)
	if err != nil {
		handleError(w, err)

		return
	}

	s.instanceStateChanged(r.Context(), req.InstanceIDs)

	writeEC2XMLResponse(w, XMLStopInstancesResponse{
		Xmlns:        ec2XMLNS,
		RequestID:    uuid.New().String(),
		InstancesSet: convertToXMLInstanceStateChangeSet(changes),
	})
}

// CreateSecurityGroup handles the CreateSecurityGroup action.
func (s *Service) CreateSecurityGroup(w http.ResponseWriter, r *http.Request) {
	var req CreateSecurityGroupRequest
	if !decodeEC2Request(w, r, &req) {
		return
	}

	// AWS stores a name without its trailing spaces, so the checks of the
	// name apply to it that way too.
	req.GroupName = strings.TrimRight(req.GroupName, " ")

	if !requireEC2Parameter(w, req.GroupName == "", "GroupName") {
		return
	}

	if !requireEC2Parameter(w, req.GroupDescription == "", "GroupDescription") {
		return
	}

	sg, err := s.storage.CreateSecurityGroup(r.Context(), &req)
	if err != nil {
		handleError(w, err)

		return
	}

	tags, ok := s.tagCreated(w, r, sg.GroupID, "security-group")
	if !ok {
		return
	}

	resp := XMLCreateSecurityGroupResponse{
		Xmlns:     ec2XMLNS,
		RequestID: uuid.New().String(),
		Return:    true,
		GroupID:   sg.GroupID,
	}

	if len(tags) > 0 {
		set := convertToXMLTagSet(tags)
		resp.TagSet = &set
	}

	writeEC2XMLResponse(w, resp)
}

// DeleteSecurityGroup handles the DeleteSecurityGroup action.
func (s *Service) DeleteSecurityGroup(w http.ResponseWriter, r *http.Request) {
	var req DeleteSecurityGroupRequest
	if !decodeEC2Request(w, r, &req) {
		return
	}

	if !requireEC2Parameter(w, req.GroupID == "" && req.GroupName == "", "GroupId or GroupName") {
		return
	}

	err := s.storage.DeleteSecurityGroup(r.Context(), req.GroupID, req.GroupName)
	if err != nil {
		handleError(w, err)

		return
	}

	writeEC2XMLResponse(w, XMLDeleteSecurityGroupResponse{
		Xmlns:     ec2XMLNS,
		RequestID: uuid.New().String(),
		Return:    true,
	})
}

// CreateKeyPair handles the CreateKeyPair action.
func (s *Service) CreateKeyPair(w http.ResponseWriter, r *http.Request) {
	var req CreateKeyPairRequest
	if !decodeEC2Request(w, r, &req) {
		return
	}

	if !requireEC2Parameter(w, req.KeyName == "", "KeyName") {
		return
	}

	kp, err := s.storage.CreateKeyPair(r.Context(), req.KeyName, req.KeyType)
	if err != nil {
		handleError(w, err)

		return
	}

	resp := XMLCreateKeyPairResponse{
		Xmlns:          ec2XMLNS,
		RequestID:      uuid.New().String(),
		KeyName:        kp.KeyName,
		KeyFingerprint: kp.KeyFingerprint,
		KeyMaterial:    kp.KeyMaterial,
		KeyPairID:      kp.KeyPairID,
	}

	tags, ok := s.tagCreated(w, r, kp.KeyPairID, resourceTypeKeyPair)
	if !ok {
		return
	}

	if len(tags) > 0 {
		set := convertToXMLTagSet(tags)
		resp.TagSet = &set
	}

	writeEC2XMLResponse(w, resp)
}

// DeleteKeyPair handles the DeleteKeyPair action.
func (s *Service) DeleteKeyPair(w http.ResponseWriter, r *http.Request) {
	var req DeleteKeyPairRequest
	if !decodeEC2Request(w, r, &req) {
		return
	}

	if !requireEC2Parameter(w, req.KeyName == "" && req.KeyPairID == "", "KeyName or KeyPairId") {
		return
	}

	err := s.storage.DeleteKeyPair(r.Context(), req.KeyName, req.KeyPairID)
	if err != nil {
		handleError(w, err)

		return
	}

	writeEC2XMLResponse(w, XMLDeleteKeyPairResponse{
		Xmlns:     ec2XMLNS,
		RequestID: uuid.New().String(),
		Return:    true,
	})
}

// DescribeKeyPairs handles the DescribeKeyPairs action. It honours KeyName.N,
// KeyPairId.N, IncludePublicKey and Filter.N.
func (s *Service) DescribeKeyPairs(w http.ResponseWriter, r *http.Request) {
	var req DescribeKeyPairsRequest
	if !decodeEC2Request(w, r, &req) || !decodeEC2Form(w, r) {
		return
	}

	keyPairs, err := s.storage.DescribeKeyPairs(r.Context(), req.KeyNames, req.KeyPairIDs)
	if err != nil {
		handleError(w, err)

		return
	}

	keyPairs, err = keyPairFilters.apply(keyPairs, parseFiltersFromForm(r.Form))
	if err != nil {
		handleError(w, err)

		return
	}

	xmlKeyPairs := make([]XMLKeyPairInfo, 0, len(keyPairs))
	for _, kp := range keyPairs {
		xmlKeyPairs = append(xmlKeyPairs, convertToXMLKeyPairInfo(kp, req.IncludePublicKey))
	}

	writeEC2XMLResponse(w, XMLDescribeKeyPairsResponse{
		Xmlns:     ec2XMLNS,
		RequestID: uuid.New().String(),
		KeySet:    XMLKeyPairSet{Items: xmlKeyPairs},
	})
}

// convertToXMLKeyPairInfo converts a key pair to its wire form. The public key
// is reported only when the request asked for it, as AWS does.
func convertToXMLKeyPairInfo(kp *KeyPair, includePublicKey bool) XMLKeyPairInfo {
	info := XMLKeyPairInfo{
		KeyName:        kp.KeyName,
		KeyFingerprint: kp.KeyFingerprint,
		KeyPairID:      kp.KeyPairID,
		KeyType:        kp.KeyType,
	}

	if !kp.CreateTime.IsZero() {
		info.CreateTime = formatEC2Time(kp.CreateTime)
	}

	if includePublicKey {
		info.PublicKey = kp.PublicKey
	}

	if len(kp.Tags) > 0 {
		set := convertToXMLTagSet(kp.Tags)
		info.TagSet = &set
	}

	return info
}

// CreateVpc handles the CreateVpc action.
func (s *Service) CreateVpc(w http.ResponseWriter, r *http.Request) {
	var req CreateVpcRequest
	if !decodeEC2Request(w, r, &req) {
		return
	}

	if !requireEC2Parameter(w, req.CidrBlock == "", "CidrBlock") {
		return
	}

	vpc, err := s.storage.CreateVpc(r.Context(), &req)
	if err != nil {
		handleError(w, err)

		return
	}

	tags, ok := s.tagCreated(w, r, vpc.VpcID, "vpc")
	if !ok {
		return
	}

	vpc.Tags = mergeTags(vpc.Tags, tags)

	writeEC2XMLResponse(w, XMLCreateVpcResponse{
		Xmlns:     ec2XMLNS,
		RequestID: uuid.New().String(),
		Vpc:       convertToXMLVpc(vpc),
	})
}

// tagCreated puts the TagSpecifications of resourceType, an AWS
// TagSpecifications.ResourceType value, on the just-created resource and returns
// them, or writes the error response and returns false.
//
// The Storage.Create* methods return a copy of the resource, so the caller adds
// the returned tags to its response.
func (s *Service) tagCreated(w http.ResponseWriter, r *http.Request, resourceID, resourceType string) ([]Tag, bool) {
	if err := r.ParseForm(); err != nil {
		writeError(w, errInvalidParameter, "Failed to parse request body", http.StatusBadRequest)

		return nil, false
	}

	tags := parseTagSpecificationsForResourceType(r.Form, resourceType)
	if len(tags) == 0 {
		return nil, true
	}

	if err := s.storage.CreateTags(r.Context(), []string{resourceID}, tags); err != nil {
		handleError(w, err)

		return nil, false
	}

	return tags, true
}

// DeleteVpc handles the DeleteVpc action.
func (s *Service) DeleteVpc(w http.ResponseWriter, r *http.Request) {
	var req DeleteVpcRequest
	if !decodeEC2Request(w, r, &req) {
		return
	}

	if !requireEC2Parameter(w, req.VpcID == "", "VpcId") {
		return
	}

	if err := s.storage.DeleteVpc(r.Context(), req.VpcID); err != nil {
		handleError(w, err)

		return
	}

	writeEC2XMLResponse(w, XMLDeleteVpcResponse{
		Xmlns:     ec2XMLNS,
		RequestID: uuid.New().String(),
		Return:    true,
	})
}

// DescribeVpcs handles the DescribeVpcs action. It honours VpcId.N, Filter.N,
// MaxResults and NextToken.
func (s *Service) DescribeVpcs(w http.ResponseWriter, r *http.Request) {
	var req DescribeVpcsRequest
	if !decodeEC2Request(w, r, &req) || !decodeEC2Form(w, r) {
		return
	}

	vpcs, err := s.storage.DescribeVpcs(r.Context(), req.VpcIDs)
	if err != nil {
		handleError(w, err)

		return
	}

	vpcs, next, err := describePage(vpcFilters, vpcs, func(v *Vpc) string { return v.VpcID }, r.Form, maxPageResults)
	if err != nil {
		handleError(w, err)

		return
	}

	xmlVpcs := make([]XMLVpc, 0, len(vpcs))
	for _, vpc := range vpcs {
		xmlVpcs = append(xmlVpcs, convertToXMLVpc(vpc))
	}

	writeEC2XMLResponse(w, XMLDescribeVpcsResponse{
		Xmlns:     ec2XMLNS,
		RequestID: uuid.New().String(),
		VpcSet:    XMLVpcSet{Items: xmlVpcs},
		NextToken: next,
	})
}

// CreateSubnet handles the CreateSubnet action.
func (s *Service) CreateSubnet(w http.ResponseWriter, r *http.Request) {
	var req CreateSubnetRequest
	if !decodeEC2Request(w, r, &req) {
		return
	}

	if !requireEC2Parameter(w, req.VpcID == "", "VpcId") {
		return
	}

	if !requireEC2Parameter(w, req.CidrBlock == "", "CidrBlock") {
		return
	}

	req.Region = requestRegion(r, s.region)

	subnet, err := s.storage.CreateSubnet(r.Context(), &req)
	if err != nil {
		handleError(w, err)

		return
	}

	tags, ok := s.tagCreated(w, r, subnet.SubnetID, "subnet")
	if !ok {
		return
	}

	subnet.Tags = mergeTags(subnet.Tags, tags)

	writeEC2XMLResponse(w, XMLCreateSubnetResponse{
		Xmlns:     ec2XMLNS,
		RequestID: uuid.New().String(),
		Subnet:    convertToXMLSubnet(subnet),
	})
}

// DeleteSubnet handles the DeleteSubnet action.
func (s *Service) DeleteSubnet(w http.ResponseWriter, r *http.Request) {
	var req DeleteSubnetRequest
	if !decodeEC2Request(w, r, &req) {
		return
	}

	if !requireEC2Parameter(w, req.SubnetID == "", "SubnetId") {
		return
	}

	if err := s.storage.DeleteSubnet(r.Context(), req.SubnetID); err != nil {
		handleError(w, err)

		return
	}

	writeEC2XMLResponse(w, XMLDeleteSubnetResponse{
		Xmlns:     ec2XMLNS,
		RequestID: uuid.New().String(),
		Return:    true,
	})
}

// DescribeSubnets handles the DescribeSubnets action. It honours SubnetId.N,
// Filter.N, MaxResults and NextToken.
func (s *Service) DescribeSubnets(w http.ResponseWriter, r *http.Request) {
	var req DescribeSubnetsRequest
	if !decodeEC2Request(w, r, &req) || !decodeEC2Form(w, r) {
		return
	}

	subnets, err := s.storage.DescribeSubnets(r.Context(), req.SubnetIDs)
	if err != nil {
		handleError(w, err)

		return
	}

	subnets, next, err := describePage(subnetFilters(s.region), subnets,
		func(sn *Subnet) string { return sn.SubnetID }, r.Form, maxPageResults)
	if err != nil {
		handleError(w, err)

		return
	}

	xmlSubnets := make([]XMLSubnet, 0, len(subnets))
	for _, subnet := range subnets {
		xmlSubnets = append(xmlSubnets, convertToXMLSubnet(subnet))
	}

	writeEC2XMLResponse(w, XMLDescribeSubnetsResponse{
		Xmlns:     ec2XMLNS,
		RequestID: uuid.New().String(),
		SubnetSet: XMLSubnetSet{Items: xmlSubnets},
		NextToken: next,
	})
}

// CreateInternetGateway handles the CreateInternetGateway action.
func (s *Service) CreateInternetGateway(w http.ResponseWriter, r *http.Request) {
	var req CreateInternetGatewayRequest
	if !decodeEC2Request(w, r, &req) {
		return
	}

	igw, err := s.storage.CreateInternetGateway(r.Context(), &req)
	if err != nil {
		handleError(w, err)

		return
	}

	tags, ok := s.tagCreated(w, r, igw.InternetGatewayID, "internet-gateway")
	if !ok {
		return
	}

	igw.Tags = mergeTags(igw.Tags, tags)

	writeEC2XMLResponse(w, XMLCreateInternetGatewayResponse{
		Xmlns:           ec2XMLNS,
		RequestID:       uuid.New().String(),
		InternetGateway: convertToXMLInternetGateway(igw),
	})
}

// AttachInternetGateway handles the AttachInternetGateway action.
func (s *Service) AttachInternetGateway(w http.ResponseWriter, r *http.Request) {
	var req AttachInternetGatewayRequest
	if !decodeEC2Request(w, r, &req) {
		return
	}

	if !requireEC2Parameter(w, req.InternetGatewayID == "", "InternetGatewayId") {
		return
	}

	if !requireEC2Parameter(w, req.VpcID == "", "VpcId") {
		return
	}

	if err := s.storage.AttachInternetGateway(r.Context(), req.InternetGatewayID, req.VpcID); err != nil {
		handleError(w, err)

		return
	}

	writeEC2XMLResponse(w, XMLAttachInternetGatewayResponse{
		Xmlns:     ec2XMLNS,
		RequestID: uuid.New().String(),
		Return:    true,
	})
}

// DescribeInternetGateways handles the DescribeInternetGateways action. It
// honours InternetGatewayId.N, Filter.N, MaxResults and NextToken.
func (s *Service) DescribeInternetGateways(w http.ResponseWriter, r *http.Request) {
	var req DescribeInternetGatewaysRequest
	if !decodeEC2Request(w, r, &req) || !decodeEC2Form(w, r) {
		return
	}

	igws, err := s.storage.DescribeInternetGateways(r.Context(), req.InternetGatewayIDs)
	if err != nil {
		handleError(w, err)

		return
	}

	igws, next, err := describePage(internetGatewayFilters, igws,
		func(g *InternetGateway) string { return g.InternetGatewayID }, r.Form, maxPageResults)
	if err != nil {
		handleError(w, err)

		return
	}

	xmlIgws := make([]XMLInternetGateway, 0, len(igws))
	for _, igw := range igws {
		xmlIgws = append(xmlIgws, convertToXMLInternetGateway(igw))
	}

	writeEC2XMLResponse(w, XMLDescribeInternetGatewaysResponse{
		Xmlns:              ec2XMLNS,
		RequestID:          uuid.New().String(),
		InternetGatewaySet: XMLInternetGatewaySet{Items: xmlIgws},
		NextToken:          next,
	})
}

// CreateRouteTable handles the CreateRouteTable action.
func (s *Service) CreateRouteTable(w http.ResponseWriter, r *http.Request) {
	var req CreateRouteTableRequest
	if !decodeEC2Request(w, r, &req) {
		return
	}

	if !requireEC2Parameter(w, req.VpcID == "", "VpcId") {
		return
	}

	rt, err := s.storage.CreateRouteTable(r.Context(), &req)
	if err != nil {
		handleError(w, err)

		return
	}

	tags, ok := s.tagCreated(w, r, rt.RouteTableID, "route-table")
	if !ok {
		return
	}

	rt.Tags = mergeTags(rt.Tags, tags)

	writeEC2XMLResponse(w, XMLCreateRouteTableResponse{
		Xmlns:      ec2XMLNS,
		RequestID:  uuid.New().String(),
		RouteTable: convertToXMLRouteTable(rt),
	})
}

// CreateRoute handles the CreateRoute action.
func (s *Service) CreateRoute(w http.ResponseWriter, r *http.Request) {
	var req CreateRouteRequest
	if !decodeEC2Request(w, r, &req) || !decodeEC2Form(w, r) {
		return
	}

	if !requireEC2Parameter(w, req.RouteTableID == "", "RouteTableId") {
		return
	}

	destination, ok := routeDestination(w, r.Form)
	if !ok {
		return
	}

	// The route is stored under the canonical form of its block.
	if req.DestinationCidrBlock != "" {
		req.DestinationCidrBlock = destination
	}

	if req.DestinationIPv6CidrBlock != "" {
		req.DestinationIPv6CidrBlock = destination
	}

	if !requireOneRouteTarget(w, req.count()) {
		return
	}

	if err := s.storage.CreateRoute(r.Context(), &req); err != nil {
		handleError(w, err)

		return
	}

	writeEC2XMLResponse(w, XMLCreateRouteResponse{
		Xmlns:     ec2XMLNS,
		RequestID: uuid.New().String(),
		Return:    true,
	})
}

// AssociateRouteTable handles the AssociateRouteTable action.
func (s *Service) AssociateRouteTable(w http.ResponseWriter, r *http.Request) {
	var req AssociateRouteTableRequest
	if !decodeEC2Request(w, r, &req) {
		return
	}

	if !requireEC2Parameter(w, req.RouteTableID == "", "RouteTableId") {
		return
	}

	if !requireEC2Parameter(w, req.SubnetID == "", "SubnetId") {
		return
	}

	associationID, err := s.storage.AssociateRouteTable(r.Context(), &req)
	if err != nil {
		handleError(w, err)

		return
	}

	writeEC2XMLResponse(w, XMLAssociateRouteTableResponse{
		Xmlns:         ec2XMLNS,
		RequestID:     uuid.New().String(),
		AssociationID: associationID,

		AssociationState: XMLRouteTableAssociationState{State: associationStateAssociated},
	})
}

// DescribeRouteTables handles the DescribeRouteTables action. It honours
// RouteTableId.N, Filter.N, MaxResults and NextToken.
func (s *Service) DescribeRouteTables(w http.ResponseWriter, r *http.Request) {
	var req DescribeRouteTablesRequest
	if !decodeEC2Request(w, r, &req) || !decodeEC2Form(w, r) {
		return
	}

	rts, err := s.storage.DescribeRouteTables(r.Context(), req.RouteTableIDs)
	if err != nil {
		handleError(w, err)

		return
	}

	rts, next, err := describePage(routeTableFilters, rts,
		func(rt *RouteTable) string { return rt.RouteTableID }, r.Form, maxRouteTablesMaxResults)
	if err != nil {
		handleError(w, err)

		return
	}

	xmlRts := make([]XMLRouteTable, 0, len(rts))
	for _, rt := range rts {
		xmlRts = append(xmlRts, convertToXMLRouteTable(rt))
	}

	writeEC2XMLResponse(w, XMLDescribeRouteTablesResponse{
		Xmlns:         ec2XMLNS,
		RequestID:     uuid.New().String(),
		RouteTableSet: XMLRouteTableSet{Items: xmlRts},
		NextToken:     next,
	})
}

// CreateNatGateway handles the CreateNatGateway action.
func (s *Service) CreateNatGateway(w http.ResponseWriter, r *http.Request) {
	var req CreateNatGatewayRequest
	if !decodeEC2Request(w, r, &req) {
		return
	}

	if !requireEC2Parameter(w, req.SubnetID == "", "SubnetId") {
		return
	}

	natgw, err := s.storage.CreateNatGateway(r.Context(), &req)
	if err != nil {
		handleError(w, err)

		return
	}

	tags, ok := s.tagCreated(w, r, natgw.NatGatewayID, resourceTypeNatGateway)
	if !ok {
		return
	}

	natgw.Tags = mergeTags(natgw.Tags, tags)

	writeEC2XMLResponse(w, XMLCreateNatGatewayResponse{
		Xmlns:      ec2XMLNS,
		RequestID:  uuid.New().String(),
		NatGateway: convertToXMLNatGateway(natgw),
	})
}

// DescribeNatGateways handles the DescribeNatGateways action. It honours
// NatGatewayId.N, Filter.N, MaxResults and NextToken.
func (s *Service) DescribeNatGateways(w http.ResponseWriter, r *http.Request) {
	var req DescribeNatGatewaysRequest
	if !decodeEC2Request(w, r, &req) || !decodeEC2Form(w, r) {
		return
	}

	natgws, err := s.storage.DescribeNatGateways(r.Context(), req.NatGatewayIDs)
	if err != nil {
		handleError(w, err)

		return
	}

	natgws, next, err := describePage(natGatewayFilters, natgws,
		func(g *NatGateway) string { return g.NatGatewayID }, r.Form, maxPageResults)
	if err != nil {
		handleError(w, err)

		return
	}

	xmlNatgws := make([]XMLNatGateway, 0, len(natgws))
	for _, natgw := range natgws {
		xmlNatgws = append(xmlNatgws, convertToXMLNatGateway(natgw))
	}

	writeEC2XMLResponse(w, XMLDescribeNatGatewaysResponse{
		Xmlns:         ec2XMLNS,
		RequestID:     uuid.New().String(),
		NatGatewaySet: XMLNatGatewaySet{Items: xmlNatgws},
		NextToken:     next,
	})
}

// CreateTags handles the CreateTags action.
func (s *Service) CreateTags(w http.ResponseWriter, r *http.Request) {
	resources, tags, err := readTagRequestForm(r)
	if err != nil {
		writeError(w, errInvalidParameter, err.Error(), http.StatusBadRequest)

		return
	}

	if !requireEC2Parameter(w, len(resources) == 0, "ResourceId") {
		return
	}

	if !requireEC2Parameter(w, len(tags) == 0, "Tag") {
		return
	}

	if err := s.storage.CreateTags(r.Context(), resources, tags); err != nil {
		handleError(w, err)

		return
	}

	writeEC2XMLResponse(w, XMLCreateTagsResponse{
		Xmlns:     ec2XMLNS,
		RequestID: uuid.New().String(),
		Return:    true,
	})
}

// DeleteTags handles the DeleteTags action.
func (s *Service) DeleteTags(w http.ResponseWriter, r *http.Request) {
	resources, _, err := readTagRequestForm(r)
	if err != nil {
		writeError(w, errInvalidParameter, err.Error(), http.StatusBadRequest)

		return
	}

	if !requireEC2Parameter(w, len(resources) == 0, "ResourceId") {
		return
	}

	if err := s.storage.DeleteTags(r.Context(), resources, parseTagDeletionsFromForm(r.Form)); err != nil {
		handleError(w, err)

		return
	}

	writeEC2XMLResponse(w, XMLDeleteTagsResponse{
		Xmlns:     ec2XMLNS,
		RequestID: uuid.New().String(),
		Return:    true,
	})
}

// DescribeTags handles the DescribeTags action. It honours Filter.N, MaxResults
// and NextToken.
func (s *Service) DescribeTags(w http.ResponseWriter, r *http.Request) {
	if !decodeEC2Form(w, r) {
		return
	}

	page, err := parseCappedPageRequest(r.Form, minDescribeMaxResults, maxPageResults)
	if err != nil {
		handleError(w, err)

		return
	}

	descriptions, err := s.storage.DescribeTags(r.Context(), parseFiltersFromForm(r.Form))
	if err != nil {
		handleError(w, err)

		return
	}

	descriptions, next, err := paginate(descriptions, tagDescriptionKey, page)
	if err != nil {
		handleError(w, err)

		return
	}

	items := make([]XMLTagDescription, 0, len(descriptions))
	for _, d := range descriptions {
		items = append(items, XMLTagDescription(d))
	}

	writeEC2XMLResponse(w, XMLDescribeTagsResponse{
		Xmlns:     ec2XMLNS,
		RequestID: uuid.New().String(),
		TagSet:    XMLTagDescriptionSet{Items: items},
		NextToken: next,
	})
}

// ModifyVpcAttribute handles the ModifyVpcAttribute action. AWS modifies one
// attribute per call; the handler updates only the fields the request supplies.
func (s *Service) ModifyVpcAttribute(w http.ResponseWriter, r *http.Request) {
	if !decodeEC2Form(w, r) {
		return
	}

	vpcID := r.Form.Get("VpcId")
	if !requireEC2Parameter(w, vpcID == "", "VpcId") {
		return
	}

	updates, err := vpcAttributeUpdates(r.Form)
	if err != nil {
		handleError(w, err)

		return
	}

	if err := s.storage.ModifyVpcAttribute(r.Context(), vpcID, updates); err != nil {
		handleError(w, err)

		return
	}

	writeEC2XMLResponse(w, struct {
		XMLName   xml.Name `xml:"ModifyVpcAttributeResponse"`
		Xmlns     string   `xml:"xmlns,attr"`
		RequestID string   `xml:"requestId"`
		Return    bool     `xml:"return"`
	}{Xmlns: ec2XMLNS, RequestID: uuid.New().String(), Return: true})
}

// DescribeVpcAttribute returns one of EnableDnsHostnames, EnableDnsSupport, or
// EnableNetworkAddressUsageMetrics. The attribute name in the request uses
// the AWS lowercase-camel form (e.g. "enableDnsHostnames").
func (s *Service) DescribeVpcAttribute(w http.ResponseWriter, r *http.Request) {
	if !decodeEC2Form(w, r) {
		return
	}

	vpcID := r.Form.Get("VpcId")
	attribute := r.Form.Get("Attribute")

	if vpcID == "" || attribute == "" {
		writeError(w, errInvalidParameter, "VpcId and Attribute are required", http.StatusBadRequest)

		return
	}

	vpcs, err := s.storage.DescribeVpcs(r.Context(), []string{vpcID})
	if err != nil {
		handleError(w, err)

		return
	}

	if len(vpcs) == 0 {
		writeError(w, errCodeInvalidVpcIDNotFound, "The vpc ID '"+vpcID+"' does not exist", http.StatusBadRequest)

		return
	}

	vpc := vpcs[0]

	resp := struct {
		XMLName                          xml.Name      `xml:"DescribeVpcAttributeResponse"`
		Xmlns                            string        `xml:"xmlns,attr"`
		RequestID                        string        `xml:"requestId"`
		VpcID                            string        `xml:"vpcId"`
		EnableDNSHostnames               *xmlBoolValue `xml:"enableDnsHostnames,omitempty"`
		EnableDNSSupport                 *xmlBoolValue `xml:"enableDnsSupport,omitempty"`
		EnableNetworkAddressUsageMetrics *xmlBoolValue `xml:"enableNetworkAddressUsageMetrics,omitempty"`
	}{Xmlns: ec2XMLNS, RequestID: uuid.New().String(), VpcID: vpc.VpcID}

	switch attribute {
	case "enableDnsHostnames":
		resp.EnableDNSHostnames = &xmlBoolValue{Value: vpc.EnableDNSHostnames}
	case "enableDnsSupport":
		resp.EnableDNSSupport = &xmlBoolValue{Value: vpc.EnableDNSSupport}
	case "enableNetworkAddressUsageMetrics":
		resp.EnableNetworkAddressUsageMetrics = &xmlBoolValue{Value: false}
	default:
		writeError(w, errInvalidParameter, "Unsupported attribute: "+attribute, http.StatusBadRequest)

		return
	}

	writeEC2XMLResponse(w, resp)
}

// xmlBoolValue wraps a boolean in the AWS <value>true</value> child shape.
type xmlBoolValue struct {
	Value bool `xml:"value"`
}

// ModifySubnetAttribute handles the ModifySubnetAttribute action.
func (s *Service) ModifySubnetAttribute(w http.ResponseWriter, r *http.Request) {
	if !decodeEC2Form(w, r) {
		return
	}

	subnetID := r.Form.Get("SubnetId")
	if !requireEC2Parameter(w, subnetID == "", "SubnetId") {
		return
	}

	updates, err := subnetAttributeUpdates(r.Form)
	if err != nil {
		handleError(w, err)

		return
	}

	if err := s.storage.ModifySubnetAttribute(r.Context(), subnetID, updates); err != nil {
		handleError(w, err)

		return
	}

	writeEC2XMLResponse(w, struct {
		XMLName   xml.Name `xml:"ModifySubnetAttributeResponse"`
		Xmlns     string   `xml:"xmlns,attr"`
		RequestID string   `xml:"requestId"`
		Return    bool     `xml:"return"`
	}{Xmlns: ec2XMLNS, RequestID: uuid.New().String(), Return: true})
}

// vpcAttributeUpdates extracts EnableDnsHostnames.Value and EnableDnsSupport.Value
// from the form, returning a struct with only the supplied fields populated.
func vpcAttributeUpdates(form url.Values) (VpcAttributeUpdates, error) {
	bools := formBools{form: form}
	u := VpcAttributeUpdates{
		EnableDNSHostnames: bools.get("EnableDnsHostnames.Value"),
		EnableDNSSupport:   bools.get("EnableDnsSupport.Value"),
	}

	return u, bools.err
}

// subnetAttributeUpdates extracts MapPublicIpOnLaunch.Value and
// AssignIpv6AddressOnCreation.Value from the form.
func subnetAttributeUpdates(form url.Values) (SubnetAttributeUpdates, error) {
	bools := formBools{form: form}
	u := SubnetAttributeUpdates{
		MapPublicIPOnLaunch:         bools.get("MapPublicIpOnLaunch.Value"),
		AssignIPv6AddressOnCreation: bools.get("AssignIpv6AddressOnCreation.Value"),
	}

	return u, bools.err
}

// formBools reads the boolean parameters of a form, keeping the error of the
// first value that is not a boolean.
type formBools struct {
	form url.Values
	err  error
}

// get returns the value of the parameter, or nil without one.
func (f *formBools) get(key string) *bool {
	if !f.form.Has(key) {
		return nil
	}

	b, err := strconv.ParseBool(f.form.Get(key))
	if err != nil {
		f.err = cmp.Or(f.err, error(&Error{
			Code:    errInvalidParameter,
			Message: fmt.Sprintf("Value (%s) for parameter %s is invalid. Expecting 'true' or 'false'.", f.form.Get(key), key),
		}))

		return nil
	}

	return &b
}

// readTagRequestForm extracts ResourceId.N and Tag.N.Key/Value pairs from the
// already-parsed AWS Query form. The Query dispatcher calls ParseForm before
// dispatch, but ParseForm is idempotent, so calling it again is safe.
func readTagRequestForm(r *http.Request) ([]string, []Tag, error) {
	if err := r.ParseForm(); err != nil {
		return nil, nil, fmt.Errorf("failed to parse form: %w", err)
	}

	resources := parseIndexedListFromForm(r.Form, "ResourceId")
	tags := parseTagsFromForm(r.Form, "Tag")

	return resources, tags, nil
}

// parseIndexedListFromForm returns values for keys of the form "<prefix>.N",
// ordered by N. Indexes start at 1 in AWS Query but we tolerate any positive
// integer. Missing indexes are skipped.
func parseIndexedListFromForm(form map[string][]string, prefix string) []string {
	type entry struct {
		idx int
		val string
	}

	entries := make([]entry, 0)

	for key, values := range form {
		suffix, ok := strings.CutPrefix(key, prefix+".")
		if !ok || len(values) == 0 {
			continue
		}

		// Reject nested keys like "Tag.1.Key" — only direct numeric suffix counts.
		if strings.Contains(suffix, ".") {
			continue
		}

		n, err := strconv.Atoi(suffix)
		if err != nil {
			continue
		}

		entries = append(entries, entry{idx: n, val: values[0]})
	}

	sort.Slice(entries, func(i, j int) bool { return entries[i].idx < entries[j].idx })

	out := make([]string, 0, len(entries))
	for _, e := range entries {
		out = append(out, e.val)
	}

	return out
}

// parseTagsFromForm reads "<prefix>.N.Key" and "<prefix>.N.Value" pairs.
// A missing Value is treated as empty string.
func parseTagsFromForm(form map[string][]string, prefix string) []Tag {
	keysByIdx := make(map[int]string)
	valsByIdx := make(map[int]string)

	for key, values := range form {
		suffix, ok := strings.CutPrefix(key, prefix+".")
		if !ok || len(values) == 0 {
			continue
		}

		dot := strings.Index(suffix, ".")
		if dot < 0 {
			continue
		}

		n, err := strconv.Atoi(suffix[:dot])
		if err != nil {
			continue
		}

		switch suffix[dot+1:] {
		case "Key":
			keysByIdx[n] = values[0]
		case "Value":
			valsByIdx[n] = values[0]
		}
	}

	indexes := make([]int, 0, len(keysByIdx))
	for n := range keysByIdx {
		indexes = append(indexes, n)
	}

	sort.Ints(indexes)

	tags := make([]Tag, 0, len(indexes))
	for _, n := range indexes {
		tags = append(tags, Tag{Key: keysByIdx[n], Value: valsByIdx[n]})
	}

	return tags
}

// parseTagDeletionsFromForm reads the tags DeleteTags names. Unlike a tag to
// create, one without a Value parameter differs from one with an empty value.
func parseTagDeletionsFromForm(form map[string][]string) []Tag {
	var tags []Tag

	for _, g := range indexedGroups(form, "Tag") {
		key, ok := g["Key"]
		if !ok {
			continue
		}

		value, valued := g["Value"]
		tags = append(tags, Tag{Key: key, Value: value, AnyValue: !valued})
	}

	return tags
}

// parseFiltersFromForm reads "Filter.N.Name" and "Filter.N.Value.M" entries
// into a Name -> []Value map.
func parseFiltersFromForm(form map[string][]string) map[string][]string {
	type filterAcc struct {
		name   string
		values []string
	}

	byIdx := make(map[int]*filterAcc)

	for key, values := range form {
		suffix, ok := strings.CutPrefix(key, "Filter.")
		if !ok || len(values) == 0 {
			continue
		}

		dot := strings.Index(suffix, ".")
		if dot < 0 {
			continue
		}

		n, err := strconv.Atoi(suffix[:dot])
		if err != nil {
			continue
		}

		field := suffix[dot+1:]

		entry, ok := byIdx[n]
		if !ok {
			entry = &filterAcc{}
			byIdx[n] = entry
		}

		switch {
		case field == "Name":
			entry.name = values[0]
		case strings.HasPrefix(field, "Value."):
			entry.values = append(entry.values, values[0])
		}
	}

	out := make(map[string][]string)

	for _, entry := range byIdx {
		if entry.name == "" {
			continue
		}

		out[entry.name] = append(out[entry.name], entry.values...)
	}

	return out
}

// parseTagSpecificationsForResourceType returns the tags that the
// TagSpecification.N entries give resourceType (e.g. "vpc", "subnet"), those of
// the lowest N that has any, or nil.
//
// N and the M of Tag.M are numbers the client picks, so they order entries and
// never size anything.
func parseTagSpecificationsForResourceType(form map[string][]string, resourceType string) []Tag {
	for _, spec := range indexedGroups(form, "TagSpecification") {
		if spec["ResourceType"] != resourceType {
			continue
		}

		if tags := parseTagsFromForm(groupValues(spec), "Tag"); len(tags) > 0 {
			return tags
		}
	}

	return nil
}

// DispatchAction routes the request to the appropriate handler based on Action
// parameter. A request with DryRun set reaches no handler.
func (s *Service) DispatchAction(w http.ResponseWriter, r *http.Request) {
	action := extractAction(r)
	handler := s.getActionHandler(action)

	if handler == nil {
		writeError(w, errInvalidAction, fmt.Sprintf("The action '%s' is not valid", action), http.StatusBadRequest)

		return
	}

	if refuseDryRun(w, r) {
		return
	}

	handler(w, r)
}

// getActionHandler returns the handler function for the given action.
func (s *Service) getActionHandler(action string) func(http.ResponseWriter, *http.Request) {
	handlers := map[string]func(http.ResponseWriter, *http.Request){
		// Instance operations
		"RunInstances":       s.RunInstances,
		"TerminateInstances": s.TerminateInstances,
		"DescribeInstances":  s.DescribeInstances,
		"StartInstances":     s.StartInstances,
		"StopInstances":      s.StopInstances,
		// Security group operations
		"CreateSecurityGroup":           s.CreateSecurityGroup,
		"DeleteSecurityGroup":           s.DeleteSecurityGroup,
		"AuthorizeSecurityGroupIngress": s.AuthorizeSecurityGroupIngress,
		"AuthorizeSecurityGroupEgress":  s.AuthorizeSecurityGroupEgress,
		"DescribeSecurityGroups":        s.DescribeSecurityGroups,
		"DescribeSecurityGroupRules":    s.DescribeSecurityGroupRules,
		"RevokeSecurityGroupIngress":    s.RevokeSecurityGroupIngress,
		"RevokeSecurityGroupEgress":     s.RevokeSecurityGroupEgress,
		// Key pair operations
		"CreateKeyPair":    s.CreateKeyPair,
		"DeleteKeyPair":    s.DeleteKeyPair,
		"DescribeKeyPairs": s.DescribeKeyPairs,
		// VPC operations
		"CreateVpc":    s.CreateVpc,
		"DeleteVpc":    s.DeleteVpc,
		"DescribeVpcs": s.DescribeVpcs,

		"AssociateVpcCidrBlock":    s.AssociateVpcCidrBlock,
		"DisassociateVpcCidrBlock": s.DisassociateVpcCidrBlock,
		// Subnet operations
		"CreateSubnet":    s.CreateSubnet,
		"DeleteSubnet":    s.DeleteSubnet,
		"DescribeSubnets": s.DescribeSubnets,
		// Internet gateway operations
		"CreateInternetGateway":    s.CreateInternetGateway,
		"AttachInternetGateway":    s.AttachInternetGateway,
		"DetachInternetGateway":    s.DetachInternetGateway,
		"DeleteInternetGateway":    s.DeleteInternetGateway,
		"DescribeInternetGateways": s.DescribeInternetGateways,
		// Route table operations
		"CreateRouteTable":    s.CreateRouteTable,
		"CreateRoute":         s.CreateRoute,
		"AssociateRouteTable": s.AssociateRouteTable,
		"DescribeRouteTables": s.DescribeRouteTables,
		// NAT gateway operations
		"CreateNatGateway":    s.CreateNatGateway,
		"DescribeNatGateways": s.DescribeNatGateways,
		// Tag operations
		"CreateTags":   s.CreateTags,
		"DeleteTags":   s.DeleteTags,
		"DescribeTags": s.DescribeTags,
		// VPC / Subnet attribute mutation
		"ModifyVpcAttribute":    s.ModifyVpcAttribute,
		"DescribeVpcAttribute":  s.DescribeVpcAttribute,
		"ModifySubnetAttribute": s.ModifySubnetAttribute,
		// Region / availability zone discovery
		"DescribeRegions":           s.DescribeRegions,
		"DescribeAvailabilityZones": s.DescribeAvailabilityZones,
		// AMI catalog
		"DescribeImages": s.DescribeImages,
	}

	return s.allHandlers(handlers)[action]
}

// convertToXMLInstance converts an Instance to XMLInstance.
func convertToXMLInstance(inst *Instance) XMLInstance {
	groupSet := make([]XMLGroupIdentifier, 0, len(inst.SecurityGroups))
	for _, sg := range inst.SecurityGroups {
		groupSet = append(groupSet, XMLGroupIdentifier(sg))
	}

	out := XMLInstance{
		InstanceID:            inst.InstanceID,
		ImageID:               inst.ImageID,
		AmiLaunchIndex:        inst.LaunchIndex,
		InstanceType:          inst.InstanceType,
		Lifecycle:             inst.Lifecycle,
		InstanceState:         XMLInstanceState{Code: inst.State.Code, Name: inst.State.Name},
		PrivateIPAddress:      inst.PrivateIPAddress,
		IPAddress:             inst.PublicIPAddress,
		KeyName:               inst.KeyName,
		LaunchTime:            formatEC2Time(inst.LaunchTime),
		Placement:             XMLPlacement{AvailabilityZone: inst.AvailabilityZone, Tenancy: inst.Tenancy},
		SourceDestCheck:       !inst.SourceDestCheckDisabled,
		EbsOptimized:          inst.EbsOptimized,
		GroupSet:              XMLGroupSet{Items: groupSet},
		BlockDeviceMapping:    convertToXMLBlockDevices(inst.BlockDeviceMappings),
		PrivateDNSName:        inst.PrivateDNSName,
		DNSName:               inst.PublicDNSName,
		Architecture:          inst.Architecture,
		RootDeviceType:        rootDeviceEBS,
		RootDeviceName:        inst.RootDeviceName,
		VirtualizationType:    virtualizationHVM,
		Hypervisor:            hypervisorXen,
		EnaSupport:            instanceEnaSupport(inst),
		SriovNetSupport:       instanceSriovSupport(inst),
		SubnetID:              inst.SubnetID,
		VpcID:                 inst.VpcID,
		TagSet:                convertToXMLTagSet(inst.Tags),
		Monitoring:            XMLMonitor{State: monitoringState(inst)},
		HibernationOptions:    XMLConfigured{Configured: inst.HibernationConfigured},
		EnclaveOptions:        XMLEnabled{Enabled: inst.EnclaveEnabled},
		MetadataOptions:       convertToXMLMetadataOptions(&inst.Metadata),
		MaintenanceOptions:    XMLMaintenanceOptions{AutoRecovery: autoRecoveryDefault},
		PrivateDNSNameOptions: XMLPrivateDNSNameOptions{HostnameType: hostnameTypeIPName},
		CapacityReservation:   XMLCapacityReservation{CapacityReservationPreference: capacityReservationOpen},
	}

	if inst.CPUCoreCount > 0 {
		out.CPUOptions = &XMLCPUOptions{CoreCount: inst.CPUCoreCount, ThreadsPerCore: inst.CPUThreadsPerCore}
	}

	if inst.IamInstanceProfileARN != "" {
		out.IamInstanceProfile = &XMLIamInstanceProfile{
			Arn: inst.IamInstanceProfileARN,
			ID:  instanceProfileID(inst.IamInstanceProfileARN),
		}
	}

	return out
}

// convertToXMLMetadataOptions converts the metadata options of an instance.
func convertToXMLMetadataOptions(m *InstanceMetadata) XMLMetadataOptions {
	return XMLMetadataOptions{
		State:                   metadataStateApplied,
		HTTPTokens:              m.HTTPTokens,
		HTTPPutResponseHopLimit: m.HTTPPutResponseHops,
		HTTPEndpoint:            m.HTTPEndpoint,
		HTTPProtocolIPv6:        m.HTTPProtocolIPv6,
		InstanceMetadataTags:    m.InstanceMetadataTags,
	}
}

// monitoringState is the detailed monitoring state of an instance.
func monitoringState(inst *Instance) string {
	if inst.MonitoringEnabled {
		return monitoringEnabled
	}

	return monitoringDisabled
}

// instanceProfileID derives the stable unique ID of an instance profile from
// its ARN, in the shape IAM issues them.
func instanceProfileID(arn string) string {
	sum := sha256.Sum256([]byte(arn))

	return "AIPA" + strings.ToUpper(hex.EncodeToString(sum[:]))[:instanceProfileIDLength]
}

// convertToXMLBlockDevices converts the volumes attached to an instance to
// their wire form, or nil when none is attached.
func convertToXMLBlockDevices(mappings []InstanceBlockDeviceMapping) *XMLInstanceBlockDeviceSet {
	if len(mappings) == 0 {
		return nil
	}

	items := make([]XMLInstanceBlockDevice, 0, len(mappings))
	for _, bdm := range mappings {
		items = append(items, XMLInstanceBlockDevice{
			DeviceName: bdm.DeviceName,
			Ebs: XMLInstanceEbsDevice{
				VolumeID:            bdm.VolumeID,
				Status:              bdm.Status,
				AttachTime:          formatEC2Time(bdm.AttachTime),
				DeleteOnTermination: bdm.DeleteOnTermination,
			},
		})
	}

	return &XMLInstanceBlockDeviceSet{Items: items}
}

// convertToXMLInstanceStateChangeSet converts instance state changes to XML format.
func convertToXMLInstanceStateChangeSet(changes []InstanceStateChange) XMLInstanceStateChangeSet {
	items := make([]XMLInstanceStateChange, 0, len(changes))
	for _, c := range changes {
		items = append(items, XMLInstanceStateChange{
			InstanceID:    c.InstanceID,
			CurrentState:  XMLInstanceState{Code: c.CurrentState.Code, Name: c.CurrentState.Name},
			PreviousState: XMLInstanceState{Code: c.PreviousState.Code, Name: c.PreviousState.Name},
		})
	}

	return XMLInstanceStateChangeSet{Items: items}
}

// readEC2JSONRequest reads and decodes JSON request body.
func readEC2JSONRequest(r *http.Request, v any) error {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return fmt.Errorf("failed to read request body: %w", err)
	}

	if len(body) == 0 {
		return nil
	}

	if err := json.Unmarshal(body, v); err != nil {
		return fmt.Errorf("failed to unmarshal JSON: %w", err)
	}

	return nil
}

// decodeEC2Request decodes the JSON request body into req, writing the
// standard EC2 decode-failure error and returning false on failure.
func decodeEC2Request(w http.ResponseWriter, r *http.Request, req any) bool {
	if err := readEC2JSONRequest(r, req); err != nil {
		writeError(w, errInvalidParameter, "Failed to parse request body", http.StatusBadRequest)

		return false
	}

	return true
}

// decodeEC2Form parses the request's form data, writing the standard EC2
// form-parse-failure error and returning false on failure.
func decodeEC2Form(w http.ResponseWriter, r *http.Request) bool {
	if err := r.ParseForm(); err != nil {
		writeError(w, errInvalidParameter, "Failed to parse form data", http.StatusBadRequest)

		return false
	}

	return true
}

// requireEC2Parameter writes the EC2 MissingParameter error for the parameter
// and returns false if missing is true.
func requireEC2Parameter(w http.ResponseWriter, missing bool, name string) bool {
	if missing {
		writeError(w, errCodeMissingParameter, "The request must contain the parameter "+name, http.StatusBadRequest)

		return false
	}

	return true
}

// extractAction extracts the action name from the request.
// It tries X-Amz-Target header first (set by QueryProtocolDispatcher),
// then falls back to URL query parameter.
func extractAction(r *http.Request) string {
	// Try X-Amz-Target header (format: "AmazonEC2.ActionName").
	target := r.Header.Get("X-Amz-Target")
	if target != "" {
		if idx := strings.LastIndex(target, "."); idx >= 0 {
			return target[idx+1:]
		}
	}

	// Fallback to URL query parameter.
	return r.URL.Query().Get("Action")
}

// writeEC2XMLResponse writes an XML response with HTTP 200 OK.
func writeEC2XMLResponse(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "text/xml; charset=utf-8")

	if id := reflect.Indirect(reflect.ValueOf(v)).FieldByName("RequestID"); id.IsValid() {
		setRequestIDHeaders(w, id.String())
	}

	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(xml.Header))
	_ = xml.NewEncoder(w).Encode(v)
}

// setRequestIDHeaders names the request in the two headers clients read it
// from, so they agree with the body.
func setRequestIDHeaders(w http.ResponseWriter, requestID string) {
	w.Header().Set("x-amz-request-id", requestID)
	w.Header().Set("x-amzn-RequestId", requestID)
}

// writeError writes an EC2 error response in XML format.
func writeError(w http.ResponseWriter, code, message string, status int) {
	requestID := uuid.New().String()

	w.Header().Set("Content-Type", "text/xml; charset=utf-8")
	setRequestIDHeaders(w, requestID)
	w.WriteHeader(status)
	_, _ = w.Write([]byte(xml.Header))
	_ = xml.NewEncoder(w).Encode(XMLErrorResponse{
		Errors: XMLErrors{
			Error: XMLError{
				Code:    code,
				Message: message,
			},
		},
		RequestID: requestID,
	})
}

// handleError handles EC2 errors and writes the appropriate response.
func handleError(w http.ResponseWriter, err error) {
	var ec2Err *Error
	if errors.As(err, &ec2Err) {
		writeError(w, ec2Err.Code, ec2Err.Message, http.StatusBadRequest)

		return
	}

	writeError(w, errInternalError, "Internal server error", http.StatusInternalServerError)
}

// convertToXMLVpc converts a Vpc to XMLVpc.
func convertToXMLVpc(vpc *Vpc) XMLVpc {
	associations := make([]XMLVpcCidrBlockAssociation, 0, len(vpc.CidrBlockAssociations))
	for _, a := range vpc.CidrBlockAssociations {
		associations = append(associations, convertToXMLVpcAssociation(a))
	}

	return XMLVpc{
		VpcID:           vpc.VpcID,
		CidrBlock:       vpc.CidrBlock,
		State:           vpc.State,
		IsDefault:       vpc.IsDefault,
		InstanceTenancy: vpc.InstanceTenancy,
		TagSet:          convertToXMLTagSet(vpc.Tags),

		CidrBlockAssociationSet: XMLVpcCidrBlockAssociationSet{Items: associations},
	}
}

// convertToXMLSubnet converts a Subnet to XMLSubnet.
func convertToXMLSubnet(subnet *Subnet) XMLSubnet {
	return XMLSubnet{
		SubnetID:                    subnet.SubnetID,
		VpcID:                       subnet.VpcID,
		CidrBlock:                   subnet.CidrBlock,
		AvailabilityZone:            subnet.AvailabilityZone,
		AvailabilityZoneID:          subnet.AvailabilityZoneID(),
		AvailableIPAddressCount:     subnet.AvailableIPAddressCount,
		State:                       subnet.State,
		MapPublicIPOnLaunch:         subnet.MapPublicIPOnLaunch,
		AssignIPv6AddressOnCreation: subnet.AssignIPv6AddressOnCreation,
		TagSet:                      convertToXMLTagSet(subnet.Tags),
	}
}

// convertToXMLInternetGateway converts an InternetGateway to XMLInternetGateway.
func convertToXMLInternetGateway(igw *InternetGateway) XMLInternetGateway {
	attachments := make([]XMLInternetGatewayAttachment, 0, len(igw.Attachments))
	for _, a := range igw.Attachments {
		attachments = append(attachments, XMLInternetGatewayAttachment(a))
	}

	return XMLInternetGateway{
		InternetGatewayID: igw.InternetGatewayID,
		AttachmentSet:     XMLInternetGatewayAttachmentSet{Items: attachments},
		TagSet:            convertToXMLTagSet(igw.Tags),
	}
}

// convertToXMLRouteTable converts a RouteTable to XMLRouteTable.
func convertToXMLRouteTable(rt *RouteTable) XMLRouteTable {
	routes := make([]XMLRoute, 0, len(rt.Routes))
	for i := range rt.Routes {
		routes = append(routes, XMLRoute(rt.Routes[i]))
	}

	associations := make([]XMLRouteTableAssociation, 0, len(rt.Associations))
	for _, a := range rt.Associations {
		associations = append(associations, XMLRouteTableAssociation{
			RouteTableAssociationID: a.RouteTableAssociationID,
			RouteTableID:            a.RouteTableID,
			SubnetID:                a.SubnetID,
			Main:                    a.Main,
			AssociationState:        XMLRouteTableAssociationState{State: associationStateAssociated},
		})
	}

	return XMLRouteTable{
		RouteTableID:   rt.RouteTableID,
		VpcID:          rt.VpcID,
		RouteSet:       XMLRouteSet{Items: routes},
		AssociationSet: XMLRouteTableAssociationSet{Items: associations},
		TagSet:         convertToXMLTagSet(rt.Tags),
	}
}

// DescribeSecurityGroups handles the DescribeSecurityGroups action. It honours
// GroupId.N, GroupName.N, Filter.N, MaxResults and NextToken. Without any,
// every SG in storage is returned. GroupName.N names a group of the default VPC
// only; the group-name filter matches in every VPC.
func (s *Service) DescribeSecurityGroups(w http.ResponseWriter, r *http.Request) {
	if !decodeEC2Form(w, r) {
		return
	}

	groupIDs := parseIndexedListFromForm(r.Form, "GroupId")
	groupNames := parseIndexedListFromForm(r.Form, "GroupName")

	sgs, err := s.storage.DescribeSecurityGroups(r.Context(), groupIDs, groupNames)
	if err != nil {
		handleError(w, err)

		return
	}

	referenced, err := s.referencedGroupNames(r.Context(), parseFiltersFromForm(r.Form))
	if err != nil {
		handleError(w, err)

		return
	}

	sgs, next, err := describePage(securityGroupFilters(referenced), sgs,
		func(sg *SecurityGroup) string { return sg.GroupID }, r.Form, maxPageResults)
	if err != nil {
		handleError(w, err)

		return
	}

	items := make([]XMLSecurityGroup, 0, len(sgs))
	for _, sg := range sgs {
		items = append(items, convertToXMLSecurityGroup(sg))
	}

	writeEC2XMLResponse(w, XMLDescribeSecurityGroupsResponse{
		Xmlns:             ec2XMLNS,
		RequestID:         uuid.New().String(),
		SecurityGroupInfo: XMLSecurityGroupInfo{Items: items},
		NextToken:         next,
	})
}

// convertToXMLNatGateway converts a NatGateway to XMLNatGateway.
func convertToXMLNatGateway(natgw *NatGateway) XMLNatGateway {
	out := XMLNatGateway{
		NatGatewayID:     natgw.NatGatewayID,
		SubnetID:         natgw.SubnetID,
		VpcID:            natgw.VpcID,
		State:            natgw.State,
		ConnectivityType: natgw.ConnectivityType,
		TagSet:           convertToXMLTagSet(natgw.Tags),
	}

	if !natgw.DeleteTime.IsZero() {
		out.DeleteTime = formatEC2Time(natgw.DeleteTime)
	}

	if natgw.NetworkInterfaceID != "" {
		out.NatGatewayAddressSet.Items = []XMLNatGatewayAddress{{
			AllocationID:       natgw.AllocationID,
			AssociationID:      natgw.AssociationID,
			IsPrimary:          true,
			NetworkInterfaceID: natgw.NetworkInterfaceID,
			PrivateIP:          natgw.PrivateIPAddress,
			PublicIP:           natgw.PublicIP,
			Status:             natGatewayAddressStatusSucceeded,
		}}
	}

	return out
}
