package ec2

import "slices"

// The storage hands out copies of what it holds. A caller reads the result
// after the storage lock is released, while later requests mutate the stored
// values (rules, attachments, tags, state) in place, so a result that shared
// memory with the stored value would race with them.

// cloneEach returns a copy of in whose elements went through fix, which
// replaces the slices an element shares with the original.
func cloneEach[T any](in []T, fix func(*T)) []T {
	out := slices.Clone(in)
	for i := range out {
		fix(&out[i])
	}

	return out
}

// clone returns a deep copy of the permission.
func (p *IPPermission) clone() IPPermission {
	out := *p

	out.IPRanges = cloneEach(p.IPRanges, func(r *IPRange) { r.Tags = slices.Clone(r.Tags) })
	out.IPv6Ranges = cloneEach(p.IPv6Ranges, func(r *IPv6Range) { r.Tags = slices.Clone(r.Tags) })
	out.PrefixListIDs = cloneEach(p.PrefixListIDs, func(r *PrefixListRef) { r.Tags = slices.Clone(r.Tags) })
	out.UserIDGroupPairs = cloneEach(p.UserIDGroupPairs, func(r *UserIDGroupPair) { r.Tags = slices.Clone(r.Tags) })

	return out
}

// clonePermissions returns a deep copy of the permissions.
func clonePermissions(perms []IPPermission) []IPPermission {
	return cloneEach(perms, func(p *IPPermission) { *p = p.clone() })
}

// clone returns a deep copy of the security group.
func (sg *SecurityGroup) clone() *SecurityGroup {
	out := *sg

	out.IngressRules = clonePermissions(sg.IngressRules)
	out.EgressRules = clonePermissions(sg.EgressRules)
	out.Tags = slices.Clone(sg.Tags)

	return &out
}

// clone returns a deep copy of the instance.
func (i *Instance) clone() *Instance {
	out := *i

	out.SecurityGroups = slices.Clone(i.SecurityGroups)
	out.Tags = slices.Clone(i.Tags)
	out.BlockDeviceMappings = slices.Clone(i.BlockDeviceMappings)

	return &out
}

// clone returns a deep copy of the reservation and its instances.
func (r *Reservation) clone() *Reservation {
	out := *r

	out.Instances = make([]*Instance, 0, len(r.Instances))
	for _, inst := range r.Instances {
		out.Instances = append(out.Instances, inst.clone())
	}

	return &out
}

// clone returns a deep copy of the key pair, key material included.
func (kp *KeyPair) clone() *KeyPair {
	out := *kp

	out.Tags = slices.Clone(kp.Tags)

	return &out
}

// clone returns a deep copy of the VPC.
func (v *Vpc) clone() *Vpc {
	out := *v

	out.Tags = slices.Clone(v.Tags)
	out.CidrBlockAssociations = slices.Clone(v.CidrBlockAssociations)

	return &out
}

// clone returns a deep copy of the subnet.
func (s *Subnet) clone() *Subnet {
	out := *s

	out.Tags = slices.Clone(s.Tags)

	return &out
}

// clone returns a deep copy of the internet gateway.
func (g *InternetGateway) clone() *InternetGateway {
	out := *g

	out.Attachments = slices.Clone(g.Attachments)
	out.Tags = slices.Clone(g.Tags)

	return &out
}

// clone returns a deep copy of the route table.
func (rt *RouteTable) clone() *RouteTable {
	out := *rt

	out.Routes = slices.Clone(rt.Routes)
	out.Associations = slices.Clone(rt.Associations)
	out.Tags = slices.Clone(rt.Tags)

	return &out
}

// clone returns a deep copy of the NAT gateway.
func (n *NatGateway) clone() *NatGateway {
	out := *n

	out.Tags = slices.Clone(n.Tags)

	return &out
}
