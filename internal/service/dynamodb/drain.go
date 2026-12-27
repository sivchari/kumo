package dynamodb

import (
	"context"
	"fmt"

	"github.com/sivchari/kumo/internal/service"
)

var (
	_ service.StagedDrainer = (*Service)(nil)
	_ service.Drainer       = (*MemoryStorage)(nil)
)

// DrainStage drains DynamoDB alongside the stages, with all of the time: its
// exports and imports reach the S3 storage only, which notifies no one of them.
func (s *Service) DrainStage() service.DrainStage { return service.DrainApart }

// Drain waits for the background work of the storage, if it has any.
func (s *Service) Drain(ctx context.Context) error {
	if d, ok := s.storage.(service.Drainer); ok {
		if err := d.Drain(ctx); err != nil {
			return fmt.Errorf("failed to drain storage: %w", err)
		}
	}

	return nil
}

// Drain waits for the running exports and imports, which write to other
// services. Those still running when ctx ends are failed as interrupted, as a
// restart would fail them.
func (m *MemoryStorage) Drain(ctx context.Context) error {
	err := service.WaitContext(ctx, &m.jobs)
	if err == nil {
		return nil
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	m.failInterruptedJobs()
	m.saveLocked()
	m.gaveUpJobs.Store(true)

	return fmt.Errorf("exports or imports did not finish: %w", err)
}
