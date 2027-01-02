package ecs

import (
	"fmt"
	"io"
	"os"
	"sync"

	"github.com/sivchari/kumo/internal/service"
)

// Compile-time check that Service implements io.Closer.
var _ io.Closer = (*Service)(nil)

func init() {
	var opts []Option
	if dir := os.Getenv("KUMO_DATA_DIR"); dir != "" {
		opts = append(opts, WithDataDir(dir))
	}

	service.Register(New(NewMemoryStorage(opts...)))
}

// Service implements the ECS service.
type Service struct {
	storage Storage
	network Network
	targets LoadBalancing
	// scheduling serializes the changes of services and of their tasks.
	scheduling sync.Mutex
}

// New creates a new ECS service.
func New(storage Storage) *Service {
	return &Service{
		storage: storage,
	}
}

// Name returns the service name.
func (s *Service) Name() string {
	return "ecs"
}

// RegisterRoutes registers the ECS routes.
// Note: ECS uses AWS JSON 1.1 protocol via the JSONProtocolService interface,
// so no direct routes are registered here.
func (s *Service) RegisterRoutes(_ service.Router) {
	// No routes to register - ECS uses JSON protocol dispatcher
}

// TargetPrefix returns the X-Amz-Target header prefix for ECS.
func (s *Service) TargetPrefix() string {
	return "AmazonEC2ContainerServiceV20141113"
}

// JSONProtocol is a marker method that indicates ECS uses AWS JSON 1.1 protocol.
func (s *Service) JSONProtocol() {}

// Close saves the storage state if persistence is enabled.
func (s *Service) Close() error {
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
		Display:     "ECS",
		Category:    "Container",
		Description: "Container orchestration",
	}
}
