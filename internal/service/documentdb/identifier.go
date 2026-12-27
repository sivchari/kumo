package documentdb

import "github.com/sivchari/kumo/internal/service/rdsapi"

// storedInstanceInputLocked returns a copy of input with the identifiers it
// names in their stored form. The caller must hold m.mu.
func (m *MemoryStorage) storedInstanceInputLocked(input *CreateDBInstanceInput) *CreateDBInstanceInput {
	stored := *input
	stored.DBInstanceIdentifier = rdsapi.StoredIdentifier(m.Instances, input.DBInstanceIdentifier)
	stored.DBClusterIdentifier = rdsapi.StoredIdentifier(m.Clusters, input.DBClusterIdentifier)

	return &stored
}
