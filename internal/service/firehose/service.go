// Package firehose provides a mock implementation of Amazon Data Firehose.
package firehose

import (
	"context"
	"fmt"
	"io"
	"os"
	"sync"

	"github.com/sivchari/kumo/internal/service"
)

// Compile-time interface checks.
var (
	_ io.Closer             = (*Service)(nil)
	_ service.Starter       = (*Service)(nil)
	_ service.StagedDrainer = (*Service)(nil)
)

// Service is the Firehose service.
type Service struct {
	storage Storage

	mu      sync.Mutex
	targets *Targets
	cancel  context.CancelFunc
	running sync.WaitGroup
}

// deliverer is a storage that delivers what it holds.
type deliverer interface {
	Run(ctx context.Context, to Targets)
}

// New creates a new Firehose service.
func New(storage Storage) *Service {
	return &Service{
		storage: storage,
	}
}

// Name returns the service name.
func (s *Service) Name() string {
	return "firehose"
}

// TargetPrefix returns the X-Amz-Target prefix.
func (s *Service) TargetPrefix() string {
	return "Firehose_20150804"
}

// JSONProtocol marks this service as using AWS JSON protocol.
func (s *Service) JSONProtocol() {}

// Storage returns the storage, through which other services of kumo put records.
func (s *Service) Storage() Storage {
	return s.storage
}

// SetTargets gives the delivery streams what they deliver to. Without it the
// records are only stored.
func (s *Service) SetTargets(to Targets) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.targets = &to
}

// Start begins to deliver records.
func (s *Service) Start() {
	s.mu.Lock()
	defer s.mu.Unlock()

	storage, ok := s.storage.(deliverer)
	if !ok || s.targets == nil || s.cancel != nil {
		return
	}

	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel

	to := *s.targets

	s.running.Go(func() { storage.Run(ctx, to) })
}

// Stop ends the delivery. What is not delivered yet stays stored.
func (s *Service) Stop() {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.cancel != nil {
		s.cancel()
		s.cancel = nil
	}
}

// DrainStage drains Firehose with the services that pass on what others send
// them.
func (s *Service) DrainStage() service.DrainStage { return service.DrainRouters }

// Drain waits for the deliveries that are under way when Stop is called.
func (s *Service) Drain(ctx context.Context) error {
	if err := service.WaitContext(ctx, &s.running); err != nil {
		return fmt.Errorf("deliveries did not finish: %w", err)
	}

	return nil
}

// RegisterRoutes registers routes for the service.
func (s *Service) RegisterRoutes(_ service.Router) {
	// Firehose uses AWS JSON 1.1 protocol with X-Amz-Target header.
	// Routes are dispatched by the server based on X-Amz-Target.
}

// Close ends the delivery, and saves the storage state if persistence is
// enabled.
func (s *Service) Close() error {
	s.Stop()
	s.running.Wait()

	if c, ok := s.storage.(io.Closer); ok {
		if err := c.Close(); err != nil {
			return fmt.Errorf("failed to close storage: %w", err)
		}
	}

	return nil
}

func init() {
	var opts []Option
	if dir := os.Getenv("KUMO_DATA_DIR"); dir != "" {
		opts = append(opts, WithDataDir(dir))
	}

	service.Register(New(NewMemoryStorage(opts...)))
}

// Meta returns the service's documentation metadata.
func (s *Service) Meta() service.Meta {
	return service.Meta{
		Display:     "Firehose",
		Category:    "Messaging & Integration",
		Description: "Data delivery",
	}
}
