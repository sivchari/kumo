package sqs

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/sivchari/kumo/internal/service"
)

func TestReceiveMessage_StopOfTheServer(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		// send is whether a message is in the queue already.
		send         bool
		wantMessages int
		wantElapsed  time.Duration
	}{
		{name: "a long poll is answered as if its wait had run out", wantElapsed: time.Second},
		{name: "a message that is there is still handed out", send: true, wantMessages: 1},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				s := NewMemoryStorage("http://localhost:4566")

				queue, err := s.CreateQueue(t.Context(), "stopping", nil, nil)
				if err != nil {
					t.Fatalf("CreateQueue() error = %v", err)
				}

				if tt.send {
					if _, err := s.SendMessage(t.Context(), queue.URL, "body", 0, nil, "", ""); err != nil {
						t.Fatalf("SendMessage() error = %v", err)
					}
				}

				stop, cancel := context.WithCancel(t.Context())
				defer cancel()

				time.AfterFunc(time.Second, cancel)

				wait := maxReceiveWaitSeconds
				start := time.Now()

				messages, err := s.ReceiveMessage(service.WithStop(t.Context(), stop), queue.URL, 1, 0, &wait)
				if err != nil {
					t.Fatalf("ReceiveMessage() error = %v", err)
				}

				if len(messages) != tt.wantMessages {
					t.Errorf("messages = %d, want %d", len(messages), tt.wantMessages)
				}

				if elapsed := time.Since(start); elapsed != tt.wantElapsed {
					t.Errorf("returned after %s, want %s", elapsed, tt.wantElapsed)
				}

				// Lets the timer run, so that it does not outlive the test.
				<-stop.Done()
			})
		})
	}
}
