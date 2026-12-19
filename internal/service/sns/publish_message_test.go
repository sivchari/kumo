package sns

import (
	"errors"
	"strings"
	"testing"
)

const (
	// missingTopicARN names a topic that no test creates.
	missingTopicARN = "arn:aws:sns:us-east-1:000000000000:missing"

	// spacedID is an id the ordering and batch id grammars refuse.
	spacedID = "a b"

	smallTopicLimit = 1024
)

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

// refusalTopics are the ARNs of the topics the refusal tests publish to.
type refusalTopics struct {
	standard string
	small    string
	fifo     string
}

func newRefusalTopics(t *testing.T, store *MemoryStorage) refusalTopics {
	t.Helper()

	create := func(name string, attrs map[string]string) string {
		topic, err := store.CreateTopic(t.Context(), name, attrs, nil)
		if err != nil {
			t.Fatal(err)
		}

		return topic.ARN
	}

	return refusalTopics{
		standard: create("orders", nil),
		small:    create("small", map[string]string{attrMaximumMessageSize: "1024"}),
		fifo:     create("orders.fifo", map[string]string{attrFifoTopic: attrValueTrue}),
	}
}

type refusedMessage struct {
	name     string
	topicARN string
	message  PublishBatchEntry
	wantCode string
	wantText string
}

func refusedMessages(topics refusalTopics) []refusedMessage {
	invalid := func(name, topicARN string, message PublishBatchEntry, wantText string) refusedMessage {
		return refusedMessage{name: name, topicARN: topicARN, message: message, wantCode: errInvalidParameter, wantText: wantText}
	}

	attr := map[string]MessageAttribute{"k": {DataType: dataTypeString, StringValue: "value"}}
	reserved := map[string]MessageAttribute{"AWS.x": {DataType: dataTypeString, StringValue: "v"}}

	return []refusedMessage{
		invalid("empty message", topics.standard, PublishBatchEntry{}, msgEmptyMessage),
		invalid("subject too long", topics.standard, PublishBatchEntry{Message: "m", Subject: strings.Repeat("s", 101)}, msgInvalidSubject),
		invalid("malformed deduplication id", topics.standard, PublishBatchEntry{Message: "m", MessageDeduplicationID: spacedID}, fifoIDMessage("MessageDeduplicationId")),
		invalid("deduplication id on a standard topic", topics.standard, PublishBatchEntry{Message: "m", MessageDeduplicationID: "d"}, msgDedupIDStandard),
		invalid("message past the default limit", topics.standard, PublishBatchEntry{Message: strings.Repeat("x", defaultMaxMessageBytes+1)}, msgMessageTooLong),
		invalid("attributes count toward the limit", topics.small, PublishBatchEntry{Message: strings.Repeat("x", smallTopicLimit-4), MessageAttributes: attr}, msgMessageTooLong),
		{name: "reserved attribute name", topicARN: topics.standard, message: PublishBatchEntry{Message: "m", MessageAttributes: reserved}, wantCode: errParameterValueInvalid, wantText: msgReservedAttribute},
		invalid("json structure without default", topics.standard, PublishBatchEntry{Message: `{"sqs":"x"}`, MessageStructure: messageStructureJSON}, msgStructureNoDefault),
		invalid("fifo without group id", topics.fifo, PublishBatchEntry{Message: "m", MessageDeduplicationID: "d"}, msgGroupIDRequired),
		invalid("fifo without deduplication id", topics.fifo, PublishBatchEntry{Message: "m", MessageGroupID: "g"}, msgDedupIDRequired),
		invalid("malformed message is reported before the topic is looked up", missingTopicARN, PublishBatchEntry{}, msgEmptyMessage),
		{name: "unknown topic", topicARN: missingTopicARN, message: PublishBatchEntry{Message: "m"}, wantCode: errNotFound, wantText: "Topic does not exist: " + missingTopicARN},
	}
}

func TestPublishMessage_RefusesWhatPublishBatchRefuses(t *testing.T) {
	t.Parallel()

	store := NewMemoryStorage("")
	topics := newRefusalTopics(t, store)

	for _, tt := range refusedMessages(topics) {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, err := store.PublishMessage(t.Context(), tt.topicARN, &tt.message)

			var tErr *TopicError
			if !errors.As(err, &tErr) {
				t.Fatalf("PublishMessage() error = %v, want a TopicError", err)
			}

			if tErr.Code != tt.wantCode || tErr.Message != tt.wantText {
				t.Errorf("PublishMessage() = %s: %q, want %s: %q", tErr.Code, tErr.Message, tt.wantCode, tt.wantText)
			}
		})
	}
}

func TestPublishMessage_RefusalDoesNotConsumeASequenceNumber(t *testing.T) {
	t.Parallel()

	store := NewMemoryStorage("")
	topics := newRefusalTopics(t, store)

	if _, err := store.PublishMessage(t.Context(), topics.fifo, &PublishBatchEntry{Message: "m"}); err == nil {
		t.Fatal("expected a FIFO publish without a group id to be refused")
	}

	accepted, err := store.PublishMessage(t.Context(), topics.fifo, &PublishBatchEntry{Message: "m", MessageGroupID: "g", MessageDeduplicationID: "d"})
	if err != nil {
		t.Fatal(err)
	}

	if got, want := accepted.SequenceNumber, "10000000000000000000"; got != want {
		t.Errorf("SequenceNumber = %q, want %q", got, want)
	}
}

func TestPublishMessage_AcceptsAMessageAtTheTopicLimit(t *testing.T) {
	t.Parallel()

	store := NewMemoryStorage("")
	topics := newRefusalTopics(t, store)

	if _, err := store.PublishMessage(t.Context(), topics.small, &PublishBatchEntry{Message: strings.Repeat("x", smallTopicLimit)}); err != nil {
		t.Errorf("message of %d bytes: %v", smallTopicLimit, err)
	}
}

func TestPublishMessage_UnknownTopic(t *testing.T) {
	t.Parallel()

	store := NewMemoryStorage("")

	_, err := store.PublishMessage(t.Context(), missingTopicARN, &PublishBatchEntry{Message: "m"})
	expectTopicErrorCode(t, err, errNotFound)
}
