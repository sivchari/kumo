package sns

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// newConfirmFixture returns storage holding two topics and an http
// subscription to the first.
func newConfirmFixture(t *testing.T) (store *MemoryStorage, topicA, topicB string, sub *Subscription) {
	t.Helper()

	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(endpoint.Close)

	ctx := t.Context()
	store = NewMemoryStorage("")

	a, err := store.CreateTopic(ctx, "topic-a", nil, nil)
	if err != nil {
		t.Fatal(err)
	}

	b, err := store.CreateTopic(ctx, "topic-b", nil, nil)
	if err != nil {
		t.Fatal(err)
	}

	sub, err = store.Subscribe(ctx, a.ARN, protocolHTTP, endpoint.URL, nil)
	if err != nil {
		t.Fatal(err)
	}

	return store, a.ARN, b.ARN, sub
}

func TestConfirmSubscription_ConfirmsOnItsOwnTopic(t *testing.T) {
	t.Parallel()

	store, topicA, _, sub := newConfirmFixture(t)

	got, err := store.ConfirmSubscription(t.Context(), topicA, confirmationToken(sub.ARN), false)
	if err != nil {
		t.Fatal(err)
	}

	if got != sub.ARN {
		t.Errorf("ConfirmSubscription() = %q, want %q", got, sub.ARN)
	}

	confirmed, err := store.GetSubscription(t.Context(), sub.ARN)
	if err != nil {
		t.Fatal(err)
	}

	if confirmed.ConfirmationWasAuthenticated {
		t.Error("ConfirmationWasAuthenticated = true without AuthenticateOnUnsubscribe")
	}

	if confirmed.PendingConfirmation {
		t.Error("PendingConfirmation = true after confirming")
	}
}

func TestConfirmSubscription_AuthenticateOnUnsubscribeSticks(t *testing.T) {
	t.Parallel()

	store, topicA, _, sub := newConfirmFixture(t)
	token := confirmationToken(sub.ARN)

	for _, authenticate := range []bool{true, true, false} {
		if _, err := store.ConfirmSubscription(t.Context(), topicA, token, authenticate); err != nil {
			t.Fatal(err)
		}

		got, err := store.GetSubscription(t.Context(), sub.ARN)
		if err != nil {
			t.Fatal(err)
		}

		if !got.ConfirmationWasAuthenticated {
			t.Fatalf("ConfirmationWasAuthenticated = false after confirming with AuthenticateOnUnsubscribe=%v", authenticate)
		}
	}
}

func TestConfirmSubscription_Errors(t *testing.T) {
	t.Parallel()

	store, topicA, topicB, sub := newConfirmFixture(t)
	token := confirmationToken(sub.ARN)

	tests := []struct {
		name     string
		topicARN string
		token    string
		wantCode string
	}{
		{"unknown topic", missingTopicARN, token, errNotFound},
		{"token of another topic", topicB, token, errInvalidParameter},
		{"token that is not hex", topicA, "not-hex", errInvalidParameter},
		{"token of odd length", topicA, "abc", errInvalidParameter},
		{"token that is not an ARN", topicA, confirmationToken("not an arn"), errInvalidParameter},
		{"token of an unknown subscription", topicA, confirmationToken(sub.ARN + "-gone"), errNotFound},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, err := store.ConfirmSubscription(t.Context(), tt.topicARN, tt.token, false)
			expectTopicErrorCode(t, err, tt.wantCode)
		})
	}
}

func TestConfirmSubscription_RemovedSubscription(t *testing.T) {
	t.Parallel()

	store, topicA, _, sub := newConfirmFixture(t)

	if err := store.Unsubscribe(t.Context(), sub.ARN); err != nil {
		t.Fatal(err)
	}

	_, err := store.ConfirmSubscription(t.Context(), topicA, confirmationToken(sub.ARN), false)
	expectTopicErrorCode(t, err, errNotFound)
}

// TestGetSubscription_ReadsWhileConfirming guards the race between reading a
// subscription for GetSubscriptionAttributes and confirming it.
func TestGetSubscription_ReadsWhileConfirming(t *testing.T) {
	t.Parallel()

	store, topicA, _, sub := newConfirmFixture(t)
	token := confirmationToken(sub.ARN)

	done := make(chan struct{})

	go func() {
		defer close(done)

		for range 100 {
			if _, err := store.ConfirmSubscription(t.Context(), topicA, token, true); err != nil {
				t.Error(err)

				return
			}
		}
	}()

	for range 100 {
		got, err := store.GetSubscription(t.Context(), sub.ARN)
		if err != nil {
			t.Fatal(err)
		}

		_ = buildSubscriptionAttributeView(got)
	}

	<-done
}
