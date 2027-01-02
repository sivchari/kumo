package ecs

import (
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"slices"
)

const (
	networkModeBridge = "bridge"

	targetTypeInstance = "instance"
	targetTypeIP       = "ip"

	msgNetworkRequired = "Network Configuration must be provided when networkMode 'awsvpc' is specified."
)

// LoadBalancing registers tasks with the target groups of Elastic Load
// Balancing.
type LoadBalancing interface {
	// TargetGroupUse returns the type of the targets of a target group and
	// whether a load balancer uses it.
	TargetGroupUse(ctx context.Context, targetGroupARN string) (targetType string, used bool, err error)
	RegisterAddress(ctx context.Context, targetGroupARN, address string, port int) error
	DeregisterAddress(ctx context.Context, targetGroupARN, address string, port int) error
}

// TaskTarget is a task of a service as a target of a target group.
type TaskTarget struct {
	TargetGroupArn string `json:"targetGroupArn"`
	Address        string `json:"address"`
	Port           int    `json:"port"`
}

// serviceSpec is what a service asks of its task definition, network and load
// balancers.
type serviceSpec struct {
	taskDefinition string
	network        *NetworkConfiguration
	loadBalancers  []LoadBalancer
	fargate        bool
}

// SetLoadBalancing has the tasks of services registered with target groups.
func (s *Service) SetLoadBalancing(targets LoadBalancing) {
	s.targets = targets
}

// checkCreate fails if the service to create cannot run.
func (s *Service) checkCreate(ctx context.Context, req *CreateServiceRequest) error {
	return s.checkSpec(ctx, serviceSpec{
		taskDefinition: req.TaskDefinition,
		network:        req.NetworkConfiguration,
		loadBalancers:  req.LoadBalancers,
		fargate:        onFargate(req.LaunchType, req.CapacityProviderStrategy),
	}, true)
}

// checkUpdate fails if the service could not run as updated. The target groups
// are checked only when the request names them, as those of the service may
// have changed since.
func (s *Service) checkUpdate(ctx context.Context, req *UpdateServiceRequest) error {
	if req.TaskDefinition == "" && req.NetworkConfiguration == nil && req.LoadBalancers == nil {
		return nil
	}

	services, _, err := s.storage.DescribeServices(ctx, req.Cluster, []string{req.Service})
	if err != nil {
		return fmt.Errorf("describe service: %w", err)
	}

	// The update itself refuses a service that is unknown or deleted.
	if len(services) == 0 || services[0].Status != statusActive {
		return nil
	}

	spec := serviceSpec{
		taskDefinition: cmp.Or(req.TaskDefinition, services[0].TaskDefinition),
		network:        cmp.Or(req.NetworkConfiguration, services[0].NetworkConfiguration),
		loadBalancers:  req.LoadBalancers,
		fargate:        onFargate(services[0].LaunchType, services[0].CapacityProviderStrategy),
	}
	if req.LoadBalancers == nil {
		spec.loadBalancers = services[0].LoadBalancers
	}

	return s.checkSpec(ctx, spec, req.LoadBalancers != nil)
}

func (s *Service) checkSpec(ctx context.Context, spec serviceSpec, checkGroups bool) error {
	definition, err := s.storage.DescribeTaskDefinition(ctx, spec.taskDefinition)
	if err != nil {
		return fmt.Errorf("describe task definition: %w", err)
	}

	mode := cmp.Or(definition.NetworkMode, networkModeBridge)
	if mode == networkModeAwsvpc && (spec.network == nil || spec.network.AwsvpcConfiguration == nil) {
		return &Error{Code: errInvalidParameter, Message: msgNetworkRequired}
	}

	if spec.fargate && checkFargate(definition) != nil {
		return &Error{Code: errInvalidParameter, Message: errIncompatibleFargate}
	}

	for i := range spec.loadBalancers {
		lb := &spec.loadBalancers[i]
		if err := checkContainer(definition, lb); err != nil {
			return err
		}

		// The instances of a classic load balancer are not the tasks'.
		if !checkGroups || lb.TargetGroupArn == "" || s.targets == nil {
			continue
		}

		if err := s.checkTargetGroup(ctx, lb.TargetGroupArn, mode); err != nil {
			return err
		}
	}

	return nil
}

// checkContainer fails if the load balancer does not name a port of a container
// of the task definition and one load balancer or target group.
func checkContainer(definition *TaskDefinition, lb *LoadBalancer) error {
	if (lb.TargetGroupArn == "") == (lb.LoadBalancerName == "") {
		return &Error{Code: errInvalidParameter, Message: "Specify either targetGroupArn or loadBalancerName."}
	}

	i := slices.IndexFunc(definition.ContainerDefinitions, func(c ContainerDefinition) bool {
		return c.Name() == lb.ContainerName
	})
	if i < 0 {
		return &Error{
			Code:    errInvalidParameter,
			Message: fmt.Sprintf("The container %s does not exist in the task definition.", lb.ContainerName),
		}
	}

	if !definition.ContainerDefinitions[i].listens(lb.ContainerPort) {
		return &Error{
			Code: errInvalidParameter,
			Message: fmt.Sprintf("The container %s did not have a container port %d defined.",
				lb.ContainerName, lb.ContainerPort),
		}
	}

	return nil
}

// checkTargetGroup fails if tasks of the network mode cannot be targets of the
// target group, or no load balancer would send them anything.
func (s *Service) checkTargetGroup(ctx context.Context, arn, mode string) error {
	targetType, used, err := s.targets.TargetGroupUse(ctx, arn)
	if err != nil {
		return &Error{
			Code:    errInvalidParameter,
			Message: fmt.Sprintf("The target group with targetGroupArn %s could not be found.", arn),
		}
	}

	if !used {
		return &Error{
			Code:    errInvalidParameter,
			Message: fmt.Sprintf("The target group with targetGroupArn %s does not have an associated load balancer.", arn),
		}
	}

	// A task of the awsvpc mode has its own address; others are reached through
	// their container instance.
	wanted := targetTypeInstance
	if mode == networkModeAwsvpc {
		wanted = targetTypeIP
	}

	if targetType != wanted {
		return &Error{
			Code: errInvalidParameter,
			Message: fmt.Sprintf("The provided target group %s has target type %s, which is incompatible with the %s network mode specified in the task definition.",
				arn, targetType, mode),
		}
	}

	return nil
}

// syncTargets registers the running tasks of the service with its target groups
// and deregisters those that it no longer has. A target group deleted since
// does not stop the service.
func (s *Service) syncTargets(ctx context.Context, serviceArn string) {
	if s.targets == nil {
		return
	}

	current, gone := s.storage.SwapServiceTargets(ctx, serviceArn)

	for _, t := range gone {
		if err := s.targets.DeregisterAddress(ctx, t.TargetGroupArn, t.Address, t.Port); err != nil {
			slog.Warn("failed to deregister a task", "service", serviceArn, "error", err)
		}
	}

	for _, t := range current {
		if err := s.targets.RegisterAddress(ctx, t.TargetGroupArn, t.Address, t.Port); err != nil {
			slog.Warn("failed to register a task", "service", serviceArn, "error", err)
		}
	}
}

// SwapServiceTargets records the targets that the running tasks of the service
// are, and returns them and those recorded before that are no longer among
// them.
func (m *MemoryStorage) SwapServiceTargets(_ context.Context, serviceArn string) (current, gone []TaskTarget) {
	m.mu.Lock()
	defer m.mu.Unlock()

	current = m.serviceTargetsLocked(serviceArn)

	for _, old := range m.ServiceTargets[serviceArn] {
		if !slices.Contains(current, old) {
			gone = append(gone, old)
		}
	}

	if len(current) == 0 {
		delete(m.ServiceTargets, serviceArn)
	} else {
		m.ServiceTargets[serviceArn] = current
	}

	m.saveLocked()

	return current, gone
}

// serviceTargetsLocked returns the targets that the running tasks of the service
// are to be. The caller must hold the lock.
func (m *MemoryStorage) serviceTargetsLocked(serviceArn string) []TaskTarget {
	svc, ok := m.Services[serviceArn]
	if !ok {
		return nil
	}

	var targets []TaskTarget

	for _, taskArn := range m.ServiceTasks[serviceArn] {
		task, ok := m.Tasks[taskArn]
		if !ok || task.privateAddress() == "" {
			continue
		}

		for _, lb := range svc.LoadBalancers {
			if lb.TargetGroupArn != "" {
				targets = append(targets, TaskTarget{lb.TargetGroupArn, task.privateAddress(), lb.ContainerPort})
			}
		}
	}

	return targets
}
