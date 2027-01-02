package ecs

import (
	"encoding/json"
	"fmt"
	"time"
)

// Timestamp is a custom time type that marshals to Unix epoch seconds for AWS SDK compatibility.
type Timestamp struct {
	time.Time
}

// MarshalJSON marshals the timestamp as Unix epoch seconds (float).
func (t Timestamp) MarshalJSON() ([]byte, error) {
	if t.IsZero() {
		return []byte("null"), nil
	}

	b, err := json.Marshal(float64(t.Unix()) + float64(t.Nanosecond())/1e9)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal timestamp: %w", err)
	}

	return b, nil
}

// UnmarshalJSON unmarshals a Unix epoch seconds value to a timestamp.
func (t *Timestamp) UnmarshalJSON(data []byte) error {
	var v float64
	if err := json.Unmarshal(data, &v); err != nil {
		return fmt.Errorf("failed to unmarshal timestamp: %w", err)
	}

	sec := int64(v)
	nsec := int64((v - float64(sec)) * 1e9)
	t.Time = time.Unix(sec, nsec)

	return nil
}

// Cluster represents an ECS cluster.
type Cluster struct {
	ClusterArn                        string `json:"clusterArn"`
	ClusterName                       string `json:"clusterName"`
	Status                            string `json:"status"`
	RegisteredContainerInstancesCount int    `json:"registeredContainerInstancesCount"`
	RunningTasksCount                 int    `json:"runningTasksCount"`
	PendingTasksCount                 int    `json:"pendingTasksCount"`
	ActiveServicesCount               int    `json:"activeServicesCount"`
	Tags                              []Tag  `json:"tags,omitempty"`

	Settings          []ClusterSetting `json:"settings,omitempty"`
	CapacityProviders []string         `json:"capacityProviders"`
	// These are kept and reported as they were given.
	Configuration                   json.RawMessage `json:"configuration,omitempty"`
	ServiceConnectDefaults          json.RawMessage `json:"serviceConnectDefaults,omitempty"`
	DefaultCapacityProviderStrategy json.RawMessage `json:"defaultCapacityProviderStrategy,omitempty"`
}

// TaskDefinition represents an ECS task definition.
type TaskDefinition struct {
	TaskDefinitionArn       string                `json:"taskDefinitionArn,omitempty"`
	Family                  string                `json:"family"`
	Revision                int                   `json:"revision,omitempty"`
	Status                  string                `json:"status,omitempty"`
	ContainerDefinitions    []ContainerDefinition `json:"containerDefinitions"`
	CPU                     string                `json:"cpu,omitempty"`
	Memory                  string                `json:"memory,omitempty"`
	NetworkMode             string                `json:"networkMode,omitempty"`
	RequiresCompatibilities []string              `json:"requiresCompatibilities,omitempty"`
	ExecutionRoleArn        string                `json:"executionRoleArn,omitempty"`
	TaskRoleArn             string                `json:"taskRoleArn,omitempty"`
	Tags                    []Tag                 `json:"tags,omitempty"`
	Compatibilities         []string              `json:"compatibilities,omitempty"`
	RegisteredAt            *Timestamp            `json:"registeredAt,omitempty"`
	RegisteredBy            string                `json:"registeredBy,omitempty"`
	DeregisteredAt          *Timestamp            `json:"deregisteredAt,omitempty"`
	DeleteRequestedAt       *Timestamp            `json:"deleteRequestedAt,omitempty"`
	// Members are the others, such as volumes and runtimePlatform.
	Members Members `json:"-"`
}

// KeyValuePair represents a key-value pair.
type KeyValuePair struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// Task represents a running task.
type Task struct {
	TaskArn              string      `json:"taskArn"`
	ClusterArn           string      `json:"clusterArn"`
	TaskDefinitionArn    string      `json:"taskDefinitionArn"`
	ContainerInstanceArn string      `json:"containerInstanceArn,omitempty"`
	LastStatus           string      `json:"lastStatus"`
	DesiredStatus        string      `json:"desiredStatus"`
	CPU                  string      `json:"cpu,omitempty"`
	Memory               string      `json:"memory,omitempty"`
	Containers           []Container `json:"containers"`
	StartedAt            *Timestamp  `json:"startedAt,omitempty"`
	StoppedAt            *Timestamp  `json:"stoppedAt,omitempty"`
	StoppedReason        string      `json:"stoppedReason,omitempty"`
	Group                string      `json:"group,omitempty"`
	LaunchType           string      `json:"launchType,omitempty"`
	Tags                 []Tag       `json:"tags,omitempty"`
	// StartedBy is the deployment of the service that started the task.
	StartedBy    string       `json:"startedBy,omitempty"`
	HealthStatus string       `json:"healthStatus,omitempty"`
	Attachments  []Attachment `json:"attachments,omitempty"`
}

// Attachment is the network interface of a task of the awsvpc mode.
type Attachment struct {
	ID      string         `json:"id"`
	Type    string         `json:"type"`
	Status  string         `json:"status"`
	Details []KeyValuePair `json:"details"`
}

// NetworkInterface is where a container is reached.
type NetworkInterface struct {
	AttachmentID       string `json:"attachmentId"`
	PrivateIPv4Address string `json:"privateIpv4Address"`
}

// ListTasksRequest represents a ListTasks request.
type ListTasksRequest struct {
	Cluster           string `json:"cluster,omitempty"`
	ServiceName       string `json:"serviceName,omitempty"`
	Family            string `json:"family,omitempty"`
	DesiredStatus     string `json:"desiredStatus,omitempty"`
	LaunchType        string `json:"launchType,omitempty"`
	StartedBy         string `json:"startedBy,omitempty"`
	ContainerInstance string `json:"containerInstance,omitempty"`
	MaxResults        int    `json:"maxResults,omitempty"`
	NextToken         string `json:"nextToken,omitempty"`
}

// ListTasksResponse represents a ListTasks response.
type ListTasksResponse struct {
	TaskArns  []string `json:"taskArns"`
	NextToken string   `json:"nextToken,omitempty"`
}

// Container represents a container in a task.
type Container struct {
	ContainerArn    string           `json:"containerArn"`
	Name            string           `json:"name"`
	Image           string           `json:"image,omitempty"`
	LastStatus      string           `json:"lastStatus"`
	ExitCode        *int             `json:"exitCode,omitempty"`
	Reason          string           `json:"reason,omitempty"`
	NetworkBindings []NetworkBinding `json:"networkBindings,omitempty"`
	// NetworkInterfaces are those of a task of the awsvpc mode.
	NetworkInterfaces []NetworkInterface `json:"networkInterfaces,omitempty"`
}

// NetworkBinding represents a network binding.
type NetworkBinding struct {
	BindIP        string `json:"bindIp,omitempty"`
	ContainerPort int    `json:"containerPort"`
	HostPort      int    `json:"hostPort,omitempty"`
	Protocol      string `json:"protocol,omitempty"`
}

// ServiceResource represents an ECS service.
type ServiceResource struct {
	ServiceArn     string       `json:"serviceArn"`
	ServiceName    string       `json:"serviceName"`
	ClusterArn     string       `json:"clusterArn"`
	TaskDefinition string       `json:"taskDefinition"`
	DesiredCount   int          `json:"desiredCount"`
	RunningCount   int          `json:"runningCount"`
	PendingCount   int          `json:"pendingCount"`
	LaunchType     string       `json:"launchType,omitempty"`
	Status         string       `json:"status"`
	Deployments    []Deployment `json:"deployments,omitempty"`
	Tags           []Tag        `json:"tags,omitempty"`
	// LoadBalancers is reported when it is empty too, as Terraform keeps what it
	// knows of a member that is absent.
	LoadBalancers        []LoadBalancer        `json:"loadBalancers"`
	NetworkConfiguration *NetworkConfiguration `json:"networkConfiguration,omitempty"`
	SchedulingStrategy   string                `json:"schedulingStrategy,omitempty"`
	DeploymentController *DeploymentController `json:"deploymentController,omitempty"`
	RoleArn              string                `json:"roleArn,omitempty"`
	CreatedAt            *Timestamp            `json:"createdAt,omitempty"`
	CreatedBy            string                `json:"createdBy,omitempty"`
	// Events are what happened to the tasks of the service, newest first.
	Events []ServiceEvent `json:"events"`
	ServiceSettings
}

// ServiceSettings are the members of a service that kumo keeps and reports as
// they were given, since Terraform reads them back.
type ServiceSettings struct {
	DeploymentConfiguration       map[string]any  `json:"deploymentConfiguration,omitempty"`
	HealthCheckGracePeriodSeconds *int            `json:"healthCheckGracePeriodSeconds,omitempty"`
	PlatformVersion               string          `json:"platformVersion,omitempty"`
	PropagateTags                 string          `json:"propagateTags,omitempty"`
	CapacityProviderStrategy      json.RawMessage `json:"capacityProviderStrategy,omitempty"`
	// Members are those of keptServiceMembers that were given.
	Members Members `json:"-"`
}

// LoadBalancer is the container of a service that a load balancer sends to.
type LoadBalancer struct {
	TargetGroupArn   string `json:"targetGroupArn,omitempty"`
	LoadBalancerName string `json:"loadBalancerName,omitempty"`
	ContainerName    string `json:"containerName,omitempty"`
	ContainerPort    int    `json:"containerPort,omitempty"`
}

// NetworkConfiguration is the network of the tasks of the awsvpc mode.
type NetworkConfiguration struct {
	AwsvpcConfiguration *AwsvpcConfiguration `json:"awsvpcConfiguration,omitempty"`
}

// AwsvpcConfiguration names the subnets and security groups of the tasks.
type AwsvpcConfiguration struct {
	Subnets        []string `json:"subnets"`
	SecurityGroups []string `json:"securityGroups,omitempty"`
	AssignPublicIP string   `json:"assignPublicIp,omitempty"`
}

// DeploymentController names what deploys a service.
type DeploymentController struct {
	Type string `json:"type"`
}

// Deployment represents a service deployment.
type Deployment struct {
	ID             string     `json:"id"`
	Status         string     `json:"status"`
	TaskDefinition string     `json:"taskDefinition"`
	DesiredCount   int        `json:"desiredCount"`
	RunningCount   int        `json:"runningCount"`
	PendingCount   int        `json:"pendingCount"`
	CreatedAt      *Timestamp `json:"createdAt,omitempty"`
	UpdatedAt      *Timestamp `json:"updatedAt,omitempty"`
	// RolloutState is how far a deployment of the ECS controller has got.
	RolloutState       string `json:"rolloutState,omitempty"`
	RolloutStateReason string `json:"rolloutStateReason,omitempty"`
}

// Tag represents a resource tag.
type Tag struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

// Request types.

// CreateClusterRequest represents a CreateCluster request.
type CreateClusterRequest struct {
	ClusterName                     string           `json:"clusterName"`
	Tags                            []Tag            `json:"tags,omitempty"`
	Settings                        []ClusterSetting `json:"settings,omitempty"`
	Configuration                   json.RawMessage  `json:"configuration,omitempty"`
	ServiceConnectDefaults          json.RawMessage  `json:"serviceConnectDefaults,omitempty"`
	CapacityProviders               []string         `json:"capacityProviders,omitempty"`
	DefaultCapacityProviderStrategy json.RawMessage  `json:"defaultCapacityProviderStrategy,omitempty"`
}

// validate fails if no cluster can be created as the request asks.
func (r *CreateClusterRequest) validate() error {
	if err := checkTags(r.Tags); err != nil {
		return err
	}

	if err := checkClusterSettings(r.Settings); err != nil {
		return err
	}

	return checkCapacityProviders(r.CapacityProviders, r.DefaultCapacityProviderStrategy)
}

// DeleteClusterRequest represents a DeleteCluster request.
type DeleteClusterRequest struct {
	Cluster string `json:"cluster"`
}

// DescribeClustersRequest represents a DescribeClusters request.
type DescribeClustersRequest struct {
	Clusters []string `json:"clusters,omitempty"`
	Include  []string `json:"include,omitempty"`
}

// ListClustersRequest represents a ListClusters request.
type ListClustersRequest struct {
	MaxResults int    `json:"maxResults,omitempty"`
	NextToken  string `json:"nextToken,omitempty"`
}

// RegisterTaskDefinitionRequest represents a RegisterTaskDefinition request,
// which has the members of the task definition it asks for.
type RegisterTaskDefinitionRequest struct {
	TaskDefinition
}

// DeregisterTaskDefinitionRequest represents a DeregisterTaskDefinition request.
type DeregisterTaskDefinitionRequest struct {
	TaskDefinition string `json:"taskDefinition"`
}

// RunTaskRequest represents a RunTask request.
type RunTaskRequest struct {
	Cluster        string `json:"cluster,omitempty"`
	TaskDefinition string `json:"taskDefinition"`
	Count          int    `json:"count,omitempty"`
	LaunchType     string `json:"launchType,omitempty"`
	Group          string `json:"group,omitempty"`
	StartedBy      string `json:"startedBy,omitempty"`
	Tags           []Tag  `json:"tags,omitempty"`
	PropagateTags  string `json:"propagateTags,omitempty"`
	// NetworkConfiguration is required by tasks of the awsvpc mode.
	NetworkConfiguration *NetworkConfiguration `json:"networkConfiguration,omitempty"`
	// subnetBlocks are the blocks of those subnets, which the service looks up.
	subnetBlocks map[string]string
}

// StopTaskRequest represents a StopTask request.
type StopTaskRequest struct {
	Cluster string `json:"cluster,omitempty"`
	Task    string `json:"task"`
	Reason  string `json:"reason,omitempty"`
}

// DescribeTasksRequest represents a DescribeTasks request.
type DescribeTasksRequest struct {
	Cluster string   `json:"cluster,omitempty"`
	Tasks   []string `json:"tasks"`
	Include []string `json:"include,omitempty"`
}

// CreateServiceRequest represents a CreateService request.
type CreateServiceRequest struct {
	Cluster              string                `json:"cluster,omitempty"`
	ServiceName          string                `json:"serviceName"`
	TaskDefinition       string                `json:"taskDefinition"`
	DesiredCount         int                   `json:"desiredCount"`
	LaunchType           string                `json:"launchType,omitempty"`
	Tags                 []Tag                 `json:"tags,omitempty"`
	LoadBalancers        []LoadBalancer        `json:"loadBalancers,omitempty"`
	NetworkConfiguration *NetworkConfiguration `json:"networkConfiguration,omitempty"`
	SchedulingStrategy   string                `json:"schedulingStrategy,omitempty"`
	DeploymentController *DeploymentController `json:"deploymentController,omitempty"`
	Role                 string                `json:"role,omitempty"`
	ServiceSettings
}

// DescribeServicesRequest represents a DescribeServices request.
type DescribeServicesRequest struct {
	Cluster  string   `json:"cluster,omitempty"`
	Services []string `json:"services"`
	Include  []string `json:"include,omitempty"`
}

// DescribeServicesResponse represents a DescribeServices response.
type DescribeServicesResponse struct {
	Services []ServiceResource `json:"services"`
	Failures []Failure         `json:"failures"`
}

// ListServicesRequest represents a ListServices request.
type ListServicesRequest struct {
	Cluster            string `json:"cluster,omitempty"`
	LaunchType         string `json:"launchType,omitempty"`
	SchedulingStrategy string `json:"schedulingStrategy,omitempty"`
	MaxResults         int    `json:"maxResults,omitempty"`
	NextToken          string `json:"nextToken,omitempty"`
}

// ListServicesResponse represents a ListServices response.
type ListServicesResponse struct {
	ServiceArns []string `json:"serviceArns"`
	NextToken   string   `json:"nextToken,omitempty"`
}

// DescribeTaskDefinitionRequest represents a DescribeTaskDefinition request.
type DescribeTaskDefinitionRequest struct {
	TaskDefinition string   `json:"taskDefinition"`
	Include        []string `json:"include,omitempty"`
}

// DescribeTaskDefinitionResponse represents a DescribeTaskDefinition response.
type DescribeTaskDefinitionResponse struct {
	TaskDefinition *TaskDefinition `json:"taskDefinition"`
	Tags           []Tag           `json:"tags,omitempty"`
}

// DeleteServiceRequest represents a DeleteService request.
type DeleteServiceRequest struct {
	Cluster string `json:"cluster,omitempty"`
	Service string `json:"service"`
	Force   bool   `json:"force,omitempty"`
}

// UpdateServiceRequest represents an UpdateService request.
type UpdateServiceRequest struct {
	Cluster        string `json:"cluster,omitempty"`
	Service        string `json:"service"`
	TaskDefinition string `json:"taskDefinition,omitempty"`
	DesiredCount   *int   `json:"desiredCount,omitempty"`
	// LoadBalancers is absent when the request leaves them, and empty when it
	// removes them.
	LoadBalancers        []LoadBalancer        `json:"loadBalancers,omitempty"`
	NetworkConfiguration *NetworkConfiguration `json:"networkConfiguration,omitempty"`
	ForceNewDeployment   bool                  `json:"forceNewDeployment,omitempty"`
	ServiceSettings
}

// Response types.

// CreateClusterResponse represents a CreateCluster response.
type CreateClusterResponse struct {
	Cluster *Cluster `json:"cluster"`
}

// DeleteClusterResponse represents a DeleteCluster response.
type DeleteClusterResponse struct {
	Cluster *Cluster `json:"cluster"`
}

// DescribeClustersResponse represents a DescribeClusters response.
type DescribeClustersResponse struct {
	Clusters []Cluster `json:"clusters"`
	Failures []Failure `json:"failures,omitempty"`
}

// ListClustersResponse represents a ListClusters response.
type ListClustersResponse struct {
	ClusterArns []string `json:"clusterArns"`
	NextToken   string   `json:"nextToken,omitempty"`
}

// RegisterTaskDefinitionResponse represents a RegisterTaskDefinition response.
type RegisterTaskDefinitionResponse struct {
	TaskDefinition *TaskDefinition `json:"taskDefinition"`
	Tags           []Tag           `json:"tags,omitempty"`
}

// DeregisterTaskDefinitionResponse represents a DeregisterTaskDefinition response.
type DeregisterTaskDefinitionResponse struct {
	TaskDefinition *TaskDefinition `json:"taskDefinition"`
}

// RunTaskResponse represents a RunTask response.
type RunTaskResponse struct {
	Tasks    []Task    `json:"tasks"`
	Failures []Failure `json:"failures,omitempty"`
}

// StopTaskResponse represents a StopTask response.
type StopTaskResponse struct {
	Task *Task `json:"task"`
}

// DescribeTasksResponse represents a DescribeTasks response.
type DescribeTasksResponse struct {
	Tasks    []Task    `json:"tasks"`
	Failures []Failure `json:"failures,omitempty"`
}

// CreateServiceResponse represents a CreateService response.
type CreateServiceResponse struct {
	Service *ServiceResource `json:"service"`
}

// DeleteServiceResponse represents a DeleteService response.
type DeleteServiceResponse struct {
	Service *ServiceResource `json:"service"`
}

// UpdateServiceResponse represents an UpdateService response.
type UpdateServiceResponse struct {
	Service *ServiceResource `json:"service"`
}

// Failure represents a failure in a batch operation.
type Failure struct {
	Arn    string `json:"arn,omitempty"`
	Reason string `json:"reason"`
}

// Error represents an ECS error.
type Error struct {
	Code    string
	Message string
}

// Error implements the error interface.
func (e *Error) Error() string {
	return e.Code + ": " + e.Message
}
