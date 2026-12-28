package service_test

import (
	"sync/atomic"
	"testing"
	"testing/synctest"

	"github.com/sivchari/kumo/internal/service"
)

// A group used inside a testing/synctest bubble has to work outside of it, and
// the other way round.
func TestGroup_OutlivesABubble(t *testing.T) {
	t.Parallel()

	var (
		group service.Group
		ran   atomic.Int32
	)

	run := func() { group.Go(func() { ran.Add(1) }) }

	synctest.Test(t, func(*testing.T) { run() })
	group.Wait()
	run()
	group.Wait()
	synctest.Test(t, func(*testing.T) {
		run()
		group.Wait()
	})

	if got := ran.Load(); got != 3 {
		t.Errorf("ran %d times, want 3", got)
	}
}

// Tests run in parallel, so a group may be used in a bubble and outside of it at
// the same time.
func TestGroup_UsedWhileABubbleUsesIt(t *testing.T) {
	t.Parallel()

	var group service.Group

	started, release := make(chan struct{}), make(chan struct{})

	go func() {
		<-started
		group.Go(func() {})
		close(release)
	}()

	synctest.Test(t, func(*testing.T) {
		group.Go(func() { <-release })
		close(started)
		<-release
	})
	group.Wait()
}
