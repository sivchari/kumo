package ec2

import (
	"fmt"
	"slices"
)

// routeStateActive is the state of a route whose target can be reached.
const routeStateActive = "active"

// routeTableAssociationIDPrefix starts the ID of a route table association.
const routeTableAssociationIDPrefix = "rtbassoc-"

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
		GatewayID:            localGatewayID,
		State:                routeStateActive,
		Origin:               routeOriginCreateRouteTable,
	}
}

// migrateRoutesLocked completes the routes of state persisted before routes
// recorded their origin and the local route named the CIDR block of its VPC.
// The caller must hold the lock.
func (m *MemoryStorage) migrateRoutesLocked() {
	for _, rt := range m.RouteTables {
		for i := range rt.Routes {
			route := &rt.Routes[i]

			if route.Origin == "" {
				route.Origin = routeOriginCreateRoute
				if route.GatewayID == localGatewayID {
					route.Origin = routeOriginCreateRouteTable
				}
			}

			if vpc, ok := m.Vpcs[rt.VpcID]; ok && route.DestinationCidrBlock == localGatewayID {
				route.DestinationCidrBlock = vpc.CidrBlock
			}
		}
	}
}
