package eventbridge

import (
	"context"
	"fmt"

	"github.com/sivchari/kumo/internal/service"
)

var (
	_ service.StagedDrainer = (*Service)(nil)
	_ service.Drainer       = (*MemoryStorage)(nil)
)

// DrainStage drains EventBridge after the services that put events while they
// drain.
func (s *Service) DrainStage() service.DrainStage { return service.DrainRouters }

// Drain waits for the background work of the storage, if it has any.
func (s *Service) Drain(ctx context.Context) error {
	if d, ok := s.storage.(service.Drainer); ok {
		if err := d.Drain(ctx); err != nil {
			return fmt.Errorf("failed to drain storage: %w", err)
		}
	}

	return nil
}

// Drain waits for the deliveries under way, which may write to other services.
// A retry can be a day away, so a delivery that would wait for one is given up,
// as on Close. Those still under way or queued when ctx ends are cancelled.
func (s *MemoryStorage) Drain(ctx context.Context) error {
	s.stopRetries()

	if err := service.WaitContext(ctx, s.deliveries.Running()); err != nil {
		s.deliveryCancel()

		return fmt.Errorf("deliveries did not finish: %w", err)
	}

	return nil
}
