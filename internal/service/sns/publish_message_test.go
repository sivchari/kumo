package sns

import "testing"

func TestPublishMessage_SequenceNumbersShareTheBatchCounter(t *testing.T) {
	t.Parallel()

	store := NewMemoryStorage("")

	fifo, err := store.CreateTopic(t.Context(), "orders.fifo", map[string]string{attrFifoTopic: attrValueTrue}, nil)
	if err != nil {
		t.Fatal(err)
	}

	standard, err := store.CreateTopic(t.Context(), "orders", nil, nil)
	if err != nil {
		t.Fatal(err)
	}

	message := PublishBatchEntry{Message: "m", MessageGroupID: "g", MessageDeduplicationID: "d1"}

	first, err := store.PublishMessage(t.Context(), fifo.ARN, &message)
	if err != nil {
		t.Fatal(err)
	}

	if got, want := first.SequenceNumber, "10000000000000000000"; got != want {
		t.Errorf("first SequenceNumber = %q, want %q", got, want)
	}

	batch, err := store.PublishBatch(t.Context(), fifo.ARN, []PublishBatchEntry{
		{ID: "a", Message: "m", MessageGroupID: "g", MessageDeduplicationID: "d2"},
	})
	if err != nil {
		t.Fatal(err)
	}

	if got, want := batch.Successful[0].SequenceNumber, "10000000000000000001"; got != want {
		t.Errorf("batch SequenceNumber = %q, want %q", got, want)
	}

	message.MessageDeduplicationID = "d3"

	third, err := store.PublishMessage(t.Context(), fifo.ARN, &message)
	if err != nil {
		t.Fatal(err)
	}

	if got, want := third.SequenceNumber, "10000000000000000002"; got != want {
		t.Errorf("third SequenceNumber = %q, want %q", got, want)
	}

	if third.MessageID == "" || third.MessageID == first.MessageID {
		t.Errorf("MessageID = %q, want a new id distinct from %q", third.MessageID, first.MessageID)
	}

	plain, err := store.PublishMessage(t.Context(), standard.ARN, &PublishBatchEntry{Message: "m"})
	if err != nil {
		t.Fatal(err)
	}

	if plain.SequenceNumber != "" {
		t.Errorf("standard topic SequenceNumber = %q, want none", plain.SequenceNumber)
	}
}

func TestPublishMessage_UnknownTopic(t *testing.T) {
	t.Parallel()

	store := NewMemoryStorage("")

	_, err := store.PublishMessage(t.Context(), "arn:aws:sns:us-east-1:000000000000:missing", &PublishBatchEntry{Message: "m"})
	expectTopicErrorCode(t, err, errNotFound)
}
