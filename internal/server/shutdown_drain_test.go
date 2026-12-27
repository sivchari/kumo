package server

import (
	"context"
	"log/slog"
	"net/http"
	"slices"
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

		ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
		defer cancel()

		if err := srv.Shutdown(ctx); err != nil {
			t.Fatalf("Shutdown() error = %v", err)
		}

		if closedAfter != 5*time.Second {
			t.Errorf("closed after %s, want 5s", closedAfter)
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
