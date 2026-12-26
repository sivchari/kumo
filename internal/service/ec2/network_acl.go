package ec2

import (
	"cmp"
	"context"
	"fmt"
	"reflect"
	"slices"
)

const (
	networkACLIDPrefix            = "acl-"
	networkACLAssociationIDPrefix = "aclassoc-"
	resourceTypeNetworkACL        = "network-acl"

	// defaultAllowRuleNumber numbers the rule of a default network ACL that
	// allows all traffic.
	defaultAllowRuleNumber = 100
	// maxNetworkACLRuleNumber is the largest rule number a user can give. The
	// numbers above it are reserved.
	maxNetworkACLRuleNumber = 32766
	// denyAllRuleNumber numbers the rule every network ACL ends in, which
	// cannot be changed. The console shows it as "*".
	denyAllRuleNumber = 32767

	ruleActionAllow = "allow"
	ruleActionDeny  = "deny"

	errCodeInvalidNetworkACLIDNotFound    = "InvalidNetworkAclID.NotFound"
	errCodeInvalidNetworkACLEntryNotFound = "InvalidNetworkAclEntry.NotFound"
	errCodeNetworkACLEntryAlreadyExists   = "NetworkAclEntryAlreadyExists"
)

// CreateNetworkACL creates a network ACL in the VPC. It holds only the rules
// that deny all traffic, and no subnet. A repeat of a creation with the same
// client token returns the network ACL of the first one, and a token used with
// other parameters is an error.
func (m *MemoryStorage) CreateNetworkACL(_ context.Context, vpcID string, tags []Tag, opts ...NetworkACLOption) (*NetworkACL, error) {
	digest, err := requestDigest(struct {
		VpcID string
		Tags  []Tag
	}{vpcID, tags})
	if err != nil {
		return nil, err
	}

	acl := newNetworkACL(vpcID, newResourceID(networkACLIDPrefix), false)
	for _, opt := range opts {
		opt(acl)
	}

	acl.Tags = mergeTags(acl.Tags, tags)
	acl.RequestDigest = digest

	m.mu.Lock()
	defer m.mu.Unlock()

	for _, earlier := range m.NetworkACLs {
		if acl.ClientToken == "" || earlier.ClientToken != acl.ClientToken {
			continue
		}

		if earlier.RequestDigest != digest {
			return nil, idempotentParameterMismatch()
		}

		return earlier.clone(), nil
	}

	if _, exists := m.Vpcs[vpcID]; !exists {
		return nil, &Error{
			Code:    errCodeInvalidVpcIDNotFound,
			Message: fmt.Sprintf("The vpc ID '%s' does not exist", vpcID),
		}
	}

	m.NetworkACLs[acl.NetworkACLID] = acl

	m.saveLocked()

	return acl.clone(), nil
}

// DeleteNetworkACL deletes a network ACL that no subnet is associated with. The
// default network ACL of a VPC cannot be deleted.
func (m *MemoryStorage) DeleteNetworkACL(_ context.Context, networkACLID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	acl, err := m.networkACLLocked(networkACLID)
	if err != nil {
		return err
	}

	if acl.IsDefault {
		return &Error{
			Code:    errInvalidParameter,
			Message: "Cannot delete default network ACL " + networkACLID,
		}
	}

	if len(acl.Associations) > 0 {
		return &Error{
			Code:    errCodeDependencyViolation,
			Message: fmt.Sprintf("The network ACL '%s' has dependencies and cannot be deleted.", networkACLID),
		}
	}

	delete(m.NetworkACLs, networkACLID)
	m.saveLocked()

	return nil
}

// DescribeNetworkACLs returns the network ACLs with the IDs, or all of them
// when none is given.
func (m *MemoryStorage) DescribeNetworkACLs(_ context.Context, networkACLIDs []string) ([]*NetworkACL, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	if len(networkACLIDs) == 0 {
		acls := make([]*NetworkACL, 0, len(m.NetworkACLs))
		for _, acl := range m.NetworkACLs {
			acls = append(acls, acl.clone())
		}

		return acls, nil
	}

	acls := make([]*NetworkACL, 0, len(networkACLIDs))

	for _, id := range networkACLIDs {
		acl, err := m.networkACLLocked(id)
		if err != nil {
			return nil, err
		}

		acls = append(acls, acl.clone())
	}

	return acls, nil
}

// CreateNetworkACLEntry adds a rule to the network ACL. Creating a rule that
// exists with the same attributes changes nothing.
func (m *MemoryStorage) CreateNetworkACLEntry(_ context.Context, networkACLID string, entry *NetworkACLEntry) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	acl, err := m.networkACLLocked(networkACLID)
	if err != nil {
		return err
	}

	if i := acl.entryIndex(entry.RuleNumber, entry.Egress); i >= 0 {
		if reflect.DeepEqual(acl.Entries[i], *entry) {
			return nil
		}

		return &Error{
			Code:    errCodeNetworkACLEntryAlreadyExists,
			Message: fmt.Sprintf("The network acl entry identified by %d already exists.", entry.RuleNumber),
		}
	}

	acl.Entries = append(acl.Entries, *entry)
	sortNetworkACLEntries(acl.Entries)

	m.saveLocked()

	return nil
}

// ReplaceNetworkACLEntry replaces the rule with the number and direction of
// entry.
func (m *MemoryStorage) ReplaceNetworkACLEntry(_ context.Context, networkACLID string, entry *NetworkACLEntry) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	acl, i, err := m.networkACLEntryLocked(networkACLID, entry.RuleNumber, entry.Egress)
	if err != nil {
		return err
	}

	acl.Entries[i] = *entry

	m.saveLocked()

	return nil
}

// DeleteNetworkACLEntry deletes a rule of the network ACL.
func (m *MemoryStorage) DeleteNetworkACLEntry(_ context.Context, networkACLID string, ruleNumber int, egress bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	acl, i, err := m.networkACLEntryLocked(networkACLID, ruleNumber, egress)
	if err != nil {
		return err
	}

	acl.Entries = slices.Delete(acl.Entries, i, i+1)

	m.saveLocked()

	return nil
}

// ReplaceNetworkACLAssociation moves the subnet of an association to another
// network ACL of the same VPC and returns the new association ID. Naming the
// ACL the subnet has already changes nothing.
func (m *MemoryStorage) ReplaceNetworkACLAssociation(_ context.Context, associationID, networkACLID string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	current, i, err := m.networkACLAssociationLocked(associationID)
	if err != nil {
		return "", err
	}

	acl, err := m.networkACLLocked(networkACLID)
	if err != nil {
		return "", err
	}

	if acl.VpcID != current.VpcID {
		return "", &Error{
			Code: errInvalidParameter,
			Message: fmt.Sprintf("Network ACL %s and association %s belong to different networks",
				networkACLID, associationID),
		}
	}

	if acl == current {
		return associationID, nil
	}

	subnetID := current.Associations[i].SubnetID
	current.Associations = slices.Delete(current.Associations, i, i+1)
	newID := newResourceID(networkACLAssociationIDPrefix)
	acl.associate(newID, subnetID)

	m.saveLocked()

	return newID, nil
}

// networkACLLocked returns the network ACL. The caller must hold the lock.
func (m *MemoryStorage) networkACLLocked(networkACLID string) (*NetworkACL, error) {
	acl, ok := m.NetworkACLs[networkACLID]
	if !ok {
		return nil, &Error{
			Code:    errCodeInvalidNetworkACLIDNotFound,
			Message: fmt.Sprintf("The networkAcl ID '%s' does not exist", networkACLID),
		}
	}

	return acl, nil
}

// networkACLEntryLocked returns the network ACL and the index of its rule. The
// caller must hold the lock.
func (m *MemoryStorage) networkACLEntryLocked(networkACLID string, ruleNumber int, egress bool) (*NetworkACL, int, error) {
	acl, err := m.networkACLLocked(networkACLID)
	if err != nil {
		return nil, 0, err
	}

	i := acl.entryIndex(ruleNumber, egress)
	if i < 0 {
		return nil, 0, &Error{
			Code:    errCodeInvalidNetworkACLEntryNotFound,
			Message: fmt.Sprintf("The network acl entry identified by %d does not exist.", ruleNumber),
		}
	}

	return acl, i, nil
}

// networkACLAssociationLocked returns the network ACL holding the association
// and its index there. The caller must hold the lock.
func (m *MemoryStorage) networkACLAssociationLocked(associationID string) (*NetworkACL, int, error) {
	for _, acl := range m.NetworkACLs {
		i := slices.IndexFunc(acl.Associations, func(a NetworkACLAssociation) bool {
			return a.NetworkACLAssociationID == associationID
		})
		if i >= 0 {
			return acl, i, nil
		}
	}

	return nil, 0, &Error{
		Code:    errCodeInvalidAssociationIDNotFound,
		Message: fmt.Sprintf("The association ID '%s' does not exist", associationID),
	}
}

// entryIndex returns the index of the rule with the number and direction, or -1.
func (a *NetworkACL) entryIndex(ruleNumber int, egress bool) int {
	return slices.IndexFunc(a.Entries, func(e NetworkACLEntry) bool {
		return e.RuleNumber == ruleNumber && e.Egress == egress
	})
}

// associate adds the association of the subnet with the network ACL.
func (a *NetworkACL) associate(associationID, subnetID string) {
	a.Associations = append(a.Associations, NetworkACLAssociation{
		NetworkACLAssociationID: associationID,
		NetworkACLID:            a.NetworkACLID,
		SubnetID:                subnetID,
	})
}

// newNetworkACL returns a network ACL with the rules AWS gives it: every ACL
// ends in a rule denying all traffic, and the default one of a VPC allows all
// IPv4 traffic before that.
func newNetworkACL(vpcID, networkACLID string, isDefault bool) *NetworkACL {
	var entries []NetworkACLEntry

	for _, egress := range []bool{true, false} {
		entry := NetworkACLEntry{Egress: egress, Protocol: protocolAll, CidrBlock: cidrAllIPv4}

		if isDefault {
			entry.RuleNumber, entry.RuleAction = defaultAllowRuleNumber, ruleActionAllow
			entries = append(entries, entry)
		}

		entry.RuleNumber, entry.RuleAction = denyAllRuleNumber, ruleActionDeny
		entries = append(entries, entry)
	}

	return &NetworkACL{
		NetworkACLID: networkACLID,
		VpcID:        vpcID,
		IsDefault:    isDefault,
		Entries:      entries,
		Associations: []NetworkACLAssociation{},
		Tags:         []Tag{},
	}
}

// sortNetworkACLEntries orders the entries as AWS lists them: egress first,
// each direction by rule number.
func sortNetworkACLEntries(entries []NetworkACLEntry) {
	slices.SortFunc(entries, func(a, b NetworkACLEntry) int {
		if a.Egress != b.Egress {
			if a.Egress {
				return -1
			}

			return 1
		}

		return cmp.Compare(a.RuleNumber, b.RuleNumber)
	})
}

// defaultNetworkACLLocked returns the default network ACL of the VPC, or nil.
// The caller must hold the lock.
func (m *MemoryStorage) defaultNetworkACLLocked(vpcID string) *NetworkACL {
	for _, acl := range m.NetworkACLs {
		if acl.VpcID == vpcID && acl.IsDefault {
			return acl
		}
	}

	return nil
}

// associateDefaultNetworkACLLocked associates the subnet with the default
// network ACL of its VPC, which every subnet starts with. The caller must hold
// the lock.
func (m *MemoryStorage) associateDefaultNetworkACLLocked(subnet *Subnet, associationID string) {
	if acl := m.defaultNetworkACLLocked(subnet.VpcID); acl != nil {
		acl.associate(associationID, subnet.SubnetID)
	}
}

// removeSubnetNetworkACLLocked drops the network ACL association of a deleted
// subnet. The caller must hold the lock.
func (m *MemoryStorage) removeSubnetNetworkACLLocked(subnetID string) {
	for _, acl := range m.NetworkACLs {
		acl.Associations = slices.DeleteFunc(acl.Associations, func(a NetworkACLAssociation) bool {
			return a.SubnetID == subnetID
		})
	}
}

// checkNoNetworkACLsLocked reports a dependency violation when the VPC has a
// network ACL other than its default one. The caller must hold the lock.
func (m *MemoryStorage) checkNoNetworkACLsLocked(vpcID string) error {
	for _, acl := range m.NetworkACLs {
		if acl.VpcID == vpcID && !acl.IsDefault {
			return vpcDependencyViolation()
		}
	}

	return nil
}

// ensureDefaultNetworkACLsLocked gives every VPC without a default network ACL
// one, and associates the subnets without a network ACL with that of their VPC,
// for state persisted before network ACLs existed. The IDs are derived from the
// VPC and subnet IDs, so they are the same on every load. The caller must hold
// the lock.
func (m *MemoryStorage) ensureDefaultNetworkACLsLocked() {
	for id := range m.Vpcs {
		if m.defaultNetworkACLLocked(id) == nil {
			acl := newNetworkACL(id, derivedID(networkACLIDPrefix, id), true)
			m.NetworkACLs[acl.NetworkACLID] = acl
		}
	}

	associated := map[string]bool{}

	for _, acl := range m.NetworkACLs {
		for _, a := range acl.Associations {
			associated[a.SubnetID] = true
		}
	}

	for id, subnet := range m.Subnets {
		if !associated[id] {
			m.associateDefaultNetworkACLLocked(subnet, derivedID(networkACLAssociationIDPrefix, id))
		}
	}
}
