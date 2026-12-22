package secretsmanager

import "time"

// timerUntil returns a channel that receives once the wall clock reaches at.
func timerUntil(at time.Time) <-chan time.Time {
	return time.After(time.Until(at))
}

// Start runs the rotation scheduler until Close. The server calls it once it is
// listening, because a rotation invokes its function through kumo's own Lambda
// endpoint. Repeated calls and calls after Close do nothing.
func (s *Service) Start() {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.closed || s.scheduling {
		return
	}

	s.scheduling = true
	s.wg.Go(s.runScheduler)
}

// runScheduler sleeps until the earliest scheduled rotation is due, re-planning
// whenever a secret changes. Rotations that fell due while kumo was not running
// start at once, a single time each.
func (s *Service) runScheduler() {
	for {
		var due <-chan time.Time

		if at, ok := s.storage.NextRotationTime(); ok {
			due = s.waitUntil(at)
		}

		select {
		case <-s.ctx.Done():
			return
		case <-s.storage.Changes():
		case <-due:
			s.startDueRotations()
		}
	}
}

// startDueRotations runs the rotations that are due, leaving alone secrets
// whose rotation is still running.
func (s *Service) startDueRotations() {
	// Held while the rotations are prepared, so that CancelRotateSecret cannot
	// miss one that is not registered yet.
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.closed {
		return
	}

	for _, run := range s.storage.BeginDueRotations() {
		if _, running := s.jobs[run.SecretARN]; !running {
			s.launchRotationLocked(run)
		}
	}
}
