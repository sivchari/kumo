package ecs

import (
	"cmp"
	"context"
	"maps"
	"reflect"
	"slices"
	"strings"
)

const (
	errServiceNotFound  = "ServiceNotFoundException"
	msgServiceNotFound  = "The specified service was not found"
	errServiceNotActive = "ServiceNotActiveException"
	errInvalidParameter = "InvalidParameterException"
	errClient           = "ClientException"

	launchTypeEC2     = "EC2"
	launchTypeFargate = "FARGATE"

	schedulingReplica = "REPLICA"
	schedulingDaemon  = "DAEMON"
	propagateNone     = "NONE"
	platformLatest    = "LATEST"

	// failureMissing is why a describe action has nothing for a name.
	failureMissing = "MISSING"

	// The quotas of Amazon ECS on the tasks of one service and of one RunTask
	// request. They also keep a mistyped count from filling the memory.
	maxTasksPerService = 5000
	maxTasksPerRun     = 10

	msgDesiredCount = "desiredCount must be between 0 and 5000"
	msgRunCount     = "count must be between 1 and 10"
)

// validDesiredCount reports whether a service may have count tasks.
func validDesiredCount(count int) bool {
	return count >= 0 && count <= maxTasksPerService
}

// validate fails if no service can be created as the request asks.
func (r *CreateServiceRequest) validate() error {
	if !validDesiredCount(r.DesiredCount) {
		return &Error{Code: errInvalidParameter, Message: msgDesiredCount}
	}

	return checkTags(r.Tags)
}

// validate fails if no task can be run as the request asks.
func (r *RunTaskRequest) validate() error {
	if r.Count < 0 || r.Count > maxTasksPerRun {
		return &Error{Code: errInvalidParameter, Message: msgRunCount}
	}

	// The tasks of RunTask have no service to take tags from.
	if r.PropagateTags == propagateService {
		return &Error{Code: errInvalidParameter, Message: "propagateTags cannot be SERVICE in RunTask."}
	}

	return checkTags(r.Tags)
}

// clone returns a copy that no later update changes.
func (s *ServiceResource) clone() *ServiceResource {
	out := *s
	out.Deployments = slices.Clone(s.Deployments)
	out.Tags = slices.Clone(s.Tags)
	out.LoadBalancers = slices.Clone(s.LoadBalancers)

	return &out
}

// applyDefaults fills the members that AWS reports for every service.
func (s *ServiceResource) applyDefaults() {
	s.SchedulingStrategy = cmp.Or(s.SchedulingStrategy, schedulingReplica)
	s.PropagateTags = cmp.Or(s.PropagateTags, propagateNone)

	if s.LoadBalancers == nil {
		s.LoadBalancers = []LoadBalancer{}
	}

	if s.LaunchType == launchTypeFargate {
		s.PlatformVersion = cmp.Or(s.PlatformVersion, platformLatest)
	}

	configuration := map[string]any{"maximumPercent": 200, "minimumHealthyPercent": 100}
	maps.Copy(configuration, s.DeploymentConfiguration)
	s.DeploymentConfiguration = configuration
}

// newServiceResource returns the service that a request asks for, before it has
// tasks.
func newServiceResource(arn, clusterArn, taskDefinition string, req *CreateServiceRequest) *ServiceResource {
	launchType := req.LaunchType
	if launchType == "" && len(req.CapacityProviderStrategy) == 0 {
		launchType = launchTypeEC2
	}

	desired := req.DesiredCount
	// A daemon runs on each container instance, and kumo has none.
	if req.SchedulingStrategy == schedulingDaemon {
		desired = 0
	}

	ts := newTimestamp()
	svc := &ServiceResource{
		ServiceArn:     arn,
		ServiceName:    req.ServiceName,
		ClusterArn:     clusterArn,
		TaskDefinition: taskDefinition,
		DesiredCount:   desired,
		PendingCount:   desired,
		LaunchType:     launchType,
		Status:         statusActive,
		Deployments: []Deployment{{
			ID:             newDeploymentID(),
			Status:         statusPrimary,
			TaskDefinition: taskDefinition,
			DesiredCount:   desired,
			PendingCount:   desired,
			CreatedAt:      ts,
			UpdatedAt:      ts,
		}},
		Tags:                 req.Tags,
		LoadBalancers:        req.LoadBalancers,
		NetworkConfiguration: req.NetworkConfiguration,
		SchedulingStrategy:   req.SchedulingStrategy,
		DeploymentController: req.DeploymentController,
		RoleArn:              req.Role,
		ServiceSettings:      req.ServiceSettings,
	}
	svc.applyDefaults()

	return svc
}

// merge takes the members that an update gives.
func (s *ServiceSettings) merge(update *ServiceSettings) {
	configuration := maps.Clone(s.DeploymentConfiguration)
	if configuration == nil {
		configuration = map[string]any{}
	}

	maps.Copy(configuration, update.DeploymentConfiguration)
	s.DeploymentConfiguration = configuration

	s.HealthCheckGracePeriodSeconds = cmp.Or(update.HealthCheckGracePeriodSeconds, s.HealthCheckGracePeriodSeconds)
	s.PlatformVersion = cmp.Or(update.PlatformVersion, s.PlatformVersion)
	s.PropagateTags = cmp.Or(update.PropagateTags, s.PropagateTags)
	s.EnableExecuteCommand = cmp.Or(update.EnableExecuteCommand, s.EnableExecuteCommand)
	s.AvailabilityZoneRebalancing = cmp.Or(update.AvailabilityZoneRebalancing, s.AvailabilityZoneRebalancing)

	for _, member := range []struct{ kept, given *[]byte }{
		{(*[]byte)(&s.CapacityProviderStrategy), (*[]byte)(&update.CapacityProviderStrategy)},
		{(*[]byte)(&s.PlacementConstraints), (*[]byte)(&update.PlacementConstraints)},
		{(*[]byte)(&s.PlacementStrategy), (*[]byte)(&update.PlacementStrategy)},
		{(*[]byte)(&s.ServiceRegistries), (*[]byte)(&update.ServiceRegistries)},
	} {
		if len(*member.given) > 0 {
			*member.kept = *member.given
		}
	}
}

// findServiceLocked returns the service of the cluster that the name or ARN
// refers to, deleted ones included. The caller must hold the lock.
func (m *MemoryStorage) findServiceLocked(clusterArn, ref string) (*ServiceResource, bool) {
	arn := ref
	if !strings.HasPrefix(ref, "arn:") {
		arn = m.serviceArn(extractClusterName(clusterArn), ref)
	}

	svc, ok := m.Services[arn]
	if !ok || svc.ClusterArn != clusterArn {
		return nil, false
	}

	return svc, true
}

// DescribeServices returns the named services of a cluster, and a failure for
// each name that has none.
func (m *MemoryStorage) DescribeServices(_ context.Context, cluster string, refs []string) ([]ServiceResource, []Failure, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	clusterArn := m.resolveClusterArn(cluster)
	if _, ok := m.Clusters[clusterArn]; !ok {
		return nil, nil, &Error{Code: errClusterNotFound, Message: msgClusterNotFound}
	}

	services := make([]ServiceResource, 0, len(refs))
	failures := []Failure{}

	for _, ref := range refs {
		if svc, ok := m.findServiceLocked(clusterArn, ref); ok {
			services = append(services, *svc.clone())

			continue
		}

		arn := ref
		if !strings.HasPrefix(ref, "arn:") {
			arn = m.serviceArn(extractClusterName(clusterArn), ref)
		}

		failures = append(failures, Failure{Arn: arn, Reason: failureMissing})
	}

	return services, failures, nil
}

// ListServices returns the ARNs of the services of a cluster that are not
// deleted, in order.
func (m *MemoryStorage) ListServices(_ context.Context, req *ListServicesRequest) ([]string, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	clusterArn := m.resolveClusterArn(req.Cluster)
	if _, ok := m.Clusters[clusterArn]; !ok {
		return nil, &Error{Code: errClusterNotFound, Message: msgClusterNotFound}
	}

	arns := []string{}

	for arn, svc := range m.Services {
		if svc.ClusterArn != clusterArn || svc.Status == statusInactive ||
			(req.LaunchType != "" && svc.LaunchType != req.LaunchType) ||
			(req.SchedulingStrategy != "" && svc.SchedulingStrategy != req.SchedulingStrategy) {
			continue
		}

		arns = append(arns, arn)
	}

	slices.Sort(arns)

	return arns, nil
}

// activeDefinitionLocked returns the ARN of the task definition of the
// reference, which a service can only run while it is active. The caller must
// hold the lock.
func (m *MemoryStorage) activeDefinitionLocked(ref string) (string, error) {
	arn := m.latestActiveLocked(ref)

	td, ok := m.TaskDefinitions[arn]
	if !ok {
		return "", &Error{Code: errClient, Message: "TaskDefinition not found."}
	}

	if td.Status != statusActive {
		return "", &Error{Code: errClient, Message: "TaskDefinition is inactive"}
	}

	return arn, nil
}

// redeploys reports whether the update needs new tasks: ones of another task
// definition, load balancers or network, or simply new ones when forced.
func (s *ServiceResource) redeploys(req *UpdateServiceRequest, taskDefinition string) bool {
	return req.ForceNewDeployment ||
		taskDefinition != s.TaskDefinition ||
		(req.LoadBalancers != nil && !slices.Equal(req.LoadBalancers, s.LoadBalancers)) ||
		(req.NetworkConfiguration != nil && !reflect.DeepEqual(req.NetworkConfiguration, s.NetworkConfiguration))
}

// update takes what the request changes, with taskDefinition being the one the
// service is to run.
func (s *ServiceResource) update(req *UpdateServiceRequest, taskDefinition string) {
	ts := newTimestamp()

	var deployment Deployment
	if len(s.Deployments) > 0 {
		deployment = s.Deployments[0]
	}

	if s.redeploys(req, taskDefinition) {
		deployment = Deployment{ID: newDeploymentID(), Status: statusPrimary, CreatedAt: ts}
	}

	s.TaskDefinition = taskDefinition

	if req.LoadBalancers != nil {
		s.LoadBalancers = req.LoadBalancers
	}

	if req.NetworkConfiguration != nil {
		s.NetworkConfiguration = req.NetworkConfiguration
	}

	s.merge(&req.ServiceSettings)

	if req.DesiredCount != nil {
		s.DesiredCount = *req.DesiredCount
	}

	s.PendingCount = max(s.DesiredCount-s.RunningCount, 0)

	deployment.TaskDefinition = s.TaskDefinition
	deployment.DesiredCount = s.DesiredCount
	deployment.UpdatedAt = ts
	s.Deployments = []Deployment{deployment}
}

// latestActiveLocked returns the ARN of the newest active revision of a family,
// and the reference itself when it is not a family. The caller must hold the
// lock.
func (m *MemoryStorage) latestActiveLocked(ref string) string {
	revisions, ok := m.TaskDefFamilies[ref]
	if !ok {
		return m.resolveTaskDefinitionArn(ref)
	}

	for _, arn := range slices.Backward(revisions) {
		if td, ok := m.TaskDefinitions[arn]; ok && td.Status == statusActive {
			return arn
		}
	}

	return ref
}

// DescribeTaskDefinition returns the task definition of an ARN, a family and
// revision, or a family.
func (m *MemoryStorage) DescribeTaskDefinition(_ context.Context, ref string) (*TaskDefinition, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	td, ok := m.TaskDefinitions[m.latestActiveLocked(ref)]
	if !ok {
		return nil, &Error{Code: errClient, Message: "Unable to describe task definition."}
	}

	out := *td

	return &out, nil
}
