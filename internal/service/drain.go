package service

import (
	"context"
	"fmt"
	"sync"
)

// WaitContext waits for wg until ctx ends, and returns an error if ctx ended
// first.
func WaitContext(ctx context.Context, wg *sync.WaitGroup) error {
	done := make(chan struct{})

	go func() {
		defer close(done)

		wg.Wait()
	}()

	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("background work is still running: %w", ctx.Err())
	}
}
