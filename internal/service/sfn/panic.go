package sfn

import (
	"context"
	"fmt"
	"log/slog"
	"runtime/debug"
	"sync"
)

// statePanic is a panic raised while running a state, with the stack of the
// goroutine that raised it.
type statePanic struct {
	value any
	stack []byte
}

// asStatePanic wraps a recovered value, keeping the original stack of one that
// already crossed goroutines. It must be called while the panic unwinds.
func asStatePanic(recovered any) *statePanic {
	if p, ok := recovered.(*statePanic); ok {
		return p
	}

	return &statePanic{value: recovered, stack: debug.Stack()}
}

func (p *statePanic) log(msg string, attrs ...any) {
	slog.Error(msg, append(attrs, "panic", p.value, "stack", string(p.stack))...)
}

// panicRelay hands the panic of a Map or Parallel goroutine to the goroutine
// waiting for it, so that it fails the execution instead of ending the
// process. Raising it again, rather than returning an error, keeps Retry,
// Catch and tolerated failures from handling it, as for any States.Runtime.
type panicRelay struct {
	mu    sync.Mutex
	first *statePanic
}

// capture records the panic of the calling goroutine and cancels its
// siblings. It must be deferred directly.
func (r *panicRelay) capture(cancel context.CancelFunc) {
	recovered := recover()
	if recovered == nil {
		return
	}

	p := asStatePanic(recovered)

	r.mu.Lock()
	defer r.mu.Unlock()

	if r.first != nil {
		p.log("sfn: another state panicked in the same fan-out")

		return
	}

	r.first = p

	cancel()
}

// repanic raises the captured panic, if any. Every goroutine must be done.
func (r *panicRelay) repanic() {
	if r.first != nil {
		panic(r.first)
	}
}

// recoverExecution fails ed with States.Runtime when its goroutine panics. It
// must be deferred directly.
func (s *MemoryStorage) recoverExecution(ed *ExecutionData, lastEventID int64) {
	recovered := recover()
	if recovered == nil {
		return
	}

	p := asStatePanic(recovered)
	p.log("sfn: execution panicked", "executionArn", ed.Execution.ExecutionArn)
	s.failExecution(ed, lastEventID, errorStatesRuntime, fmt.Sprintf("kumo internal error: %v", p.value))
}
