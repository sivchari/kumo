package eventbridge

import (
	"testing"
)

const jsonNull = "null"

// TestRejectEntry_Detail verifies the forms of Detail that the integration test
// does not send.
func TestRejectEntry_Detail(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		detail string
		want   bool
	}{
		{name: jsonNull, detail: jsonNull, want: true},
		{name: "object after whitespace", detail: "\r\n\t {}"},
		{name: "two objects", detail: `{} {}`, want: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := rejectEntry(&PutEventsRequestEntry{Source: "s", DetailType: "d", Detail: tt.detail})
			if (got != nil) != tt.want {
				t.Errorf("rejectEntry(%q) = %+v, want rejected %v", tt.detail, got, tt.want)
			}
		})
	}
}
