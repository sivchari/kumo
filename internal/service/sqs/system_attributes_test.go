package sqs

import (
	"errors"
	"testing"
)

// testTraceHeaderMD5 is the MD5 of testTraceHeader as a system attribute,
// computed outside the code under test: MD5 over the 4-byte length-prefixed
// name, data type and value with a transport byte (1 for string) before the value.
const testTraceHeaderMD5 = "5ae4d5d7636402d80f4eb6d213245a88"

const testTraceHeader = "Root=1-5759e988-bd862e3fe1be46a994272793;Parent=53995c3f42cd8ad8;Sampled=1"

func traceHeaderAttributes() map[string]MessageSystemAttributeValue {
	return map[string]MessageSystemAttributeValue{
		systemAttributeAWSTraceHeader: {DataType: dataTypeString, StringValue: testTraceHeader},
	}
}

func TestMD5OfMessageSystemAttributes(t *testing.T) {
	t.Parallel()

	if got := md5OfMessageSystemAttributes(traceHeaderAttributes()); got != testTraceHeaderMD5 {
		t.Errorf("md5OfMessageSystemAttributes() = %q, want %q", got, testTraceHeaderMD5)
	}

	if got := md5OfMessageSystemAttributes(nil); got != "" {
		t.Errorf("md5OfMessageSystemAttributes(nil) = %q, want empty", got)
	}
}

func TestValidateMessageSystemAttributes(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		attrs   map[string]MessageSystemAttributeValue
		wantErr bool
	}{
		{name: "nil", attrs: nil},
		{name: "trace header", attrs: traceHeaderAttributes()},
		{
			name:    "unsupported name",
			attrs:   map[string]MessageSystemAttributeValue{"Other": {DataType: dataTypeString, StringValue: "v"}},
			wantErr: true,
		},
		{
			name:    "empty name",
			attrs:   map[string]MessageSystemAttributeValue{"": {DataType: dataTypeString, StringValue: "v"}},
			wantErr: true,
		},
		{
			name:    "binary type",
			attrs:   map[string]MessageSystemAttributeValue{systemAttributeAWSTraceHeader: {DataType: "Binary", BinaryValue: []byte("v")}},
			wantErr: true,
		},
		{
			name:    "number type",
			attrs:   map[string]MessageSystemAttributeValue{systemAttributeAWSTraceHeader: {DataType: "Number", StringValue: "1"}},
			wantErr: true,
		},
		{
			name:    "empty type",
			attrs:   map[string]MessageSystemAttributeValue{systemAttributeAWSTraceHeader: {StringValue: "v"}},
			wantErr: true,
		},
		{
			name:    "empty value",
			attrs:   map[string]MessageSystemAttributeValue{systemAttributeAWSTraceHeader: {DataType: dataTypeString}},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			err := validateMessageSystemAttributes(tt.attrs)
			if !tt.wantErr {
				if err != nil {
					t.Fatalf("validateMessageSystemAttributes() error = %v", err)
				}

				return
			}

			var qErr *QueueError
			if !errors.As(err, &qErr) || qErr.Code != errCodeInvalidParameterValue {
				t.Fatalf("validateMessageSystemAttributes() error = %v, want %s", err, errCodeInvalidParameterValue)
			}
		})
	}
}

func TestMemoryStorage_SendMessage_SystemAttributes(t *testing.T) {
	t.Parallel()

	s := NewMemoryStorage("http://localhost:4566")
	ctx := t.Context()

	queue, err := s.CreateQueue(ctx, "trace-queue", nil, nil)
	if err != nil {
		t.Fatalf("CreateQueue() error = %v", err)
	}

	if _, err := s.SendMessage(ctx, queue.URL, "bad", 0, nil, "", "",
		WithMessageSystemAttributes(map[string]MessageSystemAttributeValue{"Other": {DataType: dataTypeString, StringValue: "v"}})); err == nil {
		t.Fatal("SendMessage() with an unsupported system attribute succeeded, want error")
	}

	if _, err := s.SendMessage(ctx, queue.URL, "traced", 0, nil, "", "", WithMessageSystemAttributes(traceHeaderAttributes())); err != nil {
		t.Fatalf("SendMessage() error = %v", err)
	}

	if _, err := s.SendMessage(ctx, queue.URL, "plain", 0, nil, "", ""); err != nil {
		t.Fatalf("SendMessage() error = %v", err)
	}

	msgs, err := s.ReceiveMessage(ctx, queue.URL, 10, 0, nil)
	if err != nil {
		t.Fatalf("ReceiveMessage() error = %v", err)
	}

	if len(msgs) != 2 {
		t.Fatalf("ReceiveMessage() returned %d messages, want 2 (the rejected send must not enqueue)", len(msgs))
	}

	if got := msgs[0].Attributes[systemAttributeAWSTraceHeader]; got != testTraceHeader {
		t.Errorf("traced message AWSTraceHeader = %q, want %q", got, testTraceHeader)
	}

	if _, ok := msgs[1].Attributes[systemAttributeAWSTraceHeader]; ok {
		t.Error("plain message has an AWSTraceHeader attribute, want none")
	}
}

func TestMemoryStorage_SystemAttributesSurviveReload(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	ctx := t.Context()

	s1 := NewMemoryStorage("http://localhost:4566", WithDataDir(dir))

	queue, err := s1.CreateQueue(ctx, "persist-trace", nil, nil)
	if err != nil {
		t.Fatalf("CreateQueue() error = %v", err)
	}

	if _, err := s1.SendMessage(ctx, queue.URL, "traced", 0, nil, "", "", WithMessageSystemAttributes(traceHeaderAttributes())); err != nil {
		t.Fatalf("SendMessage() error = %v", err)
	}

	if err := s1.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}

	s2 := NewMemoryStorage("http://localhost:4566", WithDataDir(dir))

	t.Cleanup(func() { _ = s2.Close() })

	msgs, err := s2.ReceiveMessage(ctx, queue.URL, 1, 0, nil)
	if err != nil || len(msgs) != 1 {
		t.Fatalf("ReceiveMessage() = %#v, %v", msgs, err)
	}

	if got := md5OfMessageSystemAttributes(msgs[0].MessageSystemAttributes); got != testTraceHeaderMD5 {
		t.Errorf("reloaded system attributes MD5 = %q", got)
	}

	if got := msgs[0].Attributes[systemAttributeAWSTraceHeader]; got != testTraceHeader {
		t.Errorf("reloaded AWSTraceHeader = %q, want %q", got, testTraceHeader)
	}
}

func TestMemoryStorage_SendMessage_FIFOSystemAttributes(t *testing.T) {
	t.Parallel()

	s := NewMemoryStorage("http://localhost:4566")
	ctx := t.Context()

	queue, err := s.CreateQueue(ctx, "trace.fifo", map[string]string{attrFifoQueue: attrValueTrue}, nil)
	if err != nil {
		t.Fatalf("CreateQueue() error = %v", err)
	}

	first, err := s.SendMessage(ctx, queue.URL, "traced", 0, nil, "g1", "d1", WithMessageSystemAttributes(traceHeaderAttributes()))
	if err != nil {
		t.Fatalf("SendMessage() error = %v", err)
	}

	// A deduplicated send returns the original message, system attributes included.
	dup, err := s.SendMessage(ctx, queue.URL, "traced", 0, nil, "g1", "d1", WithMessageSystemAttributes(traceHeaderAttributes()))
	if err != nil {
		t.Fatalf("SendMessage() duplicate error = %v", err)
	}

	if dup.MessageID != first.MessageID {
		t.Fatalf("duplicate MessageID = %q, want %q", dup.MessageID, first.MessageID)
	}

	if got := md5OfMessageSystemAttributes(dup.MessageSystemAttributes); got != testTraceHeaderMD5 {
		t.Errorf("duplicate system attributes MD5 = %q", got)
	}
}

func TestMemoryStorage_DeadLetterQueueKeepsSystemAttributes(t *testing.T) {
	t.Parallel()

	s := NewMemoryStorage("http://localhost:4566")
	ctx := t.Context()

	dlq, err := s.CreateQueue(ctx, "trace-dlq", nil, nil)
	if err != nil {
		t.Fatalf("CreateQueue(dlq) error = %v", err)
	}

	src, err := s.CreateQueue(ctx, "trace-src", map[string]string{
		"RedrivePolicy": `{"deadLetterTargetArn":"` + dlq.ARN + `","maxReceiveCount":"1"}`,
	}, nil)
	if err != nil {
		t.Fatalf("CreateQueue(src) error = %v", err)
	}

	if _, err := s.SendMessage(ctx, src.URL, "traced", 0, nil, "", "", WithMessageSystemAttributes(traceHeaderAttributes())); err != nil {
		t.Fatalf("SendMessage() error = %v", err)
	}

	// The first receive uses the single allowed attempt; once its visibility
	// timeout ends, the second receive exceeds maxReceiveCount and redrives it.
	first, err := s.ReceiveMessage(ctx, src.URL, 1, 0, nil)
	if err != nil || len(first) != 1 {
		t.Fatalf("ReceiveMessage(src) = %#v, %v", first, err)
	}

	if err := s.ChangeMessageVisibility(ctx, src.URL, first[0].ReceiptHandle, 0); err != nil {
		t.Fatalf("ChangeMessageVisibility() error = %v", err)
	}

	if _, err := s.ReceiveMessage(ctx, src.URL, 1, 0, nil); err != nil {
		t.Fatalf("ReceiveMessage(src) redrive error = %v", err)
	}

	msgs, err := s.ReceiveMessage(ctx, dlq.URL, 1, 0, nil)
	if err != nil || len(msgs) != 1 {
		t.Fatalf("ReceiveMessage(dlq) = %#v, %v", msgs, err)
	}

	if got := md5OfMessageSystemAttributes(msgs[0].MessageSystemAttributes); got != testTraceHeaderMD5 {
		t.Errorf("DLQ system attributes MD5 = %q", got)
	}

	if got := msgs[0].Attributes[systemAttributeAWSTraceHeader]; got != testTraceHeader {
		t.Errorf("DLQ AWSTraceHeader = %q, want %q", got, testTraceHeader)
	}
}
