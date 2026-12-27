package sfn

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/sivchari/kumo/internal/service"
)

func TestGetActivityTask_StopAnswersALongPoll(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		s := NewMemoryStorage()

		activity, err := s.CreateActivity(t.Context(), "stopping", nil)
		if err != nil {
			t.Fatalf("CreateActivity() error = %v", err)
		}

		stop, cancel := context.WithCancel(t.Context())
		defer cancel()

		time.AfterFunc(time.Second, cancel)

		start := time.Now()

		token, _, err := s.GetActivityTask(service.WithStop(t.Context(), stop), activity.ActivityArn, "")
		if err != nil || token != "" {
			t.Fatalf("GetActivityTask() = %q, %v, want no task", token, err)
		}

		if elapsed := time.Since(start); elapsed != time.Second {
			t.Errorf("returned after %s, want 1s", elapsed)
		}
	})
}

// The wait is part of the server's time to stop, in which docker stop gives it
// ten seconds.
func TestStopExecutions_GivesUpAfterASecond(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		s := NewMemoryStorage()
		s.running.Add(1)

		start := time.Now()

		s.stopExecutions()

		if elapsed := time.Since(start); elapsed != time.Second {
			t.Errorf("gave up after %s, want 1s", elapsed)
		}

		s.running.Done()
		synctest.Wait()
	})
}
