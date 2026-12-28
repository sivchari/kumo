package sfn

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// maxHistoryEvents is the quota of events in one execution's history; an
// execution that reaches it fails.
const maxHistoryEvents = 25000

// History event types of states, Parallel branches and Map iterations. The
// types of a state's own events and of a task's are built from their parts.
const (
	eventParallelStateStarted   HistoryEventType = "ParallelStateStarted"
	eventParallelStateSucceeded HistoryEventType = "ParallelStateSucceeded"
	eventParallelStateFailed    HistoryEventType = "ParallelStateFailed"
	eventMapStateStarted        HistoryEventType = "MapStateStarted"
	eventMapStateSucceeded      HistoryEventType = "MapStateSucceeded"
	eventMapStateFailed         HistoryEventType = "MapStateFailed"
	eventMapIterationStarted    HistoryEventType = "MapIterationStarted"
	eventMapIterationSucceeded  HistoryEventType = "MapIterationSucceeded"
	eventMapIterationFailed     HistoryEventType = "MapIterationFailed"
	eventMapRunStarted          HistoryEventType = "MapRunStarted"
	eventMapRunSucceeded        HistoryEventType = "MapRunSucceeded"
	eventMapRunFailed           HistoryEventType = "MapRunFailed"
)

const (
	suffixStateEntered = "StateEntered"
	suffixStateExited  = "StateExited"
)

// EventDetails holds the details of the event of a state, branch, iteration or
// task; the event's type decides which fields are set.
type EventDetails struct {
	Name               string              `json:"name,omitempty"`
	Resource           string              `json:"resource,omitempty"`
	ResourceType       string              `json:"resourceType,omitempty"`
	Region             string              `json:"region,omitempty"`
	Parameters         string              `json:"parameters,omitempty"`
	TimeoutInSeconds   int64               `json:"timeoutInSeconds,omitempty"`
	HeartbeatInSeconds int64               `json:"heartbeatInSeconds,omitempty"`
	WorkerName         string              `json:"workerName,omitempty"`
	Input              string              `json:"input,omitempty"`
	InputDetails       *HistoryDataDetails `json:"inputDetails,omitempty"`
	Output             string              `json:"output,omitempty"`
	OutputDetails      *HistoryDataDetails `json:"outputDetails,omitempty"`
	Error              string              `json:"error,omitempty"`
	Cause              string              `json:"cause,omitempty"`
	Length             *int                `json:"length,omitempty"`
	Index              *int                `json:"index,omitempty"`
	MapRunArn          string              `json:"mapRunArn,omitempty"`
}

// HistoryDataDetails tells whether the data of a history event was cut.
type HistoryDataDetails struct {
	Truncated bool `json:"truncated"`
}

// detailsField returns the response field holding the details of events of type
// t. The events that enter or exit a state share one field each.
func detailsField(t string) string {
	for _, suffix := range []string{suffixStateEntered, suffixStateExited} {
		if strings.HasSuffix(t, suffix) {
			t = suffix
		}
	}

	return strings.ToLower(t[:1]) + t[1:] + "EventDetails"
}

// MarshalJSON adds the details of a state's or task's event under the field its
// type names.
func (o *HistoryEventOutput) MarshalJSON() ([]byte, error) {
	type plain HistoryEventOutput

	encoded, err := json.Marshal((*plain)(o))
	if err != nil {
		return nil, fmt.Errorf("marshal history event: %w", err)
	}

	if o.Details == nil {
		return encoded, nil
	}

	details, err := json.Marshal(map[string]*EventDetails{detailsField(o.Type): o.Details})
	if err != nil {
		return nil, fmt.Errorf("marshal event details: %w", err)
	}

	// Both are objects with at least one member.
	encoded[len(encoded)-1] = ','

	return append(encoded, details[1:]...), nil
}

// historyTrail appends the events of one line of states to an execution's
// history, each naming the one before it. Branches and iterations fork their
// own. A nil trail records nothing.
type historyTrail struct {
	storage *MemoryStorage
	ed      *ExecutionData
	parent  *historyTrail
	// mapState is the Map state whose iterations fork from this trail.
	mapState string
	last     int64 // guarded by storage.mu
	// joined is the latest event of the forks that ended, guarded by storage.mu.
	joined int64
}

type historyTrailKey struct{}

// withHistoryTrail returns a context whose states record into trail.
func withHistoryTrail(ctx context.Context, trail *historyTrail) context.Context {
	return context.WithValue(ctx, historyTrailKey{}, trail)
}

func historyTrailFrom(ctx context.Context) *historyTrail {
	trail, _ := ctx.Value(historyTrailKey{}).(*historyTrail)

	return trail
}

// add records an event, unless the execution has ended. The last event the
// quota leaves room for is the failure of the execution.
func (t *historyTrail) add(eventType HistoryEventType, details *EventDetails) {
	if t == nil {
		return
	}

	t.storage.mu.Lock()
	defer t.storage.mu.Unlock()

	if t.ed.Execution.Status != ExecutionStatusRunning {
		return
	}

	id := int64(len(t.ed.History)) + firstHistoryEventID
	if id >= maxHistoryEvents {
		t.storage.failFullHistoryLocked(t.ed)

		return
	}

	t.ed.History = append(t.ed.History, &HistoryEvent{
		Timestamp: time.Now(), Type: eventType, ID: id, PreviousEventID: t.last, Details: details,
	})
	t.last = id
}

// failFullHistoryLocked fails an execution whose history is full and stops it.
// The caller holds s.mu.
func (s *MemoryStorage) failFullHistoryLocked(ed *ExecutionData) {
	cause := fmt.Sprintf("The execution reached the maximum number of history events (%d)", maxHistoryEvents)

	s.finishExecutionLocked(ed, &terminalOutcome{
		status: ExecutionStatusFailed,
		apply: func(exec *Execution) {
			exec.Error, exec.Cause = errorStatesRuntime, cause
		},
		event: HistoryEvent{
			Type:                        HistoryEventTypeExecutionFailed,
			ExecutionFailedEventDetails: &ExecutionFailedEventDetails{Error: errorStatesRuntime, Cause: cause},
		},
		previousEventID: int64(len(ed.History)),
	})

	if ed.cancel != nil {
		ed.cancel()
	}
}

// lastID returns the event the next one of this line follows.
func (t *historyTrail) lastID() int64 {
	t.storage.mu.RLock()
	defer t.storage.mu.RUnlock()

	return t.last
}

// fork returns a trail for a branch or iteration that starts here.
func (t *historyTrail) fork() *historyTrail {
	if t == nil {
		return nil
	}

	t.storage.mu.RLock()
	defer t.storage.mu.RUnlock()

	return &historyTrail{storage: t.storage, ed: t.ed, parent: t, mapState: t.mapState, last: t.last}
}

// close ends a fork, so that its parent can continue from its latest event.
func (t *historyTrail) close() {
	if t == nil || t.parent == nil {
		return
	}

	t.storage.mu.Lock()
	defer t.storage.mu.Unlock()

	t.parent.joined = max(t.parent.joined, t.last, t.joined)
}

// rejoin continues the line from the latest event of its ended forks.
func (t *historyTrail) rejoin() {
	if t == nil {
		return
	}

	t.storage.mu.Lock()
	defer t.storage.mu.Unlock()

	t.last = max(t.last, t.joined)
}

func (t *historyTrail) stateEntered(stateType, name, input string) {
	t.add(HistoryEventType(stateType+suffixStateEntered), &EventDetails{
		Name: name, Input: input, InputDetails: &HistoryDataDetails{},
	})
}

func (t *historyTrail) stateExited(stateType, name, output string) {
	t.add(HistoryEventType(stateType+suffixStateExited), &EventDetails{
		Name: name, Output: output, OutputDetails: &HistoryDataDetails{},
	})
}

// startIteration forks the trail of one iteration of a Map state.
func (t *historyTrail) startIteration(index int) *historyTrail {
	iteration := t.fork()
	if iteration != nil {
		iteration.add(eventMapIterationStarted, &EventDetails{Name: iteration.mapState, Index: &index})
	}

	return iteration
}

// endIteration records how an iteration ended. An iteration canceled with its
// Map state has no outcome.
func (t *historyTrail) endIteration(index int, failed, canceled bool) {
	if t == nil {
		return
	}

	switch {
	case !failed:
		t.add(eventMapIterationSucceeded, &EventDetails{Name: t.mapState, Index: &index})
	case !canceled:
		t.add(eventMapIterationFailed, &EventDetails{Name: t.mapState, Index: &index})
	}

	t.close()
}

// mapStateEvents records the start of a Map state's processing. It returns the
// context its units run in and a function that records how they ended. The
// iterations of a Distributed Map are child executions on AWS, so they leave no
// events here.
func mapStateEvents(ctx context.Context, name, mapRunArn string, distributed bool, items int) (context.Context, func(error)) {
	trail := historyTrailFrom(ctx)
	trail.add(eventMapStateStarted, &EventDetails{Length: &items})

	if mapRunArn != "" {
		trail.add(eventMapRunStarted, &EventDetails{MapRunArn: mapRunArn})
	}

	var iterations *historyTrail
	if !distributed {
		iterations = trail.fork()
	}

	if iterations != nil {
		iterations.mapState = name
	}

	finish := func(err error) {
		iterations.close()
		trail.rejoin()

		switch {
		case err == nil:
			if mapRunArn != "" {
				trail.add(eventMapRunSucceeded, nil)
			}

			trail.add(eventMapStateSucceeded, nil)
		case ctx.Err() == nil:
			if mapRunArn != "" {
				trail.add(eventMapRunFailed, &EventDetails{Error: executionErrorCode(err), Cause: executionErrorCause(err)})
			}

			trail.add(eventMapStateFailed, nil)
		}
	}

	return withHistoryTrail(ctx, iterations), finish
}

// The families of task events.
const (
	taskFamilyService  = "Task"
	taskFamilyLambda   = "LambdaFunction"
	taskFamilyActivity = "Activity"
)

// servicePrefix starts the Resource of a service integration.
const servicePrefix = "arn:aws:states:::"

// taskEvents records the events of one attempt of a Task state. A nil
// taskEvents records nothing.
type taskEvents struct {
	trail        *historyTrail
	family       string
	resource     string
	resourceType string
	timeout      int64
	heartbeat    int64
	// recorded is set once the task was scheduled; only then does it have an
	// outcome.
	recorded bool
}

type taskEventsKey struct{}

func taskEventsFrom(ctx context.Context) *taskEvents {
	events, _ := ctx.Value(taskEventsKey{}).(*taskEvents)

	return events
}

// withTaskEvents returns a context recording one attempt of the Task state, and
// the recorder.
func withTaskEvents(ctx context.Context, state *stateDefinition, input string) (context.Context, *taskEvents) {
	trail := historyTrailFrom(ctx)
	if trail == nil {
		return ctx, nil
	}

	events := &taskEvents{trail: trail, family: taskFamilyActivity, resource: state.Resource}

	switch {
	case isActivityResource(state.Resource):
	case strings.HasPrefix(state.Resource, servicePrefix):
		events.family = taskFamilyService
		events.resourceType, events.resource, _ = strings.Cut(strings.TrimPrefix(state.Resource, servicePrefix), ":")
	default:
		events.family = taskFamilyLambda
	}

	// A path that does not resolve fails the state where it is used.
	if timeout, err := taskTimeout(state, input); err == nil {
		events.timeout = int64(timeout / time.Second)
	}

	if heartbeat, err := heartbeatInterval(state, input); err == nil {
		events.heartbeat = int64(heartbeat / time.Second)
	}

	return context.WithValue(ctx, taskEventsKey{}, events), events
}

func (t *taskEvents) add(outcome string, details *EventDetails) {
	if t.family == taskFamilyService {
		if details == nil {
			details = &EventDetails{}
		}

		details.ResourceType, details.Resource = t.resourceType, t.resource
	}

	t.trail.add(HistoryEventType(t.family+outcome), details)
}

// scheduled records that the task was given data: the parameters of a service
// integration, or the input of a function or an activity.
func (t *taskEvents) scheduled(data string) {
	if t == nil {
		return
	}

	details := &EventDetails{TimeoutInSeconds: t.timeout, HeartbeatInSeconds: t.heartbeat}

	switch t.family {
	case taskFamilyService:
		details.Region, details.Parameters = t.trail.storage.region, data
	case taskFamilyLambda:
		details.Resource, details.Input, details.InputDetails = t.resource, data, &HistoryDataDetails{}
		details.HeartbeatInSeconds = 0
	default:
		details.Resource, details.Input, details.InputDetails = t.resource, data, &HistoryDataDetails{}
	}

	t.recorded = true
	t.add("Scheduled", details)
}

// scheduledWith records a task about to be called with the resolved params, or
// with input when a function has none.
func (t *taskEvents) scheduledWith(params map[string]any, input string) {
	if t == nil {
		return
	}

	data := input

	if t.family == taskFamilyService || len(params) > 0 {
		encoded, err := json.Marshal(params)
		if err != nil {
			return
		}

		data = string(encoded)
	}

	t.scheduled(data)
	t.add("Started", nil)
}

// startedBy records that a worker took an activity task.
func (t *taskEvents) startedBy(workerName string) {
	if t == nil {
		return
	}

	t.add("Started", &EventDetails{WorkerName: workerName})
}

// submitted records that a service accepted a task that is then waited for.
func (t *taskEvents) submitted() {
	if t == nil {
		return
	}

	t.add("Submitted", nil)
}

// finished records the outcome of a scheduled task.
func (t *taskEvents) finished(output string, err error) {
	if t == nil || !t.recorded {
		return
	}

	var timeout *taskTimeoutError

	switch {
	case err == nil:
		t.add("Succeeded", &EventDetails{Output: output, OutputDetails: &HistoryDataDetails{}})
	case errors.As(err, &timeout):
		t.add("TimedOut", &EventDetails{Error: timeout.errorName(), Cause: timeout.Error()})
	default:
		t.add("Failed", &EventDetails{Error: executionErrorCode(err), Cause: executionErrorCause(err)})
	}
}
