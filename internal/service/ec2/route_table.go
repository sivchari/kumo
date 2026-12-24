package ec2

// routeStateActive is the state of a route whose target can be reached.
const routeStateActive = "active"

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
