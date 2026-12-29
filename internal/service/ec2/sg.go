package ec2

import (
	"context"
	"fmt"
	"strings"
)

// CreateSecurityGroup creates a new security group.
func (m *MemoryStorage) CreateSecurityGroup(_ context.Context, req *CreateSecurityGroupRequest) (*SecurityGroup, error) {
	// Group names are case-insensitive, so no spelling of the reserved name
	// can be taken.
	if strings.EqualFold(req.GroupName, DefaultSecurityGroupName) {
		return nil, &Error{
			Code:    errCodeInvalidGroupReserved,
			Message: fmt.Sprintf("The security group '%s' is reserved", DefaultSecurityGroupName),
		}
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	scope := m.vpcScopeLocked(req.VpcID)

	// AWS compares the names within a VPC without case.
	for _, sg := range m.SecurityGroups {
		if strings.EqualFold(sg.GroupName, req.GroupName) && m.vpcScopeLocked(sg.VpcID) == scope {
			return nil, securityGroupDuplicate(req.GroupName, req.VpcID)
		}
	}

	sg := &SecurityGroup{
		GroupID:      newResourceID(securityGroupIDPrefix),
		GroupName:    req.GroupName,
		Description:  req.GroupDescription,
		VpcID:        req.VpcID,
		IngressRules: []IPPermission{},
		EgressRules:  []IPPermission{defaultEgressPermission()},
	}

	m.SecurityGroups[sg.GroupID] = sg

	m.saveLocked()

	return sg.clone(), nil
}

// DeleteSecurityGroup deletes a security group. The default group of a VPC
// cannot be deleted, nor can a group that is in use.
func (m *MemoryStorage) DeleteSecurityGroup(_ context.Context, groupID, groupName string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	sg := m.findSecurityGroup(groupID, groupName)
	if sg == nil {
		return securityGroupNotFound(groupID, groupName)
	}

	if m.isDefaultSecurityGroupLocked(sg) {
		return cannotDeleteDefaultSecurityGroup(sg.GroupID)
	}

	if err := m.checkSecurityGroupUnusedLocked(sg); err != nil {
		return err
	}

	delete(m.SecurityGroups, sg.GroupID)

	m.saveLocked()

	return nil
}

// AuthorizeSecurityGroupIngress adds ingress rules to a security group.
func (m *MemoryStorage) AuthorizeSecurityGroupIngress(ctx context.Context, groupID, groupName string, permissions []IPPermission) error {
	_, err := m.AuthorizeSecurityGroupRules(ctx, groupID, groupName, false, permissions, nil)

	return err
}

// AuthorizeSecurityGroupEgress adds egress rules to a security group.
func (m *MemoryStorage) AuthorizeSecurityGroupEgress(ctx context.Context, groupID string, permissions []IPPermission) error {
	_, err := m.AuthorizeSecurityGroupRules(ctx, groupID, "", true, permissions, nil)

	return err
}

// RevokeSecurityGroupIngress removes the sources of the permissions from the
// matching ingress rules. Match key is (IPProtocol, FromPort, ToPort) plus the
// source: within a matching rule, only the specified sources are removed (per
// AWS semantics). A rule left with no source is dropped entirely. A source that
// matches no rule fails with InvalidPermission.NotFound outside the default
// VPC; see RevokeSecurityGroupRulesDetailed.
func (m *MemoryStorage) RevokeSecurityGroupIngress(ctx context.Context, groupID, groupName string, permissions []IPPermission) error {
	_, err := m.RevokeSecurityGroupRules(ctx, groupID, groupName, false, permissions, nil)

	return err
}

// RevokeSecurityGroupEgress is the egress mirror of the ingress
// revoke. Egress lookup is by GroupID only, matching Authorize.
func (m *MemoryStorage) RevokeSecurityGroupEgress(ctx context.Context, groupID string, permissions []IPPermission) error {
	_, err := m.RevokeSecurityGroupRules(ctx, groupID, "", true, permissions, nil)

	return err
}

// DescribeSecurityGroups returns SGs filtered by GroupId / GroupName,
// or every SG when both filters are empty. A GroupName names a group of the
// default VPC only, as the AWS API does; callers look up a group of another
// VPC by ID or by the group-name filter. An ID or a name of no group is an
// InvalidGroup.NotFound error. The groups are deep copies, so the caller may
// read them while rules are authorized or revoked.
func (m *MemoryStorage) DescribeSecurityGroups(_ context.Context, groupIDs, groupNames []string) ([]*SecurityGroup, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	if len(groupIDs) == 0 && len(groupNames) == 0 {
		out := make([]*SecurityGroup, 0, len(m.SecurityGroups))
		for _, sg := range m.SecurityGroups {
			out = append(out, sg.clone())
		}

		return out, nil
	}

	out := make([]*SecurityGroup, 0)

	for _, id := range groupIDs {
		sg, ok := m.SecurityGroups[id]
		if !ok {
			return nil, securityGroupNotFound(id, "")
		}

		out = append(out, sg.clone())
	}

	for _, name := range groupNames {
		sg := m.findSecurityGroup("", name)
		if sg == nil {
			return nil, securityGroupNotFound("", name)
		}

		out = append(out, sg.clone())
	}

	return out, nil
}

// findSecurityGroup finds a security group by ID or by name. A name is unique
// only within a VPC, so it names a group of the default VPC, the only VPC in
// which the AWS API accepts a group name. The caller must hold the lock.
func (m *MemoryStorage) findSecurityGroup(groupID, groupName string) *SecurityGroup {
	if groupID != "" {
		return m.SecurityGroups[groupID]
	}

	return m.securityGroupByNameLocked(groupName, m.inDefaultVPCLocked)
}

// securityGroupByNameLocked returns the group of the name among those that
// inScope accepts, ignoring case as AWS does. A stored state may hold names
// that differ only in case, so an exact match comes first and the lowest ID
// breaks the other ties. The caller must hold the lock.
func (m *MemoryStorage) securityGroupByNameLocked(name string, inScope func(*SecurityGroup) bool) *SecurityGroup {
	var found *SecurityGroup

	for _, sg := range m.SecurityGroups {
		if !strings.EqualFold(sg.GroupName, name) || !inScope(sg) {
			continue
		}

		if sg.GroupName == name {
			return sg
		}

		if found == nil || sg.GroupID < found.GroupID {
			found = sg
		}
	}

	return found
}

// vpcScopeLocked returns the key that group names are unique within for a group
// created in vpcID. A group without a VPC ID lives in the default VPC, so it
// shares the scope of a group that names the default VPC by its ID. The caller
// must hold the lock.
func (m *MemoryStorage) vpcScopeLocked(vpcID string) string {
	if vpcID != "" {
		return vpcID
	}

	for id, vpc := range m.Vpcs {
		if vpc.IsDefault {
			return id
		}
	}

	return ""
}

// securityGroupDuplicate is the InvalidGroup.Duplicate error of a group name
// already taken within its VPC.
func securityGroupDuplicate(groupName, vpcID string) error {
	msg := fmt.Sprintf("The security group '%s' already exists", groupName)
	if vpcID != "" {
		msg += fmt.Sprintf(" for VPC '%s'", vpcID)
	}

	return &Error{Code: errCodeInvalidGroupDuplicate, Message: msg}
}

// resolveSecurityGroups resolves security group IDs and names to
// GroupIdentifiers. A name names a group of the default VPC. The caller must
// hold the lock.
func (m *MemoryStorage) resolveSecurityGroups(groupIDs, groupNames []string) []GroupIdentifier {
	var result []GroupIdentifier

	for _, id := range groupIDs {
		if sg, exists := m.SecurityGroups[id]; exists {
			result = append(result, GroupIdentifier{
				GroupID:   sg.GroupID,
				GroupName: sg.GroupName,
			})
		}
	}

	for _, name := range groupNames {
		if sg := m.findSecurityGroup("", name); sg != nil {
			result = append(result, GroupIdentifier{
				GroupID:   sg.GroupID,
				GroupName: sg.GroupName,
			})
		}
	}

	return result
}
