package cloudwatch

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

// The tables of "How alarm state is evaluated when data is missing" in the
// CloudWatch user guide: 0 is within the threshold, X breaches it and - is
// missing, newest on the right. An empty state keeps the current one.
func TestAlarmCondition_MissingData(t *testing.T) {
	t.Parallel()

	const (
		alarm, ok, unknown, keep = stateAlarm, stateOK, stateInsufficientData, ""
	)

	tests := []struct {
		window  string
		toAlarm int
		// For missing, ignore, breaching and notBreaching.
		want [4]string
	}{
		{"0-X-X", 3, [4]string{ok, ok, ok, ok}},
		{"0----", 3, [4]string{ok, ok, ok, ok}},
		{"-----", 3, [4]string{unknown, keep, alarm, ok}},
		{"0XX-X", 3, [4]string{alarm, alarm, alarm, alarm}},
		{"--X--", 3, [4]string{alarm, keep, alarm, ok}},
		// Too recent for AWS to alarm on it while data is missing.
		{"----X", 3, [4]string{keep, keep, alarm, ok}},
		{"0-X-X", 2, [4]string{alarm, alarm, alarm, alarm}},
		{"00X0X", 2, [4]string{alarm, alarm, alarm, alarm}},
		{"0-X--", 2, [4]string{ok, ok, alarm, ok}},
		{"----0", 2, [4]string{ok, ok, alarm, ok}},
		{"---X-", 2, [4]string{alarm, keep, alarm, ok}},
	}

	for _, tt := range tests {
		window := make([]datapoint, len(tt.window))
		for i, c := range tt.window {
			window[i] = datapoint{present: c != '-'}
			if c == 'X' {
				window[i].value = 2
			}
		}

		for i, missing := range []string{treatMissing, treatIgnore, treatBreaching, treatNotBreaching} {
			condition := alarmCondition{
				periods: 3, toAlarm: tt.toAlarm, operator: operatorGreaterThan, threshold: 1, missing: missing,
			}

			if got := condition.judge(window).state; got != tt.want[i] {
				t.Errorf("%s, %d to alarm, %s = %q, want %q", tt.window, tt.toAlarm, missing, got, tt.want[i])
			}
		}
	}
}

// actionRecorder records the actions an alarm ran.
type actionRecorder struct {
	mu   sync.Mutex
	arns []string
}

func (a *actionRecorder) Publish(_ context.Context, arn, _, _ string) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	a.arns = append(a.arns, arn)

	return nil
}

func (a *actionRecorder) ran() []string {
	a.mu.Lock()
	defer a.mu.Unlock()

	return slices.Clone(a.arns)
}

// newEvaluatedStorage returns a storage that is closed with the test, which
// synctest requires of its evaluator.
func newEvaluatedStorage(t *testing.T) (*MemoryStorage, *actionRecorder) {
	t.Helper()

	store := NewMemoryStorage("")
	actions := &actionRecorder{}
	store.SetSNSPublisher(actions)

	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Error(err)
		}
	})

	return store, actions
}

func sumAlarmRequest(name string) *PutMetricAlarmRequest {
	threshold := 5.0

	return &PutMetricAlarmRequest{
		AlarmName:               name,
		Namespace:               "Kumo/Evaluation",
		MetricName:              "Errors",
		Statistic:               statSum,
		Period:                  60,
		EvaluationPeriods:       1,
		Threshold:               &threshold,
		ComparisonOperator:      operatorGreaterThan,
		AlarmActions:            []string{"to-alarm"},
		OKActions:               []string{"to-ok"},
		InsufficientDataActions: []string{"to-unknown"},
	}
}

func mustPutAlarm(t *testing.T, store *MemoryStorage, req *PutMetricAlarmRequest) {
	t.Helper()

	if err := store.PutMetricAlarm(t.Context(), req); err != nil {
		t.Fatal(err)
	}
}

func mustPutValues(t *testing.T, store *MemoryStorage, metric string, values ...float64) {
	t.Helper()

	data := make([]MetricDatum, len(values))
	for i := range values {
		data[i] = MetricDatum{MetricName: metric, Value: &values[i]}
	}

	if err := store.PutMetricData(t.Context(), "Kumo/Evaluation", data); err != nil {
		t.Fatal(err)
	}
}

// after moves the clock of the bubble forward and returns the alarm once what
// became due has been evaluated.
func after(t *testing.T, store *MemoryStorage, name string, d time.Duration) MetricAlarm {
	t.Helper()

	time.Sleep(d)
	synctest.Wait()

	result, err := store.DescribeAlarms(t.Context(), &DescribeAlarmsRequest{AlarmNames: []string{name}})
	if err != nil || len(result.MetricAlarms) != 1 {
		t.Fatalf("DescribeAlarms = %+v, %v", result, err)
	}

	return result.MetricAlarms[0]
}

func TestEvaluator_FollowsTheMetric(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		store, actions := newEvaluatedStorage(t)
		mustPutAlarm(t, store, sumAlarmRequest("a"))
		mustPutValues(t, store, "Errors", 4, 6)

		alarm := after(t, store, "a", 2*time.Minute)
		if alarm.StateValue != stateAlarm {
			t.Fatalf("state = %s, want ALARM", alarm.StateValue)
		}

		for _, want := range []string{
			"Threshold Crossed: 1 out of the last 1 datapoints [10.0 (",
			"was greater than the threshold (5.0) (minimum 1 datapoint for INSUFFICIENT_DATA -> ALARM transition).",
		} {
			if !strings.Contains(alarm.StateReason, want) {
				t.Errorf("StateReason = %q, want it to hold %q", alarm.StateReason, want)
			}
		}

		if !strings.Contains(alarm.StateReasonData, `"recentDatapoints":[10]`) {
			t.Errorf("StateReasonData = %s", alarm.StateReasonData)
		}

		mustPutValues(t, store, "Errors", 1)

		if got := after(t, store, "a", 2*time.Minute).StateValue; got != stateOK {
			t.Errorf("state after a value within the threshold = %s, want OK", got)
		}

		if got := after(t, store, "a", 10*time.Minute).StateValue; got != stateInsufficientData {
			t.Errorf("state without data = %s, want INSUFFICIENT_DATA", got)
		}

		if got, want := actions.ran(), []string{"to-alarm", "to-ok", "to-unknown"}; !slices.Equal(got, want) {
			t.Errorf("actions = %v, want %v", got, want)
		}
	})
}

// A state set by hand lasts until the alarm is due again, as in AWS.
func TestEvaluator_ReplacesASetState(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		store, _ := newEvaluatedStorage(t)
		mustPutAlarm(t, store, sumAlarmRequest("a"))
		after(t, store, "a", 2*time.Minute)

		if err := store.SetAlarmState(t.Context(), "a", stateAlarm, "by hand"); err != nil {
			t.Fatal(err)
		}

		if got := after(t, store, "a", 50*time.Second).StateValue; got != stateAlarm {
			t.Errorf("state before the alarm is due = %s, want ALARM", got)
		}

		if got := after(t, store, "a", 20*time.Second).StateValue; got != stateInsufficientData {
			t.Errorf("state once it is due = %s, want INSUFFICIENT_DATA", got)
		}
	})
}

func TestEvaluator_ReevaluatesAnUpdatedAlarm(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		store, _ := newEvaluatedStorage(t)
		// Looking back more than a day, it is due once an hour.
		req := sumAlarmRequest("a")
		req.Period, req.EvaluationPeriods = 3600, 25
		mustPutAlarm(t, store, req)
		after(t, store, "a", 2*time.Minute)

		req.Period, req.EvaluationPeriods = 60, 1
		mustPutAlarm(t, store, req)
		mustPutValues(t, store, "Errors", 10)

		if got := after(t, store, "a", 2*time.Minute).StateValue; got != stateAlarm {
			t.Errorf("state = %s, want ALARM", got)
		}
	})
}

func TestEvaluator_RunsOnlyWithAlarms(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		store, _ := newEvaluatedStorage(t)
		running := func() bool {
			store.mu.RLock()
			defer store.mu.RUnlock()

			select {
			case <-store.evaluator.done:
				return false
			default:
				return store.evaluator.done != nil
			}
		}

		if running() {
			t.Error("the evaluator runs without alarms")
		}

		mustPutAlarm(t, store, sumAlarmRequest("a"))

		if !running() {
			t.Error("the evaluator does not run with an alarm")
		}

		if err := store.DeleteAlarms(t.Context(), []string{"a"}); err != nil {
			t.Fatal(err)
		}

		time.Sleep(alarmTick)
		synctest.Wait()

		if running() {
			t.Error("the evaluator runs after the last alarm is deleted")
		}

		// It starts again with a new alarm.
		mustPutAlarm(t, store, sumAlarmRequest("b"))
		mustPutValues(t, store, "Errors", 10)

		if got := after(t, store, "b", 2*time.Minute).StateValue; got != stateAlarm {
			t.Errorf("state = %s, want ALARM", got)
		}

		svc := New(store)
		svc.Stop()

		if err := svc.Drain(t.Context()); err != nil {
			t.Fatal(err)
		}

		mustPutAlarm(t, store, sumAlarmRequest("c"))
		svc.Start()

		if running() {
			t.Error("the evaluator runs after Stop")
		}
	})
}

func TestEvaluator_PeriodsBelowAMinute(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		store, _ := newEvaluatedStorage(t)
		req := sumAlarmRequest("a")
		req.Period = 10
		mustPutAlarm(t, store, req)
		mustPutValues(t, store, "Errors", 10)

		if got := after(t, store, "a", 2*alarmTick).StateValue; got != stateAlarm {
			t.Errorf("state = %s, want ALARM", got)
		}
	})
}

func TestEvaluator_MetricMath(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		store, _ := newEvaluatedStorage(t)
		no := false
		metric := func(id, name string) MetricDataQuery {
			return MetricDataQuery{ID: id, ReturnData: &no, MetricStat: &MetricStat{
				Metric: Metric{Namespace: "Kumo/Evaluation", MetricName: name}, Period: 60, Stat: statSum,
			}}
		}

		req := sumAlarmRequest("a")
		req.MetricName, req.Namespace, req.Statistic, req.Period = "", "", "", 0
		req.Metrics = []MetricDataQuery{
			metric("errors", "Errors"), metric("requests", "Requests"),
			{ID: "rate", Expression: "100 * errors / requests"},
		}
		mustPutAlarm(t, store, req)
		mustPutValues(t, store, "Errors", 1)
		mustPutValues(t, store, "Requests", 10)

		alarm := after(t, store, "a", 2*time.Minute)
		if alarm.StateValue != stateAlarm || !strings.Contains(alarm.StateReason, "[10.0 (") {
			t.Errorf("state = %s, reason = %q, want ALARM on a rate of 10", alarm.StateValue, alarm.StateReason)
		}
	})
}

func TestEvaluator_LowSampleCountPercentile(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		store, _ := newEvaluatedStorage(t)
		req := sumAlarmRequest("a")
		req.Statistic, req.ExtendedStatistic = "", "p50"
		req.EvaluateLowSampleCountPercentile = lowSampleIgnore
		mustPutAlarm(t, store, req)

		// The median needs 10/(1-0.5) samples.
		mustPutValues(t, store, "Errors", slices.Repeat([]float64{10}, 19)...)

		if got := after(t, store, "a", 2*time.Minute).StateValue; got != stateInsufficientData {
			t.Errorf("state on 19 samples = %s, want it kept", got)
		}

		mustPutValues(t, store, "Errors", slices.Repeat([]float64{10}, 20)...)

		if got := after(t, store, "a", 2*time.Minute).StateValue; got != stateAlarm {
			t.Errorf("state on 20 samples = %s, want ALARM", got)
		}
	})
}

// A snapshot of a version before alarms were evaluated lacks the newer fields,
// and can hold an alarm without what evaluating it needs.
func TestEvaluator_AlarmsOfAnOlderSnapshot(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	snapshot := `{"alarms": {
		"old": {"AlarmName": "old", "MetricName": "Errors", "Namespace": "Kumo/Evaluation", "Statistic": "Sum",
			"Period": 60, "EvaluationPeriods": 1, "Threshold": 5, "ComparisonOperator": "GreaterThanThreshold",
			"ActionsEnabled": true, "StateValue": "OK"},
		"bare": {"AlarmName": "bare", "MetricName": "Errors", "Namespace": "Kumo/Evaluation",
			"ComparisonOperator": "GreaterThanThreshold", "StateValue": "OK"},
		"huge": {"AlarmName": "huge", "MetricName": "Errors", "Namespace": "Kumo/Evaluation", "Statistic": "Sum",
			"Period": 60, "EvaluationPeriods": 2000000000, "ComparisonOperator": "GreaterThanThreshold",
			"StateValue": "OK"}
	}}`

	if err := os.WriteFile(filepath.Join(dir, "monitoring.json"), []byte(snapshot), 0o600); err != nil {
		t.Fatal(err)
	}

	store := NewMemoryStorage("", WithDataDir(dir))

	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Error(err)
		}
	})

	// The CLI creates a storage on every run, and must not write the data.
	if store.evaluator.done != nil {
		t.Fatal("the evaluator runs before the server starts")
	}

	svc := New(store)
	svc.Start()

	if store.evaluator.done == nil {
		t.Fatal("the evaluator does not run for loaded alarms")
	}

	// A minute on, the alarms have no data, which is missing by default.
	store.evaluateDueAlarms(t.Context(), time.Now().Add(time.Minute))

	for name, want := range map[string]string{"old": stateInsufficientData, "bare": stateOK, "huge": stateOK} {
		store.mu.RLock()
		got := store.Alarms[name].StateValue
		store.mu.RUnlock()

		if got != want {
			t.Errorf("state of %s = %s, want %s", name, got, want)
		}
	}
}
