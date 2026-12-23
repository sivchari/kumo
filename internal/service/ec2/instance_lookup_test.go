package ec2

import "testing"

func TestCheckInstancesExist_IDShapes(t *testing.T) {
	t.Parallel()

	const (
		// stored is an ID persisted state may hold, in the shape kumo once issued.
		stored  = "i-d8dc2ad2-76dc-439"
		unknown = "i-00000000000000000"
	)

	store := NewMemoryStorage()
	store.Instances[stored] = &Instance{InstanceID: stored}

	tests := map[string]struct {
		ids  []string
		want string
	}{
		"stored":                  {ids: []string{stored}},
		"unknown":                 {ids: []string{unknown}, want: errCodeInvalidInstanceIDNotFound},
		"unknown old shape":       {ids: []string{"i-00000000-0000-000"}, want: errCodeInvalidInstanceIDNotFound},
		"malformed after unknown": {ids: []string{unknown, "i-nope"}, want: errCodeInvalidInstanceIDMalformed},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			store.mu.RLock()
			defer store.mu.RUnlock()

			if got := errCode(store.checkInstancesExistLocked(tt.ids)); got != tt.want {
				t.Errorf("error code of %v = %q, want %q", tt.ids, got, tt.want)
			}
		})
	}
}
