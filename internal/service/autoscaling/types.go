package autoscaling

import "time"

// The types below serve three purposes: the Query form is decoded into them by
// field name (ignoring case), responses encode them with their xml tags, and
// the storage persists them by field name.

// LaunchConfiguration is a launch configuration.
type LaunchConfiguration struct {
	LaunchConfigurationName  string               `xml:"LaunchConfigurationName"`
	LaunchConfigurationARN   string               `xml:"LaunchConfigurationARN"`
	ImageID                  string               `xml:"ImageId"`
	InstanceType             string               `xml:"InstanceType"`
	KeyName                  string               `xml:"KeyName,omitempty"`
	SecurityGroups           []string             `xml:"SecurityGroups>member,omitempty"`
	UserData                 string               `xml:"UserData,omitempty"`
	KernelID                 string               `xml:"KernelId,omitempty"`
	RamdiskID                string               `xml:"RamdiskId,omitempty"`
	BlockDeviceMappings      []BlockDeviceMapping `xml:"BlockDeviceMappings>member,omitempty"`
	InstanceMonitoring       *InstanceMonitoring  `xml:"InstanceMonitoring,omitempty"`
	SpotPrice                string               `xml:"SpotPrice,omitempty"`
	IAMInstanceProfile       string               `xml:"IamInstanceProfile,omitempty"`
	CreatedTime              time.Time            `xml:"CreatedTime"`
	EBSOptimized             bool                 `xml:"EbsOptimized"`
	AssociatePublicIPAddress *bool                `xml:"AssociatePublicIpAddress,omitempty"`
	PlacementTenancy         string               `xml:"PlacementTenancy,omitempty"`
	MetadataOptions          *MetadataOptions     `xml:"MetadataOptions,omitempty"`
}

// BlockDeviceMapping maps a device of the instances of a launch
// configuration.
type BlockDeviceMapping struct {
	DeviceName  string     `xml:"DeviceName"`
	VirtualName string     `xml:"VirtualName,omitempty"`
	NoDevice    *bool      `xml:"NoDevice,omitempty"`
	Ebs         *EBSDevice `xml:"Ebs,omitempty"`
}

// EBSDevice is the EBS volume of a BlockDeviceMapping.
type EBSDevice struct {
	SnapshotID          string `xml:"SnapshotId,omitempty"`
	VolumeSize          *int   `xml:"VolumeSize,omitempty"`
	VolumeType          string `xml:"VolumeType,omitempty"`
	DeleteOnTermination *bool  `xml:"DeleteOnTermination,omitempty"`
	IOPS                *int   `xml:"Iops,omitempty"`
	Encrypted           *bool  `xml:"Encrypted,omitempty"`
	Throughput          *int   `xml:"Throughput,omitempty"`
}

// InstanceMonitoring turns detailed monitoring on or off.
type InstanceMonitoring struct {
	Enabled *bool `xml:"Enabled,omitempty"`
}

// MetadataOptions are the instance metadata options of a launch
// configuration.
type MetadataOptions struct {
	HTTPTokens              string `xml:"HttpTokens,omitempty"`
	HTTPPutResponseHopLimit *int   `xml:"HttpPutResponseHopLimit,omitempty"`
	HTTPEndpoint            string `xml:"HttpEndpoint,omitempty"`
}

// LaunchTemplateSpecification names an EC2 launch template and a version of
// it: a number, "$Latest" or "$Default", which is what an empty one means.
type LaunchTemplateSpecification struct {
	LaunchTemplateID   string `xml:"LaunchTemplateId,omitempty"`
	LaunchTemplateName string `xml:"LaunchTemplateName,omitempty"`
	Version            string `xml:"Version,omitempty"`
}

// MixedInstancesPolicy launches several instance types from one launch
// template, On-Demand and Spot.
type MixedInstancesPolicy struct {
	LaunchTemplate        *MixedLaunchTemplate   `xml:"LaunchTemplate,omitempty"`
	InstancesDistribution *InstancesDistribution `xml:"InstancesDistribution,omitempty"`
}

// MixedLaunchTemplate is the launch template of a mixed instances policy and
// the instance types that replace its own.
type MixedLaunchTemplate struct {
	LaunchTemplateSpecification *LaunchTemplateSpecification `xml:"LaunchTemplateSpecification,omitempty"`
	Overrides                   []LaunchTemplateOverride     `xml:"Overrides>member,omitempty"`
}

// LaunchTemplateOverride is an instance type of a mixed instances policy.
// kumo refuses the members other than InstanceType and a WeightedCapacity of 1.
type LaunchTemplateOverride struct {
	InstanceType                string    `xml:"InstanceType,omitempty"`
	WeightedCapacity            string    `xml:"WeightedCapacity,omitempty"`
	ImageID                     string    `xml:"ImageId,omitempty"`
	InstanceRequirements        *presence `xml:"InstanceRequirements,omitempty"`
	LaunchTemplateSpecification *presence `xml:"LaunchTemplateSpecification,omitempty"`
}

// InstancesDistribution splits the capacity of a group between On-Demand and
// Spot Instances. The allocation strategies for Spot and the maximum price are
// reported only: kumo has no Spot market.
type InstancesDistribution struct {
	OnDemandAllocationStrategy          string    `xml:"OnDemandAllocationStrategy,omitempty"`
	OnDemandBaseCapacity                *int      `xml:"OnDemandBaseCapacity,omitempty"`
	OnDemandPercentageAboveBaseCapacity *int      `xml:"OnDemandPercentageAboveBaseCapacity,omitempty"`
	SpotAllocationStrategy              string    `xml:"SpotAllocationStrategy,omitempty"`
	SpotInstancePools                   *int      `xml:"SpotInstancePools,omitempty"`
	SpotMaxPrice                        *string   `xml:"SpotMaxPrice,omitempty"`
	DistributionSegments                *presence `xml:"DistributionSegments,omitempty"`
}

// Group is the configuration of an Auto Scaling group.
type Group struct {
	AutoScalingGroupName             string                            `xml:"AutoScalingGroupName"`
	AutoScalingGroupARN              string                            `xml:"AutoScalingGroupARN"`
	LaunchConfigurationName          string                            `xml:"LaunchConfigurationName,omitempty"`
	LaunchTemplate                   *LaunchTemplateSpecification      `xml:"LaunchTemplate,omitempty"`
	MixedInstancesPolicy             *MixedInstancesPolicy             `xml:"MixedInstancesPolicy,omitempty"`
	MinSize                          int                               `xml:"MinSize"`
	MaxSize                          int                               `xml:"MaxSize"`
	DesiredCapacity                  int                               `xml:"DesiredCapacity"`
	DefaultCooldown                  int                               `xml:"DefaultCooldown"`
	AvailabilityZones                []string                          `xml:"AvailabilityZones>member"`
	TargetGroupARNs                  []string                          `xml:"TargetGroupARNs>member,omitempty"`
	HealthCheckType                  string                            `xml:"HealthCheckType"`
	HealthCheckGracePeriod           int                               `xml:"HealthCheckGracePeriod"`
	CreatedTime                      time.Time                         `xml:"CreatedTime"`
	PlacementGroup                   string                            `xml:"PlacementGroup,omitempty"`
	VPCZoneIdentifier                string                            `xml:"VPCZoneIdentifier"`
	TerminationPolicies              []string                          `xml:"TerminationPolicies>member"`
	NewInstancesProtectedFromScaleIn bool                              `xml:"NewInstancesProtectedFromScaleIn"`
	ServiceLinkedRoleARN             string                            `xml:"ServiceLinkedRoleARN"`
	MaxInstanceLifetime              *int                              `xml:"MaxInstanceLifetime,omitempty"`
	CapacityRebalance                bool                              `xml:"CapacityRebalance"`
	DefaultInstanceWarmup            *int                              `xml:"DefaultInstanceWarmup,omitempty"`
	Context                          string                            `xml:"Context,omitempty"`
	DesiredCapacityType              string                            `xml:"DesiredCapacityType,omitempty"`
	DeletionProtection               string                            `xml:"DeletionProtection,omitempty"`
	InstanceMaintenancePolicy        *InstanceMaintenancePolicy        `xml:"InstanceMaintenancePolicy,omitempty"`
	AvailabilityZoneDistribution     *AvailabilityZoneDistribution     `xml:"AvailabilityZoneDistribution,omitempty"`
	CapacityReservationSpecification *CapacityReservationSpecification `xml:"CapacityReservationSpecification,omitempty"`
}

// InstanceMaintenancePolicy bounds how many instances a replacement may take
// out of service. It is stored and reported only.
type InstanceMaintenancePolicy struct {
	MinHealthyPercentage *int `xml:"MinHealthyPercentage,omitempty"`
	MaxHealthyPercentage *int `xml:"MaxHealthyPercentage,omitempty"`
}

// AvailabilityZoneDistribution names how capacity spreads over zones.
type AvailabilityZoneDistribution struct {
	CapacityDistributionStrategy string `xml:"CapacityDistributionStrategy,omitempty"`
}

// CapacityReservationSpecification is stored and reported only.
type CapacityReservationSpecification struct {
	CapacityReservationPreference string                     `xml:"CapacityReservationPreference,omitempty"`
	CapacityReservationTarget     *CapacityReservationTarget `xml:"CapacityReservationTarget,omitempty"`
}

// CapacityReservationTarget names capacity reservations.
type CapacityReservationTarget struct {
	CapacityReservationIDs               []string `xml:"CapacityReservationIds>member,omitempty"`
	CapacityReservationResourceGroupARNs []string `xml:"CapacityReservationResourceGroupArns>member,omitempty"`
}

// Tag is a tag of a group. ResourceID and ResourceType are only set on the
// wire.
type Tag struct {
	ResourceID        string `xml:"ResourceId"`
	ResourceType      string `xml:"ResourceType"`
	Key               string `xml:"Key"`
	Value             string `xml:"Value"`
	PropagateAtLaunch bool   `xml:"PropagateAtLaunch"`
}

// LifecycleHook is a lifecycle hook of a group.
type LifecycleHook struct {
	LifecycleHookName     string `xml:"LifecycleHookName"`
	AutoScalingGroupName  string `xml:"AutoScalingGroupName"`
	LifecycleTransition   string `xml:"LifecycleTransition"`
	NotificationTargetARN string `xml:"NotificationTargetARN,omitempty"`
	RoleARN               string `xml:"RoleARN,omitempty"`
	NotificationMetadata  string `xml:"NotificationMetadata,omitempty"`
	HeartbeatTimeout      int    `xml:"HeartbeatTimeout"`
	GlobalTimeout         int    `xml:"GlobalTimeout"`
	DefaultResult         string `xml:"DefaultResult"`
}

// WarmPool is the warm pool configuration of a group.
type WarmPool struct {
	MaxGroupPreparedCapacity *int                 `xml:"MaxGroupPreparedCapacity,omitempty"`
	MinSize                  int                  `xml:"MinSize"`
	PoolState                string               `xml:"PoolState"`
	InstanceReusePolicy      *InstanceReusePolicy `xml:"InstanceReusePolicy,omitempty"`
}

// InstanceReusePolicy says whether instances return to the warm pool.
type InstanceReusePolicy struct {
	ReuseOnScaleIn *bool `xml:"ReuseOnScaleIn,omitempty"`
}

// ScalingPolicy is a scaling policy of a group.
type ScalingPolicy struct {
	AutoScalingGroupName        string                       `xml:"AutoScalingGroupName"`
	PolicyName                  string                       `xml:"PolicyName"`
	PolicyARN                   string                       `xml:"PolicyARN"`
	PolicyType                  string                       `xml:"PolicyType"`
	AdjustmentType              string                       `xml:"AdjustmentType,omitempty"`
	MinAdjustmentStep           *int                         `xml:"MinAdjustmentStep,omitempty"`
	MinAdjustmentMagnitude      *int                         `xml:"MinAdjustmentMagnitude,omitempty"`
	ScalingAdjustment           *int                         `xml:"ScalingAdjustment,omitempty"`
	Cooldown                    *int                         `xml:"Cooldown,omitempty"`
	StepAdjustments             []StepAdjustment             `xml:"StepAdjustments>member,omitempty"`
	MetricAggregationType       string                       `xml:"MetricAggregationType,omitempty"`
	EstimatedInstanceWarmup     *int                         `xml:"EstimatedInstanceWarmup,omitempty"`
	TargetTrackingConfiguration *TargetTrackingConfiguration `xml:"TargetTrackingConfiguration,omitempty"`
	Enabled                     *bool                        `xml:"Enabled,omitempty"`
}

// StepAdjustment is one step of a step scaling policy.
type StepAdjustment struct {
	MetricIntervalLowerBound *float64 `xml:"MetricIntervalLowerBound,omitempty"`
	MetricIntervalUpperBound *float64 `xml:"MetricIntervalUpperBound,omitempty"`
	ScalingAdjustment        int      `xml:"ScalingAdjustment"`
}

// TargetTrackingConfiguration is the configuration of a target tracking
// policy. kumo stores it and never acts on it.
type TargetTrackingConfiguration struct {
	PredefinedMetricSpecification *PredefinedMetric `xml:"PredefinedMetricSpecification,omitempty"`
	CustomizedMetricSpecification *CustomizedMetric `xml:"CustomizedMetricSpecification,omitempty"`
	TargetValue                   *float64          `xml:"TargetValue,omitempty"`
	DisableScaleIn                *bool             `xml:"DisableScaleIn,omitempty"`
}

// PredefinedMetric names a predefined metric.
type PredefinedMetric struct {
	PredefinedMetricType string `xml:"PredefinedMetricType"`
	ResourceLabel        string `xml:"ResourceLabel,omitempty"`
}

// CustomizedMetric is a CloudWatch metric or metric math expression.
type CustomizedMetric struct {
	MetricName string            `xml:"MetricName,omitempty"`
	Namespace  string            `xml:"Namespace,omitempty"`
	Dimensions []MetricDimension `xml:"Dimensions>member,omitempty"`
	Statistic  string            `xml:"Statistic,omitempty"`
	Unit       string            `xml:"Unit,omitempty"`
	Period     *int              `xml:"Period,omitempty"`
	Metrics    []MetricQuery     `xml:"Metrics>member,omitempty"`
}

// MetricDimension is a dimension of a metric.
type MetricDimension struct {
	Name  string `xml:"Name"`
	Value string `xml:"Value"`
}

// MetricQuery is one query of a metric math expression.
type MetricQuery struct {
	ID         string      `xml:"Id"`
	Expression string      `xml:"Expression,omitempty"`
	MetricStat *MetricStat `xml:"MetricStat,omitempty"`
	Label      string      `xml:"Label,omitempty"`
	Period     *int        `xml:"Period,omitempty"`
	ReturnData *bool       `xml:"ReturnData,omitempty"`
}

// MetricStat is a metric with its statistic.
type MetricStat struct {
	Metric Metric `xml:"Metric"`
	Stat   string `xml:"Stat"`
	Unit   string `xml:"Unit,omitempty"`
	Period *int   `xml:"Period,omitempty"`
}

// Metric identifies a CloudWatch metric.
type Metric struct {
	Namespace  string            `xml:"Namespace"`
	MetricName string            `xml:"MetricName"`
	Dimensions []MetricDimension `xml:"Dimensions>member,omitempty"`
}

// ScheduledAction is a scheduled scaling action.
type ScheduledAction struct {
	AutoScalingGroupName string     `xml:"AutoScalingGroupName"`
	ScheduledActionName  string     `xml:"ScheduledActionName"`
	ScheduledActionARN   string     `xml:"ScheduledActionARN"`
	Time                 *time.Time `xml:"Time,omitempty"`
	StartTime            *time.Time `xml:"StartTime,omitempty"`
	EndTime              *time.Time `xml:"EndTime,omitempty"`
	Recurrence           string     `xml:"Recurrence,omitempty"`
	MinSize              *int       `xml:"MinSize,omitempty"`
	MaxSize              *int       `xml:"MaxSize,omitempty"`
	DesiredCapacity      *int       `xml:"DesiredCapacity,omitempty"`
	TimeZone             string     `xml:"TimeZone,omitempty"`
}

// NotificationConfiguration sends one type of event of a group to an SNS
// topic.
type NotificationConfiguration struct {
	AutoScalingGroupName string `xml:"AutoScalingGroupName"`
	TopicARN             string `xml:"TopicARN"`
	NotificationType     string `xml:"NotificationType"`
}

// Activity is a scaling activity.
type Activity struct {
	ActivityID            string     `xml:"ActivityId"`
	AutoScalingGroupName  string     `xml:"AutoScalingGroupName"`
	AutoScalingGroupARN   string     `xml:"AutoScalingGroupARN"`
	AutoScalingGroupState string     `xml:"AutoScalingGroupState,omitempty"`
	Description           string     `xml:"Description"`
	Cause                 string     `xml:"Cause"`
	StartTime             time.Time  `xml:"StartTime"`
	EndTime               *time.Time `xml:"EndTime,omitempty"`
	StatusCode            string     `xml:"StatusCode"`
	StatusMessage         string     `xml:"StatusMessage,omitempty"`
	Progress              int        `xml:"Progress"`
	Details               string     `xml:"Details,omitempty"`
}

// TrafficSource identifies a traffic source of a group.
type TrafficSource struct {
	Identifier string `xml:"Identifier"`
	Type       string `xml:"Type,omitempty"`
}
