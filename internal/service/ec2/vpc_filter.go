package ec2

// cidrBlockAssociated is the state of a CIDR block a VPC has.
const cidrBlockAssociated = "associated"

// vpcFilters are the DescribeVpcs filters. A VPC of kumo has IPv4 CIDR blocks,
// no IPv6 block and no DHCP options. "cidr" names the primary block alone.
var vpcFilters = filterTable[*Vpc]{
	held: map[string]func(*Vpc) []string{
		filterNameCIDR: vpcCIDRValues,
		// The reference documents these two for DescribeSubnets only; a VPC
		// takes them as well so that no lookup by them is refused.
		"cidr-block": vpcCIDRValues,
		"cidrBlock":  vpcCIDRValues,
		"cidr-block-association.association-id": vpcAssociationValues(
			func(a VpcCidrBlockAssociation) string { return a.AssociationID }),
		"cidr-block-association.cidr-block": vpcAssociationValues(
			func(a VpcCidrBlockAssociation) string { return a.CidrBlock }),
		"cidr-block-association.state": vpcAssociationValues(
			func(a VpcCidrBlockAssociation) string { return a.State }),
		"is-default": vpcDefaultValues,
		// Older API references and the Terraform provider spell is-default
		// this way.
		"isDefault":       vpcDefaultValues,
		filterNameOwnerID: accountValues[*Vpc],
		filterNameState:   func(v *Vpc) []string { return []string{v.State} },
		filterNameVPCID:   func(v *Vpc) []string { return []string{v.VpcID} },
	},
	unheld: []string{
		"dhcp-options-id",
		"ipv6-cidr-block-association.association-id",
		"ipv6-cidr-block-association.ipv6-cidr-block",
		"ipv6-cidr-block-association.ipv6-pool",
		"ipv6-cidr-block-association.state",
	},
	tags: func(v *Vpc) []Tag { return v.Tags },
}

func vpcCIDRValues(v *Vpc) []string { return []string{v.CidrBlock} }

// vpcAssociationValues returns the values a filter reads from each CIDR block
// association of a VPC.
func vpcAssociationValues(value func(VpcCidrBlockAssociation) string) func(*Vpc) []string {
	return func(v *Vpc) []string {
		values := make([]string, 0, len(v.CidrBlockAssociations))
		for _, a := range v.CidrBlockAssociations {
			values = append(values, value(a))
		}

		return values
	}
}

func vpcDefaultValues(v *Vpc) []string { return []string{boolString(v.IsDefault)} }
