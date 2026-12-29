package scheduler

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"sync"
	"time"

	"github.com/sivchari/kumo/internal/service"
	"github.com/sivchari/kumo/internal/storage"
)

// Error codes.
const (
	errResourceNotFound    = "ResourceNotFoundException"
	errConflictException   = "ConflictException"
	errValidationException = "ValidationException"
)

// Default values.
const (
	defaultRegion    = "us-east-1"
	defaultGroupName = "default"
	defaultTimezone  = "UTC"
)

// Storage defines the Scheduler service storage interface.
type Storage interface {
	// Schedule operations
	CreateSchedule(ctx context.Context, name string, req *CreateScheduleRequest) (*Schedule, error)
	GetSchedule(ctx context.Context, name, groupName string) (*Schedule, error)
	UpdateSchedule(ctx context.Context, name string, req *UpdateScheduleRequest) (*Schedule, error)
	DeleteSchedule(ctx context.Context, name, groupName string) error
	ListSchedules(ctx context.Context, groupName string, limit int32) ([]*Schedule, error)

	// Schedule group operations
	CreateScheduleGroup(ctx context.Context, name string, req *CreateScheduleGroupRequest) (*ScheduleGroup, error)
	GetScheduleGroup(ctx context.Context, name string) (*ScheduleGroup, error)
	DeleteScheduleGroup(ctx context.Context, name string) error
	ListScheduleGroups(ctx context.Context, limit int32) ([]*ScheduleGroup, error)

	// Tag operations, on the ARN of a schedule group
	ListTagsForResource(ctx context.Context, arn string) ([]Tag, error)
	TagResource(ctx context.Context, arn string, tags []Tag) error
	UntagResource(ctx context.Context, arn string, keys []string) error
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
	_ json.Marshaler   = (*MemoryStorage)(nil)
	_ json.Unmarshaler = (*MemoryStorage)(nil)
)

// MemoryStorage implements Storage with in-memory data.
type MemoryStorage struct {
	mu             sync.RWMutex              `json:"-"`
	Schedules      map[string]*Schedule      `json:"schedules"`      // key: groupName/scheduleName
	ScheduleGroups map[string]*ScheduleGroup `json:"scheduleGroups"` // key: groupName
	region         string
	accountID      string
	dataDir        string
}

// NewMemoryStorage creates a new MemoryStorage.
func NewMemoryStorage(opts ...Option) *MemoryStorage {
	region := os.Getenv("AWS_DEFAULT_REGION")
	if region == "" {
		region = defaultRegion
	}

	ms := &MemoryStorage{
		Schedules:      make(map[string]*Schedule),
		ScheduleGroups: make(map[string]*ScheduleGroup),
		region:         region,
		accountID:      service.AccountID(),
	}

	for _, o := range opts {
		o(ms)
	}

	if ms.dataDir != "" {
		_ = storage.Load(ms.dataDir, "scheduler", ms)
	}

	// A loaded default group is kept, with its tags.
	if _, ok := ms.ScheduleGroups[defaultGroupName]; !ok {
		ms.ScheduleGroups[defaultGroupName] = &ScheduleGroup{
			Name:         defaultGroupName,
			ARN:          generateScheduleGroupARN(ms.region, service.AccountID(), defaultGroupName),
			State:        ScheduleGroupStateActive,
			CreationDate: time.Now(),
		}
	}

	return ms
}

// MarshalJSON serializes the storage state to JSON.
func (m *MemoryStorage) MarshalJSON() ([]byte, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	type Alias MemoryStorage

	data, err := json.Marshal(&struct{ *Alias }{Alias: (*Alias)(m)})
	if err != nil {
		return nil, fmt.Errorf("failed to marshal: %w", err)
	}

	return data, nil
}

// UnmarshalJSON restores the storage state from JSON.
func (m *MemoryStorage) UnmarshalJSON(data []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	type Alias MemoryStorage

	aux := &struct{ *Alias }{Alias: (*Alias)(m)}

	if err := json.Unmarshal(data, aux); err != nil {
		return fmt.Errorf("failed to unmarshal: %w", err)
	}

	if m.Schedules == nil {
		m.Schedules = make(map[string]*Schedule)
	}

	if m.ScheduleGroups == nil {
		m.ScheduleGroups = make(map[string]*ScheduleGroup)
	}

	return nil
}

// saveLocked persists the current state to disk while the caller holds the lock.
func (m *MemoryStorage) saveLocked() {
	if m.dataDir == "" {
		return
	}

	storage.ScheduleSave(m.dataDir, "scheduler", m.MarshalJSON)
}

// Close saves the storage state to disk if persistence is enabled.
func (m *MemoryStorage) Close() error {
	if m.dataDir == "" {
		return nil
	}

	if err := storage.Save(m.dataDir, "scheduler", m); err != nil {
		return fmt.Errorf("failed to save: %w", err)
	}

	return nil
}

// CreateSchedule creates a new schedule. A retry of the request that created a
// schedule returns it.
func (m *MemoryStorage) CreateSchedule(_ context.Context, name string, req *CreateScheduleRequest) (*Schedule, error) {
	creation, err := newCreation(req.ClientToken, req)
	if err != nil {
		return nil, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	groupName := defaultString(req.GroupName, defaultGroupName)
	key := scheduleKey(groupName, name)

	if existing, exists := m.Schedules[key]; exists {
		if creation.repeats(existing.Created) {
			return clone(existing)
		}

		return nil, &Error{Code: errConflictException, Message: "Schedule already exists: " + name}
	}

	if _, exists := m.ScheduleGroups[groupName]; !exists {
		return nil, &Error{Code: errResourceNotFound, Message: "ScheduleGroup not found: " + groupName}
	}

	scheduleARN := generateScheduleARN(m.region, m.accountID, groupName, name)
	now := time.Now()

	schedule := &Schedule{
		Name:                       name,
		ARN:                        scheduleARN,
		GroupName:                  groupName,
		Description:                req.Description,
		ScheduleExpression:         req.ScheduleExpression,
		ScheduleExpressionTimezone: defaultString(req.ScheduleExpressionTimezone, defaultTimezone),
		State:                      defaultString(req.State, StateEnabled),
		FlexibleTimeWindow:         req.FlexibleTimeWindow,
		Target:                     req.Target,
		KmsKeyArn:                  req.KmsKeyArn,
		ActionAfterCompletion:      defaultString(req.ActionAfterCompletion, ActionNone),
		CreationDate:               now,
		LastModificationDate:       now,
		Created:                    creation,
	}

	schedule.StartDate = (*time.Time)(req.StartDate)
	schedule.EndDate = (*time.Time)(req.EndDate)

	// A copy: req stays the caller's.
	stored, err := clone(schedule)
	if err != nil {
		return nil, err
	}

	m.Schedules[key] = stored

	m.saveLocked()

	return schedule, nil
}

// GetSchedule gets a schedule.
func (m *MemoryStorage) GetSchedule(_ context.Context, name, groupName string) (*Schedule, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	groupName = defaultString(groupName, defaultGroupName)
	key := scheduleKey(groupName, name)

	schedule, exists := m.Schedules[key]
	if !exists {
		return nil, &Error{Code: errResourceNotFound, Message: "Schedule not found: " + name}
	}

	return clone(schedule)
}

// UpdateSchedule updates a schedule.
func (m *MemoryStorage) UpdateSchedule(_ context.Context, name string, req *UpdateScheduleRequest) (*Schedule, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	groupName := defaultString(req.GroupName, defaultGroupName)
	key := scheduleKey(groupName, name)

	current, exists := m.Schedules[key]
	if !exists {
		return nil, &Error{Code: errResourceNotFound, Message: "Schedule not found: " + name}
	}

	// Changes go to a copy, so that a failure leaves the stored schedule as it was.
	updated := *current
	schedule := &updated

	schedule.Description = req.Description
	schedule.ScheduleExpression = req.ScheduleExpression
	schedule.ScheduleExpressionTimezone = defaultString(req.ScheduleExpressionTimezone, defaultTimezone)
	// The update replaces the schedule: what it leaves out goes back to the
	// default, not to the previous value.
	schedule.State = defaultString(req.State, StateEnabled)
	schedule.FlexibleTimeWindow = req.FlexibleTimeWindow
	schedule.Target = req.Target
	schedule.KmsKeyArn = req.KmsKeyArn
	schedule.ActionAfterCompletion = defaultString(req.ActionAfterCompletion, ActionNone)
	schedule.LastModificationDate = time.Now()

	schedule.StartDate = (*time.Time)(req.StartDate)
	schedule.EndDate = (*time.Time)(req.EndDate)

	stored, err := clone(schedule)
	if err != nil {
		return nil, err
	}

	m.Schedules[key] = stored

	m.saveLocked()

	return schedule, nil
}

// DeleteSchedule deletes a schedule.
func (m *MemoryStorage) DeleteSchedule(_ context.Context, name, groupName string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	groupName = defaultString(groupName, defaultGroupName)
	key := scheduleKey(groupName, name)

	if _, exists := m.Schedules[key]; !exists {
		return &Error{Code: errResourceNotFound, Message: "Schedule not found: " + name}
	}

	delete(m.Schedules, key)

	m.saveLocked()

	return nil
}

// ListSchedules lists schedules.
func (m *MemoryStorage) ListSchedules(_ context.Context, groupName string, limit int32) ([]*Schedule, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	result := make([]*Schedule, 0, len(m.Schedules))

	for _, schedule := range m.Schedules {
		if groupName != "" && schedule.GroupName != groupName {
			continue
		}

		result = append(result, schedule)

		if limit > 0 && len(result) >= int(limit) {
			break
		}
	}

	copied, err := clone(&result)
	if err != nil {
		return nil, err
	}

	return *copied, nil
}

// CreateScheduleGroup creates a new schedule group. A retry of the request that
// created a group returns it.
func (m *MemoryStorage) CreateScheduleGroup(_ context.Context, name string, req *CreateScheduleGroupRequest) (*ScheduleGroup, error) {
	creation, err := newCreation(req.ClientToken, req)
	if err != nil {
		return nil, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if existing, exists := m.ScheduleGroups[name]; exists {
		if creation.repeats(existing.Created) {
			return clone(existing)
		}

		return nil, &Error{Code: errConflictException, Message: "ScheduleGroup already exists: " + name}
	}

	groupARN := generateScheduleGroupARN(m.region, m.accountID, name)
	now := time.Now()

	group := &ScheduleGroup{
		Name:         name,
		ARN:          groupARN,
		State:        ScheduleGroupStateActive,
		CreationDate: now,
		Tags:         tagMap(req.Tags),
		Created:      creation,
	}

	stored, err := clone(group)
	if err != nil {
		return nil, err
	}

	m.ScheduleGroups[name] = stored

	m.saveLocked()

	return group, nil
}

// GetScheduleGroup gets a schedule group.
func (m *MemoryStorage) GetScheduleGroup(_ context.Context, name string) (*ScheduleGroup, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	group, exists := m.ScheduleGroups[name]
	if !exists {
		return nil, &Error{Code: errResourceNotFound, Message: "ScheduleGroup not found: " + name}
	}

	return clone(group)
}

// DeleteScheduleGroup deletes a schedule group.
func (m *MemoryStorage) DeleteScheduleGroup(_ context.Context, name string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if name == defaultGroupName {
		return &Error{Code: errValidationException, Message: "Cannot delete default schedule group"}
	}

	if _, exists := m.ScheduleGroups[name]; !exists {
		return &Error{Code: errResourceNotFound, Message: "ScheduleGroup not found: " + name}
	}

	// The service deletes them behind a DELETING state; kumo does it at once.
	maps.DeleteFunc(m.Schedules, func(_ string, schedule *Schedule) bool {
		return schedule.GroupName == name
	})

	delete(m.ScheduleGroups, name)

	m.saveLocked()

	return nil
}

// ListScheduleGroups lists schedule groups.
func (m *MemoryStorage) ListScheduleGroups(_ context.Context, limit int32) ([]*ScheduleGroup, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	result := make([]*ScheduleGroup, 0, len(m.ScheduleGroups))

	for _, group := range m.ScheduleGroups {
		result = append(result, group)

		if limit > 0 && len(result) >= int(limit) {
			break
		}
	}

	copied, err := clone(&result)
	if err != nil {
		return nil, err
	}

	return *copied, nil
}

// Helper functions.

// clone returns what a snapshot of v would load: a copy that shares no memory
// with v, whatever fields its type has.
func clone[T any](v *T) (*T, error) {
	data, err := json.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("failed to copy: %w", err)
	}

	copied := new(T)
	if err := json.Unmarshal(data, copied); err != nil {
		return nil, fmt.Errorf("failed to copy: %w", err)
	}

	return copied, nil
}

func generateScheduleARN(region, accountID, groupName, scheduleName string) string {
	return fmt.Sprintf("arn:aws:scheduler:%s:%s:schedule/%s/%s", region, accountID, groupName, scheduleName)
}

func generateScheduleGroupARN(region, accountID, groupName string) string {
	return fmt.Sprintf("arn:aws:scheduler:%s:%s:schedule-group/%s", region, accountID, groupName)
}

func scheduleKey(groupName, scheduleName string) string {
	return groupName + "/" + scheduleName
}

func defaultString(value, defaultValue string) string {
	if value == "" {
		return defaultValue
	}

	return value
}

// Ensure MemoryStorage implements Storage.
var _ Storage = (*MemoryStorage)(nil)
