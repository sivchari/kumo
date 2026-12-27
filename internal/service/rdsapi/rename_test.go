package rdsapi

import "testing"

func TestRenamedIdentifier(t *testing.T) {
	t.Parallel()

	const (
		saved = "Mixed"
		lower = "mixed"
		twin  = "Twin"
	)

	resources := map[string]struct{}{saved: {}, twin: {}, "twin": {}, "busy": {}}

	tests := []struct {
		name, current, id, want string
		taken                   bool
	}{
		{name: "no new identifier", current: saved, want: saved},
		{name: "exactly the current spelling", current: saved, id: saved, want: saved},
		{name: "a free one", current: saved, id: "New", want: "new"},
		{name: "one in use", current: saved, id: "BUSY", want: "busy", taken: true},
		{name: "in case only", current: saved, id: lower, want: lower},
		{name: "in case only, spelled otherwise", current: saved, id: "MIXED", want: lower},
		{name: "its own spelling beside a lowercase twin", current: twin, id: twin, want: twin},
		{name: "another spelling beside a lowercase twin", current: twin, id: "TWIN", want: "twin", taken: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got, taken := RenamedIdentifier(resources, tt.current, tt.id); got != tt.want || taken != tt.taken {
				t.Errorf("RenamedIdentifier(%q, %q) = %q, %t, want %q, %t", tt.current, tt.id, got, taken, tt.want, tt.taken)
			}
		})
	}
}
