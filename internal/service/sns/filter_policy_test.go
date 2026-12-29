package sns

import "testing"

// What a filter policy reads and how it takes each type of attribute, as
// https://docs.aws.amazon.com/sns/latest/dg/sns-subscription-filter-policies.html
// describes it. The operators themselves are tested with EventBridge patterns.
func TestMatchesFilterPolicy(t *testing.T) {
	t.Parallel()

	const (
		onlyRed = `{"c":["red"]}`
		over100 = `{"n":[{"numeric":[">",100]}]}`
		redBody = `{"car":{"c":["red"]}}`
	)

	red := map[string]MessageAttribute{"c": {DataType: dataTypeString, StringValue: "red"}}
	binary := map[string]MessageAttribute{"b": {DataType: dataTypeBinary, BinaryValue: []byte("x")}}
	number := func(dataType, value string) map[string]MessageAttribute {
		return map[string]MessageAttribute{"n": {DataType: dataType, StringValue: value}}
	}
	array := map[string]MessageAttribute{"c": {DataType: dataTypeStringArray, StringValue: `["red", 5, true]`}}

	tests := []struct {
		name       string
		policy     string
		scope      string
		message    string
		attributes map[string]MessageAttribute
		want       bool
	}{
		{name: "no policy", want: true},
		{name: "empty policy", policy: `{}`, want: true},
		{name: "unreadable policy", policy: `{"c":`, attributes: red},
		{name: "exact value", policy: onlyRed, attributes: red, want: true},
		{name: "another value", policy: `{"c":["blue"]}`, attributes: red},
		{name: "not exists, another attribute", policy: `{"d":[{"exists":false}]}`, attributes: red, want: true},
		{name: "not exists, no attribute", policy: `{"d":[{"exists":false}]}`},
		{name: "number", policy: over100, attributes: number(dataTypeNumber, "101"), want: true},
		{name: "number out of range", policy: over100, attributes: number(dataTypeNumber, "99")},
		{name: "number with a label", policy: over100, attributes: number("Number.float", "100.5"), want: true},
		{name: "string is not a number", policy: `{"n":[101]}`, attributes: number(dataTypeString, "101")},
		{name: "array element string", policy: onlyRed, attributes: array, want: true},
		{name: "array element number", policy: `{"c":[5]}`, attributes: array, want: true},
		{name: "array without the value", policy: `{"c":["blue"]}`, attributes: array},
		{name: "binary is ignored", policy: `{"b":[{"exists":true}]}`, attributes: binary},
		{name: "body", policy: redBody, scope: filterScopeBody, message: `{"car":{"c":"red","n":5}}`, want: true},
		{name: "body with another value", policy: redBody, scope: filterScopeBody, message: `{"car":{"c":"blue"}}`, attributes: red},
		{name: "body not an object", policy: `{"c":[{"exists":false}]}`, scope: filterScopeBody, message: `["red"]`},
		{name: "attribute scope leaves the body", policy: onlyRed, scope: filterScopeAttributes, message: `{"c":"red"}`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			sub := &Subscription{SubscriptionAttributes: map[string]string{
				subscriptionAttrFilterPolicy:      tt.policy,
				subscriptionAttrFilterPolicyScope: tt.scope,
			}}

			if got := matchesFilterPolicy(sub, tt.message, tt.attributes); got != tt.want {
				t.Errorf("matchesFilterPolicy(%s, %q, %v) = %t, want %t", tt.policy, tt.message, tt.attributes, got, tt.want)
			}
		})
	}
}
