package sfn

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"time"
)

// mapUnitResult is one mapUnit's outcome: output is nil when err is set.
type mapUnitResult struct {
	output  json.RawMessage
	err     error
	started time.Time
	stopped time.Time
}

// mapUnitRunner holds the state shared by every goroutine started for one
// Map state's units, so runMapUnit does not need a long parameter list.
type mapUnitRunner struct {
	e         *executionEngine
	processor *stateMachineDefinition
	units     []mapUnit
	results   []mapUnitResult
	tolerant  bool
	cancel    context.CancelFunc
	sem       chan struct{}

	once     sync.Once
	firstErr error
}

// runMapUnits executes the processor once per unit, honoring MaxConcurrency
// (0/negative = unlimited). Non-tolerant: the first failure cancels the rest
// and returns immediately (matches AWS Inline-mode Map). Tolerant: every
// unit runs to completion; the caller checks the aggregate failure count.
func runMapUnits(ctx context.Context, e *executionEngine, processor *stateMachineDefinition, units []mapUnit, maxConcurrency int, tolerant bool, cancel context.CancelFunc) ([]mapUnitResult, error) {
	r := &mapUnitRunner{
		e:         e,
		processor: processor,
		units:     units,
		results:   make([]mapUnitResult, len(units)),
		tolerant:  tolerant,
		cancel:    cancel,
	}

	if maxConcurrency > 0 {
		r.sem = make(chan struct{}, maxConcurrency)
	}

	var (
		wg     sync.WaitGroup
		panics panicRelay
	)

	for i := range units {
		wg.Go(func() {
			defer panics.capture(r.cancel)

			r.runOne(ctx, i)
		})
	}

	wg.Wait()
	panics.repanic()

	if !r.tolerant && r.firstErr != nil {
		return nil, r.firstErr
	}

	// A caller that gave up, as an execution past its TimeoutSeconds does,
	// leaves units failed or never started, which no tolerance turns into
	// results.
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("map items: %w", err)
	}

	return r.results, nil
}

// runOne runs a single unit, recording its result and, for the
// non-tolerant fast-fail path, canceling the remaining units on the first
// failure.
func (r *mapUnitRunner) runOne(ctx context.Context, i int) {
	if r.sem != nil {
		select {
		case r.sem <- struct{}{}:
			defer func() { <-r.sem }()
		case <-ctx.Done():
			// The run was canceled before this queued unit got a slot;
			// skip it rather than starting work whose result will be
			// discarded.
			return
		}
	}

	trail := historyTrailFrom(ctx).startIteration(i)

	r.results[i].started = time.Now()

	out, err := r.e.execute(withHistoryTrail(ctx, trail), r.processor, r.units[i].input)

	r.results[i].stopped = time.Now()

	trail.endIteration(i, err != nil, ctx.Err() != nil)

	if err != nil {
		r.results[i].err = fmt.Errorf("item %d: %w", i, err)

		if !r.tolerant {
			r.once.Do(func() {
				r.firstErr = r.results[i].err

				r.cancel()
			})
		}

		return
	}

	r.results[i].output = json.RawMessage(out)
}
