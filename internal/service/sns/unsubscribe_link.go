package sns

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/google/uuid"
)

const (
	actionUnsubscribe = "Unsubscribe"

	errAuthorizationError = "AuthorizationError"

	// unauthenticatedUnsubscribeRefusal is the message SNS refuses an
	// unauthenticated Unsubscribe of a subscription that requires
	// authentication with.
	unauthenticatedUnsubscribeRefusal = "This subscription may only be deleted by an authorized user."

	// unsubscribeConfirmationMessageFormat is the Message of an
	// UnsubscribeConfirmation.
	unsubscribeConfirmationMessageFormat = "You have chosen to deactivate subscription %s.\n" +
		"To cancel this operation and restore the subscription, visit the SubscribeURL included in this message."
)

// errSubscriptionGone reports that the subscription a link names is not there.
var errSubscriptionGone = errors.New("sns: subscription already removed")

// LinkActions returns the actions a link in an SNS message points to: the
// SubscribeURL of a SubscriptionConfirmation or an UnsubscribeConfirmation and
// the UnsubscribeURL of a Notification.
func (s *Service) LinkActions() []string {
	return []string{actionConfirmSubscription, actionUnsubscribe}
}

// HandleLinkAction serves the anonymous GET a link in an SNS message leads to.
// The parameters of the action are in the query.
func (s *Service) HandleLinkAction(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Query().Get("Action") {
	case actionConfirmSubscription:
		s.confirmSubscriptionLink(w, r)
	case actionUnsubscribe:
		s.unsubscribeLink(w, r)
	default:
		writeTopicError(w, errInvalidAction, "The action is not valid for this web service.", http.StatusBadRequest)
	}
}

// unsubscribeLink serves the anonymous GET an UnsubscribeURL leads to.
func (s *Service) unsubscribeLink(w http.ResponseWriter, r *http.Request) {
	subscriptionARN := r.URL.Query().Get("SubscriptionArn")
	if subscriptionARN == "" {
		writeTopicError(w, errInvalidParameter, "SubscriptionArn is required", http.StatusBadRequest)

		return
	}

	if err := s.storage.UnsubscribeByLink(r.Context(), subscriptionARN); err != nil {
		handleTopicError(w, err)

		return
	}

	writeXMLResponse(w, XMLUnsubscribeResponse{
		Xmlns:            snsXMLNS,
		ResponseMetadata: ResponseMetadata{RequestID: uuid.New().String()},
	})
}

// UnsubscribeByLink removes the subscription an anonymous visit of its
// UnsubscribeURL names.
//
// Unlike a signed Unsubscribe, the visit tells the endpoint of an http or https
// subscription with an UnsubscribeConfirmation, whose token restores the
// subscription through ConfirmSubscription. A subscription already gone is
// answered as if it had just been removed, so following the link twice is
// harmless. A subscription still pending and one that requires authenticated
// unsubscribes are refused.
func (m *MemoryStorage) UnsubscribeByLink(_ context.Context, subscriptionARN string) error {
	removed, err := m.deactivate(subscriptionARN)
	if errors.Is(err, errSubscriptionGone) {
		return nil
	}

	if err != nil {
		return err
	}

	if awaitsConfirmation(removed.Protocol) {
		m.deliverUnsubscribeConfirmation(removed)
	}

	return nil
}

// deactivate removes the subscription and keeps it for a restoring
// ConfirmSubscription. It returns a snapshot of the removed subscription, or
// errSubscriptionGone when there is none to remove.
func (m *MemoryStorage) deactivate(subscriptionARN string) (*Subscription, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if !strings.HasPrefix(subscriptionARN, "arn:") {
		return nil, &TopicError{Code: errInvalidParameter, Message: "Invalid parameter: SubscriptionArn"}
	}

	subscription, exists := m.Subscriptions[subscriptionARN]
	if !exists {
		return nil, errSubscriptionGone
	}

	if subscription.PendingConfirmation {
		return nil, &TopicError{
			Code:    errInvalidParameter,
			Message: "Invalid parameter: SubscriptionArn Reason: Cannot unsubscribe a subscription that is pending confirmation",
		}
	}

	if awaitsConfirmation(subscription.Protocol) && subscription.ConfirmationWasAuthenticated {
		return nil, &TopicError{Code: errAuthorizationError, Message: unauthenticatedUnsubscribeRefusal}
	}

	removed := subscription.snapshot()

	m.removeSubscriptionLocked(subscription)

	if awaitsConfirmation(removed.Protocol) {
		m.Deactivated[subscriptionARN] = subscription
	}

	m.saveLocked()

	return removed, nil
}
