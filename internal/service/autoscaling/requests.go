package autoscaling

import "time"

// presence marks a request member kumo refuses, so that only whether the
// request carried it matters.
type presence struct{}

// CreateLaunchConfigurationRequest is the request for
// CreateLaunchConfiguration.
type CreateLaunchConfigurationRequest struct {
	LaunchConfiguration

	InstanceID string
}

// LaunchConfigurationNameRequest names one launch configuration.
type LaunchConfigurationNameRequest struct {
	LaunchConfigurationName string
}

// DescribeLaunchConfigurationsRequest is the request for
// DescribeLaunchConfigurations.
type DescribeLaunchConfigurationsRequest struct {
	LaunchConfigurationNames []string
	Page
}

// Page carries the pagination members of a Describe request.
type Page struct {
	MaxRecords *int
	NextToken  string
}

// GroupSettings are the members CreateAutoScalingGroup and
// UpdateAutoScalingGroup share. A nil or empty member leaves the setting as it
// is.
type GroupSettings struct {
	LaunchConfigurationName          string
	LaunchTemplate                   *LaunchTemplateSpecification
	MixedInstancesPolicy             *MixedInstancesPolicy
	InstanceLifecyclePolicy          *presence
	MinSize                          *int
	MaxSize                          *int
	DesiredCapacity                  *int
	DefaultCooldown                  *int
	AvailabilityZones                []string
	AvailabilityZoneIDs              []string
	HealthCheckType                  string
	HealthCheckGracePeriod           *int
	PlacementGroup                   *string
	VPCZoneIdentifier                *string
	TerminationPolicies              []string
	NewInstancesProtectedFromScaleIn *bool
	ServiceLinkedRoleARN             string
	MaxInstanceLifetime              *int
	CapacityRebalance                *bool
	DefaultInstanceWarmup            *int
	Context                          *string
	DesiredCapacityType              string
	DeletionProtection               string
	InstanceMaintenancePolicy        *InstanceMaintenancePolicy
	AvailabilityZoneDistribution     *AvailabilityZoneDistribution
	CapacityReservationSpecification *CapacityReservationSpecification
}

// CreateAutoScalingGroupRequest is the request for CreateAutoScalingGroup.
type CreateAutoScalingGroupRequest struct {
	AutoScalingGroupName string
	GroupSettings

	InstanceID                     string
	LoadBalancerNames              []string
	TargetGroupARNs                []string
	TrafficSources                 []TrafficSource
	Tags                           []Tag
	LifecycleHookSpecificationList []LifecycleHookSpecification
}

// UpdateAutoScalingGroupRequest is the request for UpdateAutoScalingGroup.
type UpdateAutoScalingGroupRequest struct {
	AutoScalingGroupName string
	GroupSettings
}

// DeleteAutoScalingGroupRequest is the request for DeleteAutoScalingGroup.
type DeleteAutoScalingGroupRequest struct {
	AutoScalingGroupName string
	ForceDelete          bool
}

// Filter narrows a Describe request.
type Filter struct {
	Name   string
	Values []string
}

// DescribeAutoScalingGroupsRequest is the request for
// DescribeAutoScalingGroups.
type DescribeAutoScalingGroupsRequest struct {
	AutoScalingGroupNames []string
	Filters               []Filter
	IncludeInstances      *bool
	Page
}

// DescribeAutoScalingInstancesRequest is the request for
// DescribeAutoScalingInstances.
type DescribeAutoScalingInstancesRequest struct {
	InstanceIDs []string
	Page
}

// SetDesiredCapacityRequest is the request for SetDesiredCapacity.
type SetDesiredCapacityRequest struct {
	AutoScalingGroupName string
	DesiredCapacity      *int
	HonorCooldown        bool
}

// InstancesRequest names instances of a group.
type InstancesRequest struct {
	AutoScalingGroupName string
	InstanceIDs          []string
}

// DetachInstancesRequest is the request for DetachInstances.
type DetachInstancesRequest struct {
	InstancesRequest

	ShouldDecrementDesiredCapacity *bool
}

// TerminateInstanceRequest is the request for
// TerminateInstanceInAutoScalingGroup.
type TerminateInstanceRequest struct {
	InstanceID                     string
	ShouldDecrementDesiredCapacity *bool
}

// SetInstanceProtectionRequest is the request for SetInstanceProtection.
type SetInstanceProtectionRequest struct {
	InstancesRequest

	ProtectedFromScaleIn *bool
}

// SetInstanceHealthRequest is the request for SetInstanceHealth.
type SetInstanceHealthRequest struct {
	InstanceID               string
	HealthStatus             string
	ShouldRespectGracePeriod *bool
}

// TagsRequest is the request for CreateOrUpdateTags and DeleteTags.
type TagsRequest struct {
	Tags []Tag
}

// DescribeTagsRequest is the request for DescribeTags.
type DescribeTagsRequest struct {
	Filters []Filter
	Page
}

// PutScalingPolicyRequest is the request for PutScalingPolicy.
type PutScalingPolicyRequest struct {
	ScalingPolicy

	PredictiveScalingConfiguration *presence
}

// DescribePoliciesRequest is the request for DescribePolicies.
type DescribePoliciesRequest struct {
	AutoScalingGroupName string
	PolicyNames          []string
	PolicyTypes          []string
	Page
}

// PolicyRequest names one policy, by name or ARN.
type PolicyRequest struct {
	AutoScalingGroupName string
	PolicyName           string
}

// ExecutePolicyRequest is the request for ExecutePolicy.
type ExecutePolicyRequest struct {
	PolicyRequest

	HonorCooldown   bool
	MetricValue     *float64
	BreachThreshold *float64
}

// PutScheduledActionRequest is the request for PutScheduledUpdateGroupAction.
type PutScheduledActionRequest struct {
	ScheduledAction
}

// BatchPutScheduledActionRequest is the request for
// BatchPutScheduledUpdateGroupAction.
type BatchPutScheduledActionRequest struct {
	AutoScalingGroupName        string
	ScheduledUpdateGroupActions []ScheduledAction
}

// ScheduledActionRequest names one scheduled action.
type ScheduledActionRequest struct {
	AutoScalingGroupName string
	ScheduledActionName  string
}

// BatchDeleteScheduledActionRequest is the request for
// BatchDeleteScheduledAction.
type BatchDeleteScheduledActionRequest struct {
	AutoScalingGroupName string
	ScheduledActionNames []string
}

// DescribeScheduledActionsRequest is the request for DescribeScheduledActions.
type DescribeScheduledActionsRequest struct {
	AutoScalingGroupName string
	ScheduledActionNames []string
	StartTime            *time.Time
	EndTime              *time.Time
	Page
}

// LifecycleHookSpecification describes a hook to add to a group.
type LifecycleHookSpecification struct {
	LifecycleHookName     string
	LifecycleTransition   string
	NotificationTargetARN *string
	RoleARN               string
	NotificationMetadata  *string
	HeartbeatTimeout      *int
	DefaultResult         string
}

// PutLifecycleHookRequest is the request for PutLifecycleHook.
type PutLifecycleHookRequest struct {
	AutoScalingGroupName string
	LifecycleHookSpecification
}

// LifecycleHookNameRequest names one hook of a group.
type LifecycleHookNameRequest struct {
	AutoScalingGroupName string
	LifecycleHookName    string
}

// DescribeLifecycleHooksRequest is the request for DescribeLifecycleHooks.
type DescribeLifecycleHooksRequest struct {
	AutoScalingGroupName string
	LifecycleHookNames   []string
}

// LifecycleActionRequest identifies the lifecycle action of an instance, by
// token or by instance ID.
type LifecycleActionRequest struct {
	AutoScalingGroupName  string
	LifecycleHookName     string
	LifecycleActionToken  string
	InstanceID            string
	LifecycleActionResult string
}

// PutWarmPoolRequest is the request for PutWarmPool.
type PutWarmPoolRequest struct {
	AutoScalingGroupName     string
	MaxGroupPreparedCapacity *int
	MinSize                  *int
	PoolState                string
	InstanceReusePolicy      *InstanceReusePolicy
}

// DeleteWarmPoolRequest is the request for DeleteWarmPool.
type DeleteWarmPoolRequest struct {
	AutoScalingGroupName string
	ForceDelete          bool
}

// DescribeWarmPoolRequest is the request for DescribeWarmPool.
type DescribeWarmPoolRequest struct {
	AutoScalingGroupName string
	Page
}

// MetricsCollectionRequest is the request for EnableMetricsCollection and
// DisableMetricsCollection.
type MetricsCollectionRequest struct {
	AutoScalingGroupName string
	Metrics              []string
	Granularity          string
}

// PutNotificationConfigurationRequest is the request for
// PutNotificationConfiguration.
type PutNotificationConfigurationRequest struct {
	AutoScalingGroupName string
	TopicARN             string
	NotificationTypes    []string
}

// DeleteNotificationConfigurationRequest is the request for
// DeleteNotificationConfiguration.
type DeleteNotificationConfigurationRequest struct {
	AutoScalingGroupName string
	TopicARN             string
}

// DescribeNotificationConfigurationsRequest is the request for
// DescribeNotificationConfigurations.
type DescribeNotificationConfigurationsRequest struct {
	AutoScalingGroupNames []string
	Page
}

// ScalingProcessesRequest is the request for SuspendProcesses and
// ResumeProcesses.
type ScalingProcessesRequest struct {
	AutoScalingGroupName string
	ScalingProcesses     []string
}

// TargetGroupsRequest is the request for AttachLoadBalancerTargetGroups and
// DetachLoadBalancerTargetGroups.
type TargetGroupsRequest struct {
	AutoScalingGroupName string
	TargetGroupARNs      []string
}

// DescribeTargetGroupsRequest is the request for
// DescribeLoadBalancerTargetGroups.
type DescribeTargetGroupsRequest struct {
	AutoScalingGroupName string
	Page
}

// TrafficSourcesRequest is the request for AttachTrafficSources and
// DetachTrafficSources.
type TrafficSourcesRequest struct {
	AutoScalingGroupName string
	TrafficSources       []TrafficSource
}

// DescribeTrafficSourcesRequest is the request for DescribeTrafficSources.
type DescribeTrafficSourcesRequest struct {
	AutoScalingGroupName string
	TrafficSourceType    string
	Page
}

// DescribeScalingActivitiesRequest is the request for
// DescribeScalingActivities.
type DescribeScalingActivitiesRequest struct {
	AutoScalingGroupName string
	ActivityIDs          []string
	Filters              []Filter
	IncludeDeletedGroups bool
	Page
}

// StartInstanceRefreshRequest is the request for StartInstanceRefresh.
type StartInstanceRefreshRequest struct {
	AutoScalingGroupName string
	Strategy             string
	DesiredConfiguration *DesiredConfiguration
	Preferences          *RefreshPreferences
}

// CancelInstanceRefreshRequest is the request for CancelInstanceRefresh.
type CancelInstanceRefreshRequest struct {
	AutoScalingGroupName          string
	WaitForTransitioningInstances *bool
}

// RollbackInstanceRefreshRequest is the request for RollbackInstanceRefresh.
type RollbackInstanceRefreshRequest struct {
	AutoScalingGroupName string
}

// DescribeInstanceRefreshesRequest is the request for
// DescribeInstanceRefreshes.
type DescribeInstanceRefreshesRequest struct {
	AutoScalingGroupName string
	InstanceRefreshIDs   []string
	Page
}

// EmptyRequest is the request of the operations without members.
type EmptyRequest struct{}
