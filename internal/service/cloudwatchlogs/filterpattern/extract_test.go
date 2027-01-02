package filterpattern

import (
	"maps"
	"testing"
)

func TestFields_NamesAndPositions(t *testing.T) {
	t.Parallel()

	const message = `10.0.0.1 - frank [10/Oct/2000] "GET /a" 200 12 more`

	for _, tt := range []struct {
		name, pattern string
		want          map[string]string
	}{
		{
			name:    "fields after an ellipsis, counted from the end",
			pattern: "[ip, ..., status, bytes, rest]",
			want: map[string]string{
				"$ip": "10.0.0.1", "$2": "-", "$3": "frank", "$4": "10/Oct/2000", "$5": "GET /a",
				"$status": "200", "$bytes": "12", "$rest": "more",
			},
		},
		{
			name:    "the last field takes what is left",
			pattern: "[ip, , user, time]",
			want:    map[string]string{"$ip": "10.0.0.1", "$2": "-", "$user": "frank", "$time": `[10/Oct/2000] "GET /a" 200 12 more`},
		},
		{name: "fewer fields than the pattern", pattern: "[a, b, c, d, e, f, g, h, i]"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := Fields(tt.pattern)(message); !maps.Equal(got, tt.want) {
				t.Errorf("Fields(%q) read %v, want %v", tt.pattern, got, tt.want)
			}
		})
	}
}

func TestSelect_Selectors(t *testing.T) {
	t.Parallel()

	const (
		event = `{"latency": 5e1, "ok": false, "user": {"ids": ["a", "b"]}, "a.b": 2, "none": null}`
		line  = "GET 200"
	)

	for _, tt := range []struct {
		selector, message, want string
		found                   bool
	}{
		{selector: "$.latency", message: event, want: "50.0", found: true},
		{selector: "$.ok", message: event, want: "false", found: true},
		{selector: "$.user.ids[1]", message: event, want: "b", found: true},
		{selector: "$.['a.b']", message: event, want: "2", found: true},
		{selector: "$.user", message: event},
		{selector: "$.none", message: event},
		{selector: "$.missing", message: event},
		{selector: "$.user.ids[*]", message: event},
		{selector: "$.latency x", message: event},
		{selector: "$.latency", message: "latency 50"},
		{selector: "$2", message: line, want: "200", found: true},
		{selector: "$3", message: line},
		{selector: "$0", message: line},
	} {
		got, found := Select(tt.selector, tt.message)
		if got != tt.want || found != tt.found {
			t.Errorf("Select(%q, %q) = %q, %v, want %q, %v", tt.selector, tt.message, got, found, tt.want, tt.found)
		}
	}
}
