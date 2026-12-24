package ec2

import (
	"slices"
	"strconv"
	"strings"
)

// How a route was made, as AWS spells the origin of a route.
const (
	routeOriginCreateRouteTable = "CreateRouteTable"
	routeOriginCreateRoute      = "CreateRoute"

	// localGatewayID is the target of the route within the VPC, which every
	// route table is created with.
	localGatewayID = "local"
)

// routeTableFilters are the DescribeRouteTables filters kumo evaluates besides
// the tag filters, each mapped to the values a route table holds for it.
var routeTableFilters = map[string]func(*RouteTable) []string{
	"route-table-id": func(rt *RouteTable) []string { return []string{rt.RouteTableID} },
	filterNameVPCID:  func(rt *RouteTable) []string { return []string{rt.VpcID} },
	"association.main": associationValues(func(a RouteTableAssociation) string {
		return strconv.FormatBool(a.Main)
	}),
	"association.subnet-id": associationValues(func(a RouteTableAssociation) string { return a.SubnetID }),
	"association.route-table-association-id": associationValues(func(a RouteTableAssociation) string {
		return a.RouteTableAssociationID
	}),
}

// associationValues builds the filter getter for an attribute of a route
// table's associations. An association without the attribute holds no value.
func associationValues(get func(RouteTableAssociation) string) func(*RouteTable) []string {
	return func(rt *RouteTable) []string {
		var out []string

		for _, a := range rt.Associations {
			if value := get(a); value != "" {
				out = append(out, value)
			}
		}

		return out
	}
}

// filterRouteTables returns the route tables that satisfy every filter kumo
// evaluates, keeping their order. A filter by another name is ignored, so it
// narrows nothing.
func filterRouteTables(rts []*RouteTable, filters map[string][]string) []*RouteTable {
	active := make(map[string][]string, len(filters))

	for name, values := range filters {
		if _, ok := routeTableFilters[name]; ok || strings.HasPrefix(name, "tag") {
			active[name] = values
		}
	}

	return slices.DeleteFunc(rts, func(rt *RouteTable) bool {
		return !matchFilterValues(active, func(name string) []string {
			if get, ok := routeTableFilters[name]; ok {
				return get(rt)
			}

			return tagFilterValues(rt.Tags, name)
		})
	})
}
