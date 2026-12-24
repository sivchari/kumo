package ec2

import (
	"fmt"

	"github.com/sivchari/kumo/internal/service"
)

// DefaultSecurityGroupName is the name of the security group every VPC is
// created with. AWS reserves it.
const DefaultSecurityGroupName = "default"

const (
	// defaultSecurityGroupDescription is the description AWS gives that group.
	defaultSecurityGroupDescription = "default VPC security group"
	// securityGroupIDPrefix starts every security group ID.
	securityGroupIDPrefix = "sg-"

	errCodeCannotDelete         = "CannotDelete"
	errCodeInvalidGroupReserved = "InvalidGroup.Reserved"
)

// addDefaultSecurityGroupLocked gives the VPC its default security group,
// which lets its members reach each other and lets them reach any IPv4
// address. The rules have no IDs yet: ensureRuleIDsLocked derives them from
// the group ID. The caller must hold the lock.
func (m *MemoryStorage) addDefaultSecurityGroupLocked(vpcID, groupID string) {
	m.SecurityGroups[groupID] = &SecurityGroup{
		GroupID:     groupID,
		GroupName:   DefaultSecurityGroupName,
		Description: defaultSecurityGroupDescription,
		VpcID:       vpcID,
		IngressRules: []IPPermission{{
			IPProtocol:       protocolAll,
			FromPort:         allPorts,
			ToPort:           allPorts,
			UserIDGroupPairs: []UserIDGroupPair{{GroupID: groupID, UserID: service.AccountID()}},
		}},
		EgressRules: []IPPermission{{
			IPProtocol: protocolAll,
			FromPort:   allPorts,
			ToPort:     allPorts,
			IPRanges:   []IPRange{{CidrIP: cidrAllIPv4}},
		}},
	}
}

// ensureDefaultSecurityGroupsLocked gives every VPC without a group named
// "default" one, for state persisted before VPCs had them. A group of that name
// the state already holds is the VPC's default group from then on, with the
// rules it has: AWS has exactly one group of the name in a VPC. The group ID is
// derived from the VPC ID, so it is the same on every load whether or not the
// state was saved in between. The caller must hold the lock.
func (m *MemoryStorage) ensureDefaultSecurityGroupsLocked() {
	for vpcID := range m.Vpcs {
		if m.defaultSecurityGroupLocked(vpcID) == nil {
			m.addDefaultSecurityGroupLocked(vpcID, derivedID(securityGroupIDPrefix, vpcID))
		}
	}
}

// defaultSecurityGroupLocked returns the default security group of the VPC, or
// nil when it has none. kumo never stores a second group of the name in a VPC;
// should an edited state hold several, the one with the smallest ID is the
// default and the others are ordinary groups. The caller must hold the lock.
func (m *MemoryStorage) defaultSecurityGroupLocked(vpcID string) *SecurityGroup {
	var found *SecurityGroup

	for _, sg := range m.SecurityGroups {
		if sg.VpcID != vpcID || sg.GroupName != DefaultSecurityGroupName {
			continue
		}

		if found == nil || sg.GroupID < found.GroupID {
			found = sg
		}
	}

	return found
}

// isDefaultSecurityGroupLocked reports whether the group is the default one of
// a VPC. A group of that name whose VPC does not exist is an ordinary group.
// The caller must hold the lock.
func (m *MemoryStorage) isDefaultSecurityGroupLocked(sg *SecurityGroup) bool {
	if _, ok := m.Vpcs[sg.VpcID]; !ok {
		return false
	}

	found := m.defaultSecurityGroupLocked(sg.VpcID)

	return found != nil && found.GroupID == sg.GroupID
}

// checkNoSecurityGroupsLocked reports a dependency violation when the VPC has a
// security group other than its default one. The caller must hold the lock.
func (m *MemoryStorage) checkNoSecurityGroupsLocked(vpcID string) error {
	found := m.defaultSecurityGroupLocked(vpcID)

	for _, sg := range m.SecurityGroups {
		if sg.VpcID == vpcID && (found == nil || sg.GroupID != found.GroupID) {
			return vpcDependencyViolation()
		}
	}

	return nil
}

// cannotDeleteDefaultSecurityGroup is the error of deleting the default
// security group of a VPC.
func cannotDeleteDefaultSecurityGroup(groupID string) error {
	return &Error{
		Code: errCodeCannotDelete,
		Message: fmt.Sprintf("the specified group: %q name: %q cannot be deleted by a user",
			groupID, DefaultSecurityGroupName),
	}
}
