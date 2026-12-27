package rds

import "github.com/sivchari/kumo/internal/service/rdsapi"

var _ rdsapi.NamespaceMember = (*MemoryStorage)(nil)

// HoldsName reports whether a DB instance or DB cluster, as kind says, has the
// identifier id in any case.
func (m *MemoryStorage) HoldsName(kind rdsapi.NameKind, id string) bool {
	m.mu.RLock()
	defer m.mu.RUnlock()

	if kind == rdsapi.ClusterName {
		return rdsapi.HoldsIdentifier(m.Clusters, id)
	}

	return rdsapi.HoldsIdentifier(m.Instances, id)
}

// HolderName returns "RDS".
func (*MemoryStorage) HolderName() string { return "RDS" }

// SetNamespace sets the namespace that new identifiers are reserved in.
func (m *MemoryStorage) SetNamespace(namespace *rdsapi.Namespace) {
	m.namespace = namespace
}

// storedInstanceInputLocked returns a copy of input with the identifiers and
// the subnet group it names in their stored form. The caller must hold m.mu.
func (m *MemoryStorage) storedInstanceInputLocked(input *CreateDBInstanceInput) *CreateDBInstanceInput {
	stored := *input
	stored.DBInstanceIdentifier = rdsapi.StoredIdentifier(m.Instances, input.DBInstanceIdentifier)
	stored.DBClusterIdentifier = rdsapi.StoredIdentifier(m.Clusters, input.DBClusterIdentifier)
	stored.DBSubnetGroupName = rdsapi.StoredIdentifier(m.SubnetGroups, input.DBSubnetGroupName)

	return &stored
}

// storedClusterInputLocked is storedInstanceInputLocked for a DB cluster.
func (m *MemoryStorage) storedClusterInputLocked(input *CreateDBClusterInput) *CreateDBClusterInput {
	stored := *input
	stored.DBClusterIdentifier = rdsapi.StoredIdentifier(m.Clusters, input.DBClusterIdentifier)
	stored.DBSubnetGroupName = rdsapi.StoredIdentifier(m.SubnetGroups, input.DBSubnetGroupName)

	return &stored
}

// storedInstanceChangeLocked is storedInstanceInputLocked for the subnet group
// a change to a DB instance asks for.
func (m *MemoryStorage) storedInstanceChangeLocked(input *ModifyDBInstanceInput) *ModifyDBInstanceInput {
	stored := *input
	stored.DBSubnetGroupName = rdsapi.StoredIdentifier(m.SubnetGroups, input.DBSubnetGroupName)

	return &stored
}
