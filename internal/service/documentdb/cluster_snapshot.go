package documentdb

import (
	"context"
	"fmt"
	"net/http"

	"github.com/sivchari/kumo/internal/service/rdsapi"
)

// DescribeDBClusterSnapshots handles the DescribeDBClusterSnapshots action.
func (s *Service) DescribeDBClusterSnapshots(w http.ResponseWriter, r *http.Request) {
	s.clusterSnapshotCall(w, r, rdsapi.DescribeClusterSnapshots)
}

// DeleteDBClusterSnapshot handles the DeleteDBClusterSnapshot action.
func (s *Service) DeleteDBClusterSnapshot(w http.ResponseWriter, r *http.Request) {
	s.clusterSnapshotCall(w, r, rdsapi.DeleteClusterSnapshot)
}

func (s *Service) clusterSnapshotCall(w http.ResponseWriter, r *http.Request, call rdsapi.ClusterSnapshotCall) {
	response, err := call(r, s.storage, docdbXMLNS)
	if err != nil {
		handleError(w, err)

		return
	}

	writeXMLResponse(w, response)
}

// DescribeDBClusterSnapshots returns the DB cluster snapshot identifier names,
// or every one in the order of their identifiers if it is empty.
func (m *MemoryStorage) DescribeDBClusterSnapshots(_ context.Context, identifier string) ([]rdsapi.ClusterSnapshot, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	snapshots, err := m.ClusterSnapshots.Describe(identifier)
	if err != nil {
		return nil, fmt.Errorf("failed to describe DB cluster snapshots: %w", err)
	}

	return snapshots, nil
}

// DeleteDBClusterSnapshot deletes a DB cluster snapshot.
func (m *MemoryStorage) DeleteDBClusterSnapshot(_ context.Context, identifier string) (*rdsapi.ClusterSnapshot, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	snapshot, err := m.ClusterSnapshots.Delete(identifier)
	if err != nil {
		return nil, fmt.Errorf("failed to delete the DB cluster snapshot: %w", err)
	}

	m.saveLocked()

	return snapshot, nil
}

// takeFinalSnapshotLocked stores the final snapshot of cluster, if final names
// one. The caller must hold m.mu.
func (m *MemoryStorage) takeFinalSnapshotLocked(cluster *DBCluster, final *rdsapi.FinalSnapshot) error {
	if final.Identifier == "" {
		return nil
	}

	var tags []Tag
	if cluster.CopyTagsToSnapshot != nil && *cluster.CopyTagsToSnapshot {
		tags = cluster.Tags
	}

	if err := m.ClusterSnapshots.Add(m.region, &rdsapi.ClusterSnapshot{
		DBClusterSnapshotIdentifier: final.Identifier,
		DBClusterIdentifier:         cluster.DBClusterIdentifier,
		Engine:                      cluster.Engine,
		EngineVersion:               cluster.EngineVersion,
		ClusterCreateTime:           cluster.ClusterCreateTime,
		Port:                        cluster.Port,
		AvailabilityZones:           cluster.AvailabilityZones,
		MasterUsername:              cluster.MasterUsername,
		StorageEncrypted:            cluster.StorageEncrypted,
		Tags:                        tags,
	}); err != nil {
		return fmt.Errorf("failed to take the final snapshot: %w", err)
	}

	return nil
}
