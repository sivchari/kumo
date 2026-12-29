package rds

import (
	"context"
	"fmt"
	"net/http"

	"github.com/google/uuid"

	"github.com/sivchari/kumo/internal/service/rdsapi"
)

// StartDBCluster handles the StartDBCluster action.
func (s *Service) StartDBCluster(w http.ResponseWriter, r *http.Request) {
	cluster, ok := clusterCall(w, r, s.storage.StartDBCluster)
	if !ok {
		return
	}

	rdsapi.WriteXML(w, XMLStartDBClusterResponse{
		Xmlns:     rdsXMLNS,
		DBCluster: convertToXMLDBCluster(cluster),
		RequestID: uuid.New().String(),
	})
}

// StopDBCluster handles the StopDBCluster action.
func (s *Service) StopDBCluster(w http.ResponseWriter, r *http.Request) {
	cluster, ok := clusterCall(w, r, s.storage.StopDBCluster)
	if !ok {
		return
	}

	rdsapi.WriteXML(w, XMLStopDBClusterResponse{
		Xmlns:     rdsXMLNS,
		DBCluster: convertToXMLDBCluster(cluster),
		RequestID: uuid.New().String(),
	})
}

// clusterCall runs call on the DB cluster r names. It writes the error and
// reports false if the call fails.
func clusterCall(w http.ResponseWriter, r *http.Request, call func(context.Context, string) (*DBCluster, error)) (*DBCluster, bool) {
	var req struct{ DBClusterIdentifier string }
	if err := readQueryRequest(r, &req); err != nil {
		rdsapi.WriteError(w, errInvalidParameterValue, "Failed to parse request body", http.StatusBadRequest)

		return nil, false
	}

	if req.DBClusterIdentifier == "" {
		rdsapi.WriteMissingParameter(w, "DBClusterIdentifier")

		return nil, false
	}

	cluster, err := call(r.Context(), req.DBClusterIdentifier)
	if err != nil {
		handleError(w, err)

		return nil, false
	}

	return cluster, true
}

// RebootDBInstance handles the RebootDBInstance action.
func (s *Service) RebootDBInstance(w http.ResponseWriter, r *http.Request) {
	var req RebootDBInstanceInput
	if err := readQueryRequest(r, &req); err != nil {
		rdsapi.WriteError(w, errInvalidParameterValue, "Failed to parse request body", http.StatusBadRequest)

		return
	}

	if req.DBInstanceIdentifier == "" {
		rdsapi.WriteMissingParameter(w, "DBInstanceIdentifier")

		return
	}

	instance, err := s.storage.RebootDBInstance(r.Context(), &req)
	if err != nil {
		handleError(w, err)

		return
	}

	rdsapi.WriteXML(w, XMLRebootDBInstanceResponse{
		Xmlns:      rdsXMLNS,
		DBInstance: convertToXMLDBInstance(instance),
		RequestID:  uuid.New().String(),
	})
}

// CreateDBClusterSnapshot handles the CreateDBClusterSnapshot action.
func (s *Service) CreateDBClusterSnapshot(w http.ResponseWriter, r *http.Request) {
	response, err := rdsapi.CreateClusterSnapshot(r, s.storage, rdsXMLNS)
	if err != nil {
		handleError(w, err)

		return
	}

	rdsapi.WriteXML(w, response)
}

// StartDBCluster starts a stopped Aurora DB cluster and its instances.
func (m *MemoryStorage) StartDBCluster(_ context.Context, identifier string) (*DBCluster, error) {
	return m.switchCluster(identifier, DBClusterStatusStopped, DBClusterStatusAvailable, DBInstanceStatusAvailable)
}

// StopDBCluster stops an available Aurora DB cluster and its instances.
func (m *MemoryStorage) StopDBCluster(_ context.Context, identifier string) (*DBCluster, error) {
	return m.switchCluster(identifier, DBClusterStatusAvailable, DBClusterStatusStopped, DBInstanceStatusStopped)
}

// switchCluster moves the Aurora DB cluster identifier names from the status
// from to the status to, and gives its instances instanceStatus.
func (m *MemoryStorage) switchCluster(identifier, from, to, instanceStatus string) (*DBCluster, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	identifier = rdsapi.StoredIdentifier(m.Clusters, identifier)

	cluster, exists := m.Clusters[identifier]
	if !exists {
		return nil, clusterNotFoundError(identifier)
	}

	if !isAurora(cluster.Engine) {
		return nil, &Error{
			Code:    errInvalidDBClusterState,
			Message: cluster.Engine + " DB clusters are not eligible for stopping and starting.",
		}
	}

	if cluster.Status != from {
		return nil, clusterStateError(cluster, from)
	}

	cluster.Status = to

	for _, member := range cluster.DBClusterMembers {
		if instance, exists := m.Instances[member.DBInstanceIdentifier]; exists {
			instance.DBInstanceStatus = instanceStatus
		}
	}

	m.saveLocked()

	return m.clusterViewLocked(cluster), nil
}

// RebootDBInstance reboots an available DB instance, which is available again at
// once.
func (m *MemoryStorage) RebootDBInstance(_ context.Context, input *RebootDBInstanceInput) (*DBInstance, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	identifier := rdsapi.StoredIdentifier(m.Instances, input.DBInstanceIdentifier)

	instance, exists := m.Instances[identifier]
	if !exists {
		return nil, &Error{
			Code:    errDBInstanceNotFound,
			Message: fmt.Sprintf("DB instance not found: %s", identifier),
		}
	}

	if instance.DBInstanceStatus != DBInstanceStatusAvailable {
		return nil, &Error{
			Code:    errInvalidDBInstanceState,
			Message: fmt.Sprintf("DB instance is not in available state: %s", identifier),
		}
	}

	if input.ForceFailover && !instance.MultiAZ {
		return nil, &Error{
			Code:    errInvalidParameterCombination,
			Message: "ForceFailover cannot be specified since the instance is not configured for Multi-AZ.",
		}
	}

	return m.instanceViewLocked(instance), nil
}

// CreateDBClusterSnapshot takes a manual snapshot of an available DB cluster.
func (m *MemoryStorage) CreateDBClusterSnapshot(_ context.Context, input *rdsapi.CreateClusterSnapshotInput) (*DBClusterSnapshot, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	identifier := rdsapi.StoredIdentifier(m.Clusters, input.DBClusterIdentifier)

	cluster, exists := m.Clusters[identifier]
	if !exists {
		return nil, clusterNotFoundError(identifier)
	}

	if cluster.Status != DBClusterStatusAvailable {
		return nil, clusterStateError(cluster, DBClusterStatusAvailable)
	}

	tags := rdsapi.MergeTags(nil, input.Tags)
	if len(tags) == 0 && cluster.CopyTagsToSnapshot {
		tags = cluster.Tags
	}

	snapshot, err := m.addClusterSnapshotLocked(cluster, input.DBClusterSnapshotIdentifier, tags)
	if err != nil {
		return nil, err
	}

	m.saveLocked()

	return snapshot, nil
}

// checkClusterNotStoppedLocked returns an error if the DB cluster identifier
// names is stopped: AWS changes neither such a cluster nor its instances, and
// adds and removes none. The caller must hold m.mu.
func (m *MemoryStorage) checkClusterNotStoppedLocked(identifier string) error {
	cluster, exists := m.Clusters[rdsapi.StoredIdentifier(m.Clusters, identifier)]
	if !exists || cluster.Status != DBClusterStatusStopped {
		return nil
	}

	return clusterStateError(cluster, DBClusterStatusAvailable)
}

func clusterStateError(cluster *DBCluster, want string) error {
	return &Error{
		Code: errInvalidDBClusterState,
		Message: fmt.Sprintf("DbCluster %s is in %s state but expected it to be one of %s.",
			cluster.DBClusterIdentifier, cluster.Status, want),
	}
}

// checkStandalone returns an error if instance is in a DB cluster, which alone
// stops and starts its instances.
func checkStandalone(instance *DBInstance) error {
	if instance.DBClusterIdentifier == "" {
		return nil
	}

	return &Error{
		Code:    errInvalidParameterCombination,
		Message: instance.Engine + " DB instances are not eligible for stopping and starting.",
	}
}
