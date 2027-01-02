package cloudwatch

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// Limits of SetAlarmState.
const (
	maxStateReasonLength     = 1023
	maxStateReasonDataLength = 4000
)

// alarmState is a state to give an alarm.
type alarmState struct {
	value      string
	reason     string
	reasonData string // JSON, or empty
}

// SetAlarmStateOption sets an optional part of the state SetAlarmState gives.
type SetAlarmStateOption func(*alarmState)

// WithStateReasonData sets the JSON object or array that details the reason.
func WithStateReasonData(data string) SetAlarmStateOption {
	return func(state *alarmState) { state.reasonData = data }
}

// alarmDelivery is what the actions of an alarm are told about its new state.
type alarmDelivery struct {
	alarm        *Alarm
	publisher    SNSPublisher
	arns         []string
	subject      string
	notification *alarmNotification
	changedAt    time.Time
}

// SetAlarmState sets the state of an alarm. When the state value changes, it
// publishes a notification to the actions of the new state.
func (s *MemoryStorage) SetAlarmState(
	ctx context.Context, alarmName, stateValue, stateReason string, opts ...SetAlarmStateOption,
) error {
	state := alarmState{value: stateValue, reason: stateReason}
	for _, opt := range opts {
		opt(&state)
	}

	if err := validateAlarmState(state); err != nil {
		return err
	}

	s.mu.Lock()

	alarm, exists := s.Alarms[alarmName]
	if !exists {
		s.mu.Unlock()

		return &Error{Code: errResourceNotFound, Message: fmt.Sprintf("Alarm %s does not exist", alarmName)}
	}

	delivery := s.setStateLocked(alarm, state)
	// The state set here holds until the alarm is next due.
	s.postponeLocked(alarm, time.Now())
	s.saveLocked()
	s.mu.Unlock()

	s.deliver(ctx, delivery)

	return nil
}

func validateAlarmState(state alarmState) error {
	switch {
	case state.value == "":
		return missingParameter("StateValue")
	case !slices.Contains(validStateValues, state.value):
		return invalidEnumError("StateValue", state.value, validStateValues)
	case utf8.RuneCountInString(state.reason) > maxStateReasonLength:
		return invalidParameter("StateReason must not be longer than %d", maxStateReasonLength)
	case utf8.RuneCountInString(state.reasonData) > maxStateReasonDataLength:
		return invalidParameter("StateReasonData must not be longer than %d", maxStateReasonDataLength)
	case state.reasonData != "" && !isJSONObjectOrArray(state.reasonData):
		return &Error{Code: errInvalidFormat, Message: "StateReasonData must be a JSON object or array"}
	}

	return nil
}

func isJSONObjectOrArray(data string) bool {
	trimmed := strings.TrimSpace(data)

	return json.Valid([]byte(data)) && (strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "["))
}

// setStateLocked gives alarm the state. It records the change and returns what
// to tell the actions, or nil when the state value stays as it was, which AWS
// does not act on. The caller must hold the write lock and deliver the result
// after releasing it.
func (s *MemoryStorage) setStateLocked(alarm *Alarm, state alarmState) *alarmDelivery {
	previous := alarmState{value: alarm.StateValue, reason: alarm.StateReason, reasonData: alarm.StateReasonData}
	alarm.StateValue, alarm.StateReason, alarm.StateReasonData = state.value, state.reason, state.reasonData
	alarm.StateUpdatedAt = time.Now().UTC()

	if state.value == previous.value {
		return nil
	}

	s.recordStateUpdate(alarm, previous)

	if !alarm.ActionsEnabled || s.snsPublisher == nil {
		return nil
	}

	actions := map[string][]string{
		stateAlarm:            alarm.AlarmActions,
		stateOK:               alarm.OKActions,
		stateInsufficientData: alarm.InsufficientDataActions,
	}

	return &alarmDelivery{
		alarm:        alarm,
		changedAt:    alarm.StateUpdatedAt,
		publisher:    s.snsPublisher,
		arns:         slices.Clone(actions[state.value]),
		subject:      fmt.Sprintf("%s: %q in %s", state.value, alarm.AlarmName, s.region),
		notification: s.buildAlarmNotification(alarm, previous.value),
	}
}

// deliver publishes to every action. Delivery is best effort, as it is
// asynchronous in AWS: a failure does not fail what changed the state.
func (s *MemoryStorage) deliver(ctx context.Context, delivery *alarmDelivery) {
	if delivery == nil || len(delivery.arns) == 0 {
		return
	}

	body, err := json.Marshal(delivery.notification)
	if err != nil {
		return
	}

	for _, arn := range delivery.arns {
		err := delivery.publisher.Publish(ctx, arn, string(body), delivery.subject)
		s.recordAction(delivery, arn, string(body), err)
	}
}

// recordAction appends the history item for one action, which failed with err
// unless it is nil.
func (s *MemoryStorage) recordAction(delivery *alarmDelivery, arn, message string, err error) {
	data := alarmActionHistoryData{
		Version:              alarmHistoryDataVersion,
		ActionState:          actionSucceeded,
		StateUpdateTimestamp: delivery.changedAt.UnixMilli(),
		NotificationResource: arn,
		PublishedMessage:     message,
	}
	summary := "Successfully executed action " + arn

	if err != nil {
		data.ActionState, data.Error = actionFailed, err.Error()
		summary = "Failed to execute action " + arn
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	s.appendHistory(delivery.alarm, historyItemAction, summary, data)
	s.saveLocked()
}
