package eventbridge

import (
	"errors"
	"slices"
	"time"

	"github.com/sivchari/kumo/internal/panics"
	"github.com/sivchari/kumo/internal/service"
)

// closeTimeout bounds how long Close waits for deliveries to stop.
const closeTimeout = service.CloseTimeout

// errDeliveryAbandoned is returned by a delivery check when the rule no longer
// has the target, so that the event is dropped.
var errDeliveryAbandoned = errors.New("eventbridge: target removed from rule")

// errEventExpired is returned by a delivery check when the event has passed the
// maximum age of the retry policy.
var errEventExpired = errors.New("eventbridge: event passed its maximum age")

// untilExpired extends check to reject the event once deadline has passed,
// which it may while waiting for the rate limit or a slot.
func untilExpired(check func() error, deadline time.Time) func() error {
	return func() error {
		if err := ask(check); err != nil {
			return err
		}

		if time.Now().After(deadline) {
			return errEventExpired
		}

		return nil
	}
}

// startDelivery delivers event to a target of rule in the background, unless
// kumo only records deliveries to that kind of target or is closing. Must be
// called under lock, which keeps a delivery from starting while Close waits.
func (s *MemoryStorage) startDelivery(
	eventBusName string, rule *Rule, target *Target, event []byte, ingestedAt time.Time,
) {
	send := s.targetSender(target, event, matchedRule{arn: rule.Arn, name: rule.Name, ingestedAt: ingestedAt})
	if send == nil || s.deliveryCtx.Err() != nil {
		return
	}

	dest := s.resolveAPIDestination(target.Arn)
	d := &delivery{
		ruleARN: rule.Arn,
		target:  target,
		event:   event,
		dest:    dest,
		send:    send,
		check:   s.deliveryCheck(eventBusName, rule.Name, target, dest),
	}

	s.deliveries.Go(func() {
		// Recovered inside, since Go does not report a panicked goroutine done.
		defer panics.Recover("eventbridge: delivery panicked", "target", d.target.Arn, "ruleArn", d.ruleARN)

		s.deliver(d)
	})
}

// stopDeliveries cancels the deliveries in progress and waits for them.
func (s *MemoryStorage) stopDeliveries() {
	s.mu.Lock()
	s.deliveryCancel()
	s.mu.Unlock()

	s.waitForDeliveries()
}

// deliveryCheck returns the check that ends a delivery once the configuration
// it was matched under is gone. An event for a removed target is dropped along
// with the target's dead-letter settings, and one for a deleted API destination
// is dead-lettered like any other event whose target does not exist.
func (s *MemoryStorage) deliveryCheck(eventBusName, ruleName string, target *Target, dest *APIDestination) func() error {
	return func() error {
		s.mu.RLock()
		defer s.mu.RUnlock()

		// Removing a rule or its event bus removes its targets too.
		targets := s.Targets[eventBusName+":"+ruleName][ruleName]
		if !slices.ContainsFunc(targets, func(t *Target) bool { return t.ID == target.ID && t.Arn == target.Arn }) {
			return errDeliveryAbandoned
		}

		if dest != nil {
			// An update keeps the creation time, which a destination deleted
			// and created again does not share.
			current, exists := s.APIDestinations[dest.Name]
			if !exists || !current.CreationTime.Equal(dest.CreationTime) {
				return &DeliveryError{Code: ErrorCodeNoResource, Message: "API destination does not exist: " + target.Arn}
			}
		}

		return nil
	}
}

// waitForDeliveries waits for the delivery goroutines to stop, for no longer
// than closeTimeout.
func (s *MemoryStorage) waitForDeliveries() {
	done := make(chan struct{})

	go func() {
		defer close(done)

		s.deliveries.Wait()
	}()

	select {
	case <-done:
	case <-time.After(closeTimeout):
		s.logger.Warn("deliveries did not stop in time", "timeout", closeTimeout)
	}
}
