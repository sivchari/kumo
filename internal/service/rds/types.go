package rds

import (
	"time"

	"github.com/sivchari/kumo/internal/service"
	"github.com/sivchari/kumo/internal/service/rdsapi"
)

// DBInstance represents an RDS database instance.
//
// DBClusterIdentifier is empty for an instance outside a cluster, which also has
// no PromotionTier unless it was given one.
type DBInstance struct {
	DBInstanceIdentifier       string
	DBInstanceClass            string
	Engine                     string
	EngineVersion              string
	DBInstanceStatus           string
	MasterUsername             string
	DBName                     string
	Endpoint                   *Endpoint
	AllocatedStorage           int32
	InstanceCreateTime         time.Time
	DBInstanceArn              string
	StorageType                string
	MultiAZ                    bool
	AvailabilityZone           string
	DBSubnetGroupName          string
	DBSubnetGroup              *DBSubnetGroup `json:"-"`
	VpcSecurityGroups          []VpcSecurityGroupMembership
	DBParameterGroups          []DBParameterGroupStatus
	BackupRetentionPeriod      int32
	PreferredBackupWindow      string
	PreferredMaintenanceWindow string
	PubliclyAccessible         bool
	StorageEncrypted           bool
	DeletionProtection         bool
	Tags                       []Tag
	DBClusterIdentifier        string
	DbiResourceID              string
	AutoMinorVersionUpgrade    *bool
	PromotionTier              *int32
	CopyTagsToSnapshot         bool
	InstanceSettings
}

// InstanceSettings are the settings of a DB instance that kumo only keeps and
// reports back, named after the request parameters. A field is nil until a
// request or a default sets it, and is then left out of the responses.
type InstanceSettings struct {
	CACertificateIdentifier            *string
	CharacterSetName                   *string
	DatabaseInsightsMode               *string
	DedicatedLogVolume                 *bool
	EnableCloudwatchLogsExports        []string
	EnableIAMDatabaseAuthentication    *bool
	EnablePerformanceInsights          *bool
	EngineLifecycleSupport             *string
	Iops                               *int32
	KmsKeyID                           *string
	LicenseModel                       *string
	MaxAllocatedStorage                *int32
	MonitoringInterval                 *int32
	MonitoringRoleArn                  *string
	NcharCharacterSetName              *string
	NetworkType                        *string
	PerformanceInsightsKMSKeyID        *string
	PerformanceInsightsRetentionPeriod *int32
	StorageThroughput                  *int32
	Timezone                           *string
}

// ClusterSettings are the settings of a DB cluster that kumo only keeps and
// reports back, named after the request parameters. A field is nil until a
// request or a default sets it, and is then left out of the responses.
type ClusterSettings struct {
	AutoMinorVersionUpgrade            *bool
	BacktrackWindow                    *int64
	BackupRetentionPeriod              *int32
	CharacterSetName                   *string
	DatabaseInsightsMode               *string
	DBClusterInstanceClass             *string
	EnableCloudwatchLogsExports        []string
	EnableHTTPEndpoint                 *bool
	EnableIAMDatabaseAuthentication    *bool
	EnablePerformanceInsights          *bool
	EngineLifecycleSupport             *string
	Iops                               *int32
	KmsKeyID                           *string
	MonitoringInterval                 *int32
	MonitoringRoleArn                  *string
	NetworkType                        *string
	PerformanceInsightsKMSKeyID        *string
	PerformanceInsightsRetentionPeriod *int32
	PreferredBackupWindow              *string
	PreferredMaintenanceWindow         *string
	PubliclyAccessible                 *bool
	StorageType                        *string

	// The Query protocol sends the members of a structure under dotted names.
	// The capacities are decimals, kept as they were sent.
	ServerlessMinCapacity           *string `json:"ServerlessV2ScalingConfiguration.MinCapacity,omitempty"`
	ServerlessMaxCapacity           *string `json:"ServerlessV2ScalingConfiguration.MaxCapacity,omitempty"`
	ServerlessSecondsUntilAutoPause *int32  `json:"ServerlessV2ScalingConfiguration.SecondsUntilAutoPause,omitempty"`
}

// XMLInstanceSettings is how InstanceSettings appear in a DB instance.
type XMLInstanceSettings struct {
	CACertificateIdentifier            *string             `xml:"CACertificateIdentifier,omitempty"`
	CharacterSetName                   *string             `xml:"CharacterSetName,omitempty"`
	DatabaseInsightsMode               *string             `xml:"DatabaseInsightsMode,omitempty"`
	DedicatedLogVolume                 *bool               `xml:"DedicatedLogVolume,omitempty"`
	EnabledCloudwatchLogsExports       *rdsapi.XMLLogTypes `xml:"EnabledCloudwatchLogsExports,omitempty"`
	EngineLifecycleSupport             *string             `xml:"EngineLifecycleSupport,omitempty"`
	IAMDatabaseAuthenticationEnabled   *bool               `xml:"IAMDatabaseAuthenticationEnabled,omitempty"`
	Iops                               *int32              `xml:"Iops,omitempty"`
	KmsKeyID                           *string             `xml:"KmsKeyId,omitempty"`
	LicenseModel                       *string             `xml:"LicenseModel,omitempty"`
	MaxAllocatedStorage                *int32              `xml:"MaxAllocatedStorage,omitempty"`
	MonitoringInterval                 *int32              `xml:"MonitoringInterval,omitempty"`
	MonitoringRoleArn                  *string             `xml:"MonitoringRoleArn,omitempty"`
	NcharCharacterSetName              *string             `xml:"NcharCharacterSetName,omitempty"`
	NetworkType                        *string             `xml:"NetworkType,omitempty"`
	PerformanceInsightsEnabled         *bool               `xml:"PerformanceInsightsEnabled,omitempty"`
	PerformanceInsightsKMSKeyID        *string             `xml:"PerformanceInsightsKMSKeyId,omitempty"`
	PerformanceInsightsRetentionPeriod *int32              `xml:"PerformanceInsightsRetentionPeriod,omitempty"`
	StorageThroughput                  *int32              `xml:"StorageThroughput,omitempty"`
	Timezone                           *string             `xml:"Timezone,omitempty"`
}

// XMLClusterSettings is how ClusterSettings appear in a DB cluster.
type XMLClusterSettings struct {
	AutoMinorVersionUpgrade            *bool                    `xml:"AutoMinorVersionUpgrade,omitempty"`
	BacktrackWindow                    *int64                   `xml:"BacktrackWindow,omitempty"`
	BackupRetentionPeriod              *int32                   `xml:"BackupRetentionPeriod,omitempty"`
	CharacterSetName                   *string                  `xml:"CharacterSetName,omitempty"`
	DatabaseInsightsMode               *string                  `xml:"DatabaseInsightsMode,omitempty"`
	DBClusterInstanceClass             *string                  `xml:"DBClusterInstanceClass,omitempty"`
	EnabledCloudwatchLogsExports       *rdsapi.XMLLogTypes      `xml:"EnabledCloudwatchLogsExports,omitempty"`
	EngineLifecycleSupport             *string                  `xml:"EngineLifecycleSupport,omitempty"`
	HTTPEndpointEnabled                *bool                    `xml:"HttpEndpointEnabled,omitempty"`
	IAMDatabaseAuthenticationEnabled   *bool                    `xml:"IAMDatabaseAuthenticationEnabled,omitempty"`
	Iops                               *int32                   `xml:"Iops,omitempty"`
	KmsKeyID                           *string                  `xml:"KmsKeyId,omitempty"`
	MonitoringInterval                 *int32                   `xml:"MonitoringInterval,omitempty"`
	MonitoringRoleArn                  *string                  `xml:"MonitoringRoleArn,omitempty"`
	NetworkType                        *string                  `xml:"NetworkType,omitempty"`
	PerformanceInsightsEnabled         *bool                    `xml:"PerformanceInsightsEnabled,omitempty"`
	PerformanceInsightsKMSKeyID        *string                  `xml:"PerformanceInsightsKMSKeyId,omitempty"`
	PerformanceInsightsRetentionPeriod *int32                   `xml:"PerformanceInsightsRetentionPeriod,omitempty"`
	PreferredBackupWindow              *string                  `xml:"PreferredBackupWindow,omitempty"`
	PreferredMaintenanceWindow         *string                  `xml:"PreferredMaintenanceWindow,omitempty"`
	PubliclyAccessible                 *bool                    `xml:"PubliclyAccessible,omitempty"`
	ServerlessV2ScalingConfiguration   *XMLServerlessV2Capacity `xml:"ServerlessV2ScalingConfiguration,omitempty"`
	StorageType                        *string                  `xml:"StorageType,omitempty"`
}

// XMLServerlessV2Capacity is the capacity range of an Aurora Serverless v2 DB
// cluster.
type XMLServerlessV2Capacity struct {
	MinCapacity           *string `xml:"MinCapacity,omitempty"`
	MaxCapacity           *string `xml:"MaxCapacity,omitempty"`
	SecondsUntilAutoPause *int32  `xml:"SecondsUntilAutoPause,omitempty"`
}

// DBCluster represents an RDS database cluster.
type DBCluster struct {
	DBClusterIdentifier string
	DBClusterArn        string
	Engine              string
	EngineVersion       string
	Status              string
	MasterUsername      string
	DatabaseName        string
	Endpoint            string
	ReaderEndpoint      string
	Port                int32
	AllocatedStorage    int32
	ClusterCreateTime   time.Time
	MultiAZ             bool
	AvailabilityZones   []string
	DBClusterMembers    []DBClusterMember
	DBSubnetGroupName   string
	VpcSecurityGroups   []VpcSecurityGroupMembership
	StorageEncrypted    bool
	DeletionProtection  bool
	Tags                []Tag
	EngineMode          string
	CopyTagsToSnapshot  bool

	// DBClusterParameterGroupName is the group the cluster names, which is
	// empty when it uses the default one of its engine.
	DBClusterParameterGroupName string
	DbClusterResourceID         string
	ClusterSettings
}

// DBSnapshot represents an RDS database snapshot.
type DBSnapshot struct {
	DBSnapshotIdentifier string
	DBSnapshotArn        string
	DBInstanceIdentifier string
	Engine               string
	EngineVersion        string
	Status               string
	SnapshotType         string
	SnapshotCreateTime   time.Time
	AllocatedStorage     int32
	Port                 int32
	AvailabilityZone     string
	MasterUsername       string
	StorageType          string
	Encrypted            bool
	Tags                 []Tag
	DbiResourceID        string
	// RestoreAccounts are the values of the "restore" attribute: the accounts
	// that may copy or restore the snapshot, or "all".
	RestoreAccounts []string
}

// DBClusterSnapshot represents a snapshot of an RDS database cluster.
type DBClusterSnapshot = rdsapi.ClusterSnapshot

// Endpoint represents a database endpoint.
type Endpoint struct {
	Address      string `json:"Address,omitempty"`
	Port         int32  `json:"Port,omitempty"`
	HostedZoneID string `json:"HostedZoneId,omitempty"`
}

// DBSubnetGroup represents a DB subnet group.
//
// VpcID and Subnets are snapshots taken from the VPC layer when the group is
// created or modified.
type DBSubnetGroup struct {
	DBSubnetGroupName        string   `json:"DBSubnetGroupName,omitempty"`
	DBSubnetGroupDescription string   `json:"DBSubnetGroupDescription,omitempty"`
	VpcID                    string   `json:"VpcId,omitempty"`
	SubnetGroupStatus        string   `json:"SubnetGroupStatus,omitempty"`
	DBSubnetGroupArn         string   `json:"DBSubnetGroupArn,omitempty"`
	Subnets                  []Subnet `json:"Subnets,omitempty"`
	SupportedNetworkTypes    []string `json:"SupportedNetworkTypes,omitempty"`
	Tags                     []Tag    `json:"Tags,omitempty"`
}

// DBParameterGroup represents a DB parameter group.
//
// Parameters holds only the parameters a caller has set; kumo has no catalog of
// engine parameters, so there are no defaults to report.
type DBParameterGroup struct {
	DBParameterGroupName   string      `json:"DBParameterGroupName,omitempty"`
	DBParameterGroupFamily string      `json:"DBParameterGroupFamily,omitempty"`
	Description            string      `json:"Description,omitempty"`
	DBParameterGroupArn    string      `json:"DBParameterGroupArn,omitempty"`
	Parameters             []Parameter `json:"Parameters,omitempty"`
	Tags                   []Tag       `json:"Tags,omitempty"`
}

// Parameter represents a parameter a caller has set on a DB parameter group.
type Parameter struct {
	ParameterName  string `json:"ParameterName,omitempty"`
	ParameterValue string `json:"ParameterValue"`
	ApplyMethod    string `json:"ApplyMethod,omitempty"`
}

// ParameterInput is a parameter in a Modify or Reset request. ParameterValue is
// a pointer so that an empty value can be told from a missing one.
type ParameterInput struct {
	ParameterName  string  `json:"ParameterName,omitempty"`
	ParameterValue *string `json:"ParameterValue,omitempty"`
	ApplyMethod    string  `json:"ApplyMethod,omitempty"`
}

// Subnet represents a subnet that belongs to a DB subnet group.
type Subnet struct {
	SubnetIdentifier       string `json:"SubnetIdentifier,omitempty"`
	SubnetAvailabilityZone string `json:"SubnetAvailabilityZone,omitempty"`
	SubnetStatus           string `json:"SubnetStatus,omitempty"`
}

// VpcSecurityGroupMembership represents a VPC security group membership.
type VpcSecurityGroupMembership struct {
	VpcSecurityGroupID string `json:"VpcSecurityGroupId,omitempty"`
	Status             string `json:"Status,omitempty"`
}

// DBParameterGroupStatus represents a DB parameter group status.
type DBParameterGroupStatus struct {
	DBParameterGroupName string `json:"DBParameterGroupName,omitempty"`
	ParameterApplyStatus string `json:"ParameterApplyStatus,omitempty"`
}

// DBClusterMember represents a member of a DB cluster.
type DBClusterMember = rdsapi.ClusterMember

// Tag represents a resource tag.
type Tag = rdsapi.Tag

// Request types.

// CreateDBInstanceInput represents the input for CreateDBInstance.
type CreateDBInstanceInput struct {
	DBInstanceIdentifier       string   `json:"DBInstanceIdentifier"`
	DBInstanceClass            string   `json:"DBInstanceClass"`
	Engine                     string   `json:"Engine"`
	EngineVersion              string   `json:"EngineVersion,omitempty"`
	MasterUsername             string   `json:"MasterUsername,omitempty"`
	MasterUserPassword         string   `json:"MasterUserPassword,omitempty"`
	DBName                     string   `json:"DBName,omitempty"`
	AllocatedStorage           int32    `json:"AllocatedStorage,omitempty"`
	StorageType                string   `json:"StorageType,omitempty"`
	MultiAZ                    bool     `json:"MultiAZ,omitempty"`
	AvailabilityZone           string   `json:"AvailabilityZone,omitempty"`
	DBSubnetGroupName          string   `json:"DBSubnetGroupName,omitempty"`
	DBParameterGroupName       string   `json:"DBParameterGroupName,omitempty"`
	VpcSecurityGroupIDs        []string `json:"VpcSecurityGroupIDs,omitempty"`
	BackupRetentionPeriod      *int32   `json:"BackupRetentionPeriod,omitempty"`
	PreferredBackupWindow      string   `json:"PreferredBackupWindow,omitempty"`
	PreferredMaintenanceWindow string   `json:"PreferredMaintenanceWindow,omitempty"`
	PubliclyAccessible         *bool    `json:"PubliclyAccessible,omitempty"`
	StorageEncrypted           bool     `json:"StorageEncrypted,omitempty"`
	DeletionProtection         bool     `json:"DeletionProtection,omitempty"`
	Tags                       []Tag    `json:"Tags,omitempty"`
	DBClusterIdentifier        string   `json:"DBClusterIdentifier,omitempty"`
	AutoMinorVersionUpgrade    *bool    `json:"AutoMinorVersionUpgrade,omitempty"`
	PromotionTier              *int32   `json:"PromotionTier,omitempty"`
	CopyTagsToSnapshot         bool     `json:"CopyTagsToSnapshot,omitempty"`
	Port                       *int32   `json:"Port,omitempty"`
	InstanceSettings
}

// CreateDBInstanceOutput represents the output for CreateDBInstance.
type CreateDBInstanceOutput struct {
	DBInstance *DBInstance `json:"DBInstance,omitempty"`
}

// DeleteDBInstanceInput represents the input for DeleteDBInstance.
type DeleteDBInstanceInput struct {
	DBInstanceIdentifier      string `json:"DBInstanceIdentifier"`
	SkipFinalSnapshot         bool   `json:"SkipFinalSnapshot,omitempty"`
	FinalDBSnapshotIdentifier string `json:"FinalDBSnapshotIdentifier,omitempty"`
	DeleteAutomatedBackups    bool   `json:"DeleteAutomatedBackups,omitempty"`
}

// DeleteDBInstanceOutput represents the output for DeleteDBInstance.
type DeleteDBInstanceOutput struct {
	DBInstance *DBInstance `json:"DBInstance,omitempty"`
}

// DescribeDBInstancesInput represents the input for DescribeDBInstances.
type DescribeDBInstancesInput struct {
	DBInstanceIdentifier string `json:"DBInstanceIdentifier,omitempty"`
	MaxRecords           int32  `json:"MaxRecords,omitempty"`
	Marker               string `json:"Marker,omitempty"`
}

// DescribeDBInstancesOutput represents the output for DescribeDBInstances.
type DescribeDBInstancesOutput struct {
	DBInstances []DBInstance `json:"DBInstances,omitempty"`
	Marker      string       `json:"Marker,omitempty"`
}

// ModifyDBInstanceInput represents the input for ModifyDBInstance.
type ModifyDBInstanceInput struct {
	DBInstanceIdentifier       string   `json:"DBInstanceIdentifier"`
	NewDBInstanceIdentifier    string   `json:"NewDBInstanceIdentifier,omitempty"`
	DBInstanceClass            string   `json:"DBInstanceClass,omitempty"`
	AllocatedStorage           int32    `json:"AllocatedStorage,omitempty"`
	MasterUserPassword         string   `json:"MasterUserPassword,omitempty"`
	BackupRetentionPeriod      *int32   `json:"BackupRetentionPeriod,omitempty"`
	PreferredBackupWindow      string   `json:"PreferredBackupWindow,omitempty"`
	PreferredMaintenanceWindow string   `json:"PreferredMaintenanceWindow,omitempty"`
	MultiAZ                    *bool    `json:"MultiAZ,omitempty"`
	EngineVersion              string   `json:"EngineVersion,omitempty"`
	StorageType                string   `json:"StorageType,omitempty"`
	PubliclyAccessible         *bool    `json:"PubliclyAccessible,omitempty"`
	DeletionProtection         *bool    `json:"DeletionProtection,omitempty"`
	ApplyImmediately           bool     `json:"ApplyImmediately,omitempty"`
	VpcSecurityGroupIDs        []string `json:"VpcSecurityGroupIDs,omitempty"`
	DBSubnetGroupName          string   `json:"DBSubnetGroupName,omitempty"`
	DBParameterGroupName       string   `json:"DBParameterGroupName,omitempty"`
	AutoMinorVersionUpgrade    *bool    `json:"AutoMinorVersionUpgrade,omitempty"`
	PromotionTier              *int32   `json:"PromotionTier,omitempty"`
	CopyTagsToSnapshot         *bool    `json:"CopyTagsToSnapshot,omitempty"`
	DBPortNumber               *int32   `json:"DBPortNumber,omitempty"`
	InstanceSettings

	CloudwatchLogsExportConfiguration *rdsapi.LogExports `json:"CloudwatchLogsExportConfiguration,omitempty"`
}

// ModifyDBInstanceOutput represents the output for ModifyDBInstance.
type ModifyDBInstanceOutput struct {
	DBInstance *DBInstance `json:"DBInstance,omitempty"`
}

// StartDBInstanceInput represents the input for StartDBInstance.
type StartDBInstanceInput struct {
	DBInstanceIdentifier string `json:"DBInstanceIdentifier"`
}

// StartDBInstanceOutput represents the output for StartDBInstance.
type StartDBInstanceOutput struct {
	DBInstance *DBInstance `json:"DBInstance,omitempty"`
}

// StopDBInstanceInput represents the input for StopDBInstance.
type StopDBInstanceInput struct {
	DBInstanceIdentifier string `json:"DBInstanceIdentifier"`
	DBSnapshotIdentifier string `json:"DBSnapshotIdentifier,omitempty"`
}

// StopDBInstanceOutput represents the output for StopDBInstance.
type StopDBInstanceOutput struct {
	DBInstance *DBInstance `json:"DBInstance,omitempty"`
}

// RebootDBInstanceInput represents the input for RebootDBInstance.
type RebootDBInstanceInput struct {
	DBInstanceIdentifier string `json:"DBInstanceIdentifier"`
	ForceFailover        bool   `json:"ForceFailover,omitempty"`
}

// CreateDBClusterInput represents the input for CreateDBCluster.
type CreateDBClusterInput struct {
	DBClusterIdentifier string   `json:"DBClusterIdentifier"`
	Engine              string   `json:"Engine"`
	EngineVersion       string   `json:"EngineVersion,omitempty"`
	MasterUsername      string   `json:"MasterUsername,omitempty"`
	MasterUserPassword  string   `json:"MasterUserPassword,omitempty"`
	DatabaseName        string   `json:"DatabaseName,omitempty"`
	Port                *int32   `json:"Port,omitempty"`
	AllocatedStorage    int32    `json:"AllocatedStorage,omitempty"`
	AvailabilityZones   []string `json:"AvailabilityZones,omitempty"`
	DBSubnetGroupName   string   `json:"DBSubnetGroupName,omitempty"`
	VpcSecurityGroupIDs []string `json:"VpcSecurityGroupIDs,omitempty"`
	StorageEncrypted    bool     `json:"StorageEncrypted,omitempty"`
	DeletionProtection  bool     `json:"DeletionProtection,omitempty"`
	Tags                []Tag    `json:"Tags,omitempty"`
	EngineMode          string   `json:"EngineMode,omitempty"`
	CopyTagsToSnapshot  bool     `json:"CopyTagsToSnapshot,omitempty"`
	ClusterSettings

	DBClusterParameterGroupName string `json:"DBClusterParameterGroupName,omitempty"`
}

// CreateDBClusterOutput represents the output for CreateDBCluster.
type CreateDBClusterOutput struct {
	DBCluster *DBCluster `json:"DBCluster,omitempty"`
}

// DeleteDBClusterInput represents the input for DeleteDBCluster.
type DeleteDBClusterInput struct {
	DBClusterIdentifier       string `json:"DBClusterIdentifier"`
	SkipFinalSnapshot         bool   `json:"SkipFinalSnapshot,omitempty"`
	FinalDBSnapshotIdentifier string `json:"FinalDBSnapshotIdentifier,omitempty"`
	DeleteDBInstances         bool   `json:"DeleteDBInstances,omitempty"`
}

// DeleteDBClusterOutput represents the output for DeleteDBCluster.
type DeleteDBClusterOutput struct {
	DBCluster *DBCluster `json:"DBCluster,omitempty"`
}

// DescribeDBClustersInput represents the input for DescribeDBClusters.
type DescribeDBClustersInput struct {
	DBClusterIdentifier string `json:"DBClusterIdentifier,omitempty"`
	MaxRecords          int32  `json:"MaxRecords,omitempty"`
	Marker              string `json:"Marker,omitempty"`
}

// DescribeDBClustersOutput represents the output for DescribeDBClusters.
type DescribeDBClustersOutput struct {
	DBClusters []DBCluster `json:"DBClusters,omitempty"`
	Marker     string      `json:"Marker,omitempty"`
}

// ModifyDBClusterInput represents the input for ModifyDBCluster.
type ModifyDBClusterInput struct {
	DBClusterIdentifier    string   `json:"DBClusterIdentifier"`
	NewDBClusterIdentifier string   `json:"NewDBClusterIdentifier,omitempty"`
	EngineVersion          string   `json:"EngineVersion,omitempty"`
	MasterUserPassword     string   `json:"MasterUserPassword,omitempty"`
	Port                   *int32   `json:"Port,omitempty"`
	DeletionProtection     *bool    `json:"DeletionProtection,omitempty"`
	VpcSecurityGroupIDs    []string `json:"VpcSecurityGroupIDs,omitempty"`
	ApplyImmediately       bool     `json:"ApplyImmediately,omitempty"`
	CopyTagsToSnapshot     *bool    `json:"CopyTagsToSnapshot,omitempty"`
	AllocatedStorage       int32    `json:"AllocatedStorage,omitempty"`
	ClusterSettings

	CloudwatchLogsExportConfiguration *rdsapi.LogExports `json:"CloudwatchLogsExportConfiguration,omitempty"`
	DBClusterParameterGroupName       string             `json:"DBClusterParameterGroupName,omitempty"`
}

// CreateDBSubnetGroupInput represents the input for CreateDBSubnetGroup.
type CreateDBSubnetGroupInput struct {
	DBSubnetGroupName        string   `json:"DBSubnetGroupName"`
	DBSubnetGroupDescription string   `json:"DBSubnetGroupDescription"`
	SubnetIDs                []string `json:"SubnetIds"`
	Tags                     []Tag    `json:"Tags,omitempty"`
}

// ModifyDBSubnetGroupInput represents the input for ModifyDBSubnetGroup.
type ModifyDBSubnetGroupInput struct {
	DBSubnetGroupName        string   `json:"DBSubnetGroupName"`
	DBSubnetGroupDescription string   `json:"DBSubnetGroupDescription,omitempty"`
	SubnetIDs                []string `json:"SubnetIds"`
}

// DeleteDBSubnetGroupInput represents the input for DeleteDBSubnetGroup.
type DeleteDBSubnetGroupInput struct {
	DBSubnetGroupName string `json:"DBSubnetGroupName"`
}

// DescribeDBSubnetGroupsInput represents the input for DescribeDBSubnetGroups.
type DescribeDBSubnetGroupsInput struct {
	DBSubnetGroupName string `json:"DBSubnetGroupName,omitempty"`
	MaxRecords        *int32 `json:"MaxRecords,omitempty"`
	Marker            string `json:"Marker,omitempty"`
}

// CreateDBParameterGroupInput represents the input for CreateDBParameterGroup.
type CreateDBParameterGroupInput struct {
	DBParameterGroupName   string `json:"DBParameterGroupName"`
	DBParameterGroupFamily string `json:"DBParameterGroupFamily"`
	Description            string `json:"Description"`
	Tags                   []Tag  `json:"Tags,omitempty"`
}

// DescribeDBParameterGroupsInput represents the input for DescribeDBParameterGroups.
type DescribeDBParameterGroupsInput struct {
	DBParameterGroupName string `json:"DBParameterGroupName,omitempty"`
	MaxRecords           *int32 `json:"MaxRecords,omitempty"`
	Marker               string `json:"Marker,omitempty"`
}

// ModifyDBParameterGroupInput represents the input for ModifyDBParameterGroup.
type ModifyDBParameterGroupInput struct {
	DBParameterGroupName string           `json:"DBParameterGroupName"`
	Parameters           []ParameterInput `json:"Parameters"`
}

// ResetDBParameterGroupInput represents the input for ResetDBParameterGroup.
type ResetDBParameterGroupInput struct {
	DBParameterGroupName string           `json:"DBParameterGroupName"`
	ResetAllParameters   *bool            `json:"ResetAllParameters,omitempty"`
	Parameters           []ParameterInput `json:"Parameters,omitempty"`
}

// DBClusterParameterGroup represents a DB cluster parameter group.
type DBClusterParameterGroup struct {
	DBClusterParameterGroupName string      `json:"DBClusterParameterGroupName,omitempty"`
	DBParameterGroupFamily      string      `json:"DBParameterGroupFamily,omitempty"`
	Description                 string      `json:"Description,omitempty"`
	DBClusterParameterGroupArn  string      `json:"DBClusterParameterGroupArn,omitempty"`
	Parameters                  []Parameter `json:"Parameters,omitempty"`
	Tags                        []Tag       `json:"Tags,omitempty"`
}

// CreateDBClusterParameterGroupInput represents the input for
// CreateDBClusterParameterGroup.
type CreateDBClusterParameterGroupInput struct {
	DBClusterParameterGroupName string `json:"DBClusterParameterGroupName"`
	DBParameterGroupFamily      string `json:"DBParameterGroupFamily"`
	Description                 string `json:"Description"`
	Tags                        []Tag  `json:"Tags,omitempty"`
}

// DescribeDBClusterParameterGroupsInput represents the input for
// DescribeDBClusterParameterGroups.
type DescribeDBClusterParameterGroupsInput struct {
	DBClusterParameterGroupName string `json:"DBClusterParameterGroupName,omitempty"`
	MaxRecords                  *int32 `json:"MaxRecords,omitempty"`
	Marker                      string `json:"Marker,omitempty"`
}

// ModifyDBClusterParameterGroupInput represents the input for
// ModifyDBClusterParameterGroup.
type ModifyDBClusterParameterGroupInput struct {
	DBClusterParameterGroupName string           `json:"DBClusterParameterGroupName"`
	Parameters                  []ParameterInput `json:"Parameters"`
}

// ResetDBClusterParameterGroupInput represents the input for
// ResetDBClusterParameterGroup.
type ResetDBClusterParameterGroupInput struct {
	DBClusterParameterGroupName string           `json:"DBClusterParameterGroupName"`
	ResetAllParameters          *bool            `json:"ResetAllParameters,omitempty"`
	Parameters                  []ParameterInput `json:"Parameters,omitempty"`
}

// DeleteDBClusterParameterGroupInput represents the input for
// DeleteDBClusterParameterGroup.
type DeleteDBClusterParameterGroupInput struct {
	DBClusterParameterGroupName string `json:"DBClusterParameterGroupName"`
}

// DescribeDBClusterParametersInput represents the input for
// DescribeDBClusterParameters.
type DescribeDBClusterParametersInput struct {
	DBClusterParameterGroupName string `json:"DBClusterParameterGroupName"`
	Source                      string `json:"Source,omitempty"`
	MaxRecords                  *int32 `json:"MaxRecords,omitempty"`
	Marker                      string `json:"Marker,omitempty"`
}

// DeleteDBParameterGroupInput represents the input for DeleteDBParameterGroup.
type DeleteDBParameterGroupInput struct {
	DBParameterGroupName string `json:"DBParameterGroupName"`
}

// DescribeDBParametersInput represents the input for DescribeDBParameters.
type DescribeDBParametersInput struct {
	DBParameterGroupName string `json:"DBParameterGroupName"`
	Source               string `json:"Source,omitempty"`
	MaxRecords           *int32 `json:"MaxRecords,omitempty"`
	Marker               string `json:"Marker,omitempty"`
}

// ListTagsForResourceInput represents the input for ListTagsForResource.
type ListTagsForResourceInput struct {
	ResourceName string `json:"ResourceName"`
}

// AddTagsToResourceInput represents the input for AddTagsToResource.
type AddTagsToResourceInput struct {
	ResourceName string `json:"ResourceName"`
	Tags         []Tag  `json:"Tags"`
}

// RemoveTagsFromResourceInput represents the input for RemoveTagsFromResource.
type RemoveTagsFromResourceInput struct {
	ResourceName string   `json:"ResourceName"`
	TagKeys      []string `json:"TagKeys"`
}

// CreateDBSnapshotInput represents the input for CreateDBSnapshot.
type CreateDBSnapshotInput struct {
	DBSnapshotIdentifier string `json:"DBSnapshotIdentifier"`
	DBInstanceIdentifier string `json:"DBInstanceIdentifier"`
	Tags                 []Tag  `json:"Tags,omitempty"`
}

// CreateDBSnapshotOutput represents the output for CreateDBSnapshot.
type CreateDBSnapshotOutput struct {
	DBSnapshot *DBSnapshot `json:"DBSnapshot,omitempty"`
}

// DeleteDBSnapshotInput represents the input for DeleteDBSnapshot.
type DeleteDBSnapshotInput struct {
	DBSnapshotIdentifier string `json:"DBSnapshotIdentifier"`
}

// DescribeDBSnapshotAttributesInput represents the input for
// DescribeDBSnapshotAttributes.
type DescribeDBSnapshotAttributesInput struct {
	DBSnapshotIdentifier string `json:"DBSnapshotIdentifier"`
}

// ModifyDBSnapshotAttributeInput represents the input for
// ModifyDBSnapshotAttribute.
type ModifyDBSnapshotAttributeInput struct {
	DBSnapshotIdentifier string   `json:"DBSnapshotIdentifier"`
	AttributeName        string   `json:"AttributeName"`
	ValuesToAdd          []string `json:"ValuesToAdd,omitempty"`
	ValuesToRemove       []string `json:"ValuesToRemove,omitempty"`
}

// DeleteDBSnapshotOutput represents the output for DeleteDBSnapshot.
type DeleteDBSnapshotOutput struct {
	DBSnapshot *DBSnapshot `json:"DBSnapshot,omitempty"`
}

// DescribeDBSnapshotsInput represents the input for DescribeDBSnapshots.
type DescribeDBSnapshotsInput struct {
	DBSnapshotIdentifier string `json:"DBSnapshotIdentifier,omitempty"`
	DBInstanceIdentifier string `json:"DBInstanceIdentifier,omitempty"`
	DbiResourceID        string `json:"DbiResourceId,omitempty"`
	SnapshotType         string `json:"SnapshotType,omitempty"`
	MaxRecords           *int32 `json:"MaxRecords,omitempty"`
	Marker               string `json:"Marker,omitempty"`
}

// Error types.

// Error represents an RDS error.
type Error = service.CodedError

// ErrorResponse represents an RDS error response.
type ErrorResponse struct {
	Type    string `json:"__type"`
	Message string `json:"message"`
}

// Error codes are the wire codes AWS sends. They differ from the SDK shape
// names for some errors, for example DBInstanceNotFound for
// DBInstanceNotFoundFault, and clients such as the AWS SDK and Terraform match
// on them.
const (
	errDBInstanceNotFound          = "DBInstanceNotFound"
	errDBInstanceAlreadyExists     = "DBInstanceAlreadyExists"
	errDBClusterNotFound           = "DBClusterNotFoundFault"
	errDBClusterAlreadyExists      = "DBClusterAlreadyExistsFault"
	errDBSnapshotNotFound          = "DBSnapshotNotFound"
	errDBSnapshotAlreadyExists     = "DBSnapshotAlreadyExists"
	errSharedSnapshotQuotaExceeded = "SharedSnapshotQuotaExceeded"
	errInvalidDBInstanceState      = "InvalidDBInstanceState"
	errInvalidDBClusterState       = "InvalidDBClusterStateFault"
	errInvalidParameterValue       = "InvalidParameterValue"
	errInvalidParameterCombination = "InvalidParameterCombination"
	errMissingParameter            = "MissingParameter"
	errInternalFailure             = "InternalFailure"

	errDBSubnetGroupAlreadyExists   = "DBSubnetGroupAlreadyExists"
	errDBSubnetGroupNotFound        = "DBSubnetGroupNotFoundFault"
	errDBSubnetGroupDoesNotCoverAZs = "DBSubnetGroupDoesNotCoverEnoughAZs"
	errInvalidSubnet                = "InvalidSubnet"
	errInvalidDBSubnetGroupState    = "InvalidDBSubnetGroupStateFault"

	errDBParameterGroupAlreadyExists = "DBParameterGroupAlreadyExists"
	errDBParameterGroupNotFound      = "DBParameterGroupNotFound"
	errInvalidDBParameterGroupState  = "InvalidDBParameterGroupState"
)

// DB instance states.
const (
	DBInstanceStatusAvailable = "available"
	DBInstanceStatusCreating  = "creating"
	DBInstanceStatusDeleting  = "deleting"
	DBInstanceStatusStopped   = "stopped"
	DBInstanceStatusStopping  = "stopping"
	DBInstanceStatusStarting  = "starting"
	DBInstanceStatusModifying = "modifying"
)

// DB cluster states.
const (
	DBClusterStatusAvailable = "available"
	DBClusterStatusCreating  = "creating"
	DBClusterStatusDeleting  = "deleting"
	DBClusterStatusStopped   = "stopped"
)

// engineModeProvisioned is the engine mode of a DB cluster created without one.
const engineModeProvisioned = "provisioned"

// DB subnet group constants.
const (
	// reservedDBSubnetGroupName is the name AWS reserves for the default group.
	reservedDBSubnetGroupName = "default"
	// maxSubnetGroupNameLength is the longest DB subnet group name AWS accepts.
	maxSubnetGroupNameLength = 255
	// minSubnetGroupAZs is the number of distinct AZs a subnet group must cover.
	minSubnetGroupAZs = 2

	subnetGroupStatusComplete = "Complete"
	subnetStatusActive        = "Active"
	networkTypeIPv4           = "IPV4"
)

// DB parameter group constants.
const (
	// maxParameterGroupNameLength is the longest DB parameter group name AWS accepts.
	maxParameterGroupNameLength = 255
	// maxParametersPerRequest is the most parameters Modify and Reset accept in one request.
	maxParametersPerRequest = 20
	// defaultParameterGroupPrefix starts the names of the groups AWS creates
	// for each engine family; callers cannot create, modify or delete them.
	defaultParameterGroupPrefix = "default."

	applyMethodImmediate     = "immediate"
	applyMethodPendingReboot = "pending-reboot"

	parameterSourceUser          = "user"
	parameterSourceSystem        = "system"
	parameterSourceEngineDefault = "engine-default"

	// parameterApplyTypeDynamic is reported for every parameter because kumo has
	// no catalog to tell dynamic from static parameters.
	parameterApplyTypeDynamic = "dynamic"

	parameterApplyStatusInSync = "in-sync"
)

// ARN resource types.
const (
	arnTypeInstance        = "db"
	arnTypeCluster         = "cluster"
	arnTypeSnapshot        = "snapshot"
	arnTypeClusterSnapshot = rdsapi.ARNTypeClusterSnapshot
	arnTypeSubnetGroup     = "subgrp"
	arnTypeParamGroup      = "pg"

	arnTypeClusterParamGroup = "cluster-pg"
)

// DB snapshot states.
const (
	DBSnapshotStatusAvailable = "available"
	DBSnapshotStatusCreating  = "creating"
)

// snapshotTypeManual is the type of the snapshots a caller asks for, which
// includes the final snapshot of a delete.
const snapshotTypeManual = "manual"
