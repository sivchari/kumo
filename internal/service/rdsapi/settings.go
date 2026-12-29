package rdsapi

import (
	"cmp"
	"reflect"
	"slices"
	"strings"
)

// StatusInSync is the status of a parameter group that is applied.
const StatusInSync = "in-sync"

// statusActive is the status of a VPC security group in use.
const statusActive = "active"

// ClusterSettings are the settings of a DB cluster that kumo only reports back,
// named after the request parameters. A field is nil until a request sets it,
// and is then left out of the responses.
type ClusterSettings struct {
	AvailabilityZones               []string
	BackupRetentionPeriod           *int32
	CopyTagsToSnapshot              *bool
	DBClusterParameterGroupName     *string
	DBSubnetGroupName               *string
	EnableCloudwatchLogsExports     []string
	EnableIAMDatabaseAuthentication *bool
	KmsKeyID                        *string
	NetworkType                     *string
	PreferredBackupWindow           *string
	PreferredMaintenanceWindow      *string
	StorageType                     *string
	VpcSecurityGroupIDs             []string
}

// Merge replaces the settings of s that update sets. The names of groups are
// kept in lowercase, as AWS stores them.
func (s *ClusterSettings) Merge(update *ClusterSettings) {
	set := *update
	set.DBClusterParameterGroupName = lowercase(update.DBClusterParameterGroupName)
	set.DBSubnetGroupName = lowercase(update.DBSubnetGroupName)
	set.PreferredMaintenanceWindow = lowercase(update.PreferredMaintenanceWindow)
	MergeSet(s, &set)
}

// ApplyDefaults sets what AWS gives a DB cluster that names none itself.
func (s *ClusterSettings) ApplyDefaults() {
	s.BackupRetentionPeriod = cmp.Or(s.BackupRetentionPeriod, new(DefaultBackupRetention))
	s.PreferredBackupWindow = cmp.Or(s.PreferredBackupWindow, new(DefaultDailyWindow))
	s.PreferredMaintenanceWindow = cmp.Or(s.PreferredMaintenanceWindow, new(DefaultWeeklyWindow))
}

// lowercase returns a lowercase copy of name, or nil if it is not set.
func lowercase(name *string) *string {
	if name == nil {
		return nil
	}

	lower := strings.ToLower(*name)

	return &lower
}

// XML returns how s appears in a DB cluster.
func (s *ClusterSettings) XML() XMLClusterSettings {
	settings := XMLClusterSettings{
		BackupRetentionPeriod:            s.BackupRetentionPeriod,
		CopyTagsToSnapshot:               s.CopyTagsToSnapshot,
		DBClusterParameterGroup:          s.DBClusterParameterGroupName,
		DBSubnetGroup:                    s.DBSubnetGroupName,
		IAMDatabaseAuthenticationEnabled: s.EnableIAMDatabaseAuthentication,
		KmsKeyID:                         s.KmsKeyID,
		NetworkType:                      s.NetworkType,
		PreferredBackupWindow:            s.PreferredBackupWindow,
		PreferredMaintenanceWindow:       s.PreferredMaintenanceWindow,
		StorageType:                      s.StorageType,
	}

	if s.AvailabilityZones != nil {
		settings.AvailabilityZones = &XMLAvailabilityZones{Items: s.AvailabilityZones}
	}

	if s.EnableCloudwatchLogsExports != nil {
		settings.EnabledCloudwatchLogsExports = &XMLLogTypes{Items: s.EnableCloudwatchLogsExports}
	}

	if s.VpcSecurityGroupIDs != nil {
		groups := &XMLVpcSecurityGroups{}
		for _, id := range s.VpcSecurityGroupIDs {
			groups.Items = append(groups.Items, XMLVpcSecurityGroup{VpcSecurityGroupID: id, Status: statusActive})
		}

		settings.VpcSecurityGroups = groups
	}

	return settings
}

// XMLClusterSettings is how ClusterSettings appear in a DB cluster. Lists have
// a type of their own because encoding/xml writes the parent of an "a>b" path
// even when there is nothing to put in it.
type XMLClusterSettings struct {
	AvailabilityZones                *XMLAvailabilityZones `xml:"AvailabilityZones,omitempty"`
	BackupRetentionPeriod            *int32                `xml:"BackupRetentionPeriod,omitempty"`
	CopyTagsToSnapshot               *bool                 `xml:"CopyTagsToSnapshot,omitempty"`
	DBClusterParameterGroup          *string               `xml:"DBClusterParameterGroup,omitempty"`
	DBSubnetGroup                    *string               `xml:"DBSubnetGroup,omitempty"`
	EnabledCloudwatchLogsExports     *XMLLogTypes          `xml:"EnabledCloudwatchLogsExports,omitempty"`
	IAMDatabaseAuthenticationEnabled *bool                 `xml:"IAMDatabaseAuthenticationEnabled,omitempty"`
	KmsKeyID                         *string               `xml:"KmsKeyId,omitempty"`
	NetworkType                      *string               `xml:"NetworkType,omitempty"`
	PreferredBackupWindow            *string               `xml:"PreferredBackupWindow,omitempty"`
	PreferredMaintenanceWindow       *string               `xml:"PreferredMaintenanceWindow,omitempty"`
	StorageType                      *string               `xml:"StorageType,omitempty"`
	VpcSecurityGroups                *XMLVpcSecurityGroups `xml:"VpcSecurityGroups,omitempty"`
}

// XMLAvailabilityZones is the list of availability zones of a DB cluster.
type XMLAvailabilityZones struct {
	Items []string `xml:"AvailabilityZone"`
}

// XMLLogTypes is the list of log types a DB cluster exports.
type XMLLogTypes struct {
	Items []string `xml:"member"`
}

// XMLVpcSecurityGroups is the list of VPC security groups of a DB cluster.
type XMLVpcSecurityGroups struct {
	Items []XMLVpcSecurityGroup `xml:"VpcSecurityGroupMembership"`
}

// XMLVpcSecurityGroup is a VPC security group of a DB cluster.
type XMLVpcSecurityGroup struct {
	VpcSecurityGroupID string `xml:"VpcSecurityGroupId"`
	Status             string `xml:"Status"`
}

// LogExports are the changes ModifyDBCluster makes to the exported log types.
type LogExports struct {
	EnableLogTypes  []string
	DisableLogTypes []string
}

// Apply returns the log types exported once e is applied to current, which is
// left as it is. A nil e changes nothing.
func (e *LogExports) Apply(current []string) []string {
	if e == nil {
		return current
	}

	exports := slices.DeleteFunc(slices.Clone(current), func(t string) bool { return slices.Contains(e.DisableLogTypes, t) })

	for _, t := range withoutEmpty(e.EnableLogTypes) {
		if !slices.Contains(exports, t) {
			exports = append(exports, t)
		}
	}

	return exports
}

// InstanceSettings are the settings of a DB instance that kumo only reports
// back, named after the request parameters. A field is nil until a request sets
// it, and is then left out of the responses.
type InstanceSettings struct {
	AutoMinorVersionUpgrade    *bool
	AvailabilityZone           *string
	CACertificateIdentifier    *string
	CopyTagsToSnapshot         *bool
	DBParameterGroupName       *string
	DBSubnetGroupName          *string
	PreferredBackupWindow      *string
	PreferredMaintenanceWindow *string
	PromotionTier              *int32
	PubliclyAccessible         *bool
}

// Merge replaces the settings of s that update sets. The names of groups are
// kept in lowercase, as AWS stores them.
func (s *InstanceSettings) Merge(update *InstanceSettings) {
	set := *update
	set.DBParameterGroupName = lowercase(update.DBParameterGroupName)
	set.DBSubnetGroupName = lowercase(update.DBSubnetGroupName)
	set.PreferredMaintenanceWindow = lowercase(update.PreferredMaintenanceWindow)
	MergeSet(s, &set)
}

// XML returns how s appears in a DB instance.
func (s *InstanceSettings) XML() XMLInstanceSettings {
	settings := XMLInstanceSettings{
		AutoMinorVersionUpgrade:    s.AutoMinorVersionUpgrade,
		AvailabilityZone:           s.AvailabilityZone,
		CACertificateIdentifier:    s.CACertificateIdentifier,
		CopyTagsToSnapshot:         s.CopyTagsToSnapshot,
		PreferredBackupWindow:      s.PreferredBackupWindow,
		PreferredMaintenanceWindow: s.PreferredMaintenanceWindow,
		PromotionTier:              s.PromotionTier,
		PubliclyAccessible:         s.PubliclyAccessible,
	}

	if s.DBParameterGroupName != nil {
		settings.DBParameterGroups = &XMLDBParameterGroups{Items: []XMLDBParameterGroup{
			{Name: *s.DBParameterGroupName, ParameterApplyStatus: StatusInSync},
		}}
	}

	if s.DBSubnetGroupName != nil {
		settings.DBSubnetGroup = &XMLDBSubnetGroup{Name: *s.DBSubnetGroupName}
	}

	return settings
}

// XMLInstanceSettings is how InstanceSettings appear in a DB instance.
type XMLInstanceSettings struct {
	AutoMinorVersionUpgrade    *bool                 `xml:"AutoMinorVersionUpgrade,omitempty"`
	AvailabilityZone           *string               `xml:"AvailabilityZone,omitempty"`
	CACertificateIdentifier    *string               `xml:"CACertificateIdentifier,omitempty"`
	CopyTagsToSnapshot         *bool                 `xml:"CopyTagsToSnapshot,omitempty"`
	DBParameterGroups          *XMLDBParameterGroups `xml:"DBParameterGroups,omitempty"`
	DBSubnetGroup              *XMLDBSubnetGroup     `xml:"DBSubnetGroup,omitempty"`
	PreferredBackupWindow      *string               `xml:"PreferredBackupWindow,omitempty"`
	PreferredMaintenanceWindow *string               `xml:"PreferredMaintenanceWindow,omitempty"`
	PromotionTier              *int32                `xml:"PromotionTier,omitempty"`
	PubliclyAccessible         *bool                 `xml:"PubliclyAccessible,omitempty"`
}

// XMLDBParameterGroups is the list of parameter groups of a DB instance.
type XMLDBParameterGroups struct {
	Items []XMLDBParameterGroup `xml:"DBParameterGroup"`
}

// XMLDBParameterGroup is a parameter group of a DB instance.
type XMLDBParameterGroup struct {
	Name                 string `xml:"DBParameterGroupName"`
	ParameterApplyStatus string `xml:"ParameterApplyStatus"`
}

// XMLDBSubnetGroup is the subnet group of a DB instance.
type XMLDBSubnetGroup struct {
	Name string `xml:"DBSubnetGroupName"`
}

// MergeSet copies the values update sets over those of current. An empty string
// names nothing, so it sets nothing, on its own or in a list of nothing else.
// Every field of T must be a pointer or a slice.
func MergeSet[T any](current, update *T) {
	to, from := reflect.ValueOf(current).Elem(), reflect.ValueOf(update).Elem()

	for i := range from.NumField() {
		field := from.Field(i)
		if field.IsNil() {
			continue
		}

		switch value := field.Interface().(type) {
		case *string:
			if *value == "" {
				continue
			}
		case []string:
			named := withoutEmpty(value)
			if len(named) == 0 && len(value) > 0 {
				continue
			}

			field = reflect.ValueOf(named)
		}

		to.Field(i).Set(field)
	}
}

// withoutEmpty returns a copy of values without the empty strings.
func withoutEmpty(values []string) []string {
	return slices.DeleteFunc(slices.Clone(values), func(v string) bool { return v == "" })
}
