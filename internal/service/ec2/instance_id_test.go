package ec2

import (
	"errors"
	"testing"
)

func TestCheckInstanceID_Shapes(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		id        string
		malformed bool
	}{
		"long":             {id: "i-0123456789abcdef0"},
		"short":            {id: "i-0123abcd"},
		"issued":           {id: newResourceID(instanceIDPrefix)},
		"legacy":           {id: "i-d8dc2ad2-76dc-439"},
		"legacy issued":    {id: instanceIDPrefix + generateID()},
		"no prefix":        {id: "0123456789abcdef0", malformed: true},
		"other prefix":     {id: "vol-0123456789abcdef0", malformed: true},
		"not hex":          {id: "i-nope", malformed: true},
		"upper case":       {id: "i-0123ABCD", malformed: true},
		"wrong length":     {id: "i-0123456789", malformed: true},
		"misplaced dashes": {id: "i-d8dc2ad-276dc-439", malformed: true},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			err := checkInstanceID(tt.id)

			var ec2Err *Error

			switch {
			case !tt.malformed && err != nil:
				t.Errorf("checkInstanceID(%q) = %v, want nil", tt.id, err)
			case tt.malformed && (!errors.As(err, &ec2Err) || ec2Err.Code != errCodeInvalidInstanceIDMalformed):
				t.Errorf("checkInstanceID(%q) = %v, want %s", tt.id, err, errCodeInvalidInstanceIDMalformed)
			}
		})
	}
}
