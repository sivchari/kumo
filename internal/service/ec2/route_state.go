package ec2

import "slices"

// routeStateBlackhole is the state of a route whose target cannot be reached.
const routeStateBlackhole = "blackhole"

// describedRouteTableLocked returns a copy of the route table whose routes
// have their current state. The caller must hold the lock.
func (m *MemoryStorage) describedRouteTableLocked(rt *RouteTable) *RouteTable {
	out := rt.clone()

	for i := range out.Routes {
		if m.targetUnreachableLocked(out.VpcID, &out.Routes[i].RouteTarget) {
			out.Routes[i].State = routeStateBlackhole
		}
	}

	return out
}

// targetUnreachableLocked reports whether a route of the VPC can no longer
// reach its target: a deleted NAT gateway, egress-only internet gateway,
// network interface or VPC endpoint, a terminated instance, or an internet
// gateway that is deleted or not of the VPC. An ID that kumo never held counts
// as reachable, because it may be of a resource kumo does not emulate. The
// caller must hold the lock.
func (m *MemoryStorage) targetUnreachableLocked(vpcID string, target *RouteTarget) bool {
	// A request can name a NAT gateway as its gateway too.
	for _, id := range []string{target.NatGatewayID, target.GatewayID} {
		if nat, ok := m.NatGateways[id]; ok && nat.State == natGatewayStateDeleted {
			return true
		}
	}

	if inst, ok := m.Instances[target.InstanceID]; ok && inst.State.Code == InstanceStateTerminated {
		return true
	}

	if igw, ok := m.InternetGateways[target.GatewayID]; ok {
		return !slices.ContainsFunc(igw.Attachments, func(a InternetGatewayAttachment) bool { return a.VpcID == vpcID })
	}

	if gateway, ok := m.EgressOnlyInternetGateways[target.EgressOnlyInternetGatewayID]; ok {
		return gateway.VpcID != vpcID
	}

	return m.DeletedRouteTargets[target.GatewayID] || m.DeletedRouteTargets[target.NetworkInterfaceID] ||
		m.DeletedRouteTargets[target.EgressOnlyInternetGatewayID]
}
