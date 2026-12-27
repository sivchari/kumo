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

// routeTableFilters are the DescribeRouteTables filters. The association of a
// main route table with its VPC has no subnet ID, and a route table of kumo has
// no gateway association.
var routeTableFilters = filterTable[*RouteTable]{
	held: map[string]func(*RouteTable) []string{
		"association.main": associationValues(func(a RouteTableAssociation) string { return boolString(a.Main) }),
		"association.route-table-association-id": associationValues(func(a RouteTableAssociation) string {
			return a.RouteTableAssociationID
		}),
		"association.route-table-id":            associationValues(func(a RouteTableAssociation) string { return a.RouteTableID }),
		"association.subnet-id":                 associationValues(func(a RouteTableAssociation) string { return a.SubnetID }),
		filterNameOwnerID:                       accountValues[*RouteTable],
		"route-table-id":                        func(rt *RouteTable) []string { return []string{rt.RouteTableID} },
		"route.destination-cidr-block":          routeValues(func(r *Route) string { return r.DestinationCidrBlock }),
		"route.destination-ipv6-cidr-block":     routeValues(func(r *Route) string { return r.DestinationIPv6CidrBlock }),
		"route.destination-prefix-list-id":      routeValues(func(r *Route) string { return r.DestinationPrefixListID }),
		"route.egress-only-internet-gateway-id": routeValues(func(r *Route) string { return r.EgressOnlyInternetGatewayID }),
		"route.gateway-id":                      routeValues(func(r *Route) string { return r.GatewayID }),
		"route.instance-id":                     routeValues(func(r *Route) string { return r.InstanceID }),
		"route.nat-gateway-id":                  routeValues(func(r *Route) string { return r.NatGatewayID }),
		"route.origin":                          routeValues(func(r *Route) string { return r.Origin }),
		"route.state":                           routeValues(func(r *Route) string { return r.State }),
		"route.transit-gateway-id":              routeValues(func(r *Route) string { return r.TransitGatewayID }),
		"route.vpc-peering-connection-id":       routeValues(func(r *Route) string { return r.VpcPeeringConnectionID }),
		filterNameVPCID:                         func(rt *RouteTable) []string { return []string{rt.VpcID} },
	},
	unheld: []string{"association.gateway-id"},
	tags:   func(rt *RouteTable) []Tag { return rt.Tags },
}

// associationValues builds the filter getter for an attribute of a route
// table's associations. An association without the attribute holds no value.
func associationValues(get func(RouteTableAssociation) string) func(*RouteTable) []string {
	return func(rt *RouteTable) []string {
		out := make([]string, 0, len(rt.Associations))
		for _, a := range rt.Associations {
			out = append(out, nonEmpty(get(a))...)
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
