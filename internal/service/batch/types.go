// Package batch provides AWS Batch service emulation for kumo.
package batch

import (
	"time"

	"github.com/sivchari/kumo/internal/service"
)

// Compute environment states.
const (
	CEStateEnabled  = "ENABLED"
	CEStateDisabled = "DISABLED"
)

// CEStatusValid is the status of a compute environment that can be used.
const CEStatusValid = "VALID"

// Compute environment types.
const (
	CETypeManaged   = "MANAGED"
	CETypeUnmanaged = "UNMANAGED"
)

// Compute resource types.
const (
	crTypeEC2              = "EC2"
	crTypeSpot             = "SPOT"
	crTypeFargate          = "FARGATE"
	crTypeFargateSpot      = "FARGATE_SPOT"
	crTypeManagedInstances = "ECS_MANAGED_INSTANCES"
)

// Orchestration types of compute environments and types of job queues.
const (
	orchestrationECS              = "ECS"
	orchestrationEKS              = "EKS"
	orchestrationFargate          = "ECS_FARGATE"
	orchestrationManagedInstances = "ECS_MANAGED_INSTANCES"
)

// Job queue states.
const (
	JQStateEnabled  = "ENABLED"
	JQStateDisabled = "DISABLED"
)

// JQStatusValid is the status of a job queue that can be used.
const JQStatusValid = "VALID"

// Job statuses.
const (
	JobStatusSubmitted = "SUBMITTED"
	JobStatusPending   = "PENDING"
	JobStatusRunnable  = "RUNNABLE"
	JobStatusStarting  = "STARTING"
	JobStatusRunning   = "RUNNING"
	JobStatusSucceeded = "SUCCEEDED"
	JobStatusFailed    = "FAILED"
)

// Job definition types.
const (
	JobDefTypeContainer = "container"
	JobDefTypeMultinode = "multinode"
)

// Job definition statuses.
const (
	jobDefStatusActive   = "ACTIVE"
	jobDefStatusInactive = "INACTIVE"
)

// document is a JSON object kept as the client sent it, so that members kumo does not read are read back.
type document = map[string]any

// ComputeEnvironment represents a Batch compute environment.
type ComputeEnvironment struct {
	ComputeEnvironmentARN      string            `json:"computeEnvironmentArn,omitempty"`
	ComputeEnvironmentName     string            `json:"computeEnvironmentName,omitempty"`
	ComputeResources           document          `json:"computeResources,omitempty"`
	ContainerOrchestrationType string            `json:"containerOrchestrationType,omitempty"`
	Context                    string            `json:"context,omitempty"`
	EcsClusterARN              string            `json:"ecsClusterArn,omitempty"`
	EcsSettings                document          `json:"ecsSettings,omitempty"`
	EksConfiguration           document          `json:"eksConfiguration,omitempty"`
	ServiceRole                string            `json:"serviceRole,omitempty"`
	State                      string            `json:"state,omitempty"`
	Status                     string            `json:"status,omitempty"`
	StatusReason               string            `json:"statusReason,omitempty"`
	Type                       string            `json:"type,omitempty"`
	Tags                       map[string]string `json:"tags,omitempty"`
	UnmanagedvCpus             *int32            `json:"unmanagedvCpus,omitempty"`
	UpdatePolicy               *UpdatePolicy     `json:"updatePolicy,omitempty"`
	UUID                       string            `json:"uuid,omitempty"`
}

// UpdatePolicy represents an update policy.
type UpdatePolicy struct {
	JobExecutionTimeoutMinutes *int64 `json:"jobExecutionTimeoutMinutes,omitempty"`
	TerminateJobsOnUpdate      *bool  `json:"terminateJobsOnUpdate,omitempty"`
}

// JobQueue represents a Batch job queue.
type JobQueue struct {
	ComputeEnvironmentOrder  []ComputeEnvironmentOrder `json:"computeEnvironmentOrder,omitempty"`
	JobQueueARN              string                    `json:"jobQueueArn,omitempty"`
	JobQueueName             string                    `json:"jobQueueName,omitempty"`
	JobQueueType             string                    `json:"jobQueueType,omitempty"`
	JobStateTimeLimitActions []JobStateTimeLimitAction `json:"jobStateTimeLimitActions,omitempty"`
	Priority                 *int32                    `json:"priority,omitempty"`
	SchedulingPolicyARN      string                    `json:"schedulingPolicyArn,omitempty"`
	State                    string                    `json:"state,omitempty"`
	Status                   string                    `json:"status,omitempty"`
	StatusReason             string                    `json:"statusReason,omitempty"`
	Tags                     map[string]string         `json:"tags,omitempty"`
}

// ComputeEnvironmentOrder represents the order of compute environments.
type ComputeEnvironmentOrder struct {
	ComputeEnvironment string `json:"computeEnvironment,omitempty"`
	Order              int32  `json:"order"`
}

// JobStateTimeLimitAction represents a job state time limit action.
type JobStateTimeLimitAction struct {
	Action         string `json:"action,omitempty"`
	MaxTimeSeconds int32  `json:"maxTimeSeconds,omitempty"`
	Reason         string `json:"reason,omitempty"`
	State          string `json:"state,omitempty"`
}

// JobDefinition represents a Batch job definition.
type JobDefinition struct {
	ConsumableResourceProperties document          `json:"consumableResourceProperties,omitempty"`
	ContainerProperties          document          `json:"containerProperties,omitempty"`
	EcsProperties                document          `json:"ecsProperties,omitempty"`
	EksProperties                document          `json:"eksProperties,omitempty"`
	JobDefinitionARN             string            `json:"jobDefinitionArn,omitempty"`
	JobDefinitionName            string            `json:"jobDefinitionName,omitempty"`
	NodeProperties               document          `json:"nodeProperties,omitempty"`
	Parameters                   map[string]string `json:"parameters,omitempty"`
	PlatformCapabilities         []string          `json:"platformCapabilities,omitempty"`
	PropagateTags                bool              `json:"propagateTags,omitempty"`
	RetryStrategy                *RetryStrategy    `json:"retryStrategy,omitempty"`
	Revision                     int32             `json:"revision,omitempty"`
	SchedulingPriority           *int32            `json:"schedulingPriority,omitempty"`
	Status                       string            `json:"status,omitempty"`
	Tags                         map[string]string `json:"tags,omitempty"`
	Timeout                      *JobTimeout       `json:"timeout,omitempty"`
	Type                         string            `json:"type,omitempty"`
}

// RetryStrategy represents a retry strategy.
type RetryStrategy struct {
	Attempts       *int32           `json:"attempts,omitempty"`
	EvaluateOnExit []EvaluateOnExit `json:"evaluateOnExit,omitempty"`
}

// EvaluateOnExit represents an evaluate on exit action.
type EvaluateOnExit struct {
	Action         string `json:"action,omitempty"`
	OnExitCode     string `json:"onExitCode,omitempty"`
	OnReason       string `json:"onReason,omitempty"`
	OnStatusReason string `json:"onStatusReason,omitempty"`
}

// JobTimeout represents a job timeout.
type JobTimeout struct {
	AttemptDurationSeconds *int32 `json:"attemptDurationSeconds,omitempty"`
}

// Job represents a Batch job.
type Job struct {
	CreatedAt          int64             `json:"createdAt,omitempty"`
	DependsOn          []JobDependency   `json:"dependsOn,omitempty"`
	IsTerminated       bool              `json:"isTerminated,omitempty"`
	JobARN             string            `json:"jobArn,omitempty"`
	JobDefinition      string            `json:"jobDefinition,omitempty"`
	JobID              string            `json:"jobId,omitempty"`
	JobName            string            `json:"jobName,omitempty"`
	JobQueue           string            `json:"jobQueue,omitempty"`
	Parameters         map[string]string `json:"parameters,omitempty"`
	PropagateTags      bool              `json:"propagateTags,omitempty"`
	RetryStrategy      *RetryStrategy    `json:"retryStrategy,omitempty"`
	SchedulingPriority *int32            `json:"schedulingPriority,omitempty"`
	ShareIdentifier    string            `json:"shareIdentifier,omitempty"`
	Status             string            `json:"status,omitempty"`
	StatusReason       string            `json:"statusReason,omitempty"`
	StoppedAt          int64             `json:"stoppedAt,omitempty"`
	Tags               map[string]string `json:"tags,omitempty"`
	Timeout            *JobTimeout       `json:"timeout,omitempty"`
}

// JobDependency represents a job dependency.
type JobDependency struct {
	JobID string `json:"jobId,omitempty"`
	Type  string `json:"type,omitempty"`
}

// SchedulingPolicy represents a Batch scheduling policy.
type SchedulingPolicy struct {
	ARN              string            `json:"arn"`
	FairsharePolicy  *FairsharePolicy  `json:"fairsharePolicy,omitempty"`
	Name             string            `json:"name"`
	QuotaSharePolicy *QuotaSharePolicy `json:"quotaSharePolicy,omitempty"`
	Tags             map[string]string `json:"tags,omitempty"`
}

// FairsharePolicy represents the fair-share details of a scheduling policy.
type FairsharePolicy struct {
	ComputeReservation *int32            `json:"computeReservation,omitempty"`
	ShareDecaySeconds  *int32            `json:"shareDecaySeconds,omitempty"`
	ShareDistribution  []ShareAttributes `json:"shareDistribution,omitempty"`
}

// ShareAttributes represents the weight of a share identifier.
type ShareAttributes struct {
	ShareIdentifier string   `json:"shareIdentifier,omitempty"`
	WeightFactor    *float64 `json:"weightFactor,omitempty"`
}

// QuotaSharePolicy represents the quota share details of a scheduling policy.
type QuotaSharePolicy struct {
	IdleResourceAssignmentStrategy string `json:"idleResourceAssignmentStrategy,omitempty"`
}

// CreateComputeEnvironmentInput is the request for CreateComputeEnvironment.
type CreateComputeEnvironmentInput struct {
	ComputeEnvironmentName string            `json:"computeEnvironmentName"`
	ComputeResources       document          `json:"computeResources,omitempty"`
	Context                string            `json:"context,omitempty"`
	EcsSettings            document          `json:"ecsSettings,omitempty"`
	EksConfiguration       document          `json:"eksConfiguration,omitempty"`
	ServiceRole            string            `json:"serviceRole,omitempty"`
	State                  string            `json:"state,omitempty"`
	Tags                   map[string]string `json:"tags,omitempty"`
	Type                   string            `json:"type"`
	UnmanagedvCpus         *int32            `json:"unmanagedvCpus,omitempty"`
}

// CreateComputeEnvironmentOutput is the response for CreateComputeEnvironment.
type CreateComputeEnvironmentOutput struct {
	ComputeEnvironmentARN  string `json:"computeEnvironmentArn,omitempty"`
	ComputeEnvironmentName string `json:"computeEnvironmentName,omitempty"`
}

// UpdateComputeEnvironmentInput is the request for UpdateComputeEnvironment.
// A member that is not set is not changed.
type UpdateComputeEnvironmentInput struct {
	ComputeEnvironment string        `json:"computeEnvironment"`
	ComputeResources   document      `json:"computeResources,omitempty"`
	Context            *string       `json:"context,omitempty"`
	EcsSettings        document      `json:"ecsSettings,omitempty"`
	EksConfiguration   document      `json:"eksConfiguration,omitempty"`
	ServiceRole        string        `json:"serviceRole,omitempty"`
	State              string        `json:"state,omitempty"`
	UnmanagedvCpus     *int32        `json:"unmanagedvCpus,omitempty"`
	UpdatePolicy       *UpdatePolicy `json:"updatePolicy,omitempty"`
}

// DeleteComputeEnvironmentInput is the request for DeleteComputeEnvironment.
type DeleteComputeEnvironmentInput struct {
	ComputeEnvironment string `json:"computeEnvironment"`
}

// DescribeComputeEnvironmentsInput is the request for DescribeComputeEnvironments.
type DescribeComputeEnvironmentsInput struct {
	ComputeEnvironments []string `json:"computeEnvironments,omitempty"`
	MaxResults          *int32   `json:"maxResults,omitempty"`
	NextToken           string   `json:"nextToken,omitempty"`
}

// DescribeComputeEnvironmentsOutput is the response for DescribeComputeEnvironments.
type DescribeComputeEnvironmentsOutput struct {
	ComputeEnvironments []ComputeEnvironment `json:"computeEnvironments,omitempty"`
	NextToken           string               `json:"nextToken,omitempty"`
}

// CreateJobQueueInput is the request for CreateJobQueue.
type CreateJobQueueInput struct {
	ComputeEnvironmentOrder  []ComputeEnvironmentOrder `json:"computeEnvironmentOrder"`
	JobQueueName             string                    `json:"jobQueueName"`
	JobQueueType             string                    `json:"jobQueueType,omitempty"`
	JobStateTimeLimitActions []JobStateTimeLimitAction `json:"jobStateTimeLimitActions,omitempty"`
	Priority                 *int32                    `json:"priority"`
	SchedulingPolicyARN      string                    `json:"schedulingPolicyArn,omitempty"`
	State                    string                    `json:"state,omitempty"`
	Tags                     map[string]string         `json:"tags,omitempty"`
}

// CreateJobQueueOutput is the response for CreateJobQueue.
type CreateJobQueueOutput struct {
	JobQueueARN  string `json:"jobQueueArn,omitempty"`
	JobQueueName string `json:"jobQueueName,omitempty"`
}

// UpdateJobQueueInput is the request for UpdateJobQueue.
// A member that is not set is not changed.
type UpdateJobQueueInput struct {
	ComputeEnvironmentOrder  []ComputeEnvironmentOrder `json:"computeEnvironmentOrder,omitempty"`
	JobQueue                 string                    `json:"jobQueue"`
	JobStateTimeLimitActions []JobStateTimeLimitAction `json:"jobStateTimeLimitActions,omitempty"`
	Priority                 *int32                    `json:"priority,omitempty"`
	SchedulingPolicyARN      *string                   `json:"schedulingPolicyArn,omitempty"`
	State                    string                    `json:"state,omitempty"`
}

// DeleteJobQueueInput is the request for DeleteJobQueue.
type DeleteJobQueueInput struct {
	JobQueue string `json:"jobQueue"`
}

// DescribeJobQueuesInput is the request for DescribeJobQueues.
type DescribeJobQueuesInput struct {
	JobQueues  []string `json:"jobQueues,omitempty"`
	MaxResults *int32   `json:"maxResults,omitempty"`
	NextToken  string   `json:"nextToken,omitempty"`
}

// DescribeJobQueuesOutput is the response for DescribeJobQueues.
type DescribeJobQueuesOutput struct {
	JobQueues []JobQueue `json:"jobQueues,omitempty"`
	NextToken string     `json:"nextToken,omitempty"`
}

// RegisterJobDefinitionInput is the request for RegisterJobDefinition.
type RegisterJobDefinitionInput struct {
	ConsumableResourceProperties document          `json:"consumableResourceProperties,omitempty"`
	ContainerProperties          document          `json:"containerProperties,omitempty"`
	EcsProperties                document          `json:"ecsProperties,omitempty"`
	EksProperties                document          `json:"eksProperties,omitempty"`
	JobDefinitionName            string            `json:"jobDefinitionName"`
	NodeProperties               document          `json:"nodeProperties,omitempty"`
	Parameters                   map[string]string `json:"parameters,omitempty"`
	PlatformCapabilities         []string          `json:"platformCapabilities,omitempty"`
	PropagateTags                bool              `json:"propagateTags,omitempty"`
	RetryStrategy                *RetryStrategy    `json:"retryStrategy,omitempty"`
	SchedulingPriority           *int32            `json:"schedulingPriority,omitempty"`
	Tags                         map[string]string `json:"tags,omitempty"`
	Timeout                      *JobTimeout       `json:"timeout,omitempty"`
	Type                         string            `json:"type"`
}

// RegisterJobDefinitionOutput is the response for RegisterJobDefinition.
type RegisterJobDefinitionOutput struct {
	JobDefinitionARN  string `json:"jobDefinitionArn,omitempty"`
	JobDefinitionName string `json:"jobDefinitionName,omitempty"`
	Revision          int32  `json:"revision,omitempty"`
}

// DeregisterJobDefinitionInput is the request for DeregisterJobDefinition.
type DeregisterJobDefinitionInput struct {
	JobDefinition string `json:"jobDefinition"`
}

// DescribeJobDefinitionsInput is the request for DescribeJobDefinitions.
type DescribeJobDefinitionsInput struct {
	JobDefinitionName string   `json:"jobDefinitionName,omitempty"`
	JobDefinitions    []string `json:"jobDefinitions,omitempty"`
	MaxResults        *int32   `json:"maxResults,omitempty"`
	NextToken         string   `json:"nextToken,omitempty"`
	Status            string   `json:"status,omitempty"`
}

// DescribeJobDefinitionsOutput is the response for DescribeJobDefinitions.
type DescribeJobDefinitionsOutput struct {
	JobDefinitions []JobDefinition `json:"jobDefinitions,omitempty"`
	NextToken      string          `json:"nextToken,omitempty"`
}

// SubmitJobInput is the request for SubmitJob.
type SubmitJobInput struct {
	ArrayProperties            *ArrayProperties  `json:"arrayProperties,omitempty"`
	DependsOn                  []JobDependency   `json:"dependsOn,omitempty"`
	JobDefinition              string            `json:"jobDefinition"`
	JobName                    string            `json:"jobName"`
	JobQueue                   string            `json:"jobQueue"`
	Parameters                 map[string]string `json:"parameters,omitempty"`
	PropagateTags              bool              `json:"propagateTags,omitempty"`
	RetryStrategy              *RetryStrategy    `json:"retryStrategy,omitempty"`
	SchedulingPriorityOverride *int32            `json:"schedulingPriorityOverride,omitempty"`
	ShareIdentifier            string            `json:"shareIdentifier,omitempty"`
	Tags                       map[string]string `json:"tags,omitempty"`
	Timeout                    *JobTimeout       `json:"timeout,omitempty"`
}

// ArrayProperties represents array properties.
type ArrayProperties struct {
	Size *int32 `json:"size,omitempty"`
}

// SubmitJobOutput is the response for SubmitJob.
type SubmitJobOutput struct {
	JobARN  string `json:"jobArn,omitempty"`
	JobID   string `json:"jobId,omitempty"`
	JobName string `json:"jobName,omitempty"`
}

// DescribeJobsInput is the request for DescribeJobs.
type DescribeJobsInput struct {
	Jobs []string `json:"jobs"`
}

// DescribeJobsOutput is the response for DescribeJobs.
type DescribeJobsOutput struct {
	Jobs []Job `json:"jobs,omitempty"`
}

// TerminateJobInput is the request for TerminateJob.
type TerminateJobInput struct {
	JobID  string `json:"jobId"`
	Reason string `json:"reason"`
}

// CreateSchedulingPolicyInput is the request for CreateSchedulingPolicy.
type CreateSchedulingPolicyInput struct {
	FairsharePolicy  *FairsharePolicy  `json:"fairsharePolicy,omitempty"`
	Name             string            `json:"name"`
	QuotaSharePolicy *QuotaSharePolicy `json:"quotaSharePolicy,omitempty"`
	Tags             map[string]string `json:"tags,omitempty"`
}

// CreateSchedulingPolicyOutput is the response for CreateSchedulingPolicy.
type CreateSchedulingPolicyOutput struct {
	ARN  string `json:"arn"`
	Name string `json:"name"`
}

// UpdateSchedulingPolicyInput is the request for UpdateSchedulingPolicy.
type UpdateSchedulingPolicyInput struct {
	ARN              string            `json:"arn"`
	FairsharePolicy  *FairsharePolicy  `json:"fairsharePolicy,omitempty"`
	QuotaSharePolicy *QuotaSharePolicy `json:"quotaSharePolicy,omitempty"`
}

// DeleteSchedulingPolicyInput is the request for DeleteSchedulingPolicy.
type DeleteSchedulingPolicyInput struct {
	ARN string `json:"arn"`
}

// DescribeSchedulingPoliciesInput is the request for DescribeSchedulingPolicies.
type DescribeSchedulingPoliciesInput struct {
	ARNs []string `json:"arns"`
}

// DescribeSchedulingPoliciesOutput is the response for DescribeSchedulingPolicies.
type DescribeSchedulingPoliciesOutput struct {
	SchedulingPolicies []SchedulingPolicy `json:"schedulingPolicies"`
}

// ListSchedulingPoliciesInput is the request for ListSchedulingPolicies.
type ListSchedulingPoliciesInput struct {
	MaxResults *int32 `json:"maxResults,omitempty"`
	NextToken  string `json:"nextToken,omitempty"`
}

// SchedulingPolicyListing is an entry of ListSchedulingPolicies.
type SchedulingPolicyListing struct {
	ARN string `json:"arn"`
}

// ListSchedulingPoliciesOutput is the response for ListSchedulingPolicies.
type ListSchedulingPoliciesOutput struct {
	NextToken          string                    `json:"nextToken,omitempty"`
	SchedulingPolicies []SchedulingPolicyListing `json:"schedulingPolicies"`
}

// TagResourceInput is the request for TagResource.
type TagResourceInput struct {
	Tags map[string]string `json:"tags"`
}

// ListTagsForResourceOutput is the response for ListTagsForResource.
type ListTagsForResourceOutput struct {
	Tags map[string]string `json:"tags"`
}

// Error represents a Batch error.
type Error = service.CodedError

// Timestamp helper for job creation.
func nowMillis() int64 {
	return time.Now().UnixMilli()
}
