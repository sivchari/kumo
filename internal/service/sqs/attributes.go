package sqs

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
)

// Names of the queue attributes exchanged by CreateQueue, SetQueueAttributes
// and GetQueueAttributes.
const (
	queueAttrDelaySeconds                 = "DelaySeconds"
	queueAttrMaximumMessageSize           = "MaximumMessageSize"
	queueAttrMessageRetentionPeriod       = "MessageRetentionPeriod"
	queueAttrReceiveMessageWaitTime       = "ReceiveMessageWaitTimeSeconds"
	queueAttrVisibilityTimeout            = "VisibilityTimeout"
	queueAttrRedrivePolicy                = "RedrivePolicy"
	queueAttrRedriveAllowPolicy           = "RedriveAllowPolicy"
	queueAttrKmsMasterKeyID               = "KmsMasterKeyId"
	queueAttrKmsDataKeyReusePeriodSeconds = "KmsDataKeyReusePeriodSeconds"
	queueAttrSqsManagedSseEnabled         = "SqsManagedSseEnabled"
	queueAttrFifoQueue                    = "FifoQueue"
	queueAttrContentBasedDeduplication    = "ContentBasedDeduplication"
	queueAttrDeduplicationScope           = "DeduplicationScope"
	queueAttrFifoThroughputLimit          = "FifoThroughputLimit"

	// Attributes GetQueueAttributes reports but no call sets.
	queueAttrQueueArn                      = "QueueArn"
	queueAttrCreatedTimestamp              = "CreatedTimestamp"
	queueAttrLastModifiedTimestamp         = "LastModifiedTimestamp"
	queueAttrApproximateNumberOfMessages   = "ApproximateNumberOfMessages"
	queueAttrApproximateMessagesDelayed    = "ApproximateNumberOfMessagesDelayed"
	queueAttrApproximateMessagesNotVisible = "ApproximateNumberOfMessagesNotVisible"

	// queueAttrAll is the GetQueueAttributes name that selects every attribute.
	queueAttrAll = "All"
)

// Values of the enumerated FIFO attributes.
const (
	deduplicationScopeQueue        = "queue"
	deduplicationScopeMessageGroup = "messageGroup"
	throughputLimitPerQueue        = "perQueue"
	throughputLimitPerMessageGroup = "perMessageGroupId"
)

// Documented defaults and bounds of the numeric queue attributes.
const (
	defaultVisibilityTimeout      = 30
	defaultMessageRetentionPeriod = 345600
	defaultMaximumMessageSize     = 1048576
	defaultKmsDataKeyReusePeriod  = 300

	minMaximumMessageSize     = 1024
	maxMaximumMessageSize     = 1048576
	minMessageRetentionPeriod = 60
	maxMessageRetentionPeriod = 1209600
	maxDelaySeconds           = 900
	maxVisibilityTimeout      = 43200
	minKmsDataKeyReusePeriod  = 60
	maxKmsDataKeyReusePeriod  = 86400
)

// Error codes of the attribute faults.
const errCodeInvalidAttributeName = "InvalidAttributeName"

const (
	// reasonValueNotSupported is the clause SQS appends when a value is outside
	// the set an enumerated attribute accepts.
	reasonValueNotSupported = "not a supported value."

	// reasonQueueTypeNotModifiable is the clause SQS appends when SetQueueAttributes
	// names FifoQueue on a FIFO queue.
	reasonQueueTypeNotModifiable = "Modifying queue type is not supported."

	// messageBothEncryptionOptions is the fixed refusal for a request that
	// enables SSE-SQS and names a KMS key at once.
	messageBothEncryptionOptions = "You can use one type of server-side encryption (SSE) at one time. You can either enable KMS SSE or SQS SSE."
)

type attributeKind int

const (
	// attributeInteger is a number within [min, max].
	attributeInteger attributeKind = iota
	// attributeBoolean is "true" or "false".
	attributeBoolean
	// attributeEnum is one of a fixed set of values.
	attributeEnum
	// attributeText is an opaque string; an empty value removes it.
	attributeText
	// attributeJSON is a JSON document; an empty value removes it.
	attributeJSON
	// attributeDesignator names a kind of queue and takes only the one value that
	// designates it, since no attribute designates the other kind.
	attributeDesignator
)

// attributeSpec describes one queue attribute a caller may supply.
type attributeSpec struct {
	name string
	kind attributeKind

	// min and max bound an attributeInteger.
	min, max int

	// allowed lists the values of an attributeEnum.
	allowed []string

	// designates is the only value an attributeDesignator takes.
	designates string

	// fifoOnly attributes apply to FIFO queues only.
	fifoOnly bool
}

// settableAttributes lists every attribute CreateQueue or SetQueueAttributes
// accepts, in the order the API documentation lists them.
var settableAttributes = []attributeSpec{
	{name: queueAttrDelaySeconds, kind: attributeInteger, min: 0, max: maxDelaySeconds},
	{name: queueAttrMaximumMessageSize, kind: attributeInteger, min: minMaximumMessageSize, max: maxMaximumMessageSize},
	{name: queueAttrMessageRetentionPeriod, kind: attributeInteger, min: minMessageRetentionPeriod, max: maxMessageRetentionPeriod},
	{name: attrPolicy, kind: attributeJSON},
	{name: queueAttrReceiveMessageWaitTime, kind: attributeInteger, min: minReceiveWaitSeconds, max: maxReceiveWaitSeconds},
	{name: queueAttrVisibilityTimeout, kind: attributeInteger, min: 0, max: maxVisibilityTimeout},
	{name: queueAttrRedrivePolicy, kind: attributeJSON},
	{name: queueAttrRedriveAllowPolicy, kind: attributeJSON},
	{name: queueAttrKmsMasterKeyID, kind: attributeText},
	{name: queueAttrKmsDataKeyReusePeriodSeconds, kind: attributeInteger, min: minKmsDataKeyReusePeriod, max: maxKmsDataKeyReusePeriod},
	{name: queueAttrSqsManagedSseEnabled, kind: attributeBoolean},
	{name: queueAttrFifoQueue, kind: attributeDesignator, designates: attrValueTrue},
	{name: queueAttrContentBasedDeduplication, kind: attributeBoolean, fifoOnly: true},
	{name: queueAttrDeduplicationScope, kind: attributeEnum, allowed: []string{deduplicationScopeMessageGroup, deduplicationScopeQueue}, fifoOnly: true},
	{name: queueAttrFifoThroughputLimit, kind: attributeEnum, allowed: []string{throughputLimitPerQueue, throughputLimitPerMessageGroup}, fifoOnly: true},
}

// reportOnlyAttributes lists the attributes GetQueueAttributes accepts and no
// other call does.
var reportOnlyAttributes = []string{
	queueAttrQueueArn,
	queueAttrCreatedTimestamp,
	queueAttrLastModifiedTimestamp,
	queueAttrApproximateNumberOfMessages,
	queueAttrApproximateMessagesDelayed,
	queueAttrApproximateMessagesNotVisible,
}

func attributeSpecFor(name string) (attributeSpec, bool) {
	for _, spec := range settableAttributes {
		if spec.name == name {
			return spec, true
		}
	}

	return attributeSpec{}, false
}

// documentedPosition returns where the API documentation lists name; names it
// does not list sort last.
func documentedPosition(name string) int {
	for i, spec := range settableAttributes {
		if spec.name == name {
			return i
		}
	}

	return len(settableAttributes)
}

// faultClass ranks the kinds of attribute fault. A request carrying faults of
// several kinds is refused for the first kind the call judges, so the outcome
// does not depend on map iteration order.
type faultClass int

const (
	faultName faultClass = iota
	faultUnsupportedValue
	faultMalformedValue
	faultOutOfBoundsValue
	faultUnchangeableValue
)

// CreateQueue judges the attribute set against the queue it is about to build,
// so unknown names come first; SetQueueAttributes judges the values it is about
// to store on an existing queue, so unknown names come last.
var (
	faultOrderOnCreate = []faultClass{faultName, faultUnsupportedValue, faultMalformedValue, faultOutOfBoundsValue, faultUnchangeableValue}
	faultOrderOnWrite  = []faultClass{faultUnsupportedValue, faultMalformedValue, faultOutOfBoundsValue, faultUnchangeableValue, faultName}
)

type attributeFault struct {
	class faultClass
	err   *QueueError
}

func unknownAttributeFault(name string) *attributeFault {
	return &attributeFault{class: faultName, err: unknownAttributeError(name)}
}

func unknownAttributeError(name string) *QueueError {
	return &QueueError{Code: errCodeInvalidAttributeName, Message: fmt.Sprintf("Unknown Attribute %s.", name)}
}

func invalidAttributeValueError(name, reason string) *QueueError {
	message := fmt.Sprintf("Invalid value for the parameter %s.", name)
	if reason != "" {
		message += " Reason: " + reason
	}

	return &QueueError{Code: errCodeInvalidAttributeValue, Message: message}
}

func invalidAttributeValueFault(class faultClass, name, reason string) *attributeFault {
	return &attributeFault{class: class, err: invalidAttributeValueError(name, reason)}
}

// validateQueueAttributes rejects the attributes SQS refuses, before any of them
// is applied, so a failed call leaves the queue unchanged. fifo says whether the
// queue the attributes apply to is a FIFO queue.
func validateQueueAttributes(attrs map[string]string, onCreate, fifo bool) error {
	names := slices.SortedFunc(maps.Keys(attrs), func(a, b string) int {
		return cmp.Or(cmp.Compare(documentedPosition(a), documentedPosition(b)), strings.Compare(a, b))
	})

	order := faultOrderOnWrite
	if onCreate {
		order = faultOrderOnCreate
	}

	for _, class := range order {
		for _, name := range names {
			if fault := attributeFaultFor(name, attrs[name], onCreate, fifo); fault != nil && fault.class == class {
				return fault.err
			}
		}
	}

	return validateEncryptionChoice(attrs)
}

// attributeFaultFor returns why SQS refuses the attribute, or nil when it takes it.
func attributeFaultFor(name, value string, onCreate, fifo bool) *attributeFault {
	spec, ok := attributeSpecFor(name)
	if !ok {
		return unknownAttributeFault(name)
	}

	if spec.name == queueAttrFifoQueue && !onCreate {
		// A standard queue has no such attribute; on a FIFO queue the name exists
		// but the queue type is fixed when the queue is created.
		if !fifo {
			return unknownAttributeFault(name)
		}

		return invalidAttributeValueFault(faultUnchangeableValue, name, reasonQueueTypeNotModifiable)
	}

	if spec.fifoOnly && !fifo {
		return unknownAttributeFault(name)
	}

	return attributeValueFault(&spec, value)
}

func attributeValueFault(spec *attributeSpec, value string) *attributeFault {
	switch spec.kind {
	case attributeInteger:
		return integerFault(spec, value)
	case attributeBoolean:
		if value != attrValueTrue && value != attrValueFalse {
			return invalidAttributeValueFault(faultMalformedValue, spec.name, "")
		}
	case attributeEnum:
		if !slices.Contains(spec.allowed, value) {
			return invalidAttributeValueFault(faultUnsupportedValue, spec.name, reasonValueNotSupported)
		}
	case attributeJSON:
		if value != "" && !readableDocument(spec.name, value) {
			return documentFault(spec.name)
		}
	case attributeDesignator:
		// Any value but the designating one names an attribute the call does not
		// have, because nothing designates a standard queue.
		if value != spec.designates {
			return unknownAttributeFault(spec.name)
		}
	case attributeText:
	}

	return nil
}

func integerFault(spec *attributeSpec, value string) *attributeFault {
	n, err := strconv.Atoi(value)
	if err != nil {
		return invalidAttributeValueFault(faultMalformedValue, spec.name, "")
	}

	if n < spec.min || n > spec.max {
		return invalidAttributeValueFault(faultOutOfBoundsValue, spec.name, "")
	}

	return nil
}

// readableDocument reports whether value can be read as the document of the
// attribute: a policy for Policy, and JSON for the redrive attributes, whose
// content is judged separately.
func readableDocument(name, value string) bool {
	if name != attrPolicy {
		return json.Valid([]byte(value))
	}

	_, err := parsePolicy(value, "")

	return err == nil
}

// documentFault is the refusal of a document attribute that cannot be read.
// The two redrive attributes state the form their document takes; Policy names
// the attribute alone.
func documentFault(name string) *attributeFault {
	switch name {
	case queueAttrRedrivePolicy:
		return invalidAttributeValueFault(faultMalformedValue, name, reasonRedrivePolicyNotMap)
	case queueAttrRedriveAllowPolicy:
		// SQS words an unreadable permission document like a permission type outside
		// the published set, and judges both in the same step.
		return invalidAttributeValueFault(faultUnsupportedValue, name, reasonRedriveAllowPolicyFormat)
	default:
		return invalidAttributeValueFault(faultMalformedValue, name, "")
	}
}

// validateEncryptionChoice refuses a request that names both server-side
// encryption options, since a queue uses only one of SSE-SQS and SSE-KMS.
func validateEncryptionChoice(attrs map[string]string) error {
	if strings.TrimSpace(attrs[queueAttrKmsMasterKeyID]) != "" && attrs[queueAttrSqsManagedSseEnabled] == attrValueTrue {
		return &QueueError{Code: errCodeInvalidAttributeName, Message: messageBothEncryptionOptions}
	}

	return nil
}

// validateAttributeCombination refuses attribute values that are each valid but
// cannot hold together on the queue the call would leave behind.
func validateAttributeCombination(q *Queue) error {
	if q.FifoThroughputLimit == throughputLimitPerMessageGroup && q.DeduplicationScope != deduplicationScopeMessageGroup {
		return invalidAttributeValueError(queueAttrFifoThroughputLimit,
			fmt.Sprintf("To set %s to %s, the %s must be %s.", queueAttrFifoThroughputLimit, throughputLimitPerMessageGroup, queueAttrDeduplicationScope, deduplicationScopeMessageGroup))
	}

	return nil
}

// validateAttributeNames rejects a GetQueueAttributes name SQS does not define.
func validateAttributeNames(names []string) error {
	for _, name := range names {
		if name == queueAttrAll || slices.Contains(reportOnlyAttributes, name) {
			continue
		}

		if _, ok := attributeSpecFor(name); !ok {
			return unknownAttributeError(name)
		}
	}

	return nil
}

// applyQueueAttributes stores attributes that validateQueueAttributes accepted.
func applyQueueAttributes(q *Queue, attrs map[string]string) {
	for key, val := range attrs {
		switch key {
		case queueAttrVisibilityTimeout:
			q.VisibilityTimeout = atoiOrZero(val)
		case queueAttrMessageRetentionPeriod:
			q.MessageRetentionPeriod = atoiOrZero(val)
		case queueAttrDelaySeconds:
			q.DelaySeconds = atoiOrZero(val)
		case queueAttrMaximumMessageSize:
			q.MaxMessageSize = atoiOrZero(val)
		case queueAttrReceiveMessageWaitTime:
			q.ReceiveWaitTimeSeconds = atoiOrZero(val)
		case queueAttrKmsDataKeyReusePeriodSeconds:
			q.KmsDataKeyReusePeriodSeconds = atoiOrZero(val)
		case queueAttrContentBasedDeduplication:
			q.ContentBasedDeduplication = val == attrValueTrue
		case queueAttrDeduplicationScope:
			q.DeduplicationScope = val
		case queueAttrFifoThroughputLimit:
			q.FifoThroughputLimit = val
		case attrPolicy:
			q.Policy = val
		case queueAttrRedriveAllowPolicy:
			q.RedriveAllowPolicy = canonicalRedriveDocument(val)
		case queueAttrRedrivePolicy:
			q.RedrivePolicy = canonicalRedriveDocument(val, redriveMemberMaxReceiveCount)
			parseRedrivePolicy(q, q.RedrivePolicy)
		}
	}

	applyEncryptionChoice(q, attrs)
}

func atoiOrZero(val string) int {
	n, _ := strconv.Atoi(val)

	return n
}

// applyEncryptionChoice moves the queue between SSE-SQS and SSE-KMS as the
// request chose. Naming a KMS key takes the queue off the SQS owned key, and a
// queue taken off it is not put back by later dropping its KMS key.
func applyEncryptionChoice(q *Queue, attrs map[string]string) {
	if val, ok := attrs[queueAttrSqsManagedSseEnabled]; ok {
		q.SqsManagedSseDisabled = val == attrValueFalse
	}

	key, namesKey := attrs[queueAttrKmsMasterKeyID]
	if namesKey && strings.TrimSpace(key) != "" {
		q.KmsMasterKeyID = key
		q.SqsManagedSseDisabled = true

		return
	}

	// An empty KmsMasterKeyId, or turning SSE-SQS on, takes the queue off its
	// KMS key together with the reuse period that key was used under.
	if namesKey || attrs[queueAttrSqsManagedSseEnabled] == attrValueTrue {
		q.KmsMasterKeyID = ""
		q.KmsDataKeyReusePeriodSeconds = 0
	}
}

// configuredAttributes returns the attributes the queue itself holds; the message
// counters are the caller's to add.
func (q *Queue) configuredAttributes() map[string]string {
	attrs := map[string]string{
		queueAttrQueueArn:               q.ARN,
		queueAttrCreatedTimestamp:       strconv.FormatInt(q.CreatedTimestamp.Unix(), 10),
		queueAttrLastModifiedTimestamp:  strconv.FormatInt(q.LastModifiedTimestamp.Unix(), 10),
		queueAttrVisibilityTimeout:      strconv.Itoa(q.VisibilityTimeout),
		queueAttrMessageRetentionPeriod: strconv.Itoa(q.MessageRetentionPeriod),
		queueAttrDelaySeconds:           strconv.Itoa(q.DelaySeconds),
		queueAttrMaximumMessageSize:     strconv.Itoa(q.MaxMessageSize),
		queueAttrReceiveMessageWaitTime: strconv.Itoa(q.ReceiveWaitTimeSeconds),
	}

	q.addEncryptionAttributes(attrs)
	q.addFifoAttributes(attrs)

	if q.Policy != "" {
		attrs[attrPolicy] = q.Policy
	}

	if q.RedrivePolicy != "" {
		attrs[queueAttrRedrivePolicy] = q.RedrivePolicy
	}

	if q.RedriveAllowPolicy != "" {
		attrs[queueAttrRedriveAllowPolicy] = q.RedriveAllowPolicy
	}

	return attrs
}

// addEncryptionAttributes reports which server-side encryption option the queue
// is on. A queue starts on SSE-SQS, so SqsManagedSseEnabled is always reported.
func (q *Queue) addEncryptionAttributes(attrs map[string]string) {
	if q.KmsMasterKeyID != "" {
		attrs[queueAttrKmsMasterKeyID] = q.KmsMasterKeyID
		attrs[queueAttrSqsManagedSseEnabled] = attrValueFalse
		attrs[queueAttrKmsDataKeyReusePeriodSeconds] = strconv.Itoa(cmp.Or(q.KmsDataKeyReusePeriodSeconds, defaultKmsDataKeyReusePeriod))

		return
	}

	attrs[queueAttrSqsManagedSseEnabled] = strconv.FormatBool(!q.SqsManagedSseDisabled)

	if q.KmsDataKeyReusePeriodSeconds != 0 {
		attrs[queueAttrKmsDataKeyReusePeriodSeconds] = strconv.Itoa(q.KmsDataKeyReusePeriodSeconds)
	}
}

// addFifoAttributes reports the attributes that exist only on FIFO queues.
func (q *Queue) addFifoAttributes(attrs map[string]string) {
	if !q.FifoQueue {
		return
	}

	attrs[queueAttrFifoQueue] = attrValueTrue
	attrs[queueAttrContentBasedDeduplication] = strconv.FormatBool(q.ContentBasedDeduplication)
	attrs[queueAttrDeduplicationScope] = cmp.Or(q.DeduplicationScope, deduplicationScopeQueue)
	attrs[queueAttrFifoThroughputLimit] = cmp.Or(q.FifoThroughputLimit, throughputLimitPerQueue)
}

// redrivePolicy is used for JSON unmarshaling of RedrivePolicy attribute.
type redrivePolicy struct {
	DeadLetterTargetArn string      `json:"deadLetterTargetArn"`
	MaxReceiveCount     json.Number `json:"maxReceiveCount"`
}

// parseRedrivePolicy refreshes the fields derived from a RedrivePolicy. An empty
// or unreadable policy leaves the queue without a dead letter queue.
func parseRedrivePolicy(q *Queue, val string) {
	q.DeadLetterTargetArn = ""
	q.MaxReceiveCount = 0

	var rp redrivePolicy
	if err := json.Unmarshal([]byte(val), &rp); err != nil {
		return
	}

	q.DeadLetterTargetArn = rp.DeadLetterTargetArn

	if rp.MaxReceiveCount != "" {
		n, err := rp.MaxReceiveCount.Int64()
		if err != nil {
			return
		}

		q.MaxReceiveCount = int(n)
	}
}
