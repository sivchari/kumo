package glue

import (
	"context"
	"fmt"
	"maps"

	"github.com/google/uuid"
)

// CreateJob creates a new job.
func (s *MemoryStorage) CreateJob(_ context.Context, input *CreateJobInput) (*Job, error) {
	if err := validateName("Job", input.Name); err != nil {
		return nil, err
	}

	if input.Role == "" {
		return nil, invalidInput("Role is required")
	}

	if input.Command == nil {
		return nil, invalidInput("Command is required")
	}

	if len(input.Tags) > maxTags {
		return nil, invalidInput("A resource has at most %d tags", maxTags)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if _, exists := s.Jobs[input.Name]; exists {
		return nil, &Error{Code: errAlreadyExists, Message: fmt.Sprintf("Job %s already exists", input.Name)}
	}

	created := now().Time
	job := &Job{
		Name:                    input.Name,
		Description:             input.Description,
		Role:                    input.Role,
		Command:                 input.Command,
		DefaultArguments:        input.DefaultArguments,
		NonOverridableArguments: input.NonOverridableArguments,
		MaxRetries:              input.MaxRetries,
		AllocatedCapacity:       input.AllocatedCapacity,
		Timeout:                 input.Timeout,
		MaxCapacity:             input.MaxCapacity,
		WorkerType:              input.WorkerType,
		NumberOfWorkers:         input.NumberOfWorkers,
		GlueVersion:             input.GlueVersion,
		CreatedOn:               created,
		LastModifiedOn:          created,
		ExecutionProperty:       input.ExecutionProperty,
	}

	s.Jobs[input.Name] = clone(job)

	if len(input.Tags) > 0 {
		s.Tags["job/"+input.Name] = maps.Clone(input.Tags)
	}

	s.saveLocked()

	return job, nil
}

// DeleteJob deletes a job.
func (s *MemoryStorage) DeleteJob(_ context.Context, jobName string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, exists := s.Jobs[jobName]; !exists {
		return notFound("Job %s not found", jobName)
	}

	delete(s.Jobs, jobName)
	s.dropOrphanedTagsLocked()

	s.saveLocked()

	return nil
}

// StartJobRun starts a job run.
func (s *MemoryStorage) StartJobRun(_ context.Context, input *StartJobRunInput) (*JobRun, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	job, exists := s.Jobs[input.JobName]
	if !exists {
		return nil, notFound("Job %s not found", input.JobName)
	}

	runID := input.JobRunID
	if runID == "" {
		runID = "jr_" + uuid.New().String()
	}

	started := now().Time
	jobRun := &JobRun{
		ID:                runID,
		Attempt:           0,
		JobName:           input.JobName,
		StartedOn:         started,
		LastModifiedOn:    started,
		JobRunState:       "RUNNING",
		Arguments:         input.Arguments,
		AllocatedCapacity: input.AllocatedCapacity,
		Timeout:           input.Timeout,
		MaxCapacity:       input.MaxCapacity,
		WorkerType:        input.WorkerType,
		NumberOfWorkers:   input.NumberOfWorkers,
		GlueVersion:       job.GlueVersion,
	}

	s.JobRuns[runID] = clone(jobRun)

	s.saveLocked()

	return jobRun, nil
}
