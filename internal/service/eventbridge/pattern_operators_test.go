package eventbridge

import (
	"testing"
)

// TestMatchEventPattern_Operators covers the comparison operators that the
// EventBridge user guide lists.
func TestMatchEventPattern_Operators(t *testing.T) {
	t.Parallel()

	const detail = `{"service": "EventBridge", "path": "dir/lib/a.png", "star": "a*b\\c", "ip": "10.0.0.17", "ip6": "2001:db8::1", "count": 7, "wildcard": "a*"}`

	tests := []struct {
		name      string
		condition string
		want      bool
	}{
		{name: "prefix ignoring case", condition: `{"service": [{"prefix": {"equals-ignore-case": "EVENTB"}}]}`, want: true},
		{name: "prefix is case sensitive", condition: `{"service": [{"prefix": "eventb"}]}`},
		{name: "suffix ignoring case", condition: `{"service": [{"suffix": {"equals-ignore-case": "BRIDGE"}}]}`, want: true},
		{name: "suffix ignoring case mismatch", condition: `{"service": [{"suffix": {"equals-ignore-case": "bus"}}]}`},
		{name: "wildcard", condition: `{"path": [{"wildcard": "dir/*.png"}]}`, want: true},
		{name: "wildcard with two stars", condition: `{"path": [{"wildcard": "*/lib/*"}]}`, want: true},
		{name: "wildcard without a star", condition: `{"path": [{"wildcard": "dir"}]}`},
		{name: "wildcard whose ends would overlap", condition: `{"service": [{"wildcard": "EventBridge*Bridge"}]}`},
		{name: "wildcard parts in order", condition: `{"path": [{"wildcard": "*png*lib*"}]}`},
		{name: "wildcard escapes", condition: `{"star": [{"wildcard": "a\\*b\\\\*"}]}`, want: true},
		{name: "wildcard on a number", condition: `{"count": [{"wildcard": "*"}]}`},
		{name: "literal of a field named wildcard", condition: `{"wildcard": ["a*"]}`, want: true},
		{name: "cidr", condition: `{"ip": [{"cidr": "10.0.0.0/24"}]}`, want: true},
		{name: "cidr outside", condition: `{"ip": [{"cidr": "10.0.1.0/24"}]}`},
		{name: "cidr IPv6", condition: `{"ip6": [{"cidr": "2001:db8::/32"}]}`, want: true},
		{name: "cidr on a non-address", condition: `{"service": [{"cidr": "10.0.0.0/24"}]}`},
		{name: "anything-but prefix", condition: `{"service": [{"anything-but": {"prefix": "Event"}}]}`},
		{name: "anything-but prefix list", condition: `{"service": [{"anything-but": {"prefix": ["init", "stop"]}}]}`, want: true},
		{name: "anything-but prefix on a number", condition: `{"count": [{"anything-but": {"prefix": "7"}}]}`, want: true},
		{name: "anything-but suffix", condition: `{"path": [{"anything-but": {"suffix": ".txt"}}]}`, want: true},
		{name: "anything-but suffix list", condition: `{"path": [{"anything-but": {"suffix": [".txt", ".png"]}}]}`},
		{name: "anything-but wildcard", condition: `{"path": [{"anything-but": {"wildcard": "*/lib/*"}}]}`},
		{name: "anything-but wildcard list", condition: `{"path": [{"anything-but": {"wildcard": ["*/bin/*", "*.txt"]}}]}`, want: true},
		{name: "anything-but ignoring case", condition: `{"service": [{"anything-but": {"equals-ignore-case": "eventbridge"}}]}`},
		{name: "anything-but ignoring case list", condition: `{"service": [{"anything-but": {"equals-ignore-case": ["sqs", "sns"]}}]}`, want: true},
		{name: "anything-but unknown operator", condition: `{"service": [{"anything-but": {"cidr": "10.0.0.0/24"}}]}`},
		{name: "prefix only at the start", condition: `{"service": [{"prefix": "Bridge"}]}`},
		{name: "suffix only at the end", condition: `{"service": [{"suffix": "Event"}]}`},
		{name: "wildcard anchored at the start", condition: `{"path": [{"wildcard": "lib/*"}]}`},
		{name: "wildcard anchored at the end", condition: `{"path": [{"wildcard": "dir/*/a"}]}`},
		{name: "at least the value", condition: `{"count": [{"numeric": [">=", 7]}]}`, want: true},
		{name: "at most the value", condition: `{"count": [{"numeric": ["<=", 7]}]}`, want: true},
		{name: "above the value", condition: `{"count": [{"numeric": [">", 7]}]}`},
		{name: "below the value", condition: `{"count": [{"numeric": ["<", 7]}]}`},
		{name: "equal to a smaller value", condition: `{"count": [{"numeric": ["=", 6]}]}`},
	}

	event := decodeEnvelope([]byte(`{"detail": ` + detail + `}`))

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			pattern := `{"detail": ` + tt.condition + `}`
			if got := matchEventPattern(pattern, event); got != tt.want {
				t.Errorf("matchEventPattern(%s) = %v, want %v", pattern, got, tt.want)
			}
		})
	}
}
