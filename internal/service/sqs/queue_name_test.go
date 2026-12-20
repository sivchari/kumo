package sqs

import (
	"errors"
	"strings"
	"testing"
)

func TestValidateQueueName(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		input string
		fifo  bool
		want  string
	}{
		{name: "single character", input: "q"},
		{name: "hyphens and underscores", input: "orders-dead_letter"},
		{name: "digits and mixed case", input: "Orders2024"},
		{name: "longest standard name", input: strings.Repeat("n", maxQueueNameLength)},
		{name: "longest FIFO name", input: strings.Repeat("f", maxQueueNameLength-len(fifoQueueNameSuffix)) + fifoQueueNameSuffix, fifo: true},
		{name: "FIFO name", input: ordersFifo, fifo: true},
		{name: "empty", input: "", want: messageStandardQueueName},
		{name: "past the length bound", input: strings.Repeat("n", maxQueueNameLength+1), want: messageStandardQueueName},
		{name: "space", input: "two words", want: messageStandardQueueName},
		{name: "dot that is not the suffix", input: "orders.v2", want: messageStandardQueueName},
		{name: "slash", input: "orders/v2", want: messageStandardQueueName},
		{name: "FIFO suffix on a standard queue", input: ordersFifo, want: messageStandardQueueName},
		{name: "FIFO suffix alone", input: ".fifo", fifo: true, want: messageFifoQueueName},
		{name: "FIFO queue without the suffix", input: "orders", fifo: true, want: messageFifoQueueName},
		{name: "FIFO name past the length bound", input: strings.Repeat("f", maxQueueNameLength) + fifoQueueNameSuffix, fifo: true, want: messageFifoQueueName},
		{name: "FIFO empty", input: "", fifo: true, want: messageFifoQueueName},
		{name: "FIFO with a dot before the suffix", input: "a.b.fifo", fifo: true, want: messageFifoQueueName},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			err := validateQueueName(tt.input, tt.fifo)
			if tt.want == "" {
				if err != nil {
					t.Fatalf("validateQueueName(%q, %v) = %v, want nil", tt.input, tt.fifo, err)
				}

				return
			}

			assertQueueError(t, err, errCodeInvalidParameterValue, tt.want)
		})
	}
}

// A name designates nothing: a ".fifo" name without FifoQueue=true is refused as a
// standard queue name, and FifoQueue=true on any other name as a FIFO one.
func TestMemoryStorage_CreateQueue_NameAndKind(t *testing.T) {
	t.Parallel()

	s := NewMemoryStorage(testBaseURL)

	_, err := s.CreateQueue(t.Context(), ordersFifo, nil, nil)
	assertQueueError(t, err, errCodeInvalidParameterValue, messageStandardQueueName)

	_, err = s.CreateQueue(t.Context(), "orders", map[string]string{queueAttrFifoQueue: attrValueTrue}, nil)
	assertQueueError(t, err, errCodeInvalidParameterValue, messageFifoQueueName)

	for _, name := range []string{"orders", ordersFifo} {
		if _, err := s.GetQueueURL(t.Context(), name); !errors.Is(err, ErrQueueDoesNotExist) {
			t.Errorf("GetQueueURL(%q) error = %v, want a refused create to leave no queue", name, err)
		}
	}

	if _, err := s.CreateQueue(t.Context(), ordersFifo, map[string]string{queueAttrFifoQueue: attrValueTrue}, nil); err != nil {
		t.Fatalf("CreateQueue(FIFO) error = %v", err)
	}
}

const (
	ordersFifo     = "orders.fifo"
	policyGranting = `{"Version":"2012-10-17","Statement":[{"Sid":"first","Effect":"Allow","Principal":{"AWS":"arn:aws:iam::123456789012:root"},"Action":"sqs:SendMessage","Resource":"*"}]}`
	conflictPrefix = "A queue already exists with the same name and a different value for "
)

type recreateCase struct {
	name  string
	first map[string]string
	later map[string]string
	// wantConflict is the attribute the refusal names; empty means the existing
	// queue is returned.
	wantConflict string
}

var recreateCases = []recreateCase{
	{name: "same request twice", first: map[string]string{queueAttrDelaySeconds: "5"}, later: map[string]string{queueAttrDelaySeconds: "5"}},
	{name: "no attributes", first: map[string]string{queueAttrDelaySeconds: "5"}, later: nil},
	{name: "explicit default", first: nil, later: map[string]string{queueAttrVisibilityTimeout: "30"}},
	{name: "numeric spelling", first: map[string]string{queueAttrDelaySeconds: "5"}, later: map[string]string{queueAttrDelaySeconds: "05"}},
	{name: "different value", first: nil, later: map[string]string{queueAttrVisibilityTimeout: "60"}, wantConflict: queueAttrVisibilityTimeout},
	{name: "explicit default over a changed value", first: map[string]string{queueAttrVisibilityTimeout: "60"}, later: map[string]string{queueAttrVisibilityTimeout: "30"}, wantConflict: queueAttrVisibilityTimeout},
	{name: "attribute the queue never set", first: nil, later: map[string]string{queueAttrKmsMasterKeyID: testKMSKey}, wantConflict: queueAttrKmsDataKeyReusePeriodSeconds},
	{
		name:  "first conflicting attribute in name order",
		first: nil,
		later: map[string]string{queueAttrVisibilityTimeout: "60", queueAttrDelaySeconds: "10"}, wantConflict: queueAttrDelaySeconds,
	},
	{name: "same policy", first: map[string]string{attrPolicy: policyGranting}, later: map[string]string{attrPolicy: policyGranting}},
	{
		name:  "policy differing only in Sid and spelling",
		first: map[string]string{attrPolicy: policyGranting},
		later: map[string]string{attrPolicy: `{ "Statement": {"Resource":"*","Action":"sqs:SendMessage","Principal":{"AWS":"arn:aws:iam::123456789012:root"},"Effect":"Allow"}, "Version": "2012-10-17" }`},
	},
	{
		name:         "policy with another action",
		first:        map[string]string{attrPolicy: policyGranting},
		later:        map[string]string{attrPolicy: strings.Replace(policyGranting, "sqs:SendMessage", "sqs:ReceiveMessage", 1)},
		wantConflict: attrPolicy,
	},
	{name: "policy added by the re-create", first: nil, later: map[string]string{attrPolicy: policyGranting}, wantConflict: attrPolicy},
}

func TestMemoryStorage_CreateQueue_Recreate(t *testing.T) {
	t.Parallel()

	for _, tt := range recreateCases {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			s := NewMemoryStorage(testBaseURL)

			first, err := s.CreateQueue(t.Context(), "recreated", tt.first, nil)
			if err != nil {
				t.Fatalf("CreateQueue() error = %v", err)
			}

			before := allQueueAttributes(t, s, first.URL)

			again, err := s.CreateQueue(t.Context(), "recreated", tt.later, nil)
			if tt.wantConflict != "" {
				assertQueueError(t, err, errCodeQueueNameExists, conflictPrefix+"attribute "+tt.wantConflict)
			} else if err != nil || again.URL != first.URL {
				t.Fatalf("CreateQueue() = %v, %v, want the existing queue", again, err)
			}

			after := allQueueAttributes(t, s, first.URL)
			if len(before) != len(after) {
				t.Errorf("the re-create changed the queue: before %v, after %v", before, after)
			}

			for name, value := range before {
				if after[name] != value {
					t.Errorf("attribute %s = %q, was %q before the re-create", name, after[name], value)
				}
			}
		})
	}
}

func TestMemoryStorage_CreateQueue_RecreateTags(t *testing.T) {
	t.Parallel()

	// The tag sets are only read, so the cases share them.
	const env = "env"

	var (
		prod      = map[string]string{env: "prod"}
		stage     = map[string]string{env: "stage"}
		prodTeam  = map[string]string{env: "prod", "team": "a"}
		noTagsSet = map[string]string{}
	)

	tests := []struct {
		name     string
		first    map[string]string
		later    map[string]string
		conflict bool
	}{
		{name: "same tags", first: prod, later: prod},
		{name: "no tags member", first: prod, later: nil},
		{name: "different value", first: prod, later: stage, conflict: true},
		{name: "one more", first: prod, later: prodTeam, conflict: true},
		{name: "one fewer", first: prodTeam, later: prod, conflict: true},
		{name: "empty set on a tagged queue", first: prod, later: noTagsSet, conflict: true},
		{name: "tags on an untagged queue", first: nil, later: prod, conflict: true},
		{name: "empty set on an untagged queue", first: nil, later: noTagsSet},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			s := NewMemoryStorage(testBaseURL)

			queue, err := s.CreateQueue(t.Context(), "tagged", nil, tt.first)
			if err != nil {
				t.Fatalf("CreateQueue() error = %v", err)
			}

			again, err := s.CreateQueue(t.Context(), "tagged", nil, tt.later)
			if tt.conflict {
				// The refusal is about tags, so it names no attribute, and the
				// message ends in a space.
				assertQueueError(t, err, errCodeQueueNameExists, conflictPrefix+"tags ")
			} else if err != nil || again.URL != queue.URL {
				t.Fatalf("CreateQueue() = %v, %v, want the existing queue", again, err)
			}
		})
	}
}

// The comparison is judged after the attributes are validated, so an invalid
// attribute is refused as such even where the name exists.
func TestMemoryStorage_CreateQueue_RecreateValidatesFirst(t *testing.T) {
	t.Parallel()

	s := NewMemoryStorage(testBaseURL)
	mustCreateQueue(t, s, "validated", nil)

	_, err := s.CreateQueue(t.Context(), "validated", map[string]string{queueAttrVisibilityTimeout: "-1"}, nil)
	assertQueueError(t, err, errCodeInvalidAttributeValue, invalidValue(queueAttrVisibilityTimeout))
}

func TestMemoryStorage_CreateQueue_RecreateFifo(t *testing.T) {
	t.Parallel()

	s := NewMemoryStorage(testBaseURL)
	attrs := map[string]string{queueAttrFifoQueue: attrValueTrue}

	first, err := s.CreateQueue(t.Context(), "recreated.fifo", attrs, nil)
	if err != nil {
		t.Fatalf("CreateQueue() error = %v", err)
	}

	again, err := s.CreateQueue(t.Context(), "recreated.fifo", map[string]string{
		queueAttrFifoQueue:                 attrValueTrue,
		queueAttrContentBasedDeduplication: attrValueFalse,
		queueAttrDeduplicationScope:        deduplicationScopeQueue,
		queueAttrFifoThroughputLimit:       throughputLimitPerQueue,
	}, nil)
	if err != nil || again.URL != first.URL {
		t.Fatalf("CreateQueue() = %v, %v, want the existing queue for the explicit defaults", again, err)
	}

	_, err = s.CreateQueue(t.Context(), "recreated.fifo", map[string]string{
		queueAttrFifoQueue:                 attrValueTrue,
		queueAttrContentBasedDeduplication: attrValueTrue,
	}, nil)
	assertQueueError(t, err, errCodeQueueNameExists, conflictPrefix+"attribute "+queueAttrContentBasedDeduplication)
}
