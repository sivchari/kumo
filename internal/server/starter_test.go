package server

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"strconv"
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

// newIsolatedServer returns a server that holds svc only. New would register
// the process-wide service singletons, which Shutdown closes for good.
func newIsolatedServer(svc service.Service) *Server {
	logger := slog.New(slog.DiscardHandler)
	registry := service.NewRegistry()
	registry.Register(svc)

	return &Server{
		config:   Config{Host: "127.0.0.1", Port: 0},
		router:   NewRouter(logger),
		registry: registry,
		logger:   logger,
	}
}

// Not parallel: a listening server publishes its address process-wide.
func TestServerStart_StartsServicesOnceListening(t *testing.T) {
	t.Cleanup(func() {
		host, port := service.EnvListenAddress()
		if err := service.SetListenAddress(net.JoinHostPort(host, strconv.Itoa(port))); err != nil {
			t.Error(err)
		}
	})

	svc := &starterService{}
	srv := newIsolatedServer(svc)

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
