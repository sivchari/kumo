package batch

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"

	"github.com/google/uuid"

	"github.com/sivchari/kumo/internal/storage"
)

// errClient is the code of every refusal: Batch tells them apart by message only.
const errClient = "ClientException"

// Storage defines the interface for Batch storage operations.
//
// A resource is identified by its name or its ARN. What the methods return is a
// copy that later changes leave alone.
type Storage interface {
	CreateComputeEnvironment(ctx context.Context, input *CreateComputeEnvironmentInput) (*ComputeEnvironment, error)
	UpdateComputeEnvironment(ctx context.Context, input *UpdateComputeEnvironmentInput) (*ComputeEnvironment, error)
	DeleteComputeEnvironment(ctx context.Context, id string) error
	DescribeComputeEnvironments(ctx context.Context, ids []string) ([]ComputeEnvironment, error)
	CreateJobQueue(ctx context.Context, input *CreateJobQueueInput) (*JobQueue, error)
	UpdateJobQueue(ctx context.Context, input *UpdateJobQueueInput) (*JobQueue, error)
	DeleteJobQueue(ctx context.Context, id string) error
	DescribeJobQueues(ctx context.Context, ids []string) ([]JobQueue, error)
	RegisterJobDefinition(ctx context.Context, input *RegisterJobDefinitionInput) (*JobDefinition, error)
	DeregisterJobDefinition(ctx context.Context, id string) error
	DescribeJobDefinitions(ctx context.Context, ids []string, name, status string) ([]JobDefinition, error)
	SubmitJob(ctx context.Context, input *SubmitJobInput) (*Job, error)
	DescribeJobs(ctx context.Context, jobIDs []string) ([]Job, error)
	TerminateJob(ctx context.Context, jobID, reason string) error
	CreateSchedulingPolicy(ctx context.Context, input *CreateSchedulingPolicyInput) (*SchedulingPolicy, error)
	UpdateSchedulingPolicy(ctx context.Context, input *UpdateSchedulingPolicyInput) error
	DeleteSchedulingPolicy(ctx context.Context, arn string) error
	DescribeSchedulingPolicies(ctx context.Context, arns []string) ([]SchedulingPolicy, error)
	ListSchedulingPolicies(ctx context.Context) ([]SchedulingPolicy, error)
	TagResource(ctx context.Context, arn string, tags map[string]string) error
	UntagResource(ctx context.Context, arn string, keys []string) error
	ListTagsForResource(ctx context.Context, arn string) (map[string]string, error)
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
	_ Storage          = (*MemoryStorage)(nil)
	_ json.Marshaler   = (*MemoryStorage)(nil)
	_ json.Unmarshaler = (*MemoryStorage)(nil)
)

// MemoryStorage implements Storage with in-memory data structures.
type MemoryStorage struct {
	mu                  sync.RWMutex                   `json:"-"`
	ComputeEnvironments map[string]*ComputeEnvironment `json:"computeEnvironments"` // key: name
	JobQueues           map[string]*JobQueue           `json:"jobQueues"`           // key: name
	JobDefinitions      map[string]*JobDefinition      `json:"jobDefinitions"`      // key: name:revision
	Jobs                map[string]*Job                `json:"jobs"`                // key: jobID
	JobDefRevisions     map[string]int32               `json:"jobDefRevisions"`     // key: name -> latest revision
	SchedulingPolicies  map[string]*SchedulingPolicy   `json:"schedulingPolicies"`  // key: name
	dataDir             string
}

// NewMemoryStorage creates a new in-memory storage.
func NewMemoryStorage(opts ...Option) *MemoryStorage {
	s := &MemoryStorage{}
	s.makeMaps()

	for _, o := range opts {
		o(s)
	}

	if s.dataDir != "" {
		_ = storage.Load(s.dataDir, serviceName, s)
	}

	return s
}

// makeMaps makes the maps that are nil.
func (s *MemoryStorage) makeMaps() {
	if s.ComputeEnvironments == nil {
		s.ComputeEnvironments = make(map[string]*ComputeEnvironment)
	}

	if s.JobQueues == nil {
		s.JobQueues = make(map[string]*JobQueue)
	}

	if s.JobDefinitions == nil {
		s.JobDefinitions = make(map[string]*JobDefinition)
	}

	if s.Jobs == nil {
		s.Jobs = make(map[string]*Job)
	}

	if s.JobDefRevisions == nil {
		s.JobDefRevisions = make(map[string]int32)
	}

	if s.SchedulingPolicies == nil {
		s.SchedulingPolicies = make(map[string]*SchedulingPolicy)
	}
}

// MarshalJSON serializes the storage state to JSON.
func (s *MemoryStorage) MarshalJSON() ([]byte, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	type Alias MemoryStorage

	data, err := json.Marshal(&struct{ *Alias }{Alias: (*Alias)(s)})
	if err != nil {
		return nil, fmt.Errorf("failed to marshal: %w", err)
	}

	return data, nil
}

// UnmarshalJSON restores the storage state from JSON.
func (s *MemoryStorage) UnmarshalJSON(data []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	type Alias MemoryStorage

	aux := &struct{ *Alias }{Alias: (*Alias)(s)}

	// A snapshot that fails to decode may have set a map to null before failing.
	defer s.makeMaps()

	if err := json.Unmarshal(data, aux); err != nil {
		return fmt.Errorf("failed to unmarshal: %w", err)
	}

	return nil
}

// saveLocked persists the current state to disk while the caller holds the lock.
func (s *MemoryStorage) saveLocked() {
	if s.dataDir == "" {
		return
	}

	storage.ScheduleSave(s.dataDir, serviceName, s.MarshalJSON)
}

// Close saves the storage state to disk if persistence is enabled.
func (s *MemoryStorage) Close() error {
	if s.dataDir == "" {
		return nil
	}

	if err := storage.Save(s.dataDir, serviceName, s); err != nil {
		return fmt.Errorf("failed to save: %w", err)
	}

	return nil
}

// deepCopy returns v as a T that shares nothing with it.
func deepCopy[T any](v any) (T, error) {
	var out T

	data, err := json.Marshal(v)
	if err != nil {
		return out, fmt.Errorf("failed to marshal: %w", err)
	}

	if err := json.Unmarshal(data, &out); err != nil {
		return out, fmt.Errorf("failed to unmarshal: %w", err)
	}

	return out, nil
}

// selectByName returns the resources of a kind that ids refer to, or all of them when there are no ids.
func selectByName[T any](resources map[string]*T, kind string, ids []string) []*T {
	var selected []*T

	if len(ids) == 0 {
		for _, r := range resources {
			selected = append(selected, r)
		}

		return selected
	}

	for _, id := range ids {
		if r, exists := resources[resourceName(kind, id)]; exists {
			selected = append(selected, r)
		}
	}

	return selected
}

// SubmitJob submits a new job.
func (s *MemoryStorage) SubmitJob(_ context.Context, input *SubmitJobInput) (*Job, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	jobID := uuid.New().String()

	job := &Job{
		CreatedAt:          nowMillis(),
		DependsOn:          input.DependsOn,
		JobARN:             resourceARN(kindJob, jobID),
		JobDefinition:      input.JobDefinition,
		JobID:              jobID,
		JobName:            input.JobName,
		JobQueue:           input.JobQueue,
		Parameters:         input.Parameters,
		PropagateTags:      input.PropagateTags,
		RetryStrategy:      input.RetryStrategy,
		SchedulingPriority: input.SchedulingPriorityOverride,
		ShareIdentifier:    input.ShareIdentifier,
		Status:             JobStatusSubmitted,
		Tags:               input.Tags,
		Timeout:            input.Timeout,
	}

	s.Jobs[jobID] = job

	s.saveLocked()

	return deepCopy[*Job](job)
}

// DescribeJobs describes jobs.
func (s *MemoryStorage) DescribeJobs(_ context.Context, jobIDs []string) ([]Job, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	var result []*Job

	for _, id := range jobIDs {
		if job, exists := s.Jobs[id]; exists {
			result = append(result, job)
		}
	}

	return deepCopy[[]Job](result)
}

// TerminateJob terminates a job.
func (s *MemoryStorage) TerminateJob(_ context.Context, jobID, reason string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	job, exists := s.Jobs[jobID]
	if !exists {
		return notExist(kindJob, jobID)
	}

	terminate(job, reason)

	s.saveLocked()

	return nil
}

// terminate ends job as a termination does.
func terminate(job *Job, reason string) {
	job.Status = JobStatusFailed
	job.StatusReason = reason
	job.IsTerminated = true
	job.StoppedAt = nowMillis()
}
