package sns

import (
	"encoding/json"
	"strconv"
	"strings"

	"github.com/sivchari/kumo/internal/eventpattern"
)

// The subscription attributes that hold a filter policy and say what it reads.
const (
	subscriptionAttrFilterPolicy      = "FilterPolicy"
	subscriptionAttrFilterPolicyScope = "FilterPolicyScope"

	filterScopeAttributes = "MessageAttributes"
	filterScopeBody       = "MessageBody"
)

// matchesFilterPolicy reports whether the filter policy of sub admits a message.
// The policy reads the message attributes, or with FilterPolicyScope
// MessageBody the body that sub receives, which has to be a JSON object.
// See https://docs.aws.amazon.com/sns/latest/dg/sns-subscription-filter-policies.html
func matchesFilterPolicy(sub *Subscription, message string, attributes map[string]MessageAttribute) bool {
	raw := sub.SubscriptionAttributes[subscriptionAttrFilterPolicy]
	if raw == "" {
		return true
	}

	policy := eventpattern.Decode([]byte(raw))
	if policy == nil {
		return false
	}

	// An empty policy is how one is taken away.
	if len(policy) == 0 {
		return true
	}

	var document map[string]any
	if sub.SubscriptionAttributes[subscriptionAttrFilterPolicyScope] == filterScopeBody {
		document = eventpattern.Decode([]byte(message))
	} else {
		document = attributeDocument(attributes)
	}

	// "exists": false holds of a message that carries something other than the
	// property, not of one that carries nothing.
	return len(document) > 0 && eventpattern.Compile(policy).Matches(document)
}

// attributeDocument returns the message attributes as the document a filter
// policy matches: a Number is a number, a String.Array holds each of its
// elements, and Binary attributes are ignored.
func attributeDocument(attributes map[string]MessageAttribute) map[string]any {
	document := make(map[string]any, len(attributes))

	for name, attr := range attributes {
		if value, ok := filterValue(attr); ok {
			document[name] = value
		}
	}

	return document
}

// filterValue returns what a filter policy compares an attribute as. It reports
// false for an attribute that no policy sees.
func filterValue(attr MessageAttribute) (any, bool) {
	// A publisher may append a label of its own to a type, as in "Number.float".
	base, _, _ := strings.Cut(attr.DataType, ".")

	switch {
	case base == dataTypeBinary:
		return nil, false
	case attr.DataType == dataTypeStringArray:
		var values []any
		if err := json.Unmarshal([]byte(attr.StringValue), &values); err == nil {
			return values, true
		}
	case base == dataTypeNumber:
		if number, err := strconv.ParseFloat(attr.StringValue, 64); err == nil {
			return number, true
		}
	}

	return attr.StringValue, true
}
