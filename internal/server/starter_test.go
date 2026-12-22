package server

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/sivchari/kumo/internal/service"
)

// starterService records whether the server started its background work.
type starterService struct {
	started bool
}

func (s *starterService) Name() string { return "starter-test" }

func (s *starterService) RegisterRoutes(service.Router) {}

func (s *starterService) Start() { s.started = true }

// Not parallel: a listening server publishes its address process-wide.
func TestServerStart_StartsServicesOnceListening(t *testing.T) {
	srv := New(Config{Host: "127.0.0.1", Port: 0, LogLevel: 100})
	svc := &starterService{}
	srv.RegisterService(svc)

	ready := make(chan struct{})
	served := make(chan error, 1)

	go func() { served <- srv.Start(ready) }()

	select {
	case <-ready:
	case err := <-served:
		t.Fatalf("Start: %v", err)
	}

	if !svc.started {
		t.Error("the service was not started by the time the server was ready")
	}

	if err := srv.Shutdown(context.WithoutCancel(t.Context())); err != nil {
		t.Fatal(err)
	}

	if err := <-served; err != nil && !errors.Is(err, http.ErrServerClosed) {
		t.Errorf("Start returned %v", err)
	}
}
