package sns

import (
	"strings"
	"testing"
)

func batchEntries(ids ...string) []PublishBatchEntry {
	entries := make([]PublishBatchEntry, 0, len(ids))
	for _, id := range ids {
		entries = append(entries, PublishBatchEntry{ID: id, Message: "m"})
	}

	return entries
}

// batchWithAttribute returns a one-entry batch whose entry carries attr.
func batchWithAttribute(name string, attr MessageAttribute) []PublishBatchEntry {
	return []PublishBatchEntry{{ID: "a", Message: "m", MessageAttributes: map[string]MessageAttribute{name: attr}}}
}

// batchWithFIFOIDs returns a one-entry batch whose entry carries the ids.
func batchWithFIFOIDs(group, dedup string) []PublishBatchEntry {
	return []PublishBatchEntry{{ID: "a", Message: "m", MessageGroupID: group, MessageDeduplicationID: dedup}}
}

type refusedBatch struct {
	name         string
	entries      []PublishBatchEntry
	fifo         bool
	contentDedup bool
	wantCode     string
}

func refusedBatches() []refusedBatch {
	tooMany := make([]string, 0, maxBatchEntries+1)
	for i := range maxBatchEntries + 1 {
		tooMany = append(tooMany, strings.Repeat("a", i+1))
	}

	return []refusedBatch{
		{name: "no entries", entries: nil, wantCode: errEmptyBatchRequest},
		{name: "too many entries", entries: batchEntries(tooMany...), wantCode: errTooManyEntriesInBatch},
		{name: "empty id", entries: batchEntries(""), wantCode: errInvalidBatchEntryID},
		{name: "id with a space", entries: batchEntries("a b"), wantCode: errInvalidBatchEntryID},
		{name: "id of 81 characters", entries: batchEntries(strings.Repeat("a", 81)), wantCode: errInvalidBatchEntryID},
		{name: "duplicate ids", entries: batchEntries("a", "b", "a"), wantCode: errBatchEntryIDsNotDistinct},
		{
			name:     "payload over the limit",
			entries:  []PublishBatchEntry{{ID: "a", Message: strings.Repeat("x", maxBatchBytes+1)}},
			wantCode: errBatchRequestTooLong,
		},
		{name: "reserved attribute name", entries: batchWithAttribute("Amazon.x", MessageAttribute{DataType: dataTypeString}), wantCode: errParameterValueInvalid},
		{name: "unknown attribute type", entries: batchWithAttribute("k", MessageAttribute{DataType: "Boolean"}), wantCode: errParameterValueInvalid},
		{name: "attribute without a type", entries: batchWithAttribute("k", MessageAttribute{StringValue: "v"}), wantCode: errParameterValueInvalid},
		{name: "number that is not a number", entries: batchWithAttribute("k", MessageAttribute{DataType: dataTypeNumber, StringValue: "NaN"}), wantCode: errParameterValueInvalid},
		{name: "fifo without a group id", entries: batchWithFIFOIDs("", "d"), fifo: true, wantCode: errInvalidParameter},
		{name: "fifo without a deduplication id", entries: batchWithFIFOIDs("g", ""), fifo: true, wantCode: errInvalidParameter},
		{name: "fifo group id over 128 characters", entries: batchWithFIFOIDs(strings.Repeat("g", 129), "d"), fifo: true, wantCode: errInvalidParameter},
		{name: "fifo deduplication id with a space", entries: batchWithFIFOIDs("g", "d d"), fifo: true, wantCode: errInvalidParameter},
	}
}

func TestValidateBatch_RefusesTheWholeCall(t *testing.T) {
	t.Parallel()

	for _, tt := range refusedBatches() {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			expectTopicErrorCode(t, validateBatch(tt.entries, tt.fifo, tt.contentDedup), tt.wantCode)
		})
	}
}

func TestValidateBatch_AcceptsValidEntries(t *testing.T) {
	t.Parallel()

	attrs := map[string]MessageAttribute{
		"s": {DataType: dataTypeString},
		"n": {DataType: "Number.int", StringValue: "-1.5e3"},
		"b": {DataType: dataTypeBinary, BinaryValue: []byte("x")},
	}

	standard := []PublishBatchEntry{{ID: "a_b-1", Message: "m", MessageAttributes: attrs}, {ID: "2", Message: "m"}}
	if err := validateBatch(standard, false, false); err != nil {
		t.Errorf("standard topic: %v", err)
	}

	if err := validateBatch(batchWithFIFOIDs("g", ""), true, true); err != nil {
		t.Errorf("fifo topic with content-based deduplication: %v", err)
	}
}

func TestEntryFault(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		entry PublishBatchEntry
		fifo  bool
		want  string
	}{
		{name: "valid", entry: PublishBatchEntry{Message: "m"}},
		{name: "empty message", entry: PublishBatchEntry{}, want: msgEmptyMessage},
		{name: "subject of 101 characters", entry: PublishBatchEntry{Message: "m", Subject: strings.Repeat("s", 101)}, want: msgInvalidSubject},
		{name: "subject of 100 characters", entry: PublishBatchEntry{Message: "m", Subject: strings.Repeat("s", 100)}},
		{name: "deduplication id on a standard topic", entry: PublishBatchEntry{Message: "m", MessageDeduplicationID: "d"}, want: msgDedupIDStandard},
		{name: "deduplication id on a fifo topic", entry: PublishBatchEntry{Message: "m", MessageDeduplicationID: "d"}, fifo: true},
		{name: "malformed group id on a standard topic", entry: PublishBatchEntry{Message: "m", MessageGroupID: "a b"}, want: fifoIDMessage("MessageGroupId")},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := entryFault(&tt.entry, tt.fifo)

			switch {
			case tt.want == "" && got != nil:
				t.Errorf("entryFault() = %q, want none", got.Message)
			case tt.want != "" && (got == nil || got.Message != tt.want):
				t.Errorf("entryFault() = %v, want %q", got, tt.want)
			}
		})
	}
}

func TestPublishBatch_ReportsBodyFaultsPerEntry(t *testing.T) {
	t.Parallel()

	publisher := &capturingPublisher{}
	store, topicARN := newTopicWithSQSSubscription(t, publisher, nil)

	entries := []PublishBatchEntry{
		{ID: "ok", Message: "123"},
		{ID: "blank"},
		{ID: "structure", Message: `{"sqs":"x"}`, MessageStructure: "json"},
	}

	result, err := store.PublishBatch(t.Context(), topicARN, entries)
	if err != nil {
		t.Fatal(err)
	}

	if len(result.Successful) != 1 || result.Successful[0].ID != "ok" {
		t.Errorf("Successful = %+v, want only ok", result.Successful)
	}

	if len(result.Failed) != 2 || result.Failed[0].ID != "blank" || result.Failed[1].ID != "structure" {
		t.Fatalf("Failed = %+v, want blank then structure", result.Failed)
	}

	for _, f := range result.Failed {
		if f.Code != errInvalidParameter || !f.SenderFault {
			t.Errorf("Failed %s = %+v, want a sender InvalidParameter", f.ID, f)
		}
	}

	if publisher.calls != 1 {
		t.Errorf("deliveries = %d, want 1: failed entries must not be delivered", publisher.calls)
	}
}

func TestPublishBatch_UnknownTopic(t *testing.T) {
	t.Parallel()

	store := NewMemoryStorage("")

	_, err := store.PublishBatch(t.Context(), "arn:aws:sns:us-east-1:000000000000:missing", batchEntries("a"))
	expectTopicErrorCode(t, err, errNotFound)
}
