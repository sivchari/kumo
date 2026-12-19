package sns

import (
	"context"
	"encoding/hex"
	"net/http"
	"strings"

	"github.com/google/uuid"

	"github.com/sivchari/kumo/internal/service"
)

const attrValueTrue = "true"

// ConfirmSubscription handles the ConfirmSubscription action.
//
// kumo confirms every subscription when it is created and never delivers a
// SubscriptionConfirmation message, so there is no pending subscription to
// complete. The action resolves the token to its subscription on the topic, records
// AuthenticateOnUnsubscribe on it and returns its ARN, which is what a client
// sees when it confirms a subscription AWS considers pending.
func (s *Service) ConfirmSubscription(w http.ResponseWriter, r *http.Request) {
	var req confirmSubscriptionRequest
	if err := service.ReadJSONRequest(r, &req); err != nil {
		writeTopicError(w, errInvalidParameter, "Failed to parse request body", http.StatusBadRequest)

		return
	}

	if req.TopicArn == "" {
		writeTopicError(w, errInvalidParameter, "TopicArn is required", http.StatusBadRequest)

		return
	}

	if req.Token == "" {
		writeTopicError(w, errInvalidParameter, "Token is required", http.StatusBadRequest)

		return
	}

	authenticate := strings.EqualFold(req.AuthenticateOnUnsubscribe.String(), attrValueTrue)

	subscriptionARN, err := s.storage.ConfirmSubscription(r.Context(), req.TopicArn, req.Token.String(), authenticate)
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
func (m *MemoryStorage) ConfirmSubscription(_ context.Context, topicARN, token string, authenticateOnUnsubscribe bool) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if _, exists := m.Topics[topicARN]; !exists {
		return "", &TopicError{Code: errNotFound, Message: "Topic does not exist: " + topicARN}
	}

	subscriptionARN, ok := subscriptionARNFromToken(token)
	if !ok {
		return "", &TopicError{Code: errInvalidParameter, Message: "Invalid parameter: Token"}
	}

	subscription, exists := m.Subscriptions[subscriptionARN]
	if !exists {
		return "", &TopicError{Code: errNotFound, Message: "Subscription does not exist"}
	}

	if subscription.TopicARN != topicARN {
		return "", &TopicError{Code: errInvalidParameter, Message: "Invalid parameter: Token"}
	}

	if authenticateOnUnsubscribe && !subscription.ConfirmationWasAuthenticated {
		subscription.ConfirmationWasAuthenticated = true

		m.saveLocked()
	}

	return subscription.ARN, nil
}

// confirmationToken returns the token that confirms the subscription.
//
// Subscriptions are confirmed on creation, so no message ever carries a
// token to the subscriber. The token is the hex encoding of the subscription
// ARN, which keeps it stable and checkable without stored state; clients must
// treat it as opaque, as they do in AWS.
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
