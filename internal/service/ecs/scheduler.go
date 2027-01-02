package ecs

import (
	"context"
	"fmt"
	"net/http"
	"net/netip"
	"slices"
	"strings"

	"github.com/google/uuid"
)

const (
	networkModeAwsvpc = "awsvpc"

	attachmentNetworkInterface = "ElasticNetworkInterface"
	attachmentAttached         = "ATTACHED"
	detailSubnet               = "subnetId"
	detailPrivateAddress       = "privateIPv4Address"

	healthUnknown = "UNKNOWN"

	deploymentPrefix = "ecs-svc/"

	// fallbackBlock holds the addresses of tasks in subnets that EC2 does not
	// have.
	fallbackBlock = "10.0.0.0/16"
	// reservedAddresses are the addresses AWS keeps at the start of a subnet.
	reservedAddresses = 4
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

// schedule starts and stops the tasks of a service until it runs what it wants.
// The caller must hold the scheduling lock, which keeps the tasks of one change
// apart from those of the next.
func (s *Service) schedule(ctx context.Context, svc *ServiceResource) error {
	var blocks map[string]string
	if subnets := svc.subnets(); len(subnets) > 0 && s.network != nil {
		blocks = s.network.SubnetBlocks(ctx, subnets)
	}

	if err := s.storage.ReconcileService(ctx, svc.ServiceArn, blocks); err != nil {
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

// subnets returns the subnets that the tasks of the service go into.
func (s *ServiceResource) subnets() []string {
	if s.NetworkConfiguration == nil || s.NetworkConfiguration.AwsvpcConfiguration == nil {
		return nil
	}

	return s.NetworkConfiguration.AwsvpcConfiguration.Subnets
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

	kept := m.keptTasksLocked(svc, want)

	definition := m.TaskDefinitions[svc.TaskDefinition]
	for definition != nil && len(kept) < want {
		task := m.startServiceTaskLocked(svc, definition, len(kept), blocks)
		kept = append(kept, task.TaskArn)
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

	m.saveLocked()

	return nil
}

// keptTasksLocked stops the tasks of the service that are of an older
// deployment or more than want, newest first, and returns the others. The
// caller must hold the lock.
func (m *MemoryStorage) keptTasksLocked(svc *ServiceResource, want int) []string {
	var kept []string

	deployment := svc.primaryDeploymentID()

	for _, arn := range m.ServiceTasks[svc.ServiceArn] {
		task, ok := m.Tasks[arn]

		switch {
		case !ok || task.LastStatus == statusStopped:
		case task.StartedBy != deployment || len(kept) >= want:
			m.stopTaskLocked(task, "Scaling activity initiated by (deployment "+deployment+")")
		default:
			kept = append(kept, arn)
		}
	}

	return kept
}

// startServiceTaskLocked starts one task of the service, the number of which
// says which subnet it goes into. The caller must hold the lock.
func (m *MemoryStorage) startServiceTaskLocked(svc *ServiceResource, definition *TaskDefinition, number int, blocks map[string]string) *Task {
	request := &RunTaskRequest{Group: "service:" + svc.ServiceName}
	task := m.createSingleTask(svc.ClusterArn, definition, definition.TaskDefinitionArn, request, svc.LaunchType)
	task.StartedBy = svc.primaryDeploymentID()
	task.HealthStatus = healthUnknown

	if subnets := svc.subnets(); definition.NetworkMode == networkModeAwsvpc && len(subnets) > 0 {
		subnet := subnets[number%len(subnets)]
		m.attachLocked(&task, subnet, m.freeAddressLocked(blocks[subnet]))
	}

	m.Tasks[task.TaskArn] = &task

	if cluster, ok := m.Clusters[svc.ClusterArn]; ok {
		cluster.RunningTasksCount++
	}

	return &task
}

// attachLocked gives the task a network interface with the address.
func (m *MemoryStorage) attachLocked(task *Task, subnet, address string) {
	id := uuid.New().String()
	task.Attachments = []Attachment{{
		ID:     id,
		Type:   attachmentNetworkInterface,
		Status: attachmentAttached,
		Details: []KeyValuePair{
			{Name: detailSubnet, Value: subnet},
			{Name: detailPrivateAddress, Value: address},
		},
	}}

	for i := range task.Containers {
		task.Containers[i].NetworkInterfaces = []NetworkInterface{{AttachmentID: id, PrivateIPv4Address: address}}
	}
}

// freeAddressLocked returns the lowest address of the block that no running
// task has, and the empty string when the block is full. The caller must hold
// the lock.
func (m *MemoryStorage) freeAddressLocked(block string) string {
	prefix, err := netip.ParsePrefix(block)
	if err != nil {
		prefix = netip.MustParsePrefix(fallbackBlock)
	}

	used := map[string]bool{}

	for _, task := range m.Tasks {
		if task.LastStatus != statusStopped {
			used[task.privateAddress()] = true
		}
	}

	address := prefix.Masked().Addr()
	for range reservedAddresses {
		address = address.Next()
	}

	// The last address of a block is its broadcast address.
	for ; prefix.Contains(address.Next()); address = address.Next() {
		if !used[address.String()] {
			return address.String()
		}
	}

	return ""
}

// privateAddress returns the address of the network interface of the task.
func (t *Task) privateAddress() string {
	for _, attachment := range t.Attachments {
		for _, detail := range attachment.Details {
			if detail.Name == detailPrivateAddress {
				return detail.Value
			}
		}
	}

	return ""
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
