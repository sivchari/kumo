package eventbridge

import "context"

// follow returns a context that ends when parent does, with a channel of its
// own. A delivery waits on such a context made by itself: the storage and its
// contexts live as long as the process, and the clock of a testing/synctest
// bubble does not advance while a goroutine of the bubble waits for a channel
// made outside of it. The caller must call the returned cancel function.
func follow(parent context.Context) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(context.Background())
	unregister := context.AfterFunc(parent, cancel)

	// AfterFunc cancels on a goroutine of its own, which is late for a parent
	// that has ended already.
	if parent.Err() != nil {
		cancel()
	}

	return ctx, func() {
		unregister()
		cancel()
	}
}
