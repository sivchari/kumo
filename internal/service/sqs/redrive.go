package sqs

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/sivchari/kumo/internal/service"
)

// Members of the two redrive documents.
const (
	redriveMemberTargetARN       = "deadLetterTargetArn"
	redriveMemberMaxReceiveCount = "maxReceiveCount"
	redriveMemberPermission      = "redrivePermission"
	redriveMemberSourceARNs      = "sourceQueueArns"
)

// Values of the redrivePermission member.
const (
	redrivePermissionAllowAll = "allowAll"
	redrivePermissionDenyAll  = "denyAll"
	redrivePermissionByQueue  = "byQueue"
)

// Documented bounds of the redrive documents.
const (
	minMaxReceiveCount = 1
	maxMaxReceiveCount = 1000
	maxSourceQueueArns = 10
)

// queueRegion is the region every queue lives in; kumo has one queue namespace.
const queueRegion = "us-east-1"

// queueARNFieldCount is the number of colon separated fields of a queue ARN:
// arn:partition:service:region:account:name.
const queueARNFieldCount = 6

const sqsARNService = "sqs"

// Reasons SQS gives for refusing a redrive document.
const (
	reasonRedrivePolicyNotMap       = "Redrive policy is not a valid JSON map."
	reasonDeadLetterTargetMissing   = "Dead letter target does not exist."
	reasonDeadLetterTargetOwner     = "Dead-letter target owner should be same as the source."
	reasonDeadLetterTargetRegion    = "Dead-letter target must be in same region as the source."
	reasonDeadLetterTargetQueueType = "Dead-letter queue must be same type of queue as the source.."
	reasonRedriveAllowPolicyDenies  = "The value for the dead-letter queue's RedriveAllowPolicy attribute prevents you from completing this request."

	reasonRedriveAllowPolicyFormat     = "Amazon SQS can't create the redrive allow policy, as it’s in an unsupported format."
	reasonRedriveAllowPolicyByQueue    = "Amazon SQS can't create the redrive allow policy. When you specify the byQueue permission type, you must also specify one or more sourceQueueArns values."
	reasonRedriveAllowPolicyNeedsQueue = "Amazon SQS can't create the redrive allow policy. To specify one or more source queue ARNs, you must set redrivePermission to byQueue."
	reasonRedriveAllowPolicyLimit      = "Amazon SQS can't create the redrive allow policy. The maximum number of source queue ARNs you can specify is 10."
	reasonRedriveAllowPolicyForm       = "Amazon SQS can't create the redrive allow policy. The redrive allow policy must be a JSON object whose sourceQueueArns parameter lists Amazon SQS queue ARNs."
	reasonRedriveAllowPolicyRegion     = "Amazon SQS can't create the redrive allow policy. All source queue ARNs must be in the same region as the current SQS queue."
)

// invalidParameterValueError is how SQS refuses a parameter value: the value, the
// parameter and the rule it broke.
func invalidParameterValueError(value, parameter, reason string) *QueueError {
	return &QueueError{
		Code:    errCodeInvalidParameterValue,
		Message: fmt.Sprintf("Value %s for parameter %s is invalid. Reason: %s", value, parameter, reason),
	}
}

// decodeDocument reads raw as JSON, keeping numbers as the text they were written in.
func decodeDocument(raw string) (any, bool) {
	if !json.Valid([]byte(raw)) {
		return nil, false
	}

	dec := json.NewDecoder(strings.NewReader(raw))
	dec.UseNumber()

	var doc any
	if err := dec.Decode(&doc); err != nil {
		return nil, false
	}

	return doc, true
}

// documentMembers returns the members of a JSON object document, or nil when raw
// is not an object.
func documentMembers(raw string) map[string]any {
	doc, ok := decodeDocument(raw)
	if !ok {
		return nil
	}

	members, _ := doc.(map[string]any)

	return members
}

// validateRedriveDocuments judges the RedrivePolicy and RedriveAllowPolicy a call
// supplies on their own, before the queues they name are looked up. A refused
// call stores nothing.
func validateRedriveDocuments(attrs map[string]string) error {
	if err := validateRedrivePolicy(attrs[queueAttrRedrivePolicy]); err != nil {
		return err
	}

	return validateRedriveAllowPolicy(attrs[queueAttrRedriveAllowPolicy])
}

// validateRedrivePolicy checks that a RedrivePolicy carries both documented
// members, a maxReceiveCount within its range and a target in the queue's own
// account and region. An empty value removes the policy and is not judged.
func validateRedrivePolicy(policy string) error {
	if policy == "" {
		return nil
	}

	members := documentMembers(policy)

	refuse := func(reason string) error {
		return invalidParameterValueError(policy, queueAttrRedrivePolicy, reason)
	}

	target, ok := redriveTargetARN(members)
	if !ok {
		return refuse(missingRedriveMemberReason(redriveMemberTargetARN))
	}

	count, present := members[redriveMemberMaxReceiveCount]
	if !present {
		return refuse(missingRedriveMemberReason(redriveMemberMaxReceiveCount))
	}

	if n, ok := redriveCount(count); !ok || n < minMaxReceiveCount || n > maxMaxReceiveCount {
		return refuse(fmt.Sprintf("Invalid value for maxReceiveCount: %s, valid values are from %d to %d both inclusive.",
			memberText(count), minMaxReceiveCount, maxMaxReceiveCount))
	}

	if reason := deadLetterTargetNamespaceReason(target); reason != "" {
		return refuse(reason)
	}

	return nil
}

func missingRedriveMemberReason(member string) string {
	return "Redrive policy does not contain mandatory attribute: " + member + "."
}

// redriveTargetARN returns the deadLetterTargetArn of a redrive policy. A target
// holding no text names no queue and counts as absent.
func redriveTargetARN(members map[string]any) (string, bool) {
	target, _ := members[redriveMemberTargetARN].(string)
	target = strings.TrimSpace(target)

	return target, target != ""
}

// redriveCount reads a maxReceiveCount written as a number or as a string of digits.
func redriveCount(value any) (int64, bool) {
	var text string

	switch v := value.(type) {
	case json.Number:
		text = v.String()
	case string:
		text = strings.TrimSpace(v)
	default:
		return 0, false
	}

	n, err := strconv.ParseInt(text, 10, 64)
	if err != nil {
		return 0, false
	}

	return n, true
}

// memberText renders a document member as the request wrote it, for a refusal to
// quote back: a string without its quotes, anything else as JSON.
func memberText(value any) string {
	switch v := value.(type) {
	case string:
		return v
	case json.Number:
		return v.String()
	default:
		data, err := json.Marshal(v)
		if err != nil {
			return ""
		}

		return string(data)
	}
}

type queueARNFields struct {
	service, region, account string
}

// parseQueueARN splits an ARN of the form arn:partition:service:region:account:name.
func parseQueueARN(arn string) (queueARNFields, bool) {
	parts := strings.SplitN(arn, ":", queueARNFieldCount)
	if len(parts) != queueARNFieldCount || parts[0] != "arn" {
		return queueARNFields{}, false
	}

	return queueARNFields{service: parts[2], region: parts[3], account: parts[4]}, true
}

// deadLetterTargetNamespaceReason says why target names a queue outside the source
// queue's account or region, or returns "" when it does not. A value that is no
// SQS ARN is left to the check that the target exists.
func deadLetterTargetNamespaceReason(target string) string {
	fields, ok := parseQueueARN(target)
	if !ok || fields.service != sqsARNService {
		return ""
	}

	if fields.account != service.AccountID() {
		return reasonDeadLetterTargetOwner
	}

	if fields.region != queueRegion {
		return reasonDeadLetterTargetRegion
	}

	return ""
}

// validateRedriveAllowPolicy checks a RedriveAllowPolicy against the shape SQS
// documents: an object, one of the three permission types, and a sourceQueueArns
// list only under byQueue with at most ten ARNs. An empty value removes the policy.
func validateRedriveAllowPolicy(policy string) error {
	if policy == "" {
		return nil
	}

	doc, ok := decodeDocument(policy)
	if !ok {
		return nil
	}

	refuse := func(reason string) error {
		return invalidParameterValueError(policy, queueAttrRedriveAllowPolicy, reason)
	}

	members, isObject := doc.(map[string]any)
	if !isObject {
		return refuse(reasonRedriveAllowPolicyForm)
	}

	// The permission type comes first: every other rule is stated in terms of it.
	permission, ok := redrivePermission(members)
	if !ok {
		return invalidAttributeValueError(queueAttrRedriveAllowPolicy, reasonRedriveAllowPolicyFormat)
	}

	if reason := sourceQueueARNsReason(members, permission); reason != "" {
		return refuse(reason)
	}

	return nil
}

// redrivePermission returns the permission type a RedriveAllowPolicy names, empty
// when it names none. ok is false for a type the member does not publish.
func redrivePermission(members map[string]any) (permission string, ok bool) {
	named, hasPermission := members[redriveMemberPermission]
	if !hasPermission {
		return "", true
	}

	text, isText := named.(string)
	permission = strings.TrimSpace(text)

	return permission, isText && slices.Contains([]string{redrivePermissionAllowAll, redrivePermissionDenyAll, redrivePermissionByQueue}, permission)
}

// sourceQueueARNsReason says why the sourceQueueArns of a RedriveAllowPolicy break
// the rules of the permission type, or returns "" when they hold. The list belongs
// to byQueue alone, and byQueue needs one to ten ARNs of this region.
func sourceQueueARNsReason(members map[string]any, permission string) string {
	listed, hasList := members[redriveMemberSourceARNs]

	switch {
	case !hasList && permission == redrivePermissionByQueue:
		return reasonRedriveAllowPolicyByQueue
	case !hasList:
		return ""
	case permission != redrivePermissionByQueue:
		return reasonRedriveAllowPolicyNeedsQueue
	}

	arns, ok := sourceQueueARNs(listed)

	switch {
	case !ok:
		return reasonRedriveAllowPolicyForm
	case len(arns) == 0:
		return reasonRedriveAllowPolicyByQueue
	case len(arns) > maxSourceQueueArns:
		return reasonRedriveAllowPolicyLimit
	}

	for _, arn := range arns {
		if fields, isARN := parseQueueARN(arn); isARN && fields.service == sqsARNService && fields.region != queueRegion {
			return reasonRedriveAllowPolicyRegion
		}
	}

	return ""
}

// sourceQueueARNs reads a sourceQueueArns member that must be a list of non-empty strings.
func sourceQueueARNs(listed any) ([]string, bool) {
	items, ok := listed.([]any)
	if !ok {
		return nil, false
	}

	arns := make([]string, 0, len(items))

	for _, item := range items {
		arn, isText := item.(string)
		if !isText || strings.TrimSpace(arn) == "" {
			return nil, false
		}

		arns = append(arns, strings.TrimSpace(arn))
	}

	return arns, true
}

// queueARN returns the ARN of the queue called name.
func queueARN(name string) string {
	return fmt.Sprintf("arn:aws:sqs:%s:%s:%s", queueRegion, service.AccountID(), name)
}

// validateDeadLetterTarget checks the queue pair a RedrivePolicy links: the target
// must exist, be of the source's own type and admit the source under its own
// RedriveAllowPolicy. It must be called with s.mu held.
//
// The permission is judged when the link is made, so a RedriveAllowPolicy tightened
// afterwards does not unlink a source queue.
func (s *MemoryStorage) validateDeadLetterTarget(policy, sourceARN string, sourceIsFifo bool) error {
	if policy == "" {
		return nil
	}

	members := documentMembers(policy)

	target, ok := redriveTargetARN(members)
	if !ok {
		return nil
	}

	for _, qd := range s.Queues {
		if qd.Queue == nil || qd.Queue.ARN != target {
			continue
		}

		if qd.Queue.FifoQueue != sourceIsFifo {
			return invalidParameterValueError(policy, queueAttrRedrivePolicy, reasonDeadLetterTargetQueueType)
		}

		if !admitsDeadLetterSource(qd.Queue.RedriveAllowPolicy, sourceARN) {
			return invalidParameterValueError(refusedRedrivePolicyValue(members, target), queueAttrRedrivePolicy, reasonRedriveAllowPolicyDenies)
		}

		return nil
	}

	return invalidParameterValueError(policy, queueAttrRedrivePolicy, reasonDeadLetterTargetMissing)
}

// refusedRedrivePolicyValue renders the RedrivePolicy a permission refusal quotes
// back: the two members as the request wrote them, not the document's own spelling.
func refusedRedrivePolicyValue(members map[string]any, target string) string {
	return fmt.Sprintf("RedrivePolicy(%s=%s, %s=%s)",
		redriveMemberMaxReceiveCount, memberText(members[redriveMemberMaxReceiveCount]),
		redriveMemberTargetARN, target)
}

// admitsDeadLetterSource reports whether a queue carrying allowPolicy as its
// RedriveAllowPolicy accepts the queue sourceARN as a source queue. No policy means
// allowAll, the documented default, and so does a document that names no
// permission type, which validation refuses before it is stored.
func admitsDeadLetterSource(allowPolicy, sourceARN string) bool {
	members := documentMembers(allowPolicy)

	permission, _ := redrivePermission(members)

	switch permission {
	case redrivePermissionDenyAll:
		return false
	case redrivePermissionByQueue:
		arns, _ := sourceQueueARNs(members[redriveMemberSourceARNs])

		return slices.Contains(arns, sourceARN)
	default:
		return true
	}
}

// canonicalRedriveDocument renders a redrive document the way SQS reports it:
// compact, members in name order, and each numeric member as a number even where
// the request quoted it. A value that is not a JSON object is kept as supplied.
func canonicalRedriveDocument(value string, numericMembers ...string) string {
	members := documentMembers(value)
	if members == nil {
		return value
	}

	for _, member := range numericMembers {
		text, isText := members[member].(string)
		if !isText {
			continue
		}

		if n, err := strconv.ParseInt(strings.TrimSpace(text), 10, 64); err == nil {
			members[member] = json.Number(strconv.FormatInt(n, 10))
		}
	}

	var buf bytes.Buffer

	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)

	if err := enc.Encode(members); err != nil {
		return value
	}

	return strings.TrimSuffix(buf.String(), "\n")
}
