package server

import (
	"context"
	"log/slog"
	"net/http"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/sivchari/kumo/internal/service"
)

// drainingService records when the server drains and closes it.
type drainingService struct {
	closingService

	drain func()
}

func (s *drainingService) Drain(context.Context) error {
	s.drain()

	return nil
}

// A service that is closed saves nothing more, so no background work may still
// be writing to it.
func TestShutdown_DrainsEveryServiceBeforeClosingAny(t *testing.T) {
	t.Parallel()

	var (
		mu    sync.Mutex
		steps []string
	)

	record := func(step string) func() {
		return func() {
			mu.Lock()
			defer mu.Unlock()

			steps = append(steps, step)
		}
	}

	const drained, closed = "drain", "close"

	registry := service.NewRegistry()

	for _, name := range []string{"a", "b", "c"} {
		registry.Register(&drainingService{
			closingService: closingService{name: name, close: record(closed)},
			drain:          record(drained),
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
