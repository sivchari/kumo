package ec2

import (
	"fmt"
	"slices"
)

// checkSecurityGroupUnusedLocked reports a dependency violation while an
// instance that is not terminated, a network interface or a rule of another
// group of the same VPC refers to the group. A rule of the group itself does
// not hold it. The caller must hold the lock.
func (m *MemoryStorage) checkSecurityGroupUnusedLocked(sg *SecurityGroup) error {
	if !m.groupAssignedLocked(sg.GroupID) && !m.groupReferencedLocked(sg) {
		return nil
	}

	return &Error{
		Code:    errCodeDependencyViolation,
		Message: fmt.Sprintf("resource %s has a dependent object", sg.GroupID),
	}
}

// groupAssignedLocked reports whether an instance that is not terminated or a
// network interface is in the group. The caller must hold the lock.
func (m *MemoryStorage) groupAssignedLocked(groupID string) bool {
	isGroup := func(g GroupIdentifier) bool { return g.GroupID == groupID }

	for _, inst := range m.Instances {
		if inst.State.Code != InstanceStateTerminated && slices.ContainsFunc(inst.SecurityGroups, isGroup) {
			return true
		}
	}

	for _, eni := range m.NetworkInterfaces {
		if slices.ContainsFunc(eni.Groups, isGroup) {
			return true
		}
	}

	// An endpoint in no subnet has no interface to hold its groups.
	for _, endpoint := range m.VpcEndpoints {
		if slices.ContainsFunc(endpoint.Groups, isGroup) {
			return true
		}
	}

	return false
}

// groupReferencedLocked reports whether a rule of another group of the same
// VPC names the group as its source or destination. The caller must hold the
// lock.
func (m *MemoryStorage) groupReferencedLocked(sg *SecurityGroup) bool {
	scope := m.vpcScopeLocked(sg.VpcID)
	namesGroup := func(p IPPermission) bool {
		return slices.ContainsFunc(p.UserIDGroupPairs, func(pair UserIDGroupPair) bool {
			return pair.GroupID == sg.GroupID
		})
	}

	for _, other := range m.SecurityGroups {
		if other.GroupID == sg.GroupID || m.vpcScopeLocked(other.VpcID) != scope {
			continue
		}

		if slices.ContainsFunc(other.IngressRules, namesGroup) || slices.ContainsFunc(other.EgressRules, namesGroup) {
			return true
		}
	}

	return false
}

// checkSubnetUnusedLocked reports a dependency violation while an instance that
// is not terminated, a network interface or a NAT gateway that is not deleted
// is in the subnet. The caller must hold the lock.
func (m *MemoryStorage) checkSubnetUnusedLocked(subnetID string) error {
	if len(m.usedSubnetIPsLocked(subnetID)) == 0 && !m.natGatewayInSubnetLocked(subnetID) {
		return nil
	}

	return &Error{
		Code:    errCodeDependencyViolation,
		Message: fmt.Sprintf("The subnet '%s' has dependencies and cannot be deleted.", subnetID),
	}
}

// natGatewayInSubnetLocked reports whether a NAT gateway that is not deleted is
// in the subnet. One loaded from an earlier snapshot whose subnet had no free
// address has no network interface among the address holders. The caller must
// hold the lock.
func (m *MemoryStorage) natGatewayInSubnetLocked(subnetID string) bool {
	for _, natgw := range m.NatGateways {
		if natgw.SubnetID == subnetID && natgw.State != natGatewayStateDeleted {
			return true
		}
	}

	return false
}
