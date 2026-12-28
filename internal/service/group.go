package service

import "sync"

// Group runs goroutines and waits for them, as a sync.WaitGroup does, for an
// owner that lives as long as the process. The zero value is ready to use.
//
// A WaitGroup is tied to the testing/synctest bubble that adds to it, and adding
// to it from anywhere else is fatal. A Group only counts, so bubbles and the code
// outside of them may use it, also at the same time.
type Group struct {
	mu      sync.Mutex
	idle    sync.Cond
	running int
}

// Go runs f on a goroutine of the group.
func (g *Group) Go(f func()) {
	g.mu.Lock()
	defer g.mu.Unlock()

	g.running++

	go func() {
		defer g.ended()

		f()
	}()
}

// Wait waits until no goroutine of the group runs. Waiting inside a bubble for a
// goroutine started outside of it is fatal.
func (g *Group) Wait() {
	g.mu.Lock()
	defer g.mu.Unlock()

	g.idle.L = &g.mu

	for g.running > 0 {
		g.idle.Wait()
	}
}

// Running returns a WaitGroup of the caller's own, which is done once no
// goroutine of the group runs.
func (g *Group) Running() *sync.WaitGroup {
	wg := &sync.WaitGroup{}
	wg.Go(g.Wait)

	return wg
}

func (g *Group) ended() {
	g.mu.Lock()
	defer g.mu.Unlock()

	g.running--
	if g.running == 0 {
		g.idle.Broadcast()
	}
}
