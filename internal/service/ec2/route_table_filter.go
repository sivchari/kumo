package ec2

// maxRouteTablesMaxResults is the largest page of DescribeRouteTables, which is
// smaller than that of the other describes.
const maxRouteTablesMaxResults = 100

// How a route was made, as the route.origin filter spells it.
const (
	routeOriginCreateRouteTable = "CreateRouteTable"
	routeOriginCreateRoute      = "CreateRoute"

	// localGatewayID is the target of the route within the VPC, which every
	// route table is created with.
	localGatewayID = "local"
)

// routeTableFilters are the DescribeRouteTables filters. A route table of kumo
// is associated with subnets only and is never the main one of its VPC, and a
// route targets a gateway or a NAT gateway.
var routeTableFilters = filterTable[*RouteTable]{
	held: map[string]func(*RouteTable) []string{
		"association.main": associationValues(func(a RouteTableAssociation) string { return boolString(a.Main) }),
		"association.route-table-association-id": associationValues(func(a RouteTableAssociation) string {
			return a.RouteTableAssociationID
		}),
		"association.route-table-id":   associationValues(func(a RouteTableAssociation) string { return a.RouteTableID }),
		"association.subnet-id":        associationValues(func(a RouteTableAssociation) string { return a.SubnetID }),
		filterNameOwnerID:              accountValues[*RouteTable],
		"route-table-id":               func(rt *RouteTable) []string { return []string{rt.RouteTableID} },
		"route.destination-cidr-block": routeValues(func(r *Route) string { return r.DestinationCidrBlock }),
		"route.gateway-id":             routeValues(func(r *Route) string { return r.GatewayID }),
		"route.nat-gateway-id":         routeValues(func(r *Route) string { return r.NatGatewayID }),
		"route.origin":                 routeValues(routeOrigin),
		"route.state":                  routeValues(func(r *Route) string { return r.State }),
		filterNameVPCID:                func(rt *RouteTable) []string { return []string{rt.VpcID} },
	},
	unheld: []string{
		"association.gateway-id",
		"route.destination-ipv6-cidr-block",
		"route.destination-prefix-list-id",
		"route.egress-only-internet-gateway-id",
		"route.instance-id",
		"route.transit-gateway-id",
		"route.vpc-peering-connection-id",
	},
	tags: func(rt *RouteTable) []Tag { return rt.Tags },
}

// associationValues builds the filter getter for an attribute of a route
// table's associations.
func associationValues(get func(RouteTableAssociation) string) func(*RouteTable) []string {
	return func(rt *RouteTable) []string {
		out := make([]string, 0, len(rt.Associations))
		for _, a := range rt.Associations {
			out = append(out, get(a))
		}

		return out
	}
}

// routeValues builds the filter getter for an attribute of a route table's
// routes. A route without the attribute holds no value.
func routeValues(get func(*Route) string) func(*RouteTable) []string {
	return func(rt *RouteTable) []string {
		out := make([]string, 0, len(rt.Routes))

		for i := range rt.Routes {
			out = append(out, nonEmpty(get(&rt.Routes[i]))...)
		}

		return out
	}
}

// routeOrigin is how the route was made. kumo records no origin, but it makes
// only the local route itself.
func routeOrigin(r *Route) string {
	switch {
	case r.Origin != "":
		return r.Origin
	case r.GatewayID == localGatewayID:
		return routeOriginCreateRouteTable
	default:
		return routeOriginCreateRoute
	}
}
