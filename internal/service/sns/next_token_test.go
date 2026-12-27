package sns

import (
	"errors"
	"strconv"
	"testing"
)

// The tests below store a topic or an application of another account than the
// current one, as a snapshot saved before KUMO_ACCOUNT_ID changed does. What is
// created under it now has the current account in its ARN.
const otherAccountARN = "arn:aws:sns:us-east-1:111111111111:"

func assertInvalidNextToken(t *testing.T, err error) {
	t.Helper()

	var refused *TopicError
	if !errors.As(err, &refused) || refused.Code != errInvalidParameter {
		t.Errorf("err = %v, want %s", err, errInvalidParameter)
	}
}

func TestListSubscriptionsByTopic_TokenAcrossAccounts(t *testing.T) {
	t.Parallel()

	store := NewMemoryStorage("")
	topic := otherAccountARN + "orders"
	other := otherAccountARN + "order"

	for _, arn := range []string{topic, other} {
		store.Topics[arn] = &Topic{ARN: arn, Subscriptions: map[string]*Subscription{}}
	}

	for i := range listPageSize + 1 {
		queue := "arn:aws:sqs:us-east-1:111111111111:q" + strconv.Itoa(i)
		if _, err := store.Subscribe(t.Context(), topic, "sqs", queue, nil); err != nil {
			t.Fatalf("Subscribe: %v", err)
		}
	}

	_, token, err := store.ListSubscriptionsByTopic(t.Context(), topic, "")
	if err != nil || token == "" {
		t.Fatalf("first page: token %q, err %v", token, err)
	}

	rest, _, err := store.ListSubscriptionsByTopic(t.Context(), topic, token)
	if err != nil || len(rest) != 1 {
		t.Errorf("second page: %d subscriptions, err %v; want 1", len(rest), err)
	}

	_, _, err = store.ListSubscriptionsByTopic(t.Context(), other, token)
	assertInvalidNextToken(t, err)
}

func TestListEndpointsByPlatformApplication_TokenAcrossAccounts(t *testing.T) {
	t.Parallel()

	store := NewMemoryStorage("")
	application := otherAccountARN + "app/" + platformGCM + "/orders"
	other := otherAccountARN + "app/" + platformGCM + "/order"

	for arn, name := range map[string]string{application: "orders", other: "order"} {
		store.PlatformApplications[arn] = &PlatformApplication{ARN: arn, Name: name, Platform: platformGCM}
	}

	for i := range listPageSize + 1 {
		if _, err := store.CreatePlatformEndpoint(t.Context(), application, "device-"+strconv.Itoa(i), nil); err != nil {
			t.Fatalf("CreatePlatformEndpoint: %v", err)
		}
	}

	_, token, err := store.ListEndpointsByPlatformApplication(t.Context(), application, "")
	if err != nil || token == "" {
		t.Fatalf("first page: token %q, err %v", token, err)
	}

	rest, _, err := store.ListEndpointsByPlatformApplication(t.Context(), application, token)
	if err != nil || len(rest) != 1 {
		t.Errorf("second page: %d endpoints, err %v; want 1", len(rest), err)
	}

	_, _, err = store.ListEndpointsByPlatformApplication(t.Context(), other, token)
	assertInvalidNextToken(t, err)
}
