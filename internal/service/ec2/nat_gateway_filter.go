package ec2

// natGatewayFilters are the DescribeNatGateways filters.
var natGatewayFilters = filterTable[*NatGateway]{
	held: map[string]func(*NatGateway) []string{
		"nat-gateway-id":   func(g *NatGateway) []string { return []string{g.NatGatewayID} },
		filterNameState:    func(g *NatGateway) []string { return []string{g.State} },
		filterNameSubnetID: func(g *NatGateway) []string { return []string{g.SubnetID} },
		filterNameVPCID:    func(g *NatGateway) []string { return []string{g.VpcID} },
	},
	tags: func(g *NatGateway) []Tag { return g.Tags },
}
