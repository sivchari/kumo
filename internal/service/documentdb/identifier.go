package documentdb

import "github.com/sivchari/kumo/internal/service/rdsapi"

var (
	_ rdsapi.NamespaceMember = (*MemoryStorage)(nil)
	_ rdsapi.GroupUser       = (*MemoryStorage)(nil)
)

// GroupUser describes a DB instance or DB cluster that uses the group name, or
// returns "".
func (m *MemoryStorage) GroupUser(kind rdsapi.GroupKind, name string) string {
	m.mu.RLock()
	defer m.mu.RUnlock()

	return rdsapi.DescribeGroupUser(m.Instances, m.Clusters, kind, name)
}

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

// HolderName returns "DocumentDB".
func (*MemoryStorage) HolderName() string { return "DocumentDB" }

// SetNamespace sets the namespace that new identifiers are reserved in.
func (m *MemoryStorage) SetNamespace(namespace *rdsapi.Namespace) {
	m.namespace = namespace
}

// storedInstanceInputLocked returns a copy of input with the identifiers it
// names in their stored form. The caller must hold m.mu.
func (m *MemoryStorage) storedInstanceInputLocked(input *CreateDBInstanceInput) *CreateDBInstanceInput {
	stored := *input
	stored.DBInstanceIdentifier = rdsapi.StoredIdentifier(m.Instances, input.DBInstanceIdentifier)
	stored.DBClusterIdentifier = rdsapi.StoredIdentifier(m.Clusters, input.DBClusterIdentifier)

	return &stored
}
