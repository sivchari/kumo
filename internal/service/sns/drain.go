package sns

import (
	"context"
	"fmt"

	"github.com/sivchari/kumo/internal/service"
)

var (
	_ service.StagedDrainer = (*Service)(nil)
	_ service.Drainer       = (*MemoryStorage)(nil)
)

// DrainStage drains SNS after the services that publish to topics while they
// drain.
func (s *Service) DrainStage() service.DrainStage { return service.DrainReceivers }

// Drain waits for the background work of the storage, if it has any.
func (s *Service) Drain(ctx context.Context) error {
	if d, ok := s.storage.(service.Drainer); ok {
		if err := d.Drain(ctx); err != nil {
			return fmt.Errorf("failed to drain storage: %w", err)
		}
	}

	return nil
}

// Drain waits for the messages queued for http and https endpoints, retrying
// those that fail until shortly before the deadline of ctx. What it gives up is
// moved to the dead-letter queue of the subscription, if it has one. Close logs
// what was not sent and has none.
func (m *MemoryStorage) Drain(ctx context.Context) error {
	return m.http.flush(ctx)
}
