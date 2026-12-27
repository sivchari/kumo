package server

import (
	"context"
	"log/slog"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sivchari/kumo/internal/service"
)

// closingService runs close when the server closes it.
type closingService struct {
	name  string
	close func()
}

func (s *closingService) Name() string { return s.name }

func (s *closingService) RegisterRoutes(service.Router) {}

func (s *closingService) Close() error {
	s.close()

	return nil
}

func TestShutdown_PanickingCloseDoesNotStopTheOthers(t *testing.T) {
	t.Parallel()

	var closed atomic.Int32

	registry := service.NewRegistry()
	registry.Register(&closingService{name: "panicking", close: func() { panic("close bug") }})

	for _, name := range []string{"a", "b", "c"} {
		registry.Register(&closingService{name: name, close: func() { closed.Add(1) }})
	}

	srv := &Server{
		registry: registry,
		logger:   slog.New(slog.DiscardHandler),
		server:   &http.Server{ReadHeaderTimeout: time.Second},
	}

	// The panicking service has saved nothing.
	if err := srv.Shutdown(context.WithoutCancel(t.Context())); err == nil {
		t.Error("Shutdown() succeeded, want the panic as an error")
	}

	if got := closed.Load(); got != 3 {
		t.Errorf("closed = %d services beside the panicking one, want 3", got)
	}
}
