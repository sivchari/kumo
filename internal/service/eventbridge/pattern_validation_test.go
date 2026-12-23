package eventbridge

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

// manyCombinations returns a pattern whose $or lists expand to a thousand rule
// combinations.
func manyCombinations() string {
	orOfTen := `{"$or":[` + strings.Repeat(`{"a":["x"]},`, 9) + `{"a":["x"]}]}`

	return `{"detail":{"p":` + orOfTen + `,"q":` + orOfTen + `,"r":` + orOfTen + `}}`
}

// TestValidateEventPattern_Accepted covers patterns PutRule accepts.
func TestValidateEventPattern_Accepted(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		pattern string
	}{
		{name: "literals", pattern: `{"source":["a",1,true,null,""]}`},
		{name: "every operator", pattern: `{"detail":{"a":[{"prefix":"x"},{"suffix":{"equals-ignore-case":"y"}},{"equals-ignore-case":"z"},{"wildcard":"a*b\\*"},{"cidr":"10.0.0.0/24"},{"cidr":"2001:db8::/32"},{"exists":false},{"numeric":["=",3.018e2]},{"numeric":[">",0,"<=",5]},{"numeric":["<",9007199254740992]},{"numeric":["<",0.1]}]}}`},
		{name: "every anything-but", pattern: `{"a":[{"anything-but":"x"},{"anything-but":1},{"anything-but":["x","y"]},{"anything-but":[1,2]},{"anything-but":{"prefix":"x"}},{"anything-but":{"suffix":["x","y"]}},{"anything-but":{"wildcard":"*/lib/*"}},{"anything-but":{"equals-ignore-case":["x"]}}]}`},
		{name: "large numbers outside numeric", pattern: `{"a":[9007199254740994,{"anything-but":-9007199254740994},{"anything-but":[1,9007199254740994]}]}`},
		{name: "or", pattern: `{"$or":[{"source":["a"]},{"region":["b"]}]}`},
		{name: "a thousand combinations", pattern: manyCombinations()},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if err := validateEventPattern(tt.pattern); err != nil {
				t.Errorf("validateEventPattern(%s) = %v, want nil", tt.pattern, err)
			}
		})
	}
}

// TestValidateEventPattern_Refused covers patterns PutRule refuses.
func TestValidateEventPattern_Refused(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		pattern string
	}{
		{name: "not JSON", pattern: `{`},
		{name: "not an object", pattern: `["a"]`},
		{name: jsonNull, pattern: jsonNull},
		{name: "content after the object", pattern: `{"source":["a"]} {}`},
		{name: "empty object", pattern: `{}`},
		{name: "empty nested object", pattern: `{"detail":{}}`},
		{name: "empty array", pattern: `{"source":[]}`},
		{name: "scalar field", pattern: `{"source":"a"}`},
		{name: "nested array", pattern: `{"source":[["a"]]}`},
		{name: "unknown operator", pattern: `{"source":[{"regex":"a"}]}`},
		{name: "two operators", pattern: `{"source":[{"prefix":"a","suffix":"b"}]}`},
		{name: "prefix of a number", pattern: `{"source":[{"prefix":1}]}`},
		{name: "consecutive wildcards", pattern: `{"source":[{"wildcard":"a**"}]}`},
		{name: "bad escape", pattern: `{"source":[{"wildcard":"a\\b"}]}`},
		{name: "address without mask", pattern: `{"source":[{"cidr":"10.0.0.1"}]}`},
		{name: "mask as long as the address", pattern: `{"source":[{"cidr":"10.0.0.1/32"}]}`},
		{name: "exists of a string", pattern: `{"source":[{"exists":"true"}]}`},
		{name: "numeric not equal", pattern: `{"source":[{"numeric":["!=",1]}]}`},
		{name: "numeric string operand", pattern: `{"source":[{"numeric":["=","1"]}]}`},
		{name: "numeric bounds swapped", pattern: `{"source":[{"numeric":["<",1,">",0]}]}`},
		{name: "numeric empty range", pattern: `{"source":[{"numeric":[">",5,"<",5]}]}`},
		{name: "number a double cannot hold", pattern: `{"source":[{"numeric":["=",9007199254740993]}]}`},
		{name: "number out of range", pattern: `{"source":[{"numeric":["=",1e400]}]}`},
		{name: "integer beyond 2^53", pattern: `{"source":[{"numeric":["=",9007199254740994]}]}`},
		{name: "anything-but mixed list", pattern: `{"source":[{"anything-but":["a",1]}]}`},
		{name: "anything-but boolean", pattern: `{"source":[{"anything-but":true}]}`},
		{name: "anything-but empty list", pattern: `{"source":[{"anything-but":[]}]}`},
		{name: "anything-but empty prefix", pattern: `{"source":[{"anything-but":{"prefix":""}}]}`},
		{name: "anything-but unknown operator", pattern: `{"source":[{"anything-but":{"cidr":"10.0.0.0/8"}}]}`},
		{name: "two thousand combinations", pattern: `{"$or":[{"a":["x"]},{"b":["x"]}],` + manyCombinations()[1:]},
		{name: "too long", pattern: `{"source":["` + strings.Repeat("a", maxEventPatternLength) + `"]}`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			err := validateEventPattern(tt.pattern)

			var serviceErr *ServiceError
			if !errors.As(err, &serviceErr) || serviceErr.Code != errInvalidEventPattern {
				t.Errorf("validateEventPattern(%s) = %v, want %s", tt.pattern, err, errInvalidEventPattern)
			}
		})
	}
}

// TestMemoryStorage_RestoredRuleWithRefusedPattern verifies that rules PutRule
// would now refuse, for their pattern or for lacking one and a schedule, still
// load.
func TestMemoryStorage_RestoredRuleWithRefusedPattern(t *testing.T) {
	t.Parallel()

	snapshot := `{
		"eventBuses": {"default": {"name": "default"}},
		"rules": {"default": {"old": {"name": "old", "eventBusName": "default", "state": "ENABLED",
			"eventPattern": "{\"source\":[\"restored\",{\"unknown\":1}],\"detail\":{}}"},
			"empty": {"name": "empty", "eventBusName": "default", "state": "ENABLED"}}},
		"targets": {"default:old": {"old": [{"id": "t", "arn": "arn:aws:kinesis:us-east-1:000000000000:stream/s"}]}}
	}`

	s := NewMemoryStorage()
	if err := json.Unmarshal([]byte(snapshot), s); err != nil {
		t.Fatal(err)
	}

	if _, err := s.PutEvents(context.Background(), []PutEventsRequestEntry{{Source: "restored", DetailType: "d", Detail: `{}`}}); err != nil {
		t.Fatal(err)
	}

	if _, err := s.DescribeRule(context.Background(), "", "empty"); err != nil {
		t.Errorf("DescribeRule(empty) error = %v", err)
	}

	if got := s.GetDeliveredEvents(context.Background()); len(got) != 1 || got[0].RuleName != "old" {
		t.Errorf("delivered = %+v, want one delivery by the restored rule", got)
	}
}
