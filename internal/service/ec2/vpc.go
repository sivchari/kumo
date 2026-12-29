package ec2

import (
	"context"
	"fmt"
)

// CreateVpc creates a new VPC. It drops the host bits of the CIDR block, and
// refuses a block that is not IPv4 or whose netmask is outside /16 to /28.
func (m *MemoryStorage) CreateVpc(_ context.Context, req *CreateVpcRequest) (*Vpc, error) {
	block, err := canonicalBlock(req.CidrBlock, errCodeInvalidVpcRange)
	if err != nil {
		return nil, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	vpc := &Vpc{
		VpcID:              newResourceID("vpc-"),
		CidrBlock:          block.String(),
		State:              stateAvailable,
		IsDefault:          false,
		InstanceTenancy:    req.InstanceTenancy,
		EnableDNSSupport:   true, // matches AWS default
		EnableDNSHostnames: false,
		Tags:               []Tag{},
	}

	if vpc.InstanceTenancy == "" {
		vpc.InstanceTenancy = "default"
	}

	vpc.CidrBlockAssociations = []VpcCidrBlockAssociation{{
		AssociationID: newResourceID(vpcAssociationIDPrefix),
		CidrBlock:     vpc.CidrBlock,
		State:         cidrBlockAssociated,
	}}

	m.Vpcs[vpc.VpcID] = vpc

	main := newMainRouteTable(vpc, newResourceID("rtb-"), newResourceID(routeTableAssociationIDPrefix))
	m.RouteTables[main.RouteTableID] = main

	acl := newNetworkACL(vpc.VpcID, newResourceID(networkACLIDPrefix), true)
	m.NetworkACLs[acl.NetworkACLID] = acl

	m.addDefaultSecurityGroupLocked(vpc.VpcID, newResourceID(securityGroupIDPrefix))
	m.ensureRuleIDsLocked()

	m.saveLocked()

	return vpc.clone(), nil
}

// DeleteVpc deletes a VPC.
func (m *MemoryStorage) DeleteVpc(_ context.Context, vpcID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if _, exists := m.Vpcs[vpcID]; !exists {
		return &Error{
			Code:    errCodeInvalidVpcIDNotFound,
			Message: fmt.Sprintf("The vpc ID '%s' does not exist", vpcID),
		}
	}

	// Check for dependencies
	for _, subnet := range m.Subnets {
		if subnet.VpcID == vpcID {
			return vpcDependencyViolation()
		}
	}

	for _, igw := range m.InternetGateways {
		for _, attachment := range igw.Attachments {
			if attachment.VpcID == vpcID {
				return vpcDependencyViolation()
			}
		}
	}

	if err := m.checkNoEgressOnlyGatewaysLocked(vpcID); err != nil {
		return err
	}

	if err := m.checkNoRouteTablesLocked(vpcID); err != nil {
		return err
	}

	if err := m.checkNoSecurityGroupsLocked(vpcID); err != nil {
		return err
	}

	if err := m.checkNoNetworkACLsLocked(vpcID); err != nil {
		return err
	}

	if err := m.checkNoVpcEndpointsLocked(vpcID); err != nil {
		return err
	}

	if sg := m.defaultSecurityGroupLocked(vpcID); sg != nil {
		delete(m.SecurityGroups, sg.GroupID)
	}

	if acl := m.defaultNetworkACLLocked(vpcID); acl != nil {
		delete(m.NetworkACLs, acl.NetworkACLID)
	}

	delete(m.Vpcs, vpcID)
	m.deleteMainRouteTableLocked(vpcID)

	m.saveLocked()

	return nil
}

// DescribeVpcs describes VPCs.
func (m *MemoryStorage) DescribeVpcs(_ context.Context, vpcIDs []string) ([]*Vpc, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	if len(vpcIDs) == 0 {
		vpcs := make([]*Vpc, 0, len(m.Vpcs))
		for _, vpc := range m.Vpcs {
			vpcs = append(vpcs, vpc.clone())
		}

		return vpcs, nil
	}

	vpcs := make([]*Vpc, 0, len(vpcIDs))

	for _, id := range vpcIDs {
		vpc, exists := m.Vpcs[id]
		if !exists {
			return nil, &Error{
				Code:    errCodeInvalidVpcIDNotFound,
				Message: fmt.Sprintf("The vpc ID '%s' does not exist", id),
			}
		}

		vpcs = append(vpcs, vpc.clone())
	}

	return vpcs, nil
}

// ModifyVpcAttribute applies VPC attribute updates. Only set (non-nil) fields
// are touched, matching the AWS one-attribute-per-call semantics.
func (m *MemoryStorage) ModifyVpcAttribute(_ context.Context, vpcID string, updates VpcAttributeUpdates) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	vpc, ok := m.Vpcs[vpcID]
	if !ok {
		return &Error{
			Code:    errCodeInvalidVpcIDNotFound,
			Message: fmt.Sprintf("The vpc ID '%s' does not exist", vpcID),
		}
	}

	if updates.EnableDNSHostnames != nil {
		vpc.EnableDNSHostnames = *updates.EnableDNSHostnames
	}

	if updates.EnableDNSSupport != nil {
		vpc.EnableDNSSupport = *updates.EnableDNSSupport
	}

	m.saveLocked()

	return nil
}
