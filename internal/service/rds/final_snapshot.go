package rds

import (
	"fmt"
	"slices"
	"time"

	"github.com/sivchari/kumo/internal/service/rdsapi"
)

// checkFinalSnapshot checks what final asks about the delete of instance. A
// member of a DB cluster has no final DB snapshot, unlike other instances.
func checkFinalSnapshot(instance *DBInstance, final *rdsapi.FinalSnapshot) error {
	check := final.Check
	if instance.DBClusterIdentifier != "" {
		check = final.CheckClusterInstance
	}

	if err := check(); err != nil {
		return fmt.Errorf("failed to check the final snapshot: %w", err)
	}

	return nil
}

// takeInstanceSnapshotLocked stores the snapshot of instance that a delete or a
// stop asks for, if identifier names one. The caller must hold m.mu.
func (m *MemoryStorage) takeInstanceSnapshotLocked(instance *DBInstance, identifier string) error {
	if identifier == "" {
		return nil
	}

	id := rdsapi.StoredIdentifier(m.Snapshots, identifier)
	if _, exists := m.Snapshots[id]; exists {
		return snapshotAlreadyExistsError(id)
	}

	view := m.instanceViewLocked(instance)

	var tags []Tag
	if view.CopyTagsToSnapshot {
		tags = view.Tags
	}

	m.Snapshots[id] = m.newDBSnapshot(id, view, tags)

	return nil
}

// takeFinalClusterSnapshotLocked is takeFinalSnapshotLocked for a DB cluster.
func (m *MemoryStorage) takeFinalClusterSnapshotLocked(cluster *DBCluster, final *rdsapi.FinalSnapshot) error {
	if final.Identifier == "" {
		return nil
	}

	var tags []Tag
	if cluster.CopyTagsToSnapshot {
		tags = cluster.Tags
	}

	if _, err := m.addClusterSnapshotLocked(cluster, final.Identifier, tags); err != nil {
		return fmt.Errorf("failed to take the final snapshot: %w", err)
	}

	return nil
}

// addClusterSnapshotLocked stores a snapshot of cluster named identifier and
// returns a copy of it. The caller must hold m.mu.
func (m *MemoryStorage) addClusterSnapshotLocked(cluster *DBCluster, identifier string, tags []Tag) (*DBClusterSnapshot, error) {
	if err := m.ClusterSnapshots.Add(defaultRegion, &DBClusterSnapshot{
		DBClusterSnapshotIdentifier: identifier,
		DBClusterIdentifier:         cluster.DBClusterIdentifier,
		Engine:                      cluster.Engine,
		EngineVersion:               cluster.EngineVersion,
		EngineMode:                  cluster.EngineMode,
		ClusterCreateTime:           cluster.ClusterCreateTime,
		AllocatedStorage:            cluster.AllocatedStorage,
		Port:                        cluster.Port,
		AvailabilityZones:           slices.Clone(cluster.AvailabilityZones),
		MasterUsername:              cluster.MasterUsername,
		StorageEncrypted:            cluster.StorageEncrypted,
		DbClusterResourceID:         cluster.DbClusterResourceID,
		Tags:                        tags,
	}); err != nil {
		return nil, fmt.Errorf("failed to add the DB cluster snapshot: %w", err)
	}

	snapshots, err := m.ClusterSnapshots.Describe(identifier)
	if err != nil {
		return nil, fmt.Errorf("failed to read the DB cluster snapshot: %w", err)
	}

	return &snapshots[0], nil
}

// newDBSnapshot returns a snapshot named identifier of instance, which must be a
// view returned by instanceViewLocked.
func (m *MemoryStorage) newDBSnapshot(identifier string, instance *DBInstance, tags []Tag) *DBSnapshot {
	return &DBSnapshot{
		DBSnapshotIdentifier: identifier,
		DBSnapshotArn:        m.dbSnapshotArn(identifier),
		DBInstanceIdentifier: instance.DBInstanceIdentifier,
		Engine:               instance.Engine,
		EngineVersion:        instance.EngineVersion,
		Status:               DBSnapshotStatusAvailable,
		SnapshotType:         snapshotTypeManual,
		SnapshotCreateTime:   time.Now(),
		AllocatedStorage:     instance.AllocatedStorage,
		Port:                 instance.Endpoint.Port,
		AvailabilityZone:     instance.AvailabilityZone,
		MasterUsername:       instance.MasterUsername,
		StorageType:          instance.StorageType,
		Encrypted:            instance.StorageEncrypted,
		Tags:                 tags,
		DbiResourceID:        instance.DbiResourceID,
	}
}

func snapshotAlreadyExistsError(identifier string) error {
	return &Error{
		Code:    errDBSnapshotAlreadyExists,
		Message: fmt.Sprintf("DB snapshot already exists: %s", identifier),
	}
}
