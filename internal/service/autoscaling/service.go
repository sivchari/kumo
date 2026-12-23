// Package autoscaling provides Amazon EC2 Auto Scaling service emulation.
package autoscaling

import (
	"fmt"
	"io"
	"os"

	"github.com/sivchari/kumo/internal/service"
)

var (
	_ io.Closer                    = (*Service)(nil)
	_ service.QueryProtocolService = (*Service)(nil)
)

func init() {
	var opts []Option
	if dir := os.Getenv("KUMO_DATA_DIR"); dir != "" {
		opts = append(opts, WithDataDir(dir))
	}

	service.Register(New(NewMemoryStorage(opts...)))
}

// Service implements the Amazon EC2 Auto Scaling service.
type Service struct {
	storage       Storage
	compute       Compute
	loadBalancing LoadBalancing
	notifier      Notifier
}

// New creates a new Auto Scaling service. It needs SetDependencies before it
// can launch instances.
func New(storage Storage) *Service {
	return &Service{storage: storage, compute: unwired{}, loadBalancing: unwired{}, notifier: unwired{}}
}

// SetDependencies connects the service to EC2, Elastic Load Balancing and the
// notification targets. A nil argument leaves that dependency as it is.
func (s *Service) SetDependencies(compute Compute, loadBalancing LoadBalancing, notifier Notifier) {
	if compute != nil {
		s.compute = compute
	}

	if loadBalancing != nil {
		s.loadBalancing = loadBalancing
	}

	if notifier != nil {
		s.notifier = notifier
	}
}

// Name returns the service name.
func (s *Service) Name() string {
	return serviceName
}

// Meta returns the service's documentation metadata.
func (s *Service) Meta() service.Meta {
	return service.Meta{
		Display:     "EC2 Auto Scaling",
		Category:    "Compute",
		Description: "Auto Scaling groups that launch and terminate EC2 instances",
	}
}

// RegisterRoutes registers HTTP routes; Auto Scaling is served entirely by the
// Query protocol dispatcher.
func (s *Service) RegisterRoutes(_ service.Router) {}

// TargetPrefix returns the target prefix of the Query protocol API.
func (s *Service) TargetPrefix() string {
	return "AnyScaleFrontendService"
}

// ServiceIdentifier returns the service ID AWS SDKs send in their User-Agent.
func (s *Service) ServiceIdentifier() string {
	return serviceName
}

// QueryProtocol marks Auto Scaling as a Query protocol service.
func (s *Service) QueryProtocol() {}

// Close saves the storage state if persistence is enabled.
func (s *Service) Close() error {
	if c, ok := s.storage.(io.Closer); ok {
		if err := c.Close(); err != nil {
			return fmt.Errorf("failed to close storage: %w", err)
		}
	}

	return nil
}
