package batch

import (
	"context"
	"fmt"
	"maps"

	"github.com/google/uuid"

	"github.com/sivchari/kumo/internal/service"
)

// CreateComputeEnvironment creates a new compute environment.
func (s *MemoryStorage) CreateComputeEnvironment(_ context.Context, input *CreateComputeEnvironmentInput) (*ComputeEnvironment, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	name := input.ComputeEnvironmentName
	if _, exists := s.ComputeEnvironments[name]; exists {
		return nil, &Error{Code: errClient, Message: fmt.Sprintf("Compute environment %s already exists", name)}
	}

	state := input.State
	if state == "" {
		state = CEStateEnabled
	}

	ce := &ComputeEnvironment{
		ComputeEnvironmentARN:  resourceARN(kindComputeEnvironment, name),
		ComputeEnvironmentName: name,
		ComputeResources:       input.ComputeResources,
		Context:                input.Context,
		EcsSettings:            input.EcsSettings,
		EksConfiguration:       input.EksConfiguration,
		ServiceRole:            input.ServiceRole,
		State:                  state,
		Status:                 CEStatusValid,
		Type:                   input.Type,
		Tags:                   input.Tags,
		UnmanagedvCpus:         input.UnmanagedvCpus,
		UUID:                   uuid.New().String(),
	}

	s.ComputeEnvironments[name] = ce

	s.saveLocked()

	return deepCopy[*ComputeEnvironment](ce)
}

// UpdateComputeEnvironment changes the members of a compute environment that input sets.
func (s *MemoryStorage) UpdateComputeEnvironment(_ context.Context, input *UpdateComputeEnvironmentInput) (*ComputeEnvironment, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	ce, exists := s.ComputeEnvironments[resourceName(kindComputeEnvironment, input.ComputeEnvironment)]
	if !exists {
		return nil, notExist(kindComputeEnvironment, input.ComputeEnvironment)
	}

	if input.UnmanagedvCpus != nil {
		if ce.Type != CETypeUnmanaged {
			return nil, &Error{Code: errClient, Message: "unmanagedvCpus is only supported for UNMANAGED compute environments"}
		}

		ce.UnmanagedvCpus = input.UnmanagedvCpus
	}

	if input.State != "" {
		ce.State = input.State
	}

	if input.ServiceRole != "" {
		ce.ServiceRole = input.ServiceRole
	}

	if input.Context != nil {
		ce.Context = *input.Context
	}

	if input.EcsSettings != nil {
		ce.EcsSettings = input.EcsSettings
	}

	if input.EksConfiguration != nil {
		ce.EksConfiguration = mergeMembers(ce.EksConfiguration, input.EksConfiguration)
	}

	if input.ComputeResources != nil {
		ce.ComputeResources = mergeMembers(ce.ComputeResources, input.ComputeResources)
	}

	if input.UpdatePolicy != nil {
		ce.UpdatePolicy = input.UpdatePolicy
	}

	s.saveLocked()

	return deepCopy[*ComputeEnvironment](ce)
}

// mergeMembers returns current with the members of update in place of its own.
//
// As in AWS, an empty string removes a member, and a launch template with an
// empty id or name removes the template.
func mergeMembers(current, update document) document {
	merged := maps.Clone(current)
	if merged == nil {
		merged = document{}
	}

	for member, value := range update {
		if value == nil || value == "" || member == "launchTemplate" && removesTemplate(value) {
			delete(merged, member)

			continue
		}

		merged[member] = value
	}

	return merged
}

// removesTemplate reports whether a launch template update names no template, with an empty id or name.
func removesTemplate(value any) bool {
	template, ok := value.(document)
	if !ok {
		return false
	}

	id, name := template["launchTemplateId"], template["launchTemplateName"]

	return (id == "" || name == "") && (id == nil || id == "") && (name == nil || name == "")
}

// DeleteComputeEnvironment deletes a compute environment that is disabled and in no job queue.
func (s *MemoryStorage) DeleteComputeEnvironment(_ context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	name := resourceName(kindComputeEnvironment, id)

	ce, exists := s.ComputeEnvironments[name]
	if !exists {
		return notExist(kindComputeEnvironment, id)
	}

	if ce.State != CEStateDisabled {
		return &Error{Code: errClient, Message: fmt.Sprintf("Cannot delete, compute environment %s is not DISABLED", ce.ComputeEnvironmentARN)}
	}

	for _, jq := range s.JobQueues {
		for _, order := range jq.ComputeEnvironmentOrder {
			if resourceName(kindComputeEnvironment, order.ComputeEnvironment) == name {
				return &Error{Code: errClient, Message: "Cannot delete, found existing JobQueue relationship"}
			}
		}
	}

	delete(s.ComputeEnvironments, name)

	s.saveLocked()

	return nil
}

// DescribeComputeEnvironments describes compute environments.
func (s *MemoryStorage) DescribeComputeEnvironments(_ context.Context, ids []string) ([]ComputeEnvironment, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	result, err := deepCopy[[]ComputeEnvironment](selectByName(s.ComputeEnvironments, kindComputeEnvironment, ids))
	if err != nil {
		return nil, err
	}

	for i := range result {
		ce := &result[i]

		ce.ContainerOrchestrationType = orchestrationOf(ce)
		if ce.ContainerOrchestrationType != orchestrationEKS {
			// kumo has no ECS cluster behind a compute environment; the ARN only has the shape of one.
			ce.EcsClusterARN = fmt.Sprintf("arn:aws:ecs:%s:%s:cluster/%s_Batch_%s",
				arnRegion, service.AccountID(), ce.ComputeEnvironmentName, ce.UUID)
		}
	}

	return result, nil
}

// orchestrationOf returns what runs the jobs of ce.
func orchestrationOf(ce *ComputeEnvironment) string {
	switch {
	case ce.EksConfiguration != nil:
		return orchestrationEKS
	case ce.ComputeResources["type"] == crTypeManagedInstances:
		return orchestrationManagedInstances
	default:
		return orchestrationECS
	}
}
