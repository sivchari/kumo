package autoscaling

import (
	"errors"
	"net/url"
	"testing"
)

// JSON holds a time only in the years 0 to 9999, which an offset can carry a
// valid RFC 3339 time out of.
func TestDecodeForm_TimeYearRange(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name, value string
		valid       bool
	}{
		{name: "last second of 9999", value: "9999-12-31T23:59:59Z", valid: true},
		{name: "offset back into 9999", value: "9999-12-31T23:59:59+10:00", valid: true},
		{name: "offset past 9999", value: "9999-12-31T23:59:59-10:00"},
		{name: "first second of 0", value: "0000-01-01T00:00:00Z", valid: true},
		{name: "offset forward into 0", value: "0000-01-01T00:00:00-10:00", valid: true},
		{name: "offset before 0", value: "0000-01-01T00:00:00+10:00"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var req PutScheduledActionRequest

			err := decodeForm(url.Values{"StartTime": {tt.value}}, &req)

			if !tt.valid {
				var apiErr *Error
				if !errors.As(err, &apiErr) || apiErr.Code != codeValidation {
					t.Fatalf("decodeForm(%q) = %v, want a validation error", tt.value, err)
				}

				return
			}

			if err != nil {
				t.Fatalf("decodeForm(%q) = %v", tt.value, err)
			}

			// clone panics on what JSON cannot hold.
			clone(&req.ScheduledAction)
		})
	}
}
