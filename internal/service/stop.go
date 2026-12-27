package service

import "context"

// stopKey is the context key of the context that WithStop stores.
type stopKey struct{}

// WithStop returns a copy of ctx that carries stop, which ends when the server
// begins to stop.
func WithStop(ctx, stop context.Context) context.Context {
	return context.WithValue(ctx, stopKey{}, stop)
}

// WaitingContext returns the context under which a request waits for something
// to happen, such as a long poll. It ends when ctx ends, and also when the
// server begins to stop, so that the request is answered at once while others
// go on to finish. ctx.Err tells the two apart. The caller must call the
// returned cancel function.
func WaitingContext(ctx context.Context) (context.Context, context.CancelFunc) {
	waiting, cancel := context.WithCancel(ctx)

	stop, ok := ctx.Value(stopKey{}).(context.Context)
	if !ok {
		return waiting, cancel
	}

	unregister := context.AfterFunc(stop, cancel)

	return waiting, func() {
		unregister()
		cancel()
	}
}
