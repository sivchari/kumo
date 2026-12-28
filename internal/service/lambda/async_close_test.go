package lambda

import (
	"testing"
	"testing/synctest"
	"time"
)

// The wait is part of the server's time to stop, in which docker stop gives it
// ten seconds.
func TestAsyncDispatcherClose_GivesUpAfterASecond(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		d := newAsyncDispatcher()
		stuck := make(chan struct{})

		d.drains.Go(func() { <-stuck })

		start := time.Now()

		d.close()

		if elapsed := time.Since(start); elapsed != time.Second {
			t.Errorf("gave up after %s, want 1s", elapsed)
		}

		close(stuck)
		synctest.Wait()
	})
}
