package sns

import "testing"

// The queue may not make IDs of its own, so it has to be given the one the
// topic makes.
func TestPublish_ContentBasedDeduplicationID(t *testing.T) {
	t.Parallel()

	// The SHA-256 of "hello".
	const hashed = "2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824"

	tests := []struct {
		name     string
		explicit string
		raw      bool
		want     string
	}{
		{name: "made from the published message", want: hashed},
		{name: "the same with raw delivery", raw: true, want: hashed},
		{name: "the publisher's own comes first", explicit: "mine", want: "mine"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			publisher := &capturingPublisher{}
			store := NewMemoryStorage("")
			store.SetSQSPublisher(publisher)

			topic, err := store.CreateTopic(t.Context(), "dedup.fifo",
				map[string]string{attrFifoTopic: attrValueTrue, attrContentDedup: attrValueTrue}, nil)
			if err != nil {
				t.Fatalf("CreateTopic: %v", err)
			}

			var attributes map[string]string
			if tt.raw {
				attributes = map[string]string{subscriptionAttrRawMessageDelivery: attrValueTrue}
			}

			if _, err := store.Subscribe(t.Context(), topic.ARN, protocolSQS, "arn:aws:sqs:us-east-1:000000000000:dedup.fifo", attributes); err != nil {
				t.Fatalf("Subscribe: %v", err)
			}

			if _, err := store.Publish(t.Context(), topic.ARN, "hello", "", "", "group", tt.explicit, nil); err != nil {
				t.Fatalf("Publish: %v", err)
			}

			if publisher.dedupID != tt.want {
				t.Errorf("deduplication ID = %q, want %q", publisher.dedupID, tt.want)
			}
		})
	}
}
