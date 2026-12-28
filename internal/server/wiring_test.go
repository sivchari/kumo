package server

import (
	"testing"

	"github.com/sivchari/kumo/internal/service/sns"
)

// The services live as long as the process and are shared by every server, so
// what an earlier server left running may still use what connects them when
// another one is made. Without the race detector this proves nothing.
//
// Not parallel: it uses the global services.
func TestNew_WhileTheServicesAreInUse(t *testing.T) {
	first := New(DefaultConfig())

	svc, ok := lookupService[*sns.Service](first.registry, "sns")
	if !ok {
		t.Fatal("sns is not registered")
	}

	storage := svc.Storage()

	topic, err := storage.CreateTopic(t.Context(), "in-use-while-wiring", nil, nil)
	if err != nil {
		t.Fatalf("CreateTopic: %v", err)
	}

	t.Cleanup(func() {
		if err := storage.DeleteTopic(t.Context(), topic.ARN); err != nil {
			t.Errorf("DeleteTopic: %v", err)
		}
	})

	// The queue does not exist: the delivery only has to read the publisher.
	const queueARN = "arn:aws:sqs:us-east-1:000000000000:in-use-while-wiring"
	if _, err := storage.Subscribe(t.Context(), topic.ARN, "sqs", queueARN, nil); err != nil {
		t.Fatalf("Subscribe: %v", err)
	}

	publishing := make(chan struct{})
	wired := make(chan struct{})
	published := make(chan error, 1)

	go func() {
		for first := true; ; first = false {
			_, err := storage.Publish(t.Context(), topic.ARN, "message", "", "", "", "", nil)

			if first {
				close(publishing)
			}

			select {
			case <-wired:
				published <- err

				return
			default:
			}
		}
	}()

	<-publishing
	New(DefaultConfig())
	close(wired)

	if err := <-published; err != nil {
		t.Errorf("Publish: %v", err)
	}
}
