package ec2

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"net/netip"
	"slices"
	"sort"
	"strings"

	"github.com/sivchari/kumo/internal/service"
)

// Network interface constants.
const (
	networkInterfaceIDPrefix = "eni-"

	networkInterfaceStatusAvailable = "available"
	interfaceTypeInterface          = "interface"

	// subnetReservedLeading is the number of addresses at the start of a
	// subnet that AWS keeps for itself (network, router, DNS, future use).
	subnetReservedLeading = 4

	errCodeInvalidNetworkInterfaceIDNotFound = "InvalidNetworkInterfaceID.NotFound"
)

// networkInterfaceTypes are the InterfaceType values CreateNetworkInterface
// accepts that need no extra infrastructure.
var networkInterfaceTypes = []string{interfaceTypeInterface, "efa", "trunk"}

// clone returns a deep copy of the network interface.
func (n *NetworkInterface) clone() *NetworkInterface {
	out := *n

	out.Groups = slices.Clone(n.Groups)
	out.Tags = slices.Clone(n.Tags)

	if n.Association != nil {
		out.Association = n.Association.clone()
	}

	return &out
}

func networkInterfaceNotFound(id string) error {
	return &Error{
		Code:    errCodeInvalidNetworkInterfaceIDNotFound,
		Message: fmt.Sprintf("The networkInterface ID '%s' does not exist", id),
	}
}

func instanceNotFound(id string) error {
	return &Error{
		Code:    errCodeInvalidInstanceIDNotFound,
		Message: fmt.Sprintf("The instance ID '%s' does not exist", id),
	}
}

func instanceStateError(id, action string) error {
	return &Error{
		Code:    errCodeIncorrectInstanceState,
		Message: fmt.Sprintf("The instance '%s' is not in a state from which it can be %s.", id, action),
	}
}

// privateDNSName returns the private DNS hostname AWS derives from a private
// IPv4 address.
func privateDNSName(region, ip string) string {
	host := "ip-" + strings.ReplaceAll(ip, ".", "-")

	if region == defaultRegion {
		return host + ".ec2.internal"
	}

	return host + "." + region + ".compute.internal"
}

// newMacAddress returns a random locally administered unicast MAC address.
func newMacAddress() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)

	b[0] = (b[0] | 0x02) &^ 0x01

	return fmt.Sprintf("%02x:%02x:%02x:%02x:%02x:%02x", b[0], b[1], b[2], b[3], b[4], b[5])
}

// subnetIPLocked picks the private IPv4 address of a new interface in the
// subnet: the requested address when given, otherwise the lowest free one
// past the reserved range. The caller must hold the lock.
func (m *MemoryStorage) subnetIPLocked(subnet *Subnet, requested string) (string, error) {
	prefix, err := netip.ParsePrefix(subnet.CidrBlock)
	if err != nil || !prefix.Addr().Is4() || prefix.Bits() < 1 {
		return "", &Error{
			Code:    errInvalidParameter,
			Message: fmt.Sprintf("The subnet '%s' has no usable IPv4 address range", subnet.SubnetID),
		}
	}

	prefix = prefix.Masked()
	base := binary.BigEndian.Uint32(prefix.Addr().AsSlice())
	size := uint32(1) << (32 - prefix.Bits())
	used := m.usedSubnetIPsLocked(subnet.SubnetID)

	toAddr := func(offset uint32) string {
		var b [4]byte

		binary.BigEndian.PutUint32(b[:], base+offset)

		return netip.AddrFrom4(b).String()
	}

	if requested != "" {
		addr, err := netip.ParseAddr(requested)
		if err != nil || !prefix.Contains(addr) {
			return "", &Error{
				Code: errInvalidParameter,
				Message: fmt.Sprintf("Value (%s) for parameter privateIpAddress is invalid. "+
					"Address does not fall within the subnet's address range", requested),
			}
		}

		offset := binary.BigEndian.Uint32(addr.AsSlice()) - base
		if offset < subnetReservedLeading || offset == size-1 {
			return "", &Error{
				Code: errInvalidParameter,
				Message: fmt.Sprintf("Value (%s) for parameter privateIpAddress is invalid. "+
					"The address is reserved by AWS", requested),
			}
		}

		if used[requested] {
			return "", &Error{Code: errCodeInvalidIPAddressInUse, Message: "The specified address is already in use."}
		}

		return requested, nil
	}

	for offset := uint32(subnetReservedLeading); offset < size-1; offset++ {
		if ip := toAddr(offset); !used[ip] {
			return ip, nil
		}
	}

	return "", &Error{
		Code:    "InsufficientFreeAddressesInSubnet",
		Message: fmt.Sprintf("There are not enough free addresses in subnet '%s' to satisfy the requested number of addresses.", subnet.SubnetID),
	}
}

// usedSubnetIPsLocked returns the private IPs the interfaces and the instances
// of a subnet hold. The caller must hold the lock.
func (m *MemoryStorage) usedSubnetIPsLocked(subnetID string) map[string]bool {
	used := make(map[string]bool)

	for _, eni := range m.NetworkInterfaces {
		if eni.SubnetID == subnetID {
			used[eni.PrivateIPAddress] = true
		}
	}

	for _, inst := range m.Instances {
		if inst.SubnetID == subnetID && inst.State.Code != InstanceStateTerminated {
			used[inst.PrivateIPAddress] = true
		}
	}

	return used
}

// CreateNetworkInterface creates a network interface in a subnet. The
// interface takes the VPC default security group when the request names none,
// and is available until something attaches it.
func (m *MemoryStorage) CreateNetworkInterface(_ context.Context, req *CreateNetworkInterfaceRequest) (*NetworkInterface, error) {
	interfaceType := req.InterfaceType
	if interfaceType == "" {
		interfaceType = interfaceTypeInterface
	}

	if !slices.Contains(networkInterfaceTypes, interfaceType) {
		return nil, &Error{
			Code:    errInvalidParameter,
			Message: fmt.Sprintf("Value (%s) for parameter interfaceType is invalid.", interfaceType),
		}
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	subnet, ok := m.Subnets[req.SubnetID]
	if !ok {
		return nil, &Error{
			Code:    errCodeInvalidSubnetIDNotFound,
			Message: fmt.Sprintf("The subnet ID '%s' does not exist", req.SubnetID),
		}
	}

	groups, err := m.networkInterfaceGroupsLocked(subnet, req.SecurityGroupIDs)
	if err != nil {
		return nil, err
	}

	ip, err := m.subnetIPLocked(subnet, req.PrivateIPAddress)
	if err != nil {
		return nil, err
	}

	eni := &NetworkInterface{
		NetworkInterfaceID: newResourceID(networkInterfaceIDPrefix),
		SubnetID:           subnet.SubnetID,
		VpcID:              subnet.VpcID,
		AvailabilityZone:   subnet.AvailabilityZone,
		Description:        req.Description,
		OwnerID:            service.AccountID(),
		Status:             networkInterfaceStatusAvailable,
		MacAddress:         newMacAddress(),
		PrivateIPAddress:   ip,
		InterfaceType:      interfaceType,
		SourceDestCheck:    true,
		Groups:             groups,
		Tags:               slices.Clone(req.Tags),
	}

	m.NetworkInterfaces[eni.NetworkInterfaceID] = eni
	subnet.AvailableIPAddressCount--

	m.saveLocked()

	return m.networkInterfaceViewLocked(eni), nil
}

// networkInterfaceGroupsLocked resolves the security groups of a new
// interface: each must exist in the subnet's VPC, and a request that names
// none gets the VPC default group. The caller must hold the lock.
func (m *MemoryStorage) networkInterfaceGroupsLocked(subnet *Subnet, groupIDs []string) ([]GroupIdentifier, error) {
	if len(groupIDs) == 0 {
		for _, sg := range m.SecurityGroups {
			if sg.GroupName == "default" && m.vpcScopeLocked(sg.VpcID) == subnet.VpcID {
				return []GroupIdentifier{{GroupID: sg.GroupID, GroupName: sg.GroupName}}, nil
			}
		}

		return nil, nil
	}

	groups := make([]GroupIdentifier, 0, len(groupIDs))

	for _, id := range groupIDs {
		sg, ok := m.SecurityGroups[id]
		if !ok {
			return nil, &Error{
				Code:    errCodeInvalidGroupNotFound,
				Message: fmt.Sprintf("The security group '%s' does not exist", id),
			}
		}

		if m.vpcScopeLocked(sg.VpcID) != subnet.VpcID {
			return nil, &Error{
				Code: errInvalidParameter,
				Message: fmt.Sprintf("Security group %s and subnet %s belong to different networks.",
					id, subnet.SubnetID),
			}
		}

		groups = append(groups, GroupIdentifier{GroupID: sg.GroupID, GroupName: sg.GroupName})
	}

	return groups, nil
}

// networkInterfaceViewLocked returns a copy of the interface with the
// Elastic IP address bound to it. The caller must hold the lock.
func (m *MemoryStorage) networkInterfaceViewLocked(eni *NetworkInterface) *NetworkInterface {
	out := eni.clone()

	for _, a := range m.Addresses {
		if a.NetworkInterfaceID == eni.NetworkInterfaceID {
			out.Association = a.clone()

			break
		}
	}

	return out
}

// DeleteNetworkInterface deletes a network interface. The Elastic IP address
// bound to it stays allocated and is disassociated.
func (m *MemoryStorage) DeleteNetworkInterface(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	eni, ok := m.NetworkInterfaces[id]
	if !ok {
		return networkInterfaceNotFound(id)
	}

	for _, a := range m.Addresses {
		if a.NetworkInterfaceID == id {
			m.detachAddressLocked(a)
		}
	}

	if subnet, ok := m.Subnets[eni.SubnetID]; ok {
		subnet.AvailableIPAddressCount++
	}

	delete(m.NetworkInterfaces, id)

	m.saveLocked()

	return nil
}

// DescribeNetworkInterfaces describes network interfaces in ID order. An ID
// the account does not hold fails the whole request.
func (m *MemoryStorage) DescribeNetworkInterfaces(_ context.Context, ids []string) ([]*NetworkInterface, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	for _, id := range ids {
		if _, ok := m.NetworkInterfaces[id]; !ok {
			return nil, networkInterfaceNotFound(id)
		}
	}

	out := make([]*NetworkInterface, 0, len(m.NetworkInterfaces))

	for id, eni := range m.NetworkInterfaces {
		if len(ids) > 0 && !slices.Contains(ids, id) {
			continue
		}

		out = append(out, m.networkInterfaceViewLocked(eni))
	}

	sort.Slice(out, func(i, j int) bool { return out[i].NetworkInterfaceID < out[j].NetworkInterfaceID })

	return out, nil
}

// networkInterfaceFilters are the DescribeNetworkInterfaces filters kumo
// evaluates, each mapped to the values an interface holds for it.
var networkInterfaceFilters = map[string]func(*NetworkInterface) []string{
	"network-interface-id":     func(n *NetworkInterface) []string { return []string{n.NetworkInterfaceID} },
	filterNameSubnetID:         func(n *NetworkInterface) []string { return []string{n.SubnetID} },
	filterNameVPCID:            func(n *NetworkInterface) []string { return []string{n.VpcID} },
	filterNameAvailabilityZone: func(n *NetworkInterface) []string { return []string{n.AvailabilityZone} },
	filterNameDescription:      func(n *NetworkInterface) []string { return []string{n.Description} },
	filterNameOwnerID:          func(n *NetworkInterface) []string { return []string{n.OwnerID} },
	filterNameStatus:           func(n *NetworkInterface) []string { return []string{n.Status} },
	"mac-address":              func(n *NetworkInterface) []string { return []string{n.MacAddress} },
	"interface-type":           func(n *NetworkInterface) []string { return []string{n.InterfaceType} },
	filterNamePrivateIPAddress: func(n *NetworkInterface) []string { return []string{n.PrivateIPAddress} },
	"addresses.private-ip-address": func(n *NetworkInterface) []string {
		return []string{n.PrivateIPAddress}
	},
	"group-id": func(n *NetworkInterface) []string {
		ids := make([]string, 0, len(n.Groups))
		for _, g := range n.Groups {
			ids = append(ids, g.GroupID)
		}

		return ids
	},
	filterNameGroupName: func(n *NetworkInterface) []string {
		names := make([]string, 0, len(n.Groups))
		for _, g := range n.Groups {
			names = append(names, g.GroupName)
		}

		return names
	},
	"association.allocation-id": func(n *NetworkInterface) []string {
		if n.Association == nil {
			return nil
		}

		return []string{n.Association.AllocationID}
	},
	"association.association-id": func(n *NetworkInterface) []string {
		if n.Association == nil {
			return nil
		}

		return []string{n.Association.AssociationID}
	},
	"association.public-ip": func(n *NetworkInterface) []string {
		if n.Association == nil {
			return nil
		}

		return []string{n.Association.PublicIP}
	},
}

// filterNetworkInterfaces returns the interfaces that satisfy every filter,
// keeping their order. Filter names must be valid; "tag:<key>" and "tag-key"
// match the interface tags.
func filterNetworkInterfaces(enis []*NetworkInterface, filters map[string][]string) ([]*NetworkInterface, error) {
	if err := validateTaggedFilterNames(filters, filterNamesOf(networkInterfaceFilters, "tag-key")...); err != nil {
		return nil, err
	}

	if len(filters) == 0 {
		return enis, nil
	}

	out := make([]*NetworkInterface, 0, len(enis))

	for _, eni := range enis {
		if matchFilterValues(filters, func(name string) []string {
			if get, ok := networkInterfaceFilters[name]; ok {
				return get(eni)
			}

			return tagFilterValues(eni.Tags, name)
		}) {
			out = append(out, eni)
		}
	}

	return out, nil
}

// filterNamesOf returns the keys of a filter table plus the extra names.
func filterNamesOf[T any](table map[string]func(T) []string, extra ...string) []string {
	names := make([]string, 0, len(table)+len(extra))
	for name := range table {
		names = append(names, name)
	}

	return append(names, extra...)
}

// tagFilterValues returns the values a tag filter name ("tag:<key>" or
// "tag-key") selects from tags.
func tagFilterValues(tags []Tag, name string) []string {
	if key, ok := strings.CutPrefix(name, tagFilterPrefix); ok {
		return tagValues(tags, key)
	}

	switch name {
	case filterNameTagKey:
		keys := make([]string, 0, len(tags))
		for _, t := range tags {
			keys = append(keys, t.Key)
		}

		return keys
	case filterNameTagValue:
		values := make([]string, 0, len(tags))
		for _, t := range tags {
			values = append(values, t.Value)
		}

		return values
	}

	return nil
}
