package route53resolver

import "slices"

// clone returns a copy of e that shares no memory with it.
func (e *ResolverEndpoint) clone() *ResolverEndpoint {
	c := *e
	c.SecurityGroupIDs = slices.Clone(e.SecurityGroupIDs)
	c.Protocols = slices.Clone(e.Protocols)
	c.IPAddresses = cloneEach(e.IPAddresses)
	c.Tags = slices.Clone(e.Tags)

	return &c
}

// clone returns a copy of r that shares no memory with it.
func (r *ResolverRule) clone() *ResolverRule {
	c := *r
	c.TargetIPs = cloneEach(r.TargetIPs)
	c.Tags = slices.Clone(r.Tags)

	return &c
}

// clone returns a copy of a.
func (a *ResolverRuleAssociation) clone() *ResolverRuleAssociation {
	c := *a

	return &c
}

// cloneEach copies the values that the pointers of items point to.
func cloneEach[T any](items []*T) []*T {
	if items == nil {
		return nil
	}

	cloned := make([]*T, len(items))

	for i, item := range items {
		c := *item
		cloned[i] = &c
	}

	return cloned
}
