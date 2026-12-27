package secretsmanager

import (
	"testing"
	"testing/synctest"
	"time"
)

// The wait is part of the server's time to stop, in which docker stop gives it
// ten seconds.
func TestService_CloseGivesUpAfterASecond(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		s := New(NewMemoryStorage(""), "")
		s.wg.Add(1)

		start := time.Now()

		if err := s.Close(); err != nil {
			t.Fatalf("Close() error = %v", err)
		}

		if elapsed := time.Since(start); elapsed != time.Second {
			t.Errorf("gave up after %s, want 1s", elapsed)
		}

		s.wg.Done()
		synctest.Wait()
	})
}
