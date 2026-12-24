package ec2

import (
	"context"
	"fmt"
	"strconv"
)

// filterNameGroupID is the group-id filter of the security group describes.
const filterNameGroupID = "group-id"

// The filter names of the inbound and outbound rules of a group are one of
// these prefixes followed by an attribute of the rule.
const (
	ingressFilterPrefix = "ip-permission."
	egressFilterPrefix  = "egress.ip-permission."

	// ruleFilterGroupName is the attribute that names the referenced group.
	ruleFilterGroupName = "group-name"
)

// securityGroupFilters returns the DescribeSecurityGroups filters. A group
// holds the values of all its rules, so filters on rules may be satisfied by
// different rules, as in AWS. groupNames maps a group ID to its name, for the
// groups rules refer to by ID. A group in the default VPC created without a
// VPC ID holds no vpc-id value.
func securityGroupFilters(groupNames map[string]string) filterTable[*SecurityGroup] {
	table := filterTable[*SecurityGroup]{
		held: map[string]func(*SecurityGroup) []string{
			filterNameDescription: func(sg *SecurityGroup) []string { return []string{sg.Description} },
			filterNameGroupID:     func(sg *SecurityGroup) []string { return []string{sg.GroupID} },
			filterNameGroupName:   func(sg *SecurityGroup) []string { return []string{sg.GroupName} },
			filterNameOwnerID:     accountValues[*SecurityGroup],
			filterNameVPCID:       func(sg *SecurityGroup) []string { return nonEmpty(sg.VpcID) },
		},
		tags: func(sg *SecurityGroup) []Tag { return sg.Tags },
	}

	for name, get := range permissionFilters(groupNames) {
		table.held[ingressFilterPrefix+name] = func(sg *SecurityGroup) []string {
			return permissionValues(sg.IngressRules, get)
		}
		table.held[egressFilterPrefix+name] = func(sg *SecurityGroup) []string {
			return permissionValues(sg.EgressRules, get)
		}
	}

	return table
}

// permissionFilters maps the attributes of a rule that can be filtered on to
// the values a rule holds for them.
func permissionFilters(groupNames map[string]string) map[string]func(*IPPermission) []string {
	return map[string]func(*IPPermission) []string{
		filterNameCIDR: func(p *IPPermission) []string {
			return sourceValues(p.IPRanges, func(r *IPRange) string { return r.CidrIP })
		},
		"ipv6-cidr": func(p *IPPermission) []string {
			return sourceValues(p.IPv6Ranges, func(r *IPv6Range) string { return r.CidrIPv6 })
		},
		"prefix-list-id": func(p *IPPermission) []string {
			return sourceValues(p.PrefixListIDs, func(r *PrefixListRef) string { return r.PrefixListID })
		},
		filterNameGroupID: func(p *IPPermission) []string {
			return sourceValues(p.UserIDGroupPairs, func(r *UserIDGroupPair) string { return r.GroupID })
		},
		ruleFilterGroupName: func(p *IPPermission) []string {
			return sourceValues(p.UserIDGroupPairs, func(r *UserIDGroupPair) string {
				if r.GroupName != "" {
					return r.GroupName
				}

				return groupNames[r.GroupID]
			})
		},
		"user-id": func(p *IPPermission) []string {
			return sourceValues(p.UserIDGroupPairs, func(r *UserIDGroupPair) string { return r.UserID })
		},
		"protocol":  protocolValues,
		"from-port": func(p *IPPermission) []string { return portValues(p, p.FromPort) },
		"to-port":   func(p *IPPermission) []string { return portValues(p, p.ToPort) },
	}
}

// permissionValues returns the values that the rules hold for an attribute.
func permissionValues(perms []IPPermission, get func(*IPPermission) []string) []string {
	out := make([]string, 0, len(perms))

	for i := range perms {
		out = append(out, get(&perms[i])...)
	}

	return out
}

// sourceValues returns the values that the sources of a rule hold for an
// attribute. A source without it holds none.
func sourceValues[T any](sources []T, get func(*T) string) []string {
	out := make([]string, 0, len(sources))

	for i := range sources {
		out = append(out, nonEmpty(get(&sources[i]))...)
	}

	return out
}

// protocolValues returns the spellings of the protocol of a rule: its name and,
// where it has one, its number.
func protocolValues(p *IPPermission) []string {
	out := []string{p.IPProtocol}

	for number, name := range protocolAliases {
		if name == p.IPProtocol {
			out = append(out, number)
		}
	}

	return out
}

// portValues returns the port of a rule, which the all-traffic protocol does
// not have.
func portValues(p *IPPermission, port int) []string {
	if p.IPProtocol == protocolAll {
		return nil
	}

	return []string{strconv.Itoa(port)}
}

// referencedGroupNames maps the ID of every security group to its name when a
// filter matches the name of a group that a rule refers to, and is empty
// otherwise.
func (s *Service) referencedGroupNames(ctx context.Context, filters map[string][]string) (map[string]string, error) {
	names := map[string]string{}

	_, ingress := filters[ingressFilterPrefix+ruleFilterGroupName]
	_, egress := filters[egressFilterPrefix+ruleFilterGroupName]

	if !ingress && !egress {
		return names, nil
	}

	groups, err := s.storage.DescribeSecurityGroups(ctx, nil, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to describe security groups: %w", err)
	}

	for _, sg := range groups {
		names[sg.GroupID] = sg.GroupName
	}

	return names, nil
}
