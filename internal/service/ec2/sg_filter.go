package ec2

// filterNameGroupID is the group-id filter of the security group describes.
const filterNameGroupID = "group-id"

// securityGroupFilters are the DescribeSecurityGroups filters kumo evaluates,
// each mapped to the values a group holds for it. A group in the default VPC
// created without a VPC ID holds no vpc-id value.
var securityGroupFilters = map[string]func(*SecurityGroup) []string{
	filterNameGroupID:   func(sg *SecurityGroup) []string { return []string{sg.GroupID} },
	filterNameGroupName: func(sg *SecurityGroup) []string { return []string{sg.GroupName} },
	filterNameVPCID: func(sg *SecurityGroup) []string {
		if sg.VpcID == "" {
			return nil
		}

		return []string{sg.VpcID}
	},
}

// filterSecurityGroups returns the groups that satisfy every filter kumo
// evaluates, keeping their order. A filter by another name is ignored, so it
// narrows nothing.
func filterSecurityGroups(groups []*SecurityGroup, filters map[string][]string) []*SecurityGroup {
	active := make(map[string][]string, len(filters))

	for name, values := range filters {
		if _, ok := securityGroupFilters[name]; ok {
			active[name] = values
		}
	}

	if len(active) == 0 {
		return groups
	}

	out := make([]*SecurityGroup, 0, len(groups))

	for _, sg := range groups {
		if matchFilterValues(active, func(name string) []string { return securityGroupFilters[name](sg) }) {
			out = append(out, sg)
		}
	}

	return out
}
