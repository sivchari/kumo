package server

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"slices"
	"strconv"
	"testing"

	"github.com/sivchari/kumo/internal/service"
)

// starterService records the order in which the server drives it.
type starterService struct {
	calls []string
}

func (s *starterService) Name() string { return "starter-test" }

func (s *starterService) RegisterRoutes(service.Router) {}

func (s *starterService) Start() { s.calls = append(s.calls, "Start") }

func (s *starterService) Stop() { s.calls = append(s.calls, "Stop") }

func (s *starterService) Close() error {
	s.calls = append(s.calls, "Close")

	return nil
}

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

	if !slices.Equal(svc.calls, []string{"Start"}) {
		t.Errorf("calls = %v by the time the server was ready, want Start", svc.calls)
	}

	if err := srv.Shutdown(context.WithoutCancel(t.Context())); err != nil {
		t.Fatal(err)
	}

	if err := <-served; err != nil && !errors.Is(err, http.ErrServerClosed) {
		t.Errorf("Start returned %v", err)
	}

	if want := []string{"Start", "Stop", "Close"}; !slices.Equal(svc.calls, want) {
		t.Errorf("calls = %v, want %v", svc.calls, want)
	}
}
