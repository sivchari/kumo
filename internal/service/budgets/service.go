// Package budgets provides AWS Budgets service emulation.
package budgets

import (
	"fmt"
	"io"
	"os"

	"github.com/sivchari/kumo/internal/service"
)

// serviceName is the registry name, snapshot name and SigV4 service name.
const serviceName = "budgets"

// targetPrefix is the X-Amz-Target prefix of the AWS Budgets JSON 1.1 API.
const targetPrefix = "AWSBudgetServiceGateway"

// Compile-time check that Service implements io.Closer.
var _ io.Closer = (*Service)(nil)

var (
	_ service.Service             = (*Service)(nil)
	_ service.JSONProtocolService = (*Service)(nil)
)

func init() {
	var opts []Option
	if dir := os.Getenv("KUMO_DATA_DIR"); dir != "" {
		opts = append(opts, WithDataDir(dir))
	}

	service.Register(New(NewMemoryStorage(opts...)))
}

// Service implements the AWS Budgets service.
type Service struct {
	storage Storage
	target  ActionTarget
	// executing is the single slot an execution holds while it runs.
	executing chan struct{}
}

// New creates a new AWS Budgets service.
func New(storage Storage) *Service {
	return &Service{storage: storage, executing: make(chan struct{}, 1)}
}

// Name returns the service name.
func (s *Service) Name() string {
	return serviceName
}

// TargetPrefix returns the X-Amz-Target prefix for the AWS JSON protocol.
func (s *Service) TargetPrefix() string {
	return targetPrefix
}

// JSONProtocol indicates this service uses the AWS JSON protocol.
func (s *Service) JSONProtocol() {}

// RegisterRoutes registers HTTP routes; Budgets is served entirely by the
// JSON protocol dispatcher.
func (s *Service) RegisterRoutes(_ service.Router) {}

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
		Display:     "Budgets",
		Category:    "Management & Configuration",
		Description: "Cost and usage budgets with alerts and actions",
	}
}
