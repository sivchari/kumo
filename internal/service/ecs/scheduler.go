package ecs

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
)

const (
	networkModeAwsvpc = "awsvpc"

	healthUnknown = "UNKNOWN"

	deploymentPrefix = "ecs-svc/"
)

// Network tells the addresses of the subnets that tasks go into.
type Network interface {
	// SubnetBlocks returns the IPv4 block of each subnet that exists.
	SubnetBlocks(ctx context.Context, ids []string) map[string]string
}

// SetNetwork gives the tasks of the awsvpc mode addresses of their subnets.
func (s *Service) SetNetwork(network Network) {
	s.network = network
}

// blocksOf returns the blocks of the subnets of the configuration that are
// known.
func (s *Service) blocksOf(ctx context.Context, network *NetworkConfiguration) map[string]string {
	if s.network == nil || len(network.subnets()) == 0 {
		return nil
	}

	return s.network.SubnetBlocks(ctx, network.subnets())
}

// runTasks runs the tasks that a request asks for.
func (s *Service) runTasks(ctx context.Context, req *RunTaskRequest) ([]Task, []Failure, error) {
	req.subnetBlocks = s.blocksOf(ctx, req.NetworkConfiguration)

	tasks, failures, err := s.storage.RunTask(ctx, req)
	if err != nil {
		return nil, nil, fmt.Errorf("run task: %w", err)
	}

	return tasks, failures, nil
}

// schedule starts and stops the tasks of a service until it runs what it wants.
// The caller must hold the scheduling lock, which keeps the tasks of one change
// apart from those of the next.
func (s *Service) schedule(ctx context.Context, svc *ServiceResource) error {
	if err := s.storage.ReconcileService(ctx, svc.ServiceArn, s.blocksOf(ctx, svc.NetworkConfiguration)); err != nil {
		return fmt.Errorf("reconcile service %s: %w", svc.ServiceName, err)
	}

	s.syncTargets(ctx, svc.ServiceArn)

	return nil
}

// createAndSchedule creates a service that can run and starts its tasks.
func (s *Service) createAndSchedule(ctx context.Context, req *CreateServiceRequest) (*ServiceResource, error) {
	if err := s.checkCreate(ctx, req); err != nil {
		return nil, err
	}

	svc, err := s.storage.CreateService(ctx, req)
	if err != nil {
		return nil, fmt.Errorf("create service: %w", err)
	}

	return svc, s.schedule(ctx, svc)
}

// updateAndSchedule updates a service to one that can run and brings its tasks
// in line.
func (s *Service) updateAndSchedule(ctx context.Context, req *UpdateServiceRequest) (*ServiceResource, error) {
	if err := s.checkUpdate(ctx, req); err != nil {
		return nil, err
	}

	svc, err := s.storage.UpdateService(ctx, req)
	if err != nil {
		return nil, fmt.Errorf("update service: %w", err)
	}

	return svc, s.schedule(ctx, svc)
}

// rescheduleOwner replaces a task of a service that stopped.
func (s *Service) rescheduleOwner(r *http.Request, taskArn string) error {
	svc, ok := s.storage.ServiceOfTask(r.Context(), taskArn)
	if !ok {
		return nil
	}

	return s.schedule(r.Context(), svc)
}

// primaryDeploymentID returns the ID of the deployment that runs tasks.
func (s *ServiceResource) primaryDeploymentID() string {
	if len(s.Deployments) == 0 {
		return ""
	}

	return s.Deployments[0].ID
}

func newDeploymentID() string {
	return deploymentPrefix + generateID()
}

// ServiceOfTask returns the service that runs the task.
func (m *MemoryStorage) ServiceOfTask(_ context.Context, taskArn string) (*ServiceResource, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	for serviceArn, tasks := range m.ServiceTasks {
		if svc, ok := m.Services[serviceArn]; ok && slices.Contains(tasks, taskArn) {
			return svc.clone(), true
		}
	}

	return nil, false
}

// ReconcileService starts and stops tasks until the service runs as many as it
// wants, all of its current deployment. blocks are the IPv4 blocks of its
// subnets that are known.
func (m *MemoryStorage) ReconcileService(_ context.Context, serviceArn string, blocks map[string]string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	svc, ok := m.Services[serviceArn]
	if !ok {
		return nil
	}

	want := 0
	if svc.Status == statusActive {
		want = svc.DesiredCount
	}

	kept, stopped := m.keptTasksLocked(svc, want)

	definition := m.TaskDefinitions[svc.TaskDefinition]
	network := m.addressesLocked(svc.NetworkConfiguration, blocks)

	var started []string

	for definition != nil && len(kept) < want {
		task := m.startServiceTaskLocked(svc, definition, len(kept), network)
		kept = append(kept, task.TaskArn)
		started = append(started, task.TaskArn)
	}

	if len(kept) == 0 {
		delete(m.ServiceTasks, serviceArn)
	} else {
		m.ServiceTasks[serviceArn] = kept
	}

	svc.RunningCount, svc.PendingCount = len(kept), want-len(kept)
	if len(svc.Deployments) > 0 {
		svc.Deployments = slices.Clone(svc.Deployments)
		svc.Deployments[0].RunningCount, svc.Deployments[0].PendingCount = svc.RunningCount, svc.PendingCount
	}

	m.settleLocked(svc, started, stopped)
	m.saveLocked()

	return nil
}

// keptTasksLocked stops the tasks of the service that are of an older
// deployment or more than want, newest first, and returns the others and those
// it stopped. The caller must hold the lock.
func (m *MemoryStorage) keptTasksLocked(svc *ServiceResource, want int) (kept, stopped []string) {
	deployment := svc.primaryDeploymentID()

	for _, arn := range m.ServiceTasks[svc.ServiceArn] {
		task, ok := m.Tasks[arn]

		switch {
		case !ok || task.LastStatus == statusStopped:
		case task.StartedBy != deployment || len(kept) >= want:
			m.stopTaskLocked(task, "Scaling activity initiated by (deployment "+deployment+")")

			stopped = append(stopped, arn)
		default:
			kept = append(kept, arn)
		}
	}

	return kept, stopped
}

// startServiceTaskLocked starts one task of the service, the number of which
// says which subnet it goes into. The caller must hold the lock.
func (m *MemoryStorage) startServiceTaskLocked(svc *ServiceResource, definition *TaskDefinition, number int, network *addresses) *Task {
	request := &RunTaskRequest{Group: "service:" + svc.ServiceName}

	switch svc.PropagateTags {
	case propagateService:
		request.Tags = svc.Tags
	case propagateDefinition:
		request.Tags = definition.Tags
	}

	task := m.createSingleTask(svc.ClusterArn, definition, definition.TaskDefinitionArn, request, svc.LaunchType)
	task.StartedBy = svc.primaryDeploymentID()
	task.HealthStatus = healthUnknown

	if definition.NetworkMode == networkModeAwsvpc {
		network.connect(&task, number)
	}

	m.Tasks[task.TaskArn] = &task

	if cluster, ok := m.Clusters[svc.ClusterArn]; ok {
		cluster.RunningTasksCount++
	}

	return &task
}

// stopTaskLocked stops a task that is not stopped yet. The caller must hold the
// lock.
func (m *MemoryStorage) stopTaskLocked(task *Task, reason string) {
	if task.LastStatus == statusStopped {
		return
	}

	task.LastStatus = statusStopped
	task.DesiredStatus = statusStopped
	task.StoppedAt = newTimestamp()
	task.StoppedReason = reason
	// A response may hold the old containers still.
	task.Containers = slices.Clone(task.Containers)

	for i := range task.Containers {
		task.Containers[i].LastStatus = statusStopped
	}

	if c, ok := m.Clusters[task.ClusterArn]; ok && c.RunningTasksCount > 0 {
		c.RunningTasksCount--
	}
}

// ListTasks returns the ARNs of the tasks of a cluster that match the request,
// in order.
func (m *MemoryStorage) ListTasks(_ context.Context, req *ListTasksRequest) ([]string, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	clusterArn := m.resolveClusterArn(req.Cluster)
	if _, ok := m.Clusters[clusterArn]; !ok {
		return nil, &Error{Code: errClusterNotFound, Message: msgClusterNotFound}
	}

	if req.ServiceName != "" {
		if svc, ok := m.findServiceLocked(clusterArn, req.ServiceName); !ok || svc.Status == statusInactive {
			return nil, &Error{Code: errServiceNotFound, Message: msgServiceNotFound}
		}
	}

	desired := req.DesiredStatus
	if desired == "" {
		desired = statusRunning
	}

	arns := []string{}

	for arn, task := range m.Tasks {
		if task.ClusterArn == clusterArn && task.DesiredStatus == desired && req.matches(task) {
			arns = append(arns, arn)
		}
	}

	slices.Sort(arns)

	return arns, nil
}

// matches reports whether the task passes the filters of the request.
func (r *ListTasksRequest) matches(task *Task) bool {
	// A task definition ARN ends in the family and the revision.
	definition := task.TaskDefinitionArn[strings.LastIndex(task.TaskDefinitionArn, "/")+1:]
	family, _, _ := strings.Cut(definition, ":")

	return (r.ServiceName == "" || task.Group == "service:"+extractClusterName(r.ServiceName)) &&
		(r.Family == "" || r.Family == family) &&
		(r.LaunchType == "" || r.LaunchType == task.LaunchType) &&
		(r.StartedBy == "" || r.StartedBy == task.StartedBy) &&
		(r.ContainerInstance == "" || r.ContainerInstance == task.ContainerInstanceArn)
}
