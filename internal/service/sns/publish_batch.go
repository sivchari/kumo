package sns

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/sivchari/kumo/internal/service"
)

// Limits and error codes of PublishBatch.
// See https://docs.aws.amazon.com/sns/latest/api/API_PublishBatch.html
const (
	// firstSequenceNumber is the sequence number of the first message of a
	// FIFO topic: 20 digits, as AWS issues them.
	firstSequenceNumber uint64 = 10_000_000_000_000_000_000

	// deduplicationWindow is how long a FIFO topic remembers a deduplication
	// ID, and fifoScopeMessageGroup the FifoThroughputScope under which an ID
	// is unique within its message group only.
	deduplicationWindow   = 5 * time.Minute
	fifoScopeMessageGroup = "MessageGroup"

	maxBatchEntries = 10

	// defaultMaxMessageBytes is the size limit of a topic that does not set
	// MaximumMessageSize, and ceilingMaxMessageBytes the largest value the
	// attribute can take. The limit holds for a message and for a batch.
	defaultMaxMessageBytes = 262144
	ceilingMaxMessageBytes = 1048576
	attrMaximumMessageSize = "MaximumMessageSize"
	msgMessageTooLong      = "Invalid parameter: Message too long"

	maxSubjectLen      = 100
	maxFIFOIDLen       = 128
	attrFifoTopic      = "FifoTopic"
	attrContentDedup   = "ContentBasedDeduplication"
	reservedAttrPrefix = "aws."
	reservedAttrAmazon = "amazon."

	errEmptyBatchRequest        = "EmptyBatchRequest"
	errTooManyEntriesInBatch    = "TooManyEntriesInBatchRequest"
	errBatchEntryIDsNotDistinct = "BatchEntryIdsNotDistinct"
	errInvalidBatchEntryID      = "InvalidBatchEntryId"
	errBatchRequestTooLong      = "BatchRequestTooLong"
	errParameterValueInvalid    = "ParameterValueInvalid"

	msgEmptyBatchRequest        = "The batch request doesn't contain any entries."
	msgTooManyEntriesInBatch    = "The batch request contains more entries than permissible."
	msgBatchEntryIDsNotDistinct = "Two or more batch entries in the request have the same Id."
	msgInvalidBatchEntryID      = "The Id of a batch entry in a batch request doesn't abide by the specification."
	msgBatchRequestTooLong      = "The length of all the batched messages put together is more than the limit."

	msgEmptyMessage      = "Invalid parameter: Empty message"
	msgInvalidSubject    = "Invalid parameter: Subject"
	msgGroupIDRequired   = "Invalid parameter: The MessageGroupId parameter is required for FIFO topics"
	msgDedupIDRequired   = "Invalid parameter: The topic should either have ContentBasedDeduplication enabled or MessageDeduplicationId provided explicitly"
	msgDedupIDStandard   = "Invalid parameter: MessageDeduplicationId Reason: The request includes MessageDeduplicationId parameter that is not valid for this topic type"
	msgReservedAttribute = "Message attribute names starting with 'AWS.' or 'Amazon.' are reserved for use by Amazon."
)

var (
	// batchEntryIDPattern is the grammar of PublishBatchRequestEntry.Id.
	batchEntryIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,80}$`)

	// fifoIDPattern is the grammar of MessageGroupId and MessageDeduplicationId:
	// 1 to 128 alphanumeric and punctuation characters.
	fifoIDPattern = regexp.MustCompile(`^[\x21-\x7e]{1,128}$`)

	// numberAttributePattern is the text a Number message attribute may hold.
	numberAttributePattern = regexp.MustCompile(`^[+-]?(\d+\.?\d*|\.\d+)([eE][+-]?\d+)?$`)
)

// PublishBatch handles the PublishBatch action.
func (s *Service) PublishBatch(w http.ResponseWriter, r *http.Request) {
	var req publishBatchRequest
	if err := service.ReadJSONRequest(r, &req); err != nil {
		writeTopicError(w, errInvalidParameter, "Failed to parse request body", http.StatusBadRequest)

		return
	}

	if req.TopicArn == "" {
		writeTopicError(w, errInvalidParameter, "TopicArn is required", http.StatusBadRequest)

		return
	}

	entries := make([]PublishBatchEntry, 0, len(req.Entries))

	for _, e := range req.Entries {
		entries = append(entries, PublishBatchEntry{
			ID:                     e.ID.String(),
			Message:                e.Message.String(),
			Subject:                e.Subject.String(),
			MessageStructure:       e.MessageStructure.String(),
			MessageDeduplicationID: e.MessageDeduplicationID.String(),
			MessageGroupID:         e.MessageGroupID.String(),
			MessageAttributes:      e.MessageAttributes,
		})
	}

	result, err := s.storage.PublishBatch(r.Context(), req.TopicArn, entries)
	if err != nil {
		handleTopicError(w, err)

		return
	}

	writeXMLResponse(w, XMLPublishBatchResponse{
		Xmlns:              snsXMLNS,
		PublishBatchResult: toXMLPublishBatchResult(result),
		ResponseMetadata:   ResponseMetadata{RequestID: uuid.New().String()},
	})
}

// toXMLPublishBatchResult renders the outcome of a batch.
func toXMLPublishBatchResult(result *PublishBatchResult) XMLPublishBatchResult {
	out := XMLPublishBatchResult{
		Successful: XMLPublishBatchSuccessList{Member: make([]XMLPublishBatchSuccess, 0, len(result.Successful))},
		Failed:     XMLPublishBatchFailureList{Member: make([]XMLPublishBatchFailure, 0, len(result.Failed))},
	}

	for _, ok := range result.Successful {
		out.Successful.Member = append(out.Successful.Member, XMLPublishBatchSuccess(ok))
	}

	for _, failure := range result.Failed {
		out.Failed.Member = append(out.Failed.Member, XMLPublishBatchFailure(failure))
	}

	return out
}

// PublishBatch publishes up to ten messages to a topic.
//
// Batch-wide faults, and faults in the FIFO identifiers and message
// attributes of any entry, refuse the whole call before anything is
// published, as AWS validates them before it splits the batch. Faults in the
// body of one entry only fail that entry, which is reported in Failed while
// its siblings are published. Each published entry goes through Publish, so
// it is delivered exactly like a single message.
func (m *MemoryStorage) PublishBatch(ctx context.Context, topicARN string, entries []PublishBatchEntry) (*PublishBatchResult, error) {
	rules, notFound := m.rulesOf(topicARN)
	if notFound != nil {
		return nil, notFound
	}

	fifo := rules.fifo

	if err := validateBatch(entries, rules); err != nil {
		return nil, err
	}

	result := &PublishBatchResult{
		Successful: make([]PublishBatchSuccess, 0, len(entries)),
		Failed:     []PublishBatchFailure{},
	}

	for i := range entries {
		entry := &entries[i]

		if fault := entryFault(entry, fifo); fault != nil {
			result.Failed = append(result.Failed, failedEntry(entry.ID, fault))

			continue
		}

		published, err := m.publishEntry(ctx, topicARN, entry, fifo)
		if err != nil {
			result.Failed = append(result.Failed, failedEntry(entry.ID, err))

			continue
		}

		result.Successful = append(result.Successful, PublishBatchSuccess{
			ID:             entry.ID,
			MessageID:      published.MessageID,
			SequenceNumber: published.SequenceNumber,
		})
	}

	return result, nil
}

// topicRules holds what the topic decides about the messages published to it.
type topicRules struct {
	fifo         bool
	contentDedup bool

	// maxBytes is the largest message the topic accepts.
	maxBytes int
}

// maxMessageBytes returns the size limit of a topic: its MaximumMessageSize
// attribute, capped at the largest value AWS allows, or the default.
func maxMessageBytes(attrs map[string]string) int {
	configured, err := strconv.Atoi(attrs[attrMaximumMessageSize])
	if err != nil || configured <= 0 {
		return defaultMaxMessageBytes
	}

	return min(configured, ceilingMaxMessageBytes)
}

// rulesOf reads the rules of a topic. A missing topic is NotFound.
func (m *MemoryStorage) rulesOf(topicARN string) (topicRules, *TopicError) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	topic, exists := m.Topics[topicARN]
	if !exists {
		return topicRules{}, &TopicError{
			Code:    errNotFound,
			Message: fmt.Sprintf("Topic does not exist: %s", topicARN),
		}
	}

	return topicRules{
		fifo:         topic.Attributes[attrFifoTopic] == attrValueTrue,
		contentDedup: topic.Attributes[attrContentDedup] == attrValueTrue,
		maxBytes:     maxMessageBytes(topic.Attributes),
	}, nil
}

// publishEntry publishes one message the way a single Publish call and every
// entry of a batch are published. On a FIFO topic it assigns the message its
// sequence number, and does not deliver a duplicate.
func (m *MemoryStorage) publishEntry(ctx context.Context, topicARN string, entry *PublishBatchEntry, fifo bool) (PublishResult, *TopicError) {
	messages, err := messagesForStructure(entry.Message, entry.MessageStructure)
	if err != nil {
		var tErr *TopicError
		if errors.As(err, &tErr) {
			return PublishResult{}, tErr
		}

		return PublishResult{}, &TopicError{Code: errInternalServiceError, Message: "Internal server error"}
	}

	published := PublishResult{MessageID: uuid.New().String()}

	if fifo {
		admitted, duplicate, fault := m.admitFIFO(topicARN, entry, published.MessageID)
		if fault != nil {
			return PublishResult{}, fault
		}

		published = PublishResult{MessageID: admitted.MessageID, SequenceNumber: admitted.SequenceNumber}

		if duplicate {
			return published, nil
		}
	}

	if fault := m.fanOut(ctx, topicARN, published.MessageID, messages, entry); fault != nil {
		return PublishResult{}, fault
	}

	return published, nil
}

// PublishMessage publishes one message to a topic as the Publish API does. On
// a FIFO topic the result carries the message's sequence number, drawn from
// the same per-topic counter as PublishBatch.
//
// The message is held to the checks PublishBatch applies to an entry. As in
// AWS, the faults of the message itself and of its attributes are reported
// before the topic is looked up, and the faults that depend on the topic
// (size limit, FIFO ordering ids) after.
//
// A target that is a mobile push endpoint ARN is published to that endpoint.
func (m *MemoryStorage) PublishMessage(ctx context.Context, topicARN string, message *PublishBatchEntry) (*PublishResult, error) {
	if isEndpointARN(topicARN) {
		return m.publishToEndpoint(topicARN, message)
	}

	if err := checkMessage(message); err != nil {
		return nil, err
	}

	rules, notFound := m.rulesOf(topicARN)
	if notFound != nil {
		return nil, notFound
	}

	if fault := topicFault(message, rules); fault != nil {
		return nil, fault
	}

	published, err := m.publishEntry(ctx, topicARN, message, rules.fifo)
	if err != nil {
		return nil, err
	}

	return &published, nil
}

// PublishSMS accepts a message for a phone number as the Publish API does. No
// SMS is sent.
// See https://docs.aws.amazon.com/sns/latest/api/API_Publish.html
func (m *MemoryStorage) PublishSMS(_ context.Context, phoneNumber string, message *PublishBatchEntry) (*PublishResult, error) {
	if err := checkMessage(message); err != nil {
		return nil, err
	}

	if fault := validatePhoneNumber(phoneNumber); fault != nil {
		return nil, fault
	}

	if fault := topicFault(message, topicRules{maxBytes: defaultMaxMessageBytes}); fault != nil {
		return nil, fault
	}

	return &PublishResult{MessageID: uuid.New().String()}, nil
}

// checkMessage refuses a message that no target takes.
func checkMessage(message *PublishBatchEntry) error {
	if _, err := messagesForStructure(message.Message, message.MessageStructure); err != nil {
		return err
	}

	if fault := messageFault(message); fault != nil {
		return fault
	}

	return validateEntryAttributes(message.MessageAttributes)
}

// admitFIFO gives a message of a FIFO topic its sequence number and remembers
// its deduplication ID. For an ID the topic admitted within the deduplication
// window it returns what that message was given, and reports a duplicate.
// Sequence numbers increase by one per message, like the 128-bit numbers AWS
// assigns.
// See https://docs.aws.amazon.com/sns/latest/dg/fifo-message-dedup.html
func (m *MemoryStorage) admitFIFO(topicARN string, entry *PublishBatchEntry, messageID string) (admitted Deduplication, duplicate bool, fault *TopicError) {
	m.mu.Lock()
	defer m.mu.Unlock()

	topic, exists := m.Topics[topicARN]
	if !exists {
		return Deduplication{}, false, &TopicError{Code: errNotFound, Message: fmt.Sprintf("Topic does not exist: %s", topicARN)}
	}

	now := time.Now()

	maps.DeleteFunc(topic.Deduplications, func(_ string, d Deduplication) bool { return !now.Before(d.Expires) })

	key := cmp.Or(entry.MessageDeduplicationID, contentDeduplicationID(topic.Attributes, entry.Message))
	if topic.Attributes[attrFifoThroughputScope] == fifoScopeMessageGroup {
		// Neither ID can hold a space.
		key = entry.MessageGroupID + " " + key
	}

	if earlier, ok := topic.Deduplications[key]; ok {
		return earlier, true, nil
	}

	topic.LastSequence++
	admitted = Deduplication{
		MessageID:      messageID,
		SequenceNumber: strconv.FormatUint(firstSequenceNumber+topic.LastSequence-1, 10),
		Expires:        now.Add(deduplicationWindow),
	}

	if topic.Deduplications == nil {
		topic.Deduplications = make(map[string]Deduplication)
	}

	topic.Deduplications[key] = admitted

	m.saveLocked()

	return admitted, false, nil
}

// failedEntry reports an entry that could not be published. The topic
// disappearing while a batch is in flight is reported here too, so the
// outcome of every entry stays known to the caller.
func failedEntry(id string, fault *TopicError) PublishBatchFailure {
	return PublishBatchFailure{
		ID:          id,
		Code:        fault.Code,
		Message:     fault.Message,
		SenderFault: fault.Code != errInternalServiceError,
	}
}

// validateBatch applies the checks that refuse a whole batch.
func validateBatch(entries []PublishBatchEntry, rules topicRules) error {
	if err := validateBatchShape(entries, rules.maxBytes); err != nil {
		return err
	}

	for i := range entries {
		if err := validateEntryAttributes(entries[i].MessageAttributes); err != nil {
			return err
		}

		if rules.fifo {
			if err := validateFIFOIdentifiers(&entries[i], rules.contentDedup); err != nil {
				return err
			}
		}
	}

	return nil
}

// validateBatchShape checks the entry count, the entry Ids and the total size,
// which the topic's limit for one message bounds.
// See https://docs.aws.amazon.com/sns/latest/api/API_PublishBatch.html
func validateBatchShape(entries []PublishBatchEntry, maxBytes int) error {
	switch {
	case len(entries) == 0:
		return &TopicError{Code: errEmptyBatchRequest, Message: msgEmptyBatchRequest}
	case len(entries) > maxBatchEntries:
		return &TopicError{Code: errTooManyEntriesInBatch, Message: msgTooManyEntriesInBatch}
	}

	seen := make(map[string]struct{}, len(entries))
	size := 0

	for i := range entries {
		id := entries[i].ID

		if !batchEntryIDPattern.MatchString(id) {
			return &TopicError{Code: errInvalidBatchEntryID, Message: msgInvalidBatchEntryID}
		}

		if _, dup := seen[id]; dup {
			return &TopicError{Code: errBatchEntryIDsNotDistinct, Message: msgBatchEntryIDsNotDistinct}
		}

		seen[id] = struct{}{}
		size += entrySize(&entries[i])
	}

	if size > maxBytes {
		return &TopicError{Code: errBatchRequestTooLong, Message: msgBatchRequestTooLong}
	}

	return nil
}

// entrySize returns the bytes SNS counts against the batch limit: the message
// body plus the name, type and value of every message attribute.
func entrySize(entry *PublishBatchEntry) int {
	size := len(entry.Message)

	for name, attr := range entry.MessageAttributes {
		size += len(name) + len(attr.DataType) + len(attr.StringValue) + len(attr.BinaryValue)
	}

	return size
}

// validateEntryAttributes checks the names, types and Number values of the
// message attributes. Attributes are visited by name so the reported fault
// does not depend on map order.
func validateEntryAttributes(attrs map[string]MessageAttribute) error {
	names := make([]string, 0, len(attrs))
	for name := range attrs {
		names = append(names, name)
	}

	slices.Sort(names)

	for _, name := range names {
		lower := strings.ToLower(name)
		if strings.HasPrefix(lower, reservedAttrPrefix) || strings.HasPrefix(lower, reservedAttrAmazon) {
			return &TopicError{Code: errParameterValueInvalid, Message: msgReservedAttribute}
		}

		attr := attrs[name]

		if attr.DataType == "" {
			return &TopicError{
				Code:    errParameterValueInvalid,
				Message: fmt.Sprintf("The message attribute '%s' must contain non-empty message attribute type.", name),
			}
		}

		base, _, _ := strings.Cut(attr.DataType, ".")
		switch base {
		case dataTypeString, dataTypeBinary:
		case dataTypeNumber:
			if !numberAttributePattern.MatchString(attr.StringValue) {
				return &TopicError{
					Code:    errParameterValueInvalid,
					Message: fmt.Sprintf("Could not cast message attribute '%s' value to number.", name),
				}
			}
		default:
			return &TopicError{
				Code:    errParameterValueInvalid,
				Message: fmt.Sprintf("The message attribute '%s' has an invalid message attribute type, the set of supported type prefixes is Binary, Number, and String.", name),
			}
		}
	}

	return nil
}

// validateFIFOIdentifiers checks the group and deduplication ids of an entry
// published to a FIFO topic.
func validateFIFOIdentifiers(entry *PublishBatchEntry, contentDedup bool) *TopicError {
	if entry.MessageGroupID == "" {
		return &TopicError{Code: errInvalidParameter, Message: msgGroupIDRequired}
	}

	if !fifoIDPattern.MatchString(entry.MessageGroupID) {
		return &TopicError{Code: errInvalidParameter, Message: fifoIDMessage("MessageGroupId")}
	}

	if entry.MessageDeduplicationID == "" {
		if !contentDedup {
			return &TopicError{Code: errInvalidParameter, Message: msgDedupIDRequired}
		}

		return nil
	}

	if !fifoIDPattern.MatchString(entry.MessageDeduplicationID) {
		return &TopicError{Code: errInvalidParameter, Message: fifoIDMessage("MessageDeduplicationId")}
	}

	return nil
}

// entryFault returns the reason an entry fails on its own, or nil when the
// entry can be published. The text of each fault is what Publish reports for
// the same parameter.
func entryFault(entry *PublishBatchEntry, fifo bool) *TopicError {
	if fault := messageFault(entry); fault != nil {
		return fault
	}

	if fifo {
		return nil
	}

	return standardTopicFault(entry)
}

// messageFault returns the reason a message is refused whatever the topic it
// is published to: an empty body, a subject that is too long, or an ordering
// id that is malformed. Publish and PublishBatch share it.
func messageFault(entry *PublishBatchEntry) *TopicError {
	switch {
	case entry.Message == "":
		return &TopicError{Code: errInvalidParameter, Message: msgEmptyMessage}
	case len(entry.Subject) > maxSubjectLen:
		return &TopicError{Code: errInvalidParameter, Message: msgInvalidSubject}
	case entry.MessageGroupID != "" && !fifoIDPattern.MatchString(entry.MessageGroupID):
		return &TopicError{Code: errInvalidParameter, Message: fifoIDMessage("MessageGroupId")}
	case entry.MessageDeduplicationID != "" && !fifoIDPattern.MatchString(entry.MessageDeduplicationID):
		return &TopicError{Code: errInvalidParameter, Message: fifoIDMessage("MessageDeduplicationId")}
	}

	return nil
}

// standardTopicFault returns the reason a standard topic refuses a message:
// deduplication is a FIFO property.
func standardTopicFault(entry *PublishBatchEntry) *TopicError {
	if entry.MessageDeduplicationID != "" {
		return &TopicError{Code: errInvalidParameter, Message: msgDedupIDStandard}
	}

	return nil
}

// topicFault returns the reason a topic refuses a message that passed
// messageFault: a body past the topic's size limit, or the ordering ids its
// type requires.
func topicFault(entry *PublishBatchEntry, rules topicRules) *TopicError {
	switch {
	case entrySize(entry) > rules.maxBytes:
		return &TopicError{Code: errInvalidParameter, Message: msgMessageTooLong}
	case rules.fifo:
		return validateFIFOIdentifiers(entry, rules.contentDedup)
	default:
		return standardTopicFault(entry)
	}
}

// fifoIDMessage is the fault text for a malformed MessageGroupId or
// MessageDeduplicationId.
func fifoIDMessage(parameter string) string {
	return fmt.Sprintf("Invalid parameter: The %s parameter can only include alphanumeric and punctuation characters. 1 to %d in length", parameter, maxFIFOIDLen)
}
