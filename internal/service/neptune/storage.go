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
	DeleteDBCluster(ctx context.Context, identifier string, skipFinalSnapshot bool) (*DBCluster, error)
	DescribeDBClusters(ctx context.Context, identifier string) ([]DBCluster, error)
	CreateDBInstance(ctx context.Context, input *CreateDBInstanceInput) (*DBInstance, error)
	DeleteDBInstance(ctx context.Context, identifier string, skipFinalSnapshot bool) (*DBInstance, error)
	DescribeDBInstances(ctx context.Context, identifier string) ([]DBInstance, error)
	ModifyDBCluster(ctx context.Context, input *ModifyDBClusterInput) (*DBCluster, error)
	ModifyDBInstance(ctx context.Context, input *ModifyDBInstanceInput) (*DBInstance, error)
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
	mu        sync.RWMutex           `json:"-"`
	Clusters  map[string]*DBCluster  `json:"clusters"`
	Instances map[string]*DBInstance `json:"instances"`
	dataDir   string
}

// NewMemoryStorage creates a new MemoryStorage.
func NewMemoryStorage(opts ...Option) *MemoryStorage {
	s := &MemoryStorage{
		Clusters:  make(map[string]*DBCluster),
		Instances: make(map[string]*DBInstance),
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

	m.upgradeARNsLocked()

	return nil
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
	m.mu.Lock()
	defer m.mu.Unlock()

	if _, exists := m.Clusters[input.DBClusterIdentifier]; exists {
		return nil, &Error{
			Code:    errDBClusterAlreadyExists,
			Message: fmt.Sprintf("DB cluster already exists: %s", input.DBClusterIdentifier),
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
		DBClusterIdentifier: input.DBClusterIdentifier,
		DBClusterArn:        m.dbClusterArn(input.DBClusterIdentifier),
		Engine:              engine,
		EngineVersion:       engineVersion,
		Status:              DBClusterStatusAvailable,
		Endpoint:            fmt.Sprintf("%s.cluster-%s.%s.neptune.amazonaws.com", input.DBClusterIdentifier, generateID(), defaultRegion),
		ReaderEndpoint:      fmt.Sprintf("%s.cluster-ro-%s.%s.neptune.amazonaws.com", input.DBClusterIdentifier, generateID(), defaultRegion),
		Port:                port,
		ClusterCreateTime:   time.Now(),
		Tags:                rdsapi.MergeTags(nil, input.Tags),
		DeletionProtection:  input.DeletionProtection,
		StorageEncrypted:    input.StorageEncrypted,
	}

	cluster.Merge(&input.ClusterSettings)
	m.Clusters[input.DBClusterIdentifier] = cluster

	m.saveLocked()

	return cluster.clone(), nil
}

// DeleteDBCluster deletes a Neptune DB cluster.
func (m *MemoryStorage) DeleteDBCluster(_ context.Context, identifier string, _ bool) (*DBCluster, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	cluster, exists := m.Clusters[identifier]
	if !exists {
		return nil, &Error{
			Code:    errDBClusterNotFound,
			Message: fmt.Sprintf("DB cluster not found: %s", identifier),
		}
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
		cluster, exists := m.Clusters[identifier]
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
	m.mu.Lock()
	defer m.mu.Unlock()

	if _, exists := m.Instances[input.DBInstanceIdentifier]; exists {
		return nil, &Error{
			Code:    errDBInstanceAlreadyExists,
			Message: fmt.Sprintf("DB instance already exists: %s", input.DBInstanceIdentifier),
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

	// Add instance to cluster's DBClusterMembers if associated with a cluster.
	if input.DBClusterIdentifier != "" {
		if cluster, exists := m.Clusters[input.DBClusterIdentifier]; exists {
			isWriter := len(cluster.DBClusterMembers) == 0
			cluster.DBClusterMembers = append(cluster.DBClusterMembers, DBClusterMember{
				DBInstanceIdentifier:          input.DBInstanceIdentifier,
				IsClusterWriter:               isWriter,
				DBClusterParameterGroupStatus: rdsapi.StatusInSync,
			})
		}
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
	m.mu.Lock()
	defer m.mu.Unlock()

	cluster, exists := m.Clusters[input.DBClusterIdentifier]
	if !exists {
		return nil, &Error{
			Code:    errDBClusterNotFound,
			Message: fmt.Sprintf("DB cluster not found: %s", input.DBClusterIdentifier),
		}
	}

	id := cmp.Or(input.NewDBClusterIdentifier, input.DBClusterIdentifier)
	if _, taken := m.Clusters[id]; taken && id != input.DBClusterIdentifier {
		return nil, &Error{
			Code:    errDBClusterAlreadyExists,
			Message: fmt.Sprintf("DB cluster already exists: %s", id),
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

	if id != input.DBClusterIdentifier {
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
		for i := range cluster.DBClusterMembers {
			if cluster.DBClusterMembers[i].DBInstanceIdentifier == old {
				cluster.DBClusterMembers[i].DBInstanceIdentifier = id
			}
		}
	}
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
	cluster.EngineVersion = engineVersion

	for _, member := range cluster.DBClusterMembers {
		if instance, exists := m.Instances[member.DBInstanceIdentifier]; exists {
			instance.EngineVersion = engineVersion
		}
	}
}

// ModifyDBInstance modifies a Neptune DB instance, applying the changes at once.
func (m *MemoryStorage) ModifyDBInstance(_ context.Context, input *ModifyDBInstanceInput) (*DBInstance, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	instance, exists := m.Instances[input.DBInstanceIdentifier]
	if !exists {
		return nil, &Error{
			Code:    errDBInstanceNotFound,
			Message: fmt.Sprintf("DB instance not found: %s", input.DBInstanceIdentifier),
		}
	}

	id := cmp.Or(input.NewDBInstanceIdentifier, input.DBInstanceIdentifier)
	if _, taken := m.Instances[id]; taken && id != input.DBInstanceIdentifier {
		return nil, &Error{
			Code:    errDBInstanceAlreadyExists,
			Message: fmt.Sprintf("DB instance already exists: %s", id),
		}
	}

	if input.DBInstanceClass != "" {
		instance.DBInstanceClass = input.DBInstanceClass
	}

	instance.Merge(&input.InstanceSettings)

	if id != input.DBInstanceIdentifier {
		m.renameInstanceLocked(instance, id)
	}

	m.saveLocked()

	return instance.clone(), nil
}

// DeleteDBInstance deletes a Neptune DB instance.
func (m *MemoryStorage) DeleteDBInstance(_ context.Context, identifier string, _ bool) (*DBInstance, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	instance, exists := m.Instances[identifier]
	if !exists {
		return nil, &Error{
			Code:    errDBInstanceNotFound,
			Message: fmt.Sprintf("DB instance not found: %s", identifier),
		}
	}

	instance.DBInstanceStatus = DBInstanceStatusDeleting

	// Remove instance from cluster's DBClusterMembers.
	if instance.DBClusterIdentifier != "" {
		if cluster, clusterExists := m.Clusters[instance.DBClusterIdentifier]; clusterExists {
			members := make([]DBClusterMember, 0, len(cluster.DBClusterMembers))

			for _, member := range cluster.DBClusterMembers {
				if member.DBInstanceIdentifier != identifier {
					members = append(members, member)
				}
			}

			cluster.DBClusterMembers = members
		}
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
		instance, exists := m.Instances[identifier]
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
