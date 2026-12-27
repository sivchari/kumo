package ec2

import "maps"

// ipOwnerAmazon owns the public address of every association.
const ipOwnerAmazon = "amazon"

// networkInterfaceFilters returns the DescribeNetworkInterfaces filters of the
// region. kumo neither attaches interfaces to instances nor gives them IPv6
// addresses.
func networkInterfaceFilters(region string) filterTable[*NetworkInterface] {
	privateIP := func(n *NetworkInterface) []string { return []string{n.PrivateIPAddress} }
	table := filterTable[*NetworkInterface]{
		held: map[string]func(*NetworkInterface) []string{
			"network-interface-id":     func(n *NetworkInterface) []string { return []string{n.NetworkInterfaceID} },
			filterNameSubnetID:         func(n *NetworkInterface) []string { return []string{n.SubnetID} },
			filterNameVPCID:            func(n *NetworkInterface) []string { return []string{n.VpcID} },
			filterNameAvailabilityZone: func(n *NetworkInterface) []string { return []string{n.AvailabilityZone} },
			filterNameAvailabilityZoneID: func(n *NetworkInterface) []string {
				return zoneIDValues(n.AvailabilityZone)
			},
			filterNameDescription:          func(n *NetworkInterface) []string { return []string{n.Description} },
			filterNameOwnerID:              func(n *NetworkInterface) []string { return []string{n.OwnerID} },
			filterNameStatus:               func(n *NetworkInterface) []string { return []string{n.Status} },
			"mac-address":                  func(n *NetworkInterface) []string { return []string{n.MacAddress} },
			"interface-type":               func(n *NetworkInterface) []string { return []string{n.InterfaceType} },
			filterNamePrivateIPAddress:     privateIP,
			"addresses.private-ip-address": privateIP,
			// An interface has its primary address only.
			"addresses.primary": fixedValue[*NetworkInterface](valueTrue),
			"private-dns-name": func(n *NetworkInterface) []string {
				return []string{privateDNSName(region, n.PrivateIPAddress)}
			},
			"source-dest-check": func(n *NetworkInterface) []string {
				return []string{boolString(n.SourceDestCheck)}
			},
			// No service operator manages an interface of kumo.
			filterNameOperatorManaged: fixedValue[*NetworkInterface](valueFalse),
			"requester-managed": func(n *NetworkInterface) []string {
				return []string{boolString(n.requesterManaged())}
			},
			filterNameGroupID:   interfaceGroupValues(func(g GroupIdentifier) string { return g.GroupID }),
			filterNameGroupName: interfaceGroupValues(func(g GroupIdentifier) string { return g.GroupName }),
		},
		unheld: []string{
			"association.public-dns-name",
			"attachment.attach-time",
			"attachment.attachment-id",
			"attachment.delete-on-termination",
			"attachment.device-index",
			"attachment.instance-id",
			"attachment.instance-owner-id",
			"attachment.status",
			"ipv6-addresses.ipv6-address",
			filterNameOperatorPrincipal,
			"requester-id",
		},
		tags: func(n *NetworkInterface) []Tag { return n.Tags },
	}

	maps.Copy(table.held, interfaceAssociationFilters())

	return table
}

// interfaceAssociationFilters returns the filters on the Elastic IP address
// associated with an interface.
func interfaceAssociationFilters() map[string]func(*NetworkInterface) []string {
	publicIP := eipValues(func(a *Address) string { return a.PublicIP })
	ipOwner := eipValues(func(*Address) string { return ipOwnerAmazon })

	return map[string]func(*NetworkInterface) []string{
		"association.allocation-id":       eipValues(func(a *Address) string { return a.AllocationID }),
		"association.association-id":      eipValues(func(a *Address) string { return a.AssociationID }),
		"association.ip-owner-id":         ipOwner,
		"association.public-ip":           publicIP,
		"addresses.association.owner-id":  ipOwner,
		"addresses.association.public-ip": publicIP,
	}
}

// interfaceGroupValues builds the filter getter for an attribute of the
// security groups of an interface.
func interfaceGroupValues(get func(GroupIdentifier) string) func(*NetworkInterface) []string {
	return func(n *NetworkInterface) []string {
		out := make([]string, 0, len(n.Groups))
		for _, g := range n.Groups {
			out = append(out, get(g))
		}

		return out
	}
}

// eipValues builds the filter getter for an attribute of the Elastic IP
// address associated with an interface. One without an address holds no value.
func eipValues(get func(*Address) string) func(*NetworkInterface) []string {
	return func(n *NetworkInterface) []string {
		if n.Association == nil {
			return nil
		}

		return []string{get(n.Association)}
	}
}
