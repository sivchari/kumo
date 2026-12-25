package rds

import (
	"fmt"
	"slices"
	"time"

	"github.com/sivchari/kumo/internal/service/rdsapi"
)

// paramFinalSnapshot is the parameter that names the final snapshot of a delete.
const paramFinalSnapshot = "FinalDBSnapshotIdentifier"

// DeleteOption says more about how a DB instance or cluster is deleted.
type DeleteOption func(*finalSnapshot)

// finalSnapshot is what a delete asks about the final snapshot.
type finalSnapshot struct {
	skip       bool
	identifier string
}

// WithFinalSnapshot takes a final snapshot named identifier before the delete.
// An empty identifier names none.
func WithFinalSnapshot(identifier string) DeleteOption {
	return func(f *finalSnapshot) {
		f.identifier = identifier
	}
}

// WithSkipFinalSnapshot deletes without a final snapshot if skip is true.
func WithSkipFinalSnapshot(skip bool) DeleteOption {
	return func(f *finalSnapshot) {
		f.skip = skip
	}
}

func newFinalSnapshot(opts []DeleteOption) *finalSnapshot {
	f := &finalSnapshot{}
	for _, o := range opts {
		o(f)
	}

	return f
}

// newDeleteFinalSnapshot is newFinalSnapshot for a delete that also takes skip
// as an argument, which opts override.
func newDeleteFinalSnapshot(skip bool, opts []DeleteOption) *finalSnapshot {
	return newFinalSnapshot(append([]DeleteOption{WithSkipFinalSnapshot(skip)}, opts...))
}

// check returns the error AWS answers a delete with that neither skips the final
// snapshot nor names it, does both, or gives it a name no snapshot can have.
func (f *finalSnapshot) check() error {
	switch {
	case f.skip && f.identifier != "":
		return combinationError("FinalDBSnapshotIdentifier can not be specified when SkipFinalSnapshot is enabled.")
	case !f.skip && f.identifier == "":
		return combinationError("FinalDBSnapshotIdentifier is required unless SkipFinalSnapshot is specified.")
	}

	if err := rdsapi.CheckSnapshotIdentifier(paramFinalSnapshot, f.identifier); err != nil {
		return fmt.Errorf("failed to check the final snapshot identifier: %w", err)
	}

	return nil
}

// checkForInstance is check for the delete of instance. A member of a DB cluster
// has no final DB snapshot, since the cluster holds its data, so it needs
// neither parameter and cannot name one.
func (f *finalSnapshot) checkForInstance(instance *DBInstance) error {
	if instance.DBClusterIdentifier == "" {
		return f.check()
	}

	if f.identifier != "" {
		return combinationError("FinalDBSnapshotIdentifier can not be specified when deleting a cluster instance")
	}

	return nil
}

func combinationError(message string) error {
	return &Error{Code: errInvalidParameterCombination, Message: message}
}

// takeFinalSnapshotLocked stores the final snapshot of instance, if final names
// one. The caller must hold m.mu.
func (m *MemoryStorage) takeFinalSnapshotLocked(instance *DBInstance, final *finalSnapshot) error {
	if final.identifier == "" {
		return nil
	}

	if _, exists := m.Snapshots[final.identifier]; exists {
		return snapshotAlreadyExistsError(final.identifier)
	}

	view := m.instanceViewLocked(instance)

	var tags []Tag
	if view.CopyTagsToSnapshot {
		tags = view.Tags
	}

	m.Snapshots[final.identifier] = m.newDBSnapshot(final.identifier, view, tags)

	return nil
}

// takeFinalClusterSnapshotLocked is takeFinalSnapshotLocked for a DB cluster.
func (m *MemoryStorage) takeFinalClusterSnapshotLocked(cluster *DBCluster, final *finalSnapshot) error {
	if final.identifier == "" {
		return nil
	}

	if _, exists := m.ClusterSnapshots[final.identifier]; exists {
		return &Error{
			Code:    errDBClusterSnapshotExists,
			Message: fmt.Sprintf("DB cluster snapshot already exists: %s", final.identifier),
		}
	}

	var tags []Tag
	if cluster.CopyTagsToSnapshot {
		tags = slices.Clone(cluster.Tags)
	}

	m.ClusterSnapshots[final.identifier] = &DBClusterSnapshot{
		DBClusterSnapshotIdentifier: final.identifier,
		DBClusterSnapshotArn:        m.arn(arnTypeClusterSnapshot, final.identifier),
		DBClusterIdentifier:         cluster.DBClusterIdentifier,
		Engine:                      cluster.Engine,
		EngineVersion:               cluster.EngineVersion,
		EngineMode:                  cluster.EngineMode,
		Status:                      DBSnapshotStatusAvailable,
		SnapshotType:                snapshotTypeManual,
		SnapshotCreateTime:          time.Now(),
		ClusterCreateTime:           cluster.ClusterCreateTime,
		AllocatedStorage:            cluster.AllocatedStorage,
		Port:                        cluster.Port,
		AvailabilityZones:           slices.Clone(cluster.AvailabilityZones),
		MasterUsername:              cluster.MasterUsername,
		StorageEncrypted:            cluster.StorageEncrypted,
		Tags:                        tags,
	}

	return nil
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
