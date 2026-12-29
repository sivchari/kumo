package rds

import (
	"cmp"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"github.com/sivchari/kumo/internal/service/rdsapi"
)

const (
	engineMySQL    = "mysql"
	engineMariaDB  = "mariadb"
	enginePostgres = "postgres"

	// The storage types AWS gives what names none. An Aurora DB cluster does
	// not report storageTypeAurora, though its instances do.
	storageTypeAurora          = "aurora"
	storageTypeProvisionedIOPS = "io1"
	storageTypeGeneralPurpose  = "gp3"

	extendedSupport = "open-source-rds-extended-support"

	// performanceInsightsRetention is in days.
	performanceInsightsRetention int32 = 7

	maxInstanceBackupRetention int32 = 35
)

// licenseModels maps the engines that have one license model to it.
var licenseModels = map[string]string{
	engineMySQL:    "general-public-license",
	engineMariaDB:  "general-public-license",
	enginePostgres: "postgresql-license",
}

func isAurora(engine string) bool {
	return strings.HasPrefix(engine, auroraEnginePrefix)
}

// hasExtendedSupport reports whether AWS sells Extended Support for engine.
func hasExtendedSupport(engine string) bool {
	return isAurora(engine) || engine == engineMySQL || engine == enginePostgres
}

// checkBackupRetention returns an InvalidParameterValue error if days is not
// how long a DB instance can keep its backups, where 0 keeps none.
func checkBackupRetention(days *int32) error {
	if err := rdsapi.CheckRange("BackupRetentionPeriod", days, 0, maxInstanceBackupRetention); err != nil {
		return fmt.Errorf("failed to check the backup retention period: %w", err)
	}

	return nil
}

// positive returns value unless it is 0, which clients send for a setting they
// leave alone.
func positive(value *int32) *int32 {
	if value != nil && *value == 0 {
		return nil
	}

	return value
}

// merge replaces the settings of s that update sets.
func (s *InstanceSettings) merge(update *InstanceSettings) {
	set := *update
	set.Iops = positive(set.Iops)
	set.StorageThroughput = positive(set.StorageThroughput)
	set.PerformanceInsightsRetentionPeriod = positive(set.PerformanceInsightsRetentionPeriod)
	rdsapi.MergeSet(s, &set)
}

// applyDefaults sets what AWS gives a DB instance of engine that names none
// itself.
func (s *InstanceSettings) applyDefaults(engine string) {
	s.DedicatedLogVolume = cmp.Or(s.DedicatedLogVolume, new(false))
	s.EnableIAMDatabaseAuthentication = cmp.Or(s.EnableIAMDatabaseAuthentication, new(false))
	s.EnablePerformanceInsights = cmp.Or(s.EnablePerformanceInsights, new(false))
	s.MonitoringInterval = cmp.Or(s.MonitoringInterval, new(int32(0)))

	if model, known := licenseModels[engine]; known {
		s.LicenseModel = cmp.Or(s.LicenseModel, new(model))
	}

	if hasExtendedSupport(engine) {
		s.EngineLifecycleSupport = cmp.Or(s.EngineLifecycleSupport, new(extendedSupport))
	}

	if *s.EnablePerformanceInsights {
		s.PerformanceInsightsRetentionPeriod = cmp.Or(s.PerformanceInsightsRetentionPeriod, new(performanceInsightsRetention))
	}
}

// xml returns how s appears in a DB instance.
func (s *InstanceSettings) xml() XMLInstanceSettings {
	settings := XMLInstanceSettings{
		CACertificateIdentifier:            s.CACertificateIdentifier,
		CharacterSetName:                   s.CharacterSetName,
		DatabaseInsightsMode:               s.DatabaseInsightsMode,
		DedicatedLogVolume:                 s.DedicatedLogVolume,
		EngineLifecycleSupport:             s.EngineLifecycleSupport,
		IAMDatabaseAuthenticationEnabled:   s.EnableIAMDatabaseAuthentication,
		Iops:                               s.Iops,
		KmsKeyID:                           s.KmsKeyID,
		LicenseModel:                       s.LicenseModel,
		MaxAllocatedStorage:                s.MaxAllocatedStorage,
		MonitoringInterval:                 s.MonitoringInterval,
		MonitoringRoleArn:                  s.MonitoringRoleArn,
		NcharCharacterSetName:              s.NcharCharacterSetName,
		NetworkType:                        s.NetworkType,
		PerformanceInsightsEnabled:         s.EnablePerformanceInsights,
		PerformanceInsightsKMSKeyID:        s.PerformanceInsightsKMSKeyID,
		PerformanceInsightsRetentionPeriod: s.PerformanceInsightsRetentionPeriod,
		StorageThroughput:                  s.StorageThroughput,
		Timezone:                           s.Timezone,
	}

	if len(s.EnableCloudwatchLogsExports) > 0 {
		settings.EnabledCloudwatchLogsExports = &rdsapi.XMLLogTypes{Items: s.EnableCloudwatchLogsExports}
	}

	return settings
}

// merge replaces the settings of s that update sets.
func (s *ClusterSettings) merge(update *ClusterSettings) {
	set := *update
	set.Iops = positive(set.Iops)
	set.PerformanceInsightsRetentionPeriod = positive(set.PerformanceInsightsRetentionPeriod)

	if set.PreferredMaintenanceWindow != nil {
		set.PreferredMaintenanceWindow = new(strings.ToLower(*set.PreferredMaintenanceWindow))
	}

	rdsapi.MergeSet(s, &set)
}

// applyDefaults sets what AWS gives a DB cluster of engine that names none
// itself. A cluster of another engine than Aurora is a Multi-AZ one.
func (s *ClusterSettings) applyDefaults(engine string) {
	s.AutoMinorVersionUpgrade = cmp.Or(s.AutoMinorVersionUpgrade, new(true))
	s.BackupRetentionPeriod = cmp.Or(s.BackupRetentionPeriod, new(rdsapi.DefaultBackupRetention))
	s.PreferredBackupWindow = cmp.Or(s.PreferredBackupWindow, new(rdsapi.DefaultDailyWindow))
	s.PreferredMaintenanceWindow = cmp.Or(s.PreferredMaintenanceWindow, new(rdsapi.DefaultWeeklyWindow))
	s.EnableHTTPEndpoint = cmp.Or(s.EnableHTTPEndpoint, new(false))
	s.EnableIAMDatabaseAuthentication = cmp.Or(s.EnableIAMDatabaseAuthentication, new(false))
	s.EnablePerformanceInsights = cmp.Or(s.EnablePerformanceInsights, new(false))
	s.MonitoringInterval = cmp.Or(s.MonitoringInterval, new(int32(0)))

	if hasExtendedSupport(engine) {
		s.EngineLifecycleSupport = cmp.Or(s.EngineLifecycleSupport, new(extendedSupport))
	}

	if !isAurora(engine) {
		s.StorageType = cmp.Or(s.StorageType, new(storageTypeProvisionedIOPS))
	}

	if *s.EnablePerformanceInsights {
		s.PerformanceInsightsRetentionPeriod = cmp.Or(s.PerformanceInsightsRetentionPeriod, new(performanceInsightsRetention))
	}
}

// xml returns how s appears in a DB cluster.
func (s *ClusterSettings) xml() XMLClusterSettings {
	settings := XMLClusterSettings{
		AutoMinorVersionUpgrade:            s.AutoMinorVersionUpgrade,
		BacktrackWindow:                    s.BacktrackWindow,
		BackupRetentionPeriod:              s.BackupRetentionPeriod,
		CharacterSetName:                   s.CharacterSetName,
		DatabaseInsightsMode:               s.DatabaseInsightsMode,
		DBClusterInstanceClass:             s.DBClusterInstanceClass,
		EngineLifecycleSupport:             s.EngineLifecycleSupport,
		HTTPEndpointEnabled:                s.EnableHTTPEndpoint,
		IAMDatabaseAuthenticationEnabled:   s.EnableIAMDatabaseAuthentication,
		Iops:                               s.Iops,
		KmsKeyID:                           s.KmsKeyID,
		MonitoringInterval:                 s.MonitoringInterval,
		MonitoringRoleArn:                  s.MonitoringRoleArn,
		NetworkType:                        s.NetworkType,
		PerformanceInsightsEnabled:         s.EnablePerformanceInsights,
		PerformanceInsightsKMSKeyID:        s.PerformanceInsightsKMSKeyID,
		PerformanceInsightsRetentionPeriod: s.PerformanceInsightsRetentionPeriod,
		PreferredBackupWindow:              s.PreferredBackupWindow,
		PreferredMaintenanceWindow:         s.PreferredMaintenanceWindow,
		PubliclyAccessible:                 s.PubliclyAccessible,
		StorageType:                        s.StorageType,
	}

	if s.StorageType != nil && *s.StorageType == storageTypeAurora {
		settings.StorageType = nil
	}

	if len(s.EnableCloudwatchLogsExports) > 0 {
		settings.EnabledCloudwatchLogsExports = &rdsapi.XMLLogTypes{Items: s.EnableCloudwatchLogsExports}
	}

	if s.ServerlessMinCapacity != nil || s.ServerlessMaxCapacity != nil {
		settings.ServerlessV2ScalingConfiguration = &XMLServerlessV2Capacity{
			MinCapacity:           s.ServerlessMinCapacity,
			MaxCapacity:           s.ServerlessMaxCapacity,
			SecondsUntilAutoPause: s.ServerlessSecondsUntilAutoPause,
		}
	}

	return settings
}

// clusterResourceID returns the DbClusterResourceId of cluster, deriving one
// from the ARN for data saved by earlier versions, which has none.
func clusterResourceID(cluster *DBCluster) string {
	derived := uuid.NewSHA1(uuid.NameSpaceURL, []byte(cluster.DBClusterArn))

	return cmp.Or(cluster.DbClusterResourceID, rdsapi.ResourceID(rdsapi.ClusterResourceIDPrefix, derived))
}
