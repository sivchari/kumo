package rds

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/sivchari/kumo/internal/service"
	"github.com/sivchari/kumo/internal/service/rdsapi"
	"github.com/sivchari/kumo/internal/storage"
)

const (
	defaultRegion = "us-east-1"
	// auroraEnginePrefix starts the names of the Aurora engines.
	auroraEnginePrefix = "aurora"
)

// Storage defines the RDS storage interface.
type Storage interface {
	CreateDBInstance(ctx context.Context, input *CreateDBInstanceInput) (*DBInstance, error)
	DeleteDBInstance(ctx context.Context, identifier string, skipFinalSnapshot bool, opts ...rdsapi.DeleteOption) (*DBInstance, error)
	DescribeDBInstances(ctx context.Context, identifier string) ([]DBInstance, error)
	ModifyDBInstance(ctx context.Context, input *ModifyDBInstanceInput) (*DBInstance, error)
	StartDBInstance(ctx context.Context, identifier string) (*DBInstance, error)
	StopDBInstance(ctx context.Context, identifier string, opts ...StopOption) (*DBInstance, error)
	RebootDBInstance(ctx context.Context, input *RebootDBInstanceInput) (*DBInstance, error)
	StartDBCluster(ctx context.Context, identifier string) (*DBCluster, error)
	StopDBCluster(ctx context.Context, identifier string) (*DBCluster, error)
	CreateDBClusterSnapshot(ctx context.Context, input *rdsapi.CreateClusterSnapshotInput) (*DBClusterSnapshot, error)
	CreateDBCluster(ctx context.Context, input *CreateDBClusterInput) (*DBCluster, error)
	DeleteDBCluster(ctx context.Context, identifier string, skipFinalSnapshot bool, opts ...rdsapi.DeleteOption) (*DBCluster, error)
	DeleteDBClusterAndInstances(ctx context.Context, identifier string, opts ...rdsapi.DeleteOption) (*DBCluster, error)
	DescribeDBClusters(ctx context.Context, identifier string) ([]DBCluster, error)
	ModifyDBCluster(ctx context.Context, input *ModifyDBClusterInput) (*DBCluster, error)
	CreateDBSnapshot(ctx context.Context, input *CreateDBSnapshotInput) (*DBSnapshot, error)
	DeleteDBSnapshot(ctx context.Context, identifier string) (*DBSnapshot, error)
	DescribeDBSnapshots(ctx context.Context, identifier string) ([]DBSnapshot, error)
	ModifyDBSnapshotAttribute(ctx context.Context, input *ModifyDBSnapshotAttributeInput) (*DBSnapshot, error)
	DeleteDBClusterSnapshot(ctx context.Context, identifier string) (*DBClusterSnapshot, error)
	DescribeDBClusterSnapshots(ctx context.Context, identifier string) ([]DBClusterSnapshot, error)
	CreateDBSubnetGroup(ctx context.Context, group *DBSubnetGroup) (*DBSubnetGroup, error)
	DescribeDBSubnetGroups(ctx context.Context, name string) ([]DBSubnetGroup, error)
	ModifyDBSubnetGroup(ctx context.Context, name, description, vpcID string, subnets []Subnet) (*DBSubnetGroup, error)
	DeleteDBSubnetGroup(ctx context.Context, name string) error
	CreateDBParameterGroup(ctx context.Context, group *DBParameterGroup) (*DBParameterGroup, error)
	DescribeDBParameterGroups(ctx context.Context, name string) ([]DBParameterGroup, error)
	ModifyDBParameterGroup(ctx context.Context, name string, params []Parameter) error
	ResetDBParameterGroup(ctx context.Context, name string, names []string, resetAll bool) error
	DeleteDBParameterGroup(ctx context.Context, name string) error
	DescribeDBParameters(ctx context.Context, name string) ([]Parameter, error)
	CreateDBClusterParameterGroup(ctx context.Context, group *DBClusterParameterGroup) (*DBClusterParameterGroup, error)
	DescribeDBClusterParameterGroups(ctx context.Context, name string) ([]DBClusterParameterGroup, error)
	ModifyDBClusterParameterGroup(ctx context.Context, name string, params []Parameter) error
	ResetDBClusterParameterGroup(ctx context.Context, name string, names []string, resetAll bool) error
	DeleteDBClusterParameterGroup(ctx context.Context, name string) error
	DescribeDBClusterParameters(ctx context.Context, name string) ([]Parameter, error)
	ListTagsForResource(ctx context.Context, arn string) ([]Tag, error)
	AddTagsToResource(ctx context.Context, arn string, tags []Tag) error
	RemoveTagsFromResource(ctx context.Context, arn string, keys []string) error
}

// StopOption says more about how a DB instance is stopped.
type StopOption func(*stopOptions)

type stopOptions struct {
	snapshotIdentifier string
}

// WithStopSnapshot takes a DB snapshot named identifier before the stop. An
// empty identifier names none.
func WithStopSnapshot(identifier string) StopOption {
	return func(o *stopOptions) {
		o.snapshotIdentifier = identifier
	}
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
	mu               sync.RWMutex                 `json:"-"`
	Instances        map[string]*DBInstance       `json:"instances"`
	Clusters         map[string]*DBCluster        `json:"clusters"`
	Snapshots        map[string]*DBSnapshot       `json:"snapshots"`
	ClusterSnapshots rdsapi.ClusterSnapshots      `json:"clusterSnapshots"`
	SubnetGroups     map[string]*DBSubnetGroup    `json:"subnetGroups"`
	ParameterGroups  map[string]*DBParameterGroup `json:"parameterGroups"`

	ClusterParameterGroups map[string]*DBClusterParameterGroup `json:"clusterParameterGroups"`

	namespace *rdsapi.Namespace
	dataDir   string
}

// NewMemoryStorage creates a new MemoryStorage.
func NewMemoryStorage(opts ...Option) *MemoryStorage {
	s := &MemoryStorage{
		Instances:        make(map[string]*DBInstance),
		Clusters:         make(map[string]*DBCluster),
		Snapshots:        make(map[string]*DBSnapshot),
		ClusterSnapshots: make(rdsapi.ClusterSnapshots),
		SubnetGroups:     make(map[string]*DBSubnetGroup),
		ParameterGroups:  make(map[string]*DBParameterGroup),

		ClusterParameterGroups: make(map[string]*DBClusterParameterGroup),
	}
	for _, o := range opts {
		o(s)
	}

	if s.dataDir != "" {
		_ = storage.Load(s.dataDir, "rds", s)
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

	if m.Instances == nil {
		m.Instances = make(map[string]*DBInstance)
	}

	if m.Clusters == nil {
		m.Clusters = make(map[string]*DBCluster)
	}

	if m.Snapshots == nil {
		m.Snapshots = make(map[string]*DBSnapshot)
	}

	if m.ClusterSnapshots == nil {
		m.ClusterSnapshots = make(rdsapi.ClusterSnapshots)
	}

	if m.SubnetGroups == nil {
		m.SubnetGroups = make(map[string]*DBSubnetGroup)
	}

	if m.ParameterGroups == nil {
		m.ParameterGroups = make(map[string]*DBParameterGroup)
	}

	if m.ClusterParameterGroups == nil {
		m.ClusterParameterGroups = make(map[string]*DBClusterParameterGroup)
	}

	m.upgradeSavedLocked()

	return nil
}

// saveLocked persists the current state to disk while the caller holds the lock.
func (m *MemoryStorage) saveLocked() {
	if m.dataDir == "" {
		return
	}

	storage.ScheduleSave(m.dataDir, "rds", m.MarshalJSON)
}

// Close saves the storage state to disk if persistence is enabled.
func (m *MemoryStorage) Close() error {
	if m.dataDir == "" {
		return nil
	}

	if err := storage.Save(m.dataDir, "rds", m); err != nil {
		return fmt.Errorf("failed to save: %w", err)
	}

	return nil
}

// CreateDBInstance creates a new DB instance.
func (m *MemoryStorage) CreateDBInstance(_ context.Context, input *CreateDBInstanceInput) (*DBInstance, error) {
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

	if input.DBSubnetGroupName != "" {
		if _, exists := m.SubnetGroups[input.DBSubnetGroupName]; !exists {
			return nil, subnetGroupNotFoundError(input.DBSubnetGroupName)
		}
	}

	if err := m.checkInstanceParameterGroupLocked(input.DBParameterGroupName); err != nil {
		return nil, err
	}

	cluster, inCluster := m.Clusters[input.DBClusterIdentifier]
	if input.DBClusterIdentifier != "" && !inCluster {
		return nil, clusterNotFoundError(input.DBClusterIdentifier)
	}

	if err := m.checkClusterNotStoppedLocked(input.DBClusterIdentifier); err != nil {
		return nil, err
	}

	instance := m.buildDBInstance(input)
	m.Instances[input.DBInstanceIdentifier] = instance

	group := input.DBSubnetGroupName

	if inCluster {
		joinClusterLocked(cluster, instance)

		group = cmp.Or(cluster.DBSubnetGroupName, group)
	}

	instance.PubliclyAccessible = *cmp.Or(input.PubliclyAccessible, new(publiclyAccessibleByDefault(input.Engine, group)))

	m.saveLocked()

	return m.instanceViewLocked(instance), nil
}

// instanceViewLocked returns a copy of instance with its DB subnet group
// resolved and the settings of its cluster, so callers never see the stored
// instance. The caller must hold m.mu.
func (m *MemoryStorage) instanceViewLocked(instance *DBInstance) *DBInstance {
	view := *instance
	view.Tags = slices.Clone(instance.Tags)
	view.DBParameterGroups = slices.Clone(instance.DBParameterGroups)

	m.inheritClusterSettingsLocked(&view)

	// Set after the cluster settings, as the family follows the engine version.
	if len(view.DBParameterGroups) == 0 {
		view.DBParameterGroups = parameterGroupStatuses(rdsapi.DefaultParameterGroup(view.Engine, view.EngineVersion))
	}

	if group, exists := m.SubnetGroups[view.DBSubnetGroupName]; exists {
		view.DBSubnetGroup = cloneSubnetGroup(group)
	}

	return &view
}

func (m *MemoryStorage) buildDBInstance(input *CreateDBInstanceInput) *DBInstance {
	storageType := input.StorageType

	switch {
	case storageType != "":
	case isAurora(input.Engine):
		storageType = storageTypeAurora
	case positive(input.Iops) != nil:
		storageType = storageTypeProvisionedIOPS
	default:
		storageType = storageTypeGeneralPurpose
	}

	allocatedStorage := input.AllocatedStorage
	if allocatedStorage == 0 {
		allocatedStorage = 20
	}

	availabilityZone := input.AvailabilityZone
	if availabilityZone == "" {
		availabilityZone = defaultRegion + "a"
	}

	port := *cmp.Or(input.Port, new(m.getDefaultPort(input.Engine)))
	endpointAddr, endpointPort := endpointFor(input.Engine, input.DBInstanceIdentifier, port)

	instance := &DBInstance{
		DBInstanceIdentifier:       input.DBInstanceIdentifier,
		DBInstanceClass:            input.DBInstanceClass,
		Engine:                     input.Engine,
		EngineVersion:              input.EngineVersion,
		DBInstanceStatus:           DBInstanceStatusAvailable,
		MasterUsername:             input.MasterUsername,
		DBName:                     input.DBName,
		AllocatedStorage:           allocatedStorage,
		InstanceCreateTime:         time.Now(),
		DBInstanceArn:              m.dbInstanceArn(input.DBInstanceIdentifier),
		StorageType:                storageType,
		MultiAZ:                    input.MultiAZ,
		AvailabilityZone:           availabilityZone,
		DBSubnetGroupName:          input.DBSubnetGroupName,
		DBParameterGroups:          parameterGroupStatuses(input.DBParameterGroupName),
		BackupRetentionPeriod:      *cmp.Or(input.BackupRetentionPeriod, new(rdsapi.DefaultBackupRetention)),
		PreferredBackupWindow:      cmp.Or(input.PreferredBackupWindow, rdsapi.DefaultDailyWindow),
		PreferredMaintenanceWindow: cmp.Or(strings.ToLower(input.PreferredMaintenanceWindow), rdsapi.DefaultWeeklyWindow),
		StorageEncrypted:           input.StorageEncrypted,
		DeletionProtection:         input.DeletionProtection,
		Tags:                       rdsapi.MergeTags(nil, input.Tags),
		VpcSecurityGroups:          buildVpcSecurityGroups(input.VpcSecurityGroupIDs),
		Endpoint:                   &Endpoint{Address: endpointAddr, Port: endpointPort},
		DBClusterIdentifier:        input.DBClusterIdentifier,
		DbiResourceID:              dbiResourceID(uuid.New()),
		AutoMinorVersionUpgrade:    cmp.Or(input.AutoMinorVersionUpgrade, new(true)),
		PromotionTier:              input.PromotionTier,
		CopyTagsToSnapshot:         input.CopyTagsToSnapshot,
	}

	instance.merge(&input.InstanceSettings)
	instance.applyDefaults(input.Engine)

	return instance
}

// publiclyAccessibleByDefault reports whether AWS makes a DB instance of engine
// in the DB subnet group publicly accessible when a request does not say.
func publiclyAccessibleByDefault(engine, group string) bool {
	if group == "" {
		return !isAurora(engine)
	}

	return group == reservedDBSubnetGroupName
}

// DeleteDBInstance deletes a DB instance. Outside a DB cluster it either skips
// the final snapshot or takes the one rdsapi.WithFinalSnapshot names.
func (m *MemoryStorage) DeleteDBInstance(_ context.Context, identifier string, skipFinalSnapshot bool, opts ...rdsapi.DeleteOption) (*DBInstance, error) {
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

	final := rdsapi.NewDeleteFinalSnapshot(skipFinalSnapshot, opts...)

	if err := checkFinalSnapshot(instance, final); err != nil {
		return nil, err
	}

	// Aurora protects the cluster only; its instances can always be deleted.
	if instance.DeletionProtection && !strings.HasPrefix(instance.Engine, auroraEnginePrefix) {
		return nil, &Error{
			Code:    errInvalidParameterCombination,
			Message: "Cannot delete protected DB Instance, please disable deletion protection and try again.",
		}
	}

	if err := m.checkClusterNotStoppedLocked(instance.DBClusterIdentifier); err != nil {
		return nil, err
	}

	if err := m.takeInstanceSnapshotLocked(instance, final.Identifier); err != nil {
		return nil, err
	}

	instance.DBInstanceStatus = DBInstanceStatusDeleting

	m.leaveClusterLocked(instance)
	delete(m.Instances, identifier)

	m.saveLocked()

	return m.instanceViewLocked(instance), nil
}

// DescribeDBInstances describes DB instances.
func (m *MemoryStorage) DescribeDBInstances(_ context.Context, identifier string) ([]DBInstance, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	if identifier != "" {
		identifier = rdsapi.StoredIdentifier(m.Instances, identifier)

		instance, exists := m.Instances[identifier]
		if !exists {
			return nil, &Error{
				Code:    errDBInstanceNotFound,
				Message: fmt.Sprintf("DB instance not found: %s", identifier),
			}
		}

		return []DBInstance{*m.instanceViewLocked(instance)}, nil
	}

	instances := make([]DBInstance, 0, len(m.Instances))
	for _, instance := range m.Instances {
		instances = append(instances, *m.instanceViewLocked(instance))
	}

	return instances, nil
}

// ModifyDBInstance modifies a DB instance.
func (m *MemoryStorage) ModifyDBInstance(_ context.Context, input *ModifyDBInstanceInput) (*DBInstance, error) {
	release, holder := m.namespace.ReserveRename(m, rdsapi.InstanceName, input.DBInstanceIdentifier, input.NewDBInstanceIdentifier)
	defer release()

	m.mu.Lock()
	defer m.mu.Unlock()

	input = m.storedInstanceChangeLocked(input)
	current := rdsapi.StoredIdentifier(m.Instances, input.DBInstanceIdentifier)

	instance, exists := m.Instances[current]
	if !exists {
		return nil, &Error{
			Code:    errDBInstanceNotFound,
			Message: fmt.Sprintf("DB instance not found: %s", input.DBInstanceIdentifier),
		}
	}

	if err := m.checkClusterNotStoppedLocked(instance.DBClusterIdentifier); err != nil {
		return nil, err
	}

	if input.DBSubnetGroupName != "" {
		if _, exists := m.SubnetGroups[input.DBSubnetGroupName]; !exists {
			return nil, subnetGroupNotFoundError(input.DBSubnetGroupName)
		}
	}

	if err := m.checkInstanceParameterGroupLocked(input.DBParameterGroupName); err != nil {
		return nil, err
	}

	id, taken := rdsapi.RenamedIdentifier(m.Instances, current, input.NewDBInstanceIdentifier)
	if taken || holder != "" {
		return nil, &Error{
			Code:    errDBInstanceAlreadyExists,
			Message: fmt.Sprintf("DB instance already exists: %s%s", id, rdsapi.HeldBy(holder, taken)),
		}
	}

	applyDBInstanceModifications(instance, input)

	if id != current {
		m.renameInstanceLocked(instance, id)
	}

	m.saveLocked()

	return m.instanceViewLocked(instance), nil
}

func applyDBInstanceModifications(instance *DBInstance, input *ModifyDBInstanceInput) {
	if input.DBSubnetGroupName != "" {
		instance.DBSubnetGroupName = input.DBSubnetGroupName
	}

	// Before the group the request names, so that it can name a default one.
	upgradeInstance(instance, input.EngineVersion)

	if input.DBParameterGroupName != "" {
		instance.DBParameterGroups = parameterGroupStatuses(input.DBParameterGroupName)
	}

	if input.DBInstanceClass != "" {
		instance.DBInstanceClass = input.DBInstanceClass
	}

	if input.AllocatedStorage > 0 {
		instance.AllocatedStorage = input.AllocatedStorage
	}

	if input.BackupRetentionPeriod != nil {
		instance.BackupRetentionPeriod = *input.BackupRetentionPeriod
	}

	if input.PreferredBackupWindow != "" {
		instance.PreferredBackupWindow = input.PreferredBackupWindow
	}

	if input.PreferredMaintenanceWindow != "" {
		instance.PreferredMaintenanceWindow = strings.ToLower(input.PreferredMaintenanceWindow)
	}

	applyInstanceSettings(instance, input)

	if input.MultiAZ != nil {
		instance.MultiAZ = *input.MultiAZ
	}

	if input.StorageType != "" {
		instance.StorageType = input.StorageType
	}

	if input.PubliclyAccessible != nil {
		instance.PubliclyAccessible = *input.PubliclyAccessible
	}

	if input.DeletionProtection != nil {
		instance.DeletionProtection = *input.DeletionProtection
	}

	if len(input.VpcSecurityGroupIDs) > 0 {
		instance.VpcSecurityGroups = buildVpcSecurityGroups(input.VpcSecurityGroupIDs)
	}

	instance.AutoMinorVersionUpgrade = cmp.Or(input.AutoMinorVersionUpgrade, instance.AutoMinorVersionUpgrade)
	instance.PromotionTier = cmp.Or(input.PromotionTier, instance.PromotionTier)

	if input.CopyTagsToSnapshot != nil {
		instance.CopyTagsToSnapshot = *input.CopyTagsToSnapshot
	}
}

// applyInstanceSettings changes the port and the settings of instance that
// input names.
func applyInstanceSettings(instance *DBInstance, input *ModifyDBInstanceInput) {
	instance.merge(&input.InstanceSettings)
	instance.EnableCloudwatchLogsExports = input.CloudwatchLogsExportConfiguration.Apply(instance.EnableCloudwatchLogsExports)
	instance.applyDefaults(instance.Engine)

	if port := positive(input.DBPortNumber); port != nil && instance.Endpoint != nil {
		// Replaced whole, since the views handed out before share it.
		instance.Endpoint = &Endpoint{Address: instance.Endpoint.Address, Port: *port}
	}
}

// renameInstanceLocked moves instance to the identifier id, which no instance
// has, along with its ARN and its endpoint.
func (m *MemoryStorage) renameInstanceLocked(instance *DBInstance, id string) {
	old := instance.DBInstanceIdentifier
	delete(m.Instances, old)
	m.Instances[id] = instance

	instance.DBInstanceIdentifier = id
	instance.DBInstanceArn = m.dbInstanceArn(id)

	if cluster, exists := m.Clusters[instance.DBClusterIdentifier]; exists {
		rdsapi.RenameMember(cluster.DBClusterMembers, old, id)
	}

	if instance.Endpoint != nil {
		// Replaced whole, since the views handed out before share it.
		instance.Endpoint = &Endpoint{
			Address: rdsapi.RenameHost(instance.Endpoint.Address, old, id),
			Port:    instance.Endpoint.Port,
		}
	}
}

// StartDBInstance starts a stopped DB instance.
func (m *MemoryStorage) StartDBInstance(_ context.Context, identifier string) (*DBInstance, error) {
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

	if err := checkStandalone(instance); err != nil {
		return nil, err
	}

	if instance.DBInstanceStatus != DBInstanceStatusStopped {
		return nil, &Error{
			Code:    errInvalidDBInstanceState,
			Message: fmt.Sprintf("DB instance is not in stopped state: %s", identifier),
		}
	}

	instance.DBInstanceStatus = DBInstanceStatusAvailable

	m.saveLocked()

	return m.instanceViewLocked(instance), nil
}

// StopDBInstance stops a running DB instance that is in no DB cluster, taking
// the snapshot opts name before.
func (m *MemoryStorage) StopDBInstance(_ context.Context, identifier string, opts ...StopOption) (*DBInstance, error) {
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

	if err := checkStandalone(instance); err != nil {
		return nil, err
	}

	if instance.DBInstanceStatus != DBInstanceStatusAvailable {
		return nil, &Error{
			Code:    errInvalidDBInstanceState,
			Message: fmt.Sprintf("DB instance is not in available state: %s", identifier),
		}
	}

	var options stopOptions
	for _, opt := range opts {
		opt(&options)
	}

	if err := m.takeInstanceSnapshotLocked(instance, options.snapshotIdentifier); err != nil {
		return nil, err
	}

	instance.DBInstanceStatus = DBInstanceStatusStopped

	m.saveLocked()

	return m.instanceViewLocked(instance), nil
}

// CreateDBCluster creates a new DB cluster.
func (m *MemoryStorage) CreateDBCluster(_ context.Context, input *CreateDBClusterInput) (*DBCluster, error) {
	release, holder := m.namespace.Reserve(m, rdsapi.ClusterName, input.DBClusterIdentifier)
	defer release()

	m.mu.Lock()
	defer m.mu.Unlock()

	input = m.storedClusterInputLocked(input)

	if _, exists := m.Clusters[input.DBClusterIdentifier]; exists || holder != "" {
		return nil, &Error{
			Code:    errDBClusterAlreadyExists,
			Message: fmt.Sprintf("DB cluster already exists: %s%s", input.DBClusterIdentifier, rdsapi.HeldBy(holder, exists)),
		}
	}

	parameterGroup, err := m.clusterGroupsLocked(input)
	if err != nil {
		return nil, err
	}

	now := time.Now()

	port := *cmp.Or(input.Port, new(m.getDefaultPort(input.Engine)))
	clusterAddr, clusterPort := endpointFor(input.Engine, input.DBClusterIdentifier, port)
	readerAddr, _ := endpointFor(input.Engine, input.DBClusterIdentifier+"-ro", port)

	cluster := &DBCluster{
		DBClusterIdentifier: input.DBClusterIdentifier,
		DBClusterArn:        m.dbClusterArn(input.DBClusterIdentifier),
		Engine:              input.Engine,
		EngineVersion:       input.EngineVersion,
		Status:              DBClusterStatusAvailable,
		MasterUsername:      input.MasterUsername,
		DatabaseName:        input.DatabaseName,
		Endpoint:            clusterAddr,
		ReaderEndpoint:      readerAddr,
		Port:                clusterPort,
		AllocatedStorage:    input.AllocatedStorage,
		ClusterCreateTime:   now,
		AvailabilityZones:   input.AvailabilityZones,
		DBSubnetGroupName:   input.DBSubnetGroupName,
		VpcSecurityGroups:   buildVpcSecurityGroups(input.VpcSecurityGroupIDs),
		StorageEncrypted:    input.StorageEncrypted,
		DeletionProtection:  input.DeletionProtection,
		Tags:                rdsapi.MergeTags(nil, input.Tags),
		EngineMode:          cmp.Or(input.EngineMode, engineModeProvisioned),
		CopyTagsToSnapshot:  input.CopyTagsToSnapshot,

		DBClusterParameterGroupName: parameterGroup,
	}

	initClusterSettings(cluster, input)

	m.Clusters[input.DBClusterIdentifier] = cluster

	m.saveLocked()

	return cloneCluster(cluster), nil
}

// DeleteDBCluster deletes a DB cluster, which either skips the final snapshot
// or takes the one rdsapi.WithFinalSnapshot names.
func (m *MemoryStorage) DeleteDBCluster(_ context.Context, identifier string, skipFinalSnapshot bool, opts ...rdsapi.DeleteOption) (*DBCluster, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	final := rdsapi.NewDeleteFinalSnapshot(skipFinalSnapshot, opts...)

	cluster, err := m.deletableClusterLocked(identifier, final)
	if err != nil {
		return nil, err
	}

	if len(cluster.DBClusterMembers) > 0 {
		return nil, &Error{
			Code:    errInvalidDBClusterState,
			Message: "Cluster cannot be deleted, it still contains DB instances in non-deleting state.",
		}
	}

	if err := m.takeFinalClusterSnapshotLocked(cluster, final); err != nil {
		return nil, err
	}

	return m.removeClusterLocked(cluster), nil
}

// DescribeDBClusters describes DB clusters.
func (m *MemoryStorage) DescribeDBClusters(_ context.Context, identifier string) ([]DBCluster, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	if identifier != "" {
		identifier = rdsapi.StoredIdentifier(m.Clusters, identifier)

		cluster, exists := m.Clusters[identifier]
		if !exists {
			return nil, clusterNotFoundError(identifier)
		}

		return []DBCluster{*m.clusterViewLocked(cluster)}, nil
	}

	clusters := make([]DBCluster, 0, len(m.Clusters))
	for _, cluster := range m.Clusters {
		clusters = append(clusters, *m.clusterViewLocked(cluster))
	}

	return clusters, nil
}

// ModifyDBCluster modifies a DB cluster.
func (m *MemoryStorage) ModifyDBCluster(_ context.Context, input *ModifyDBClusterInput) (*DBCluster, error) {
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

	if err := m.checkClusterNotStoppedLocked(current); err != nil {
		return nil, err
	}

	id, taken := rdsapi.RenamedIdentifier(m.Clusters, current, input.NewDBClusterIdentifier)
	if taken || holder != "" {
		return nil, &Error{
			Code:    errDBClusterAlreadyExists,
			Message: fmt.Sprintf("DB cluster already exists: %s%s", id, rdsapi.HeldBy(holder, taken)),
		}
	}

	parameterGroup, err := m.clusterParameterGroupLocked(input.DBClusterParameterGroupName)
	if err != nil {
		return nil, err
	}

	// Before the group the request names, so that it can name a default one.
	if input.EngineVersion != "" && input.EngineVersion != cluster.EngineVersion {
		m.upgradeClusterLocked(cluster, input.EngineVersion)
	}

	cluster.DBClusterParameterGroupName = cmp.Or(parameterGroup, cluster.DBClusterParameterGroupName)

	applyDBClusterModifications(cluster, input)

	if id != current {
		m.renameClusterLocked(cluster, id)
	}

	m.saveLocked()

	return m.clusterViewLocked(cluster), nil
}

// initClusterSettings gives cluster, a new one, its resource ID and the
// settings input names or AWS defaults to.
func initClusterSettings(cluster *DBCluster, input *CreateDBClusterInput) {
	cluster.DbClusterResourceID = rdsapi.ResourceID(rdsapi.ClusterResourceIDPrefix, uuid.New())
	cluster.merge(&input.ClusterSettings)
	cluster.applyDefaults(input.Engine)

	if len(cluster.AvailabilityZones) == 0 {
		cluster.AvailabilityZones = []string{defaultRegion + "a", defaultRegion + "b", defaultRegion + "c"}
	}
}

// applyDBClusterModifications changes what input names of cluster, other than
// its identifier, engine version and parameter group.
func applyDBClusterModifications(cluster *DBCluster, input *ModifyDBClusterInput) {
	if input.Port != nil {
		cluster.Port = *input.Port
	}

	if input.DeletionProtection != nil {
		cluster.DeletionProtection = *input.DeletionProtection
	}

	if len(input.VpcSecurityGroupIDs) > 0 {
		cluster.VpcSecurityGroups = buildVpcSecurityGroups(input.VpcSecurityGroupIDs)
	}

	if input.CopyTagsToSnapshot != nil {
		cluster.CopyTagsToSnapshot = *input.CopyTagsToSnapshot
	}

	if input.AllocatedStorage > 0 {
		cluster.AllocatedStorage = input.AllocatedStorage
	}

	cluster.merge(&input.ClusterSettings)
	cluster.EnableCloudwatchLogsExports = input.CloudwatchLogsExportConfiguration.Apply(cluster.EnableCloudwatchLogsExports)
	cluster.applyDefaults(cluster.Engine)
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

// CreateDBSnapshot creates a manual DB snapshot. Without tags of its own, it
// takes those of an instance that copies its tags to snapshots.
func (m *MemoryStorage) CreateDBSnapshot(_ context.Context, input *CreateDBSnapshotInput) (*DBSnapshot, error) {
	err := rdsapi.CheckSnapshotIdentifier(paramDBSnapshotIdentifier, input.DBSnapshotIdentifier)
	if err != nil {
		return nil, fmt.Errorf("failed to check the snapshot identifier: %w", err)
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	id := rdsapi.StoredIdentifier(m.Snapshots, input.DBSnapshotIdentifier)
	if _, exists := m.Snapshots[id]; exists {
		return nil, snapshotAlreadyExistsError(id)
	}

	instance, exists := m.Instances[rdsapi.StoredIdentifier(m.Instances, input.DBInstanceIdentifier)]
	if !exists {
		return nil, &Error{
			Code:    errDBInstanceNotFound,
			Message: fmt.Sprintf("DB instance not found: %s", input.DBInstanceIdentifier),
		}
	}

	view := m.instanceViewLocked(instance)

	tags := rdsapi.MergeTags(nil, input.Tags)
	if len(tags) == 0 && view.CopyTagsToSnapshot {
		tags = view.Tags
	}

	snapshot := m.newDBSnapshot(id, view, tags)
	m.Snapshots[id] = snapshot

	m.saveLocked()

	return cloneSnapshot(snapshot), nil
}

// DeleteDBSnapshot deletes a DB snapshot.
func (m *MemoryStorage) DeleteDBSnapshot(_ context.Context, identifier string) (*DBSnapshot, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	identifier = rdsapi.StoredIdentifier(m.Snapshots, identifier)

	snapshot, exists := m.Snapshots[identifier]
	if !exists {
		return nil, &Error{
			Code:    errDBSnapshotNotFound,
			Message: fmt.Sprintf("DB snapshot not found: %s", identifier),
		}
	}

	delete(m.Snapshots, identifier)

	m.saveLocked()

	return cloneSnapshot(snapshot), nil
}

// Helper functions.

// cloneCluster copies cluster so callers can read its tags and members while
// updates are applied to the stored cluster.
func cloneCluster(cluster *DBCluster) *DBCluster {
	clone := *cluster
	clone.Tags = slices.Clone(cluster.Tags)
	clone.DBClusterMembers = slices.Clone(cluster.DBClusterMembers)

	return &clone
}

// cloneSnapshot copies snapshot for the same reason as cloneCluster.
func cloneSnapshot(snapshot *DBSnapshot) *DBSnapshot {
	clone := *snapshot
	clone.Tags = slices.Clone(snapshot.Tags)
	clone.RestoreAccounts = slices.Clone(snapshot.RestoreAccounts)

	return &clone
}

func (m *MemoryStorage) dbInstanceArn(identifier string) string {
	return m.arn(arnTypeInstance, identifier)
}

func (m *MemoryStorage) dbClusterArn(identifier string) string {
	return m.arn(arnTypeCluster, identifier)
}

func (m *MemoryStorage) dbSnapshotArn(identifier string) string {
	return m.arn(arnTypeSnapshot, identifier)
}

func (m *MemoryStorage) arn(resourceType, identifier string) string {
	return fmt.Sprintf("arn:aws:rds:%s:%s:%s:%s", defaultRegion, service.AccountID(), resourceType, identifier)
}

func (m *MemoryStorage) getDefaultPort(engine string) int32 {
	// The editions of Oracle, SQL Server and Db2 are engines of their own.
	switch family := strings.TrimPrefix(engine, "custom-"); {
	case engine == enginePostgres || engine == "aurora-postgresql":
		return 5432
	case strings.HasPrefix(family, "oracle-"):
		return 1521
	case strings.HasPrefix(family, "sqlserver-"):
		return 1433
	case strings.HasPrefix(family, "db2-"):
		return 50000
	default:
		return 3306
	}
}

func generateID() string {
	return uuid.New().String()[:8]
}

func buildVpcSecurityGroups(sgIDs []string) []VpcSecurityGroupMembership {
	if len(sgIDs) == 0 {
		return nil
	}

	groups := make([]VpcSecurityGroupMembership, 0, len(sgIDs))
	for _, sgID := range sgIDs {
		groups = append(groups, VpcSecurityGroupMembership{
			VpcSecurityGroupID: sgID,
			Status:             "active",
		})
	}

	return groups
}
