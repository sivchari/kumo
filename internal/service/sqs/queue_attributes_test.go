package sqs

import (
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"
)

const (
	testBaseURL      = "http://localhost:4566"
	testKMSKey       = "alias/aws/sqs"
	unknownAttribute = "Bogus"

	pairingRuleMessage = "Invalid value for the parameter FifoThroughputLimit. Reason: To set FifoThroughputLimit to perMessageGroupId, the DeduplicationScope must be messageGroup."
)

// allQueueAttributes reads every attribute the queue reports.
func allQueueAttributes(t *testing.T, s *MemoryStorage, queueURL string) map[string]string {
	t.Helper()

	attrs, err := s.GetQueueAttributes(t.Context(), queueURL, []string{queueAttrAll})
	if err != nil {
		t.Fatalf("GetQueueAttributes(All) error = %v", err)
	}

	return attrs
}

func assertQueueError(t *testing.T, err error, code, message string) {
	t.Helper()

	var qErr *QueueError
	if !errors.As(err, &qErr) {
		t.Fatalf("error = %v, want a QueueError", err)
	}

	if qErr.Code != code || qErr.Message != message {
		t.Errorf("error = {%s, %q}, want {%s, %q}", qErr.Code, qErr.Message, code, message)
	}
}

// standardQueueAttributes is what GetQueueAttributes(All) reports for a new
// standard queue besides the ARN and the two timestamps.
func standardQueueAttributes() map[string]string {
	return map[string]string{
		queueAttrDelaySeconds:                  "0",
		queueAttrMaximumMessageSize:            "1048576",
		queueAttrMessageRetentionPeriod:        "345600",
		queueAttrReceiveMessageWaitTime:        "0",
		queueAttrVisibilityTimeout:             "30",
		queueAttrSqsManagedSseEnabled:          attrValueTrue,
		queueAttrApproximateNumberOfMessages:   "0",
		queueAttrApproximateMessagesDelayed:    "0",
		queueAttrApproximateMessagesNotVisible: "0",
	}
}

func fifoQueueAttributes() map[string]string {
	attrs := standardQueueAttributes()
	attrs[queueAttrFifoQueue] = attrValueTrue
	attrs[queueAttrContentBasedDeduplication] = attrValueFalse
	attrs[queueAttrDeduplicationScope] = deduplicationScopeQueue
	attrs[queueAttrFifoThroughputLimit] = throughputLimitPerQueue

	return attrs
}

func TestMemoryStorage_GetQueueAttributes_DefaultAttributes(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		queueName string
		attrs     map[string]string
		want      map[string]string
	}{
		{name: "standard queue", queueName: "default-standard", want: standardQueueAttributes()},
		{
			name:      "FIFO queue",
			queueName: "default-fifo.fifo",
			attrs:     map[string]string{queueAttrFifoQueue: attrValueTrue},
			want:      fifoQueueAttributes(),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			s := NewMemoryStorage(testBaseURL)

			queue, err := s.CreateQueue(t.Context(), tt.queueName, tt.attrs, nil)
			if err != nil {
				t.Fatalf("CreateQueue() error = %v", err)
			}

			got := allQueueAttributes(t, s, queue.URL)

			for _, name := range []string{queueAttrQueueArn, queueAttrCreatedTimestamp, queueAttrLastModifiedTimestamp} {
				if got[name] == "" {
					t.Errorf("attribute %s missing from %v", name, got)
				}

				delete(got, name)
			}

			if !maps.Equal(got, tt.want) {
				t.Errorf("attributes = %v, want %v", got, tt.want)
			}
		})
	}
}

var encryptionCases = []struct {
	name  string
	steps []map[string]string
	want  map[string]string
}{
	{
		name:  "KMS key takes the queue off SSE-SQS and reports the default reuse period",
		steps: []map[string]string{{queueAttrKmsMasterKeyID: testKMSKey}},
		want: map[string]string{
			queueAttrKmsMasterKeyID:               testKMSKey,
			queueAttrKmsDataKeyReusePeriodSeconds: "300",
			queueAttrSqsManagedSseEnabled:         attrValueFalse,
		},
	},
	{
		name:  "reuse period set with the key is reported",
		steps: []map[string]string{{queueAttrKmsMasterKeyID: testKMSKey, queueAttrKmsDataKeyReusePeriodSeconds: "900"}},
		want: map[string]string{
			queueAttrKmsMasterKeyID:               testKMSKey,
			queueAttrKmsDataKeyReusePeriodSeconds: "900",
			queueAttrSqsManagedSseEnabled:         attrValueFalse,
		},
	},
	{
		name:  "SSE-SQS disabled",
		steps: []map[string]string{{queueAttrSqsManagedSseEnabled: attrValueFalse}},
		want:  map[string]string{queueAttrSqsManagedSseEnabled: attrValueFalse},
	},
	{
		name:  "enabling SSE-SQS takes the queue off its KMS key",
		steps: []map[string]string{{queueAttrKmsMasterKeyID: testKMSKey}, {queueAttrSqsManagedSseEnabled: attrValueTrue}},
		want:  map[string]string{queueAttrSqsManagedSseEnabled: attrValueTrue},
	},
	{
		name:  "clearing the KMS key does not put the queue back on SSE-SQS",
		steps: []map[string]string{{queueAttrKmsMasterKeyID: testKMSKey}, {queueAttrKmsMasterKeyID: ""}},
		want:  map[string]string{queueAttrSqsManagedSseEnabled: attrValueFalse},
	},
}

func TestMemoryStorage_QueueEncryption(t *testing.T) {
	t.Parallel()

	for _, tt := range encryptionCases {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			s := NewMemoryStorage(testBaseURL)

			queue, err := s.CreateQueue(t.Context(), "encryption-queue", nil, nil)
			if err != nil {
				t.Fatalf("CreateQueue() error = %v", err)
			}

			for _, step := range tt.steps {
				if err := s.SetQueueAttributes(t.Context(), queue.URL, step); err != nil {
					t.Fatalf("SetQueueAttributes(%v) error = %v", step, err)
				}
			}

			got := allQueueAttributes(t, s, queue.URL)

			for _, name := range []string{queueAttrSqsManagedSseEnabled, queueAttrKmsMasterKeyID, queueAttrKmsDataKeyReusePeriodSeconds} {
				if got[name] != tt.want[name] {
					t.Errorf("%s = %q, want %q", name, got[name], tt.want[name])
				}
			}
		})
	}
}

func TestMemoryStorage_QueueEncryption_BothOptionsRefused(t *testing.T) {
	t.Parallel()

	attrs := map[string]string{queueAttrSqsManagedSseEnabled: attrValueTrue, queueAttrKmsMasterKeyID: testKMSKey}

	s := NewMemoryStorage(testBaseURL)

	_, err := s.CreateQueue(t.Context(), "both-encryptions", attrs, nil)
	assertQueueError(t, err, errCodeInvalidAttributeName, messageBothEncryptionOptions)

	if _, err := s.GetQueueURL(t.Context(), "both-encryptions"); !errors.Is(err, ErrQueueDoesNotExist) {
		t.Errorf("GetQueueURL() error = %v, want the refused queue not to exist", err)
	}

	queue, err := s.CreateQueue(t.Context(), "one-encryption", nil, nil)
	if err != nil {
		t.Fatalf("CreateQueue() error = %v", err)
	}

	err = s.SetQueueAttributes(t.Context(), queue.URL, attrs)
	assertQueueError(t, err, errCodeInvalidAttributeName, messageBothEncryptionOptions)

	if got := allQueueAttributes(t, s, queue.URL)[queueAttrSqsManagedSseEnabled]; got != attrValueTrue {
		t.Errorf("SqsManagedSseEnabled = %q after a refused call, want %q", got, attrValueTrue)
	}
}

type attributeRefusalCase struct {
	name      string
	queueName string
	onCreate  bool
	attrs     map[string]string
	wantCode  string
	wantMsg   string
}

// invalidValue is the message SQS gives a value outside the range or form of
// its attribute.
func invalidValue(attribute string) string {
	return "Invalid value for the parameter " + attribute + "."
}

func unknownName(attribute string) string {
	return "Unknown Attribute " + attribute + "."
}

var attributeRefusalCases = []attributeRefusalCase{
	{
		name: "create rejects an unknown name", queueName: "refusal-create", onCreate: true,
		attrs:    map[string]string{unknownAttribute: "1"},
		wantCode: errCodeInvalidAttributeName, wantMsg: unknownName(unknownAttribute),
	},
	{
		name: "set rejects an unknown name", queueName: "refusal-set",
		attrs:    map[string]string{unknownAttribute: "1"},
		wantCode: errCodeInvalidAttributeName, wantMsg: unknownName(unknownAttribute),
	},
	{
		name: "read-only attributes are not settable", queueName: "refusal-read-only",
		attrs:    map[string]string{queueAttrQueueArn: "arn"},
		wantCode: errCodeInvalidAttributeName, wantMsg: unknownName(queueAttrQueueArn),
	},
	{
		name: "create judges the unknown name before the bad value", queueName: "refusal-create-order", onCreate: true,
		attrs:    map[string]string{queueAttrMessageRetentionPeriod: "1", unknownAttribute: "1"},
		wantCode: errCodeInvalidAttributeName, wantMsg: unknownName(unknownAttribute),
	},
	{
		name: "set judges the bad value before the unknown name", queueName: "refusal-set-order",
		attrs:    map[string]string{queueAttrMessageRetentionPeriod: "1", unknownAttribute: "1"},
		wantCode: errCodeInvalidAttributeValue, wantMsg: invalidValue(queueAttrMessageRetentionPeriod),
	},
	{
		name: "maximum message size above 1 MiB", queueName: "refusal-max-size",
		attrs:    map[string]string{queueAttrMaximumMessageSize: "1048577"},
		wantCode: errCodeInvalidAttributeValue, wantMsg: invalidValue(queueAttrMaximumMessageSize),
	},
	{
		name: "maximum message size below 1 KiB", queueName: "refusal-max-size-low",
		attrs:    map[string]string{queueAttrMaximumMessageSize: "1023"},
		wantCode: errCodeInvalidAttributeValue, wantMsg: invalidValue(queueAttrMaximumMessageSize),
	},
	{
		name: "data key reuse period out of range", queueName: "refusal-reuse",
		attrs:    map[string]string{queueAttrKmsDataKeyReusePeriodSeconds: "59"},
		wantCode: errCodeInvalidAttributeValue, wantMsg: invalidValue(queueAttrKmsDataKeyReusePeriodSeconds),
	},
	{
		name: "SqsManagedSseEnabled is not a boolean", queueName: "refusal-bool",
		attrs:    map[string]string{queueAttrSqsManagedSseEnabled: "yes"},
		wantCode: errCodeInvalidAttributeValue, wantMsg: invalidValue(queueAttrSqsManagedSseEnabled),
	},
	{
		name: "FIFO attribute on a standard queue", queueName: "refusal-fifo-only",
		attrs:    map[string]string{queueAttrContentBasedDeduplication: attrValueTrue},
		wantCode: errCodeInvalidAttributeName, wantMsg: unknownName(queueAttrContentBasedDeduplication),
	},
	{
		name: "FifoQueue cannot be set on a standard queue", queueName: "refusal-fifo-queue",
		attrs:    map[string]string{queueAttrFifoQueue: attrValueTrue},
		wantCode: errCodeInvalidAttributeName, wantMsg: unknownName(queueAttrFifoQueue),
	},
	{
		name: "FifoQueue cannot be changed on a FIFO queue", queueName: "refusal-fifo-queue.fifo",
		attrs:    map[string]string{queueAttrFifoQueue: attrValueTrue},
		wantCode: errCodeInvalidAttributeValue, wantMsg: invalidValue(queueAttrFifoQueue) + " Reason: Modifying queue type is not supported.",
	},
	{
		name: "unsupported deduplication scope", queueName: "refusal-scope.fifo",
		attrs:    map[string]string{queueAttrDeduplicationScope: "group"},
		wantCode: errCodeInvalidAttributeValue, wantMsg: invalidValue(queueAttrDeduplicationScope) + " Reason: not a supported value.",
	},
	{
		name: "per message group throughput needs the message group scope", queueName: "refusal-throughput.fifo",
		attrs:    map[string]string{queueAttrFifoThroughputLimit: throughputLimitPerMessageGroup},
		wantCode: errCodeInvalidAttributeValue, wantMsg: pairingRuleMessage,
	},
}

func TestMemoryStorage_QueueAttributes_Refusals(t *testing.T) {
	t.Parallel()

	for _, tt := range attributeRefusalCases {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			s := NewMemoryStorage(testBaseURL)

			if tt.onCreate {
				_, err := s.CreateQueue(t.Context(), tt.queueName, tt.attrs, nil)
				assertQueueError(t, err, tt.wantCode, tt.wantMsg)

				return
			}

			queue, err := s.CreateQueue(t.Context(), tt.queueName, fifoAttributes(tt.queueName), nil)
			if err != nil {
				t.Fatalf("CreateQueue() error = %v", err)
			}

			before := allQueueAttributes(t, s, queue.URL)

			err = s.SetQueueAttributes(t.Context(), queue.URL, tt.attrs)
			assertQueueError(t, err, tt.wantCode, tt.wantMsg)

			after := allQueueAttributes(t, s, queue.URL)
			if !maps.Equal(before, after) {
				t.Errorf("a refused SetQueueAttributes changed the queue: before %v, after %v", before, after)
			}
		})
	}
}

// fifoAttributes returns the attributes that create a FIFO queue when the name
// ends with .fifo.
func fifoAttributes(name string) map[string]string {
	if strings.HasSuffix(name, ".fifo") {
		return map[string]string{queueAttrFifoQueue: attrValueTrue}
	}

	return nil
}

func TestMemoryStorage_FifoQueueAttributes_HighThroughput(t *testing.T) {
	t.Parallel()

	s := NewMemoryStorage(testBaseURL)

	queue, err := s.CreateQueue(t.Context(), "high-throughput.fifo", map[string]string{
		queueAttrFifoQueue:           attrValueTrue,
		queueAttrDeduplicationScope:  deduplicationScopeMessageGroup,
		queueAttrFifoThroughputLimit: throughputLimitPerMessageGroup,
	}, nil)
	if err != nil {
		t.Fatalf("CreateQueue() error = %v", err)
	}

	got := allQueueAttributes(t, s, queue.URL)
	if got[queueAttrDeduplicationScope] != deduplicationScopeMessageGroup || got[queueAttrFifoThroughputLimit] != throughputLimitPerMessageGroup {
		t.Fatalf("high throughput attributes = %v", got)
	}

	// Leaving the message group scope while the per message group limit stands
	// would break the pairing rule.
	err = s.SetQueueAttributes(t.Context(), queue.URL, map[string]string{queueAttrDeduplicationScope: deduplicationScopeQueue})
	assertQueueError(t, err, errCodeInvalidAttributeValue, pairingRuleMessage)

	err = s.SetQueueAttributes(t.Context(), queue.URL, map[string]string{
		queueAttrDeduplicationScope:  deduplicationScopeQueue,
		queueAttrFifoThroughputLimit: throughputLimitPerQueue,
	})
	if err != nil {
		t.Fatalf("SetQueueAttributes() error = %v", err)
	}
}

// FifoQueue only designates a FIFO queue, so any value but "true" names an
// attribute a create does not have, and no queue is left behind.
func TestMemoryStorage_CreateQueue_FifoQueueNotTrueIsRefused(t *testing.T) {
	t.Parallel()

	for _, value := range []string{attrValueFalse, "TRUE", "True", "1", "0", " true", "true ", "", "yes"} {
		t.Run(value, func(t *testing.T) {
			t.Parallel()

			s := NewMemoryStorage(testBaseURL)

			_, err := s.CreateQueue(t.Context(), "explicitly-standard", map[string]string{queueAttrFifoQueue: value}, nil)
			assertQueueError(t, err, errCodeInvalidAttributeName, unknownName(queueAttrFifoQueue))

			if _, err := s.GetQueueURL(t.Context(), "explicitly-standard"); !errors.Is(err, ErrQueueDoesNotExist) {
				t.Errorf("GetQueueURL() error = %v, want the refused create to leave no queue", err)
			}
		})
	}
}

func TestMemoryStorage_GetQueueAttributes_Names(t *testing.T) {
	t.Parallel()

	s := NewMemoryStorage(testBaseURL)

	queue, err := s.CreateQueue(t.Context(), "names-queue", nil, nil)
	if err != nil {
		t.Fatalf("CreateQueue() error = %v", err)
	}

	// A FIFO-only name is a defined attribute, which a standard queue lacks.
	got, err := s.GetQueueAttributes(t.Context(), queue.URL, []string{queueAttrFifoQueue, queueAttrDeduplicationScope, queueAttrRedriveAllowPolicy})
	if err != nil {
		t.Fatalf("GetQueueAttributes() error = %v", err)
	}

	if len(got) != 0 {
		t.Errorf("attributes = %v, want none", got)
	}

	_, err = s.GetQueueAttributes(t.Context(), queue.URL, []string{queueAttrVisibilityTimeout, unknownAttribute})
	assertQueueError(t, err, errCodeInvalidAttributeName, unknownName(unknownAttribute))

	_, err = s.GetQueueAttributes(t.Context(), testBaseURL+"/000000000000/missing", []string{unknownAttribute})
	if !errors.Is(err, ErrQueueDoesNotExist) {
		t.Errorf("error = %v, want the missing queue to be reported before the attribute name", err)
	}
}

func TestMemoryStorage_RedrivePolicies(t *testing.T) {
	t.Parallel()

	const (
		allowPolicy = `{"redrivePermission":"denyAll"}`
		redrive     = `{"deadLetterTargetArn":"arn:aws:sqs:us-east-1:000000000000:dlq","maxReceiveCount":"3"}`
	)

	s := NewMemoryStorage(testBaseURL)

	if _, err := s.CreateQueue(t.Context(), "dlq", nil, nil); err != nil {
		t.Fatalf("CreateQueue(dlq) error = %v", err)
	}

	queue, err := s.CreateQueue(t.Context(), "redrive-queue", nil, nil)
	if err != nil {
		t.Fatalf("CreateQueue() error = %v", err)
	}

	got := allQueueAttributes(t, s, queue.URL)
	for _, name := range []string{attrPolicy, queueAttrRedrivePolicy, queueAttrRedriveAllowPolicy} {
		if _, ok := got[name]; ok {
			t.Errorf("%s reported on a queue that never set it", name)
		}
	}

	err = s.SetQueueAttributes(t.Context(), queue.URL, map[string]string{queueAttrRedriveAllowPolicy: allowPolicy, queueAttrRedrivePolicy: redrive})
	if err != nil {
		t.Fatalf("SetQueueAttributes() error = %v", err)
	}

	got = allQueueAttributes(t, s, queue.URL)
	// The policy is reported in SQS's rendering: the count as a number.
	const wantRedrive = `{"deadLetterTargetArn":"arn:aws:sqs:us-east-1:000000000000:dlq","maxReceiveCount":3}`
	if got[queueAttrRedriveAllowPolicy] != allowPolicy || got[queueAttrRedrivePolicy] != wantRedrive {
		t.Fatalf("redrive attributes = %v", got)
	}

	// CreateQueue returned a copy, so the queue is read again.
	if queue = mustGetQueue(t, s, queue.URL); queue.MaxReceiveCount != 3 {
		t.Fatalf("MaxReceiveCount = %d, want 3", queue.MaxReceiveCount)
	}

	err = s.SetQueueAttributes(t.Context(), queue.URL, map[string]string{queueAttrRedriveAllowPolicy: "", queueAttrRedrivePolicy: ""})
	if err != nil {
		t.Fatalf("SetQueueAttributes() error = %v", err)
	}

	got = allQueueAttributes(t, s, queue.URL)
	for _, name := range []string{queueAttrRedriveAllowPolicy, queueAttrRedrivePolicy} {
		if _, ok := got[name]; ok {
			t.Errorf("%s still reported after it was cleared", name)
		}
	}

	if queue = mustGetQueue(t, s, queue.URL); queue.MaxReceiveCount != 0 || queue.DeadLetterTargetArn != "" {
		t.Errorf("clearing RedrivePolicy left MaxReceiveCount = %d, DeadLetterTargetArn = %q", queue.MaxReceiveCount, queue.DeadLetterTargetArn)
	}
}

func mustGetQueue(t *testing.T, s *MemoryStorage, queueURL string) *Queue {
	t.Helper()

	queue, err := s.GetQueue(t.Context(), queueURL)
	if err != nil {
		t.Fatalf("GetQueue() error = %v", err)
	}

	return queue
}

func TestValidateQueueAttributes_FaultOrderIsStable(t *testing.T) {
	t.Parallel()

	const runs = 20

	attrs := map[string]string{
		queueAttrVisibilityTimeout:      "-1",
		queueAttrDelaySeconds:           "901",
		queueAttrReceiveMessageWaitTime: "soon",
		queueAttrDeduplicationScope:     "group",
	}

	// Map iteration order must not decide which of several faults is reported.
	got := make([]string, 0, runs)

	for range runs {
		err := validateQueueAttributes(attrs, false, true)

		var qErr *QueueError
		if !errors.As(err, &qErr) {
			t.Fatalf("error = %v, want a QueueError", err)
		}

		got = append(got, qErr.Message)
	}

	want := []string{invalidValue(queueAttrDeduplicationScope) + " Reason: not a supported value."}
	if !slices.Equal(slices.Compact(got), want) {
		t.Errorf("refusals = %q, want %q", slices.Compact(got), want)
	}
}
