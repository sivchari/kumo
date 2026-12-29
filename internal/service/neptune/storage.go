package neptune

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/sivchari/kumo/internal/service/rdsapi"
	"github.com/sivchari/kumo/internal/storage"
)

const (
	defaultRegion      = "us-east-1"
	defaultEngine      = "neptune"
	defaultEngineVer   = "1.3.0.0"
	defaultNeptunePort = 8182
	// legacyARNService is the service earlier versions named in ARNs.
	legacyARNService = "neptune"
)

// Storage defines the Neptune storage interface.
type Storage interface {
	CreateDBCluster(ctx context.Context, input *CreateDBClusterInput) (*DBCluster, error)
	DeleteDBCluster(ctx context.Context, identifier string, skipFinalSnapshot bool, opts ...rdsapi.DeleteOption) (*DBCluster, error)
	DescribeDBClusters(ctx context.Context, identifier string) ([]DBCluster, error)
	CreateDBInstance(ctx context.Context, input *CreateDBInstanceInput) (*DBInstance, error)
	DeleteDBInstance(ctx context.Context, identifier string, skipFinalSnapshot bool, opts ...rdsapi.DeleteOption) (*DBInstance, error)
	DescribeDBInstances(ctx context.Context, identifier string) ([]DBInstance, error)
	ModifyDBCluster(ctx context.Context, input *ModifyDBClusterInput) (*DBCluster, error)
	ModifyDBInstance(ctx context.Context, input *ModifyDBInstanceInput) (*DBInstance, error)
	rdsapi.ClusterSnapshotStore
	rdsapi.TagStore
}

// Option is a configuration option for MemoryStorage.
type Option func(*MemoryStorage)

// WithDataDir enables persistent storage in the specified directory.
func WithDataDir(dir string) Option {
	return func(s *MemoryStorage) {
		s.dataDir = dir
	}
}

// Compile-time interface checks.
var (
	_ json.Marshaler   = (*MemoryStorage)(nil)
	_ json.Unmarshaler = (*MemoryStorage)(nil)
)

// MemoryStorage implements Storage with in-memory data.
type MemoryStorage struct {
	mu               sync.RWMutex            `json:"-"`
	Clusters         map[string]*DBCluster   `json:"clusters"`
	Instances        map[string]*DBInstance  `json:"instances"`
	ClusterSnapshots rdsapi.ClusterSnapshots `json:"clusterSnapshots"`
	namespace        *rdsapi.Namespace
	dataDir          string
}

// NewMemoryStorage creates a new MemoryStorage.
func NewMemoryStorage(opts ...Option) *MemoryStorage {
	s := &MemoryStorage{
		Clusters:         make(map[string]*DBCluster),
		Instances:        make(map[string]*DBInstance),
		ClusterSnapshots: make(rdsapi.ClusterSnapshots),
	}
	for _, o := range opts {
		o(s)
	}

	if s.dataDir != "" {
		_ = storage.Load(s.dataDir, "neptune", s)
	}

	return s
}

// MarshalJSON serializes the storage state to JSON.
func (m *MemoryStorage) MarshalJSON() ([]byte, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	type Alias MemoryStorage

	data, err := json.Marshal(&struct{ *Alias }{Alias: (*Alias)(m)})
	if err != nil {
		return nil, fmt.Errorf("failed to marshal: %w", err)
	}

	return data, nil
}

// UnmarshalJSON restores the storage state from JSON.
func (m *MemoryStorage) UnmarshalJSON(data []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	type Alias MemoryStorage

	aux := &struct{ *Alias }{Alias: (*Alias)(m)}

	if err := json.Unmarshal(data, aux); err != nil {
		return fmt.Errorf("failed to unmarshal: %w", err)
	}

	if m.Clusters == nil {
		m.Clusters = make(map[string]*DBCluster)
	}

	if m.Instances == nil {
		m.Instances = make(map[string]*DBInstance)
	}

	if m.ClusterSnapshots == nil {
		m.ClusterSnapshots = make(rdsapi.ClusterSnapshots)
	}

	m.upgradeARNsLocked()
	m.upgradeWritersLocked()

	return nil
}

// upgradeWritersLocked gives a writer to the saved clusters that have members
// but none, as earlier versions left one whose writer was deleted.
func (m *MemoryStorage) upgradeWritersLocked() {
	for _, cluster := range m.Clusters {
		rdsapi.EnsureWriter(cluster.DBClusterMembers, m.promotionTierLocked)
	}
}

// upgradeARNsLocked converts the neptune ARNs of saved resources to the rds
// ARNs AWS uses, so that tag calls find them.
func (m *MemoryStorage) upgradeARNsLocked() {
	for _, cluster := range m.Clusters {
		cluster.DBClusterArn = rdsapi.UpgradeARN(cluster.DBClusterArn, legacyARNService)
	}

	for _, instance := range m.Instances {
		instance.DBInstanceArn = rdsapi.UpgradeARN(instance.DBInstanceArn, legacyARNService)
	}
}

// saveLocked persists the current state to disk while the caller holds the lock.
func (m *MemoryStorage) saveLocked() {
	if m.dataDir == "" {
		return
	}

	storage.ScheduleSave(m.dataDir, "neptune", m.MarshalJSON)
}

// Close saves the storage state to disk if persistence is enabled.
func (m *MemoryStorage) Close() error {
	if m.dataDir == "" {
		return nil
	}

	if err := storage.Save(m.dataDir, "neptune", m); err != nil {
		return fmt.Errorf("failed to save: %w", err)
	}

	return nil
}

// CreateDBCluster creates a new Neptune DB cluster.
func (m *MemoryStorage) CreateDBCluster(_ context.Context, input *CreateDBClusterInput) (*DBCluster, error) {
	releaseGroup, err := m.namespace.UseClusterParameterGroup(m, input.DBClusterParameterGroupName)
	if err != nil {
		return nil, fmt.Errorf("failed to use the cluster parameter group: %w", err)
	}

	defer releaseGroup()

	release, holder := m.namespace.Reserve(m, rdsapi.ClusterName, input.DBClusterIdentifier)
	defer release()

	m.mu.Lock()
	defer m.mu.Unlock()

	identifier := rdsapi.StoredIdentifier(m.Clusters, input.DBClusterIdentifier)
	if _, exists := m.Clusters[identifier]; exists || holder != "" {
		return nil, &Error{
			Code:    errDBClusterAlreadyExists,
			Message: fmt.Sprintf("DB cluster already exists: %s%s", identifier, rdsapi.HeldBy(holder, exists)),
		}
	}

	engine := input.Engine
	if engine == "" {
		engine = defaultEngine
	}

	engineVersion := input.EngineVersion
	if engineVersion == "" {
		engineVersion = defaultEngineVer
	}

	port := int32(defaultNeptunePort)
	if input.Port != nil {
		port = *input.Port
	}

	cluster := &DBCluster{
		DBClusterIdentifier: identifier,
		DBClusterArn:        m.dbClusterArn(identifier),
		Engine:              engine,
		EngineVersion:       engineVersion,
		Status:              DBClusterStatusAvailable,
		Endpoint:            fmt.Sprintf("%s.cluster-%s.%s.neptune.amazonaws.com", identifier, generateID(), defaultRegion),
		ReaderEndpoint:      fmt.Sprintf("%s.cluster-ro-%s.%s.neptune.amazonaws.com", identifier, generateID(), defaultRegion),
		Port:                port,
		ClusterCreateTime:   time.Now(),
		Tags:                rdsapi.MergeTags(nil, input.Tags),
		DeletionProtection:  input.DeletionProtection,
		StorageEncrypted:    input.StorageEncrypted,
	}

	cluster.Merge(&input.ClusterSettings)
	cluster.ApplyDefaults()
	cluster.EnableIAMDatabaseAuthentication = cmp.Or(cluster.EnableIAMDatabaseAuthentication, new(false))
	cluster.DbClusterResourceID = rdsapi.ResourceID(rdsapi.ClusterResourceIDPrefix, uuid.New())
	m.Clusters[identifier] = cluster

	m.saveLocked()

	return cluster.clone(), nil
}

// DeleteDBCluster deletes a Neptune DB cluster.
func (m *MemoryStorage) DeleteDBCluster(_ context.Context, identifier string, skipFinalSnapshot bool, opts ...rdsapi.DeleteOption) (*DBCluster, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	identifier = rdsapi.StoredIdentifier(m.Clusters, identifier)

	cluster, exists := m.Clusters[identifier]
	if !exists {
		return nil, &Error{
			Code:    errDBClusterNotFound,
			Message: fmt.Sprintf("DB cluster not found: %s", identifier),
		}
	}

	final := rdsapi.NewDeleteFinalSnapshot(skipFinalSnapshot, opts...)
	if err := final.Check(); err != nil {
		return nil, fmt.Errorf("failed to check the final snapshot: %w", err)
	}

	if cluster.DeletionProtection != nil && *cluster.DeletionProtection {
		return nil, &Error{
			Code:    errInvalidParameterCombination,
			Message: "Cannot delete protected Cluster, please disable deletion protection and try again.",
		}
	}

	if len(cluster.DBClusterMembers) > 0 {
		return nil, &Error{
			Code:    errInvalidDBClusterState,
			Message: "Cluster cannot be deleted, it still contains DB instances in non-deleting state.",
		}
	}

	if err := m.takeFinalSnapshotLocked(cluster, final); err != nil {
		return nil, err
	}

	cluster.Status = DBClusterStatusDeleting

	delete(m.Clusters, identifier)

	m.saveLocked()

	return cluster, nil
}

// DescribeDBClusters describes Neptune DB clusters.
func (m *MemoryStorage) DescribeDBClusters(_ context.Context, identifier string) ([]DBCluster, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	if identifier != "" {
		cluster, exists := m.Clusters[rdsapi.StoredIdentifier(m.Clusters, identifier)]
		if !exists {
			return nil, &Error{
				Code:    errDBClusterNotFound,
				Message: fmt.Sprintf("DB cluster not found: %s", identifier),
			}
		}

		return []DBCluster{*cluster.clone()}, nil
	}

	clusters := make([]DBCluster, 0, len(m.Clusters))
	for _, cluster := range m.Clusters {
		clusters = append(clusters, *cluster.clone())
	}

	return clusters, nil
}

// CreateDBInstance creates a new Neptune DB instance.
func (m *MemoryStorage) CreateDBInstance(_ context.Context, input *CreateDBInstanceInput) (*DBInstance, error) {
	releaseGroup, err := m.namespace.UseParameterGroup(m, input.DBParameterGroupName)
	if err != nil {
		return nil, fmt.Errorf("failed to use the parameter group: %w", err)
	}

	defer releaseGroup()

	release, holder := m.namespace.Reserve(m, rdsapi.InstanceName, input.DBInstanceIdentifier)
	defer release()

	m.mu.Lock()
	defer m.mu.Unlock()

	input = m.storedInstanceInputLocked(input)

	if _, exists := m.Instances[input.DBInstanceIdentifier]; exists || holder != "" {
		return nil, &Error{
			Code:    errDBInstanceAlreadyExists,
			Message: fmt.Sprintf("DB instance already exists: %s%s", input.DBInstanceIdentifier, rdsapi.HeldBy(holder, exists)),
		}
	}

	engine := input.Engine
	if engine == "" {
		engine = defaultEngine
	}

	instance := &DBInstance{
		DBInstanceIdentifier: input.DBInstanceIdentifier,
		DBInstanceArn:        m.dbInstanceArn(input.DBInstanceIdentifier),
		DBInstanceClass:      input.DBInstanceClass,
		Engine:               engine,
		EngineVersion:        m.instanceEngineVersionLocked(input),
		DBInstanceStatus:     DBInstanceStatusAvailable,
		DBClusterIdentifier:  input.DBClusterIdentifier,
		InstanceCreateTime:   time.Now(),
		Tags:                 rdsapi.MergeTags(nil, input.Tags),
		Endpoint: &Endpoint{
			Address: fmt.Sprintf("%s.%s.%s.neptune.amazonaws.com", input.DBInstanceIdentifier, generateID(), defaultRegion),
			Port:    m.instancePortLocked(input.DBClusterIdentifier),
		},
	}

	instance.Merge(&input.InstanceSettings)
	m.Instances[input.DBInstanceIdentifier] = instance

	if cluster, exists := m.Clusters[input.DBClusterIdentifier]; exists {
		cluster.DBClusterMembers = rdsapi.AddMember(cluster.DBClusterMembers, input.DBInstanceIdentifier)
	}

	m.saveLocked()

	return instance.clone(), nil
}

// instanceEngineVersionLocked returns the engine version of a new instance: the
// one asked for, or else that of its cluster.
func (m *MemoryStorage) instanceEngineVersionLocked(input *CreateDBInstanceInput) string {
	if input.EngineVersion != "" {
		return input.EngineVersion
	}

	if cluster, exists := m.Clusters[input.DBClusterIdentifier]; exists {
		return cluster.EngineVersion
	}

	return defaultEngineVer
}

// ModifyDBCluster modifies a Neptune DB cluster, applying the changes at once.
func (m *MemoryStorage) ModifyDBCluster(_ context.Context, input *ModifyDBClusterInput) (*DBCluster, error) {
	releaseGroup, err := m.namespace.UseClusterParameterGroup(m, input.DBClusterParameterGroupName)
	if err != nil {
		return nil, fmt.Errorf("failed to use the cluster parameter group: %w", err)
	}

	defer releaseGroup()

	release, holder := m.namespace.ReserveRename(m, rdsapi.ClusterName, input.DBClusterIdentifier, input.NewDBClusterIdentifier)
	defer release()

	m.mu.Lock()
	defer m.mu.Unlock()

	current := rdsapi.StoredIdentifier(m.Clusters, input.DBClusterIdentifier)

	cluster, exists := m.Clusters[current]
	if !exists {
		return nil, &Error{
			Code:    errDBClusterNotFound,
			Message: fmt.Sprintf("DB cluster not found: %s", input.DBClusterIdentifier),
		}
	}

	id, taken := rdsapi.RenamedIdentifier(m.Clusters, current, input.NewDBClusterIdentifier)
	if taken || holder != "" {
		return nil, &Error{
			Code:    errDBClusterAlreadyExists,
			Message: fmt.Sprintf("DB cluster already exists: %s%s", id, rdsapi.HeldBy(holder, taken)),
		}
	}

	if input.EngineVersion != "" {
		m.upgradeClusterLocked(cluster, input.EngineVersion)
	}

	if input.Port != nil {
		m.setClusterPortLocked(cluster, *input.Port)
	}

	if input.DeletionProtection != nil {
		cluster.DeletionProtection = input.DeletionProtection
	}

	cluster.Merge(&input.ClusterSettings)
	cluster.EnableCloudwatchLogsExports = input.CloudwatchLogsExportConfiguration.Apply(cluster.EnableCloudwatchLogsExports)

	if id != current {
		m.renameClusterLocked(cluster, id)
	}

	m.saveLocked()

	return cluster.clone(), nil
}

// renameClusterLocked moves cluster to the identifier id, which no cluster has,
// along with its ARN, its endpoints and what its instances say they belong to.
func (m *MemoryStorage) renameClusterLocked(cluster *DBCluster, id string) {
	old := cluster.DBClusterIdentifier
	delete(m.Clusters, old)
	m.Clusters[id] = cluster

	cluster.DBClusterIdentifier = id
	cluster.DBClusterArn = m.dbClusterArn(id)
	cluster.Endpoint = rdsapi.RenameHost(cluster.Endpoint, old, id)
	cluster.ReaderEndpoint = rdsapi.RenameHost(cluster.ReaderEndpoint, old, id)

	for _, member := range cluster.DBClusterMembers {
		if instance, exists := m.Instances[member.DBInstanceIdentifier]; exists {
			instance.DBClusterIdentifier = id
		}
	}
}

// renameInstanceLocked moves instance to the identifier id, which no instance
// has, along with its ARN, its endpoint and its membership of a cluster.
func (m *MemoryStorage) renameInstanceLocked(instance *DBInstance, id string) {
	old := instance.DBInstanceIdentifier
	delete(m.Instances, old)
	m.Instances[id] = instance

	instance.DBInstanceIdentifier = id
	instance.DBInstanceArn = m.dbInstanceArn(id)

	if instance.Endpoint != nil {
		instance.Endpoint.Address = rdsapi.RenameHost(instance.Endpoint.Address, old, id)
	}

	if cluster, exists := m.Clusters[instance.DBClusterIdentifier]; exists {
		rdsapi.RenameMember(cluster.DBClusterMembers, old, id)
	}
}

// promotionTierLocked returns the promotion tier given to the instance
// identifier names, or nil.
func (m *MemoryStorage) promotionTierLocked(identifier string) *int32 {
	if instance, exists := m.Instances[identifier]; exists {
		return instance.PromotionTier
	}

	return nil
}

// instancePortLocked returns the port a new instance of the cluster identifier
// names listens on: that of the cluster, which its instances share.
func (m *MemoryStorage) instancePortLocked(identifier string) int32 {
	if cluster, exists := m.Clusters[identifier]; exists {
		return cluster.Port
	}

	return defaultNeptunePort
}

// setClusterPortLocked sets the port of cluster and of its instances.
func (m *MemoryStorage) setClusterPortLocked(cluster *DBCluster, port int32) {
	cluster.Port = port

	for _, member := range cluster.DBClusterMembers {
		if instance, exists := m.Instances[member.DBInstanceIdentifier]; exists && instance.Endpoint != nil {
			instance.Endpoint.Port = port
		}
	}
}

// upgradeClusterLocked sets the engine version of cluster and, as AWS upgrades
// them with it, of its instances.
func (m *MemoryStorage) upgradeClusterLocked(cluster *DBCluster, engineVersion string) {
	if engineVersion != cluster.EngineVersion {
		cluster.ForgetDefaultParameterGroup()
	}

	cluster.EngineVersion = engineVersion

	for _, member := range cluster.DBClusterMembers {
		if instance, exists := m.Instances[member.DBInstanceIdentifier]; exists {
			if engineVersion != instance.EngineVersion {
				instance.ForgetDefaultParameterGroup()
			}

			instance.EngineVersion = engineVersion
		}
	}
}

// ModifyDBInstance modifies a Neptune DB instance, applying the changes at once.
func (m *MemoryStorage) ModifyDBInstance(_ context.Context, input *ModifyDBInstanceInput) (*DBInstance, error) {
	releaseGroup, err := m.namespace.UseParameterGroup(m, input.DBParameterGroupName)
	if err != nil {
		return nil, fmt.Errorf("failed to use the parameter group: %w", err)
	}

	defer releaseGroup()

	release, holder := m.namespace.ReserveRename(m, rdsapi.InstanceName, input.DBInstanceIdentifier, input.NewDBInstanceIdentifier)
	defer release()

	m.mu.Lock()
	defer m.mu.Unlock()

	current := rdsapi.StoredIdentifier(m.Instances, input.DBInstanceIdentifier)

	instance, exists := m.Instances[current]
	if !exists {
		return nil, &Error{
			Code:    errDBInstanceNotFound,
			Message: fmt.Sprintf("DB instance not found: %s", input.DBInstanceIdentifier),
		}
	}

	id, taken := rdsapi.RenamedIdentifier(m.Instances, current, input.NewDBInstanceIdentifier)
	if taken || holder != "" {
		return nil, &Error{
			Code:    errDBInstanceAlreadyExists,
			Message: fmt.Sprintf("DB instance already exists: %s%s", id, rdsapi.HeldBy(holder, taken)),
		}
	}

	if input.DBInstanceClass != "" {
		instance.DBInstanceClass = input.DBInstanceClass
	}

	instance.Merge(&input.InstanceSettings)

	if id != current {
		m.renameInstanceLocked(instance, id)
	}

	m.saveLocked()

	return instance.clone(), nil
}

// DeleteDBInstance deletes a Neptune DB instance.
func (m *MemoryStorage) DeleteDBInstance(_ context.Context, identifier string, _ bool, opts ...rdsapi.DeleteOption) (*DBInstance, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	identifier = rdsapi.StoredIdentifier(m.Instances, identifier)

	instance, exists := m.Instances[identifier]
	if !exists {
		return nil, &Error{
			Code:    errDBInstanceNotFound,
			Message: fmt.Sprintf("DB instance not found: %s", identifier),
		}
	}

	// A Neptune instance is a member of a DB cluster, which holds the data.
	if err := rdsapi.NewFinalSnapshot(opts...).CheckClusterInstance(); err != nil {
		return nil, fmt.Errorf("failed to check the final snapshot: %w", err)
	}

	instance.DBInstanceStatus = DBInstanceStatusDeleting

	if cluster, exists := m.Clusters[instance.DBClusterIdentifier]; exists {
		cluster.DBClusterMembers = rdsapi.RemoveMember(cluster.DBClusterMembers, identifier, m.promotionTierLocked)
	}

	delete(m.Instances, identifier)

	m.saveLocked()

	return instance, nil
}

// DescribeDBInstances describes Neptune DB instances.
func (m *MemoryStorage) DescribeDBInstances(_ context.Context, identifier string) ([]DBInstance, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	if identifier != "" {
		instance, exists := m.Instances[rdsapi.StoredIdentifier(m.Instances, identifier)]
		if !exists {
			return nil, &Error{
				Code:    errDBInstanceNotFound,
				Message: fmt.Sprintf("DB instance not found: %s", identifier),
			}
		}

		return []DBInstance{*instance.clone()}, nil
	}

	instances := make([]DBInstance, 0, len(m.Instances))
	for _, instance := range m.Instances {
		instances = append(instances, *instance.clone())
	}

	return instances, nil
}

// Helper functions.

// clone returns a copy of c sharing nothing that storage writes to later, so it
// can be read without the lock. The settings are only ever replaced whole.
func (c *DBCluster) clone() *DBCluster {
	cluster := *c
	cluster.DBClusterMembers = slices.Clone(c.DBClusterMembers)
	cluster.Tags = slices.Clone(c.Tags)

	return &cluster
}

// clone returns a copy of i for the same use as that of a DB cluster.
func (i *DBInstance) clone() *DBInstance {
	instance := *i
	instance.Tags = slices.Clone(i.Tags)

	if i.Endpoint != nil {
		endpoint := *i.Endpoint
		instance.Endpoint = &endpoint
	}

	return &instance
}

func (m *MemoryStorage) dbClusterArn(identifier string) string {
	return rdsapi.ARN(defaultRegion, rdsapi.ARNTypeCluster, identifier)
}

func (m *MemoryStorage) dbInstanceArn(identifier string) string {
	return rdsapi.ARN(defaultRegion, rdsapi.ARNTypeInstance, identifier)
}

func generateID() string {
	return uuid.New().String()[:8]
}
