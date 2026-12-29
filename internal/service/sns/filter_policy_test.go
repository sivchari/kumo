package sns

import "testing"

// The operators and the way keys and values combine, as
// https://docs.aws.amazon.com/sns/latest/dg/sns-subscription-filter-policies.html
// describes them.
func TestMatchesFilterPolicy(t *testing.T) {
	t.Parallel()

	const (
		onlyRed = `{"c":["red"]}`
		blue    = "blue"
	)

	tests := []struct {
		name   string
		policy string
		// attributes are the values of the published String attributes.
		attributes map[string]string
		want       bool
	}{
		{name: "no policy", policy: "", want: true},
		{name: "exact value", policy: onlyRed, attributes: map[string]string{"c": "red"}, want: true},
		{name: "another value", policy: onlyRed, attributes: map[string]string{"c": blue}},
		{name: "attribute absent", policy: onlyRed},
		{name: "any one of the values", policy: `{"c":["red","blue"]}`, attributes: map[string]string{"c": blue}, want: true},
		{name: "every key has to match", policy: `{"a":["1"],"b":["2"],"c":["3"]}`, attributes: map[string]string{"a": "1", "b": "2"}},
		{name: "number", policy: `{"n":[100]}`, attributes: map[string]string{"n": "100"}, want: true},
		{name: "another number", policy: `{"n":[100]}`, attributes: map[string]string{"n": "101"}},
		{name: "exists, present", policy: `{"c":[{"exists":true}]}`, attributes: map[string]string{"c": "x"}, want: true},
		{name: "exists, absent", policy: `{"c":[{"exists":true}]}`},
		{name: "not exists, absent", policy: `{"c":[{"exists":false}]}`, want: true},
		{name: "not exists, present", policy: `{"c":[{"exists":false}]}`, attributes: map[string]string{"c": "x"}},
		{name: "prefix", policy: `{"c":[{"prefix":"dark"}]}`, attributes: map[string]string{"c": "darkred"}, want: true},
		{name: "another prefix", policy: `{"c":[{"prefix":"dark"}]}`, attributes: map[string]string{"c": "reddark"}},
		{name: "anything but, another value", policy: `{"c":[{"anything-but":"red"}]}`, attributes: map[string]string{"c": blue}, want: true},
		{name: "anything but, that value", policy: `{"c":[{"anything-but":"red"}]}`, attributes: map[string]string{"c": "red"}},
		{name: "anything but a list, one of it", policy: `{"c":[{"anything-but":["red","blue"]}]}`, attributes: map[string]string{"c": blue}},
		{name: "anything but, attribute absent", policy: `{"c":[{"anything-but":["red"]}]}`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			attributes := make(map[string]MessageAttribute, len(tt.attributes))
			for name, value := range tt.attributes {
				attributes[name] = MessageAttribute{DataType: dataTypeString, StringValue: value}
			}

			if got := matchesFilterPolicy(tt.policy, attributes); got != tt.want {
				t.Errorf("matchesFilterPolicy(%s, %v) = %t, want %t", tt.policy, tt.attributes, got, tt.want)
			}
		})
	}
}
