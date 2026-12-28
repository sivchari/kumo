package sqs

import (
	"errors"
	"strconv"
	"strings"
	"testing"
)

// attrFifoQueue is the queue attribute that marks a queue as FIFO.
const attrFifoQueue = "FifoQueue"

// testTagKey and testTagValue are the tag the tests put on a queue.
const (
	testTagKey   = "env"
	testTagValue = "test"
)

// A client that reaches kumo under another host name, as from another container,
// sends the queue URL it was given there.
func TestMemoryStorage_ResolveQueueData_HostnameMismatch(t *testing.T) {
	t.Parallel()

	s := NewMemoryStorage("http://localhost:4566")
	mustCreateQueue(t, s, "test-queue", nil)

	mustSend(t, s, "http://kumo:4566/000000000000/test-queue")

	_, err := s.SendMessage(t.Context(), "http://kumo:4566/000000000000/test", "body", 0, nil, "", "")
	if !errors.Is(err, ErrQueueDoesNotExist) {
		t.Errorf("SendMessage to another queue name: err = %v, want %v", err, ErrQueueDoesNotExist)
	}
}

// SNS and EventBridge deliveries are not held to the queue's MaximumMessageSize.
func TestMemoryStorage_SendMessage_ServiceDelivery(t *testing.T) {
	t.Parallel()

	s := NewMemoryStorage("http://localhost:4566")
	url := mustCreateQueue(t, s, "bounded", map[string]string{queueAttrMaximumMessageSize: strconv.Itoa(minMaximumMessageSize)})
	body := strings.Repeat("x", minMaximumMessageSize+1)

	if _, err := s.SendMessage(t.Context(), url, body, 0, nil, "", "", WithServiceDelivery()); err != nil {
		t.Fatalf("SendMessage() error = %v", err)
	}
}

// State written by one process has to be usable by the next one that opens the
// same data directory.
func TestMemoryStorage_StateSurvivesRestart(t *testing.T) {
	t.Parallel()

	const (
		baseURL     = "http://localhost:4566"
		traceHeader = "Root=1-5759e988-bd862e3fe1be46a994272793"
	)

	dir := t.TempDir()
	ctx := t.Context()
	before := NewMemoryStorage(baseURL, WithDataDir(dir))
	standard := mustCreateQueue(t, before, "kept", map[string]string{queueAttrVisibilityTimeout: "600"})

	if err := before.TagQueue(ctx, standard, map[string]string{testTagKey: testTagValue}); err != nil {
		t.Fatalf("TagQueue: %v", err)
	}

	mustSend(t, before, standard)

	held := mustReceiveWithVisibility(t, before, standard, 600)

	_, err := before.SendMessage(ctx, standard, "waiting", 0,
		map[string]MessageAttributeValue{"kind": {DataType: dataTypeString, StringValue: "order"}}, "", "",
		WithMessageSystemAttributes(map[string]MessageSystemAttributeValue{
			systemAttributeAWSTraceHeader: {DataType: dataTypeString, StringValue: traceHeader},
		}))
	if err != nil {
		t.Fatalf("SendMessage: %v", err)
	}

	if err := before.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	after := NewMemoryStorage(baseURL, WithDataDir(dir))

	t.Cleanup(func() { _ = after.Close() })

	tags, err := after.ListQueueTags(ctx, standard)
	if err != nil || tags[testTagKey] != testTagValue {
		t.Errorf("tags = %v, err = %v, want env=test", tags, err)
	}

	msgs := mustReceiveBatch(t, after, standard, 0)
	if len(msgs) != 1 {
		t.Fatalf("received %v, want only the message that was not in flight", messageBodies(msgs))
	}

	if msgs[0].Body != "waiting" || msgs[0].MessageAttributes["kind"].StringValue != "order" ||
		msgs[0].Attributes[systemAttributeAWSTraceHeader] != traceHeader {
		t.Errorf("received body %q, attributes %v, system attributes %v", msgs[0].Body, msgs[0].MessageAttributes, msgs[0].Attributes)
	}

	if err := after.DeleteMessage(ctx, standard, held.ReceiptHandle); err != nil {
		t.Errorf("DeleteMessage with a handle from before the restart: %v", err)
	}
}

// A producer that resends after kumo restarts must not queue the message twice.
func TestMemoryStorage_DeduplicationSurvivesRestart(t *testing.T) {
	t.Parallel()

	const baseURL = "http://localhost:4566"

	dir := t.TempDir()
	before := NewMemoryStorage(baseURL, WithDataDir(dir))
	fifo := mustCreateQueue(t, before, "kept.fifo", map[string]string{attrFifoQueue: attrValueTrue})

	mustSendFIFO(t, before, fifo, "once")

	if err := before.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	after := NewMemoryStorage(baseURL, WithDataDir(dir))

	t.Cleanup(func() { _ = after.Close() })

	mustSendFIFO(t, after, fifo, "once")

	if got := strings.Join(messageBodies(mustReceiveBatch(t, after, fifo, 30)), ","); got != "once" {
		t.Errorf("FIFO queue delivered %q after the resend, want one message", got)
	}
}

func TestMemoryStorage_FIFOOrderSurvivesRestart(t *testing.T) {
	t.Parallel()

	const baseURL = "http://localhost:4566"

	dir := t.TempDir()
	ctx := t.Context()
	before := NewMemoryStorage(baseURL, WithDataDir(dir))
	fifo := mustCreateQueue(t, before, "kept.fifo", map[string]string{attrFifoQueue: attrValueTrue})

	mustSendFIFO(t, before, fifo, "1", "2")

	if err := before.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	after := NewMemoryStorage(baseURL, WithDataDir(dir))

	t.Cleanup(func() { _ = after.Close() })

	third, err := after.SendMessage(ctx, fifo, "3", 0, nil, testGroupID, "3")
	if err != nil {
		t.Fatalf("SendMessage: %v", err)
	}

	if third.SequenceNumber != "3" {
		t.Errorf("SequenceNumber = %s, want it to continue at 3", third.SequenceNumber)
	}

	delivered := mustReceiveBatch(t, after, fifo, 0)
	if got := strings.Join(messageBodies(delivered), ","); got != "1,2,3" {
		t.Errorf("FIFO queue delivered %s, want 1,2,3", got)
	}

	// Released together, messages from both sides of the restart keep their order.
	for _, msg := range delivered {
		if err := after.ChangeMessageVisibility(ctx, fifo, msg.ReceiptHandle, 0); err != nil {
			t.Fatalf("ChangeMessageVisibility: %v", err)
		}
	}

	if got := strings.Join(messageBodies(mustReceiveBatch(t, after, fifo, 0)), ","); got != "1,2,3" {
		t.Errorf("FIFO queue redelivered %s, want 1,2,3", got)
	}
}
