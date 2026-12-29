package ec2

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/netip"
	"slices"
	"strings"
)

const (
	// routeStateActive is the state of a route whose target can be reached.
	routeStateActive = "active"

	// routeTableAssociationIDPrefix starts the ID of a route table
	// association.
	routeTableAssociationIDPrefix = "rtbassoc-"

	errCodeInvalidRouteNotFound     = "InvalidRoute.NotFound"
	errCodeInvalidGatewayIDNotFound = "InvalidGatewayID.NotFound"

	egressOnlyInternetGatewayIDPrefix = "eigw-"
	natGatewayIDPrefix                = "nat-"
)

// DeleteRouteTable deletes a route table that nothing is associated with.
func (m *MemoryStorage) DeleteRouteTable(_ context.Context, routeTableID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	rt, err := m.routeTableLocked(routeTableID)
	if err != nil {
		return err
	}

	if len(rt.Associations) > 0 {
		return &Error{
			Code:    errCodeDependencyViolation,
			Message: fmt.Sprintf("The routeTable '%s' has dependencies and cannot be deleted.", routeTableID),
		}
	}

	delete(m.RouteTables, routeTableID)
	m.forgetRouteTableLocked(routeTableID)
	m.saveLocked()

	return nil
}

// DeleteRoute deletes the route to the destination, an IPv4 or IPv6 CIDR block
// or a prefix list ID. The local route and the route of an endpoint cannot be deleted.
func (m *MemoryStorage) DeleteRoute(_ context.Context, routeTableID, destination string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	rt, i, err := m.routeLocked(routeTableID, destination)
	if err != nil {
		return err
	}

	if err := checkNotEndpointRoute(&rt.Routes[i]); err != nil {
		return err
	}

	if rt.Routes[i].Origin == routeOriginCreateRouteTable {
		return &Error{
			Code:    errInvalidParameter,
			Message: fmt.Sprintf("cannot remove local route %s in route table %s", destination, routeTableID),
		}
	}

	rt.Routes = slices.Delete(rt.Routes, i, i+1)

	m.saveLocked()

	return nil
}

// ReplaceRoute gives the route to a destination another target. Only the local
// route can be reset to the local target.
func (m *MemoryStorage) ReplaceRoute(_ context.Context, req *ReplaceRouteRequest) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	rt, i, err := m.routeLocked(req.RouteTableID, req.DestinationCidrBlock)
	if err != nil {
		return err
	}

	route := &rt.Routes[i]
	target := req.Target

	if err := checkNotEndpointRoute(route); err != nil {
		return err
	}

	if err := checkPrefixListTarget(route.DestinationPrefixListID, &target); err != nil {
		return err
	}

	// Naming "local" as the gateway restores the local route, and no other
	// route can have it.
	if target.GatewayID == localGatewayID && route.Origin != routeOriginCreateRouteTable {
		return errLocalGatewayNotFound()
	}

	if req.LocalTarget {
		if route.Origin != routeOriginCreateRouteTable {
			return &Error{
				Code:    errInvalidParameter,
				Message: fmt.Sprintf("The route %s is not the local route of its route table", req.DestinationCidrBlock),
			}
		}

		target = RouteTarget{GatewayID: localGatewayID}
	}

	route.RouteTarget = target

	m.saveLocked()

	return nil
}

// DisassociateRouteTable removes a subnet's association with its route table.
// The main route table association cannot be removed.
func (m *MemoryStorage) DisassociateRouteTable(_ context.Context, associationID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	rt, i, err := m.associationLocked(associationID)
	if err != nil {
		return err
	}

	if rt.Associations[i].Main {
		return &Error{
			Code:    errInvalidParameter,
			Message: "cannot disassociate the main route table association " + associationID,
		}
	}

	rt.Associations = slices.Delete(rt.Associations, i, i+1)

	m.saveLocked()

	return nil
}

// ReplaceRouteTableAssociation moves an association to another route table of
// the same VPC and returns its new ID. Moving the main association makes that
// table the main one.
func (m *MemoryStorage) ReplaceRouteTableAssociation(_ context.Context, associationID, routeTableID string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	current, i, err := m.associationLocked(associationID)
	if err != nil {
		return "", err
	}

	rt, err := m.routeTableLocked(routeTableID)
	if err != nil {
		return "", err
	}

	if rt.VpcID != current.VpcID {
		return "", &Error{
			Code: errInvalidParameter,
			Message: fmt.Sprintf("Route table %s and association %s belong to different networks",
				routeTableID, associationID),
		}
	}

	association := current.Associations[i]
	association.RouteTableAssociationID = newResourceID(routeTableAssociationIDPrefix)
	association.RouteTableID = routeTableID

	current.Associations = slices.Delete(current.Associations, i, i+1)
	rt.Associations = append(rt.Associations, association)

	m.saveLocked()

	return association.RouteTableAssociationID, nil
}

// routeTableLocked returns the route table. The caller must hold the lock.
func (m *MemoryStorage) routeTableLocked(routeTableID string) (*RouteTable, error) {
	rt, ok := m.RouteTables[routeTableID]
	if !ok {
		return nil, &Error{
			Code:    errCodeInvalidRouteTableIDNotFound,
			Message: fmt.Sprintf("The routeTable ID '%s' does not exist", routeTableID),
		}
	}

	return rt, nil
}

// checkPrefixListTarget refuses a prefix list route to a VPC endpoint.
func checkPrefixListTarget(prefixListID string, target *RouteTarget) error {
	if prefixListID == "" || !strings.HasPrefix(target.GatewayID, vpcEndpointIDPrefix) {
		return nil
	}

	return &Error{
		Code:    errInvalidParameter,
		Message: "Cannot create or replace a prefix list route targeting a VPC Endpoint.",
	}
}

// checkNotEndpointRoute refuses to change the route of a gateway endpoint,
// which only the endpoint adds and removes. It is the prefix list route that
// targets an endpoint: no other can.
func checkNotEndpointRoute(route *Route) error {
	if route.DestinationPrefixListID == "" || !strings.HasPrefix(route.GatewayID, vpcEndpointIDPrefix) {
		return nil
	}

	return &Error{
		Code: errInvalidParameter,
		Message: fmt.Sprintf("The route to %s belongs to VPC endpoint %s and cannot be changed",
			route.DestinationPrefixListID, route.GatewayID),
	}
}

// routeLocked returns the route table and the index of its route to the
// destination. The caller must hold the lock.
func (m *MemoryStorage) routeLocked(routeTableID, destination string) (*RouteTable, int, error) {
	rt, err := m.routeTableLocked(routeTableID)
	if err != nil {
		return nil, 0, err
	}

	i := slices.IndexFunc(rt.Routes, func(r Route) bool { return r.leadsTo(destination) })
	if i < 0 {
		kind := "destination-cidr-block"

		switch {
		case strings.HasPrefix(destination, prefixListIDPrefix):
			kind = "destination-prefix-list-id"
		case strings.Contains(destination, ":"):
			kind = "destination-ipv6-cidr-block"
		}

		return nil, 0, &Error{
			Code:    errCodeInvalidRouteNotFound,
			Message: fmt.Sprintf("No route with %s %s in route table %s", kind, destination, routeTableID),
		}
	}

	return rt, i, nil
}

// destination returns what the route matches: its IPv4 or IPv6 CIDR block, or
// its prefix list ID.
func (r *Route) destination() string {
	return cmp.Or(r.DestinationCidrBlock, r.DestinationIPv6CidrBlock, r.DestinationPrefixListID)
}

// leadsTo reports whether the route is the one to the destination. CIDR blocks
// match without their host bits, which the CIDR block of a VPC and routes
// persisted by earlier versions may have set.
func (r *Route) leadsTo(destination string) bool {
	return canonicalDestination(r.destination()) == canonicalDestination(destination)
}

// canonicalDestination returns a CIDR block with its host bits cleared, and
// any other destination as it is.
func canonicalDestination(destination string) string {
	prefix, err := netip.ParsePrefix(destination)
	if err != nil {
		return destination
	}

	return prefix.Masked().String()
}

// associationLocked returns the route table holding the association and its
// index there. The caller must hold the lock.
func (m *MemoryStorage) associationLocked(associationID string) (*RouteTable, int, error) {
	for _, rt := range m.RouteTables {
		i := slices.IndexFunc(rt.Associations, func(a RouteTableAssociation) bool {
			return a.RouteTableAssociationID == associationID
		})
		if i >= 0 {
			return rt, i, nil
		}
	}

	return nil, 0, &Error{
		Code:    errCodeInvalidAssociationIDNotFound,
		Message: fmt.Sprintf("The association ID '%s' does not exist", associationID),
	}
}

// removeSubnetAssociationsLocked drops the associations of a deleted subnet, as
// AWS does. The caller must hold the lock.
func (m *MemoryStorage) removeSubnetAssociationsLocked(subnetID string) {
	for _, rt := range m.RouteTables {
		rt.Associations = slices.DeleteFunc(rt.Associations, func(a RouteTableAssociation) bool {
			return a.SubnetID == subnetID
		})
	}
}

// vpcDependencyViolation is the error of deleting a VPC that still has
// resources.
func vpcDependencyViolation() error {
	return &Error{
		Code:    errCodeDependencyViolation,
		Message: "The vpc has dependencies and cannot be deleted",
	}
}

// checkAssociableLocked reports why the subnet cannot be associated with the
// route table: it does not exist, it is in another VPC, or it is associated
// with a route table already. The caller must hold the lock.
func (m *MemoryStorage) checkAssociableLocked(rt *RouteTable, subnetID string) error {
	subnet, ok := m.Subnets[subnetID]
	if !ok {
		return &Error{
			Code:    errCodeInvalidSubnetIDNotFound,
			Message: fmt.Sprintf("The subnet ID '%s' does not exist", subnetID),
		}
	}

	if subnet.VpcID != rt.VpcID {
		return &Error{
			Code: errInvalidParameter,
			Message: fmt.Sprintf("Route table %s and subnet %s belong to different networks",
				rt.RouteTableID, subnetID),
		}
	}

	for _, other := range m.RouteTables {
		if slices.ContainsFunc(other.Associations, func(a RouteTableAssociation) bool { return a.SubnetID == subnetID }) {
			return &Error{
				Code: errCodeResourceAlreadyAssociated,
				Message: fmt.Sprintf("The specified association for route table %s conflicts with an existing association",
					rt.RouteTableID),
			}
		}
	}

	return nil
}

// localRoute returns the route within the VPC, which every route table is
// created with.
func localRoute(cidrBlock string) Route {
	return Route{
		DestinationCidrBlock: cidrBlock,
		RouteTarget:          RouteTarget{GatewayID: localGatewayID},
		State:                routeStateActive,
		Origin:               routeOriginCreateRouteTable,
	}
}

// target returns the route target the parameters name. A VPC endpoint is the
// gateway of its route. EC2 also takes some other IDs as the gateway and
// reports them under their own attribute.
func (p *RouteTargetParameters) target() RouteTarget {
	target := p.RouteTarget

	switch {
	case strings.HasPrefix(target.GatewayID, natGatewayIDPrefix):
		target.NatGatewayID, target.GatewayID = target.GatewayID, ""
	case strings.HasPrefix(target.GatewayID, egressOnlyInternetGatewayIDPrefix):
		target.EgressOnlyInternetGatewayID, target.GatewayID = target.GatewayID, ""
	case target.GatewayID == "":
		target.GatewayID = p.VpcEndpointID
	}

	return target
}

// count returns how many targets the parameters name.
func (p *RouteTargetParameters) count() int {
	t := p.RouteTarget
	ids := []string{
		t.GatewayID, t.NatGatewayID, t.InstanceID, t.NetworkInterfaceID, t.TransitGatewayID,
		t.VpcPeeringConnectionID, t.EgressOnlyInternetGatewayID, t.LocalGatewayID, t.CarrierGatewayID,
		t.CoreNetworkARN, t.OdbNetworkARN, p.VpcEndpointID,
	}

	n := 0

	for _, id := range ids {
		if id != "" {
			n++
		}
	}

	return n
}

// isMain reports whether the route table is the main one of its VPC.
func (rt *RouteTable) isMain() bool {
	return slices.ContainsFunc(rt.Associations, func(a RouteTableAssociation) bool { return a.Main })
}

// newMainRouteTable returns the main route table of a VPC, which the subnets
// without an association of their own use.
func newMainRouteTable(vpc *Vpc, routeTableID, associationID string) *RouteTable {
	return &RouteTable{
		RouteTableID: routeTableID,
		VpcID:        vpc.VpcID,
		Routes:       localRoutes(vpc),
		Associations: []RouteTableAssociation{{
			RouteTableAssociationID: associationID,
			RouteTableID:            routeTableID,
			Main:                    true,
		}},
		Tags: []Tag{},
	}
}

// ensureMainRouteTablesLocked gives every VPC without a main route table one,
// for state persisted before VPCs had them. The IDs are derived from the VPC
// ID, so they are the same on every load whether or not the state was saved in
// between. The caller must hold the lock.
func (m *MemoryStorage) ensureMainRouteTablesLocked() {
	hasMain := make(map[string]bool, len(m.Vpcs))

	for _, rt := range m.RouteTables {
		if rt.isMain() {
			hasMain[rt.VpcID] = true
		}
	}

	for id, vpc := range m.Vpcs {
		if hasMain[id] {
			continue
		}

		rt := newMainRouteTable(vpc, derivedID("rtb-", id), derivedID(routeTableAssociationIDPrefix, id))
		m.RouteTables[rt.RouteTableID] = rt
	}
}

// derivedID returns the resource ID of the prefix that the seed determines.
func derivedID(prefix, seed string) string {
	sum := sha256.Sum256([]byte(prefix + seed))

	return prefix + hex.EncodeToString(sum[:])[:resourceHexLength]
}

// checkNoRouteTablesLocked reports a dependency violation when the VPC has a
// route table other than its main one. The caller must hold the lock.
func (m *MemoryStorage) checkNoRouteTablesLocked(vpcID string) error {
	for _, rt := range m.RouteTables {
		if rt.VpcID == vpcID && !rt.isMain() {
			return vpcDependencyViolation()
		}
	}

	return nil
}

// deleteMainRouteTableLocked deletes the main route table with its VPC. The
// caller must hold the lock.
func (m *MemoryStorage) deleteMainRouteTableLocked(vpcID string) {
	for id, rt := range m.RouteTables {
		if rt.VpcID == vpcID && rt.isMain() {
			delete(m.RouteTables, id)
		}
	}
}

// migrateRoutesLocked completes the routes of state persisted before routes
// recorded their origin and the local route named the CIDR block of its VPC.
// The local route is told by its destination, not by its target: a route
// elsewhere could be given the target "local" then. The caller must hold the
// lock.
func (m *MemoryStorage) migrateRoutesLocked() {
	for _, rt := range m.RouteTables {
		local := localGatewayID

		if vpc, ok := m.Vpcs[rt.VpcID]; ok {
			local = vpc.CidrBlock
			rt.Routes = migrateLocalRoute(rt.Routes, local)
		}

		for i := range rt.Routes {
			route := &rt.Routes[i]
			if route.Origin != "" {
				continue
			}

			route.Origin = routeOriginCreateRoute
			if route.DestinationCidrBlock == local {
				route.Origin = routeOriginCreateRouteTable
			}
		}
	}
}

// migrateLocalRoute renames the local route persisted with the destination
// "local" to the CIDR block of its VPC. A route to that block could be created
// beside it then; that one takes the place of the local route, as if it had
// replaced the local route's target.
func migrateLocalRoute(routes []Route, cidrBlock string) []Route {
	legacy := slices.IndexFunc(routes, func(r Route) bool { return r.DestinationCidrBlock == localGatewayID })
	if legacy < 0 {
		return routes
	}

	created := slices.IndexFunc(routes, func(r Route) bool { return r.DestinationCidrBlock == cidrBlock })
	if created < 0 {
		routes[legacy].DestinationCidrBlock = cidrBlock

		return routes
	}

	routes[created].Origin = routeOriginCreateRouteTable

	return slices.Delete(routes, legacy, legacy+1)
}

// keptAssociation is the association a subnet keeps.
type keptAssociation struct {
	id string
	// otherVPC marks a route table outside the VPC of the subnet.
	otherVPC bool
}

// before reports whether a is to be kept rather than b.
func (a keptAssociation) before(b keptAssociation) bool {
	if a.otherVPC != b.otherVPC {
		return b.otherVPC
	}

	return a.id < b.id
}

// migrateAssociationsLocked drops the associations that state persisted by
// earlier versions can hold: those of deleted subnets, and all but one of a
// subnet associated more than once. The one kept is with a route table of the
// subnet's VPC, and of those the first by ID, as the state records no order of
// creation. The caller must hold the lock.
func (m *MemoryStorage) migrateAssociationsLocked() {
	kept := map[string]keptAssociation{}

	for _, rt := range m.RouteTables {
		for _, a := range rt.Associations {
			subnet, ok := m.Subnets[a.SubnetID]
			if !ok {
				continue
			}

			candidate := keptAssociation{id: a.RouteTableAssociationID, otherVPC: subnet.VpcID != rt.VpcID}
			if current, found := kept[a.SubnetID]; !found || candidate.before(current) {
				kept[a.SubnetID] = candidate
			}
		}
	}

	for _, rt := range m.RouteTables {
		rt.Associations = slices.DeleteFunc(rt.Associations, func(a RouteTableAssociation) bool {
			// The main association has no subnet.
			return a.SubnetID != "" && a.RouteTableAssociationID != kept[a.SubnetID].id
		})
	}
}

// errLocalGatewayNotFound is the error of giving a route the local target
// where only the local route can have it. The Terraform provider matches the
// message.
func errLocalGatewayNotFound() error {
	return &Error{
		Code:    errCodeInvalidGatewayIDNotFound,
		Message: "The gateway ID 'local' does not exist",
	}
}

// CreateRouteTable creates a new route table.
func (m *MemoryStorage) CreateRouteTable(_ context.Context, req *CreateRouteTableRequest) (*RouteTable, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	vpc, exists := m.Vpcs[req.VpcID]
	if !exists {
		return nil, &Error{
			Code:    errCodeInvalidVpcIDNotFound,
			Message: fmt.Sprintf("The vpc ID '%s' does not exist", req.VpcID),
		}
	}

	rt := &RouteTable{
		RouteTableID: newResourceID("rtb-"),
		VpcID:        req.VpcID,
		Routes:       localRoutes(vpc),
		Associations: []RouteTableAssociation{},
		Tags:         []Tag{},
	}

	m.RouteTables[rt.RouteTableID] = rt

	m.saveLocked()

	return rt.clone(), nil
}

// CreateRoute creates a route in a route table.
func (m *MemoryStorage) CreateRoute(_ context.Context, req *CreateRouteRequest) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	rt, exists := m.RouteTables[req.RouteTableID]
	if !exists {
		return &Error{
			Code:    errCodeInvalidRouteTableIDNotFound,
			Message: fmt.Sprintf("The routeTable ID '%s' does not exist", req.RouteTableID),
		}
	}

	// Before the duplicate check: Terraform tells by this error that the local
	// route cannot be created.
	if req.target().GatewayID == localGatewayID {
		return errLocalGatewayNotFound()
	}

	route := Route{
		DestinationCidrBlock:     req.DestinationCidrBlock,
		DestinationIPv6CidrBlock: req.DestinationIPv6CidrBlock,
		DestinationPrefixListID:  req.DestinationPrefixListID,
		RouteTarget:              req.target(),
		State:                    routeStateActive,
		Origin:                   routeOriginCreateRoute,
	}

	if err := checkPrefixListTarget(route.DestinationPrefixListID, &route.RouteTarget); err != nil {
		return err
	}

	if slices.ContainsFunc(rt.Routes, func(r Route) bool { return r.leadsTo(route.destination()) }) {
		return &Error{
			Code:    errCodeRouteAlreadyExists,
			Message: "The route already exists",
		}
	}

	rt.Routes = append(rt.Routes, route)

	m.saveLocked()

	return nil
}

// AssociateRouteTable associates a route table with a subnet.
func (m *MemoryStorage) AssociateRouteTable(_ context.Context, req *AssociateRouteTableRequest) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	rt, exists := m.RouteTables[req.RouteTableID]
	if !exists {
		return "", &Error{
			Code:    errCodeInvalidRouteTableIDNotFound,
			Message: fmt.Sprintf("The routeTable ID '%s' does not exist", req.RouteTableID),
		}
	}

	if err := m.checkAssociableLocked(rt, req.SubnetID); err != nil {
		return "", err
	}

	associationID := newResourceID(routeTableAssociationIDPrefix)
	rt.Associations = append(rt.Associations, RouteTableAssociation{
		RouteTableAssociationID: associationID,
		RouteTableID:            req.RouteTableID,
		SubnetID:                req.SubnetID,
		Main:                    false,
	})

	m.saveLocked()

	return associationID, nil
}

// DescribeRouteTables describes route tables.
func (m *MemoryStorage) DescribeRouteTables(_ context.Context, rtbIDs []string) ([]*RouteTable, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	if len(rtbIDs) == 0 {
		rts := make([]*RouteTable, 0, len(m.RouteTables))
		for _, rt := range m.RouteTables {
			rts = append(rts, m.describedRouteTableLocked(rt))
		}

		return rts, nil
	}

	rts := make([]*RouteTable, 0, len(rtbIDs))

	for _, id := range rtbIDs {
		rt, exists := m.RouteTables[id]
		if !exists {
			return nil, &Error{
				Code:    errCodeInvalidRouteTableIDNotFound,
				Message: fmt.Sprintf("The routeTable ID '%s' does not exist", id),
			}
		}

		rts = append(rts, m.describedRouteTableLocked(rt))
	}

	return rts, nil
}
