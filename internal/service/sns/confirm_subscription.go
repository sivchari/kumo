package sns

import (
	"context"
	"encoding/hex"
	"net/http"
	"strings"

	"github.com/google/uuid"

	"github.com/sivchari/kumo/internal/service"
)

const (
	attrValueTrue = "true"

	actionConfirmSubscription = "ConfirmSubscription"
)

// ConfirmSubscription handles the ConfirmSubscription action.
//
// The action resolves the token to its subscription on the topic, ends the
// subscription's pending state, records AuthenticateOnUnsubscribe on it and
// returns its ARN. The token is the one SNS posts to an http or https
// endpoint in its SubscriptionConfirmation message.
func (s *Service) ConfirmSubscription(w http.ResponseWriter, r *http.Request) {
	var req confirmSubscriptionRequest
	if err := service.ReadJSONRequest(r, &req); err != nil {
		writeTopicError(w, errInvalidParameter, "Failed to parse request body", http.StatusBadRequest)

		return
	}

	s.confirmSubscription(w, r, req.TopicArn, req.Token.String(), req.AuthenticateOnUnsubscribe.String())
}

// confirmSubscriptionLink serves the anonymous GET a SubscribeURL leads to. The
// parameters are the ones of the ConfirmSubscription action, in the query.
func (s *Service) confirmSubscriptionLink(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()

	s.confirmSubscription(w, r, query.Get("TopicArn"), query.Get("Token"), query.Get("AuthenticateOnUnsubscribe"))
}

// confirmSubscription validates the parameters shared by both entry points
// and answers with the ConfirmSubscription response.
func (s *Service) confirmSubscription(w http.ResponseWriter, r *http.Request, topicARN, token, authenticateOnUnsubscribe string) {
	if topicARN == "" {
		writeTopicError(w, errInvalidParameter, "TopicArn is required", http.StatusBadRequest)

		return
	}

	if token == "" {
		writeTopicError(w, errInvalidParameter, "Token is required", http.StatusBadRequest)

		return
	}

	authenticate := strings.EqualFold(authenticateOnUnsubscribe, attrValueTrue)

	subscriptionARN, err := s.storage.ConfirmSubscription(r.Context(), topicARN, token, authenticate)
	if err != nil {
		handleTopicError(w, err)

		return
	}

	writeXMLResponse(w, XMLConfirmSubscriptionResponse{
		Xmlns:                     snsXMLNS,
		ConfirmSubscriptionResult: XMLConfirmSubscriptionResult{SubscriptionArn: subscriptionARN},
		ResponseMetadata:          ResponseMetadata{RequestID: uuid.New().String()},
	})
}

// ConfirmSubscription confirms the subscription the token was minted for.
//
// A token belongs to the topic of its subscription: naming another existing
// topic is InvalidParameter. A token already used confirms again to the same
// ARN, and a token whose subscription has since been removed is NotFound.
// Confirming ends the pending state of an http or https subscription. The
// token of an UnsubscribeConfirmation restores the subscription an anonymous
// visit of its UnsubscribeURL removed.
func (m *MemoryStorage) ConfirmSubscription(_ context.Context, topicARN, token string, authenticateOnUnsubscribe bool) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	topic, exists := m.Topics[topicARN]
	if !exists {
		return "", &TopicError{Code: errNotFound, Message: "Topic does not exist: " + topicARN}
	}

	subscriptionARN, ok := subscriptionARNFromToken(token)
	if !ok {
		return "", &TopicError{Code: errInvalidParameter, Message: "Invalid parameter: Token"}
	}

	subscription, exists := m.Subscriptions[subscriptionARN]
	restoring := false

	if !exists {
		subscription, restoring = m.Deactivated[subscriptionARN]
		if !restoring {
			return "", &TopicError{Code: errNotFound, Message: "Subscription does not exist"}
		}
	}

	if subscription.TopicARN != topicARN {
		return "", &TopicError{Code: errInvalidParameter, Message: "Invalid parameter: Token"}
	}

	changed := subscription.PendingConfirmation || restoring

	subscription.PendingConfirmation = false

	if restoring {
		delete(m.Deactivated, subscriptionARN)

		m.Subscriptions[subscriptionARN] = subscription
		topic.Subscriptions[subscriptionARN] = subscription
		topic.SubscriptionsDeleted = max(topic.SubscriptionsDeleted-1, 0)
	}

	if authenticateOnUnsubscribe && !subscription.ConfirmationWasAuthenticated {
		subscription.ConfirmationWasAuthenticated = true
		changed = true
	}

	if changed {
		m.saveLocked()
	}

	return subscription.ARN, nil
}

// confirmationToken returns the token that confirms the subscription, the one
// a SubscriptionConfirmation message carries to the endpoint.
//
// The token is the hex encoding of the subscription ARN, which keeps it stable
// and checkable without stored state; clients must treat it as opaque, as they
// do in AWS. It does not expire.
func confirmationToken(subscriptionARN string) string {
	return hex.EncodeToString([]byte(subscriptionARN))
}

// subscriptionARNFromToken reverses confirmationToken. ok is false when the
// token is not one confirmationToken could have produced.
func subscriptionARNFromToken(token string) (string, bool) {
	decoded, err := hex.DecodeString(token)
	if err != nil {
		return "", false
	}

	subscriptionARN := string(decoded)
	if !strings.HasPrefix(subscriptionARN, "arn:") {
		return "", false
	}

	return subscriptionARN, true
}
