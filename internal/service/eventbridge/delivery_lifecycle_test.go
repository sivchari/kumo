package eventbridge

import (
	"context"
	"log/slog"
	"net/http"
	"testing"
	"testing/synctest"
	"time"
)

func TestDelivery_StopsWhenConfigurationIsRemoved(t *testing.T) {
	t.Parallel()

	name, ctx := "removal", context.Background()
	tests := []struct {
		remove func(s *MemoryStorage) error
		name   string
	}{
		{name: "RemoveTargets", remove: func(s *MemoryStorage) error {
			_, err := s.RemoveTargets(ctx, name, name, []string{testTargetID1}, false)

			return err
		}},
		{name: "PutTargets with another ARN", remove: func(s *MemoryStorage) error {
			_, err := s.PutTargets(ctx, name, name, []TargetInput{{ID: testTargetID1, Arn: testSNSTopicARN}})

			return err
		}},
		{name: "DeleteEventBus", remove: func(s *MemoryStorage) error { return s.DeleteEventBus(ctx, name) }},
		{name: "DeleteApiDestination", remove: func(s *MemoryStorage) error { return s.DeleteAPIDestination(ctx, name) }},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				s := NewMemoryStorage()
				s.logger = slog.New(slog.DiscardHandler)
				log := &sendLog{status: http.StatusInternalServerError}
				s.destinationClient = log.client()

				putBusDestinationRule(t, s, name, "http://endpoint.test/"+name)

				entry := PutEventsRequestEntry{EventBusName: name, Source: name, DetailType: testDetailTypeOrder, Detail: `{}`}
				if _, err := s.PutEvents(ctx, []PutEventsRequestEntry{entry}); err != nil {
					t.Fatalf("PutEvents: %v", err)
				}

				time.Sleep(time.Second)
				synctest.Wait()

				if err := tt.remove(s); err != nil {
					t.Fatalf("%s: %v", tt.name, err)
				}

				before := len(log.times("/" + name))
				if before < 2 {
					t.Fatalf("requests before removal = %d, want retries", before)
				}

				s.deliveries.Wait()

				if after := len(log.times("/" + name)); after != before {
					t.Errorf("requests after removal = %d, want none", after-before)
				}
			})
		})
	}
}

func TestDelivery_RetriesFollowAnUpdatedDestination(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		const name = "moved"

		s := NewMemoryStorage()
		s.logger = slog.New(slog.DiscardHandler)
		log := &sendLog{status: http.StatusInternalServerError}
		s.destinationClient = log.client()

		putBusDestinationRule(t, s, name, "http://endpoint.test/old")

		entry := PutEventsRequestEntry{EventBusName: name, Source: name, DetailType: testDetailTypeOrder, Detail: `{}`}
		if _, err := s.PutEvents(t.Context(), []PutEventsRequestEntry{entry}); err != nil {
			t.Fatalf("PutEvents: %v", err)
		}

		time.Sleep(time.Second)
		synctest.Wait()

		update := &UpdateAPIDestinationRequest{Name: name, InvocationEndpoint: "http://endpoint.test/new"}
		if _, err := s.UpdateAPIDestination(t.Context(), update); err != nil {
			t.Fatalf("UpdateAPIDestination: %v", err)
		}

		before := len(log.times("/old"))

		s.deliveries.Wait()

		if old, moved := len(log.times("/old")), len(log.times("/new")); old != before || moved == 0 {
			t.Errorf("requests after the update = %d old and %d new, want only new ones", old-before, moved)
		}
	})
}

// putBusDestinationRule creates an event bus, an API destination for endpoint
// and a rule between them, all called name.
func putBusDestinationRule(t *testing.T, s *MemoryStorage, name, endpoint string) {
	t.Helper()

	ctx := context.Background()

	if _, err := s.CreateEventBus(ctx, &CreateEventBusRequest{Name: name}); err != nil {
		t.Fatalf("CreateEventBus: %v", err)
	}

	dest, err := s.CreateAPIDestination(ctx, &CreateAPIDestinationRequest{
		Name: name, ConnectionArn: testConnection(t, s, name), InvocationEndpoint: endpoint, HTTPMethod: http.MethodPost,
	})
	if err != nil {
		t.Fatalf("CreateAPIDestination: %v", err)
	}

	pattern := `{"source":["` + name + `"]}`
	if _, err := s.PutRule(ctx, &PutRuleRequest{Name: name, EventBusName: name, EventPattern: pattern}); err != nil {
		t.Fatalf("PutRule: %v", err)
	}

	if _, err := s.PutTargets(ctx, name, name, []TargetInput{{ID: testTargetID1, Arn: dest.Arn}}); err != nil {
		t.Fatalf("PutTargets: %v", err)
	}
}

// stubbornPublisher publishes only when its gate opens, whatever happens to
// the context.
type stubbornPublisher struct {
	gate chan struct{}
}

func (p *stubbornPublisher) Publish(context.Context, string, string) error {
	<-p.gate

	return nil
}

func TestClose_WaitsForDeliveries(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		// releaseAfter is when the delivery in progress returns.
		releaseAfter time.Duration
		want         time.Duration
	}{
		{name: "until they return", releaseAfter: time.Second / 2, want: time.Second / 2},
		// The wait is part of the server's time to stop, in which docker stop
		// gives it ten seconds.
		{name: "for a second at most", releaseAfter: time.Hour, want: time.Second},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				s := NewMemoryStorage()
				s.logger = slog.New(slog.DiscardHandler)

				publisher := &stubbornPublisher{gate: make(chan struct{})}
				s.SetSNSPublisher(publisher)

				putThrottleRule(t, s, "close", nil, testSNSTopicARN)
				putManyEvents(t, s, "close", 1)
				synctest.Wait()

				time.AfterFunc(tt.releaseAfter, func() { close(publisher.gate) })

				start := time.Now()

				if err := s.Close(); err != nil {
					t.Fatalf("Close: %v", err)
				}

				if waited := time.Since(start); waited != tt.want {
					t.Errorf("Close took %s, want %s", waited, tt.want)
				}

				s.deliveries.Wait()
			})
		})
	}
}
