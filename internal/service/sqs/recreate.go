package sqs

import (
	"fmt"
	"maps"
	"reflect"
	"slices"
)

// errCodeQueueNameExists is the code CreateQueue answers with when the name is
// taken and the request asks for something different about the queue.
const errCodeQueueNameExists = "QueueNameExists"

const (
	messageRecreateAttribute = "A queue already exists with the same name and a different value for attribute %s"

	// messageRecreateTags is fixed text, trailing space included, because a tag is
	// not an attribute and the refusal names none.
	messageRecreateTags = "A queue already exists with the same name and a different value for tags "

	policyStatementKey = "Statement"
)

// recreateConflict decides whether CreateQueue for the name of an existing queue
// asks for something different about it. It returns nil when the request names
// only attributes the queue already carries, which makes the call idempotent.
//
// The request is judged against what the queue carries now, and only over the
// attributes it names: an attribute it leaves out says nothing about the queue,
// whatever a new queue would have defaulted it to. tags is nil when the request
// carries no tags at all.
func recreateConflict(existing *Queue, attrs, tags map[string]string) error {
	// Apply the request to a copy, so the comparison covers exactly the attribute
	// set the request would leave behind.
	requested := *existing

	applyQueueAttributes(&requested, attrs)

	current, wanted := existing.configuredAttributes(), requested.configuredAttributes()

	for _, name := range slices.Sorted(maps.Keys(mergeKeys(current, wanted))) {
		if !attributeUnchanged(name, current[name], wanted[name]) {
			return &QueueError{Code: errCodeQueueNameExists, Message: fmt.Sprintf(messageRecreateAttribute, name)}
		}
	}

	if tags != nil && !maps.Equal(tags, existing.Tags) {
		return &QueueError{Code: errCodeQueueNameExists, Message: messageRecreateTags}
	}

	return nil
}

func mergeKeys(a, b map[string]string) map[string]struct{} {
	keys := make(map[string]struct{}, len(a)+len(b))

	for name := range a {
		keys[name] = struct{}{}
	}

	for name := range b {
		keys[name] = struct{}{}
	}

	return keys
}

// attributeUnchanged reports whether two values of one attribute say the same thing.
// The documents are compared on their content rather than their spelling, and a
// policy on what it grants: a statement's Sid names it without changing the grant.
func attributeUnchanged(name, current, wanted string) bool {
	switch name {
	case attrPolicy:
		currentDoc, currentOK := comparablePolicy(current)
		wantedDoc, wantedOK := comparablePolicy(wanted)

		if currentOK && wantedOK {
			return reflect.DeepEqual(currentDoc, wantedDoc)
		}
	case queueAttrRedrivePolicy:
		return canonicalRedriveDocument(current, redriveMemberMaxReceiveCount) == canonicalRedriveDocument(wanted, redriveMemberMaxReceiveCount)
	case queueAttrRedriveAllowPolicy:
		return canonicalRedriveDocument(current) == canonicalRedriveDocument(wanted)
	}

	return current == wanted
}

// comparablePolicy returns a policy document as the content a comparison is about:
// Statement as a list, the policy language also taking a lone statement, and no Sid.
// ok is false for a value that is not a JSON object.
func comparablePolicy(raw string) (map[string]any, bool) {
	doc := documentMembers(raw)
	if doc == nil {
		return nil, false
	}

	statements := []any{}

	switch v := doc[policyStatementKey].(type) {
	case []any:
		statements = append(statements, v...)
	case map[string]any:
		statements = append(statements, v)
	}

	for i, statement := range statements {
		if members, isObject := statement.(map[string]any); isObject {
			members = maps.Clone(members)
			delete(members, policyStatementSidKey)
			statements[i] = members
		}
	}

	doc[policyStatementKey] = statements

	return doc, true
}
