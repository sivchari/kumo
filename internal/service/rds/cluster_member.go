package rds

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/sivchari/kumo/internal/service/rdsapi"
)

// DeleteDBClusterAndInstances deletes a DB cluster along with its DB instances,
// which only Aurora allows; an empty cluster of any engine is deleted as by
// DeleteDBCluster. It takes the final snapshot rdsapi.WithFinalSnapshot names,
// unless rdsapi.WithSkipFinalSnapshot says to skip it.
func (m *MemoryStorage) DeleteDBClusterAndInstances(_ context.Context, identifier string, opts ...rdsapi.DeleteOption) (*DBCluster, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	final := rdsapi.NewFinalSnapshot(opts...)

	cluster, err := m.deletableClusterLocked(identifier, final)
	if err != nil {
		return nil, err
	}

	if len(cluster.DBClusterMembers) > 0 && !strings.HasPrefix(cluster.Engine, auroraEnginePrefix) {
		return nil, &Error{
			Code:    errInvalidParameterCombination,
			Message: "DeleteDBInstances is only valid for Aurora DB clusters.",
		}
	}

	if err := m.takeFinalClusterSnapshotLocked(cluster, final); err != nil {
		return nil, err
	}

	// The response reads the instances, so they go after it is made.
	deleted := m.removeClusterLocked(cluster)
	for _, member := range deleted.DBClusterMembers {
		delete(m.Instances, member.DBInstanceIdentifier)
	}

	return deleted, nil
}

// deletableClusterLocked returns the DB cluster identifier names if final is a
// valid request about its final snapshot and it is not protected from deletion.
// The caller must hold m.mu.
func (m *MemoryStorage) deletableClusterLocked(identifier string, final *rdsapi.FinalSnapshot) (*DBCluster, error) {
	identifier = rdsapi.StoredIdentifier(m.Clusters, identifier)

	cluster, exists := m.Clusters[identifier]
	if !exists {
		return nil, clusterNotFoundError(identifier)
	}

	if err := final.Check(); err != nil {
		return nil, fmt.Errorf("failed to check the final snapshot: %w", err)
	}

	if cluster.DeletionProtection {
		return nil, &Error{
			Code:    errInvalidParameterCombination,
			Message: "Cannot delete protected Cluster, please disable deletion protection and try again.",
		}
	}

	// A stopped cluster that has no instances can be deleted.
	if len(cluster.DBClusterMembers) > 0 {
		if err := m.checkClusterNotStoppedLocked(identifier); err != nil {
			return nil, err
		}
	}

	return cluster, nil
}

// removeClusterLocked deletes cluster and returns what it was. The caller must
// hold m.mu.
func (m *MemoryStorage) removeClusterLocked(cluster *DBCluster) *DBCluster {
	cluster.Status = DBClusterStatusDeleting

	delete(m.Clusters, cluster.DBClusterIdentifier)

	m.saveLocked()

	return m.clusterViewLocked(cluster)
}

// joinClusterLocked adds instance to cluster, giving it the promotion tier AWS
// defaults to if it has none. The caller must hold m.mu.
func joinClusterLocked(cluster *DBCluster, instance *DBInstance) {
	cluster.DBClusterMembers = rdsapi.AddMember(cluster.DBClusterMembers, instance.DBInstanceIdentifier)
	instance.PromotionTier = cmp.Or(instance.PromotionTier, new(int32(1)))
}

// leaveClusterLocked removes instance from the members of its cluster, if it has
// one. The caller must hold m.mu.
func (m *MemoryStorage) leaveClusterLocked(instance *DBInstance) {
	cluster, exists := m.Clusters[instance.DBClusterIdentifier]
	if !exists {
		return
	}

	cluster.DBClusterMembers = rdsapi.RemoveMember(cluster.DBClusterMembers, instance.DBInstanceIdentifier, m.promotionTierLocked)
}

func (m *MemoryStorage) promotionTierLocked(identifier string) *int32 {
	if instance, exists := m.Instances[identifier]; exists {
		return instance.PromotionTier
	}

	return nil
}

// inheritClusterSettingsLocked sets on view what an instance takes from its
// cluster, which AWS does not let it set for itself. The caller must hold m.mu.
func (m *MemoryStorage) inheritClusterSettingsLocked(view *DBInstance) {
	cluster, exists := m.Clusters[view.DBClusterIdentifier]
	if !exists {
		return
	}

	view.EngineVersion = cmp.Or(cluster.EngineVersion, view.EngineVersion)
	view.MasterUsername = cmp.Or(cluster.MasterUsername, view.MasterUsername)
	view.DBName = cmp.Or(cluster.DatabaseName, view.DBName)
	view.DBSubnetGroupName = cmp.Or(cluster.DBSubnetGroupName, view.DBSubnetGroupName)
	view.StorageEncrypted = cluster.StorageEncrypted
	view.KmsKeyID = cmp.Or(cluster.KmsKeyID, view.KmsKeyID)
	view.EnableIAMDatabaseAuthentication = cmp.Or(cluster.EnableIAMDatabaseAuthentication, view.EnableIAMDatabaseAuthentication)
	view.PreferredBackupWindow = *cmp.Or(cluster.PreferredBackupWindow, &view.PreferredBackupWindow)
	view.BackupRetentionPeriod = *cmp.Or(cluster.BackupRetentionPeriod, &view.BackupRetentionPeriod)

	if isAurora(cluster.Engine) {
		view.StorageType = *cmp.Or(cluster.StorageType, new(storageTypeAurora))
	}

	if len(cluster.VpcSecurityGroups) > 0 {
		view.VpcSecurityGroups = slices.Clone(cluster.VpcSecurityGroups)
	}

	if view.Endpoint != nil {
		view.Endpoint = &Endpoint{Address: view.Endpoint.Address, Port: cluster.Port}
	}
}

// clusterViewLocked returns a copy of cluster with the promotion tiers of its
// members, so callers never see the stored cluster. The caller must hold m.mu.
func (m *MemoryStorage) clusterViewLocked(cluster *DBCluster) *DBCluster {
	view := cloneCluster(cluster)

	for i := range view.DBClusterMembers {
		view.DBClusterMembers[i].PromotionTier = m.promotionTierLocked(view.DBClusterMembers[i].DBInstanceIdentifier)
	}

	return view
}

// upgradeSavedLocked fills in what data saved by earlier versions does not have.
// The caller must hold m.mu.
func (m *MemoryStorage) upgradeSavedLocked() {
	for _, instance := range m.Instances {
		// Derived from the ARN, since loading does not save: it has to read
		// the same after another restart.
		derived := uuid.NewSHA1(uuid.NameSpaceURL, []byte(instance.DBInstanceArn))
		instance.DbiResourceID = cmp.Or(instance.DbiResourceID, dbiResourceID(derived))
		instance.AutoMinorVersionUpgrade = cmp.Or(instance.AutoMinorVersionUpgrade, new(true))
		instance.applyDefaults(instance.Engine)
	}

	for _, cluster := range m.Clusters {
		cluster.EngineMode = cmp.Or(cluster.EngineMode, engineModeProvisioned)
		cluster.DbClusterResourceID = clusterResourceID(cluster)
		cluster.applyDefaults(cluster.Engine)
	}
}

func dbiResourceID(id uuid.UUID) string {
	return rdsapi.ResourceID("db-", id)
}

func clusterNotFoundError(identifier string) error {
	return &Error{
		Code:    errDBClusterNotFound,
		Message: fmt.Sprintf("DB cluster not found: %s", identifier),
	}
}
