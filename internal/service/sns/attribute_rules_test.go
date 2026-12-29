package sns

import (
	"testing"

	"github.com/sivchari/kumo/internal/service"
)

// A data directory of an earlier version can hold attributes named like the
// fields kumo reports itself, which the API no longer lets a request write.
func TestAttributeViews_IgnoreStoredCanonicalNames(t *testing.T) {
	t.Parallel()

	stored := map[string]string{"Owner": "999999999999", "Protocol": "email", "Endpoint": "elsewhere"}

	topic := buildTopicAttributeView(&Topic{Attributes: stored}, SubscriptionCounts{})
	if got := topic["Owner"]; got != service.AccountID() {
		t.Errorf("topic Owner = %q, want %q", got, service.AccountID())
	}

	sub := buildSubscriptionAttributeView(&Subscription{
		Owner: service.AccountID(), Protocol: protocolSQS, Endpoint: "queue", SubscriptionAttributes: stored,
	})

	for name, want := range map[string]string{"Owner": service.AccountID(), "Protocol": protocolSQS, "Endpoint": "queue"} {
		if got := sub[name]; got != want {
			t.Errorf("subscription %s = %q, want %q", name, got, want)
		}
	}
}
