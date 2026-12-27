package lambda

import (
	"context"
	"fmt"

	"github.com/sivchari/kumo/internal/service"
)

var _ service.StagedDrainer = (*Service)(nil)

// DrainStage drains Lambda after the services that invoke functions while they
// drain.
func (s *Service) DrainStage() service.DrainStage { return service.DrainReceivers }

// Drain waits for the asynchronous invocations that can still be delivered,
// those to an InvokeEndpoint. A Runtime API handler cannot reach kumo once the
// server has stopped listening, so its events are not waited for. Close logs
// what is left as lost.
func (s *Service) Drain(ctx context.Context) error {
	if err := s.async.await(ctx); err != nil {
		return fmt.Errorf("failed to drain the async queue: %w", err)
	}

	return nil
}
