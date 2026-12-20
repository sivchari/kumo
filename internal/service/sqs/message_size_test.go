package sqs

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

func tooLongMessage(maximum int) string {
	return "One or more parameters are invalid. Reason: Message must be shorter than " + strconv.Itoa(maximum) + " bytes."
}

func TestMessageSize(t *testing.T) {
	t.Parallel()

	attrs := map[string]MessageAttributeValue{
		"name": {DataType: "String", StringValue: "value"},
		"blob": {DataType: "Binary", BinaryValue: []byte{1, 2, 3}},
	}

	// Every part of an attribute counts: name, data type and value.
	want := len("body") + len("name") + len("String") + len("value") + len("blob") + len("Binary") + 3
	if got := messageSize("body", attrs); got != want {
		t.Errorf("messageSize() = %d, want %d", got, want)
	}

	if got := messageSize("body", nil); got != len("body") {
		t.Errorf("messageSize() without attributes = %d, want %d", got, len("body"))
	}
}

func TestMemoryStorage_SendMessage_MaximumMessageSize(t *testing.T) {
	t.Parallel()

	const maximum = minMaximumMessageSize

	attrs := map[string]MessageAttributeValue{"k": {DataType: "String", StringValue: "v"}}
	attributesSize := messageSize("", attrs)

	tests := []struct {
		name  string
		body  string
		attrs map[string]MessageAttributeValue
		opts  []SendOption
		fail  bool
	}{
		{name: "body at the limit", body: strings.Repeat("x", maximum)},
		{name: "body one past the limit", body: strings.Repeat("x", maximum+1), fail: true},
		{name: "attributes count toward the limit", body: strings.Repeat("x", maximum-attributesSize), attrs: attrs},
		{name: "attributes push it past", body: strings.Repeat("x", maximum-attributesSize+1), attrs: attrs, fail: true},
		{name: "service delivery is not bounded", body: strings.Repeat("x", maximum+1), opts: []SendOption{WithServiceDelivery()}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			s := NewMemoryStorage(testBaseURL)
			url := mustCreateQueue(t, s, "bounded", map[string]string{queueAttrMaximumMessageSize: strconv.Itoa(maximum)})

			_, err := s.SendMessage(t.Context(), url, tt.body, 0, tt.attrs, "", "", tt.opts...)
			if tt.fail {
				assertQueueError(t, err, errCodeInvalidParameterValue, tooLongMessage(maximum))

				if got := allQueueAttributes(t, s, url)[queueAttrApproximateNumberOfMessages]; got != "0" {
					t.Errorf("ApproximateNumberOfMessages = %s, want a refused send to store nothing", got)
				}

				return
			}

			if err != nil {
				t.Fatalf("SendMessage() error = %v", err)
			}
		})
	}
}

// A refused message must not leave its deduplication ID behind, or the resend of
// a shortened message would be taken for a duplicate.
func TestMemoryStorage_SendMessage_RefusedSizeRecordsNoDeduplicationID(t *testing.T) {
	t.Parallel()

	s := NewMemoryStorage(testBaseURL)
	url := mustCreateQueue(t, s, "bounded.fifo", map[string]string{
		queueAttrFifoQueue:          attrValueTrue,
		queueAttrMaximumMessageSize: strconv.Itoa(minMaximumMessageSize),
	})

	_, err := s.SendMessage(t.Context(), url, strings.Repeat("x", minMaximumMessageSize+1), 0, nil, "g", "d")
	assertQueueError(t, err, errCodeInvalidParameterValue, tooLongMessage(minMaximumMessageSize))

	first, err := s.SendMessage(t.Context(), url, "short", 0, nil, "g", "d")
	if err != nil {
		t.Fatalf("SendMessage() error = %v", err)
	}

	if first.SequenceNumber != "1" {
		t.Errorf("SequenceNumber = %s, want the refused send not to consume one", first.SequenceNumber)
	}
}

func TestMemoryStorage_SendMessage_DefaultMaximumOnLegacyQueue(t *testing.T) {
	t.Parallel()

	s := NewMemoryStorage(testBaseURL)
	url := mustCreateQueue(t, s, "legacy", nil)

	// A queue persisted without the attribute carries a zero, not a limit of zero.
	queue, err := s.GetQueue(t.Context(), url)
	if err != nil {
		t.Fatalf("GetQueue() error = %v", err)
	}

	queue.MaxMessageSize = 0

	if _, err := s.SendMessage(t.Context(), url, "body", 0, nil, "", ""); err != nil {
		t.Fatalf("SendMessage() error = %v", err)
	}
}

func TestMemoryStorage_SendMessage_DeduplicationScope(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		scope string
		// sendsDeduplicated lists, per second-send, whether it is a duplicate.
		secondGroup   string
		wantDuplicate bool
	}{
		{name: "queue scope, same group", scope: deduplicationScopeQueue, secondGroup: "g1", wantDuplicate: true},
		{name: "queue scope, other group", scope: deduplicationScopeQueue, secondGroup: "g2", wantDuplicate: true},
		{name: "message group scope, same group", scope: deduplicationScopeMessageGroup, secondGroup: "g1", wantDuplicate: true},
		{name: "message group scope, other group", scope: deduplicationScopeMessageGroup, secondGroup: "g2", wantDuplicate: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			s := NewMemoryStorage(testBaseURL)
			url := mustCreateQueue(t, s, "scoped.fifo", map[string]string{
				queueAttrFifoQueue:          attrValueTrue,
				queueAttrDeduplicationScope: tt.scope,
			})

			first, err := s.SendMessage(t.Context(), url, "payload", 0, nil, "g1", "same-id")
			if err != nil {
				t.Fatalf("SendMessage() error = %v", err)
			}

			second, err := s.SendMessage(t.Context(), url, "payload", 0, nil, tt.secondGroup, "same-id")
			if err != nil {
				t.Fatalf("SendMessage() error = %v", err)
			}

			if duplicate := second.MessageID == first.MessageID; duplicate != tt.wantDuplicate {
				t.Errorf("duplicate = %v, want %v", duplicate, tt.wantDuplicate)
			}

			wantCount := "2"
			if tt.wantDuplicate {
				wantCount = "1"
			}

			if got := allQueueAttributes(t, s, url)[queueAttrApproximateNumberOfMessages]; got != wantCount {
				t.Errorf("ApproximateNumberOfMessages = %s, want %s", got, wantCount)
			}
		})
	}
}

// Content-based deduplication follows the scope too: the same body in two groups
// is one message at queue scope and two at message group scope.
func TestMemoryStorage_SendMessage_ContentDeduplicationScope(t *testing.T) {
	t.Parallel()

	s := NewMemoryStorage(testBaseURL)
	url := mustCreateQueue(t, s, "content.fifo", map[string]string{
		queueAttrFifoQueue:                 attrValueTrue,
		queueAttrContentBasedDeduplication: attrValueTrue,
		queueAttrDeduplicationScope:        deduplicationScopeMessageGroup,
		queueAttrFifoThroughputLimit:       throughputLimitPerMessageGroup,
	})

	for _, group := range []string{"g1", "g2", "g1"} {
		if _, err := s.SendMessage(t.Context(), url, "same body", 0, nil, group, ""); err != nil {
			t.Fatalf("SendMessage(%s) error = %v", group, err)
		}
	}

	if got := allQueueAttributes(t, s, url)[queueAttrApproximateNumberOfMessages]; got != "2" {
		t.Errorf("ApproximateNumberOfMessages = %s, want one message per group", got)
	}
}

func batchRequest(t *testing.T, svc *Service, body string) (int, string) {
	t.Helper()

	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/x-amz-json-1.0")

	rec := httptest.NewRecorder()
	svc.SendMessageBatch(rec, req)

	return rec.Code, rec.Body.String()
}

func TestService_SendMessageBatch_PayloadCeiling(t *testing.T) {
	t.Parallel()

	storage := NewMemoryStorage(testBaseURL)
	svc := New(storage, testBaseURL)
	url := mustCreateQueue(t, storage, "batched", nil)

	entry := func(id string, size int) string {
		return `{"Id":"` + id + `","MessageBody":"` + strings.Repeat("x", size) + `"}`
	}

	half := maxBatchPayloadBytes / 2

	tests := []struct {
		name     string
		queueURL string
		entries  []string
		wantCode int
		want     string
	}{
		{name: "at the ceiling", queueURL: url, entries: []string{entry("a", half), entry("b", half)}, wantCode: http.StatusOK, want: `"Successful"`},
		{
			name: "one byte past", queueURL: url, entries: []string{entry("a", half), entry("b", half+1)},
			wantCode: http.StatusBadRequest,
			want:     `"Batch requests cannot be longer than 1048576 bytes. You have sent 1048577 bytes."`,
		},
		{
			name: "missing queue is reported first", queueURL: url + "-absent", entries: []string{entry("a", half), entry("b", half+1)},
			wantCode: http.StatusBadRequest, want: ErrQueueDoesNotExist.Code,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			code, body := batchRequest(t, svc, `{"QueueUrl":"`+tt.queueURL+`","Entries":[`+strings.Join(tt.entries, ",")+`]}`)
			if code != tt.wantCode || !strings.Contains(body, tt.want) {
				t.Errorf("response = %d %.200s, want %d containing %s", code, body, tt.wantCode, tt.want)
			}
		})
	}
}

// An entry over the queue's own limit fails alone, worded as a batch entry.
func TestService_SendMessageBatch_EntryOverQueueMaximum(t *testing.T) {
	t.Parallel()

	storage := NewMemoryStorage(testBaseURL)
	svc := New(storage, testBaseURL)
	url := mustCreateQueue(t, storage, "small", map[string]string{queueAttrMaximumMessageSize: strconv.Itoa(minMaximumMessageSize)})

	code, body := batchRequest(t, svc, `{"QueueUrl":"`+url+`","Entries":[`+
		`{"Id":"fits","MessageBody":"ok"},`+
		`{"Id":"over","MessageBody":"`+strings.Repeat("x", minMaximumMessageSize+1)+`"}]}`)
	if code != http.StatusOK {
		t.Fatalf("status = %d, want 200 with the failure reported per entry: %s", code, body)
	}

	for _, want := range []string{
		`"Id":"fits"`,
		`"Id":"over"`,
		`"Code":"InvalidParameterValue"`,
		`"Message":"One or more parameters cannot be validated. Reason: Message must be shorter than 1024 bytes."`,
		`"SenderFault":true`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("response %s lacks %s", body, want)
		}
	}
}
