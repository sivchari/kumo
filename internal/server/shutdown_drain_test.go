package server

import (
	"context"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/sivchari/kumo/internal/service"
)

// drainingService records when the server drains and closes it.
type drainingService struct {
	closingService

	drain func(context.Context)
}

func (s *drainingService) Drain(ctx context.Context) error {
	s.drain(ctx)

	return nil
}

// stagedService is a drainingService with a stage of its own.
type stagedService struct {
	drainingService
	stage service.DrainStage
}

func (s *stagedService) DrainStage() service.DrainStage { return s.stage }

// drainTimes is when a drain began and how long it was given.
type drainTimes struct {
	after, given time.Duration
}

// What an earlier stage still sends may not reach a service whose drain has
// begun, and a stage that does not end may not use up the time of the next.
func TestShutdown_DrainsInStages(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		stages := []service.DrainStage{service.DrainSenders, service.DrainRouters, service.DrainReceivers, service.DrainApart}
		got := make([]drainTimes, len(stages))
		registry := service.NewRegistry()

		for i, stage := range stages {
			registry.Register(&stagedService{
				stage: stage,
				drainingService: drainingService{
					closingService: closingService{name: strconv.Itoa(i), close: func() {}},
					drain: func(ctx context.Context) {
						deadline, _ := ctx.Deadline()
						got[i] = drainTimes{after: time.Since(start), given: time.Until(deadline)}

						<-ctx.Done()
					},
				},
			})
		}

		srv := &Server{
			registry: registry,
			logger:   slog.New(slog.DiscardHandler),
			server:   &http.Server{ReadHeaderTimeout: time.Second},
		}

		if err := shutdown(t, srv); err != nil {
			t.Fatalf("Shutdown() error = %v", err)
		}

		want := []drainTimes{
			{after: 0, given: 2 * time.Second},
			{after: 2 * time.Second, given: 1500 * time.Millisecond},
			{after: 3500 * time.Millisecond, given: 1500 * time.Millisecond},
			{after: 0, given: 5 * time.Second},
		}
		if !slices.Equal(got, want) {
			t.Errorf("drains = %v, want %v", got, want)
		}
	})
}

// docker stop kills a container after ten seconds, so work that does not end may
// not keep the services from closing.
func TestShutdown_BoundsTheDrain(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		var closedAfter time.Duration

		start := time.Now()
		registry := service.NewRegistry()
		registry.Register(&drainingService{
			closingService: closingService{name: "stuck", close: func() { closedAfter = time.Since(start) }},
			drain:          func(ctx context.Context) { <-ctx.Done() },
		})

		srv := &Server{
			registry: registry,
			logger:   slog.New(slog.DiscardHandler),
			server:   &http.Server{ReadHeaderTimeout: time.Second},
		}

		if err := shutdown(t, srv); err != nil {
			t.Fatalf("Shutdown() error = %v", err)
		}

		if closedAfter != 2*time.Second {
			t.Errorf("closed after %s, want 2s", closedAfter)
		}
	})
}

// A service that is closed saves nothing more, so no background work may still
// be writing to it.
func TestShutdown_DrainsEveryServiceBeforeClosingAny(t *testing.T) {
	t.Parallel()

	var (
		mu    sync.Mutex
		steps []string
	)

	record := func(step string) {
		mu.Lock()
		defer mu.Unlock()

		steps = append(steps, step)
	}

	const drained, closed = "drain", "close"

	registry := service.NewRegistry()

	for _, name := range []string{"a", "b", "c"} {
		registry.Register(&drainingService{
			closingService: closingService{name: name, close: func() { record(closed) }},
			drain:          func(context.Context) { record(drained) },
		})
	}

	srv := &Server{
		registry: registry,
		logger:   slog.New(slog.DiscardHandler),
		server:   &http.Server{ReadHeaderTimeout: time.Second},
	}

	if err := srv.Shutdown(context.WithoutCancel(t.Context())); err != nil {
		t.Fatalf("Shutdown() error = %v", err)
	}

	want := []string{drained, drained, drained, closed, closed, closed}
	if !slices.Equal(steps, want) {
		t.Errorf("steps = %q, want %q", steps, want)
	}
}
