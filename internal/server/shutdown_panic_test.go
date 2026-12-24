package server

import (
	"context"
	"log/slog"
	"net/http"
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

	closed := 0
	registry := service.NewRegistry()
	// Several healthy services, so that some are closed after the panicking one
	// whatever order the registry lists them in.
	registry.Register(&closingService{name: "panicking", close: func() { panic("close bug") }})

	for _, name := range []string{"a", "b", "c"} {
		registry.Register(&closingService{name: name, close: func() { closed++ }})
	}

	srv := &Server{
		registry: registry,
		logger:   slog.New(slog.DiscardHandler),
		server:   &http.Server{ReadHeaderTimeout: time.Second},
	}

	if err := srv.Shutdown(context.WithoutCancel(t.Context())); err != nil {
		t.Fatalf("Shutdown() error = %v", err)
	}

	if closed != 3 {
		t.Errorf("closed = %d services beside the panicking one, want 3", closed)
	}
}
