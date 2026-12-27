package rds

import "github.com/sivchari/kumo/internal/service/rdsapi"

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
