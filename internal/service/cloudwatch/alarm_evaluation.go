package cloudwatch

import (
	"context"
	"maps"
	"slices"
	"time"
)

// How often alarms are evaluated. As in AWS, an alarm of periods below a
// minute is evaluated every 10 seconds, one that looks back more than a day
// every hour, and any other every minute.
const (
	alarmTick         = 10 * time.Second
	alarmInterval     = time.Minute
	longAlarmInterval = time.Hour
)

// evaluatorState is the one goroutine of a storage that evaluates its alarms.
// It runs only while there are alarms. The zero value is ready to use, and the
// mutex of the storage guards it.
type evaluatorState struct {
	cancel context.CancelFunc
	done   chan struct{} // closed when the goroutine has returned; nil without one
	closed bool
	next   map[string]time.Time // when each alarm is due, by name
}

// startEvaluatorLocked starts the evaluator, unless it runs already, there is
// no alarm or the storage is closed. The caller must hold the write lock.
func (s *MemoryStorage) startEvaluatorLocked() {
	if s.evaluator.closed || s.evaluator.done != nil || len(s.Alarms) == 0 {
		return
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	s.evaluator.cancel, s.evaluator.done = cancel, done

	go func() {
		defer close(done)
		defer cancel()

		s.runEvaluator(ctx)
	}()
}

// stopEvaluator stops the evaluator for good and waits for it to return.
func (s *MemoryStorage) stopEvaluator() {
	s.mu.Lock()
	s.evaluator.closed = true
	cancel, done := s.evaluator.cancel, s.evaluator.done
	s.mu.Unlock()

	if done != nil {
		cancel()
		<-done
	}
}

func (s *MemoryStorage) runEvaluator(ctx context.Context) {
	ticker := time.NewTicker(alarmTick)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			if !s.evaluateDueAlarms(ctx, now) {
				return
			}
		}
	}
}

// evaluateDueAlarms evaluates the alarms due at now and runs the actions of
// those that change state. It reports false, and retires the evaluator, when
// there is no alarm left.
func (s *MemoryStorage) evaluateDueAlarms(ctx context.Context, now time.Time) bool {
	s.mu.Lock()

	if len(s.Alarms) == 0 {
		s.evaluator = evaluatorState{closed: s.evaluator.closed}
		s.mu.Unlock()

		return false
	}

	deliveries := []*alarmDelivery{}
	changed := false

	for _, name := range slices.Sorted(maps.Keys(s.Alarms)) {
		alarm := s.Alarms[name]

		// Half a tick of tolerance keeps a late tick from skipping a turn.
		if now.Add(alarmTick / 2).Before(s.evaluator.next[name]) {
			continue
		}

		s.postponeLocked(alarm, now)

		state, ok := s.evaluateLocked(alarm, now)
		if !ok || state.value == alarm.StateValue {
			continue
		}

		changed = true

		if delivery := s.setStateLocked(alarm, state); delivery != nil {
			deliveries = append(deliveries, delivery)
		}
	}

	if changed {
		s.saveLocked()
	}

	s.mu.Unlock()

	for _, delivery := range deliveries {
		s.deliver(ctx, delivery)
	}

	return true
}

// postponeLocked makes alarm due one interval after now. The caller must hold
// the write lock.
func (s *MemoryStorage) postponeLocked(alarm *Alarm, now time.Time) {
	if s.evaluator.next == nil {
		s.evaluator.next = make(map[string]time.Time)
	}

	period := alarmPeriod(alarm)
	interval := alarmInterval

	switch {
	case period < alarmInterval:
		interval = alarmTick
	case time.Duration(alarm.EvaluationPeriods) > maxShortAlarmPeriodRange*time.Second/period:
		interval = longAlarmInterval
	}

	s.evaluator.next[alarm.AlarmName] = now.Add(interval)
}

// alarmPeriod returns the length of the periods that alarm evaluates. On
// metric math, it is the longest period among the metrics.
func alarmPeriod(alarm *Alarm) time.Duration {
	if len(alarm.Metrics) == 0 {
		return time.Duration(alarm.Period) * time.Second
	}

	period := int32(0)

	for _, query := range alarm.Metrics {
		if query.MetricStat != nil {
			period = max(period, query.MetricStat.Period)
		}
	}

	if period == 0 {
		return time.Minute
	}

	return time.Duration(period) * time.Second
}
