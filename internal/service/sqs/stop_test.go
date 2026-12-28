package sqs

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/sivchari/kumo/internal/service"
)

// A long poll held when the server stops is answered as if its wait had run out.
func TestReceiveMessage_StopOfTheServer(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		s := NewMemoryStorage("http://localhost:4566")
		queueURL := mustCreateQueue(t, s, "stopping", nil)

		stop, cancel := context.WithCancel(t.Context())
		defer cancel()

		time.AfterFunc(time.Second, cancel)

		wait := maxReceiveWaitSeconds
		start := time.Now()

		messages, err := s.ReceiveMessage(service.WithStop(t.Context(), stop), queueURL, 1, 0, &wait)
		if err != nil || len(messages) != 0 {
			t.Fatalf("ReceiveMessage() = %d messages, %v, want an empty answer", len(messages), err)
		}

		if elapsed := time.Since(start); elapsed != time.Second {
			t.Errorf("returned after %s, want 1s", elapsed)
		}

		// Lets the timer run, so that it does not outlive the test.
		<-stop.Done()
	})
}
