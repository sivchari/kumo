package sfn

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"reflect"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"

	"github.com/sivchari/kumo/internal/service"
	"github.com/sivchari/kumo/internal/storage"
)

// Error codes.
const (
	errStateMachineDoesNotExist  = "StateMachineDoesNotExist"
	errStateMachineAlreadyExists = "StateMachineAlreadyExists"
	errExecutionDoesNotExist     = "ExecutionDoesNotExist"
	errExecutionAlreadyExists    = "ExecutionAlreadyExists"
	errInvalidDefinition         = "InvalidDefinition"
	errInvalidExecutionInput     = "InvalidExecutionInput"
	errInvalidOutput             = "InvalidOutput"
	// errResourceNotFound is DescribeMapRun's documented error for a
	// mapRunArn kumo has never recorded.
	errResourceNotFound = "ResourceNotFound"

	msgStateMachineDoesNotExist = "State machine does not exist"
	msgExecutionDoesNotExist    = "Execution does not exist"
)

// Storage defines the Step Functions storage interface.
type Storage interface {
	// State machine operations.
	CreateStateMachine(ctx context.Context, req *CreateStateMachineRequest) (*StateMachine, error)
	DeleteStateMachine(ctx context.Context, arn string) error
	DescribeStateMachine(ctx context.Context, arn string) (*StateMachine, error)
	ListStateMachines(ctx context.Context, maxResults int32, nextToken string) ([]*StateMachine, string, error)

	// Execution operations.
	StartExecution(ctx context.Context, stateMachineArn, name, input, traceHeader string) (*Execution, error)
	StopExecution(ctx context.Context, executionArn, errorCode, cause string) (*Execution, error)
	DescribeExecution(ctx context.Context, executionArn string) (*Execution, error)
	ListExecutions(ctx context.Context, stateMachineArn, statusFilter string, maxResults int32, nextToken string) ([]*Execution, string, error)
	GetExecutionHistory(ctx context.Context, executionArn string, maxResults int32, nextToken string, reverseOrder bool) ([]*HistoryEvent, string, error)

	// Map Run operations (see maprun.go): distributed-mode Map states each
	// create a Map Run record, queryable the same way real AWS's own
	// DescribeMapRun/ListMapRuns are.
	DescribeMapRun(ctx context.Context, mapRunArn string) (*MapRun, error)
	ListMapRuns(ctx context.Context, executionArn string, maxResults int32, nextToken string) ([]*MapRun, string, error)

	// Tag operations.
	TagResource(ctx context.Context, resourceArn string, tags []Tag) error
	UntagResource(ctx context.Context, resourceArn string, tagKeys []string) error
	ListTagsForResource(ctx context.Context, resourceArn string) ([]Tag, error)

	// Version and alias operations.
	ListStateMachineVersions(ctx context.Context, stateMachineArn string, maxResults int32, nextToken string) ([]map[string]string, string, error)
	ListStateMachineAliases(ctx context.Context, stateMachineArn string, maxResults int32, nextToken string) ([]map[string]string, string, error)

	// Activity operations.
	CreateActivity(ctx context.Context, name string, tags []Tag) (*Activity, error)
	DescribeActivity(ctx context.Context, arn string) (*Activity, error)
	ListActivities(ctx context.Context, maxResults int32, nextToken string) ([]*Activity, string, error)
	DeleteActivity(ctx context.Context, arn string) error
	GetActivityTask(ctx context.Context, activityArn, workerName string) (taskToken, input string, err error)

	// Task token operations, shared by callback (.waitForTaskToken) Task
	// states and activity Task states.
	SendTaskSuccess(ctx context.Context, taskToken, output string) error
	SendTaskFailure(ctx context.Context, taskToken, errorName, cause string) error
	SendTaskHeartbeat(ctx context.Context, taskToken string) error

	// DispatchAction dispatches the request to the appropriate handler.
	DispatchAction(action string) bool
}

// Option is a configuration option for MemoryStorage.
type Option func(*MemoryStorage)

// WithDataDir enables persistent storage in the specified directory.
func WithDataDir(dir string) Option {
	return func(s *MemoryStorage) {
		s.dataDir = dir
	}
}

// WithBaseURL overrides the base URL for cross-service HTTP calls (SQS,
// Lambda); without it the engine follows service.BaseURL.
func WithBaseURL(url string) Option {
	return func(s *MemoryStorage) {
		s.baseURL = url
	}
}

// Compile-time interface checks.
var (
	_ json.Marshaler   = (*MemoryStorage)(nil)
	_ json.Unmarshaler = (*MemoryStorage)(nil)
)

// MemoryStorage implements Storage with in-memory data.
type MemoryStorage struct {
	mu            sync.RWMutex              `json:"-"`
	StateMachines map[string]*StateMachine  `json:"stateMachines"`
	Executions    map[string]*ExecutionData `json:"executions"`
	Activities    map[string]*Activity      `json:"activities"`
	Tags          map[string][]Tag          `json:"tags"`
	MapRuns       map[string]*MapRun        `json:"mapRuns"`
	region        string
	accountID     string
	dataDir       string
	baseURL       string
	engine        *executionEngine

	// closed keeps executions from starting to run once Close has begun to wait
	// for running. It is checked under mu, so that none joins running after
	// stopExecutions has had the read lock.
	closed  atomic.Bool
	running sync.WaitGroup
}

// closeTimeout bounds how long Close waits for executions to stop.
const closeTimeout = service.CloseTimeout

// firstHistoryEventID is the id of an execution's first history event. Events
// are numbered sequentially within one execution's history, starting at one,
// so the next id is always len(History) + firstHistoryEventID and needs no
// counter of its own to persist.
const firstHistoryEventID = 1

// ExecutionData holds execution information and its history.
type ExecutionData struct {
	Execution *Execution      `json:"execution"`
	History   []*HistoryEvent `json:"history"`

	// done is closed exactly once when Execution leaves RUNNING, and cancel
	// stops its goroutine. Both are runtime-only: an execution restored from
	// disk has no goroutine, so they are created on demand (see doneChanLocked).
	done   chan struct{}      `json:"-"`
	cancel context.CancelFunc `json:"-"`

	// contextObject holds the members of the Context object that are fixed at
	// the start.
	contextObject map[string]any
}

// NewMemoryStorage creates a new in-memory storage.
func NewMemoryStorage(opts ...Option) *MemoryStorage {
	region := os.Getenv("AWS_DEFAULT_REGION")
	if region == "" {
		region = "us-east-1"
	}

	s := &MemoryStorage{
		StateMachines: make(map[string]*StateMachine),
		Executions:    make(map[string]*ExecutionData),
		Activities:    make(map[string]*Activity),
		Tags:          make(map[string][]Tag),
		MapRuns:       make(map[string]*MapRun),
		region:        region,
		accountID:     service.AccountID(),
	}
	for _, o := range opts {
		o(s)
	}

	s.engine = newExecutionEngine(s.baseURL)
	// Wire the engine's states:startExecution and Map Run bookkeeping back to
	// this storage as a direct reference rather than an HTTP round trip.
	s.engine.starter = s
	s.engine.mapRuns = s

	if s.dataDir != "" {
		_ = storage.Load(s.dataDir, "states", s)
	}

	return s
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

	if err := json.Unmarshal(data, aux); err != nil {
		return fmt.Errorf("failed to unmarshal: %w", err)
	}

	if s.StateMachines == nil {
		s.StateMachines = make(map[string]*StateMachine)
	}

	if s.Executions == nil {
		s.Executions = make(map[string]*ExecutionData)
	}

	if s.Activities == nil {
		s.Activities = make(map[string]*Activity)
	}

	if s.Tags == nil {
		s.Tags = make(map[string][]Tag)
	}

	if s.MapRuns == nil {
		s.MapRuns = make(map[string]*MapRun)
	}

	return nil
}

// saveLocked persists the current state to disk while the caller holds the lock.
func (s *MemoryStorage) saveLocked() {
	if s.dataDir == "" {
		return
	}

	storage.ScheduleSave(s.dataDir, "states", s.MarshalJSON)
}

// Close saves the storage state to disk if persistence is enabled, and stops the
// running executions.
func (s *MemoryStorage) Close() error {
	// After the save, so that the snapshot keeps them RUNNING rather than
	// failed by the shutdown.
	defer s.stopExecutions()

	if s.dataDir == "" {
		return nil
	}

	if err := storage.Save(s.dataDir, "states", s); err != nil {
		return fmt.Errorf("failed to save: %w", err)
	}

	return nil
}

// stopExecutions cancels the running executions and waits for their goroutines,
// for no longer than closeTimeout.
func (s *MemoryStorage) stopExecutions() {
	s.closed.Store(true)

	s.mu.RLock()
	for _, ed := range s.Executions {
		if ed.cancel != nil {
			ed.cancel()
		}
	}
	s.mu.RUnlock()

	done := make(chan struct{})

	go func() {
		defer close(done)

		s.running.Wait()
	}()

	select {
	case <-done:
	case <-time.After(closeTimeout):
		slog.Warn("sfn: executions did not stop in time", "timeout", closeTimeout)
	}
}

// CreateStateMachine creates a new state machine.
func (s *MemoryStorage) CreateStateMachine(_ context.Context, req *CreateStateMachineRequest) (*StateMachine, error) {
	if err := checkDefinition(req.Definition); err != nil {
		return nil, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	arn := fmt.Sprintf("arn:aws:states:%s:%s:stateMachine:%s", s.region, s.accountID, req.Name)

	smType := StateMachineTypeStandard
	if req.Type == string(StateMachineTypeExpress) {
		smType = StateMachineTypeExpress
	}

	if existing, exists := s.StateMachines[arn]; exists {
		if !sameStateMachine(existing, req, smType) {
			return nil, &ServiceError{Code: errStateMachineAlreadyExists, Message: "State machine already exists"}
		}

		return copyOf(existing), nil
	}

	now := time.Now()
	sm := &StateMachine{
		StateMachineArn:      arn,
		Name:                 req.Name,
		Definition:           req.Definition,
		RoleArn:              req.RoleArn,
		Type:                 smType,
		Status:               StateMachineStatusActive,
		CreationDate:         now,
		LoggingConfiguration: req.LoggingConfiguration,
		TracingConfiguration: req.TracingConfiguration,
		RevisionID:           uuid.New().String(),
	}

	s.StateMachines[arn] = sm

	if len(req.Tags) > 0 {
		s.Tags[arn] = append([]Tag{}, req.Tags...)
	}

	s.saveLocked()

	return copyOf(sm), nil
}

// copyOf returns a shallow copy of a stored resource, so that no caller holds
// the stored one.
func copyOf[T any](v *T) *T {
	c := *v

	return &c
}

// sameStateMachine reports whether req repeats the request that created sm.
// As AWS does, it ignores roleArn and tags.
func sameStateMachine(sm *StateMachine, req *CreateStateMachineRequest, smType StateMachineType) bool {
	return sm.Definition == req.Definition && sm.Type == smType &&
		reflect.DeepEqual(sm.LoggingConfiguration, req.LoggingConfiguration) &&
		reflect.DeepEqual(sm.TracingConfiguration, req.TracingConfiguration)
}

// DeleteStateMachine deletes a state machine. Deleting one that does not exist
// succeeds, as it does on AWS.
func (s *MemoryStorage) DeleteStateMachine(_ context.Context, arn string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	delete(s.StateMachines, arn)
	delete(s.Tags, arn)

	s.saveLocked()

	return nil
}

// DescribeStateMachine describes a state machine.
func (s *MemoryStorage) DescribeStateMachine(_ context.Context, arn string) (*StateMachine, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	sm, exists := s.StateMachines[arn]
	if !exists {
		return nil, &ServiceError{Code: errStateMachineDoesNotExist, Message: msgStateMachineDoesNotExist}
	}

	return copyOf(sm), nil
}

// ListStateMachines lists state machines, oldest first.
func (s *MemoryStorage) ListStateMachines(_ context.Context, maxResults int32, nextToken string) ([]*StateMachine, string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	stateMachines := make([]*StateMachine, 0, len(s.StateMachines))
	for _, sm := range s.StateMachines {
		stateMachines = append(stateMachines, copyOf(sm))
	}

	return listing[*StateMachine]{
		scope: []string{"ListStateMachines"},
		position: func(sm *StateMachine) position {
			return position{number: sm.CreationDate.UnixNano(), id: sm.StateMachineArn}
		},
	}.page(stateMachines, maxResults, nextToken)
}

// StartExecution starts a new execution.
func (s *MemoryStorage) StartExecution(ctx context.Context, stateMachineArn, name, input, traceHeader string) (*Execution, error) {
	return s.startExecutionAtDepth(ctx, stateMachineArn, name, input, traceHeader, 0)
}

// startNestedExecution implements executionStarter for a
// states:startExecution Task: like StartExecution, but carries the caller's
// nesting depth through since StartExecution's ctx parameter cannot.
func (s *MemoryStorage) startNestedExecution(ctx context.Context, stateMachineArn, name, input string, depth int) (*Execution, error) {
	return s.startExecutionAtDepth(ctx, stateMachineArn, name, input, "", depth)
}

// startExecutionAtDepth is StartExecution/startNestedExecution's shared
// implementation.
func (s *MemoryStorage) startExecutionAtDepth(_ context.Context, stateMachineArn, name, input, traceHeader string, depth int) (*Execution, error) {
	input = cmp.Or(input, "{}")
	if !json.Valid([]byte(input)) {
		return nil, &ServiceError{Code: errInvalidExecutionInput, Message: "Invalid State Machine Execution Input: not valid JSON"}
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	sm, exists := s.StateMachines[stateMachineArn]
	if !exists {
		return nil, &ServiceError{Code: errStateMachineDoesNotExist, Message: msgStateMachineDoesNotExist}
	}

	execName := name
	if execName == "" {
		execName = uuid.New().String()
	}

	executionArn := fmt.Sprintf("arn:aws:states:%s:%s:execution:%s:%s", s.region, s.accountID, sm.Name, execName)

	if ed, exists := s.Executions[executionArn]; exists {
		if !repeatsStart(sm, ed.Execution, input) {
			return nil, &ServiceError{Code: errExecutionAlreadyExists, Message: "Execution already exists"}
		}

		return copyExecution(ed.Execution), nil
	}

	now := time.Now()
	exec := s.createExecution(executionArn, stateMachineArn, execName, input, traceHeader, now)

	const startID = firstHistoryEventID

	history := []*HistoryEvent{
		{
			Timestamp: now, Type: HistoryEventTypeExecutionStarted, ID: startID, PreviousEventID: 0,
			ExecutionStartedEventDetails: &ExecutionStartedEventDetails{
				Input: input, InputDetails: &CloudWatchEventsExecutionDataDetails{Included: true}, RoleArn: sm.RoleArn,
			},
		},
	}

	ed := &ExecutionData{Execution: exec, History: history, done: make(chan struct{})}
	s.Executions[executionArn] = ed

	s.saveLocked()

	// Parse the definition and run the state machine asynchronously.
	definition := sm.Definition
	ed.contextObject = executionContextObject(exec, sm)

	if !s.closed.Load() {
		s.running.Go(func() { s.runExecution(ed, definition, input, startID, depth) })
	}

	return copyExecution(exec), nil
}

// repeatsStart reports whether a StartExecution with input under the name of
// exec repeats the request that started it: AWS answers such a request again
// while a STANDARD execution runs.
func repeatsStart(sm *StateMachine, exec *Execution, input string) bool {
	return sm.Type == StateMachineTypeStandard && exec.Status == ExecutionStatusRunning && exec.Input == input
}

// stopAbandonedExecution implements executionStarter. A closing storage leaves
// the execution as it is, like every other one it was running.
func (s *MemoryStorage) stopAbandonedExecution(executionArn string) {
	if s.closed.Load() {
		return
	}

	// The only error is that the execution is gone.
	_, _ = s.StopExecution(context.Background(), executionArn, "", "")
}

// executionDone implements executionStarter: it returns a channel that is
// closed once executionArn leaves RUNNING.
func (s *MemoryStorage) executionDone(executionArn string) (<-chan struct{}, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	ed, exists := s.Executions[executionArn]
	if !exists {
		return nil, &ServiceError{Code: errExecutionDoesNotExist, Message: msgExecutionDoesNotExist}
	}

	return s.doneChanLocked(ed), nil
}

// executionTimeoutCap bounds how long a background execution goroutine may
// run, independent of the definition's own TimeoutSeconds (real AWS has no
// default execution timeout). This is purely an emulator resource cap, so
// reaching it fails the execution instead of timing it out.
const executionTimeoutCap = 5 * time.Minute

// runExecution executes the state machine in a background goroutine, bounded
// by min(definition TimeoutSeconds, executionTimeoutCap). depth is the
// states:startExecution nesting depth (0 for a top-level execution).
func (s *MemoryStorage) runExecution(ed *ExecutionData, definition, input string, lastEventID int64, depth int) {
	defer s.recoverExecution(ed, lastEventID)

	def, err := parseDefinition(definition)
	if err != nil {
		s.failExecution(ed, lastEventID, errorStatesRuntime, fmt.Sprintf("Failed to parse definition: %v", err))

		return
	}

	ctx, cancel, definitionTimeoutApplies := executionContext(def)
	defer cancel()

	if !s.attachCancel(ed, cancel) {
		return
	}

	ctx = withNestedExecutionDepth(ctx, depth)
	ctx = withExecutionArn(ctx, ed.Execution.ExecutionArn)
	ctx = withContextObject(ctx, ed.contextObject)

	trail := &historyTrail{storage: s, ed: ed, last: lastEventID}

	output, err := s.engine.execute(withHistoryTrail(ctx, trail), def, input)
	if err != nil {
		switch {
		case !errors.Is(ctx.Err(), context.DeadlineExceeded):
			s.failExecution(ed, trail.lastID(), executionErrorCode(err), executionErrorCause(err))
		case definitionTimeoutApplies:
			s.timeOutExecution(ed, trail.lastID(), *def.TimeoutSeconds)
		default:
			// The cap is kumo's own, so it is not reported as a timeout of the
			// state machine.
			s.failExecution(ed, trail.lastID(), errorStatesRuntime, fmt.Sprintf(
				"kumo enforced its internal %s execution cap; the state machine did not set a TimeoutSeconds within that bound",
				executionTimeoutCap,
			))
		}

		return
	}

	s.succeedExecution(ed, trail.lastID(), output)
}

// executionContext builds the execution's context with deadline
// min(definition TimeoutSeconds, executionTimeoutCap), so a runaway
// execution can never leak a goroutine. definitionTimeoutApplies reports
// whether the definition's own TimeoutSeconds was the tighter bound.
func executionContext(def *stateMachineDefinition) (ctx context.Context, cancel context.CancelFunc, definitionTimeoutApplies bool) {
	effective := executionTimeoutCap

	if def.TimeoutSeconds != nil && *def.TimeoutSeconds > 0 {
		defTimeout := time.Duration(*def.TimeoutSeconds) * time.Second
		if defTimeout <= effective {
			effective = defTimeout
			definitionTimeoutApplies = true
		}
	}

	ctx, cancel = context.WithTimeout(context.Background(), effective)

	return ctx, cancel, definitionTimeoutApplies
}

// attachCancel records cancel on ed so StopExecution can stop the goroutine.
// It reports false if ed already left RUNNING or the storage is closed, in which
// case the goroutine must not run.
func (s *MemoryStorage) attachCancel(ed *ExecutionData, cancel context.CancelFunc) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.closed.Load() || ed.Execution.Status != ExecutionStatusRunning {
		return false
	}

	ed.cancel = cancel

	return true
}

// doneChanLocked returns ed's completion channel, creating it on first use.
// A restored execution has no goroutine to close it, so a non-RUNNING one
// gets an already-closed channel and a RUNNING one stays open until stopped.
// The caller holds s.mu.
func (s *MemoryStorage) doneChanLocked(ed *ExecutionData) chan struct{} {
	if ed.done == nil {
		ed.done = make(chan struct{})

		if ed.Execution.Status != ExecutionStatusRunning {
			close(ed.done)
		}
	}

	return ed.done
}

// terminalOutcome describes how an execution ended, for finishExecutionLocked.
type terminalOutcome struct {
	status ExecutionStatus
	// apply sets the status-specific fields on the execution.
	apply func(exec *Execution)
	// event carries the history event's type and details; finishExecutionLocked
	// fills in its identity and timing.
	event           HistoryEvent
	previousEventID int64
}

// finishExecutionLocked moves a RUNNING execution to o.status, appends the
// matching history event and closes its done channel. It reports false and
// changes nothing if ed already left RUNNING, which makes the terminal
// transition exactly-once. The caller holds s.mu.
func (s *MemoryStorage) finishExecutionLocked(ed *ExecutionData, o *terminalOutcome) bool {
	if ed.Execution.Status != ExecutionStatusRunning {
		return false
	}

	// Fetched before the status flips: doneChanLocked would otherwise hand
	// back an already-closed channel for a restored execution.
	done := s.doneChanLocked(ed)

	now := time.Now()
	ed.Execution.Status = o.status
	ed.Execution.StopDate = &now
	o.apply(ed.Execution)

	event := o.event
	event.Timestamp = now
	event.ID = int64(len(ed.History)) + firstHistoryEventID
	event.PreviousEventID = o.previousEventID
	ed.History = append(ed.History, &event)

	close(done)

	s.saveLocked()

	return true
}

// succeedExecution marks an execution as SUCCEEDED unless it already finished.
func (s *MemoryStorage) succeedExecution(ed *ExecutionData, lastEventID int64, output string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.finishExecutionLocked(ed, &terminalOutcome{
		status: ExecutionStatusSucceeded,
		apply: func(exec *Execution) {
			exec.Output = output
			exec.OutputDetails = &CloudWatchEventsExecutionDataDetails{Included: true}
		},
		event: HistoryEvent{
			Type: HistoryEventTypeExecutionSucceeded,
			ExecutionSucceededEventDetails: &ExecutionSucceededEventDetails{
				Output: output, OutputDetails: &CloudWatchEventsExecutionDataDetails{Included: true},
			},
		},
		previousEventID: lastEventID,
	})
}

// failExecution marks an execution as FAILED unless it already finished.
func (s *MemoryStorage) failExecution(ed *ExecutionData, lastEventID int64, errorCode, cause string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.finishExecutionLocked(ed, &terminalOutcome{
		status: ExecutionStatusFailed,
		apply: func(exec *Execution) {
			exec.Error = errorCode
			exec.Cause = cause
		},
		event: HistoryEvent{
			Type:                        HistoryEventTypeExecutionFailed,
			ExecutionFailedEventDetails: &ExecutionFailedEventDetails{Error: errorCode, Cause: cause},
		},
		previousEventID: lastEventID,
	})
}

// timeOutExecution marks an execution that exceeded the TimeoutSeconds of its
// definition as TIMED_OUT unless it already finished. Only the history names
// the error: DescribeExecution has error and cause for failed executions.
func (s *MemoryStorage) timeOutExecution(ed *ExecutionData, lastEventID int64, timeoutSeconds int) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.finishExecutionLocked(ed, &terminalOutcome{
		status: ExecutionStatusTimedOut,
		apply:  func(*Execution) {},
		event: HistoryEvent{
			Type: HistoryEventTypeExecutionTimedOut,
			ExecutionTimedOutEventDetails: &ExecutionTimedOutEventDetails{
				Error: errorStatesTimeout,
				Cause: fmt.Sprintf("State machine execution exceeded its TimeoutSeconds (%d)", timeoutSeconds),
			},
		},
		previousEventID: lastEventID,
	})
}

// createExecution creates a new execution object.
func (s *MemoryStorage) createExecution(arn, smArn, name, input, traceHeader string, now time.Time) *Execution {
	return &Execution{
		ExecutionArn:    arn,
		StateMachineArn: smArn,
		Name:            name,
		Status:          ExecutionStatusRunning,
		StartDate:       now,
		Input:           input,
		InputDetails:    &CloudWatchEventsExecutionDataDetails{Included: true},
		TraceHeader:     traceHeader,
	}
}

// copyExecution returns a shallow copy of an execution so callers never hold
// a pointer that the background execution goroutine keeps mutating. Writers
// only assign whole field values, so a shallow copy is race-free.
func copyExecution(e *Execution) *Execution {
	c := *e

	return &c
}

// StopExecution stops an execution.
func (s *MemoryStorage) StopExecution(_ context.Context, executionArn, errorCode, cause string) (*Execution, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	ed, exists := s.Executions[executionArn]
	if !exists {
		return nil, &ServiceError{Code: errExecutionDoesNotExist, Message: msgExecutionDoesNotExist}
	}

	if ed.Execution.Status != ExecutionStatusRunning {
		// Already stopped.
		return copyExecution(ed.Execution), nil
	}

	aborted := s.finishExecutionLocked(ed, &terminalOutcome{
		status: ExecutionStatusAborted,
		apply: func(exec *Execution) {
			exec.Error = errorCode
			exec.Cause = cause
		},
		event: HistoryEvent{
			Type:                         HistoryEventTypeExecutionAborted,
			ExecutionAbortedEventDetails: &ExecutionAbortedEventDetails{Error: errorCode, Cause: cause},
		},
		previousEventID: int64(len(ed.History)),
	})

	if aborted && ed.cancel != nil {
		ed.cancel()
	}

	return copyExecution(ed.Execution), nil
}

// DescribeExecution describes an execution.
func (s *MemoryStorage) DescribeExecution(_ context.Context, executionArn string) (*Execution, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	ed, exists := s.Executions[executionArn]
	if !exists {
		return nil, &ServiceError{Code: errExecutionDoesNotExist, Message: msgExecutionDoesNotExist}
	}

	return copyExecution(ed.Execution), nil
}

// ListExecutions lists executions for a state machine, most recently started
// first.
func (s *MemoryStorage) ListExecutions(_ context.Context, stateMachineArn, statusFilter string, maxResults int32, nextToken string) ([]*Execution, string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if _, exists := s.StateMachines[stateMachineArn]; !exists {
		return nil, "", &ServiceError{Code: errStateMachineDoesNotExist, Message: msgStateMachineDoesNotExist}
	}

	var executions []*Execution

	for _, ed := range s.Executions {
		if ed.Execution.StateMachineArn != stateMachineArn {
			continue
		}

		if statusFilter != "" && string(ed.Execution.Status) != statusFilter {
			continue
		}

		executions = append(executions, copyExecution(ed.Execution))
	}

	return listing[*Execution]{
		scope:      []string{"ListExecutions", stateMachineArn, statusFilter},
		descending: true,
		position: func(e *Execution) position {
			return position{number: e.StartDate.UnixNano(), id: e.ExecutionArn}
		},
	}.page(executions, maxResults, nextToken)
}

// DescribeMapRun describes a Map Run (see maprun.go).
func (s *MemoryStorage) DescribeMapRun(_ context.Context, mapRunArn string) (*MapRun, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	mr, exists := s.MapRuns[mapRunArn]
	if !exists {
		return nil, &ServiceError{Code: errResourceNotFound, Message: "Map Run does not exist"}
	}

	return copyMapRun(mr), nil
}

// ListMapRuns lists the Map Runs started by a given execution, oldest first.
func (s *MemoryStorage) ListMapRuns(_ context.Context, executionArn string, maxResults int32, nextToken string) ([]*MapRun, string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if _, exists := s.Executions[executionArn]; !exists {
		return nil, "", &ServiceError{Code: errExecutionDoesNotExist, Message: msgExecutionDoesNotExist}
	}

	var mapRuns []*MapRun

	for _, mr := range s.MapRuns {
		if mr.ExecutionArn != executionArn {
			continue
		}

		mapRuns = append(mapRuns, copyMapRun(mr))
	}

	return listing[*MapRun]{
		scope: []string{"ListMapRuns", executionArn},
		position: func(mr *MapRun) position {
			return position{number: mr.StartDate.UnixNano(), id: mr.MapRunArn}
		},
	}.page(mapRuns, maxResults, nextToken)
}

// GetExecutionHistory gets the history of an execution in event ID order.
func (s *MemoryStorage) GetExecutionHistory(_ context.Context, executionArn string, maxResults int32, nextToken string, reverseOrder bool) ([]*HistoryEvent, string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	ed, exists := s.Executions[executionArn]
	if !exists {
		return nil, "", &ServiceError{Code: errExecutionDoesNotExist, Message: msgExecutionDoesNotExist}
	}

	return listing[*HistoryEvent]{
		scope:      []string{"GetExecutionHistory", executionArn, strconv.FormatBool(reverseOrder)},
		descending: reverseOrder,
		position: func(e *HistoryEvent) position {
			return position{number: e.ID}
		},
	}.page(slices.Clone(ed.History), maxResults, nextToken)
}

// TagResource adds tags to a resource.
func (s *MemoryStorage) TagResource(_ context.Context, resourceArn string, tags []Tag) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.checkTaggableLocked(resourceArn); err != nil {
		return err
	}

	// A copy, so that a list handed out earlier does not change.
	newTags := slices.Clone(s.Tags[resourceArn])

	for _, tag := range tags {
		if i := slices.IndexFunc(newTags, func(t Tag) bool { return t.Key == tag.Key }); i >= 0 {
			newTags[i] = tag
		} else {
			newTags = append(newTags, tag)
		}
	}

	s.Tags[resourceArn] = newTags

	s.saveLocked()

	return nil
}

// checkTaggableLocked returns ResourceNotFound unless resourceArn is a state
// machine or an activity. The caller holds s.mu.
func (s *MemoryStorage) checkTaggableLocked(resourceArn string) error {
	if _, ok := s.StateMachines[resourceArn]; ok {
		return nil
	}

	if _, ok := s.Activities[resourceArn]; ok {
		return nil
	}

	return &ServiceError{Code: errResourceNotFound, Message: "Resource does not exist"}
}

// UntagResource removes tags from a resource.
func (s *MemoryStorage) UntagResource(_ context.Context, resourceArn string, tagKeys []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.checkTaggableLocked(resourceArn); err != nil {
		return err
	}

	s.Tags[resourceArn] = slices.DeleteFunc(slices.Clone(s.Tags[resourceArn]), func(t Tag) bool {
		return slices.Contains(tagKeys, t.Key)
	})

	s.saveLocked()

	return nil
}

// ListTagsForResource lists tags for a resource.
func (s *MemoryStorage) ListTagsForResource(_ context.Context, resourceArn string) ([]Tag, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if err := s.checkTaggableLocked(resourceArn); err != nil {
		return nil, err
	}

	return append([]Tag{}, s.Tags[resourceArn]...), nil
}

// ListStateMachineVersions lists versions for a state machine.
// Versions are not modeled in kumo; this always returns an empty list.
func (s *MemoryStorage) ListStateMachineVersions(_ context.Context, _ string, _ int32, _ string) ([]map[string]string, string, error) {
	return []map[string]string{}, "", nil
}

// ListStateMachineAliases lists aliases for a state machine.
// Aliases are not modeled in kumo; this always returns an empty list.
func (s *MemoryStorage) ListStateMachineAliases(_ context.Context, _ string, _ int32, _ string) ([]map[string]string, string, error) {
	return []map[string]string{}, "", nil
}

// DispatchAction checks if the action is valid.
func (s *MemoryStorage) DispatchAction(_ string) bool {
	return true
}
