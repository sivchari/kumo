package secretsmanager

import (
	"context"
	"testing"
	"testing/synctest"
	"time"
)

// panickingInvoker is a rotation function that panics.
type panickingInvoker struct{}

func (panickingInvoker) Invoke(context.Context, string, []byte) error { panic("rotation bug") }

func TestRotation_PanicPutsOffTheScheduledRotation(t *testing.T) {
	t.Parallel()

	clock := newFakeClock()
	store := NewMemoryStorage("", WithClock(clock.Now))
	newTestSecret(t, store)
	configureSchedule(t, store, &RotationRules{AutomaticallyAfterDays: 7})
	clock.Advance(weekly)

	svc := New(store, "")
	svc.SetLambdaInvoker(panickingInvoker{})

	// Without Start, the test drives the scheduler by hand.
	svc.startDueRotations()
	svc.wg.Wait()

	got, err := store.DescribeSecret(t.Context(), testName)
	if err != nil {
		t.Fatal(err)
	}

	if got.LastFailedRotation == nil || got.LastRotationDate != nil {
		t.Errorf("LastFailedRotation = %v, LastRotationDate = %v, want a failed rotation only", got.LastFailedRotation, got.LastRotationDate)
	}

	// Left due, the rotation would start again at once, over and over.
	if at, ok := store.NextRotationTime(nil); !ok || !at.Equal(clock.Now().Add(weekly)) {
		t.Errorf("NextRotationTime = %v, %v, want the following window", at, ok)
	}

	if len(svc.jobs) != 0 {
		t.Errorf("jobs = %d, want the rotation forgotten", len(svc.jobs))
	}

	if err := svc.Close(); err != nil {
		t.Fatal(err)
	}
}

// panickingPlanStorage panics the first time the scheduler plans, and reports
// every time it plans.
type panickingPlanStorage struct {
	*MemoryStorage
	plans chan time.Time
	seen  bool
}

func (s *panickingPlanStorage) NextRotationTime(busy map[string]bool) (time.Time, bool) {
	s.plans <- time.Now()

	if !s.seen {
		s.seen = true

		panic("planning bug")
	}

	return s.MemoryStorage.NextRotationTime(busy)
}

func TestScheduler_GoesOnAfterAPanic(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		store := &panickingPlanStorage{MemoryStorage: NewMemoryStorage(""), plans: make(chan time.Time, 1)}
		svc := New(store, "")
		svc.Start()

		first := <-store.plans
		second := <-store.plans

		if waited := second.Sub(first); waited != schedulerPanicDelay {
			t.Errorf("the next round came %v after the panic, want %v", waited, schedulerPanicDelay)
		}

		if err := svc.Close(); err != nil {
			t.Fatal(err)
		}
	})
}
