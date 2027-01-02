package ecs

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/sivchari/kumo/internal/service"
	"github.com/sivchari/kumo/internal/storage"
)

const (
	defaultRegion = "us-east-1"

	// Status constants.
	statusActive   = "ACTIVE"
	statusInactive = "INACTIVE"
	statusRunning  = "RUNNING"
	statusStopped  = "STOPPED"
	statusDraining = "DRAINING"
	statusPending  = "PENDING"
	statusPrimary  = "PRIMARY"

	defaultClusterName = "default"

	errClusterNotFound = "ClusterNotFoundException"
	msgClusterNotFound = "The specified cluster was not found"
)

// Storage defines the interface for ECS storage operations.
type Storage interface {
	CreateCluster(ctx context.Context, req *CreateClusterRequest) (*Cluster, error)
	DeleteCluster(ctx context.Context, cluster string) (*Cluster, error)
	DescribeClusters(ctx context.Context, clusters []string) ([]Cluster, []Failure, error)
	EditCluster(ctx context.Context, cluster string, edit func(*Cluster)) (*Cluster, error)
	ListClusters(ctx context.Context, maxResults int, nextToken string) ([]string, string, error)

	RegisterTaskDefinition(ctx context.Context, req *RegisterTaskDefinitionRequest) (*TaskDefinition, error)
	DeregisterTaskDefinition(ctx context.Context, taskDefinition string) (*TaskDefinition, error)
	DeleteTaskDefinitions(ctx context.Context, taskDefinitions []string) ([]*TaskDefinition, []Failure)
	ListTaskDefinitions(ctx context.Context, family, status string) []string
	ListTaskDefinitionFamilies(ctx context.Context, prefix, status string) []string

	RunTask(ctx context.Context, req *RunTaskRequest) ([]Task, []Failure, error)
	StopTask(ctx context.Context, cluster, task, reason string) (*Task, error)
	DescribeTasks(ctx context.Context, cluster string, tasks []string) ([]Task, []Failure, error)

	CreateService(ctx context.Context, req *CreateServiceRequest) (*ServiceResource, error)
	DeleteService(ctx context.Context, cluster, service string, force bool) (*ServiceResource, error)
	UpdateService(ctx context.Context, req *UpdateServiceRequest) (*ServiceResource, error)
	DescribeServices(ctx context.Context, cluster string, services []string) ([]ServiceResource, []Failure, error)
	ListServices(ctx context.Context, req *ListServicesRequest) ([]string, error)
	DescribeTaskDefinition(ctx context.Context, taskDefinition string) (*TaskDefinition, error)
	ListTasks(ctx context.Context, req *ListTasksRequest) ([]string, error)
	ServiceOfTask(ctx context.Context, taskArn string) (*ServiceResource, bool)
	ReconcileService(ctx context.Context, serviceArn string, blocks map[string]string) error
	SwapServiceTargets(ctx context.Context, serviceArn string) (current, gone []TaskTarget)
	ListServiceDeployments(ctx context.Context, cluster, service string) ([]ServiceDeployment, error)
	DescribeServiceDeployments(ctx context.Context, arns []string) ([]ServiceDeployment, []Failure)
	PutAccountSetting(ctx context.Context, principal, name, value string)
	DeleteAccountSetting(ctx context.Context, principal, name string) string
	AccountSettings(ctx context.Context, principal string, effective bool) map[string]string
	ListTags(ctx context.Context, arn string) ([]Tag, error)
	EditTags(ctx context.Context, arn string, edit func([]Tag) ([]Tag, error)) error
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
	mu              sync.RWMutex                `json:"-"`
	Clusters        map[string]*Cluster         `json:"clusters"`
	TaskDefinitions map[string]*TaskDefinition  `json:"taskDefinitions"`
	TaskDefFamilies map[string][]string         `json:"taskDefFamilies"`
	Tasks           map[string]*Task            `json:"tasks"`
	Services        map[string]*ServiceResource `json:"services"`
	// ServiceTasks are the running tasks of each service, oldest first.
	ServiceTasks map[string][]string `json:"serviceTasks,omitempty"`
	// ServiceTargets are what each service has registered with target groups.
	ServiceTargets map[string][]TaskTarget `json:"serviceTargets,omitempty"`
	// ServiceHistory are the deployments of each service, oldest first.
	ServiceHistory map[string][]ServiceDeployment `json:"serviceHistory,omitempty"`
	// Settings are the account settings that were put, by principal.
	Settings map[string]map[string]string `json:"settings,omitempty"`
	region   string
	dataDir  string
}

// NewMemoryStorage creates a new in-memory storage.
func NewMemoryStorage(opts ...Option) *MemoryStorage {
	region := os.Getenv("AWS_DEFAULT_REGION")
	if region == "" {
		region = defaultRegion
	}

	s := &MemoryStorage{
		Clusters:        make(map[string]*Cluster),
		TaskDefinitions: make(map[string]*TaskDefinition),
		TaskDefFamilies: make(map[string][]string),
		Tasks:           make(map[string]*Task),
		Services:        make(map[string]*ServiceResource),
		ServiceTasks:    make(map[string][]string),
		ServiceTargets:  make(map[string][]TaskTarget),
		ServiceHistory:  make(map[string][]ServiceDeployment),
		Settings:        make(map[string]map[string]string),
		region:          region,
	}
	for _, o := range opts {
		o(s)
	}

	if s.dataDir != "" {
		_ = storage.Load(s.dataDir, "ecs", s)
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
		m.Clusters = make(map[string]*Cluster)
	}

	if m.TaskDefinitions == nil {
		m.TaskDefinitions = make(map[string]*TaskDefinition)
	}

	if m.TaskDefFamilies == nil {
		m.TaskDefFamilies = make(map[string][]string)
	}

	if m.Tasks == nil {
		m.Tasks = make(map[string]*Task)
	}

	if m.Services == nil {
		m.Services = make(map[string]*ServiceResource)
	}

	if m.ServiceTasks == nil {
		m.ServiceTasks = make(map[string][]string)
	}

	if m.ServiceTargets == nil {
		m.ServiceTargets = make(map[string][]TaskTarget)
	}

	if m.ServiceHistory == nil {
		m.ServiceHistory = make(map[string][]ServiceDeployment)
	}

	if m.Settings == nil {
		m.Settings = make(map[string]map[string]string)
	}

	return nil
}

// saveLocked persists the current state to disk while the caller holds the lock.
func (m *MemoryStorage) saveLocked() {
	if m.dataDir == "" {
		return
	}

	storage.ScheduleSave(m.dataDir, "ecs", m.MarshalJSON)
}

// Close saves the storage state to disk if persistence is enabled.
func (m *MemoryStorage) Close() error {
	if m.dataDir == "" {
		return nil
	}

	if err := storage.Save(m.dataDir, "ecs", m); err != nil {
		return fmt.Errorf("failed to save: %w", err)
	}

	return nil
}

func generateID() string {
	return uuid.New().String()[:8]
}

func newTimestamp() *Timestamp {
	return &Timestamp{Time: time.Now()}
}

func (m *MemoryStorage) clusterArn(name string) string {
	return fmt.Sprintf("arn:aws:ecs:%s:%s:cluster/%s", m.region, service.AccountID(), name)
}

func (m *MemoryStorage) taskDefinitionArn(family string, revision int) string {
	return fmt.Sprintf("arn:aws:ecs:%s:%s:task-definition/%s:%d", m.region, service.AccountID(), family, revision)
}

func (m *MemoryStorage) taskArn(clusterName, taskID string) string {
	return fmt.Sprintf("arn:aws:ecs:%s:%s:task/%s/%s", m.region, service.AccountID(), clusterName, taskID)
}

func (m *MemoryStorage) serviceArn(clusterName, serviceName string) string {
	return fmt.Sprintf("arn:aws:ecs:%s:%s:service/%s/%s", m.region, service.AccountID(), clusterName, serviceName)
}

// CreateCluster creates a new ECS cluster.
func (m *MemoryStorage) CreateCluster(_ context.Context, req *CreateClusterRequest) (*Cluster, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	name := req.ClusterName
	if name == "" {
		name = defaultClusterName
	}

	arn := m.clusterArn(name)

	if existing, ok := m.Clusters[arn]; ok {
		out := *existing

		return &out, nil
	}

	cluster := &Cluster{
		ClusterArn:                      arn,
		ClusterName:                     name,
		Status:                          statusActive,
		Tags:                            req.Tags,
		Settings:                        req.Settings,
		CapacityProviders:               req.CapacityProviders,
		Configuration:                   req.Configuration,
		ServiceConnectDefaults:          req.ServiceConnectDefaults,
		DefaultCapacityProviderStrategy: req.DefaultCapacityProviderStrategy,
	}
	cluster.applyDefaults(m.settingLocked(rootArn(), settingContainerInsights))

	m.Clusters[arn] = cluster

	m.saveLocked()

	out := *cluster

	return &out, nil
}

// DeleteCluster deletes an ECS cluster.
func (m *MemoryStorage) DeleteCluster(_ context.Context, cluster string) (*Cluster, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	arn := m.resolveClusterArn(cluster)

	existing, ok := m.Clusters[arn]
	if !ok {
		return nil, &Error{
			Code:    errClusterNotFound,
			Message: msgClusterNotFound,
		}
	}

	if existing.ActiveServicesCount > 0 {
		return nil, &Error{
			Code:    "ClusterContainsServicesException",
			Message: "The cluster contains active services",
		}
	}

	if existing.RunningTasksCount > 0 {
		return nil, &Error{
			Code:    "ClusterContainsTasksException",
			Message: "The cluster contains running tasks",
		}
	}

	existing.Status = statusInactive

	delete(m.Clusters, arn)
	// Only deleted services and stopped tasks are left; a cluster of the same
	// name starts without them.
	maps.DeleteFunc(m.Services, func(serviceArn string, svc *ServiceResource) bool {
		if svc.ClusterArn != arn {
			return false
		}

		delete(m.ServiceHistory, serviceArn)

		return true
	})
	maps.DeleteFunc(m.Tasks, func(_ string, task *Task) bool { return task.ClusterArn == arn })

	m.saveLocked()

	return existing, nil
}

// DescribeClusters describes ECS clusters.
func (m *MemoryStorage) DescribeClusters(_ context.Context, clusters []string) ([]Cluster, []Failure, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	var (
		result   []Cluster
		failures []Failure
	)

	if len(clusters) == 0 {
		for _, c := range m.Clusters {
			result = append(result, *c)
		}

		return result, failures, nil
	}

	for _, cluster := range clusters {
		arn := m.resolveClusterArn(cluster)

		if c, ok := m.Clusters[arn]; ok {
			result = append(result, *c)
		} else {
			failures = append(failures, Failure{
				Arn:    arn,
				Reason: failureMissing,
			})
		}
	}

	return result, failures, nil
}

// ListClusters lists ECS cluster ARNs.
func (m *MemoryStorage) ListClusters(_ context.Context, _ int, _ string) ([]string, string, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	arns := make([]string, 0, len(m.Clusters))
	for arn := range m.Clusters {
		arns = append(arns, arn)
	}

	return arns, "", nil
}

// RunTask runs a task.
func (m *MemoryStorage) RunTask(_ context.Context, req *RunTaskRequest) ([]Task, []Failure, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	clusterArn := m.resolveClusterArn(req.Cluster)

	cluster, err := m.getOrCreateCluster(clusterArn, req.Cluster)
	if err != nil {
		return nil, nil, err
	}

	td, err := m.runnableDefinitionLocked(req)
	if err != nil {
		return nil, nil, err
	}

	if req.PropagateTags == propagateDefinition {
		req.Tags = mergeTags(td.Tags, req.Tags)
	}

	count := req.Count
	if count == 0 {
		count = 1
	}

	launchType := req.LaunchType
	if launchType == "" {
		launchType = launchTypeEC2
	}

	tasks := m.createTasks(clusterArn, td, req, count, launchType)
	cluster.RunningTasksCount += count

	m.saveLocked()

	return tasks, nil, nil
}

func (m *MemoryStorage) getOrCreateCluster(clusterArn, clusterName string) (*Cluster, error) {
	cluster, ok := m.Clusters[clusterArn]
	if ok {
		return cluster, nil
	}

	if clusterName == "" || clusterName == defaultClusterName {
		cluster = &Cluster{
			ClusterArn:  clusterArn,
			ClusterName: defaultClusterName,
			Status:      statusActive,
		}
		cluster.applyDefaults(m.settingLocked(rootArn(), settingContainerInsights))
		m.Clusters[clusterArn] = cluster

		return cluster, nil
	}

	return nil, &Error{
		Code:    errClusterNotFound,
		Message: msgClusterNotFound,
	}
}

// runnableDefinitionLocked returns the task definition of a RunTask request,
// failing if its tasks cannot run as asked. The caller must hold the lock.
func (m *MemoryStorage) runnableDefinitionLocked(req *RunTaskRequest) (*TaskDefinition, error) {
	arn, err := m.activeDefinitionLocked(req.TaskDefinition)
	if err != nil {
		return nil, err
	}

	td := m.TaskDefinitions[arn]
	if req.LaunchType == launchTypeFargate && checkFargate(td) != nil {
		return nil, &Error{Code: errInvalidParameter, Message: errIncompatibleFargate}
	}

	if td.NetworkMode == networkModeAwsvpc && len(req.NetworkConfiguration.subnets()) == 0 {
		return nil, &Error{Code: errInvalidParameter, Message: msgNetworkRequired}
	}

	return td, nil
}

func (m *MemoryStorage) createTasks(clusterArn string, td *TaskDefinition, req *RunTaskRequest, count int, launchType string) []Task {
	tasks := make([]Task, 0, count)
	tdArn := td.TaskDefinitionArn
	network := m.addressesLocked(req.NetworkConfiguration, req.subnetBlocks)

	for number := range count {
		task := m.createSingleTask(clusterArn, td, tdArn, req, launchType)
		if td.NetworkMode == networkModeAwsvpc {
			network.connect(&task, number)
		}

		m.Tasks[task.TaskArn] = &task
		tasks = append(tasks, task)
	}

	return tasks
}

func (m *MemoryStorage) createSingleTask(clusterArn string, td *TaskDefinition, tdArn string, req *RunTaskRequest, launchType string) Task {
	taskID := generateID()
	containers := m.createContainersFromDefinitions(td.ContainerDefinitions)
	clusterName := extractClusterName(clusterArn)

	return Task{
		TaskArn:           m.taskArn(clusterName, taskID),
		ClusterArn:        clusterArn,
		TaskDefinitionArn: tdArn,
		LastStatus:        statusRunning,
		DesiredStatus:     statusRunning,
		CPU:               td.CPU,
		Memory:            td.Memory,
		Containers:        containers,
		StartedAt:         newTimestamp(),
		Group:             req.Group,
		StartedBy:         req.StartedBy,
		LaunchType:        launchType,
		Tags:              req.Tags,
	}
}

func (m *MemoryStorage) createContainersFromDefinitions(defs []ContainerDefinition) []Container {
	containers := make([]Container, 0, len(defs))

	for i := range defs {
		containers = append(containers, Container{
			ContainerArn: fmt.Sprintf("arn:aws:ecs:%s:%s:container/%s", m.region, service.AccountID(), generateID()),
			Name:         defs[i].Name(),
			Image:        defs[i].Image(),
			LastStatus:   statusRunning,
		})
	}

	return containers
}

// StopTask stops a running task.
func (m *MemoryStorage) StopTask(_ context.Context, cluster, taskID, reason string) (*Task, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	clusterArn := m.resolveClusterArn(cluster)

	task, ok := m.Tasks[taskID]
	if !ok {
		// Try to find by short ID.
		for arn, t := range m.Tasks {
			if strings.HasSuffix(arn, "/"+taskID) && t.ClusterArn == clusterArn {
				task = t

				break
			}
		}
	}

	if task == nil {
		return nil, &Error{
			Code:    "InvalidParameterException",
			Message: "The specified task was not found",
		}
	}

	m.stopTaskLocked(task, reason)

	m.saveLocked()

	out := *task

	return &out, nil
}

// DescribeTasks describes tasks.
func (m *MemoryStorage) DescribeTasks(_ context.Context, cluster string, taskIDs []string) ([]Task, []Failure, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	clusterArn := m.resolveClusterArn(cluster)

	var (
		tasks    []Task
		failures []Failure
	)

	for _, taskID := range taskIDs {
		found := false

		for arn, task := range m.Tasks {
			if task.ClusterArn != clusterArn {
				continue
			}

			if arn == taskID || strings.HasSuffix(arn, "/"+taskID) {
				tasks = append(tasks, *task)
				found = true

				break
			}
		}

		if !found {
			failures = append(failures, Failure{
				Arn:    taskID,
				Reason: failureMissing,
			})
		}
	}

	return tasks, failures, nil
}

// CreateService creates an ECS service.
func (m *MemoryStorage) CreateService(_ context.Context, req *CreateServiceRequest) (*ServiceResource, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	clusterArn := m.resolveClusterArn(req.Cluster)

	cluster, ok := m.Clusters[clusterArn]
	if !ok {
		return nil, &Error{
			Code:    errClusterNotFound,
			Message: msgClusterNotFound,
		}
	}

	clusterName := extractClusterName(clusterArn)
	arn := m.serviceArn(clusterName, req.ServiceName)

	// A deleted service leaves its name free.
	if existing, ok := m.Services[arn]; ok && existing.Status != statusInactive {
		return nil, &Error{
			Code:    "ServiceAlreadyExistsException",
			Message: "A service with that name already exists",
		}
	}

	taskDefinition, err := m.activeDefinitionLocked(req.TaskDefinition)
	if err != nil {
		return nil, err
	}

	svc := newServiceResource(arn, clusterArn, taskDefinition, req)
	m.Services[arn] = svc
	// The history is that of this service, not of a deleted one of its name.
	delete(m.ServiceHistory, arn)

	cluster.ActiveServicesCount++

	m.saveLocked()

	return svc.clone(), nil
}

// DeleteService deletes an ECS service.
func (m *MemoryStorage) DeleteService(_ context.Context, cluster, service string, force bool) (*ServiceResource, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	svc, ok := m.findServiceLocked(m.resolveClusterArn(cluster), service)
	if !ok || svc.Status == statusInactive {
		return nil, &Error{Code: errServiceNotFound, Message: msgServiceNotFound}
	}

	if svc.DesiredCount > 0 && !force {
		return nil, &Error{Code: errInvalidParameter, Message: "The service cannot be stopped while it is scaled above 0."}
	}

	// The service stays to be described as INACTIVE, which Terraform waits for.
	svc.Status = statusInactive

	if c, ok := m.Clusters[svc.ClusterArn]; ok && c.ActiveServicesCount > 0 {
		c.ActiveServicesCount--
	}

	m.saveLocked()

	out := svc.clone()
	out.Status = statusDraining

	return out, nil
}

// UpdateService updates an ECS service.
func (m *MemoryStorage) UpdateService(_ context.Context, req *UpdateServiceRequest) (*ServiceResource, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	svc, ok := m.findServiceLocked(m.resolveClusterArn(req.Cluster), req.Service)
	if !ok {
		return nil, &Error{Code: errServiceNotFound, Message: msgServiceNotFound}
	}

	if svc.Status == statusInactive {
		return nil, &Error{Code: errServiceNotActive, Message: "The specified service is not active"}
	}

	taskDefinition := svc.TaskDefinition

	if req.TaskDefinition != "" {
		var err error

		taskDefinition, err = m.activeDefinitionLocked(req.TaskDefinition)
		if err != nil {
			return nil, err
		}
	}

	svc.update(req, taskDefinition)

	m.saveLocked()

	return svc.clone(), nil
}

// Helper methods.

func (m *MemoryStorage) resolveClusterArn(cluster string) string {
	if cluster == "" {
		return m.clusterArn(defaultClusterName)
	}

	if strings.HasPrefix(cluster, "arn:") {
		return cluster
	}

	return m.clusterArn(cluster)
}

func (m *MemoryStorage) resolveTaskDefinitionArn(taskDefinition string) string {
	if strings.HasPrefix(taskDefinition, "arn:") {
		return taskDefinition
	}

	// Try family:revision format.
	parts := strings.Split(taskDefinition, ":")
	if len(parts) == 2 {
		return fmt.Sprintf("arn:aws:ecs:%s:%s:task-definition/%s", m.region, service.AccountID(), taskDefinition)
	}

	// Try to find latest revision.
	if arns, ok := m.TaskDefFamilies[taskDefinition]; ok && len(arns) > 0 {
		return arns[len(arns)-1]
	}

	return fmt.Sprintf("arn:aws:ecs:%s:%s:task-definition/%s:1", m.region, service.AccountID(), taskDefinition)
}

func extractClusterName(arn string) string {
	parts := strings.Split(arn, "/")
	if len(parts) > 1 {
		return parts[len(parts)-1]
	}

	return arn
}
