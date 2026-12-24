package ec2

// cidrBlockAssociated is the state of the CIDR block of a VPC.
const cidrBlockAssociated = "associated"

// vpcFilters are the DescribeVpcs filters. A VPC of kumo has one IPv4 CIDR
// block, no IPv6 block and no DHCP options.
var vpcFilters = filterTable[*Vpc]{
	held: map[string]func(*Vpc) []string{
		filterNameCIDR: vpcCIDRValues,
		// The reference documents these two for DescribeSubnets only; a VPC
		// takes them as well so that no lookup by them is refused.
		"cidr-block":                        vpcCIDRValues,
		"cidrBlock":                         vpcCIDRValues,
		"cidr-block-association.cidr-block": vpcCIDRValues,
		"cidr-block-association.state":      fixedValue[*Vpc](cidrBlockAssociated),
		"is-default":                        vpcDefaultValues,
		// Older API references and the Terraform provider spell is-default
		// this way.
		"isDefault":       vpcDefaultValues,
		filterNameOwnerID: accountValues[*Vpc],
		filterNameState:   func(v *Vpc) []string { return []string{v.State} },
		filterNameVPCID:   func(v *Vpc) []string { return []string{v.VpcID} },
	},
	unheld: []string{
		"cidr-block-association.association-id",
		"dhcp-options-id",
		"ipv6-cidr-block-association.association-id",
		"ipv6-cidr-block-association.ipv6-cidr-block",
		"ipv6-cidr-block-association.ipv6-pool",
		"ipv6-cidr-block-association.state",
	},
	tags: func(v *Vpc) []Tag { return v.Tags },
}

func vpcCIDRValues(v *Vpc) []string { return []string{v.CidrBlock} }

func vpcDefaultValues(v *Vpc) []string { return []string{boolString(v.IsDefault)} }
