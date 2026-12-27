package secretsmanager

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"sync"
	"time"

	"github.com/sivchari/kumo/internal/service"
)

// Compile-time interface checks.
var (
	_ io.Closer       = (*Service)(nil)
	_ service.Starter = (*Service)(nil)
)

func init() {
	var opts []Option
	if dir := os.Getenv("KUMO_DATA_DIR"); dir != "" {
		opts = append(opts, WithDataDir(dir))
	}

	service.Register(New(NewMemoryStorage("", opts...), ""))
}

// Service implements the Secrets Manager service.
type Service struct {
	storage Storage
	baseURL string

	// ctx is cancelled by Stop and parents every background rotation.
	ctx    context.Context
	cancel context.CancelFunc

	// waitUntil times the rotation scheduler; tests replace it with a fake clock.
	waitUntil func(at time.Time) <-chan time.Time
	// finished wakes the scheduler when a rotation ends, since the secret may
	// be due again.
	finished chan struct{}

	mu         sync.Mutex
	invoker    LambdaInvoker
	jobs       map[string]*rotationJob // running rotations keyed by secret ARN
	scheduling bool
	closed     bool
	wg         sync.WaitGroup
}

// New creates a new Secrets Manager service.
func New(storage Storage, baseURL string) *Service {
	ctx, cancel := context.WithCancel(context.Background())

	return &Service{
		storage:   storage,
		baseURL:   baseURL,
		ctx:       ctx,
		cancel:    cancel,
		waitUntil: timerUntil,
		finished:  make(chan struct{}, 1),
		invoker:   newHTTPLambdaInvoker(),
		jobs:      make(map[string]*rotationJob),
	}
}

// Name returns the service name.
func (s *Service) Name() string {
	return "secretsmanager"
}

// RegisterRoutes registers the Secrets Manager routes.
// Note: Secrets Manager uses AWS JSON 1.1 protocol via the JSONProtocolService interface,
// so no direct routes are registered here.
func (s *Service) RegisterRoutes(_ service.Router) {
	// No routes to register - Secrets Manager uses JSON protocol dispatcher
}

// TargetPrefix returns the X-Amz-Target header prefix for Secrets Manager.
func (s *Service) TargetPrefix() string {
	return "secretsmanager"
}

// JSONProtocol is a marker method that indicates Secrets Manager uses AWS JSON 1.1 protocol.
func (s *Service) JSONProtocol() {}

// Stop ends the rotation scheduler and cancels running rotations without
// waiting for them. A scheduled rotation cut short this way has not failed, so
// it stays due and runs again after a restart.
func (s *Service) Stop() {
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()

	s.cancel()
}

// Close stops the rotation scheduler and background rotations, and saves the
// storage state if persistence is enabled. A rotation that does not stop within
// service.CloseTimeout does not hold up the save.
func (s *Service) Close() error {
	s.Stop()

	ctx, cancel := context.WithTimeout(context.Background(), service.CloseTimeout)
	defer cancel()

	if err := service.WaitContext(ctx, &s.wg); err != nil {
		slog.Warn("secretsmanager: rotations did not stop in time", "error", err)
	}

	if c, ok := s.storage.(io.Closer); ok {
		if err := c.Close(); err != nil {
			return fmt.Errorf("failed to close storage: %w", err)
		}
	}

	return nil
}

// Meta returns the service's documentation metadata.
func (s *Service) Meta() service.Meta {
	return service.Meta{
		Display:     "Secrets Manager",
		Category:    "Security & Identity",
		Description: "Secret storage",
	}
}
