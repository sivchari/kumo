package batch

import (
	"cmp"
	"context"
	"fmt"
	"slices"
)

// jobQueueDeletedReason is the status reason of the jobs a deleted job queue leaves behind.
const jobQueueDeletedReason = "Job queue deleted"

// CreateJobQueue creates a new job queue.
func (s *MemoryStorage) CreateJobQueue(_ context.Context, input *CreateJobQueueInput) (*JobQueue, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	name := input.JobQueueName
	if _, exists := s.JobQueues[name]; exists {
		return nil, &Error{Code: errClient, Message: fmt.Sprintf("Job queue %s already exists", name)}
	}

	if err := s.checkEnvironmentsLocked(input.ComputeEnvironmentOrder); err != nil {
		return nil, err
	}

	state := input.State
	if state == "" {
		state = JQStateEnabled
	}

	jq := &JobQueue{
		ComputeEnvironmentOrder:  input.ComputeEnvironmentOrder,
		JobQueueARN:              resourceARN(kindJobQueue, name),
		JobQueueName:             name,
		JobQueueType:             input.JobQueueType,
		JobStateTimeLimitActions: input.JobStateTimeLimitActions,
		Priority:                 input.Priority,
		SchedulingPolicyARN:      input.SchedulingPolicyARN,
		State:                    state,
		Status:                   JQStatusValid,
		Tags:                     input.Tags,
	}

	s.JobQueues[name] = jq

	s.saveLocked()

	return deepCopy[*JobQueue](jq)
}

// checkEnvironmentsLocked returns an error if order names a compute environment that does not exist.
func (s *MemoryStorage) checkEnvironmentsLocked(order []ComputeEnvironmentOrder) error {
	for _, o := range order {
		if _, exists := s.ComputeEnvironments[resourceName(kindComputeEnvironment, o.ComputeEnvironment)]; !exists {
			return notExist(kindComputeEnvironment, o.ComputeEnvironment)
		}
	}

	return nil
}

// UpdateJobQueue changes the members of a job queue that input sets.
func (s *MemoryStorage) UpdateJobQueue(_ context.Context, input *UpdateJobQueueInput) (*JobQueue, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	jq, exists := s.JobQueues[resourceName(kindJobQueue, input.JobQueue)]
	if !exists {
		return nil, notExist(kindJobQueue, input.JobQueue)
	}

	if err := s.checkEnvironmentsLocked(input.ComputeEnvironmentOrder); err != nil {
		return nil, err
	}

	if policy := input.SchedulingPolicyARN; policy != nil {
		switch {
		case *policy == "" && jq.SchedulingPolicyARN != "":
			return nil, &Error{Code: errClient, Message: "schedulingPolicyArn can be replaced but not removed"}
		case *policy != "" && jq.SchedulingPolicyARN == "":
			return nil, &Error{Code: errClient, Message: "A job queue without a scheduling policy can't have one added"}
		}

		jq.SchedulingPolicyARN = *policy
	}

	if input.ComputeEnvironmentOrder != nil {
		jq.ComputeEnvironmentOrder = input.ComputeEnvironmentOrder
	}

	if input.JobStateTimeLimitActions != nil {
		jq.JobStateTimeLimitActions = input.JobStateTimeLimitActions
	}

	if input.Priority != nil {
		jq.Priority = input.Priority
	}

	if input.State != "" {
		jq.State = input.State
	}

	s.saveLocked()

	return deepCopy[*JobQueue](jq)
}

// DeleteJobQueue deletes a disabled job queue and terminates the jobs that have not ended in it.
func (s *MemoryStorage) DeleteJobQueue(_ context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	name := resourceName(kindJobQueue, id)

	jq, exists := s.JobQueues[name]
	if !exists {
		return notExist(kindJobQueue, id)
	}

	if jq.State != JQStateDisabled {
		return &Error{Code: errClient, Message: fmt.Sprintf("Cannot delete, job queue %s is not DISABLED", jq.JobQueueARN)}
	}

	for _, job := range s.Jobs {
		ended := job.Status == JobStatusSucceeded || job.Status == JobStatusFailed
		if !ended && resourceName(kindJobQueue, job.JobQueue) == name {
			terminate(job, jobQueueDeletedReason)
		}
	}

	delete(s.JobQueues, name)

	s.saveLocked()

	return nil
}

// DescribeJobQueues describes job queues.
func (s *MemoryStorage) DescribeJobQueues(_ context.Context, ids []string) ([]JobQueue, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	result, err := deepCopy[[]JobQueue](selectByName(s.JobQueues, kindJobQueue, ids))
	if err != nil {
		return nil, err
	}

	for i := range result {
		if result[i].JobQueueType == "" {
			result[i].JobQueueType = s.queueTypeLocked(result[i].ComputeEnvironmentOrder)
		}
	}

	return result, nil
}

// queueTypeLocked returns the type the first compute environment gives a job queue, or "" without one.
func (s *MemoryStorage) queueTypeLocked(order []ComputeEnvironmentOrder) string {
	if len(order) == 0 {
		return ""
	}

	first := slices.MinFunc(order, func(a, b ComputeEnvironmentOrder) int { return cmp.Compare(a.Order, b.Order) })

	ce, exists := s.ComputeEnvironments[resourceName(kindComputeEnvironment, first.ComputeEnvironment)]
	if !exists {
		return ""
	}

	switch ce.ComputeResources["type"] {
	case crTypeFargate, crTypeFargateSpot:
		return orchestrationFargate
	default:
		return orchestrationOf(ce)
	}
}
