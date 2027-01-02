package ecs

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"strings"
)

const (
	errServiceNotFound  = "ServiceNotFoundException"
	errServiceNotActive = "ServiceNotActiveException"
	errInvalidParameter = "InvalidParameterException"
	errClient           = "ClientException"

	launchTypeEC2     = "EC2"
	launchTypeFargate = "FARGATE"

	schedulingReplica = "REPLICA"
	propagateNone     = "NONE"
	platformLatest    = "LATEST"

	// failureMissing is why a describe action has nothing for a name.
	failureMissing = "MISSING"
)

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

	ts := newTimestamp()
	svc := &ServiceResource{
		ServiceArn:     arn,
		ServiceName:    req.ServiceName,
		ClusterArn:     clusterArn,
		TaskDefinition: taskDefinition,
		DesiredCount:   req.DesiredCount,
		PendingCount:   req.DesiredCount,
		LaunchType:     launchType,
		Status:         statusActive,
		Deployments: []Deployment{{
			ID:             generateID(),
			Status:         statusPrimary,
			TaskDefinition: taskDefinition,
			DesiredCount:   req.DesiredCount,
			PendingCount:   req.DesiredCount,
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
