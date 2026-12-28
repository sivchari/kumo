package sqs

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Statuses of a message move task.
const (
	moveTaskRunning   = "RUNNING"
	moveTaskCompleted = "COMPLETED"
	moveTaskCancelled = "CANCELLED"
	moveTaskFailed    = "FAILED"
)

const (
	maxMessagesMovedPerSecond = 500
	// maxListedMoveTasks is how many tasks of a source queue are kept and can be
	// listed.
	maxListedMoveTasks = 10
	// moveTaskPace is how often a task with a rate moves that many messages.
	moveTaskPace = time.Second
)

const (
	messageSourceNotDeadLetterQueue = "Source queue must be configured as a Dead Letter Queue."
	messageMoveRateOutOfRange       = "You must enter a number that's between 1 and 500."
	messageSameSourceDestination    = "Source queue arn and destination queue arn cannot be the same."
	messageQueueTypesDiffer         = "The source queue and destination queue must be of the same queue type."
	messageTaskAlreadyRunning       = "There is already a task running. Only one active task is allowed for a source queue arn at a given time."
	messageOnlyActiveCancellable    = "Only active tasks can be cancelled."
	messageTaskNotFound             = "Task does not exist."
)

// MoveTask moves the messages of a dead letter queue back to the queues they
// came from, or to one destination. Tasks are not persisted: a restart forgets
// them, and the messages already moved stay where they are.
type MoveTask struct {
	Handle    string
	SourceARN string
	// DestinationARN is empty to move each message back to where it came from.
	DestinationARN string
	// Rate is the most messages moved in a second, nil to move all at once.
	Rate          *int
	Status        string
	FailureReason string
	StartedAt     time.Time
	ToMove        int
	Moved         int

	// stop ends the goroutine pacing the task.
	stop context.CancelFunc
}

// ListDeadLetterSourceQueues returns the URLs of the queues whose dead letter
// queue is the one at queueURL.
func (s *MemoryStorage) ListDeadLetterSourceQueues(_ context.Context, queueURL string) ([]string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	_, qd, err := s.resolveQueueData(queueURL)
	if err != nil {
		return nil, err
	}

	urls := s.deadLetterSources(qd.Queue.ARN)
	// Ordered by name, which paging resumes from.
	slices.SortFunc(urls, func(a, b string) int { return strings.Compare(path.Base(a), path.Base(b)) })

	return urls, nil
}

func (s *MemoryStorage) deadLetterSources(arn string) []string {
	urls := []string{}

	for _, qd := range s.Queues {
		if qd.Queue.DeadLetterTargetArn == arn {
			urls = append(urls, qd.Queue.URL)
		}
	}

	return urls
}

func (s *MemoryStorage) queueByARN(arn string) *QueueData {
	for _, qd := range s.Queues {
		if qd.Queue.ARN == arn {
			return qd
		}
	}

	return nil
}

// StartMessageMoveTask starts moving the messages of a dead letter queue and
// returns the task's handle. Without a rate every message has moved when it
// returns.
func (s *MemoryStorage) StartMessageMoveTask(_ context.Context, sourceARN, destinationARN string, rate *int) (string, error) {
	if rate != nil && (*rate < 1 || *rate > maxMessagesMovedPerSecond) {
		return "", &QueueError{Code: errCodeInvalidParameterValue, Message: messageMoveRateOutOfRange}
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	source, err := s.moveSource(sourceARN, destinationARN)
	if err != nil {
		return "", err
	}

	task := &MoveTask{
		Handle:         newTaskHandle(sourceARN),
		SourceARN:      sourceARN,
		DestinationARN: destinationARN,
		Rate:           rate,
		Status:         moveTaskRunning,
		StartedAt:      time.Now(),
	}
	task.ToMove = s.countMovable(task, source, task.StartedAt)
	s.rememberTask(task)

	if rate == nil {
		s.moveMessages(task, task.ToMove)
		s.saveLocked()

		return task.Handle, nil
	}

	ctx, cancel := context.WithCancel(context.Background())
	task.stop = cancel

	s.movers.Go(func() { s.pace(ctx, task) })

	return task.Handle, nil
}

// moveSource returns the queue a new task would move from, or why SQS refuses
// to start it. Must be called under lock.
func (s *MemoryStorage) moveSource(sourceARN, destinationARN string) (*QueueData, error) {
	source := s.queueByARN(sourceARN)
	if source == nil {
		return nil, resourceNotFoundError("SourceArn")
	}

	// A message someone received and left is back once its timeout has passed.
	now := time.Now()
	source.expireMessages(now)
	s.requeueExpiredMessages(source, now)

	if len(s.deadLetterSources(sourceARN)) == 0 {
		return nil, &QueueError{Code: errCodeInvalidParameterValue, Message: messageSourceNotDeadLetterQueue}
	}

	if destinationARN != "" {
		destination := s.queueByARN(destinationARN)

		switch {
		case destination == nil:
			return nil, resourceNotFoundError("DestinationArn")
		case destination == source:
			return nil, &QueueError{Code: errCodeInvalidParameterValue, Message: messageSameSourceDestination}
		case destination.Queue.FifoQueue != source.Queue.FifoQueue:
			return nil, &QueueError{Code: errCodeInvalidParameterValue, Message: messageQueueTypesDiffer}
		}
	}

	running := func(task *MoveTask) bool { return task.SourceARN == sourceARN && task.Status == moveTaskRunning }
	if slices.ContainsFunc(s.moveTasks, running) {
		return nil, &QueueError{Code: errCodeInvalidParameterValue, Message: messageTaskAlreadyRunning}
	}

	return source, nil
}

func resourceNotFoundError(parameter string) *QueueError {
	return &QueueError{
		Code:    errCodeResourceNotFound,
		Message: fmt.Sprintf("The resource that you specified for the %s parameter doesn't exist.", parameter),
	}
}

// rememberTask adds the task and forgets the oldest ones of its source beyond
// those ListMessageMoveTasks can return. Must be called under lock.
func (s *MemoryStorage) rememberTask(task *MoveTask) {
	s.moveTasks = append(s.moveTasks, task)

	kept := 0

	for i := len(s.moveTasks) - 1; i >= 0; i-- {
		if s.moveTasks[i].SourceARN != task.SourceARN {
			continue
		}

		kept++

		if kept > maxListedMoveTasks {
			s.moveTasks = slices.Delete(s.moveTasks, i, i+1)
		}
	}
}

// moveDestination returns the queue msg moves to, or nil when it has none: a
// message sent straight to the dead letter queue came from nowhere. Must be
// called under lock.
func (s *MemoryStorage) moveDestination(task *MoveTask, source *QueueData, msg *Message) *QueueData {
	destination := s.queueByARN(task.DestinationARN)
	if task.DestinationARN == "" {
		destination = s.queueByARN(msg.Attributes[systemAttributeDeadLetterQueueSourceArn])
	}

	if destination == source {
		return nil
	}

	return destination
}

// movePicker returns a function telling where a message of the source moves to,
// or nil when it stays for now. It is to be asked about the messages in their
// order: in a FIFO group nothing passes a message that is in flight or delayed.
func (s *MemoryStorage) movePicker(task *MoveTask, source *QueueData, now time.Time) func(*Message) *QueueData {
	held := source.lockedMessageGroups()

	return func(msg *Message) *QueueData {
		if _, ok := held[msg.MessageGroupID]; ok {
			return nil
		}

		if msg.VisibleAt.After(now) {
			// held is nil on a standard queue, which has no order to keep.
			if held != nil {
				held[msg.MessageGroupID] = struct{}{}
			}

			return nil
		}

		return s.moveDestination(task, source, msg)
	}
}

func (s *MemoryStorage) countMovable(task *MoveTask, source *QueueData, now time.Time) int {
	pick := s.movePicker(task, source, now)
	count := 0

	for _, msg := range source.Messages {
		if pick(msg) != nil {
			count++
		}
	}

	return count
}

// dropMoveTasks ends what the deletion of the queue at arn leaves without a
// queue: its own tasks are forgotten, and a task moving into it fails. A queue
// created later under the same name inherits neither. Must be called under
// lock.
func (s *MemoryStorage) dropMoveTasks(arn string) {
	s.moveTasks = slices.DeleteFunc(s.moveTasks, func(task *MoveTask) bool {
		own := task.SourceARN == arn

		if task.Status == moveTaskRunning && (own || task.DestinationARN == arn) {
			task.Status = moveTaskFailed
			task.FailureReason = queryErrorCodes[errCodeQueueDoesNotExist]
			task.stop()
		}

		return own
	})
}

// moveMessages moves up to limit of the task's remaining messages, oldest
// first, and ends the task when none is left to move. In-flight messages stay.
// Must be called under lock.
func (s *MemoryStorage) moveMessages(task *MoveTask, limit int) {
	// A running task has its source: deleting the queue ends the task.
	source := s.queueByARN(task.SourceARN)
	now := time.Now()
	source.expireMessages(now)
	s.requeueExpiredMessages(source, now)

	limit = min(limit, task.ToMove-task.Moved)
	pick := s.movePicker(task, source, now)
	moved := 0

	source.Messages = slices.DeleteFunc(source.Messages, func(msg *Message) bool {
		if moved >= limit {
			return false
		}

		destination := pick(msg)
		if destination == nil {
			return false
		}

		destination.acceptRedriven(msg, now)

		moved++

		return true
	})

	task.Moved += moved

	// Fewer than asked for means nothing else can move now.
	if moved < limit || task.Moved >= task.ToMove {
		task.Status = moveTaskCompleted
	}
}

// acceptRedriven adds a message moved back from a dead letter queue, which SQS
// counts as a new one: its ID, age and receive count start over. Must be called
// under lock.
func (qd *QueueData) acceptRedriven(msg *Message, now time.Time) {
	var sequenceNumber string

	if qd.Queue.FifoQueue {
		qd.SequenceCounter++
		sequenceNumber = strconv.FormatUint(qd.SequenceCounter, 10)
	}

	redriven := buildMessage(msg.Body, now, 0, msg.MessageAttributes, msg.MessageGroupID, msg.MessageDeduplicationID, sequenceNumber)
	applySystemAttributes(redriven, msg.MessageSystemAttributes)
	qd.enqueueLocked(redriven)
	qd.broadcastLocked()
}

// pace moves the task's rate of messages every moveTaskPace until it is done or
// cancelled.
func (s *MemoryStorage) pace(ctx context.Context, task *MoveTask) {
	ticker := time.NewTicker(moveTaskPace)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}

		if s.paceStep(task) {
			return
		}
	}
}

// paceStep moves one batch of the task and reports whether the task is over.
func (s *MemoryStorage) paceStep(task *MoveTask) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	// A cancel may have come in while the step waited for the lock.
	if task.Status == moveTaskRunning {
		s.moveMessages(task, *task.Rate)
		s.saveLocked()
	}

	if task.Status == moveTaskRunning {
		return false
	}

	task.stop()

	return true
}

// ListMessageMoveTasks returns up to limit tasks of the source queue, the most
// recent first.
func (s *MemoryStorage) ListMessageMoveTasks(_ context.Context, sourceARN string, limit int) ([]MoveTask, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if s.queueByARN(sourceARN) == nil {
		return nil, resourceNotFoundError("SourceArn")
	}

	tasks := []MoveTask{}

	for _, task := range slices.Backward(s.moveTasks) {
		if task.SourceARN == sourceARN && len(tasks) < limit {
			tasks = append(tasks, *task)
		}
	}

	return tasks, nil
}

// CancelMessageMoveTask stops a running task and returns how many messages it
// had moved.
func (s *MemoryStorage) CancelMessageMoveTask(_ context.Context, handle string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	i := slices.IndexFunc(s.moveTasks, func(task *MoveTask) bool { return task.Handle == handle })
	if i < 0 {
		return 0, &QueueError{Code: errCodeResourceNotFound, Message: messageTaskNotFound}
	}

	task := s.moveTasks[i]
	if task.Status != moveTaskRunning {
		return 0, &QueueError{Code: errCodeInvalidParameterValue, Message: messageOnlyActiveCancellable}
	}

	task.Status = moveTaskCancelled
	task.stop()

	return task.Moved, nil
}

// stopMoveTasks ends the running tasks and waits for their goroutines.
func (s *MemoryStorage) stopMoveTasks() {
	s.mu.Lock()

	for _, task := range s.moveTasks {
		if task.Status == moveTaskRunning {
			task.Status = moveTaskCancelled
			task.stop()
		}
	}

	s.mu.Unlock()

	s.movers.Wait()
}

// newTaskHandle returns a handle in the form SQS gives one: a base64 document
// naming the task and its source queue.
func newTaskHandle(sourceARN string) string {
	// A map of strings always marshals.
	document, _ := json.Marshal(map[string]string{"taskId": uuid.NewString(), "sourceArn": sourceARN})

	return base64.StdEncoding.EncodeToString(document)
}
