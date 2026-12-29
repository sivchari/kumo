package eventbridge

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

// heldSNSPublisher holds every Publish until release is closed.
type heldSNSPublisher struct{ release chan struct{} }

func (p heldSNSPublisher) Publish(context.Context, string, string) error {
	<-p.release

	return nil
}

func TestDrain_WaitsForTheSendUnderWay(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		s := NewMemoryStorage()
		s.logger = slog.New(slog.DiscardHandler)
		release := make(chan struct{})
		s.SetSNSPublisher(heldSNSPublisher{release: release})

		if _, err := s.PutRule(t.Context(), &PutRuleRequest{Name: "held", EventPattern: `{"source":["held"]}`}); err != nil {
			t.Fatalf("PutRule: %v", err)
		}

		targets := []TargetInput{{ID: testTargetID1, Arn: testSNSTopicARN}}
		if _, err := s.PutTargets(t.Context(), "", "held", targets); err != nil {
			t.Fatalf("PutTargets: %v", err)
		}

		entry := PutEventsRequestEntry{Source: "held", DetailType: testDetailTypeOrder, Detail: `{}`}
		if _, err := s.PutEvents(t.Context(), []PutEventsRequestEntry{entry}); err != nil {
			t.Fatalf("PutEvents: %v", err)
		}

		synctest.Wait()

		short, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()

		// kumo drains through the service when it shuts down.
		svc := New(s)
		if err := svc.Drain(short); err == nil {
			t.Error("Drain with a send under way succeeded")
		}

		close(release)

		if err := svc.Drain(t.Context()); err != nil {
			t.Errorf("Drain: %v", err)
		}
	})
}

// The services that deliveries write to close once the drain has given up, so
// those still queued for a rate limit must not be sent.
func TestDrain_CancelsWhatItGivesUpOn(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		var logged strings.Builder

		s := NewMemoryStorage()
		s.logger = slog.New(slog.NewTextHandler(&logged, nil))
		log := &sendLog{status: http.StatusOK}
		s.destinationClient = log.client()

		putDestinationRule(t, s, "queued", "http://endpoint.test/queued", 1, nil)
		putManyEvents(t, s, "queued", 5)
		synctest.Wait()

		short, cancel := context.WithTimeout(t.Context(), 1500*time.Millisecond)
		defer cancel()

		if err := s.Drain(short); err == nil {
			t.Error("Drain with deliveries queued succeeded")
		}

		given := len(log.times("/queued"))

		// Returns once the deliveries have ended, however long that takes.
		s.deliveries.Wait()

		if sent := len(log.times("/queued")); sent != given {
			t.Errorf("requests after Drain gave up = %d, want none", sent-given)
		}

		// Each event that is given up is logged, or nothing tells it was lost.
		if lost := strings.Count(logged.String(), "gave up delivering event"); lost != 5-given {
			t.Errorf("events logged as given up = %d, want %d: %s", lost, 5-given, logged.String())
		}
	})
}

// A failing delivery may go on retrying for a day, which a shutdown cannot wait
// for.
func TestDrain_DoesNotWaitOutRetries(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		const name = "retrying"

		var logged strings.Builder

		s := NewMemoryStorage()
		s.logger = slog.New(slog.NewTextHandler(&logged, nil))
		log := &sendLog{status: http.StatusInternalServerError}
		s.destinationClient = log.client()

		putBusDestinationRule(t, s, name, "http://endpoint.test/"+name)

		entry := PutEventsRequestEntry{EventBusName: name, Source: name, DetailType: testDetailTypeOrder, Detail: `{}`}
		if _, err := s.PutEvents(t.Context(), []PutEventsRequestEntry{entry}); err != nil {
			t.Fatalf("PutEvents: %v", err)
		}

		synctest.Wait()

		start := time.Now()

		if err := s.Drain(t.Context()); err != nil {
			t.Fatalf("Drain: %v", err)
		}

		if waited := time.Since(start); waited != 0 {
			t.Errorf("Drain waited %s", waited)
		}

		// The retry that is given up is all that tells the event was lost.
		for _, want := range []string{"target=arn:aws:events:", "errorCode=" + errorCodeErrorFromTarget} {
			if !strings.Contains(logged.String(), want) {
				t.Errorf("log = %q, want %q in it", logged.String(), want)
			}
		}

		time.Sleep(time.Hour)
		synctest.Wait()

		if sent := len(log.times("/" + name)); sent != 1 {
			t.Errorf("requests = %d, want the first one only", sent)
		}
	})
}
