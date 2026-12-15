package sqs

import (
	"context"
	"errors"
	"testing"
)

// attrFifoQueue is the queue attribute that marks a queue as FIFO.
const attrFifoQueue = "FifoQueue"

func TestMemoryStorage_CreateQueueRejectsDelimiterNames(t *testing.T) {
	t.Parallel()

	tests := []string{
		"bad/name",
		"bad:name",
		"bad%2Fname",
	}

	for _, name := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			s := NewMemoryStorage("http://localhost:4566")

			_, err := s.CreateQueue(t.Context(), name, nil, nil)
			expectQueueErrorCode(t, err, errCodeInvalidParameterValue)
		})
	}
}

func TestMemoryStorage_CreateQueueAcceptsValidNames(t *testing.T) {
	t.Parallel()

	s := NewMemoryStorage("http://localhost:4566")

	tests := []struct {
		name  string
		attrs map[string]string
	}{
		{name: "queue_name-1"},
		{name: "queue-name.fifo", attrs: map[string]string{attrFifoQueue: attrValueTrue}},
	}

	for _, tt := range tests {
		queue, err := s.CreateQueue(t.Context(), tt.name, tt.attrs, nil)
		if err != nil {
			t.Fatalf("CreateQueue(%q): %v", tt.name, err)
		}

		if queue.Name != tt.name {
			t.Fatalf("CreateQueue(%q) name = %q", tt.name, queue.Name)
		}
	}
}

func TestMemoryStorage_ResolveQueueData_HostnameMismatch(t *testing.T) {
	t.Parallel()

	s := NewMemoryStorage("http://localhost:4566")

	ctx := t.Context()

	_, err := s.CreateQueue(ctx, "test-queue", nil, nil)
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name     string
		queueURL string
		wantErr  bool
	}{
		{
			name:     "exact match",
			queueURL: "http://localhost:4566/000000000000/test-queue",
		},
		{
			name:     "different hostname",
			queueURL: "http://kumo:4566/000000000000/test-queue",
		},
		{
			name:     "different scheme and hostname",
			queueURL: "https://sqs.us-east-1.amazonaws.com/000000000000/test-queue",
		},
		{
			name:     "non-existent queue",
			queueURL: "http://localhost:4566/000000000000/non-existent",
			wantErr:  true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			msg, err := s.SendMessage(ctx, tt.queueURL, "hello", 0, nil, "", "")
			if tt.wantErr {
				if err == nil {
					t.Error("expected error, got nil")
				}

				return
			}

			if err != nil {
				t.Fatalf("SendMessage() error = %v", err)
			}

			if msg == nil {
				t.Fatal("expected message, got nil")
			}
		})
	}
}

func TestMemoryStorage_DeleteQueue_HostnameMismatch(t *testing.T) {
	t.Parallel()

	s := NewMemoryStorage("http://localhost:4566")

	ctx := t.Context()

	_, err := s.CreateQueue(ctx, "delete-test", nil, nil)
	if err != nil {
		t.Fatal(err)
	}

	// Delete using a different hostname.
	err = s.DeleteQueue(ctx, "http://kumo:4566/000000000000/delete-test")
	if err != nil {
		t.Fatalf("DeleteQueue() error = %v", err)
	}

	// Verify queue is gone.
	_, err = s.GetQueueURL(ctx, "delete-test")
	if err == nil {
		t.Error("expected error after delete, got nil")
	}
}

func TestMemoryStorage_TagsLifecycle(t *testing.T) {
	t.Parallel()

	const (
		tagValue2 = "val2"
		tagKey1   = "key1"
	)

	s := NewMemoryStorage("http://localhost:4566")
	ctx := t.Context()

	_, err := s.CreateQueue(ctx, "tagged-queue", nil, map[string]string{tagKey1: "val1"})
	if err != nil {
		t.Fatal(err)
	}

	tags, err := s.ListQueueTags(ctx, "http://kumo:4566/000000000000/tagged-queue")
	if err != nil {
		t.Fatalf("ListQueueTags() error = %v", err)
	}

	if len(tags) != 1 || tags[tagKey1] != "val1" {
		t.Fatalf("unexpected tags after create: %#v", tags)
	}

	err = s.TagQueue(ctx, "http://kumo:4566/000000000000/tagged-queue", map[string]string{"key2": tagValue2, tagKey1: "updated"})
	if err != nil {
		t.Fatalf("TagQueue() error = %v", err)
	}

	tags, err = s.ListQueueTags(ctx, "http://localhost:4566/000000000000/tagged-queue")
	if err != nil {
		t.Fatalf("ListQueueTags() error = %v", err)
	}

	if len(tags) != 2 || tags[tagKey1] != "updated" || tags["key2"] != tagValue2 {
		t.Fatalf("unexpected tags after tag: %#v", tags)
	}

	err = s.UntagQueue(ctx, "http://localhost:4566/000000000000/tagged-queue", []string{tagKey1})
	if err != nil {
		t.Fatalf("UntagQueue() error = %v", err)
	}

	tags, err = s.ListQueueTags(ctx, "http://localhost:4566/000000000000/tagged-queue")
	if err != nil {
		t.Fatalf("ListQueueTags() error = %v", err)
	}

	if len(tags) != 1 || tags["key2"] != tagValue2 {
		t.Fatalf("unexpected tags after untag: %#v", tags)
	}
}

func TestMemoryStorage_PermissionLifecycle(t *testing.T) {
	t.Parallel()

	s := NewMemoryStorage("http://localhost:4566")
	ctx := t.Context()

	_, err := s.CreateQueue(ctx, "permission-queue", nil, nil)
	if err != nil {
		t.Fatal(err)
	}

	queueURL := "http://localhost:4566/000000000000/permission-queue"

	attrsBefore, err := s.GetQueueAttributes(ctx, queueURL, []string{attrPolicy})
	if err != nil {
		t.Fatalf("GetQueueAttributes() error = %v", err)
	}

	if _, ok := attrsBefore[attrPolicy]; ok {
		t.Fatalf("Policy attribute present before AddPermission: %v", attrsBefore)
	}

	if err := s.AddPermission(ctx, queueURL, "AliceSendMessage", []string{"111111111111"}, []string{actionSendMessage}); err != nil {
		t.Fatalf("AddPermission() error = %v", err)
	}

	attrsAfter, err := s.GetQueueAttributes(ctx, queueURL, []string{attrPolicy})
	if err != nil {
		t.Fatalf("GetQueueAttributes() error = %v", err)
	}

	if attrsAfter[attrPolicy] == "" {
		t.Fatal("Policy attribute missing after AddPermission")
	}

	if err := s.RemovePermission(ctx, queueURL, "AliceSendMessage"); err != nil {
		t.Fatalf("RemovePermission() error = %v", err)
	}

	attrsFinal, err := s.GetQueueAttributes(ctx, queueURL, []string{attrPolicy})
	if err != nil {
		t.Fatalf("GetQueueAttributes() error = %v", err)
	}

	if _, ok := attrsFinal[attrPolicy]; ok {
		t.Fatalf("Policy attribute still present after removing the only statement: %v", attrsFinal)
	}
}

func TestMemoryStorage_AddPermissionErrors(t *testing.T) {
	t.Parallel()

	s := NewMemoryStorage("http://localhost:4566")
	ctx := t.Context()

	_, err := s.CreateQueue(ctx, "permission-errors-queue", nil, nil)
	if err != nil {
		t.Fatal(err)
	}

	queueURL := "http://localhost:4566/000000000000/permission-errors-queue"

	tests := []struct {
		name          string
		label         string
		awsAccountIDs []string
		actions       []string
		wantCode      string
	}{
		{
			name:     "empty actions",
			label:    "Label1",
			actions:  nil,
			wantCode: errCodeMissingParameter,
		},
		{
			name:     "too many actions",
			label:    "Label2",
			actions:  []string{actionSendMessage, actionReceiveMessage, actionDeleteMessage, actionGetQueueAttributes, actionGetQueueURL, actionPurgeQueue, "ListDeadLetterSourceQueues", actionChangeMessageVisibility},
			wantCode: "OverLimit",
		},
		{
			name:          "no account ids",
			label:         "Label3",
			awsAccountIDs: nil,
			actions:       []string{actionSendMessage},
			wantCode:      errCodeInvalidParameterValue,
		},
		{
			name:          "invalid action",
			label:         "Label4",
			awsAccountIDs: []string{"111111111111"},
			actions:       []string{"CreateQueue"},
			wantCode:      errCodeInvalidParameterValue,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			err := s.AddPermission(ctx, queueURL, tt.label, tt.awsAccountIDs, tt.actions)
			expectQueueErrorCode(t, err, tt.wantCode)
		})
	}
}

func TestMemoryStorage_AddPermissionDuplicateLabel(t *testing.T) {
	t.Parallel()

	s := NewMemoryStorage("http://localhost:4566")
	ctx := t.Context()

	_, err := s.CreateQueue(ctx, "permission-dup-queue", nil, nil)
	if err != nil {
		t.Fatal(err)
	}

	queueURL := "http://localhost:4566/000000000000/permission-dup-queue"

	if err := s.AddPermission(ctx, queueURL, "DupLabel", []string{"111111111111"}, []string{actionSendMessage}); err != nil {
		t.Fatalf("AddPermission() error = %v", err)
	}

	err = s.AddPermission(ctx, queueURL, "DupLabel", []string{"222222222222"}, []string{actionReceiveMessage})
	expectQueueErrorCode(t, err, errCodeInvalidParameterValue)
}

func TestMemoryStorage_RemovePermissionUnknownLabel(t *testing.T) {
	t.Parallel()

	s := NewMemoryStorage("http://localhost:4566")
	ctx := t.Context()

	_, err := s.CreateQueue(ctx, "permission-remove-queue", nil, nil)
	if err != nil {
		t.Fatal(err)
	}

	queueURL := "http://localhost:4566/000000000000/permission-remove-queue"

	err = s.RemovePermission(ctx, queueURL, "NoSuchLabel")
	expectQueueErrorCode(t, err, errCodeInvalidParameterValue)
}

func expectQueueErrorCode(t *testing.T, err error, code string) {
	t.Helper()

	var queueErr *QueueError
	if !errors.As(err, &queueErr) {
		t.Fatalf("got err %v, want QueueError code %s", err, code)
	}

	if queueErr.Code != code {
		t.Fatalf("got QueueError code %s, want %s", queueErr.Code, code)
	}
}

func TestMemoryStorage_ReceiveMessageAfterPersistedReload(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	ctx := t.Context()

	s1 := NewMemoryStorage("http://localhost:4566", WithDataDir(dir))
	if _, err := s1.CreateQueue(ctx, "reload-queue", nil, nil); err != nil {
		t.Fatalf("CreateQueue() error = %v", err)
	}

	queueURL := "http://localhost:4566/000000000000/reload-queue"
	if _, err := s1.SendMessage(ctx, queueURL, "hello", 0, nil, "", ""); err != nil {
		t.Fatalf("SendMessage() error = %v", err)
	}

	if err := s1.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}

	s2 := NewMemoryStorage("http://localhost:4566", WithDataDir(dir))

	t.Cleanup(func() { _ = s2.Close() })

	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("ReceiveMessage() panicked after reload: %v", r)
		}
	}()

	msgs, err := s2.ReceiveMessage(ctx, queueURL, 10, 0, nil)
	if err != nil {
		t.Fatalf("ReceiveMessage() error = %v", err)
	}

	if len(msgs) != 1 || msgs[0].Body != "hello" {
		t.Fatalf("unexpected messages after reload: %#v", msgs)
	}
}

func TestMemoryStorage_InflightMessageAfterPersistedReload(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	ctx := t.Context()

	s1 := NewMemoryStorage("http://localhost:4566", WithDataDir(dir))
	if _, err := s1.CreateQueue(ctx, "inflight-queue", nil, nil); err != nil {
		t.Fatalf("CreateQueue() error = %v", err)
	}

	queueURL := "http://localhost:4566/000000000000/inflight-queue"
	if _, err := s1.SendMessage(ctx, queueURL, "work", 0, nil, "", ""); err != nil {
		t.Fatalf("SendMessage() error = %v", err)
	}

	// received but not deleted when kumo stops
	received, err := s1.ReceiveMessage(ctx, queueURL, 1, 30, nil)
	if err != nil || len(received) != 1 {
		t.Fatalf("ReceiveMessage() = %#v, %v", received, err)
	}

	if err := s1.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}

	s2 := NewMemoryStorage("http://localhost:4566", WithDataDir(dir))

	t.Cleanup(func() { _ = s2.Close() })

	attrs, err := s2.GetQueueAttributes(ctx, queueURL, []string{"All"})
	if err != nil {
		t.Fatalf("GetQueueAttributes() error = %v", err)
	}

	if attrs["ApproximateNumberOfMessagesNotVisible"] != "1" {
		t.Fatalf("ApproximateNumberOfMessagesNotVisible = %q, want 1", attrs["ApproximateNumberOfMessagesNotVisible"])
	}

	// the receipt handle still works, and the message comes back once visible
	if err := s2.ChangeMessageVisibility(ctx, queueURL, received[0].ReceiptHandle, 0); err != nil {
		t.Fatalf("ChangeMessageVisibility() error = %v", err)
	}

	msgs, err := s2.ReceiveMessage(ctx, queueURL, 10, 30, nil)
	if err != nil {
		t.Fatalf("ReceiveMessage() error = %v", err)
	}

	if len(msgs) != 1 || msgs[0].Body != "work" {
		t.Fatalf("unexpected messages after reload: %#v", msgs)
	}
}

func TestMemoryStorage_FIFODeduplicationCacheAfterReload(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	ctx := t.Context()

	attrs := map[string]string{attrFifoQueue: attrValueTrue}

	s1 := NewMemoryStorage("http://localhost:4566", WithDataDir(dir))
	if _, err := s1.CreateQueue(ctx, "reload-queue.fifo", attrs, nil); err != nil {
		t.Fatalf("CreateQueue() error = %v", err)
	}

	queueURL := "http://localhost:4566/000000000000/reload-queue.fifo"
	if _, err := s1.SendMessage(ctx, queueURL, "first", 0, nil, "group-1", "dedup-1"); err != nil {
		t.Fatalf("SendMessage() error = %v", err)
	}

	if err := s1.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}

	s2 := NewMemoryStorage("http://localhost:4566", WithDataDir(dir))

	t.Cleanup(func() { _ = s2.Close() })

	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("SendMessage() panicked after reload: %v", r)
		}
	}()

	if _, err := s2.SendMessage(ctx, queueURL, "second", 0, nil, "group-1", "dedup-2"); err != nil {
		t.Fatalf("SendMessage() error = %v", err)
	}
}

// TestMemoryStorage_NotifyReachesEveryCapturedWaiter pins the broadcast
// semantics without relying on goroutine timing. Two receivers that each
// captured the notify channel on an empty queue but have not parked on it yet
// (the gap between receiveMessagesLocked returning and the select starting)
// must both observe two back-to-back sends. A single-slot signal keeps one
// token and drops the other, so only one of them would wake.
func TestMemoryStorage_NotifyReachesEveryCapturedWaiter(t *testing.T) {
	t.Parallel()

	s := NewMemoryStorage("http://localhost:4566")
	ctx := context.Background()
	queueURL := mustCreateQueue(t, s, "notify-captured", nil)

	waiters := make([]<-chan struct{}, 2)

	for i := range waiters {
		msgs, notify, _, err := s.receiveMessagesLocked(queueURL, 1, 0)
		if err != nil {
			t.Fatalf("receiveMessagesLocked: %v", err)
		}

		if len(msgs) != 0 {
			t.Fatalf("receiveMessagesLocked on empty queue: got %d messages, want 0", len(msgs))
		}

		waiters[i] = notify
	}

	for _, body := range []string{"first", "second"} {
		if _, err := s.SendMessage(ctx, queueURL, body, 0, nil, "", ""); err != nil {
			t.Fatalf("SendMessage(%q): %v", body, err)
		}
	}

	for i, notify := range waiters {
		select {
		case <-notify:
		default:
			t.Fatalf("waiter %d was not woken by the sends", i)
		}
	}
}

func TestMD5OfMessageAttributes(t *testing.T) {
	t.Parallel()

	// Value the AWS Java SDK v2 computes for this attribute.
	got := md5OfMessageAttributes(map[string]MessageAttributeValue{
		"kind": {DataType: dataTypeString, StringValue: "order"},
	})
	if want := "8cc3ab13200b21b0d17b28c4d98ec74a"; got != want {
		t.Errorf("md5OfMessageAttributes() = %q, want %q", got, want)
	}

	if got := md5OfMessageAttributes(nil); got != "" {
		t.Errorf("md5OfMessageAttributes(nil) = %q, want empty", got)
	}
}
