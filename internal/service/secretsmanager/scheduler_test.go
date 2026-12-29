package secretsmanager

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

// fakeClock is a clock the test moves by hand.
type fakeClock struct {
	mu      sync.Mutex
	now     time.Time
	waiters []fakeWaiter
}

type fakeWaiter struct {
	at time.Time
	ch chan time.Time
}

func newFakeClock() *fakeClock {
	return &fakeClock{now: time.Date(2026, time.January, 14, 10, 30, 0, 0, time.UTC)}
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()

	return c.now
}

// Until returns a channel that receives once the clock reaches at.
func (c *fakeClock) Until(at time.Time) <-chan time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()

	ch := make(chan time.Time, 1)

	if c.now.Before(at) {
		c.waiters = append(c.waiters, fakeWaiter{at: at, ch: ch})
	} else {
		ch <- c.now
	}

	return ch
}

// Advance moves the clock and fires the waiters that fell due.
func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.now = c.now.Add(d)
	c.waiters = slices.DeleteFunc(c.waiters, func(w fakeWaiter) bool {
		if c.now.Before(w.at) {
			return false
		}

		w.ch <- c.now

		return true
	})
}

// channelInvoker reports every rotation event on a channel.
type channelInvoker chan RotationEvent

func (c channelInvoker) Invoke(_ context.Context, _ string, payload []byte) error {
	var event RotationEvent
	if err := json.Unmarshal(payload, &event); err != nil {
		return fmt.Errorf("decode rotation event: %w", err)
	}

	c <- event

	return nil
}

// awaitRotation receives the four steps of one rotation.
func awaitRotation(t *testing.T, events channelInvoker) {
	t.Helper()

	for _, step := range []string{stepCreateSecret, stepSetSecret, stepTestSecret, stepFinishSecret} {
		select {
		case event := <-events:
			if event.Step != step {
				t.Fatalf("step = %s, want %s", event.Step, step)
			}
		case <-time.After(10 * time.Second):
			t.Fatalf("the scheduler never ran step %s", step)
		}
	}
}

const weekly = 7 * 24 * time.Hour

// configureSchedule turns rotation on without running anything.
func configureSchedule(t *testing.T, store *MemoryStorage, rules *RotationRules) *RotationRun {
	t.Helper()

	run, err := store.RotateSecret(t.Context(), &RotateSecretRequest{
		SecretID: testName, RotationLambdaARN: lambdaARN, RotationRules: rules, RotateImmediately: new(bool),
	})
	if err != nil {
		t.Fatal(err)
	}

	if err := store.DiscardRotationVersion(t.Context(), run.SecretARN, run.Token); err != nil {
		t.Fatal(err)
	}

	return run
}

// newScheduledService returns a started service whose scheduler runs on clock.
func newScheduledService(store *MemoryStorage, clock *fakeClock) (*Service, channelInvoker) {
	events := make(channelInvoker, 16)
	svc := New(store, "")
	svc.waitUntil = clock.Until
	svc.SetLambdaInvoker(events)
	svc.Start()

	return svc, events
}

func TestScheduler_RotatesWhenDue(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		clock := newFakeClock()
		store := NewMemoryStorage("", WithClock(clock.Now))
		newTestSecret(t, store)

		// Another secret, due much later, must not put this one off.
		if _, err := store.CreateSecret(t.Context(), &CreateSecretRequest{Name: "later", SecretString: "x", ClientRequestToken: tokenV2}); err != nil {
			t.Fatal(err)
		}

		if _, err := store.RotateSecret(t.Context(), &RotateSecretRequest{
			SecretID: "later", RotationLambdaARN: lambdaARN,
			RotationRules: &RotationRules{AutomaticallyAfterDays: 90}, RotateImmediately: new(bool),
		}); err != nil {
			t.Fatal(err)
		}

		// The schedule is configured once the scheduler is idle, so it has to
		// notice the change.
		svc, events := newScheduledService(store, clock)

		synctest.Wait()
		configureSchedule(t, store, &RotationRules{AutomaticallyAfterDays: 7})

		clock.Advance(weekly)
		awaitRotation(t, events)

		// Close waits for the rotation to be recorded.
		if err := svc.Close(); err != nil {
			t.Fatal(err)
		}

		got, err := store.DescribeSecret(t.Context(), testName)
		if err != nil {
			t.Fatal(err)
		}

		now := clock.Now()
		if got.LastRotationDate == nil || !got.LastRotationDate.Equal(now) {
			t.Errorf("LastRotationDate = %v, want %v", got.LastRotationDate, now)
		}

		if got.NextRotationDate == nil || !got.NextRotationDate.Equal(now.Add(weekly)) {
			t.Errorf("NextRotationDate = %v, want %v", got.NextRotationDate, now.Add(weekly))
		}
	})
}

func TestScheduler_RunsOverdueRotationOnceAfterRestart(t *testing.T) {
	t.Parallel()

	clock := newFakeClock()
	dir := t.TempDir()

	before := NewMemoryStorage("", WithDataDir(dir), WithClock(clock.Now))
	newTestSecret(t, before)
	configureSchedule(t, before, &RotationRules{ScheduleExpression: rateDaily})

	if err := before.Close(); err != nil {
		t.Fatal(err)
	}

	// Ten windows pass while kumo is down.
	clock.Advance(10 * 24 * time.Hour)

	after := NewMemoryStorage("", WithDataDir(dir), WithClock(clock.Now))
	svc, events := newScheduledService(after, clock)

	awaitRotation(t, events)

	if err := svc.Close(); err != nil {
		t.Fatal(err)
	}

	if len(events) != 0 {
		t.Errorf("%d more rotation steps ran, want the missed windows collapsed into one rotation", len(events))
	}

	if at, ok := after.NextRotationTime(nil); !ok || !at.After(clock.Now()) {
		t.Errorf("NextRotationTime = %v, %v, want a later window", at, ok)
	}
}

// failOnceInvoker holds its first invocation until release is closed and fails
// it; later ones succeed and are reported on the channel.
type failOnceInvoker struct {
	channelInvoker

	once             sync.Once
	reached, release chan struct{}
}

func (f *failOnceInvoker) Invoke(ctx context.Context, arn string, payload []byte) error {
	first := false

	f.once.Do(func() { first = true })

	if !first {
		return f.channelInvoker.Invoke(ctx, arn, payload)
	}

	close(f.reached)
	<-f.release

	return errors.New("step failed")
}

func TestScheduler_RunsDueRotationAfterRunningOneFails(t *testing.T) {
	t.Parallel()

	clock := newFakeClock()
	store := NewMemoryStorage("", WithClock(clock.Now))
	newTestSecret(t, store)

	invoker := &failOnceInvoker{
		channelInvoker: make(channelInvoker, 16),
		reached:        make(chan struct{}),
		release:        make(chan struct{}),
	}

	svc := New(store, "")
	svc.waitUntil = clock.Until
	svc.SetLambdaInvoker(invoker)
	svc.Start()

	rotateOK(t, svc, `{"SecretId":"unit","RotationLambdaARN":"`+lambdaARN+`","RotationRules":{"AutomaticallyAfterDays":7}}`)
	<-invoker.reached

	// The next window opens while that rotation is still running.
	clock.Advance(weekly)
	close(invoker.release)
	awaitRotation(t, invoker.channelInvoker)

	if err := svc.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestScheduler_RunsInterruptedRotationAgain(t *testing.T) {
	t.Parallel()

	clock := newFakeClock()
	store := NewMemoryStorage("", WithClock(clock.Now))
	newTestSecret(t, store)
	configureSchedule(t, store, &RotationRules{AutomaticallyAfterDays: 7})
	clock.Advance(weekly)

	reached := make(chan struct{})
	first := New(store, "")
	first.waitUntil = clock.Until
	first.SetLambdaInvoker(&blockingInvoker{reached: reached, release: make(chan struct{})})
	first.Start()
	<-reached

	// Stopping cancels the rotation midway.
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}

	second, events := newScheduledService(store, clock)

	awaitRotation(t, events)

	if err := second.Close(); err != nil {
		t.Fatal(err)
	}

	got, err := store.DescribeSecret(t.Context(), testName)
	if err != nil {
		t.Fatal(err)
	}

	if got.LastFailedRotation != nil {
		t.Errorf("LastFailedRotation = %v, want an interruption not to count as a failure", got.LastFailedRotation)
	}
}

func TestScheduler_PutsOffFailedRotation(t *testing.T) {
	t.Parallel()

	clock := newFakeClock()
	store := NewMemoryStorage("", WithClock(clock.Now))
	newTestSecret(t, store)
	configureSchedule(t, store, &RotationRules{AutomaticallyAfterDays: 7})
	clock.Advance(weekly)

	invoker := &recordingInvoker{failSteps: []string{stepCreateSecret}}
	svc := New(store, "")
	svc.SetLambdaInvoker(invoker)

	// Without Start, the test drives the scheduler by hand.
	svc.startDueRotations()
	svc.wg.Wait()
	svc.startDueRotations()
	svc.wg.Wait()

	if got := invoker.steps(); len(got) != 1 {
		t.Errorf("steps = %v, want one attempt in this window", got)
	}

	if at, ok := store.NextRotationTime(nil); !ok || !at.Equal(clock.Now().Add(weekly)) {
		t.Errorf("NextRotationTime = %v, %v, want the following window", at, ok)
	}

	if err := svc.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestScheduler_SkipsSecretWithRunningRotation(t *testing.T) {
	t.Parallel()

	clock := newFakeClock()
	store := NewMemoryStorage("", WithClock(clock.Now))
	newTestSecret(t, store)

	svc := New(store, "")
	reached := make(chan struct{})
	svc.SetLambdaInvoker(&blockingInvoker{reached: reached, release: make(chan struct{})})

	rotateOK(t, svc, `{"SecretId":"unit","RotationLambdaARN":"`+lambdaARN+`","RotationRules":{"AutomaticallyAfterDays":7}}`)
	<-reached

	svc.mu.Lock()
	running := svc.jobs[store.Secrets[testName].ARN]
	svc.mu.Unlock()

	clock.Advance(weekly)
	svc.startDueRotations()

	svc.mu.Lock()
	after := svc.jobs[store.Secrets[testName].ARN]
	svc.mu.Unlock()

	if running == nil || after != running {
		t.Errorf("job = %p, want the running job %p left alone", after, running)
	}

	if err := svc.Close(); err != nil {
		t.Fatal(err)
	}
}

// exhaustStageLabels uses up the secret's label quota, so that a rotation
// cannot attach AWSPENDING.
func exhaustStageLabels(t *testing.T, store *MemoryStorage) {
	t.Helper()

	for _, label := range labels("a", maxStageLabels-1) {
		if _, err := store.UpdateSecretVersionStage(t.Context(), &UpdateSecretVersionStageRequest{
			SecretID: testName, VersionStage: label, MoveToVersionID: tokenV1,
		}); err != nil {
			t.Fatal(err)
		}
	}
}

func TestBeginDueRotations(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		arrange func(t *testing.T, store *MemoryStorage, clock *fakeClock)
		want    int
	}{
		{name: "not due yet", arrange: func(_ *testing.T, _ *MemoryStorage, c *fakeClock) { c.Advance(weekly - time.Second) }},
		{name: "due", arrange: func(_ *testing.T, _ *MemoryStorage, c *fakeClock) { c.Advance(weekly) }, want: 1},
		{name: "cancelled", arrange: func(t *testing.T, s *MemoryStorage, c *fakeClock) {
			t.Helper()

			if _, _, err := s.CancelRotateSecret(t.Context(), testName); err != nil {
				t.Fatal(err)
			}

			c.Advance(weekly)
		}},
		{name: "scheduled for deletion", arrange: func(t *testing.T, s *MemoryStorage, c *fakeClock) {
			t.Helper()

			if _, err := s.DeleteSecret(t.Context(), testName, 30, false); err != nil {
				t.Fatal(err)
			}

			c.Advance(weekly)
		}},
		{name: "cannot be prepared", arrange: func(t *testing.T, s *MemoryStorage, c *fakeClock) {
			t.Helper()
			exhaustStageLabels(t, s)
			c.Advance(weekly)
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			clock := newFakeClock()
			store := NewMemoryStorage("", WithClock(clock.Now))
			newTestSecret(t, store)
			configureSchedule(t, store, &RotationRules{AutomaticallyAfterDays: 7})
			tt.arrange(t, store, clock)

			runs := store.BeginDueRotations(nil)
			if len(runs) != tt.want {
				t.Errorf("BeginDueRotations() returned %d runs, want %d", len(runs), tt.want)
			}

			// With the started runs busy, the scheduler is never left with work
			// that is already due, which would make it spin.
			busy := make(map[string]bool)
			for _, run := range runs {
				busy[run.SecretARN] = true
			}

			if at, ok := store.NextRotationTime(busy); ok && !at.After(clock.Now()) {
				t.Errorf("NextRotationTime = %v, not after %v", at, clock.Now())
			}
		})
	}
}

func TestBeginDueRotations_FailedRotationIsRetriedNextWindow(t *testing.T) {
	t.Parallel()

	clock := newFakeClock()
	store := NewMemoryStorage("", WithClock(clock.Now))
	newTestSecret(t, store)
	configureSchedule(t, store, &RotationRules{AutomaticallyAfterDays: 7})

	clock.Advance(weekly)
	due := clock.Now()

	first := store.BeginDueRotations(nil)
	if len(first) != 1 {
		t.Fatalf("runs = %d, want 1", len(first))
	}

	// The rotation fails: NextRotationDate stays behind.
	store.FailScheduledRotation(t.Context(), first[0].SecretARN)
	clock.Advance(weekly - time.Second)

	if runs := store.BeginDueRotations(nil); len(runs) != 0 {
		t.Fatalf("retried %d rotations before the next window", len(runs))
	}

	got, err := store.DescribeSecret(t.Context(), testName)
	if err != nil {
		t.Fatal(err)
	}

	if got.NextRotationDate == nil || !got.NextRotationDate.Equal(due) {
		t.Errorf("NextRotationDate = %v, want it left at %v", got.NextRotationDate, due)
	}

	clock.Advance(time.Second)

	retry := store.BeginDueRotations(nil)
	if len(retry) != 1 || retry[0].Token != first[0].Token {
		t.Errorf("retry = %+v, want the outstanding rotation %s", retry, first[0].Token)
	}
}
