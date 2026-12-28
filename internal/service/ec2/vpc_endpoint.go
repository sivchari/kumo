package ec2

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/sivchari/kumo/internal/service"
)

const (
	vpcEndpointIDPrefix     = "vpce-"
	resourceTypeVpcEndpoint = "vpc-endpoint"

	vpcEndpointTypeGateway   = "Gateway"
	vpcEndpointTypeInterface = "Interface"

	interfaceTypeVpcEndpoint    = "vpc_endpoint"
	networkInterfaceStatusInUse = "in-use"

	ipAddressTypeIPv4 = "ipv4"

	// awsServicePrefix starts the names of the endpoint services of AWS.
	awsServicePrefix = "com.amazonaws."

	// chinaNamePrefix comes before awsServicePrefix in the names of some
	// services of the China regions.
	chinaNamePrefix = "cn."

	// awsNamePrefix starts the names that spell a whole host name in reverse,
	// such as aws.api.us-east-1.qbusiness.
	awsNamePrefix = "aws."

	// defaultEndpointPolicy allows full access, which AWS attaches to an
	// endpoint created without a policy.
	defaultEndpointPolicy = `{"Version":"2008-10-17","Statement":[{"Effect":"Allow","Principal":"*","Action":"*","Resource":"*"}]}`

	errCodeInvalidParameter               = "InvalidParameter"
	errCodeInvalidServiceName             = "InvalidServiceName"
	errCodeInvalidPolicyDocument          = "InvalidPolicyDocument"
	errCodeInvalidVpcEndpointType         = "InvalidVpcEndpointType"
	errCodeInvalidVpcEndpointIDNotFound   = "InvalidVpcEndpointId.NotFound"
	errCodeInvalidVpcEndpointNotFound     = "InvalidVpcEndpoint.NotFound"
	errCodeInvalidNetworkInterfaceInUse   = "InvalidNetworkInterface.InUse"
	errCodeDuplicateSubnetsInSameZone     = "DuplicateSubnetsInSameZone"
	errCodeRouteAlreadyExists             = "RouteAlreadyExists"
	msgInvalidVpcEndpointIDNotFoundFormat = "The Vpc Endpoint Id '%s' does not exist"
)

// gatewayServices are the services that gateway endpoints reach.
var gatewayServices = []string{"dynamodb", "s3", "s3express"}

// regionLabel matches the name of a region, such as us-east-1, among the labels
// of a service name.
var regionLabel = regexp.MustCompile(`^[a-z]{2,4}(-[a-z]+)+-\d+$`)

// requesterManaged reports whether a service created the interface for a
// resource of its own, which restricts what users may do with it.
func (n *NetworkInterface) requesterManaged() bool {
	return n.VpcEndpointID != "" || n.NatGatewayID != ""
}

// endpointPlan is a change to an endpoint that has passed every check.
type endpointPlan struct {
	routeTables []string
	subnets     []string
	groups      []GroupIdentifier
	// addresses are the addresses of the interfaces of the added subnets.
	addresses map[string]string
}

// CreateVpcEndpoint creates a gateway or interface endpoint. A repeat of a
// request with the same client token returns the endpoint of the first one.
func (m *MemoryStorage) CreateVpcEndpoint(_ context.Context, req *CreateVpcEndpointRequest) (*VpcEndpoint, error) {
	digest, err := requestDigest(req)
	if err != nil {
		return nil, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if earlier, found, err := m.endpointByTokenLocked(req.ClientToken, digest); err != nil || found {
		return earlier, err
	}

	endpoint, err := m.newVpcEndpointLocked(req)
	if err != nil {
		return nil, err
	}

	endpoint.ClientToken, endpoint.RequestDigest = req.ClientToken, digest

	plan, err := m.planEndpointLocked(endpoint, &req.Change)
	if err != nil {
		return nil, err
	}

	m.VpcEndpoints[endpoint.VpcEndpointID] = endpoint
	m.applyEndpointPlanLocked(endpoint, plan, &req.Change)
	m.saveLocked()

	return m.vpcEndpointViewLocked(endpoint), nil
}

// ModifyVpcEndpoint changes the route tables, subnets, security groups, policy
// and DNS settings of an endpoint. Nothing changes when any part is refused.
func (m *MemoryStorage) ModifyVpcEndpoint(_ context.Context, req *ModifyVpcEndpointRequest) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	endpoint, ok := m.VpcEndpoints[req.VpcEndpointID]
	if !ok {
		return vpcEndpointNotFound(req.VpcEndpointID)
	}

	plan, err := m.planEndpointLocked(endpoint, &req.Change)
	if err != nil {
		return err
	}

	m.applyEndpointPlanLocked(endpoint, plan, &req.Change)
	m.saveLocked()

	return nil
}

// DeleteVpcEndpoints deletes the endpoints with their routes and network
// interfaces, and returns the IDs that name no endpoint.
func (m *MemoryStorage) DeleteVpcEndpoints(_ context.Context, ids []string) []string {
	m.mu.Lock()
	defer m.mu.Unlock()

	var missing []string

	for _, id := range ids {
		endpoint, ok := m.VpcEndpoints[id]
		if !ok {
			missing = append(missing, id)

			continue
		}

		for _, routeTableID := range endpoint.RouteTableIDs {
			m.removeEndpointRouteLocked(routeTableID, id)
		}

		for _, subnetID := range endpoint.SubnetIDs {
			m.removeEndpointInterfaceLocked(id, subnetID)
		}

		delete(m.VpcEndpoints, id)
		m.DeletedRouteTargets[id] = true
	}

	m.saveLocked()

	return missing
}

// DescribeVpcEndpoints returns the endpoints with the IDs, or all of them when
// none is given.
func (m *MemoryStorage) DescribeVpcEndpoints(_ context.Context, ids []string) ([]*VpcEndpoint, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	if len(ids) == 0 {
		ids = slices.Collect(maps.Keys(m.VpcEndpoints))
	}

	out := make([]*VpcEndpoint, 0, len(ids))

	for _, id := range ids {
		endpoint, ok := m.VpcEndpoints[id]
		if !ok {
			return nil, vpcEndpointNotFound(id)
		}

		out = append(out, m.vpcEndpointViewLocked(endpoint))
	}

	return out, nil
}

func vpcEndpointNotFound(id string) error {
	return &Error{
		Code:    errCodeInvalidVpcEndpointIDNotFound,
		Message: fmt.Sprintf(msgInvalidVpcEndpointIDNotFoundFormat, id),
	}
}

// endpointByTokenLocked returns the endpoint created with the client token, and
// whether there is one. A token used with other parameters is an error. The
// caller must hold the lock.
func (m *MemoryStorage) endpointByTokenLocked(token, digest string) (*VpcEndpoint, bool, error) {
	if token == "" {
		return nil, false, nil
	}

	for _, endpoint := range m.VpcEndpoints {
		if endpoint.ClientToken != token {
			continue
		}

		if endpoint.RequestDigest != digest {
			return nil, false, idempotentParameterMismatch()
		}

		return m.vpcEndpointViewLocked(endpoint), true, nil
	}

	return nil, false, nil
}

// newVpcEndpointLocked returns an endpoint that is in no route table or subnet
// yet. The caller must hold the lock.
func (m *MemoryStorage) newVpcEndpointLocked(req *CreateVpcEndpointRequest) (*VpcEndpoint, error) {
	if _, ok := m.Vpcs[req.VpcID]; !ok {
		return nil, &Error{
			Code:    errCodeInvalidVpcIDNotFound,
			Message: fmt.Sprintf("The vpc ID '%s' does not exist", req.VpcID),
		}
	}

	region := cmp.Or(req.Region, m.region)
	serviceRegion := cmp.Or(req.ServiceRegion, region)

	if err := checkEndpointService(req.VpcEndpointType, req.ServiceName, region, serviceRegion); err != nil {
		return nil, err
	}

	endpoint := &VpcEndpoint{
		VpcEndpointID:   newResourceID(vpcEndpointIDPrefix),
		VpcID:           req.VpcID,
		ServiceName:     req.ServiceName,
		ServiceRegion:   serviceRegion,
		VpcEndpointType: req.VpcEndpointType,
		PolicyDocument:  defaultEndpointPolicy,
		CreateTime:      time.Now().UTC(),
		Tags:            slices.Clone(req.Tags),
	}

	if req.VpcEndpointType == vpcEndpointTypeInterface {
		endpoint.IPAddressType, endpoint.DNSRecordIPType = ipAddressTypeIPv4, ipAddressTypeIPv4
	}

	return endpoint, nil
}

// checkEndpointService checks that an endpoint of the type, in region, can
// reach the named service hosted in serviceRegion. Only an interface endpoint
// reaches a service of another region.
func checkEndpointService(endpointType, name, region, serviceRegion string) error {
	labels := strings.Split(name, ".")
	if i := slices.IndexFunc(labels, regionLabel.MatchString); i >= 0 && labels[i] != serviceRegion {
		return invalidServiceName(name)
	}

	switch endpointType {
	case vpcEndpointTypeGateway:
		if serviceRegion != region {
			return &Error{
				Code:    errCodeInvalidParameter,
				Message: "A gateway endpoint reaches the services of its own region only",
			}
		}

		// A gateway service name is "com.amazonaws.<region>.<service>".
		svc, ok := strings.CutPrefix(name, awsServicePrefix+region+".")
		if !ok || !slices.Contains(gatewayServices, svc) {
			return invalidServiceName(name)
		}
	case vpcEndpointTypeInterface:
		if !namesInterfaceService(name, serviceRegion) {
			return invalidServiceName(name)
		}
	default:
		return &Error{
			Code:    errCodeInvalidVpcEndpointType,
			Message: fmt.Sprintf("kumo supports Gateway and Interface endpoints, not '%s'", endpointType),
		}
	}

	return nil
}

// namesInterfaceService reports whether the name can be that of a service of
// AWS in the region. The China regions start some names with "cn.".
func namesInterfaceService(name, region string) bool {
	if chinaRegion(region) {
		name = strings.TrimPrefix(name, chinaNamePrefix)
	}

	return strings.HasPrefix(name, awsServicePrefix) || strings.HasPrefix(name, awsNamePrefix)
}

func chinaRegion(region string) bool {
	return strings.HasPrefix(region, "cn-")
}

func invalidServiceName(name string) error {
	return &Error{
		Code:    errCodeInvalidServiceName,
		Message: fmt.Sprintf("The Vpc Endpoint Service '%s' does not exist", name),
	}
}

// planEndpointLocked checks the change and returns what the endpoint holds
// after it. The caller must hold the lock.
func (m *MemoryStorage) planEndpointLocked(endpoint *VpcEndpoint, change *VpcEndpointChange) (*endpointPlan, error) {
	if err := checkMembersOfType(endpoint.VpcEndpointType, change); err != nil {
		return nil, err
	}

	if err := m.checkEndpointSettingsLocked(endpoint.VpcID, change); err != nil {
		return nil, err
	}

	if err := m.checkPrivateDNSFreeLocked(endpoint, change); err != nil {
		return nil, err
	}

	plan := &endpointPlan{
		routeTables: changedIDs(endpoint.RouteTableIDs, change.AddRouteTableIDs, change.RemoveRouteTableIDs),
		subnets:     changedIDs(endpoint.SubnetIDs, change.AddSubnetIDs, change.RemoveSubnetIDs),
	}

	if err := m.checkEndpointRouteTablesLocked(endpoint, plan.routeTables); err != nil {
		return nil, err
	}

	if endpoint.VpcEndpointType != vpcEndpointTypeInterface {
		return plan, nil
	}

	groups, err := m.endpointGroupsLocked(endpoint, change)
	if err != nil {
		return nil, err
	}

	addresses, err := m.endpointAddressesLocked(endpoint, plan.subnets, change.SubnetIPv4)
	if err != nil {
		return nil, err
	}

	plan.groups, plan.addresses = groups, addresses

	return plan, nil
}

// checkMembersOfType refuses the members that mean nothing for an endpoint of
// the type: route tables belong to gateway endpoints, and subnets, security
// groups and DNS settings to interface endpoints.
func checkMembersOfType(endpointType string, change *VpcEndpointChange) error {
	var refused bool

	if endpointType == vpcEndpointTypeGateway {
		refused = len(change.AddSubnetIDs)+len(change.RemoveSubnetIDs)+
			len(change.AddSecurityGroupIDs)+len(change.RemoveSecurityGroupIDs) > 0 ||
			change.IPAddressType != "" || change.DNSRecordIPType != "" ||
			(change.PrivateDNS != nil && *change.PrivateDNS)
	} else {
		refused = len(change.AddRouteTableIDs)+len(change.RemoveRouteTableIDs) > 0
	}

	if !refused {
		return nil
	}

	return &Error{
		Code:    errCodeInvalidParameter,
		Message: "A parameter of the request is not supported for a VPC endpoint of type " + endpointType,
	}
}

// checkEndpointSettingsLocked checks the policy, address family and private
// DNS setting of a change. The caller must hold the lock.
func (m *MemoryStorage) checkEndpointSettingsLocked(vpcID string, change *VpcEndpointChange) error {
	if change.ResetPolicy && change.PolicyDocument != "" {
		return &Error{
			Code:    errCodeInvalidParameterCombination,
			Message: "ResetPolicy cannot be specified together with PolicyDocument",
		}
	}

	if change.PolicyDocument != "" && !json.Valid([]byte(change.PolicyDocument)) {
		return &Error{Code: errCodeInvalidPolicyDocument, Message: "The policy document is not valid JSON"}
	}

	for _, ipType := range []string{change.IPAddressType, change.DNSRecordIPType} {
		if ipType != "" && ipType != ipAddressTypeIPv4 {
			return &Error{Code: errCodeInvalidParameter, Message: "kumo supports IPv4 endpoints only"}
		}
	}

	if change.PrivateDNS == nil || !*change.PrivateDNS {
		return nil
	}

	if vpc, ok := m.Vpcs[vpcID]; ok && vpc.EnableDNSSupport && vpc.EnableDNSHostnames {
		return nil
	}

	return &Error{
		Code: errCodeInvalidParameter,
		Message: "Enabling private DNS requires both enableDnsSupport and enableDnsHostnames " +
			"VPC attributes set to true",
	}
}

// checkPrivateDNSFreeLocked refuses to enable private DNS when another
// endpoint of the VPC holds the name of the service. The caller must hold the
// lock.
func (m *MemoryStorage) checkPrivateDNSFreeLocked(endpoint *VpcEndpoint, change *VpcEndpointChange) error {
	if change.PrivateDNS == nil || !*change.PrivateDNS {
		return nil
	}

	domain := serviceDNSName(endpoint)

	for id, other := range m.VpcEndpoints {
		if id != endpoint.VpcEndpointID && other.VpcID == endpoint.VpcID && other.PrivateDNS && serviceDNSName(other) == domain {
			return &Error{
				Code: errCodeInvalidParameter,
				Message: fmt.Sprintf("private-dns-enabled cannot be set because there is already a conflicting "+
					"DNS domain for %s in the VPC %s", domain, endpoint.VpcID),
			}
		}
	}

	return nil
}

// changedIDs returns held without removed and with added, each ID once.
func changedIDs(held, added, removed []string) []string {
	out := make([]string, 0, len(held)+len(added))

	for _, id := range slices.Concat(held, added) {
		if !slices.Contains(removed, id) && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}

	return out
}

// checkEndpointRouteTablesLocked checks the route tables the endpoint newly
// joins: each must be of its VPC and have no route to the same prefix list.
// The caller must hold the lock.
func (m *MemoryStorage) checkEndpointRouteTablesLocked(endpoint *VpcEndpoint, routeTableIDs []string) error {
	listID := prefixListID(endpoint.ServiceName)

	for _, id := range routeTableIDs {
		if slices.Contains(endpoint.RouteTableIDs, id) {
			continue
		}

		rt, err := m.routeTableLocked(id)
		if err != nil {
			return err
		}

		if rt.VpcID != endpoint.VpcID {
			return &Error{
				Code:    errInvalidParameter,
				Message: fmt.Sprintf("Route table %s does not belong to VPC %s", id, endpoint.VpcID),
			}
		}

		if slices.ContainsFunc(rt.Routes, func(r Route) bool { return r.DestinationPrefixListID == listID }) {
			return &Error{
				Code: errCodeRouteAlreadyExists,
				Message: fmt.Sprintf("Route table %s already has a route with destination-prefix-list-id %s",
					id, listID),
			}
		}
	}

	return nil
}

// endpointGroupsLocked returns the security groups of an interface endpoint
// after the change: each must be of its VPC, and an endpoint left with none
// gets the default group. The caller must hold the lock.
func (m *MemoryStorage) endpointGroupsLocked(endpoint *VpcEndpoint, change *VpcEndpointChange) ([]GroupIdentifier, error) {
	held := make([]string, 0, len(endpoint.Groups))
	for _, g := range endpoint.Groups {
		held = append(held, g.GroupID)
	}

	ids := changedIDs(held, change.AddSecurityGroupIDs, change.RemoveSecurityGroupIDs)

	if len(ids) == 0 {
		if sg := m.defaultSecurityGroupLocked(endpoint.VpcID); sg != nil {
			ids = []string{sg.GroupID}
		}
	}

	for _, id := range ids {
		if sg, ok := m.SecurityGroups[id]; !ok || m.vpcScopeLocked(sg.VpcID) != endpoint.VpcID {
			return nil, &Error{
				Code:    errCodeInvalidGroupNotFound,
				Message: fmt.Sprintf("The security group '%s' does not exist", id),
			}
		}
	}

	return m.groupIdentifiersLocked(ids)
}

// endpointAddressesLocked checks the subnets of the endpoint, which must be of
// its VPC and in distinct availability zones, and picks the address of each
// interface to be created. The caller must hold the lock.
func (m *MemoryStorage) endpointAddressesLocked(endpoint *VpcEndpoint, subnetIDs []string, requested map[string]string) (map[string]string, error) {
	addresses := make(map[string]string, len(subnetIDs))
	zones := make(map[string]bool, len(subnetIDs))

	for _, id := range subnetIDs {
		subnet, ok := m.Subnets[id]
		if !ok || subnet.VpcID != endpoint.VpcID {
			return nil, &Error{
				Code:    errCodeInvalidSubnetIDNotFound,
				Message: fmt.Sprintf("The subnet ID '%s' does not exist", id),
			}
		}

		if zones[subnet.AvailabilityZone] {
			return nil, &Error{
				Code:    errCodeDuplicateSubnetsInSameZone,
				Message: "Found another VPC endpoint subnet in the availability zone of " + id,
			}
		}

		zones[subnet.AvailabilityZone] = true

		if slices.Contains(endpoint.SubnetIDs, id) {
			continue
		}

		address, err := m.subnetIPLocked(subnet, requested[id])
		if err != nil {
			return nil, err
		}

		addresses[id] = address
	}

	return addresses, nil
}

// applyEndpointPlanLocked makes the endpoint hold what the plan says, adding
// and removing the routes and interfaces that follow from it. The caller must
// hold the lock.
func (m *MemoryStorage) applyEndpointPlanLocked(endpoint *VpcEndpoint, plan *endpointPlan, change *VpcEndpointChange) {
	m.applyEndpointRoutesLocked(endpoint, plan.routeTables)

	for _, id := range endpoint.SubnetIDs {
		if !slices.Contains(plan.subnets, id) {
			m.removeEndpointInterfaceLocked(endpoint.VpcEndpointID, id)
		}
	}

	endpoint.SubnetIDs, endpoint.Groups = plan.subnets, plan.groups

	for _, eni := range m.NetworkInterfaces {
		if eni.VpcEndpointID == endpoint.VpcEndpointID {
			eni.Groups = slices.Clone(plan.groups)
		}
	}

	for _, id := range plan.subnets {
		if address, ok := plan.addresses[id]; ok {
			m.addEndpointInterfaceLocked(endpoint.VpcEndpointID, id, address, plan.groups)
		}
	}

	switch {
	case change.ResetPolicy:
		endpoint.PolicyDocument = defaultEndpointPolicy
	case change.PolicyDocument != "":
		endpoint.PolicyDocument = change.PolicyDocument
	}

	if change.PrivateDNS != nil {
		endpoint.PrivateDNS = *change.PrivateDNS
	}
}

// applyEndpointRoutesLocked moves the routes of a gateway endpoint to the
// route tables. The caller must hold the lock.
func (m *MemoryStorage) applyEndpointRoutesLocked(endpoint *VpcEndpoint, routeTableIDs []string) {
	for _, id := range endpoint.RouteTableIDs {
		if !slices.Contains(routeTableIDs, id) {
			m.removeEndpointRouteLocked(id, endpoint.VpcEndpointID)
		}
	}

	for _, id := range routeTableIDs {
		if rt, ok := m.RouteTables[id]; ok && !slices.Contains(endpoint.RouteTableIDs, id) {
			rt.Routes = append(rt.Routes, Route{
				DestinationPrefixListID: prefixListID(endpoint.ServiceName),
				RouteTarget:             RouteTarget{GatewayID: endpoint.VpcEndpointID},
				State:                   routeStateActive,
				Origin:                  routeOriginCreateRoute,
			})
		}
	}

	endpoint.RouteTableIDs = routeTableIDs
}

// removeEndpointRouteLocked removes the prefix list route of the endpoint from
// the route table. A route a user pointed at the endpoint stays. The caller
// must hold the lock.
func (m *MemoryStorage) removeEndpointRouteLocked(routeTableID, endpointID string) {
	if rt, ok := m.RouteTables[routeTableID]; ok {
		rt.Routes = slices.DeleteFunc(rt.Routes, func(r Route) bool {
			return r.GatewayID == endpointID && r.DestinationPrefixListID != ""
		})
	}
}

// addEndpointInterfaceLocked creates the network interface of an endpoint in a
// subnet. The caller must hold the lock.
func (m *MemoryStorage) addEndpointInterfaceLocked(endpointID, subnetID, address string, groups []GroupIdentifier) {
	subnet := m.Subnets[subnetID]
	eni := &NetworkInterface{
		NetworkInterfaceID: newResourceID(networkInterfaceIDPrefix),
		SubnetID:           subnetID,
		VpcID:              subnet.VpcID,
		AvailabilityZone:   subnet.AvailabilityZone,
		Description:        "VPC Endpoint Interface " + endpointID,
		OwnerID:            service.AccountID(),
		Status:             networkInterfaceStatusInUse,
		MacAddress:         newMacAddress(),
		PrivateIPAddress:   address,
		InterfaceType:      interfaceTypeVpcEndpoint,
		SourceDestCheck:    true,
		Groups:             slices.Clone(groups),
		VpcEndpointID:      endpointID,
	}

	m.NetworkInterfaces[eni.NetworkInterfaceID] = eni
	subnet.AvailableIPAddressCount--
}

// removeEndpointInterfaceLocked deletes the network interface of an endpoint
// in a subnet. The caller must hold the lock.
func (m *MemoryStorage) removeEndpointInterfaceLocked(endpointID, subnetID string) {
	for _, eni := range m.NetworkInterfaces {
		if eni.VpcEndpointID == endpointID && eni.SubnetID == subnetID {
			m.removeNetworkInterfaceLocked(eni)
		}
	}
}

// vpcEndpointViewLocked returns a copy of the endpoint with its network
// interfaces in the order of its subnets. The caller must hold the lock.
func (m *MemoryStorage) vpcEndpointViewLocked(endpoint *VpcEndpoint) *VpcEndpoint {
	out := endpoint.clone()

	bySubnet := make(map[string]string, len(endpoint.SubnetIDs))

	for id, eni := range m.NetworkInterfaces {
		if eni.VpcEndpointID == endpoint.VpcEndpointID {
			bySubnet[eni.SubnetID] = id
		}
	}

	for _, subnetID := range endpoint.SubnetIDs {
		if id, ok := bySubnet[subnetID]; ok {
			out.NetworkInterfaceIDs = append(out.NetworkInterfaceIDs, id)
		}
	}

	return out
}

// checkNoVpcEndpointsLocked reports a dependency violation while the VPC has
// an endpoint. The caller must hold the lock.
func (m *MemoryStorage) checkNoVpcEndpointsLocked(vpcID string) error {
	for _, endpoint := range m.VpcEndpoints {
		if endpoint.VpcID == vpcID {
			return vpcDependencyViolation()
		}
	}

	return nil
}

// forgetRouteTableLocked removes a deleted route table from the endpoints. The
// caller must hold the lock.
func (m *MemoryStorage) forgetRouteTableLocked(routeTableID string) {
	for _, endpoint := range m.VpcEndpoints {
		endpoint.RouteTableIDs = slices.DeleteFunc(endpoint.RouteTableIDs, func(id string) bool {
			return id == routeTableID
		})
	}
}
