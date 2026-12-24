package ec2

import "strconv"

// networkACLFilters are the DescribeNetworkAcls filters.
var networkACLFilters = filterTable[*NetworkACL]{
	held: map[string]func(*NetworkACL) []string{
		"association.association-id": networkACLAssociationValues(func(a NetworkACLAssociation) string {
			return a.NetworkACLAssociationID
		}),
		"association.network-acl-id": networkACLAssociationValues(func(a NetworkACLAssociation) string { return a.NetworkACLID }),
		"association.subnet-id":      networkACLAssociationValues(func(a NetworkACLAssociation) string { return a.SubnetID }),
		"default":                    func(a *NetworkACL) []string { return []string{boolString(a.IsDefault)} },
		"entry.cidr":                 networkACLEntryValues(func(e *NetworkACLEntry) []string { return nonEmpty(e.CidrBlock) }),
		"entry.egress": networkACLEntryValues(func(e *NetworkACLEntry) []string {
			return []string{boolString(e.Egress)}
		}),
		"entry.icmp.code":       networkACLICMPValues(func(i *NetworkACLICMPTypeCode) int { return i.Code }),
		"entry.icmp.type":       networkACLICMPValues(func(i *NetworkACLICMPTypeCode) int { return i.Type }),
		"entry.ipv6-cidr":       networkACLEntryValues(func(e *NetworkACLEntry) []string { return nonEmpty(e.IPv6CidrBlock) }),
		"entry.port-range.from": networkACLPortValues(func(p *NetworkACLPortRange) int { return p.From }),
		"entry.port-range.to":   networkACLPortValues(func(p *NetworkACLPortRange) int { return p.To }),
		// The protocol can be named by its number or, where it has one, by name.
		"entry.protocol": networkACLEntryValues(func(e *NetworkACLEntry) []string {
			return append(nonEmpty(protocolAliases[e.Protocol]), e.Protocol)
		}),
		"entry.rule-action": networkACLEntryValues(func(e *NetworkACLEntry) []string { return []string{e.RuleAction} }),
		"entry.rule-number": networkACLEntryValues(func(e *NetworkACLEntry) []string {
			return []string{strconv.Itoa(e.RuleNumber)}
		}),
		"network-acl-id":  func(a *NetworkACL) []string { return []string{a.NetworkACLID} },
		filterNameOwnerID: accountValues[*NetworkACL],
		filterNameVPCID:   func(a *NetworkACL) []string { return []string{a.VpcID} },
	},
	tags: func(a *NetworkACL) []Tag { return a.Tags },
}

// networkACLAssociationValues builds the filter getter for an attribute of a
// network ACL's associations.
func networkACLAssociationValues(get func(NetworkACLAssociation) string) func(*NetworkACL) []string {
	return func(acl *NetworkACL) []string {
		out := make([]string, 0, len(acl.Associations))
		for _, a := range acl.Associations {
			out = append(out, get(a))
		}

		return out
	}
}

// networkACLEntryValues builds the filter getter for an attribute of a network
// ACL's entries.
func networkACLEntryValues(get func(*NetworkACLEntry) []string) func(*NetworkACL) []string {
	return func(acl *NetworkACL) []string {
		out := make([]string, 0, len(acl.Entries))

		for i := range acl.Entries {
			out = append(out, get(&acl.Entries[i])...)
		}

		return out
	}
}

// networkACLICMPValues builds the filter getter for the ICMP type or code of
// the entries that have them.
func networkACLICMPValues(get func(*NetworkACLICMPTypeCode) int) func(*NetworkACL) []string {
	return networkACLEntryValues(func(e *NetworkACLEntry) []string {
		if e.ICMPTypeCode == nil {
			return nil
		}

		return []string{strconv.Itoa(get(e.ICMPTypeCode))}
	})
}

// networkACLPortValues builds the filter getter for a port of the entries that
// have a port range.
func networkACLPortValues(get func(*NetworkACLPortRange) int) func(*NetworkACL) []string {
	return networkACLEntryValues(func(e *NetworkACLEntry) []string {
		if e.PortRange == nil {
			return nil
		}

		return []string{strconv.Itoa(get(e.PortRange))}
	})
}
