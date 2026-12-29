package ec2

import (
	"cmp"
	"context"
	"fmt"
)

// CreateSubnet creates a new subnet. It treats the CIDR block as CreateVpc
// does, and also refuses one outside the VPC's block or overlapping another
// subnet of the VPC.
func (m *MemoryStorage) CreateSubnet(_ context.Context, req *CreateSubnetRequest) (*Subnet, error) {
	block, err := canonicalBlock(req.CidrBlock, errCodeInvalidSubnetRange)
	if err != nil {
		return nil, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	vpc, exists := m.Vpcs[req.VpcID]
	if !exists {
		return nil, &Error{
			Code:    errCodeInvalidVpcIDNotFound,
			Message: fmt.Sprintf("The vpc ID '%s' does not exist", req.VpcID),
		}
	}

	if err := m.checkSubnetBlockLocked(vpc, block); err != nil {
		return nil, err
	}

	zone, err := subnetZone(cmp.Or(req.Region, m.region), req.AvailabilityZone, req.AvailabilityZoneID)
	if err != nil {
		return nil, err
	}

	subnet := &Subnet{
		SubnetID:                newResourceID("subnet-"),
		VpcID:                   req.VpcID,
		CidrBlock:               block.String(),
		AvailabilityZone:        zone,
		AvailableIPAddressCount: hostAddresses(block),
		State:                   stateAvailable,
		MapPublicIPOnLaunch:     false,
		Tags:                    []Tag{},
	}

	m.Subnets[subnet.SubnetID] = subnet
	m.associateDefaultNetworkACLLocked(subnet, newResourceID(networkACLAssociationIDPrefix))

	m.saveLocked()

	return subnet.clone(), nil
}

// DeleteSubnet deletes a subnet that nothing is in.
func (m *MemoryStorage) DeleteSubnet(_ context.Context, subnetID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if _, exists := m.Subnets[subnetID]; !exists {
		return &Error{
			Code:    errCodeInvalidSubnetIDNotFound,
			Message: fmt.Sprintf("The subnet ID '%s' does not exist", subnetID),
		}
	}

	if err := m.checkSubnetUnusedLocked(subnetID); err != nil {
		return err
	}

	delete(m.Subnets, subnetID)
	m.removeSubnetAssociationsLocked(subnetID)
	m.removeSubnetNetworkACLLocked(subnetID)

	m.saveLocked()

	return nil
}

// DescribeSubnets describes subnets.
func (m *MemoryStorage) DescribeSubnets(_ context.Context, subnetIDs []string) ([]*Subnet, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	if len(subnetIDs) == 0 {
		subnets := make([]*Subnet, 0, len(m.Subnets))
		for _, subnet := range m.Subnets {
			subnets = append(subnets, subnet.clone())
		}

		return subnets, nil
	}

	subnets := make([]*Subnet, 0, len(subnetIDs))

	for _, id := range subnetIDs {
		subnet, exists := m.Subnets[id]
		if !exists {
			return nil, &Error{
				Code:    errCodeInvalidSubnetIDNotFound,
				Message: fmt.Sprintf("The subnet ID '%s' does not exist", id),
			}
		}

		subnets = append(subnets, subnet.clone())
	}

	return subnets, nil
}

// ModifySubnetAttribute applies subnet attribute updates.
func (m *MemoryStorage) ModifySubnetAttribute(_ context.Context, subnetID string, updates SubnetAttributeUpdates) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	subnet, ok := m.Subnets[subnetID]
	if !ok {
		return &Error{
			Code:    errCodeInvalidSubnetIDNotFound,
			Message: fmt.Sprintf("The subnet ID '%s' does not exist", subnetID),
		}
	}

	if updates.MapPublicIPOnLaunch != nil {
		subnet.MapPublicIPOnLaunch = *updates.MapPublicIPOnLaunch
	}

	if updates.AssignIPv6AddressOnCreation != nil {
		subnet.AssignIPv6AddressOnCreation = *updates.AssignIPv6AddressOnCreation
	}

	m.saveLocked()

	return nil
}
