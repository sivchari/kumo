package budgets

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"

	"github.com/google/uuid"

	"github.com/sivchari/kumo/internal/storage"
)

// Storage defines the AWS Budgets storage interface. Methods return copies, so
// callers can use the results without holding any lock, and report failures as
// *Error carrying the AWS error code.
type Storage interface {
	CreateBudget(b *Budget, nws []NotificationWithSubscribers, tags []ResourceTag) *Error
	GetBudget(name string) (*Budget, *Error)
	ListBudgets(metrics []string) []Budget
	UpdateBudget(b *Budget) *Error
	DeleteBudget(name string) *Error

	CreateNotification(budgetName string, n *Notification, subs []Subscriber) *Error
	UpdateNotification(budgetName string, oldN, newN *Notification) *Error
	DeleteNotification(budgetName string, n *Notification) *Error
	ListNotifications(budgetName string) ([]Notification, *Error)
	ListAccountNotifications(metrics []string) []BudgetNotificationsForAccount

	CreateSubscriber(budgetName string, n *Notification, s *Subscriber) *Error
	UpdateSubscriber(budgetName string, n *Notification, oldS, newS *Subscriber) *Error
	DeleteSubscriber(budgetName string, n *Notification, s *Subscriber) *Error
	ListSubscribers(budgetName string, n *Notification) ([]Subscriber, *Error)

	CreateAction(a *Action, tags []ResourceTag) (*Action, *Error)
	GetAction(budgetName, actionID string) (*Action, *Error)
	UpdateAction(budgetName, actionID string, patch *Action) (oldA, newA *Action, err *Error)
	DeleteAction(budgetName, actionID string) (*Action, *Error)
	BeginExecution(budgetName, actionID, executionType string) (*Execution, *Error)
	RecordPending(e *Execution, changes []Change) error
	FinishExecution(e *Execution, changes []Change, effectErr error)
	ListBudgetActions(budgetName string) ([]Action, *Error)
	ListAccountActions(metrics []string) []Action
	ListActionHistories(budgetName, actionID string) ([]ActionHistory, *Error)

	TagResource(budgetName, actionID string, tags []ResourceTag) *Error
	UntagResource(budgetName, actionID string, keys []string) *Error
	ListTags(budgetName, actionID string) ([]ResourceTag, *Error)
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

// ActionRecord is a budget action with its history and tags. Applied holds the
// changes its executions made that have not been reversed, and Pending those a
// running execution is about to make.
type ActionRecord struct {
	Action  *Action         `json:"action"`
	History []ActionHistory `json:"history"`
	Tags    []ResourceTag   `json:"tags"`
	Applied []Change        `json:"applied,omitempty"`
	Pending []Change        `json:"pending,omitempty"`
}

// BudgetRecord is a budget with the resources that belong to it.
type BudgetRecord struct {
	Budget        *Budget                       `json:"budget"`
	Notifications []NotificationWithSubscribers `json:"notifications"`
	Actions       []*ActionRecord               `json:"actions"`
	Tags          []ResourceTag                 `json:"tags"`
}

// MemoryStorage implements Storage with in-memory data.
type MemoryStorage struct {
	mu      sync.RWMutex             `json:"-"`
	Budgets map[string]*BudgetRecord `json:"budgets"`
	dataDir string
}

// NewMemoryStorage creates a new MemoryStorage.
func NewMemoryStorage(opts ...Option) *MemoryStorage {
	s := &MemoryStorage{Budgets: make(map[string]*BudgetRecord)}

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

	if m.Budgets == nil {
		m.Budgets = make(map[string]*BudgetRecord)
	}

	m.failInterruptedLocked()

	return nil
}

// failInterruptedLocked ends the executions that a restart cut off, which
// would otherwise stay locked forever. How far they got is unknown, so all they
// were about to change counts as changed. Reversing skips a target that is
// still in its former state, but it cannot tell who changed one that is not: it
// may undo what another action or user did there.
func (m *MemoryStorage) failInterruptedLocked() {
	for _, rec := range m.Budgets {
		for _, ar := range rec.Actions {
			failed, ok := interruptedStatuses[ar.Action.Status]
			if !ok {
				continue
			}

			recordChanges(ar, effectApply, ar.Pending)
			ar.Pending = nil
			ar.Action.Status = failed
			ar.History = append(ar.History, historyEntry(ar.Action, eventSystem, failed, "Budget action execution was interrupted"))
		}
	}
}

// saveLocked schedules a snapshot while the caller holds the lock.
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

// clone returns a deep copy of v. The budgets types are plain JSON-encodable
// data, so a failure here is a programming error.
func clone[T any](v T) T {
	var out T

	data, err := json.Marshal(v)
	if err == nil {
		err = json.Unmarshal(data, &out)
	}

	if err != nil {
		panic(fmt.Sprintf("budgets: clone %T: %v", v, err))
	}

	return out
}

func notFoundBudget(name string) *Error {
	return newError(errNotFound, "Budget %s not found", name)
}

func notFoundAction(budgetName, actionID string) *Error {
	return newError(errNotFound, "Action %s of budget %s not found", actionID, budgetName)
}

func notFoundNotification(budgetName string) *Error {
	return newError(errNotFound, "Notification not found for budget %s", budgetName)
}

func notFoundSubscriber(budgetName string) *Error {
	return newError(errNotFound, "Subscriber not found for budget %s", budgetName)
}

func subscriberLimitExceeded() *Error {
	return newError(errCreationLimitExceeded, "A notification can have one SNS subscriber and up to %d email subscribers", maxEmailSubscribers)
}

func inProgressLocked(status string) *Error {
	return newError(errResourceLocked, "The action is in status %s and cannot be modified", status)
}

// budgetLocked returns the record of a budget; the caller holds the lock.
func (m *MemoryStorage) budgetLocked(name string) (*BudgetRecord, *Error) {
	rec, ok := m.Budgets[name]
	if !ok {
		return nil, notFoundBudget(name)
	}

	return rec, nil
}

// actionLocked returns an action record; the caller holds the lock.
func (m *MemoryStorage) actionLocked(budgetName, actionID string) (*BudgetRecord, *ActionRecord, *Error) {
	rec, err := m.budgetLocked(budgetName)
	if err != nil {
		return nil, nil, err
	}

	for _, ar := range rec.Actions {
		if ar.Action.ActionID == actionID {
			return rec, ar, nil
		}
	}

	return nil, nil, notFoundAction(budgetName, actionID)
}

// matchesMetrics reports whether the budget uses one of metrics; an empty
// filter matches every budget.
func matchesMetrics(b *Budget, metrics []string) bool {
	if len(metrics) == 0 {
		return true
	}

	return slices.ContainsFunc(b.Metrics, func(metric string) bool { return slices.Contains(metrics, metric) })
}

// sortedBudgetsLocked returns the budget records using one of metrics ordered
// by name.
func (m *MemoryStorage) sortedBudgetsLocked(metrics []string) []*BudgetRecord {
	records := make([]*BudgetRecord, 0, len(m.Budgets))

	for _, rec := range m.Budgets {
		if matchesMetrics(rec.Budget, metrics) {
			records = append(records, rec)
		}
	}

	slices.SortFunc(records, func(a, b *BudgetRecord) int {
		return strings.Compare(a.Budget.BudgetName, b.Budget.BudgetName)
	})

	return records
}

// CreateBudget creates a budget with its notifications and tags.
func (m *MemoryStorage) CreateBudget(b *Budget, nws []NotificationWithSubscribers, tags []ResourceTag) *Error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if _, exists := m.Budgets[b.BudgetName]; exists {
		return newError(errDuplicateRecord, "Budget %s already exists", b.BudgetName)
	}

	if len(m.Budgets) >= maxBudgetsPerAccount {
		return newError(errCreationLimitExceeded, "An account can have at most %d budgets", maxBudgetsPerAccount)
	}

	rec := &BudgetRecord{
		Budget:        clone(b),
		Notifications: make([]NotificationWithSubscribers, 0, len(nws)),
		Actions:       []*ActionRecord{},
		Tags:          sortedTags(tags),
	}

	for i := range nws {
		n := normalizeNotification(nws[i].Notification)
		rec.Notifications = append(rec.Notifications, NotificationWithSubscribers{
			Notification: &n,
			Subscribers:  slices.Clone(nws[i].Subscribers),
		})
	}

	m.Budgets[b.BudgetName] = rec

	m.saveLocked()

	return nil
}

// GetBudget returns a budget by name.
func (m *MemoryStorage) GetBudget(name string) (*Budget, *Error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	rec, err := m.budgetLocked(name)
	if err != nil {
		return nil, err
	}

	return clone(rec.Budget), nil
}

// ListBudgets returns the budgets using one of metrics (all when empty),
// ordered by name.
func (m *MemoryStorage) ListBudgets(metrics []string) []Budget {
	m.mu.RLock()
	defer m.mu.RUnlock()

	records := m.sortedBudgetsLocked(metrics)
	budgets := make([]Budget, 0, len(records))

	for _, rec := range records {
		budgets = append(budgets, *clone(rec.Budget))
	}

	return budgets
}

// UpdateBudget replaces a budget, keeping its notifications, actions and tags.
// The new budget must still be able to carry each of those actions.
func (m *MemoryStorage) UpdateBudget(b *Budget) *Error {
	m.mu.Lock()
	defer m.mu.Unlock()

	rec, err := m.budgetLocked(b.BudgetName)
	if err != nil {
		return err
	}

	for _, ar := range rec.Actions {
		if verr := validateActionBudget(b, ar.Action.ActionType); verr != nil {
			return verr
		}
	}

	rec.Budget = clone(b)

	m.saveLocked()

	return nil
}

// DeleteBudget deletes a budget and everything that belongs to it.
func (m *MemoryStorage) DeleteBudget(name string) *Error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if _, err := m.budgetLocked(name); err != nil {
		return err
	}

	delete(m.Budgets, name)

	m.saveLocked()

	return nil
}

// findNotification returns the index of n in rec, or -1.
func findNotification(rec *BudgetRecord, n *Notification) int {
	return slices.IndexFunc(rec.Notifications, func(nws NotificationWithSubscribers) bool {
		return sameNotification(nws.Notification, n)
	})
}

// CreateNotification adds a notification with its subscribers to a budget.
func (m *MemoryStorage) CreateNotification(budgetName string, n *Notification, subs []Subscriber) *Error {
	m.mu.Lock()
	defer m.mu.Unlock()

	rec, err := m.budgetLocked(budgetName)
	if err != nil {
		return err
	}

	if findNotification(rec, n) >= 0 {
		return newError(errDuplicateRecord, "The notification already exists")
	}

	if len(rec.Notifications) >= maxNotifications {
		return newError(errCreationLimitExceeded, "A budget can have at most %d notifications", maxNotifications)
	}

	normalized := normalizeNotification(n)
	rec.Notifications = append(rec.Notifications, NotificationWithSubscribers{
		Notification: &normalized,
		Subscribers:  slices.Clone(subs),
	})

	m.saveLocked()

	return nil
}

// UpdateNotification replaces oldN with newN, keeping its subscribers.
func (m *MemoryStorage) UpdateNotification(budgetName string, oldN, newN *Notification) *Error {
	m.mu.Lock()
	defer m.mu.Unlock()

	rec, err := m.budgetLocked(budgetName)
	if err != nil {
		return err
	}

	idx := findNotification(rec, oldN)
	if idx < 0 {
		return notFoundNotification(budgetName)
	}

	if other := findNotification(rec, newN); other >= 0 && other != idx {
		return newError(errDuplicateRecord, "The notification already exists")
	}

	updated := normalizeNotification(newN)
	updated.NotificationState = rec.Notifications[idx].Notification.NotificationState
	rec.Notifications[idx].Notification = &updated

	m.saveLocked()

	return nil
}

// DeleteNotification deletes a notification and its subscribers.
func (m *MemoryStorage) DeleteNotification(budgetName string, n *Notification) *Error {
	m.mu.Lock()
	defer m.mu.Unlock()

	rec, err := m.budgetLocked(budgetName)
	if err != nil {
		return err
	}

	idx := findNotification(rec, n)
	if idx < 0 {
		return notFoundNotification(budgetName)
	}

	rec.Notifications = slices.Delete(rec.Notifications, idx, idx+1)

	m.saveLocked()

	return nil
}

// ListNotifications returns the notifications of a budget.
func (m *MemoryStorage) ListNotifications(budgetName string) ([]Notification, *Error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	rec, err := m.budgetLocked(budgetName)
	if err != nil {
		return nil, err
	}

	return notificationsOf(rec), nil
}

// notificationsOf returns copies of the notifications of a budget. Budgets
// with per-principal limits also report how many limits are in alarm, which is
// none without cost data.
func notificationsOf(rec *BudgetRecord) []Notification {
	out := make([]Notification, 0, len(rec.Notifications))
	countsAlarms := len(rec.Budget.BudgetLimitDimensions) > 0 && usesContractedMetric(rec.Budget)

	for _, nws := range rec.Notifications {
		n := clone(nws.Notification)

		if countsAlarms {
			var inAlarm int32

			n.InAlarmCount = &inAlarm
		}

		out = append(out, *n)
	}

	return out
}

// ListAccountNotifications returns the budgets that have notifications,
// ordered by budget name.
func (m *MemoryStorage) ListAccountNotifications(metrics []string) []BudgetNotificationsForAccount {
	m.mu.RLock()
	defer m.mu.RUnlock()

	out := []BudgetNotificationsForAccount{}

	for _, rec := range m.sortedBudgetsLocked(metrics) {
		if len(rec.Notifications) == 0 {
			continue
		}

		out = append(out, BudgetNotificationsForAccount{
			BudgetName:    rec.Budget.BudgetName,
			Notifications: notificationsOf(rec),
		})
	}

	return out
}

// notificationLocked returns the notification n of a budget with its position
// in the budget's notification list.
func (m *MemoryStorage) notificationLocked(budgetName string, n *Notification) (*BudgetRecord, int, *Error) {
	rec, err := m.budgetLocked(budgetName)
	if err != nil {
		return nil, 0, err
	}

	idx := findNotification(rec, n)
	if idx < 0 {
		return nil, 0, notFoundNotification(budgetName)
	}

	return rec, idx, nil
}

// CreateSubscriber adds a subscriber to a notification.
func (m *MemoryStorage) CreateSubscriber(budgetName string, n *Notification, s *Subscriber) *Error {
	m.mu.Lock()
	defer m.mu.Unlock()

	rec, idx, err := m.notificationLocked(budgetName, n)
	if err != nil {
		return err
	}

	nws := &rec.Notifications[idx]

	if slices.Contains(nws.Subscribers, *s) {
		return newError(errDuplicateRecord, "The subscriber already exists")
	}

	if overSubscribed(append(slices.Clone(nws.Subscribers), *s)) {
		return subscriberLimitExceeded()
	}

	nws.Subscribers = append(nws.Subscribers, *s)

	m.saveLocked()

	return nil
}

// UpdateSubscriber replaces oldS with newS on a notification.
func (m *MemoryStorage) UpdateSubscriber(budgetName string, n *Notification, oldS, newS *Subscriber) *Error {
	m.mu.Lock()
	defer m.mu.Unlock()

	rec, idx, err := m.notificationLocked(budgetName, n)
	if err != nil {
		return err
	}

	nws := &rec.Notifications[idx]

	subIdx := slices.Index(nws.Subscribers, *oldS)
	if subIdx < 0 {
		return notFoundSubscriber(budgetName)
	}

	if other := slices.Index(nws.Subscribers, *newS); other >= 0 && other != subIdx {
		return newError(errDuplicateRecord, "The subscriber already exists")
	}

	updated := slices.Clone(nws.Subscribers)
	updated[subIdx] = *newS

	if overSubscribed(updated) {
		return subscriberLimitExceeded()
	}

	nws.Subscribers = updated

	m.saveLocked()

	return nil
}

// DeleteSubscriber deletes a subscriber; deleting the last subscriber of a
// notification deletes the notification as well.
func (m *MemoryStorage) DeleteSubscriber(budgetName string, n *Notification, s *Subscriber) *Error {
	m.mu.Lock()
	defer m.mu.Unlock()

	rec, idx, err := m.notificationLocked(budgetName, n)
	if err != nil {
		return err
	}

	nws := &rec.Notifications[idx]

	subIdx := slices.Index(nws.Subscribers, *s)
	if subIdx < 0 {
		return notFoundSubscriber(budgetName)
	}

	nws.Subscribers = slices.Delete(nws.Subscribers, subIdx, subIdx+1)

	if len(nws.Subscribers) == 0 {
		rec.Notifications = slices.Delete(rec.Notifications, idx, idx+1)
	}

	m.saveLocked()

	return nil
}

// ListSubscribers returns the subscribers of a notification.
func (m *MemoryStorage) ListSubscribers(budgetName string, n *Notification) ([]Subscriber, *Error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	rec, idx, err := m.notificationLocked(budgetName, n)
	if err != nil {
		return nil, err
	}

	return slices.Clone(rec.Notifications[idx].Subscribers), nil
}

// historyEntry builds a history entry for the current state of an action.
func historyEntry(a *Action, eventType, status, message string) ActionHistory {
	return ActionHistory{
		ActionHistoryDetails: &ActionHistoryDetails{Action: clone(a), Message: message},
		EventType:            eventType,
		Status:               status,
		Timestamp:            epochSeconds(now()),
	}
}

// CreateAction creates a budget action in STANDBY status.
func (m *MemoryStorage) CreateAction(a *Action, tags []ResourceTag) (*Action, *Error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	rec, err := m.budgetLocked(a.BudgetName)
	if err != nil {
		return nil, err
	}

	if err := validateActionBudget(rec.Budget, a.ActionType); err != nil {
		return nil, err
	}

	if len(rec.Actions) >= maxActionsPerBudget {
		return nil, newError(errCreationLimitExceeded, "A budget can have at most %d actions", maxActionsPerBudget)
	}

	if m.actionCountLocked() >= maxActionsPerAccount {
		return nil, newError(errCreationLimitExceeded, "An account can have at most %d budget actions", maxActionsPerAccount)
	}

	created := clone(a)
	created.ActionID = uuid.NewString()
	created.Status = statusStandby

	rec.Actions = append(rec.Actions, &ActionRecord{
		Action:  created,
		History: []ActionHistory{historyEntry(created, eventCreateAction, created.Status, "Budget action created")},
		Tags:    sortedTags(tags),
	})

	m.saveLocked()

	return clone(created), nil
}

// actionCountLocked returns the number of actions across all budgets.
func (m *MemoryStorage) actionCountLocked() int {
	count := 0
	for _, rec := range m.Budgets {
		count += len(rec.Actions)
	}

	return count
}

// GetAction returns a budget action.
func (m *MemoryStorage) GetAction(budgetName, actionID string) (*Action, *Error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	_, ar, err := m.actionLocked(budgetName, actionID)
	if err != nil {
		return nil, err
	}

	return clone(ar.Action), nil
}

// UpdateAction applies the non-empty fields of patch to a budget action and
// returns the action before and after the update.
func (m *MemoryStorage) UpdateAction(budgetName, actionID string, patch *Action) (oldA, newA *Action, err *Error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	rec, ar, err := m.actionLocked(budgetName, actionID)
	if err != nil {
		return nil, nil, err
	}

	if isInProgress(ar.Action.Status) {
		return nil, nil, inProgressLocked(ar.Action.Status)
	}

	updated := clone(ar.Action)
	applyActionPatch(updated, patch)

	if patch.Definition != nil {
		if verr := validateDefinition(updated.ActionType, updated.Definition); verr != nil {
			return nil, nil, verr
		}

		if verr := validateActionBudget(rec.Budget, updated.ActionType); verr != nil {
			return nil, nil, verr
		}
	}

	oldA, ar.Action = ar.Action, updated
	ar.History = append(ar.History, historyEntry(updated, eventUpdateAction, updated.Status, "Budget action updated"))

	m.saveLocked()

	return clone(oldA), clone(updated), nil
}

// applyActionPatch copies the fields set in patch onto a.
func applyActionPatch(a, patch *Action) {
	if patch.ActionThreshold != nil {
		a.ActionThreshold = patch.ActionThreshold
	}

	if patch.ApprovalModel != "" {
		a.ApprovalModel = patch.ApprovalModel
	}

	if patch.Definition != nil {
		a.Definition = patch.Definition
	}

	if patch.ExecutionRoleArn != "" {
		a.ExecutionRoleArn = patch.ExecutionRoleArn
	}

	if patch.NotificationType != "" {
		a.NotificationType = patch.NotificationType
	}

	if patch.Subscribers != nil {
		a.Subscribers = patch.Subscribers
	}
}

// DeleteAction deletes a budget action together with its history and tags.
func (m *MemoryStorage) DeleteAction(budgetName, actionID string) (*Action, *Error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	rec, ar, err := m.actionLocked(budgetName, actionID)
	if err != nil {
		return nil, err
	}

	if isInProgress(ar.Action.Status) {
		return nil, inProgressLocked(ar.Action.Status)
	}

	rec.Actions = slices.DeleteFunc(rec.Actions, func(other *ActionRecord) bool { return other == ar })

	m.saveLocked()

	return clone(ar.Action), nil
}

// Execution is an execution of a budget action that is in progress. applied
// is what earlier executions changed and have not reversed.
type Execution struct {
	action     *Action
	applied    []Change
	transition executionTransition
	effect     effect
}

// BeginExecution puts an action in the in-progress status of executionType.
// Until FinishExecution is called the action is locked.
func (m *MemoryStorage) BeginExecution(budgetName, actionID, executionType string) (*Execution, *Error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	_, ar, err := m.actionLocked(budgetName, actionID)
	if err != nil {
		return nil, err
	}

	tr, terr := findTransition(ar.Action.Status, executionType)
	if terr != nil {
		return nil, terr
	}

	ar.Action.Status = tr.inProgress
	ar.History = append(ar.History, historyEntry(ar.Action, eventExecuteAction, tr.inProgress, "Budget action execution requested: "+executionType))

	m.saveLocked()

	return &Execution{action: clone(ar.Action), applied: slices.Clone(ar.Applied), transition: tr, effect: tr.effect}, nil
}

// RecordPending records the changes an execution is about to make, on disk
// before it returns when persistence is enabled. It fails if the action's
// budget was deleted meanwhile.
func (m *MemoryStorage) RecordPending(e *Execution, changes []Change) error {
	if err := m.setPending(e, changes); err != nil {
		return err
	}

	if m.dataDir == "" {
		return nil
	}

	if err := storage.SaveNow(m.dataDir, serviceName, m); err != nil {
		return fmt.Errorf("failed to save: %w", err)
	}

	return nil
}

func (m *MemoryStorage) setPending(e *Execution, changes []Change) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	_, ar, err := m.actionLocked(e.action.BudgetName, e.action.ActionID)
	if err != nil {
		return err
	}

	ar.Pending = slices.Clone(changes)

	m.saveLocked()

	return nil
}

// recordChanges updates what the action has changed: applying adds to it, and
// reversing leaves what could not be undone. A reset keeps it, so that changes
// that are still in effect can be reversed after a later execution.
func recordChanges(ar *ActionRecord, e effect, changes []Change) {
	switch e {
	case effectApply:
		for _, c := range changes {
			if !slices.Contains(ar.Applied, c) {
				ar.Applied = append(ar.Applied, c)
			}
		}
	case effectReverse:
		ar.Applied = changes
	case effectNone:
	}
}

// FinishExecution settles an execution according to the outcome of its
// effect, recording the changes the effect reported. It does nothing if the
// action's budget was deleted meanwhile.
//
// The outcome of an apply or a reversal is on disk before it returns: a restart
// that did not find it would count as changed what was never changed, or has
// already been undone.
func (m *MemoryStorage) FinishExecution(e *Execution, changes []Change, effectErr error) {
	m.finish(e, changes, effectErr)

	if m.dataDir == "" || e.effect == effectNone {
		return
	}

	// finish has scheduled a snapshot too, so the background writer retries a
	// failed write. An unreadable snapshot is never written: see storage.Load.
	if err := storage.SaveNow(m.dataDir, serviceName, m); err != nil {
		slog.Warn("budgets: failed to save the outcome of an execution", "actionID", e.action.ActionID, "error", err)
	}
}

func (m *MemoryStorage) finish(e *Execution, changes []Change, effectErr error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	_, ar, err := m.actionLocked(e.action.BudgetName, e.action.ActionID)
	if err != nil {
		return
	}

	status := e.transition.succeeded
	message := "Budget action reached status " + status

	if effectErr != nil {
		status = e.transition.failed
		message = effectErr.Error()
	}

	ar.Action.Status = status
	ar.History = append(ar.History, historyEntry(ar.Action, eventSystem, status, message))
	recordChanges(ar, e.effect, changes)
	ar.Pending = nil

	m.saveLocked()
}

// ListBudgetActions returns the actions of a budget in creation order.
func (m *MemoryStorage) ListBudgetActions(budgetName string) ([]Action, *Error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	rec, err := m.budgetLocked(budgetName)
	if err != nil {
		return nil, err
	}

	return actionsOf(rec), nil
}

func actionsOf(rec *BudgetRecord) []Action {
	out := make([]Action, 0, len(rec.Actions))

	for _, ar := range rec.Actions {
		out = append(out, *clone(ar.Action))
	}

	return out
}

// ListAccountActions returns the actions of the budgets using one of metrics
// (all when empty), ordered by budget name and creation.
func (m *MemoryStorage) ListAccountActions(metrics []string) []Action {
	m.mu.RLock()
	defer m.mu.RUnlock()

	records := m.sortedBudgetsLocked(metrics)
	out := make([]Action, 0, len(records))

	for _, rec := range records {
		out = append(out, actionsOf(rec)...)
	}

	return out
}

// ListActionHistories returns the history of an action, newest first.
func (m *MemoryStorage) ListActionHistories(budgetName, actionID string) ([]ActionHistory, *Error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	_, ar, err := m.actionLocked(budgetName, actionID)
	if err != nil {
		return nil, err
	}

	out := clone(ar.History)
	slices.Reverse(out)

	return out, nil
}

// sortedTags returns a copy of tags ordered by key.
func sortedTags(tags []ResourceTag) []ResourceTag {
	out := slices.Clone(tags)
	if out == nil {
		out = []ResourceTag{}
	}

	slices.SortFunc(out, func(a, b ResourceTag) int { return strings.Compare(a.Key, b.Key) })

	return out
}

// tagsLocked returns the tag list of a budget or, when actionID is non-empty,
// of one of its actions.
func (m *MemoryStorage) tagsLocked(budgetName, actionID string) (*[]ResourceTag, *Error) {
	if actionID == "" {
		rec, err := m.budgetLocked(budgetName)
		if err != nil {
			return nil, err
		}

		return &rec.Tags, nil
	}

	_, ar, err := m.actionLocked(budgetName, actionID)
	if err != nil {
		return nil, err
	}

	return &ar.Tags, nil
}

// TagResource adds or overwrites tags on a budget or budget action.
func (m *MemoryStorage) TagResource(budgetName, actionID string, tags []ResourceTag) *Error {
	m.mu.Lock()
	defer m.mu.Unlock()

	current, err := m.tagsLocked(budgetName, actionID)
	if err != nil {
		return err
	}

	merged := make(map[string]string, len(*current)+len(tags))

	for _, t := range *current {
		merged[t.Key] = t.Value
	}

	for _, t := range tags {
		merged[t.Key] = t.Value
	}

	if len(merged) > maxTags {
		return newError(errServiceQuotaExceeded, "A resource can have at most %d tags", maxTags)
	}

	out := make([]ResourceTag, 0, len(merged))
	for k, v := range merged {
		out = append(out, ResourceTag{Key: k, Value: v})
	}

	*current = sortedTags(out)

	m.saveLocked()

	return nil
}

// UntagResource removes tags from a budget or budget action; unknown keys are
// ignored.
func (m *MemoryStorage) UntagResource(budgetName, actionID string, keys []string) *Error {
	m.mu.Lock()
	defer m.mu.Unlock()

	current, err := m.tagsLocked(budgetName, actionID)
	if err != nil {
		return err
	}

	*current = slices.DeleteFunc(slices.Clone(*current), func(t ResourceTag) bool { return slices.Contains(keys, t.Key) })

	m.saveLocked()

	return nil
}

// ListTags returns the tags of a budget or budget action.
func (m *MemoryStorage) ListTags(budgetName, actionID string) ([]ResourceTag, *Error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	current, err := m.tagsLocked(budgetName, actionID)
	if err != nil {
		return nil, err
	}

	return slices.Clone(*current), nil
}
