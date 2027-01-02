package batch

import (
	"context"
	"fmt"
	"strings"
)

// CreateSchedulingPolicy creates a new scheduling policy.
func (s *MemoryStorage) CreateSchedulingPolicy(_ context.Context, input *CreateSchedulingPolicyInput) (*SchedulingPolicy, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, exists := s.SchedulingPolicies[input.Name]; exists {
		return nil, &Error{Code: errClient, Message: fmt.Sprintf("Scheduling policy %s already exists", input.Name)}
	}

	policy := &SchedulingPolicy{
		ARN:              resourceARN(kindSchedulingPolicy, input.Name),
		FairsharePolicy:  input.FairsharePolicy,
		Name:             input.Name,
		QuotaSharePolicy: input.QuotaSharePolicy,
		Tags:             input.Tags,
	}

	s.SchedulingPolicies[input.Name] = policy

	s.saveLocked()

	return deepCopy[*SchedulingPolicy](policy)
}

// UpdateSchedulingPolicy replaces the details of a scheduling policy, which keeps the kind it has.
func (s *MemoryStorage) UpdateSchedulingPolicy(_ context.Context, input *UpdateSchedulingPolicyInput) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	policy, err := s.policyLocked(input.ARN)
	if err != nil {
		return err
	}

	if input.FairsharePolicy != nil && policy.QuotaSharePolicy != nil ||
		input.QuotaSharePolicy != nil && policy.FairsharePolicy != nil {
		return &Error{Code: errClient, Message: "The type of a scheduling policy can't be changed"}
	}

	if input.FairsharePolicy != nil {
		policy.FairsharePolicy = input.FairsharePolicy
	}

	if input.QuotaSharePolicy != nil {
		policy.QuotaSharePolicy = input.QuotaSharePolicy
	}

	s.saveLocked()

	return nil
}

// policyLocked returns the scheduling policy arn names.
func (s *MemoryStorage) policyLocked(arn string) (*SchedulingPolicy, error) {
	if strings.HasPrefix(arn, "arn:") {
		if policy, exists := s.SchedulingPolicies[resourceName(kindSchedulingPolicy, arn)]; exists {
			return policy, nil
		}
	}

	return nil, unknownARN(arn)
}

// DeleteSchedulingPolicy deletes a scheduling policy that no job queue uses.
func (s *MemoryStorage) DeleteSchedulingPolicy(_ context.Context, arn string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	policy, err := s.policyLocked(arn)
	if err != nil {
		return err
	}

	for _, jq := range s.JobQueues {
		if resourceName(kindSchedulingPolicy, jq.SchedulingPolicyARN) == policy.Name {
			return &Error{Code: errClient, Message: fmt.Sprintf("Cannot delete, scheduling policy %s is used by a job queue", policy.ARN)}
		}
	}

	delete(s.SchedulingPolicies, policy.Name)

	s.saveLocked()

	return nil
}

// DescribeSchedulingPolicies describes the scheduling policies that arns name.
func (s *MemoryStorage) DescribeSchedulingPolicies(_ context.Context, arns []string) ([]SchedulingPolicy, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	selected := make([]*SchedulingPolicy, 0, len(arns))

	for _, arn := range arns {
		if policy, err := s.policyLocked(arn); err == nil {
			selected = append(selected, policy)
		}
	}

	return deepCopy[[]SchedulingPolicy](selected)
}

// ListSchedulingPolicies returns all scheduling policies.
func (s *MemoryStorage) ListSchedulingPolicies(_ context.Context) ([]SchedulingPolicy, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	return deepCopy[[]SchedulingPolicy](selectByName(s.SchedulingPolicies, kindSchedulingPolicy, nil))
}
