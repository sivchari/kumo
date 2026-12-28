package ec2

import (
	"fmt"
	"net/netip"
)

const errCodeInvalidSubnetConflict = "InvalidSubnet.Conflict"

// reservedAddresses counts the addresses AWS keeps of every subnet: those at
// the start and the last one.
const reservedAddresses = subnetReservedLeading + 1

// hostAddresses returns how many addresses a subnet of the IPv4 block can give
// out.
func hostAddresses(block netip.Prefix) int {
	return 1<<(32-block.Bits()) - reservedAddresses
}

// checkSubnetBlockLocked refuses a subnet block that does not lie inside the
// VPC's or that overlaps another subnet of the VPC. A block saved by an earlier
// version that does not parse restricts nothing. The caller must hold the lock.
func (m *MemoryStorage) checkSubnetBlockLocked(vpc *Vpc, block netip.Prefix) error {
	outer, err := netip.ParsePrefix(vpc.CidrBlock)
	if err == nil && (block.Bits() < outer.Bits() || !outer.Contains(block.Addr())) {
		return &Error{Code: errCodeInvalidSubnetRange, Message: fmt.Sprintf("The CIDR '%s' is invalid.", block)}
	}

	for _, subnet := range m.Subnets {
		if subnet.VpcID != vpc.VpcID {
			continue
		}

		if taken, err := netip.ParsePrefix(subnet.CidrBlock); err == nil && taken.Overlaps(block) {
			return &Error{
				Code:    errCodeInvalidSubnetConflict,
				Message: fmt.Sprintf("The CIDR '%s' conflicts with another subnet", block),
			}
		}
	}

	return nil
}

// countSubnetAddressesLocked sets the free address count of every subnet from
// the size of its block and the addresses in use. Snapshots of earlier versions
// hold 251, less those in use, for a block of any size. The caller must hold
// the lock.
func (m *MemoryStorage) countSubnetAddressesLocked() {
	for id, subnet := range m.Subnets {
		block, err := netip.ParsePrefix(subnet.CidrBlock)
		if err != nil || !block.Addr().Is4() {
			continue
		}

		// Blocks too small to hold an address were accepted before.
		subnet.AvailableIPAddressCount = max(0, hostAddresses(block)-len(m.usedSubnetIPsLocked(id)))
	}
}
