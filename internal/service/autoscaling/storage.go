package autoscaling

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"slices"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/sivchari/kumo/internal/service"
	"github.com/sivchari/kumo/internal/storage"
)

const (
	serviceName   = "autoscaling"
	defaultRegion = "us-east-1"
)

// Storage holds the Auto Scaling resources. It never calls another service:
// what a change asks of EC2 or Elastic Load Balancing is returned by NextStep,
// and messages to send by TakeMessages.
type Storage interface {
	CreateLaunchConfiguration(ctx context.Context, lc *LaunchConfiguration) error
	DescribeLaunchConfigurations(ctx context.Context, names []string) ([]*LaunchConfiguration, error)
	DeleteLaunchConfiguration(ctx context.Context, name string) error
	CountResources(ctx context.Context) (groups, launchConfigurations int)

	CreateGroup(ctx context.Context, in *NewGroup) error
	UpdateGroup(ctx context.Context, name string, change *GroupChange) error
	DeleteGroup(ctx context.Context, name string, force bool) (*DeletedGroup, error)
	Groups(ctx context.Context, names []string) ([]*GroupView, error)
	Group(ctx context.Context, name string) (*GroupView, error)
	GroupOf(ctx context.Context, instanceID string) string
	SetDesiredCapacity(ctx context.Context, name string, desired int, honorCooldown bool) error

	AttachInstances(ctx context.Context, name string, instances []*ComputeInstance) error
	DetachInstances(ctx context.Context, name string, ids []string, decrement bool) ([]*Activity, error)
	TerminateInstance(ctx context.Context, id string, decrement bool) (*Activity, error)
	SetInstanceProtection(ctx context.Context, name string, ids []string, protected bool) error
	SetInstanceHealth(ctx context.Context, id, status string, respectGrace bool) error

	CreateOrUpdateTags(ctx context.Context, tags []Tag) error
	DeleteTags(ctx context.Context, tags []Tag) error
	DescribeTags(ctx context.Context, filters []Filter) ([]Tag, error)

	PutScalingPolicy(ctx context.Context, policy *ScalingPolicy) (string, error)
	DescribePolicies(ctx context.Context, req *DescribePoliciesRequest) ([]*ScalingPolicy, error)
	DeletePolicy(ctx context.Context, group, policy string) error
	ExecutePolicy(ctx context.Context, req *ExecutePolicyRequest) error

	PutScheduledAction(ctx context.Context, group string, action *ScheduledAction) error
	DescribeScheduledActions(ctx context.Context, req *DescribeScheduledActionsRequest) ([]*ScheduledAction, error)
	DeleteScheduledAction(ctx context.Context, group, name string) error

	PutLifecycleHook(ctx context.Context, group string, spec *LifecycleHookSpecification) error
	DescribeLifecycleHooks(ctx context.Context, group string, names []string) ([]*LifecycleHook, error)
	DeleteLifecycleHook(ctx context.Context, group, name string) error
	CompleteLifecycleAction(ctx context.Context, req *LifecycleActionRequest) error
	RecordLifecycleActionHeartbeat(ctx context.Context, req *LifecycleActionRequest) error

	PutWarmPool(ctx context.Context, req *PutWarmPoolRequest) error
	DeleteWarmPool(ctx context.Context, group string, force bool) (*DeletedGroup, error)

	SetMetrics(ctx context.Context, group string, metrics []string, enable bool) error
	PutNotificationConfiguration(ctx context.Context, group, topic string, types []string) error
	DeleteNotificationConfiguration(ctx context.Context, group, topic string) error
	DescribeNotificationConfigurations(ctx context.Context, groups []string) ([]NotificationConfiguration, error)
	SetProcesses(ctx context.Context, group string, processes []string, suspend bool) error

	AttachTargetGroups(ctx context.Context, group string, arns []string) error
	DetachTargetGroups(ctx context.Context, group string, arns []string) ([]string, error)

	DescribeScalingActivities(ctx context.Context, req *DescribeScalingActivitiesRequest) ([]*Activity, error)

	StartInstanceRefresh(ctx context.Context, in *NewRefresh) (string, error)
	CancelInstanceRefresh(ctx context.Context, group string, wait bool) (string, error)
	RollbackInstanceRefresh(ctx context.Context, group string, current *Template) (string, error)
	InstanceRefreshes(ctx context.Context, group string) ([]*InstanceRefresh, error)

	NextStep(ctx context.Context, group string) *Step
	FinishStep(ctx context.Context, step *Step, result *StepResult) (orphan string)
	Observations(ctx context.Context, group string) []Observation
	ReportStates(ctx context.Context, group string, observed []Observation)

	TakeMessages(ctx context.Context) []Message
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

// MemoryStorage implements Storage with in-memory data.
type MemoryStorage struct {
	mu                   sync.Mutex
	LaunchConfigurations map[string]*LaunchConfiguration
	GroupRecords         map[string]*groupRecord
	// Activities are the scaling activities, oldest first.
	Activities []*Activity
	// LastKey is the last key given to an instance record.
	LastKey int

	messages []Message
	dataDir  string
	region   string
	now      func() time.Time
}

// NewMemoryStorage creates a new in-memory Auto Scaling storage.
func NewMemoryStorage(opts ...Option) *MemoryStorage {
	region := os.Getenv("AWS_DEFAULT_REGION")
	if region == "" {
		region = defaultRegion
	}

	s := &MemoryStorage{
		LaunchConfigurations: make(map[string]*LaunchConfiguration),
		GroupRecords:         make(map[string]*groupRecord),
		region:               region,
		now:                  func() time.Time { return time.Now().UTC().Truncate(time.Millisecond) },
	}
	for _, o := range opts {
		o(s)
	}

	if s.dataDir != "" {
		_ = storage.Load(s.dataDir, serviceName, s)
	}

	return s
}

// MarshalJSON serializes the storage state to JSON.
func (m *MemoryStorage) MarshalJSON() ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	type Alias MemoryStorage

	data, err := json.Marshal(&struct{ *Alias }{Alias: (*Alias)(m)})
	if err != nil {
		return nil, fmt.Errorf("failed to marshal: %w", err)
	}

	return data, nil
}

// UnmarshalJSON restores the storage state from JSON. Instances whose launch
// had not finished are dropped.
func (m *MemoryStorage) UnmarshalJSON(data []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	type Alias MemoryStorage

	aux := &struct{ *Alias }{Alias: (*Alias)(m)}

	if err := json.Unmarshal(data, aux); err != nil {
		return fmt.Errorf("failed to unmarshal: %w", err)
	}

	if m.LaunchConfigurations == nil {
		m.LaunchConfigurations = make(map[string]*LaunchConfiguration)
	}

	if m.GroupRecords == nil {
		m.GroupRecords = make(map[string]*groupRecord)
	}

	for _, r := range m.GroupRecords {
		r.initMaps()

		for _, inst := range r.Instances {
			if inst.ID == "" {
				m.endUnfinishedLocked(inst)
			}
		}

		r.Instances = slices.DeleteFunc(r.Instances, func(i *instance) bool { return i.ID == "" })
	}

	return nil
}

// initMaps makes the maps of a loaded group that its snapshot does not hold.
func (r *groupRecord) initMaps() {
	if r.Suspended == nil {
		r.Suspended = make(map[string]time.Time)
	}

	if r.Hooks == nil {
		r.Hooks = make(map[string]*LifecycleHook)
	}

	if r.Policies == nil {
		r.Policies = make(map[string]*ScalingPolicy)
	}

	if r.ScheduledActions == nil {
		r.ScheduledActions = make(map[string]*ScheduledAction)
	}

	if r.NextRuns == nil {
		r.NextRuns = make(map[string]time.Time)
	}
}

// saveLocked persists the current state to disk while the caller holds the lock.
func (m *MemoryStorage) saveLocked() {
	if m.dataDir == "" {
		return
	}

	storage.ScheduleSave(m.dataDir, serviceName, m.MarshalJSON)
}

// Close saves the storage state to disk if persistence is enabled.
func (m *MemoryStorage) Close() error {
	if m.dataDir == "" {
		return nil
	}

	if err := storage.Save(m.dataDir, serviceName, m); err != nil {
		return fmt.Errorf("failed to save: %w", err)
	}

	return nil
}

// withGroup runs fn on the named group under the lock and persists the change.
// Scheduled runs that are due happen first, so that fn does not get overridden
// by one of them later, and failed launches are tried again after it.
func (m *MemoryStorage) withGroup(name string, fn func(r *groupRecord) error) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	r, ok := m.GroupRecords[name]
	if !ok {
		return groupNotFound(name)
	}

	m.runScheduledLocked(r)

	if err := fn(r); err != nil {
		return err
	}

	r.backoff = nil

	m.saveLocked()

	return nil
}

// groupNamesLocked returns the names of the groups in name order.
func (m *MemoryStorage) groupNamesLocked() []string {
	return slices.Sorted(maps.Keys(m.GroupRecords))
}

// arn builds the ARN of an Auto Scaling resource.
func (m *MemoryStorage) arn(resource string) string {
	return fmt.Sprintf("arn:aws:autoscaling:%s:%s:%s", m.region, service.AccountID(), resource)
}

func newID() string {
	return uuid.New().String()
}

// clone returns a deep copy of the exported fields of v, so that a caller can
// read it without the lock. It panics if v cannot be encoded, which requests
// cannot cause: the decoder refuses the values JSON cannot hold.
func clone[T any](v T) T {
	var out T

	data, err := json.Marshal(v)
	if err != nil {
		panic(fmt.Sprintf("autoscaling: cannot encode %T: %v", v, err))
	}

	if err := json.Unmarshal(data, &out); err != nil {
		panic(fmt.Sprintf("autoscaling: cannot decode %T: %v", v, err))
	}

	return out
}
